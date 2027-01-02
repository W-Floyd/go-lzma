// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sync"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/parallel"
)

// ErrNotFound means that no known encoder writes the data.
var ErrNotFound = errors.New("lzma: no known encoder writes this")

// Encoder is XZ or SDK.
type Encoder interface {
	// String names the program, its release and the options.
	fmt.Stringer
	// CompressRaw appends LZMA without a header to dst, with an end marker if marker is set.
	CompressRaw(ctx context.Context, dst, src []byte, marker bool) ([]byte, error)
	// Compress2 appends LZMA2 to dst.
	Compress2(ctx context.Context, dst, src []byte) ([]byte, error)

	// encode returns nil if that is not what target wants.
	encode(j job, dst, src []byte, target *coder.Target) []byte
	// class is equal for encoders that do the same with data of a size, and nil for those
	// that refuse their options.
	class(size int) any
}

// Alike says that two encoders always make the same of data of a size. It is false if one of them
// refuses its options.
func Alike(a, b Encoder, size int) bool {
	if c := a.class(size); c == nil || c != b.class(size) {
		return false
	}
	// A class is only for the blocks that are not shorter than others.
	if s, ok := a.(SDK); ok && s.BlockSize > 0 && size > s.BlockSize && size%s.BlockSize > 0 {
		return a.class(size%s.BlockSize) == b.class(size%s.BlockSize)
	}
	return true
}

// job is what to do besides the options of an encoder.
type job struct {
	two    bool // LZMA2
	marker bool
	size   int // of all data, of which the encoder may get only the first
}

// compress is encode for no target. The options must be valid.
func compress(ctx context.Context, e Encoder, j job, dst, src []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return dst, err
	}
	if out := e.encode(j, dst, src, coder.Until(ctx)); out != nil {
		return out, nil
	}
	return dst, ctx.Err()
}

// Search finds what made some data, by trying all that differ. The zero value tries the
// options that programs have by themselves, and some more that are usual.
type Search struct {
	// Thorough is for all numbers of the options for match length (--lzma2=nice, -fb) and all
	// match finders. It takes some 50 times as long.
	Thorough bool
	// Encoders, if there are any, are tried instead of those that the package knows.
	Encoders []Encoder
	// Workers is how many are tried at a time. If it is less than 1, it is chosen.
	Workers int
}

// sample is what is known of data.
type sample struct {
	job
	packed, plain []byte
	props         Props
	dict          uint32 // or 0
	block         int    // for SDK.BlockSize
	// The first part bytes of plain are enough to give the first enough bytes of packed.
	part, enough int
}

const (
	partSize = 1 << 17
	// margin is more than how far encoders look ahead.
	margin = 1<<13 + 2*coder.MaxMatch + 64
)

// FindRaw returns all encoders that make packed, LZMA without a header, of plain. Of those that
// always do the same with data of this size there is only the latest release. h says what
// is known: if its DictSize is 0, the usual ones are tried.
func (s Search) FindRaw(ctx context.Context, packed, plain []byte, h Header) ([]Encoder, error) {
	d := sample{packed: packed, plain: plain, props: h.Props, dict: h.DictSize}
	d.size = len(plain)
	r, err := newDecoder(Header{Props: h.Props, DictSize: 1<<32 - 1, Size: int64(len(plain))})
	if err != nil {
		return nil, err
	}
	r.Trace = func(coder.Packet) {
		if d.part == 0 && len(r.W) >= partSize-margin {
			d.part, d.enough = partSize, len(packed)-len(r.Rest())-spare
		}
	}
	r.SetBytes(packed)
	if err := r.Begin(); err != nil {
		return nil, err
	}
	if err := r.Run(len(plain)); err != nil {
		return nil, err
	}
	if err := r.Finish(true); err != nil {
		return nil, err
	}
	if !bytes.Equal(r.W, plain) || len(r.Rest()) > 0 {
		return nil, ErrCorrupt
	}
	d.marker = r.Ended
	return s.find(ctx, d)
}

// spare is more than how much the encoder holds back when the decoder has read something.
const spare = 64

