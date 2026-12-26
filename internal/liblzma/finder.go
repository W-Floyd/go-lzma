// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"encoding/binary"
	"hash/crc32"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

// Finder is one of the match finders.
type Finder uint8

const (
	HC3 Finder = iota + 1
	HC4
	BT2
	BT3
	BT4
)

// Hashed is the number of bytes that it hashes.
func (f Finder) Hashed() int {
	switch f {
	case BT2:
		return 2
	case HC3, BT3:
		return 3
	}
	return 4
}

func (f Finder) tree() bool { return f >= BT2 }

type pair struct{ n, dist uint32 } // dist is the distance less 1

const (
	size2 = 1 << 10
	size3 = 1 << 16
)

// finder looks for matches at one position after the other. Positions in the tables are
// from 1 on, and 0 is none.
type finder struct {
	kind  Finder
	data  []byte
	pos   int
	dict  int
	nice  int
	depth int

	hash2, hash3, main []uint32
	mask               uint32

	// next has for each position the one before with the same hash, or for trees the
	// two children, lower and higher.
	next []uint32
	ring int
	at   int // pos modulo ring

	list []pair
}

// mask is that of the main hash.
func (o *Options) mask() uint32 {
	if o.Finder == BT2 {
		return 1<<16 - 1
	}
	x := o.Dict - 1
	x |= x >> 1
	x |= x >> 2
	x |= x >> 4
	x |= x >> 8
	x = x>>1 | 0xffff
	if x > 1<<24 {
		if o.Finder.Hashed() == 3 {
			return 1<<24 - 1
		}
		x >>= 1
	}
	return x
}

// Class is all that the output for data of a size depends on, but for them. It is comparable.
func (o Options) Class(size int) any {
	mask := o.mask()
	o.Dict = uint32(min(uint64(o.Dict), uint64(size)))
	o.OneByte = o.OneByte && !o.Normal
	o.Overflow = false // it is not known to happen
	return [2]any{o, mask}
}

func newFinder(data []byte, o Options) *finder {
	f := &finder{kind: o.Finder, data: data, dict: int(o.Dict), nice: o.Nice, depth: o.Depth}
	hashed := o.Finder.Hashed()
	f.mask = o.mask()
	if hashed > 2 {
		f.hash2 = make([]uint32, size2)
	}
	if hashed == 4 {
		f.hash3 = make([]uint32, size3)
	}
	f.main = make([]uint32, f.mask+1)
	f.ring = min(f.dict, len(data)) + 1
	n := f.ring
	if f.kind.tree() {
		n *= 2
	}
	f.next = make([]uint32, n)
	f.list = make([]pair, 0, coder.MaxMatch)
	return f
}

func (f *finder) step() {
	f.pos++
	if f.at++; f.at == f.ring {
		f.at = 0
	}
}

// slot is where in next the entry of q is.
func (f *finder) slot(q int) int {
	i := f.at - (f.pos - q)
	if i < 0 {
		i += f.ring
	}
	return i
}

func (f *finder) reaches(q uint32) bool { return q != 0 && f.pos-int(q)+1 <= f.dict }

// enter puts pos into the tables, and returns what was there.
func (f *finder) enter() (q2, q3, q uint32) {
	b := f.data[f.pos:]
	now := uint32(f.pos) + 1
	var h uint32
	switch f.kind {
	case BT2:
		h = uint32(binary.LittleEndian.Uint16(b))
	default:
		x := crc32.IEEETable[b[0]] ^ uint32(b[1])
		h2 := x & (size2 - 1)
		x ^= uint32(b[2]) << 8
		q2, f.hash2[h2] = f.hash2[h2], now
		if f.hash3 != nil {
			h3 := x & (size3 - 1)
			x ^= crc32.IEEETable[b[3]] << 5
			q3, f.hash3[h3] = f.hash3[h3], now
		}
		h = x & f.mask
	}
	q, f.main[h] = f.main[h], now
	return q2, q3, q
}

