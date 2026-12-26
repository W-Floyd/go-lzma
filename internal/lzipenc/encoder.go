// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package lzipenc makes the LZMA streams of lzip and its relatives. See lzip/SPEC.md.
package lzipenc

import (
	"github.com/W-Floyd/go-lzma/internal/coder"
)

var props = coder.Props{LC: 3, LP: 0, PB: 2}

// Options are for one member.
type Options struct {
	// Engine is the first release of lzip that had it, as in 116 for 1.16.
	Engine int
	Dict   uint32
	Limit  int // of the length of matches
	Fast   bool
	// Most is the size allowed to the member with a header of 6 bytes and a trailer of 20,
	// or 0.
	Most int64
}

const header = 6

type encoder struct {
	coder.Encoder
	Options
	data []byte
	base int
	p    int
}

// Encode appends the stream of a member to dst, and returns how much of data is in it. It
// returns nil if that is not what target wants.
func Encode(dst, data []byte, o Options, target *coder.Target) (out []byte, used int) {
	e := &encoder{Options: o, data: data}
	if o.Engine < 102 {
		// The parser sees a byte before the first one.
		e.data = append([]byte{0}, data...)
		e.base, e.p = 1, 1
	}
	e.Reset(props)
	e.Out = make([]byte, 0, len(data)/3+64)
	e.Init()
	if !target.Begins(dst) || !target.At(len(dst)) {
		return nil, 0
	}
	if len(data) > 0 {
		if o.Fast {
			if !e.runFast(target) {
				return nil, 0
			}
		} else if !newNormal(e).run(target) {
			return nil, 0
		}
	}
	e.Put(coder.Packet{Kind: coder.End, Len: coder.MinMatch}, e.data, e.p, e.position())
	e.Flush()
	dst = append(dst, e.Out...)
	if !target.Begins(dst) {
		return nil, 0
	}
	return dst, e.p - e.base
}

func (e *encoder) position() uint32 { return uint32(e.p - e.base) }

func (e *encoder) put(p coder.Packet) {
	e.Put(p, e.data, e.p, e.position())
	e.p += int(p.Len)
}

// full says that the member has to end.
func (e *encoder) full() bool {
	if e.Most == 0 {
		return false
	}
	size := int64(header + e.Shifts())
	switch {
	case e.Engine < 105:
		return size >= e.Most
	case e.Engine < 108:
		return size >= e.Most-35
	}
	return size >= e.Most-36
}

func (e *encoder) runFast(target *coder.Target) bool {
	f := newFast(e)
	f.skip(1)
	e.put(literal)
	for e.p < len(e.data) {
		e.put(f.packet())
		if !target.Due(e.Out) {
			return false
		}
		if e.full() {
			break
		}
	}
	return true
}

// repeats is how many bytes at p are as those at a distance less 1.
func (e *encoder) repeats(p int, dist uint32, most int) int {
	from := p - int(dist) - 1
	if from < 0 || most <= 0 {
		return 0
	}
	return coder.Same(e.data[from:], e.data[p:p+most])
}

func rep(i int, dist uint32, n int) coder.Packet {
	return coder.Packet{Kind: coder.Rep0 + coder.Kind(i), Dist: dist, Len: uint16(n)}
}

func match(dist uint32, n int) coder.Packet {
	return coder.Packet{Kind: coder.Match, Dist: dist, Len: uint16(n)}
}

var literal = coder.Packet{Kind: coder.Literal, Len: 1}

func (e *encoder) costs() *coder.Costs {
	if e.Engine < 114 {
		return coder.CostsOld
	}
	return coder.CostsLzip
}

func (e *encoder) literalAt(p int) *[0x300]uint16 {
	var prev byte
	if p > 0 {
		prev = e.data[p-1]
	}
	return e.Literal(props, uint32(p-e.base), prev)
}

// single has the costs of a short rep, which is infinity if there can be none, and of a
// literal, for the present state at p.
func (e *encoder) single(p int) (short, literal uint32) {
	t := e.costs()
	ps := uint32(p-e.base) & (posStates - 1)
	s := e.State
	cur, back := e.data[p], byte(0)
	from := p - int(e.Reps[0]) - 1
	if from >= 0 {
		back = e.data[from]
	}
	literal = t.Zero(e.IsMatch[s][ps]) + t.Literal(e.literalAt(p), s, cur, back)
	short = t.Infinity
	if from >= 0 && cur == back {
		short = t.One(e.IsMatch[s][ps]) + t.One(e.IsRep[s]) + t.Zero(e.IsRep0[s]) + t.Zero(e.IsRep0Long[s][ps])
	}
	return short, literal
}
