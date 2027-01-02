// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/filter"
	"github.com/W-Floyd/go-lzma/internal/parallel"
	"github.com/W-Floyd/go-lzma/lzma"
)

// Recipe is how to make an .xz file again from what it holds.
type Recipe struct {
	Streams []Stream
}

// Stream is one of the streams of a file. Programs write one, but files can be joined.
type Stream struct {
	// Encoder is what compresses the blocks. It is nil if there is nothing to tell what it
	// is, as no block has compressed data.
	Encoder lzma.Encoder
	// Others make the same blocks too. Those that never differ from them are not there, but
	// lzma.XZ.Same has them for one.
	Others []lzma.Encoder
	// Program is a command that writes the stream, if one is known that does. There are
	// others that do it with other releases.
	Program *Program
	// SevenZip is the same for 7-Zip.
	SevenZip *SevenZip

	Check   Check
	Blocks  []Block
	Padding int // zeros behind the stream
}

// Block is how one is stored.
type Block struct {
	Size       int64 // of what it holds
	Filters    []Filter
	DictSize   uint32 // as the header has it
	HeaderSize int
	// WithSizes says that the header has the sizes.
	WithSizes bool
	// Stored is for a block that liblzma's threads did not compress.
	Stored bool
}

// Search finds how a file was made.
type Search struct {
	lzma.Search
	// Limit is the most bytes that the file may expand to. 0 is no limit.
	Limit int64
}

// foundBlock is one in a file.
type foundBlock struct {
	Block
	plain, packed []byte
	filtered      []byte // plain, but as LZMA2 has it
}

// Find finds how to make the file again. It also returns what it holds. The error is
// lzma.ErrNotFound if nothing gives the same file.
func (s Search) Find(ctx context.Context, file []byte) (Recipe, []byte, error) {
	var recipe Recipe
	streams, plain, err := parse(file, s.Limit)
	if err != nil {
		return recipe, nil, err
	}
	at := 0
	for _, f := range streams {
		if err := f.find(ctx, s.Search); err != nil {
			return recipe, plain, err
		}
		var from []byte
		n := 0
		for _, b := range f.blocks {
			n += len(b.plain)
		}
		from, at = plain[at:at+n], at+n
		again, err := f.compress(nil, from, f.recorded)
		if err != nil || !bytes.Equal(again, f.bytes) {
			return recipe, plain, lzma.ErrNotFound
		}
		f.program(from)
		if f.Program == nil {
			f.sevenZip(ctx, from)
			if err := ctx.Err(); err != nil {
				return recipe, plain, err
			}
		}
		recipe.Streams = append(recipe.Streams, f.Stream)
	}
	return recipe, plain, nil
}

type foundStream struct {
	Stream
	blocks []foundBlock
	bytes  []byte // with its padding
}

// recorded returns what is in the file for block i, if in is what it is of.
func (f *foundStream) recorded(i int, dst, in []byte) ([]byte, error) {
	if i >= len(f.blocks) || !bytes.Equal(f.blocks[i].filtered, in) || f.blocks[i].Stored {
		return dst, lzma.ErrNotFound
	}
	return append(dst, f.blocks[i].packed...), nil
}

func parse(file []byte, limit int64) (streams []*foundStream, plain []byte, err error) {
	if limit <= 0 {
		limit = 1 << 62
	}
	var s *foundStream
	var from int64
	r := NewReader(bytes.NewReader(file))
	r.seen = &observer{
		stream: func(c Check) {
			s = &foundStream{Stream: Stream{Check: c}}
			from = r.in.n - headerSize
		},
		block: func(header int, h blockHeader) {
			b := foundBlock{Block: Block{HeaderSize: header, WithSizes: h.packed >= 0 && h.size >= 0}}
			for _, f := range h.filters[:len(h.filters)-1] {
				g := Filter{ID: FilterID(f.id)}
				if f.id == filter.Delta {
					g.Start = uint32(f.props[0]) + 1
				} else if len(f.props) == 4 {
					g.Start = binary.LittleEndian.Uint32(f.props)
				}
				b.Filters = append(b.Filters, g)
			}
			b.DictSize, _ = dictSize(h.filters[len(h.filters)-1].props[0])
			b.packed = file[r.in.n:] // and more, until its size is known
			s.blocks = append(s.blocks, b)
		},
		padding: func(n int) {
			s.Padding = n
			s.bytes = file[from : r.in.n+int64(n)]
			// Zeros that were skipped are not in r.in.n.
			r.in.n += int64(n)
			for i := range s.blocks {
				s.blocks[i].packed = s.blocks[i].packed[:int(r.records[i].unpadded)-s.blocks[i].HeaderSize-s.Check.Size()]
				s.blocks[i].Size = int64(r.records[i].size)
			}
			streams = append(streams, s)
		},
	}
	b := make([]byte, 1<<16)
	for err == nil {
		var n int
		n, err = r.Read(b)
		if int64(len(plain)+n) > limit {
			return nil, nil, lzma.ErrTooLarge
		}
		plain = append(plain, b[:n]...)
	}
	if err != io.EOF {
		return nil, nil, err
	}
	rest := plain
	for _, s := range streams {
		for i := range s.blocks {
			b := &s.blocks[i]
			b.plain, rest = rest[:b.Size], rest[b.Size:]
			if b.WithSizes && b.DictSize == minDict && len(b.Filters) == 0 && len(b.packed) == int(storedSize(b.Size)) {
				header := blockHeader{packed: int64(len(b.packed)), size: b.Size, filters: []filterFlags{{idLZMA2, []byte{0}}}}
				b.Stored = bytes.Equal(stored(b.plain)[header.len():], b.packed)
			}
			if b.filtered, err = applyAll(b.Filters, b.plain); err != nil {
				return nil, nil, err
			}
			s.Blocks = append(s.Blocks, b.Block)
		}
	}
	return streams, plain, nil
}

