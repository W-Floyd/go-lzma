// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import (
	"encoding/binary"
	"math/bits"
	"unsafe"
)

// Pair is a match that a finder found.
type Pair struct{ N, Dist uint32 } // Dist is the distance less 1

// Chain and Tree are most of the time of an encoder, so they do without bounds checks, and get all
// they need as arguments, as it takes longer to read it from memory.
//
// now stands for pos in tables. What is less by n stands for n bytes before, but 0 for nothing, and
// what is more than dict back is too far. next has an entry for a chain, or two for a tree, for each
// of the last ring positions, which must be more than dict or all that there are. at is that of pos.
// So what is no more than dict back is in data, and has its place in next.
//
// The last depth positions are looked at, and limit bytes, which must be there.

// Chain puts pos before c, which is the last one with the same hash, and adds to list what is
// longer than best.
func Chain(data []byte, next []uint32, pos, at, ring int, now, dict, c uint32, depth, limit, best int, list []Pair) []Pair {
	_, _ = data[pos:pos+limit], next[:ring]
	next[at] = c
	cur := unsafe.Pointer(&data[pos])
	links := unsafe.Pointer(&next[0])
	if best >= limit {
		return list
	}
	first, last := load8(cur, 0), load8(cur, best)
	for k := depth; k > 0 && c != 0; k-- {
		back := int(now - c)
		if uint32(back) > dict {
			break
		}
		old := unsafe.Add(cur, -back)
		i := at - back
		i += ring & (i >> (bits.UintSize - 1))
		c = *(*uint32)(unsafe.Add(links, i*4))
		if load8(old, best) != last || load8(old, 0) != first {
			continue
		}
		if n := same(old, cur, 1, limit); n > best {
			best = n
			list = append(list, Pair{uint32(n), uint32(back - 1)})
			if n == limit {
				break
			}
			last = load8(cur, best)
		}
	}
	return list
}

// Tree makes pos the root of the tree whose root was c, and adds to list what is longer than best.
func Tree(data []byte, next []uint32, pos, at, ring int, now, dict, c uint32, depth, limit, best int, list []Pair) []Pair {
	_, _ = data[pos:pos+limit], next[:2*ring]
	cur := unsafe.Pointer(&data[pos])
	links := unsafe.Pointer(&next[0])
	smaller := (*uint32)(unsafe.Add(links, at*8))
	greater := (*uint32)(unsafe.Add(links, at*8+4))
	lenS, lenG := 0, 0
	for k := depth; k > 0 && c != 0; k-- {
		back := int(now - c)
		if uint32(back) > dict {
			break
		}
		i := at - back
		if i < 0 {
			i += ring
		}
		n := min(lenS, lenG)
		children := (*[2]uint32)(unsafe.Add(links, i*8))
		old := unsafe.Add(cur, -back)
		a, b := load8(old, n), load8(cur, n)
		if a == b {
			n = same(old, cur, n+1, limit)
			if n > best {
				best = n
				list = append(list, Pair{uint32(n), uint32(back - 1)})
			}
			if n >= limit {
				*smaller, *greater = children[0], children[1]
				return list
			}
			a, b = load8(old, n), load8(cur, n)
		}
		if a < b {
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

// same goes on from n to where a and b differ, or to limit.
func same(a, b unsafe.Pointer, n, limit int) int {
	for ; n+8 <= limit; n += 8 {
		if x := load64(a, n) ^ load64(b, n); x != 0 {
			return n + bits.TrailingZeros64(x)/8
		}
	}
	for n < limit && load8(a, n) == load8(b, n) {
		n++
	}
	return n
}

func load8(p unsafe.Pointer, n int) byte { return *(*byte)(unsafe.Add(p, n)) }

func load64(p unsafe.Pointer, n int) uint64 {
	return binary.LittleEndian.Uint64((*[8]byte)(unsafe.Add(p, n))[:])
}
