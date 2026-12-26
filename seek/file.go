// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package seek

import (
	"encoding/binary"
	"hash/crc32"
	"io"
	"math"
)

// The format is in INDEX.md.
const (
	magic   = "LZMAIDX"
	version = 1

	flagLZMA2  = 1
	flagMarker = 2
	flagZero   = 4

	// maxExtra is more than a state has besides the window.
	maxExtra = 1 << 24
)

// Bytes returns the index as Parse takes it.
func (x *Index) Bytes() []byte {
	le := binary.LittleEndian
	b := append([]byte(magic), version)
	b = le.AppendUint32(b, x.print)
	number := func(v int64) { b = binary.AppendUvarint(b, uint64(v)) }
	number(x.FileSize)
	number(int64(len(x.Parts)))
	for i := range x.Parts {
		p := &x.Parts[i]
		flags := byte(0)
		if p.LZMA2 {
			flags |= flagLZMA2
		}
		if p.Marker {
			flags |= flagMarker
		}
		if p.Zero {
			flags |= flagZero
		}
		b = append(b, flags, p.Props)
		b = le.AppendUint32(b, p.DictSize)
		number(p.Offset)
		number(p.Packed)
		number(p.Size)
		number(int64(len(p.Filters)))
		for _, f := range p.Filters {
			b = binary.AppendUvarint(b, f.ID)
			number(int64(len(f.Props)))
			b = append(b, f.Props...)
		}
		number(int64(len(p.Points)))
		var last Point
		for _, pt := range p.Points {
			number(pt.In - last.In)
			number(pt.Out - last.Out)
			number(pt.raw)
			number(int64(len(pt.packed)))
			b = append(b, pt.packed...)
			last = pt
		}
	}
	return le.AppendUint32(b, crc32.ChecksumIEEE(b))
}

// WriteTo writes Bytes.
func (x *Index) WriteTo(w io.Writer) (int64, error) {
	n, err := w.Write(x.Bytes())
	return int64(n), err
}

// Read reads an index, which must be all that r has.
func Read(r io.Reader) (*Index, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse reads an index. It keeps b.
func Parse(b []byte) (*Index, error) {
	le := binary.LittleEndian
	end := len(b) - 4
	if end < len(magic)+1+4 || string(b[:len(magic)]) != magic || b[len(magic)] != version ||
		le.Uint32(b[end:]) != crc32.ChecksumIEEE(b[:end]) {
		return nil, ErrIndex
	}
	x := &Index{print: le.Uint32(b[len(magic)+1:])}
	in := parser{b: b[len(magic)+1+4 : end]}
	x.FileSize = in.number(math.MaxInt64)
	for range in.count() {
		h := in.bytes(6)
		if in.bad || h[0] > flagLZMA2|flagMarker|flagZero {
			return nil, ErrIndex
		}
		p := Part{
			LZMA2: h[0]&flagLZMA2 != 0, Marker: h[0]&flagMarker != 0, Zero: h[0]&flagZero != 0,
			Props: h[1], DictSize: le.Uint32(h[2:]),
		}
		p.Offset = in.number(math.MaxInt64)
		p.Packed = in.number(math.MaxInt64)
		p.Size = in.number(math.MaxInt64)
		for range in.count() {
			id := uint64(in.number(math.MaxInt64))
			p.Filters = append(p.Filters, Filter{id, in.bytes(in.count())})
		}
		if p.check(x.FileSize) != nil {
			return nil, ErrIndex
		}
		var last Point
		for range in.count() {
			pt := Point{In: last.In + in.number(p.Packed-last.In), Out: last.Out + in.number(p.Size-last.Out)}
			// All data so far may be in the state, and a few bytes in the filters.
			pt.raw = in.number(min(pt.Out, max(int64(p.DictSize), minDict)) + maxExtra)
			pt.packed = in.bytes(in.count())
			if in.bad {
				return nil, ErrIndex
			}
			p.Points = append(p.Points, pt)
			last = pt
		}
		x.Parts = append(x.Parts, p)
	}
	if in.bad || len(in.b) != 0 || x.arrange() != nil {
		return nil, ErrIndex
	}
	return x, nil
}

// parser gives zeros once something was bad.
type parser struct {
	b   []byte
	bad bool
}

func (p *parser) number(most int64) int64 {
	v, n := binary.Uvarint(p.b)
	if p.bad || n <= 0 || v > uint64(most) {
		p.bad = true
		return 0
	}
	p.b = p.b[n:]
	return int64(v)
}

// count is of things that have at least a byte each.
func (p *parser) count() int { return int(p.number(int64(len(p.b)))) }

func (p *parser) bytes(n int) []byte {
	if p.bad || n > len(p.b) {
		p.bad = true
		return nil
	}
	b := p.b[:n:n]
	p.b = p.b[n:]
	return b
}
