// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package sdk

import (
	"encoding/binary"
	"hash/crc32"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

type pair struct{ n, dist uint32 } // dist is the distance less 1

const (
	size2   = 1 << 10
	size3   = 1 << 16
	bigMask = 1<<24 - 1
)

// finder looks for matches at one position after the other. Positions in the tables are
// from 1 on, and 0 is none.
type finder struct {
	data   []byte
	pos    int
	dict   int
	fb     int
	cut    int
	hashed int // bytes
	tree   bool
	// threaded has the matches of the finder with two threads.
	threaded bool
	big      bool // it uses another hash

	hash2, hash3, main []uint32
	mask               uint32

	// next has for each position the one before with the same hash, or for trees the
	// two children, lower and higher.
	next []uint32
	ring int
	at   int // pos modulo ring

	list []pair

	oldRules bool // before 4.49
	window   *window
}

// spread is a mask for the bits up to the highest of x.
func spread(x uint32) uint32 {
	for i := 1; i < 32; i *= 2 {
		x |= x >> i
	}
	return x
}

func (o *Options) mask(size uint32) uint32 {
	x := spread(max(size, 1)-1) >> 1
	if x >= 1<<24 {
		if o.Hash == 3 {
			x = bigMask
		} else {
			x >>= 1
		}
	}
	x |= 0xffff
	if o.Hash == 5 {
		x |= 0x3ffff
	}
	return x
}

// hash has the mask of the main hash, and says if it is the one for big tables of the finder
// with threads.
func (o *Options) hash(threaded bool) (mask uint32, big bool) {
	if o.Hash == 2 {
		return 1<<16 - 1, false
	}
	size := o.Dict
	if o.Release >= 1701 && o.DataSize >= 0 {
		size = uint32(min(int64(size), o.DataSize))
	}
	mask = o.mask(size)
	switch {
	case !threaded || o.Hash == 3 && o.Release < 2102:
		return mask, false
	case o.Release >= 1701:
		return mask, mask >= bigMask
	}
	return mask, o.Dict > 1<<24
}

// Class is all that the output for data of a size depends on, but for them. It is comparable.
func (o Options) Class(size int) any {
	type class struct {
		Options
		mask uint32
		big  bool
	}
	c := class{Options: o}
	c.Threaded = o.Threaded && o.Tree && o.Normal
	if o.Release >= 434 {
		c.mask, c.big = o.hash(c.Threaded)
		c.More = false
	}
	for _, r := range []int{0, 430, 434, 449, 458, 459, 1806} {
		if o.Release >= r {
			c.Release = r
		}
	}
	c.DataSize = 0
	c.Dict = uint32(min(uint64(o.Dict), uint64(size)))
	return c
}

func newFinder(data []byte, o Options) *finder {
	f := &finder{
		data: data, dict: int(o.Dict), fb: o.FB, cut: o.Cut, hashed: o.Hash, tree: o.Tree,
		threaded: o.Threaded && o.Tree && o.Normal,
	}
	if o.Release >= 2103 && (o.Dict == 2<<30 || o.Dict == 3<<30) {
		f.dict--
	}
	f.oldRules = o.Release < 449
	f.mask, f.big = o.hash(f.threaded)
	if o.Hash > 2 {
		f.hash2 = make([]uint32, size2)
	}
	if o.Hash >= 4 {
		f.hash3 = make([]uint32, size3)
	}
	f.main = make([]uint32, uint64(f.mask)+1)
	f.ring = min(f.dict, len(data)) + 1
	n := f.ring
	if f.tree {
		n *= 2
	}
	f.next = make([]uint32, n)
	f.list = make([]pair, 0, coder.MaxMatch+3)
	return f
}

func (f *finder) step() {
	f.pos++
	if f.window != nil {
		f.window.step(f.pos)
	}
	if f.at++; f.at == f.ring {
		f.at = 0
	}
}

func (f *finder) reaches(q uint32) bool { return q != 0 && f.pos-int(q)+1 <= f.dict }

// slot is where in next the entry of q, a position from 1 on, is.
func (f *finder) slot(q uint32) int {
	i := f.at - (f.pos - int(q) + 1)
	if i < 0 {
		i += f.ring
	}
	return i
}

// enter puts pos into the main table and returns what was there.
func (f *finder) enter() (q uint32) {
	b := f.data[f.pos:]
	var h uint32
	switch {
	case f.hashed == 2:
		h = uint32(binary.LittleEndian.Uint16(b))
	case f.big && f.hashed == 3:
		h = uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16
	case f.big:
		h = crc32.IEEETable[b[0]] ^ (uint32(b[1]) | uint32(b[2])<<8 | uint32(b[3])<<16)
		if f.hashed == 5 {
			h ^= crc32.IEEETable[b[4]] << 5
		}
	default:
		h = crc32.IEEETable[b[0]] ^ uint32(b[1]) ^ uint32(b[2])<<8
		if f.hashed >= 4 {
			h ^= crc32.IEEETable[b[3]] << 5
		}
		if f.hashed == 5 {
			h ^= crc32.IEEETable[b[4]] << 10
		}
	}
	h &= f.mask
	q, f.main[h] = f.main[h], uint32(f.pos)+1
	return q
}

// near puts pos into the small tables, as far as there are bytes, and returns what was there.
func (f *finder) near(avail int) (q2, q3 uint32) {
	if f.hash2 == nil || avail < 2 {
		return 0, 0
	}
	b := f.data[f.pos:]
	now := uint32(f.pos) + 1
	x := crc32.IEEETable[b[0]] ^ uint32(b[1])
	h := x & (size2 - 1)
	q2, f.hash2[h] = f.hash2[h], now
	if f.hash3 != nil && avail >= 3 {
		h = (x ^ uint32(b[2])<<8) & (size3 - 1)
		q3, f.hash3[h] = f.hash3[h], now
	}
	return q2, q3
}

// find returns the matches at pos, and the length of the longest, which can be more than in
// the list.
func (f *finder) find() (list []pair, longest int) {
	avail := len(f.data) - f.pos
	limit := min(f.fb, avail)
	list = f.list[:0]
	if f.threaded {
		list = f.findThreaded(avail, limit)
	} else if f.oldRules {
		if avail >= max(f.hashed, 3) {
			list = f.findOld(limit)
		}
	} else if limit >= f.hashed {
		list = f.findSingle(limit)
	}
	cur := f.data[f.pos:]
	f.step()
	if len(list) == 0 {
		return list, 0
	}
	last := list[len(list)-1]
	longest = int(last.n)
	if longest == f.fb {
		most := cur[:min(coder.MaxMatch, avail)]
		longest += coder.Same(f.data[f.pos-1-int(last.dist)-1+longest:], most[longest:])
	}
	return list, longest
}

func (f *finder) findSingle(limit int) []pair {
	list := f.list[:0]
	cur := f.data[f.pos:]
	q2, q3 := f.near(limit)
	q := f.enter()
	best := f.hashed - 1
	r := uint32(0)
	if f.reaches(q2) && f.data[q2-1] == cur[0] {
		list = append(list, pair{2, uint32(f.pos) - q2})
		switch {
		case f.hashed == 3:
			r = q2
		case f.data[q2+1] == cur[2]:
			r = q2
		}
	}
	if r == 0 && f.reaches(q3) && f.data[q3-1] == cur[0] {
		list = append(list, pair{3, uint32(f.pos) - q3})
		r = q3
	}
	if r != 0 {
		n := coder.Same(f.data[r-1:], cur[:limit])
		list[len(list)-1].n = uint32(n)
		best = max(best, n)
		if n == limit {
			f.insert(q, limit)
			return list
		}
	}
	if f.tree {
		return f.descend(q, limit, best, list)
	}
	return f.chain(q, limit, best, list)
}

// findOld is findSingle of 4.34 to 4.43.
func (f *finder) findOld(limit int) []pair {
	list := f.list[:0]
	cur := f.data[f.pos:]
	q2, q3 := f.near(limit)
	q := f.enter()
	best, r := 1, uint32(0)
	if f.hashed == 2 {
		if f.reaches(q) && f.data[q+1] != cur[2] {
			list = append(list, pair{2, uint32(f.pos) - q})
			best = 2
		}
	} else if f.reaches(q2) && f.data[q2-1] == cur[0] {
		list = append(list, pair{2, uint32(f.pos) - q2})
		best, r = 2, q2
	}
	if f.reaches(q3) && f.data[q3-1] == cur[0] {
		if q3 == q2 {
			list = list[:0]
		}
		list = append(list, pair{3, uint32(f.pos) - q3})
		best, r = 3, q3
	}
	if r != 0 && r == q {
		list = list[:len(list)-1]
		best = 1
	}
	if f.tree {
		return f.descend(q, limit, best, list)
	}
	return f.chain(q, limit, best, list)
}

func (f *finder) findThreaded(avail, limit int) []pair {
	// The list has room before it for what is near.
	const room = 2
	list := f.list[:room]
	if avail >= f.hashed {
		list = f.descend(f.enter(), limit, f.hashed-1, list)
	}
	q2, q3 := f.near(avail)
	far := list[room:]
	if f.hashed == 2 || len(far) == 0 && avail < 4 {
		return far
	}
	cur := f.data[f.pos:]
	usable := func(q uint32) bool {
		if q == 0 || f.data[q-1] != cur[0] {
			return false
		}
		if len(far) == 0 {
			return f.reaches(q)
		}
		return uint32(f.pos)-q < far[0].dist
	}
	var before [room]pair
	n := 0
	long := func(q uint32) uint32 {
		if f.hashed == 5 && f.data[q+2] == cur[3] {
			return 4
		}
		return 3
	}
	three := false
	if usable(q2) {
		before[0] = pair{2, uint32(f.pos) - q2}
		n = 1
		if f.hashed > 3 && f.data[q2+1] == cur[2] {
			before[0].n = long(q2)
			three = true
		}
	}
	if !three && usable(q3) {
		before[n] = pair{long(q3), uint32(f.pos) - q3}
		n++
	}
	copy(list[room-n:], before[:n])
	return list[room-n:]
}

// skip goes on by n without a search.
func (f *finder) skip(n int) {
	for ; n > 0; n-- {
		avail := len(f.data) - f.pos
		if f.threaded || avail >= f.hashed {
			f.near(avail)
		}
		if avail >= f.hashed && !(f.oldRules && avail < 3) {
			f.insert(f.enter(), min(f.fb, avail))
		}
		f.step()
	}
}

func (f *finder) insert(q uint32, limit int) {
	if f.tree {
		f.descend(q, limit, coder.MaxMatch, nil)
	} else {
		f.next[f.at] = q
	}
}

func (f *finder) chain(c uint32, limit, best int, list []pair) []pair {
	f.next[f.at] = c
	cur := f.data[f.pos : f.pos+limit]
	for cut := f.cut; cut > 0 && f.reaches(c); cut-- {
		old := f.data[c-1:]
		if old[best] == cur[best] {
			if n := coder.Same(old, cur); n > best {
				best = n
				list = append(list, pair{uint32(n), uint32(f.pos) - c})
				if n == limit {
					break
				}
			}
		}
		c = f.next[f.slot(c)]
	}
	return list
}

func (f *finder) descend(c uint32, limit, best int, list []pair) []pair {
	cur := f.data[f.pos : f.pos+limit]
	smaller, greater := &f.next[2*f.at], &f.next[2*f.at+1]
	lenS, lenG := 0, 0
	for cut := f.cut; cut > 0 && f.reaches(c); cut-- {
		i := 2 * f.slot(c)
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