// Find2 is FindRaw for LZMA2. dictSize is what is known of the dictionary, or 0.
func (s Search) Find2(ctx context.Context, packed, plain []byte, dictSize uint32) ([]Encoder, error) {
	d := sample{packed: packed, plain: plain, dict: dictSize, props: Props{3, 0, 2}}
	d.two, d.size = true, len(plain)
	r := &coder.Decoder2{}
	r.Reset2(bytes.NewReader(packed), 1<<32-1)
	known, stored := false, false
	at, chunk := 0, 0
	r.TraceChunk = func(c coder.Chunk) {
		stored = c.Stored()
		chunk = int(r.Read) - c.Packed
		if !stored && c.Control&0x60 >= coder.ResetProps && !known {
			p, _ := coder.ParseProps(c.Props)
			d.props, known = Props(p), true
		}
		if (c.Control == coder.ChunkStoredDict || c.Control >= coder.ChunkLZMA|coder.ResetDict) && at > 0 && d.block == 0 {
			d.block = at
		}
		at += c.Size
	}
	r.Trace = func(coder.Packet) {
		if d.part == 0 && len(r.W) >= partSize-margin {
			d.part, d.enough = partSize, chunk+r.Used()-spare
		}
	}
	for {
		if err := r.Run2(len(plain) + 1); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		if len(r.W) > len(plain) {
			return nil, ErrCorrupt
		}
	}
	if !bytes.Equal(r.W, plain) || int(r.Read) != len(packed) {
		return nil, ErrCorrupt
	}
	if d.block > 0 && d.block < d.part {
		d.part = 0
	}
	return s.find(ctx, d)
}