const minDict = 1 << 12

// applyAll filters data as before LZMA2.
func applyAll(filters []Filter, src []byte) ([]byte, error) {
	if len(filters) == 0 {
		return src, nil
	}
	in := slices.Clone(src)
	for _, f := range filters {
		flags, err := f.flags()
		if err != nil {
			return nil, err
		}
		g, err := filter.New(flags.id, flags.props, true)
		if err != nil {
			return nil, err
		}
		g.Apply(in)
	}
	return in, nil
}

// find sets the encoders.
func (f *foundStream) find(ctx context.Context, s lzma.Search) error {
	first := -1
	for i, b := range f.blocks {
		if !b.Stored && (first < 0 || b.Size > f.blocks[first].Size) {
			first = i
		}
	}
	if first < 0 {
		return nil
	}
	b := f.blocks[first]
	found, err := s.Find2(ctx, b.packed, b.filtered, b.DictSize)
	if errors.Is(err, coder.ErrCorrupt) {
		// The filters do not give back what they were given.
		err = lzma.ErrNotFound
	}
	if err != nil {
		return err
	}
	progress := coder.ProgressOf(ctx)
	// Those that also make the other blocks.
	for _, e := range found {
		if parallel.Each(ctx, s.Workers, len(f.blocks), func(i int) bool {
			b := f.blocks[i]
			if i == first || b.Stored {
				return true
			}
			out, err := e.Compress2(ctx, nil, b.filtered)
			if progress != nil {
				progress(len(b.filtered))
			}
			return err == nil && bytes.Equal(out, b.packed)
		}) {
			f.Others = append(f.Others, e)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(f.Others) == 0 {
		return lzma.ErrNotFound
	}
	f.Encoder, f.Others = f.Others[0], f.Others[1:]
	return nil
}

// program sets the command that makes the stream of plain, if there is one.
func (f *foundStream) program(plain []byte) {
	if f.Padding != 0 {
		return
	}
	encoders := append([]lzma.Encoder{f.Encoder}, f.Others...)
	if f.Encoder == nil {
		// For nothing, or only noise, any will do that has its settings.
		encoders = []lzma.Encoder{lzma.XZRelease(0).Preset(6, false)}
	}
	for _, e := range encoders {
		e, ok := e.(lzma.XZ)
		if !ok {
			continue
		}
		p := Program{LZMA: e, Check: f.Check, Threaded: e.Release.OrLatest() >= threadedByDefault}
		if len(f.Blocks) > 0 {
			p.Filters, p.Threaded = f.Blocks[0].Filters, f.Blocks[0].WithSizes
			for _, b := range f.Blocks {
				if !b.Stored {
					p.Filters = b.Filters
				}
			}
		}
		p.LZMA.Release = e.Release.OrLatest()
		var sizes []int64
		for _, b := range f.Blocks {
			sizes = append(sizes, b.Size)
		}
		try := []Program{p}
		if len(sizes) > 0 {
			q := p
			q.BlockSize = sizes[0]
			try = append(try, q)
			q.BlockSize, q.BlockList = 0, sizes
			try = append(try, q)
			q.BlockList = slices.Clone(sizes)
			q.BlockList[len(sizes)-1] = 0
			try = append(try, q)
			// The size that threads were given is in the length of the header.
			for shift := 12; shift < 40 && p.Threaded && len(sizes) == 1; shift++ {
				if q := p; int64(1)<<shift >= sizes[0] {
					q.BlockSize = 1 << shift
					try = append(try, q)
				}
			}
		}
		releases := []lzma.XZRelease{p.LZMA.Release}
		if !p.Threaded && slices.Contains(e.Same(), lastUnthreaded) {
			releases = []lzma.XZRelease{lastUnthreaded, p.LZMA.Release} // it is its default
		}
		for i := range len(try) * len(releases) {
			q := try[i/len(releases)]
			q.LZMA.Release = releases[i%len(releases)]
			out, err := q.compress(nil, plain, f.recorded)
			if err == nil && bytes.Equal(out, f.bytes) {
				f.Program = &q
				return
			}
		}
	}
}

// sevenZip sets that for the stream of plain, if there is one.
func (f *foundStream) sevenZip(ctx context.Context, plain []byte) {
	if f.Padding != 0 || len(f.Blocks) == 0 {
		return
	}
	left := 4 // tries that take time
	for _, r := range []lzma.SDKRelease{lzma.LatestSDK, 2408, 2301, 1900, 1604, 920} {
		for _, level := range []int{5, 9, 7, 8, 6, 1, 3, 2, 4, 0} {
			p := NewSevenZip(r, level)
			p.Check, p.Filters = f.Check, f.Blocks[0].Filters
			if !slices.ContainsFunc(append(f.Others, f.Encoder), func(e lzma.Encoder) bool {
				s, ok := e.(lzma.SDK)
				p.LZMA.Props = s.Props
				return ok && s.Algorithm == p.LZMA.Algorithm && s.Finder == p.LZMA.Finder && s.FastBytes == p.LZMA.FastBytes && slices.Contains(s.Same(), r)
			}) {
				continue
			}
			for i := range 5 {
				q := p
				switch i {
				case 1:
					q.Threads = 1
				case 2:
					q.Solid = true
				case 3, 4:
					q.BlockSize = f.Blocks[0].Size
					if len(f.Blocks) < 2 {
						continue
					}
					q.Threads = i % 3
				}
				out, err := q.compress(ctx, nil, plain, f.recorded)
				if err != nil || !bytes.Equal(out, f.bytes) {
					continue
				}
				if !f.madeBy(q, plain) {
					// It is known what the encoders do that were found, but not what this does.
					if out, err = q.Compress(ctx, nil, plain); err != nil || !bytes.Equal(out, f.bytes) {
						if left--; left == 0 {
							return
						}
						continue
					}
				}
				f.SevenZip = &q
				return
			}
		}
	}
}

// madeBy says if one of the encoders, which are known to make all blocks, does the same as that
// of p.
func (f *foundStream) madeBy(p SevenZip, plain []byte) bool {
	e, _, _, err := p.plan(int64(len(plain)))
	return err == nil && slices.ContainsFunc(append([]lzma.Encoder{f.Encoder}, f.Others...), func(g lzma.Encoder) bool {
		for _, b := range f.blocks {
			if !b.Stored && !lzma.Alike(e, g, len(b.filtered)) {
				return false
			}
		}
		return true
	})
}

const lastUnthreaded = lzma.XZ5_4_7

// Compress appends the file to dst that the recipe was found for, if src is what that holds.
// The error is lzma.ErrOptions if src does not have the size for it.
func (r Recipe) Compress(ctx context.Context, dst, src []byte) ([]byte, error) {
	out, _, err := r.compress(dst, src, func(_ int, e lzma.Encoder, dst, in []byte) ([]byte, error) { return e.Compress2(ctx, dst, in) })
	return out, err
}

// compress gives use the number of a block in the file. It returns how many there are.
func (r Recipe) compress(dst, src []byte, use func(i int, e lzma.Encoder, dst, in []byte) ([]byte, error)) ([]byte, int, error) {
	before := 0
	for i, s := range r.Streams {
		n := int64(0)
		for _, b := range s.Blocks {
			n += b.Size
		}
		if n > int64(len(src)) || i == len(r.Streams)-1 && n < int64(len(src)) {
			return dst, 0, lzma.ErrOptions
		}
		out, err := s.compress(dst, src[:n], func(k int, dst, in []byte) ([]byte, error) {
			if s.Encoder == nil {
				return dst, lzma.ErrOptions
			}
			return use(before+k, s.Encoder, dst, in)
		})
		if err != nil {
			return dst, 0, err
		}
		dst, src = out, src[n:]
		before += len(s.Blocks)
	}
	return dst, before, nil
}

func (s Stream) compress(dst, src []byte, compress func(i int, dst, in []byte) ([]byte, error)) ([]byte, error) {
	var sizes []int64
	layouts := make([]layout, len(s.Blocks))
	for i, b := range s.Blocks {
		sizes = append(sizes, b.Size)
		l := layout{apply: b.Filters, header: b.HeaderSize, packed: b.WithSizes, size: b.WithSizes, stored: b.Stored}
		for _, f := range b.Filters {
			flags, err := f.flags()
			if err != nil {
				return dst, err
			}
			l.filters = append(l.filters, flags)
		}
		l.filters = append(l.filters, filterFlags{idLZMA2, []byte{dictByte(b.DictSize)}})
		layouts[i] = l
	}
	out, err := writeBlocks(dst, src, s.Check, sizes, func(i int) layout { return layouts[i] }, compress)
	if err != nil {
		return dst, err
	}
	return append(out, make([]byte, s.Padding)...), nil
}

// String says what made the file, like "xz 5.8.5 -6" or "liblzma from xz 5.8.5, preset 6".
func (r Recipe) String() string {
	out := ""
	for i, s := range r.Streams {
		if i > 0 {
			out += "; "
		}
		switch {
		case s.Program != nil:
			out += s.Program.String()
		case s.SevenZip != nil:
			out += s.SevenZip.String()
		case s.Encoder != nil:
			out += s.Encoder.String()
		default:
			out += "nothing compressed"
		}
	}
	return out
}
