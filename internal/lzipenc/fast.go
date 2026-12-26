// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzipenc

import "github.com/W-Floyd/go-lzma/internal/coder"

// fast is the encoder for -0.
type fast struct {
	*encoder
	key   uint32
	table [1 << 16]uint32
	links []uint32
	reach int
	ring  int
	pos   int
}

const fastLimit = 16

func newFast(e *encoder) *fast {
	f := &fast{encoder: e, reach: int(e.Dict)}
	if e.Engine < 114 {
		f.reach--
	}
	f.ring = min(int(e.Dict), len(e.data)) + 1
	f.links = make([]uint32, f.ring)
	if e.Engine >= 116 {
		for _, b := range e.data[:min(3, len(e.data))] {
			f.key = f.key<<4 ^ uint32(b)
		}
	}
	return f
}

// enter puts pos into the table, and returns what was there.
func (f *fast) enter() (c uint32) {
	f.key = (f.key<<4 ^ uint32(f.data[f.pos+3])) & 0xffff
	c, f.table[f.key] = f.table[f.key], uint32(f.pos)+1
	return c
}

func (f *fast) near(c uint32) bool { return c != 0 && f.pos-int(c)+1 <= f.reach }

func (f *fast) link(c uint32) *uint32 { return &f.links[int(c-1)%f.ring] }

func (f *fast) find() (n int, dist uint32) {
	left := len(f.data) - f.pos
	defer func() { f.pos++ }()
	if left < 4 || left < fastLimit && f.Engine >= 116 {
		return 0, 0
	}
	most := min(fastLimit, left)
	b := f.data[f.pos : f.pos+most]
	c := f.enter()
	open := f.link(uint32(f.pos) + 1)
	for i := 0; ; i++ {
		if i == 4 || !f.near(c) {
			*open = 0
			break
		}
		l := coder.Same(f.data[c-1:], b)
		if l > n {
			n, dist = l, uint32(f.pos)-c
		}
		next := f.link(c)
		if l == most {
			*open = *next
			break
		}
		*open = c
		open, c = next, *next
	}
	if n == fastLimit {
		n += f.repeats(f.pos+n, dist, min(coder.MaxMatch, left)-n)
	}
	return n, dist
}

func (f *fast) skip(n int) {
	for ; n > 0; n-- {
		if left := len(f.data) - f.pos; left >= 4 {
			c := f.enter()
			link := f.link(uint32(f.pos) + 1)
			switch {
			case f.Engine >= 116:
				*link = c
			case !f.near(c):
				*link = 0
			case coder.Same(f.data[c-1:], f.data[f.pos:f.pos+min(fastLimit, left)]) == min(fastLimit, left):
				*link = *f.link(c)
			default:
				*link = c
			}
		}
		f.pos++
	}
}

func (f *fast) packet() coder.Packet {
	p := f.p
	n, dist := f.find()
	most := min(coder.MaxMatch, len(f.data)-p)
	r, index := 0, 0
	for i, d := range f.Reps {
		if l := f.repeats(p, d, most); l > r {
			r, index = l, i
		}
	}
	more := 3
	switch {
	case f.Engine < 112:
		more = 1000
	case f.Engine < 116:
		more = 4
	}
	if r > 2 && r+more > n {
		f.skip(r - 1)
		return rep(index, f.Reps[index], r)
	}
	if n > 2 || n == 2 && dist < 128 && f.Engine < 116 {
		f.skip(n - 1)
		return match(dist, n)
	}
	if short, literal := f.single(p); short < literal {
		return coder.Packet{Kind: coder.ShortRep, Dist: f.Reps[0], Len: 1}
	}
	return literal
}