func (s Search) find(ctx context.Context, d sample) ([]Encoder, error) {
	all := s.Encoders
	if len(all) == 0 {
		all = d.candidates(s.Thorough)
	}
	var some []Encoder
	seen := map[any]bool{}
	for _, e := range all {
		if c := e.class(d.size); c != nil && !seen[c] {
			seen[c] = true
			some = append(some, e)
		}
	}
	good := make([]bool, len(some))
	workers := s.Workers
	if workers < 1 {
		workers = min(parallel.Workers(0), 8)
		if math.MaxInt == math.MaxInt32 {
			// An encoder's tables may take over 100 MiB, and there are 4 GiB at most.
			workers = 1
		}
	}
	parallel.Each(ctx, workers, len(some), func(i int) bool {
		good[i] = d.madeBy(ctx, some[i])
		return true
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var found []Encoder
	for i, e := range some {
		if good[i] {
			found = append(found, e)
		}
	}
	if len(found) == 0 {
		return nil, ErrNotFound
	}
	return found, nil
}

// buffers are for output.
var buffers = sync.Pool{New: func() any { return new([]byte) }}

func (d *sample) madeBy(ctx context.Context, e Encoder) bool {
	b := buffers.Get().(*[]byte)
	defer buffers.Put(b)
	if d.part > 0 && d.enough > 0 {
		t := &coder.Target{Ctx: ctx, Want: d.packed, Enough: d.enough}
		e.encode(d.job, (*b)[:0], d.plain[:d.part], t)
		if !t.Reached {
			return false
		}
	}
	t := &coder.Target{Ctx: ctx, Want: d.packed, Progress: coder.ProgressOf(ctx)}
	out := e.encode(d.job, (*b)[:0], d.plain, t)
	if out == nil {
		return false
	}
	*b = out
	return t.Is(out)
}

// candidates are all encoders to try, those that are most likely first, and the latest
// release first.
func (d *sample) candidates(thorough bool) (all []Encoder) {
	if d.block == 0 {
		all = d.candidatesXZ(thorough)
	}
	return append(all, d.candidatesSDK(thorough)...)
}

func (d *sample) candidatesXZ(thorough bool) (all []Encoder) {
	if d.props.LC+d.props.LP > 4 {
		return nil
	}
	add := func(e XZ) {
		if d.dict != 0 {
			e.DictSize = min(max(d.dict, minDict), 3<<29)
		}
		e.Props = d.props
		all = append(all, e)
	}
	for _, r := range []XZRelease{LatestXZ, XZ5_2_0, XZ4_999_9} {
		for i := range 20 {
			add(r.Preset((6+i)%10, i >= 10))
		}
	}
	if !thorough {
		return all
	}
	for nice := coder.MinMatch; nice <= coder.MaxMatch; nice++ {
		for f := HC3; f <= BT4; f++ {
			for _, fast := range []bool{false, true} {
				add(XZ{DictSize: 1 << 23, Fast: fast, Finder: f, Nice: nice})
			}
		}
	}
	return all
}

// releasesSDK has the last release of each behaviour.
var releasesSDK = []SDKRelease{LatestSDK, 2101, 1805, 1700, 458, 457, 443, 432, 427}

func (d *sample) candidatesSDK(thorough bool) (all []Encoder) {
	add := func(e SDK) {
		if d.dict != 0 {
			e.DictSize = d.dict
		}
		e.Props, e.BlockSize = d.props, d.block
		if d.two && e.Release < 904 {
			return
		}
		for range 2 {
			e.Stream = false
			for range 2 {
				all = append(all, e)
				e.Stream = true
			}
			e.Threads = !e.Threads
		}
	}
	for _, r := range releasesSDK {
		if !d.two {
			for level := 9; level > 0 && r == 432; level-- {
				if e := Utils(level); d.dict == 0 || d.dict == e.DictSize {
					e.Props = d.props
					all = append(all, e)
				}
			}
			e := r.Alone(int64(d.size))
			e.Props = d.props
			if d.dict != 0 {
				e.DictSize = d.dict
			}
			all = append(all, e)
		}
		for level := range 10 {
			add(r.Level(9 - level))
		}
		lengths := []int{273, 256, 255, 192, 128, 96, 64, 48, 32, 24, 16, 12, 8, 5}
		if thorough {
			lengths = lengths[:0]
			for n := 5; n <= coder.MaxMatch; n++ {
				lengths = append(lengths, n)
			}
		}
		for _, n := range lengths {
			for f := HC3; f <= BT4b; f++ {
				if !thorough && f != BT4 && f != HC4 && f != HC5 && f != BT2 && f != BT3 {
					continue
				}
				for a := Fast; a <= Max; a++ {
					if a == Max && r >= 434 {
						continue
					}
					e := r.Level(5)
					e.FastBytes, e.Finder, e.Algorithm = n, f, a
					add(e)
				}
			}
		}
	}
	return all
}

// Recipe is how to make a .lzma file again from what it holds.
type Recipe struct {
	Header  Header
	Marker  bool // there is an end marker
	Encoder Encoder
	// Others make the same file of the same data too.
	Others []Encoder
}

// Compress appends the file to dst. The header is not adapted to src.
func (r Recipe) Compress(ctx context.Context, dst, src []byte) ([]byte, error) {
	return r.Encoder.CompressRaw(ctx, r.Header.Append(dst), src, r.Marker)
}

func (r Recipe) String() string { return r.Encoder.String() }

// Find finds how to make a .lzma file again. It also returns what the file holds, which must
// not be more than limit bytes.
func (s Search) Find(ctx context.Context, file []byte, limit int) (Recipe, []byte, error) {
	h, err := ParseHeader(file)
	if err != nil {
		return Recipe{}, nil, err
	}
	r := Recipe{Header: h}
	plain, used, err := decompress(nil, file[HeaderSize:], h, limit, func(p coder.Packet) {
		r.Marker = p.Kind == coder.End
	})
	if err != nil {
		return r, nil, err
	}
	if used != len(file)-HeaderSize {
		return r, plain, ErrCorrupt // there is something behind it
	}
	found, err := s.FindRaw(ctx, file[HeaderSize:], plain, h)
	if err != nil {
		return r, plain, err
	}
	if h.Size >= 0 {
		// liblzma never writes the size.
		slices.SortStableFunc(found, func(a, b Encoder) int { return compareSDK(a) - compareSDK(b) })
	}
	r.Encoder, r.Others = found[0], found[1:]
	return r, plain, nil
}

func compareSDK(e Encoder) int {
	if _, ok := e.(SDK); ok {
		return 0
	}
	return 1
}
