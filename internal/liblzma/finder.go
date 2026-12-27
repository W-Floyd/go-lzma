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

type pair = coder.Pair

const (
	size2 = 1 << 10
	size3 = 1 << 16
)

// finder looks for matches at one position after the other.
type finder struct {
	kind  Finder
	data  []byte
	pos   int
	now   uint32 // what stands for pos in the tables: always more than dict, so that 0 is out of reach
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

	warm    bool // touch
	touched uint32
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
	o.Workers = 0
	return [2]any{o, mask}
}

// newFinder needs a ring of more than the greatest distance.
func newFinder(data []byte, o Options, ring int) *finder {
	f := &finder{kind: o.Finder, data: data, now: o.Dict + 1, dict: int(o.Dict), nice: o.Nice, depth: o.Depth}
	hashed := o.Finder.Hashed()
	f.mask = o.mask()
	if hashed > 2 {
		f.hash2 = make([]uint32, size2)
	}
	if hashed == 4 {
		f.hash3 = make([]uint32, size3)
	}
	f.main = make([]uint32, f.mask+1)
	f.ring = ring
	n := f.ring
	if f.kind.tree() {
		n *= 2
	}
	f.next = make([]uint32, n)
	// Smaller tables are in the caches anyway.
	f.warm = f.kind == BT4 && f.dict >= 1<<20
	return f
}

func (f *finder) step() {
	f.pos++
	if f.now++; f.now >= rebaseAt {
		f.rebase()
	}
	if f.at++; f.at == f.ring {
		f.at = 0
	}
}

// rebaseAt is where the numbers in the tables are made small again.
var rebaseAt uint32 = 1<<32 - 1

func (f *finder) rebase() {
	least := uint32(f.dict) + 1
	by := f.now - least
	for _, t := range [][]uint32{f.hash2, f.hash3, f.main, f.next} {
		for i, v := range t {
			t[i] = max(v, by) - by
		}
	}
	f.now = least
}

// forget is for other data from here on. All that is in the tables gets out of reach.
func (f *finder) forget() {
	if least := uint32(f.dict) + 1; f.now >= rebaseAt-least {
		clear(f.hash2)
		clear(f.hash3)
		clear(f.main)
		f.now = least
		return
	}
	f.now += uint32(f.dict)
}

// slot is where in next the entry of the position so far back is.
func (f *finder) slot(back uint32) int {
	i := f.at - int(back)
	if i < 0 {
		i += f.ring
	}
	return i
}

func (f *finder) reaches(q uint32) bool { return f.now-q <= uint32(f.dict) }

// old is where the data of q are.
func (f *finder) old(q uint32) int { return f.pos - int(f.now-q) }

// hash returns the hashes of the first bytes of b, as far as there are tables for them.
func (f *finder) hash(b []byte) (h2, h3, h uint32) {
	if f.kind == BT2 {
		return 0, 0, uint32(binary.LittleEndian.Uint16(b))
	}
	x := crc32.IEEETable[b[0]] ^ uint32(b[1])
	h2 = x & (size2 - 1)
	x ^= uint32(b[2]) << 8
	if f.kind == HC4 || f.kind == BT4 {
		h3 = x & (size3 - 1)
		x ^= crc32.IEEETable[b[3]] << 5
	}
	return h2, h3, x & f.mask
}

// enter puts pos into the tables, and returns what was there.
func (f *finder) enter() (q2, q3, q uint32) {
	b := f.data[f.pos:]
	now := f.now
	h2, h3, h := f.hash(b)
	if f.hash2 != nil {
		q2, f.hash2[h2] = f.hash2[h2], now
	}
	if f.hash3 != nil {
		q3, f.hash3[h3] = f.hash3[h3], now
	}
	q, f.main[h] = f.main[h], now
	if f.warm && len(b) >= far+4 {
		f.touch(b)
	}
	return q2, q3, q
}

// Positions ahead, for touch.
const near, far = 3, 12

// touch loads what the next searches begin with, which is seldom in a cache, so that they do not
// wait for one after the other. b is the data from pos on.
func (f *finder) touch(b []byte) {
	sum := f.main[f.hash4(b[far:])]
	if back := f.now - f.main[f.hash4(b[near:])]; back < uint32(f.dict)-far {
		sum += f.next[2*f.slot(back)]
		sum += uint32(f.data[f.pos-int(back)])
	}
	f.touched = sum
}

// hash4 is the main hash for 4 bytes.
func (f *finder) hash4(b []byte) uint32 {
	b = b[:4]
	return (crc32.IEEETable[b[0]] ^ uint32(b[1]) ^ uint32(b[2])<<8 ^ crc32.IEEETable[b[3]]<<5) & f.mask
}

// find appends the matches at pos to list, and returns the length of the longest, which can be
// more than in the list.
func (f *finder) find(list []pair) (_ []pair, longest int) {
	had := len(list)
	if len(f.data)-f.pos >= f.kind.Hashed() {
		q2, q3, q := f.enter()
		list = f.search(list, q2, q3, q)
		longest = f.longest(list[had:], f.pos)
	}
	f.step()
	return list, longest
}

// longest is the length of the longest of all matches at a position.
func (f *finder) longest(list []pair, pos int) int {
	if len(list) == 0 {
		return 0
	}
	last := list[len(list)-1]
	n := int(last.N)
	if n == f.nice {
		most := f.data[pos:min(len(f.data), pos+coder.MaxMatch)]
		n += coder.Same(f.data[pos-int(last.Dist)-1+n:], most[n:])
	}
	return n
}

// search is find for what enter returned.
func (f *finder) search(list []pair, q2, q3, q uint32) []pair {
	had := len(list)
	limit := min(f.nice, len(f.data)-f.pos)
	cur := f.data[f.pos:]
	best := 1
	switch f.kind {
	case HC3, BT3:
		best = 2
		if f.reaches(q2) && f.data[f.old(q2)] == cur[0] {
			best = coder.Same(f.data[f.old(q2):], cur[:limit])
			list = append(list, pair{N: uint32(best), Dist: f.now - q2 - 1})
		}
	case HC4, BT4:
		r := uint32(0)
		if f.reaches(q2) && f.data[f.old(q2)] == cur[0] {
			best, r = 2, q2
			list = append(list, pair{N: 2, Dist: f.now - q2 - 1})
		}
		if q3 != q2 && f.reaches(q3) && f.data[f.old(q3)] == cur[0] {
			best, r = 3, q3
			list = append(list, pair{N: 3, Dist: f.now - q3 - 1})
		}
		if r != 0 {
			best = coder.Same(f.data[f.old(r):], cur[:limit])
			list[len(list)-1].N = uint32(best)
		}
	}
	if len(list) > had && best == limit {
		f.insert(q, limit)
		return list
	}
	if f.kind == HC4 || f.kind == BT4 {
		best = max(best, 3)
	}
	if f.kind.tree() {
		return f.tree(q, limit, best, list)
	}
	return f.chain(q, limit, best, list)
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
	return coder.Chain(f.data, f.next, f.pos, f.at, f.ring, f.now, uint32(f.dict), c, f.depth, limit, best, list)
}

func (f *finder) tree(c uint32, limit, best int, list []pair) []pair {
	return coder.Tree(f.data, f.next, f.pos, f.at, f.ring, f.now, uint32(f.dict), c, f.depth, limit, best, list)
}
