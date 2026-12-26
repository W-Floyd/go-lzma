// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzipenc

import (
	"encoding/binary"
	"hash/crc32"
	"math/bits"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

type pair struct {
	n    int
	dist uint32 // less 1
}

// finder looks for matches at one position after the other. Positions in the tables are
// from 1 on, and 0 is none.
type finder struct {
	data   []byte
	pos    int
	base   int // where position 0 of the member is in data
	dict   int
	limit  int // of lengths
	budget int
	engine int

	key2, key3, key4 []uint32
	mask3, mask4     uint32

	cells []uint32 // two children for each position
	ring  int
	at    int // pos modulo ring

	list []pair
}

func newFinder(data []byte, base int, o Options) *finder {
	f := &finder{data: data, pos: base, base: base, dict: int(o.Dict), limit: o.Limit, engine: o.Engine}
	f.list = make([]pair, 0, coder.MaxMatch)
	if o.Engine < 105 {
		f.key2 = make([]uint32, 1<<16)
		f.ring = f.dict
		f.budget = 256
		if o.Engine < 104 {
			f.ring /= 2
		} else {
			f.budget = min(4*f.limit, 256)
		}
		f.cells = make([]uint32, 2*min(f.ring, len(data)))
		return f
	}
	f.budget = 16 + f.limit/2
	if f.limit == coder.MaxMatch && o.Engine >= 111 {
		f.budget = 256
	}
	if o.Engine < 114 {
		f.dict--
		f.key2 = make([]uint32, 1<<16)
		f.mask3, f.mask4 = 1<<18-1, 1<<20-1
	} else {
		f.key2 = make([]uint32, 1<<10)
		k := max(16, bits.Len32(o.Dict-1)-2)
		if o.Dict > 1<<26 {
			k--
		}
		f.mask3, f.mask4 = 1<<16-1, 1<<k-1
	}
	f.key3 = make([]uint32, f.mask3+1)
	f.key4 = make([]uint32, f.mask4+1)
	f.ring = min(f.dict, len(data)) + 1
	f.cells = make([]uint32, 2*f.ring)
	return f
}

func (f *finder) step() {
	f.pos++
	if f.at++; f.at == f.ring {
		f.at = 0
	}
}

func (f *finder) reaches(q uint32) bool { return q != 0 && f.pos-int(q)+1 <= f.dict }

// children is where the cells of q, a position from 1 on, are.
func (f *finder) children(q uint32) (less, more *uint32) {
	i := f.at - (f.pos - int(q) + 1)
	if f.engine < 105 {
		i = (int(q) - 1 - f.base) % f.ring
	} else if i < 0 {
		i += f.ring
	}
	return &f.cells[2*i], &f.cells[2*i+1]
}

// find returns the matches at pos, and the length of the longest.
func (f *finder) find() ([]pair, int) {
	list := f.search(true)
	f.step()
	if len(list) == 0 {
		return list, 0
	}
	last := &list[len(list)-1]
	if last.n == f.limit && last.n < coder.MaxMatch {
		p := f.pos - 1
		most := min(coder.MaxMatch, len(f.data)-p)
		last.n += coder.Same(f.data[p-int(last.dist)-1+last.n:], f.data[p+last.n:p+most])
	}
	return list, last.n
}

// skip goes on by n without a search.
func (f *finder) skip(n int) {
	for ; n > 0; n-- {
		f.search(false)
		f.step()
	}
}

func (f *finder) search(want bool) []pair {
	list := f.list[:0]
	n := min(f.limit, len(f.data)-f.pos)
	if f.engine < 105 {
		if n < 2 {
			return list
		}
		return f.oldest(n, list, want)
	}
	if n < 4 {
		return list
	}
	b := f.data[f.pos : f.pos+n]
	now := uint32(f.pos) + 1
	t := crc32.IEEETable[b[0]] ^ uint32(b[1])
	k2 := t & (1<<10 - 1)
	if f.engine < 114 {
		k2 = uint32(b[0]) | uint32(b[1])<<8
	}
	t ^= uint32(b[2]) << 8
	k3 := t & f.mask3
	k4 := (t ^ crc32.IEEETable[b[3]]<<5) & f.mask4
	c2, c3, c := f.key2[k2], f.key3[k3], f.key4[k4]
	f.key2[k2], f.key3[k3], f.key4[k4] = now, now, now
	if !want {
		return f.tree(c, b, coder.MaxMatch, list)
	}
	floor := 1
	if f.engine < 114 {
		if f.reaches(c2) {
			list = append(list, pair{2, uint32(f.pos) - c2})
			floor = 2
		}
		if f.reaches(c3) && f.data[c3-1] == b[0] {
			list = append(list, pair{3, uint32(f.pos) - c3})
			floor = 3
		}
		return f.tree(c, b, floor, list)
	}
	r := uint32(0)
	if f.reaches(c2) && f.data[c2-1] == b[0] {
		list = append(list, pair{2, uint32(f.pos) - c2})
		r = c2
	}
	if c3 != c2 && f.reaches(c3) && f.data[c3-1] == b[0] {
		list = append(list, pair{3, uint32(f.pos) - c3})
		r = c3
	}
	if r != 0 {
		floor = coder.Same(f.data[r-1:], b)
		list[len(list)-1].n = floor
	}
	return f.tree(c, b, max(floor, 3), list)
}

func (f *finder) tree(c uint32, b []byte, floor int, list []pair) []pair {
	less, more := &f.cells[2*f.at], &f.cells[2*f.at+1]
	first, second := 0, 0
	for budget := f.budget; budget > 0 && f.reaches(c); budget-- {
		cLess, cMore := f.children(c)
		old := f.data[c-1:]
		l := min(first, second)
		l += coder.Same(old[l:], b[l:])
		if l > floor {
			floor = l
			list = append(list, pair{l, uint32(f.pos) - c})
		}
		if l == len(b) {
			*less, *more = *cLess, *cMore
			return list
		}
		if old[l] < b[l] {
			*less = c
			less, c, first = cMore, *cMore, l
		} else {
			*more = c
			more, c, second = cLess, *cLess, l
		}
	}
	*less, *more = 0, 0
	return list
}

// oldest is search of the engines up to 1.4.
func (f *finder) oldest(n int, list []pair, want bool) []pair {
	b := f.data[f.pos : f.pos+n]
	key := binary.LittleEndian.Uint16(b)
	c := f.key2[key]
	f.key2[key] = uint32(f.pos) + 1
	less, more := f.children(uint32(f.pos) + 1)
	floor := 1
	budget := f.budget
	for {
		if f.engine == 104 {
			if budget--; budget == 0 || !f.reaches(c) {
				*less = c
				*more = c
				return list
			}
		} else if !f.reaches(c) {
			*less, *more = 0, 0
			return list
		}
		old := f.data[c-1:]
		if f.engine < 104 && f.engine != 3 && (old[0] != b[0] || old[1] != b[1]) {
			return list
		}
		l := 2
		if f.engine == 3 {
			l = 0
		}
		l += coder.Same(old[l:], b[l:])
		if want && l > floor {
			floor = l
			list = append(list, pair{l, uint32(f.pos) - c})
		}
		cLess, cMore := f.children(c)
		if l == n {
			*less = *cLess
			*more = *cMore
			return list
		}
		if old[l] < b[l] {
			*less = c
			less, c = cMore, *cMore
		} else {
			*more = c
			more, c = cLess, *cLess
		}
		if f.engine < 104 {
			if budget--; budget == 0 {
				return list
			}
		}
	}
}
