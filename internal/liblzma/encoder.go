// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package liblzma makes the LZMA and LZMA2 that the library of XZ Utils makes. See
// lzma/SPEC-XZ.md.
package liblzma

import (
	"github.com/W-Floyd/go-lzma/internal/coder"
)

// Options are those of the library after normalization, so none of them is a default.
type Options struct {
	Props  coder.Props
	Dict   uint32
	Normal bool // mode
	Finder Finder
	Nice   int
	Depth  int

	OneByte  bool // fast mode as in 5.1.4beta and 5.2.0
	Overflow bool // stored chunks as up to 5.8.4

	// Workers is on how many goroutines matches are searched for before they are needed. It
	// does not change the output.
	Workers int
}

// encoder is what LZMA and LZMA2 have in common.
type encoder struct {
	coder.Encoder
	Options
	*queue
	target *coder.Target
	base   uint32 // what is before data, modulo 2^32
	p      int    // what is coded; pos is ahead of it

	matches []pair // at p, if pos is p+1
	longest int

	normal *normal // or nil

	progress func(n int) // or nil
	told     int         // p, the last time
}

// tell calls progress.
func (e *encoder) tell() {
	if e.progress != nil && e.p > e.told {
		e.progress(e.p - e.told)
		e.told = e.p
	}
}

// newEncoder is for all data. After it, stop must be called.
func newEncoder(data []byte, o Options, target *coder.Target) *encoder {
	return withFinder(newQueue(data, o, min(int(o.Dict), len(data))+1), o, target)
}

func withFinder(f *queue, o Options, target *coder.Target) *encoder {
	e := &encoder{Options: o, queue: f, target: target}
	if target != nil {
		e.progress = target.Progress
	}
	if o.Normal {
		e.normal = &normal{encoder: e, counted: o.Nice - 1, posMask: 1<<o.Props.PB - 1, nice: o.Nice}
	}
	e.reset()
	return e
}

// reset is the state reset.
func (e *encoder) reset() {
	e.Encoder.Reset(e.Options.Props)
	if e.normal != nil {
		e.normal.reset()
	}
}

// first codes the first byte, for which there is no search.
func (e *encoder) first() {
	e.skip(1)
	e.put(coder.Packet{Kind: coder.Literal, Len: 1})
}

// place is where in the stream p is.
func (e *encoder) place(p int) uint32 { return e.base + uint32(p) }

func (e *encoder) packet() coder.Packet {
	if e.normal != nil {
		return e.normal.packet()
	}
	return e.fast()
}

func (e *encoder) put(p coder.Packet) {
	if e.normal != nil {
		e.normal.count(p, e.place(e.p))
	}
	e.Put(p, e.data, e.p, e.place(e.p))
	e.p += int(p.Len)
}

// end codes the end marker.
func (e *encoder) end() {
	e.Put(coder.Packet{Kind: coder.End, Len: coder.MinMatch}, e.data, e.p, e.place(e.p))
}

// Encode appends LZMA to dst. It returns nil if that is not what target wants.
func Encode(dst, data []byte, o Options, marker bool, target *coder.Target) []byte {
	e := newEncoder(data, o, target)
	defer e.stop()
	e.Out = dst
	e.Init()
	if len(data) > 0 {
		e.first()
	}
	for i := 0; e.p < len(data); i++ {
		e.put(e.packet())
		if !target.Due(e.Out) {
			return nil
		}
		if i%4096 == 0 {
			e.tell()
		}
	}
	e.tell()
	if marker {
		e.end()
	}
	e.Flush()
	if !target.Begins(e.Out) {
		return nil
	}
	return e.Out
}

const (
	fullChunk       = coder.MaxChunk - coder.MaxMatch
	fullPackedChunk = coder.MaxPackedChunk - 1<<12 - 1
)

// Encode2 is Encode for LZMA2.
func Encode2(dst, data []byte, o Options, target *coder.Target) []byte {
	e := chunks{encoder: newEncoder(data, o, target), needsProps: true, needsDict: true}
	defer e.stop()
	for e.p < len(data) {
		if dst = e.chunk(dst); dst == nil {
			return nil
		}
		e.tell()
	}
	dst = append(dst, coder.ChunkEnd)
	if !target.Begins(dst) {
		return nil
	}
	return dst
}

// chunks makes LZMA2.
type chunks struct {
	*encoder
	needsProps, needsDict, needsState bool
}

