// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"slices"
	"sort"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/liblzma"
	"github.com/W-Floyd/go-lzma/internal/parallel"
)

// ErrSplit means that a Split is damaged, or is not of the data.
var ErrSplit = errors.New("lzma: bad split, or of other data")

// Split has what it takes to make one stream again in parts at the same time: states of the
// encoder at places in the middle. It is much smaller than the data, which are needed too.
type Split struct {
	e      XZ
	kind   liblzma.Kind
	size   int64 // of the data
	packed int64
	places []liblzma.Place
	sums   []uint32 // of the output up to each place from the one before, and to the end
}

// DefaultSpacing is how far apart the places of a Split are if nothing is said.
const DefaultSpacing = 4 << 20

const minSpacing = 1 << 16

// Split is CompressRaw, and returns what makes the same faster the next time. The first time, it
// takes as long as CompressRaw. Every spacing bytes, or DefaultSpacing if it is 0, it keeps a
// state, which has StateLen bytes and a few more.
func (e XZ) Split(ctx context.Context, dst, src []byte, marker bool, spacing int) ([]byte, *Split, error) {
	return e.split(ctx, dst, src, liblzma.Kind{Marker: marker}, spacing)
}

// Split2 is Split for Compress2.
func (e XZ) Split2(ctx context.Context, dst, src []byte, spacing int) ([]byte, *Split, error) {
	return e.split(ctx, dst, src, liblzma.Kind{LZMA2: true}, spacing)
}

func (e XZ) split(ctx context.Context, dst, src []byte, k liblzma.Kind, spacing int) ([]byte, *Split, error) {
	o, err := e.options()
	if err != nil {
		return dst, nil, err
	}
	if spacing <= 0 {
		spacing = DefaultSpacing
	}
	e.Release = e.Release.OrLatest() // which can become another one
	e.Workers = 0
	out, places, err := liblzma.EncodePlaces(ctx, src, o, k, max(spacing, minSpacing))
	if err != nil {
		return dst, nil, err
	}
	s := &Split{e: e, kind: k, size: int64(len(src)), packed: int64(len(out)), places: places}
	for i := range len(places) + 1 {
		s.sums = append(s.sums, crc32.ChecksumIEEE(out[s.out(i):s.out(i+1)]))
	}
	return append(dst, out...), s, nil
}

// Encoder is what the split is of.
func (s *Split) Encoder() XZ { return s.e }

// LZMA2 says if it is of LZMA2.
func (s *Split) LZMA2() bool { return s.kind.LZMA2 }

// Places is how many there are to begin at, with the start.
func (s *Split) Places() int { return len(s.places) + 1 }

// at is the place i, of which 0 is the start and the one behind the last is the end. Those are
// nil.
func (s *Split) at(i int) *liblzma.Place {
	if i == 0 || i > len(s.places) {
		return nil
	}
	return &s.places[i-1]
}

func (s *Split) pos(i int) int64 {
	if p := s.at(i); p != nil {
		return p.Pos
	}
	return min(int64(i), 1) * s.size
}

func (s *Split) out(i int) int64 {
	if p := s.at(i); p != nil {
		return p.Out
	}
	return min(int64(i), 1) * s.packed
}

// Compress appends to dst what the encoder makes of src, which must be the data that were split.
// It uses up to so many goroutines, or as many as there are processors if workers is 0. Each
// needs about Encoder().Memory() bytes.
//
// Each part first searches the dictionary before it, which takes about half as long as to
// compress that. So large dictionaries gain less.
func (s *Split) Compress(ctx context.Context, dst, src []byte, workers int) ([]byte, error) {
	o, err := s.e.options()
	if err != nil {
		return dst, err
	}
	if int64(len(src)) != s.size {
		return dst, ErrSplit
	}
	cuts := s.cuts(parallel.Workers(workers))
	outs := make([][]byte, len(cuts)-1)
	errs := make([]error, len(outs))
	parallel.Each(ctx, workers, len(outs), func(i int) bool {
		from, to := cuts[i], cuts[i+1]
		size := s.out(to) - s.out(from)
		// What the split says of the size may be wrong.
		b := make([]byte, 0, min(size, s.pos(to)-s.pos(from)+1<<16))
		b, err := liblzma.EncodePart(ctx, b, src, o, s.kind, s.at(from), s.at(to))
		if err == nil && int64(len(b)) != size {
			err = ErrSplit
		}
		for k := from; k < to && err == nil; k++ {
			if crc32.ChecksumIEEE(b[s.out(k)-s.out(from):s.out(k+1)-s.out(from)]) != s.sums[k] {
				err = ErrSplit
			}
		}
		if errors.Is(err, liblzma.ErrState) {
			err = ErrSplit
		}
		outs[i], errs[i] = b, err
		return err == nil
	})
	for _, err := range errs {
		if err != nil {
			return dst, err
		}
	}
	if err := ctx.Err(); err != nil {
		return dst, err
	}
	dst = slices.Grow(dst, int(s.packed))
	for _, b := range outs {
		dst = append(dst, b...)
	}
	return dst, nil
}

// cuts chooses the places where at most so many parts begin, and the end, so that the longest
// part takes as short as it can.
func (s *Split) cuts(parts int) []int {
	try := func(most int64) (cuts []int) {
		for i := 0; i <= len(s.places); {
			cuts = append(cuts, i)
			from := s.pos(i)
			// To search what is before costs half.
			end := from + most - min(from, int64(s.e.DictSize))/2
			next := i + 1 + sort.Search(len(s.places)-i, func(k int) bool { return s.pos(i+2+k) > end })
			i = next
		}
		return append(cuts, len(s.places)+1)
	}
	low, high := int64(0), s.size // high is enough
	for low < high {
		if mid := low + (high-low)/2; s.longest(try(mid)) <= mid && len(try(mid)) <= parts+1 {
			high = mid
		} else {
			low = mid + 1
		}
	}
	return try(high)
}