// find returns the matches at pos, and the length of the longest, which can be more than in
// the list.
func (f *finder) find() (list []pair, longest int) {
	list = f.list[:0]
	avail := len(f.data) - f.pos
	limit := min(f.nice, avail)
	if avail < f.kind.Hashed() {
		f.step()
		return list, 0
	}
	cur := f.data[f.pos:]
	q2, q3, q := f.enter()
	best := 1
	switch f.kind {
	case HC3, BT3:
		best = 2
		if f.reaches(q2) && f.data[q2-1] == cur[0] {
			best = coder.Same(f.data[q2-1:], cur[:limit])
			list = append(list, pair{uint32(best), uint32(f.pos) - q2})
		}
	case HC4, BT4:
		r := uint32(0)
		if f.reaches(q2) && f.data[q2-1] == cur[0] {
			best, r = 2, q2
			list = append(list, pair{2, uint32(f.pos) - q2})
		}
		if q3 != q2 && f.reaches(q3) && f.data[q3-1] == cur[0] {
			best, r = 3, q3
			list = append(list, pair{3, uint32(f.pos) - q3})
		}
		if r != 0 {
			best = coder.Same(f.data[r-1:], cur[:limit])
			list[len(list)-1].n = uint32(best)
		}
	}
	if len(list) > 0 && best == limit {
		f.insert(q, limit)
	} else {
		if f.kind == HC4 || f.kind == BT4 {
			best = max(best, 3)
		}
		if f.kind.tree() {
			list = f.tree(q, limit, best, list)
		} else {
			list = f.chain(q, limit, best, list)
		}
	}
	f.step()
	if len(list) == 0 {
		return list, 0
	}
	last := list[len(list)-1]
	longest = int(last.n)
	if longest == f.nice {
		most := cur[:min(coder.MaxMatch, avail)]
		longest += coder.Same(f.data[f.pos-1-int(last.dist)-1+longest:], most[longest:])
	}
	return list, longest
}

// skip goes on by n without a search.
func (f *finder) skip(n int) {
	for ; n > 0; n-- {
		avail := len(f.data) - f.pos
		if avail >= f.kind.Hashed() {
			_, _, q := f.enter()
			f.insert(q, min(f.nice, avail))
		}
		f.step()
	}
}

func (f *finder) insert(q uint32, limit int) {
	if f.kind.tree() {
		f.tree(q, limit, coder.MaxMatch, nil)
	} else {
		f.next[f.at] = q
	}
}

func (f *finder) chain(c uint32, limit, best int, list []pair) []pair {
	f.next[f.at] = c
	cur := f.data[f.pos : f.pos+limit]
	for k := f.depth; k > 0 && f.reaches(c); k-- {
		old := f.data[c-1:]
		if old[best] == f.data[f.pos+best] && old[0] == cur[0] {
			if n := coder.Same(old, cur); n > best {
				best = n
				list = append(list, pair{uint32(n), uint32(f.pos) - c})
				if n == limit {
					break
				}
			}
		}
		c = f.next[f.slot(int(c)-1)]
	}
	return list
}

func (f *finder) tree(c uint32, limit, best int, list []pair) []pair {
	cur := f.data[f.pos : f.pos+limit]
	smaller, greater := &f.next[2*f.at], &f.next[2*f.at+1]
	lenS, lenG := 0, 0
	for k := f.depth; k > 0 && f.reaches(c); k-- {
		i := 2 * f.slot(int(c)-1)
		children := f.next[i : i+2 : i+2]
		old := f.data[c-1:]
		n := min(lenS, lenG)
		if old[n] == cur[n] {
			n += coder.Same(old[n:], cur[n:])
			if n > best {
				best = n
				list = append(list, pair{uint32(n), uint32(f.pos) - c})
			}
			if n == limit {
				*smaller, *greater = children[0], children[1]
				return list
			}
		}
		if old[n] < cur[n] {
			*smaller = c
			smaller = &children[1]
			c, lenS = children[1], n
		} else {
			*greater = c
			greater = &children[0]
			c, lenG = children[0], n
		}
	}
	*smaller, *greater = 0, 0
	return list
}