// chunk appends the next one, or two if it is stored. It returns nil if that is not what target
// wants.
func (e *chunks) chunk(dst []byte) []byte {
	data, target := e.data, e.target
	if e.needsState {
		e.reset()
	}
	if !target.Chunk(dst) {
		return nil
	}
	begin := e.p
	e.Out = e.Out[:0]
	e.Init()
	if begin == 0 {
		e.first()
	}
	for e.p < len(data) && e.p-begin < fullChunk && len(e.Out)+e.Pending() < fullPackedChunk {
		e.put(e.packet())
		if !target.Due(e.Out) {
			return nil
		}
	}
	e.Flush()
	c := coder.Chunk{Control: coder.ChunkLZMA, Size: e.p - begin, Packed: len(e.Out), Props: e.Options.Props.Byte()}
	if c.Packed < c.Size {
		switch {
		case e.needsDict:
			c.Control |= coder.ResetDict
		case e.needsProps:
			c.Control |= coder.ResetProps
		case e.needsState:
			c.Control |= coder.ResetState
		}
		e.needsDict, e.needsProps, e.needsState = false, false, false
		return append(c.Append(dst), e.Out...)
	}
	// What was searched is stored too.
	e.p = e.pos
	if e.normal != nil {
		e.normal.packets = e.normal.packets[:0]
	}
	for rest := data[begin:e.p]; len(rest) > 0; {
		c = coder.Chunk{Control: coder.ChunkStored, Size: len(rest)}
		if e.needsDict {
			c.Control = coder.ChunkStoredDict
		}
		n := len(rest)
		if !e.Overflow {
			n = min(n, coder.MaxPackedChunk)
			c.Size = n
		}
		dst = append(c.Append(dst), rest[:n]...)
		rest = rest[n:]
		e.needsDict = false
	}
	e.needsState = true
	return dst
}

// repeats is how many bytes at p are as those at a distance less 1.
func (e *encoder) repeats(p int, dist uint32, most int) int {
	from := p - int(dist) - 1
	if from < 0 || most <= 0 {
		return 0
	}
	return coder.Same(e.data[from:], e.data[p:p+most])
}

// repeats2 is repeats, but may say 0 for 1.
func (e *encoder) repeats2(p int, dist uint32, most int) int {
	from := p - int(dist) - 1
	if from < 0 || most < 2 {
		return 0
	}
	if a, b := e.data[from:], e.data[p:]; a[0] != b[0] || a[1] != b[1] {
		return 0
	}
	return 2 + coder.Same(e.data[from+2:], e.data[p+2:p+most])
}

func rep(i int, dist uint32, n int) coder.Packet {
	return coder.Packet{Kind: coder.Rep0 + coder.Kind(i), Dist: dist, Len: uint16(n)}
}

func match(dist uint32, n int) coder.Packet {
	return coder.Packet{Kind: coder.Match, Dist: dist, Len: uint16(n)}
}

var literal = coder.Packet{Kind: coder.Literal, Len: 1}

// search is for a parser that begins: it makes sure that matches are those at p.
func (e *encoder) search() {
	if e.pos == e.p {
		e.matches, e.longest = e.find()
	}
}

// farther says that b is much farther than a.
func farther(a, b uint32) bool { return b>>7 > a }

// fast is the parser of fast mode.
func (e *encoder) fast() coder.Packet {
	e.search()
	p := e.p
	avail := min(coder.MaxMatch, len(e.data)-p)
	if avail < 2 {
		return literal
	}
	repLen, repIndex := 0, 0
	for i, d := range e.Reps {
		n := e.repeats(p, d, avail)
		if n < 2 {
			continue
		}
		if n >= e.Options.Nice {
			e.skip(n - 1)
			return rep(i, d, n)
		}
		if n > repLen {
			repLen, repIndex = n, i
		}
	}
	m, d := e.longest, uint32(0)
	list := e.matches
	if len(list) > 0 {
		d = list[len(list)-1].Dist
	}
	if m >= e.Options.Nice {
		e.skip(m - 1)
		return match(d, m)
	}
	if m >= 2 {
		for len(list) > 1 && m == int(list[len(list)-2].N)+1 && farther(list[len(list)-2].Dist, d) {
			list = list[:len(list)-1]
			m, d = int(list[len(list)-1].N), list[len(list)-1].Dist
		}
		if m == 2 && d >= 128 {
			m = 1
		}
	}
	if repLen >= 2 && (repLen+1 >= m || repLen+2 >= m && d > 512 || repLen+3 >= m && d > 32768) {
		e.skip(repLen - 1)
		return rep(repIndex, e.Reps[repIndex], repLen)
	}
	if m < 2 || avail <= 2 {
		return literal
	}
	e.matches, e.longest = e.find()
	if m2 := e.longest; m2 >= 2 {
		d2 := e.matches[len(e.matches)-1].Dist
		if m2 >= m && d2 < d || m2 == m+1 && !farther(d, d2) || m2 > m+1 ||
			m2+1 >= m && m >= 3 && farther(d2, d) {
			return literal
		}
	}
	n := m - 1
	if !e.OneByte {
		n = max(n, 2)
	}
	for _, d := range e.Reps {
		if e.repeats(p+1, d, min(n, len(e.data)-p-1)) == n {
			return literal
		}
	}
	e.skip(m - 2)
	return match(d, m)
}