// longest is what the part that takes longest does.
func (s *Split) longest(cuts []int) (most int64) {
	for i := range len(cuts) - 1 {
		from := s.pos(cuts[i])
		most = max(most, s.pos(cuts[i+1])-from+min(from, int64(s.e.DictSize))/2)
	}
	return most
}

// The format is in SPLIT.md.
const (
	splitMagic   = "LZMASPL"
	splitVersion = 1

	splitLZMA2  = 1
	splitMarker = 2
	splitFast   = 4

	splitReset = 1
	splitProps = 2
)

// Bytes returns the split as ParseSplit takes it.
func (s *Split) Bytes() []byte {
	le := binary.LittleEndian
	flags := byte(0)
	if s.kind.LZMA2 {
		flags |= splitLZMA2
	}
	if s.kind.Marker {
		flags |= splitMarker
	}
	if s.e.Fast {
		flags |= splitFast
	}
	b := append([]byte(splitMagic), splitVersion, flags, s.e.Props.Byte(), byte(s.e.Finder))
	number := func(v int64) { b = binary.AppendUvarint(b, uint64(v)) }
	number(int64(s.e.Release))
	number(int64(s.e.DictSize))
	number(int64(s.e.Nice))
	number(int64(s.e.Depth))
	number(s.size)
	number(s.packed)
	number(int64(len(s.places)))
	b = le.AppendUint32(b, s.sums[0])
	for i := range s.places {
		p := &s.places[i]
		number(p.Pos - s.pos(i))
		number(p.Out - s.out(i))
		b = le.AppendUint32(b, s.sums[i+1])
		flags := byte(0)
		if p.Reset {
			flags |= splitReset
		}
		if p.Props {
			flags |= splitProps
		}
		b = append(b, flags)
		if p.Reset {
			continue
		}
		number(int64(p.Ahead))
		number(int64(len(p.Packets)))
		for _, k := range p.Packets {
			b = append(b, byte(k.Kind))
			if k.Kind != coder.Literal && k.Kind != coder.ShortRep {
				number(int64(k.Len))
			}
			if k.Kind == coder.Match {
				number(int64(k.Dist))
			}
		}
		b = append(b, p.State...)
	}
	return le.AppendUint32(b, crc32.ChecksumIEEE(b))
}

// ParseSplit reads a split. It keeps b.
func ParseSplit(b []byte) (*Split, error) {
	le := binary.LittleEndian
	const fixed = len(splitMagic) + 4
	end := len(b) - 4
	if end < fixed || string(b[:len(splitMagic)]) != splitMagic || b[len(splitMagic)] != splitVersion ||
		le.Uint32(b[end:]) != crc32.ChecksumIEEE(b[:end]) {
		return nil, ErrSplit
	}
	h := b[len(splitMagic)+1:]
	props, err := ParseProps(h[1])
	if err != nil || h[0] > splitLZMA2|splitMarker|splitFast {
		return nil, ErrSplit
	}
	s := &Split{
		kind: liblzma.Kind{LZMA2: h[0]&splitLZMA2 != 0, Marker: h[0]&splitMarker != 0},
		e:    XZ{Props: props, Fast: h[0]&splitFast != 0, Finder: Finder(h[2])},
	}
	b = b[fixed:end]
	bad := false
	number := func(most int64) int64 {
		v, n := binary.Uvarint(b)
		if n <= 0 || v > uint64(most) {
			bad = true
			b = nil
			return 0
		}
		b = b[n:]
		return int64(v)
	}
	take := func(n int) []byte {
		if n > len(b) {
			bad = true
			b = nil
			return make([]byte, n)
		}
		out := b[:n:n]
		b = b[n:]
		return out
	}
	s.e.Release = XZRelease(number(math.MaxInt32))
	s.e.DictSize = uint32(number(math.MaxUint32))
	s.e.Nice = int(number(coder.MaxMatch))
	s.e.Depth = int(number(math.MaxInt32))
	s.size, s.packed = number(math.MaxInt64), number(math.MaxInt64)
	count := number(int64(len(b)))
	s.sums = append(s.sums, le.Uint32(take(4)))
	length := s.e.StateLen()
	if bad || length == 0 {
		return nil, ErrSplit
	}
	var last liblzma.Place
	for range count {
		p := liblzma.Place{Pos: last.Pos + number(s.size-last.Pos), Out: last.Out + number(s.packed-last.Out)}
		s.sums = append(s.sums, le.Uint32(take(4)))
		flags := take(1)[0]
		if bad || p.Pos == last.Pos || flags > splitReset|splitProps || flags != 0 && !s.kind.LZMA2 {
			return nil, ErrSplit
		}
		p.Reset, p.Props = flags&splitReset != 0, flags&splitProps != 0
		if !p.Reset {
			p.Ahead = int(number(liblzma.MostAhead))
			for range number(liblzma.MostAhead) {
				k := coder.Packet{Kind: coder.Kind(take(1)[0]), Len: 1}
				if k.Kind != coder.Literal && k.Kind != coder.ShortRep {
					k.Len = uint16(number(coder.MaxMatch))
				}
				if k.Kind == coder.Match {
					k.Dist = uint32(number(math.MaxUint32))
				}
				if bad || k.Kind >= coder.End {
					return nil, ErrSplit
				}
				p.Packets = append(p.Packets, k)
			}
			p.State = take(length)
		}
		s.places = append(s.places, p)
		last = p
	}
	if bad || len(b) != 0 {
		return nil, ErrSplit
	}
	return s, nil
}
