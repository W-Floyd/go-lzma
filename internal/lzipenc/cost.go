// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzipenc

import (
	"math/bits"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

// infinity is more than what any way costs, but a sum with it does not overflow.
const infinity = 0x0fffffff

// table has what a bit costs, 64 for one with even chances, by its probability / 4.
type table [512]uint32

var newTable = func() *table {
	t := new(table)
	for i := range t {
		v, b := uint32(4*i+2), uint32(0)
		for range 6 {
			v *= v
			b *= 2
			for ; v >= 1<<16; v >>= 1 {
				b++
			}
		}
		t[i] = 689 - b
	}
	return t
}()

var oldTable = func() *table {
	t := new(table)
	for i := uint32(1); i < 512; i++ {
		k := uint32(bits.Len32(i) - 1)
		t[i] = 64*(8-k) + 64*(2<<k-i)>>k
	}
	return t
}()

func (t *table) zero(p uint16) uint32 { return t[p>>2&511] }
func (t *table) one(p uint16) uint32  { return t[(coder.ModelTotal-p)>>2&511] }

func (t *table) bit(p uint16, bit uint32) uint32 {
	if bit == 0 {
		return t.zero(p)
	}
	return t.one(p)
}

func (t *table) tree(p []uint16, v, n uint32) (sum uint32) {
	for v |= 1 << n; v > 1; v >>= 1 {
		sum += t.bit(p[v>>1], v&1)
	}
	return sum
}

func (t *table) reverse(p []uint16, v, n uint32) (sum uint32) {
	m := uint32(1)
	for ; n > 0; n-- {
		sum += t.bit(p[m], v&1)
		m = m<<1 | v&1
		v >>= 1
	}
	return sum
}

func (t *table) matched(p *[0x300]uint16, b, match byte) (sum uint32) {
	sym, offs, mb := uint32(b)|0x100, uint32(0x100), uint32(match)
	for sym < 0x10000 {
		mb <<= 1
		sum += t.bit(p[offs+mb&offs+sym>>8], sym>>7&1)
		sym <<= 1
		offs &= ^(mb ^ sym)
	}
	return sum
}

func (t *table) literal(p *[0x300]uint16, state, b, match byte) uint32 {
	if state < 7 {
		return t.tree(p[:], uint32(b), 8)
	}
	return t.matched(p, b, match)
}

const posStates = 4

// lengths has the costs of the lengths of one coder. The last row is for high lengths, if
// they are shared.
type lengths struct {
	cost   [posStates][coder.MaxMatch + 1]uint32
	high   [coder.MaxMatch + 1]uint32
	left   [posStates]int // codings until they are computed again
	shared bool
	most   int // the length limit
}

const firstHigh = 18

func (l *lengths) of(n int, ps uint32) uint32 {
	if l.shared && n >= firstHigh {
		return l.high[n]
	}
	return l.cost[ps&(posStates-1)][n]
}

func (l *lengths) computeLow(t *table, m *coder.LenModel, ps uint32) {
	low, mid := t.zero(m.Choice[0]), t.one(m.Choice[0])+t.zero(m.Choice[1])
	for n := 2; n <= min(l.most, firstHigh-1); n++ {
		if n < 10 {
			l.cost[ps][n] = low + t.tree(m.Low[ps][:], uint32(n-2), 3)
		} else {
			l.cost[ps][n] = mid + t.tree(m.Mid[ps][:], uint32(n-10), 3)
		}
	}
	if !l.shared {
		l.computeHigh(t, m, &l.cost[ps])
	}
}

func (l *lengths) computeHigh(t *table, m *coder.LenModel, into *[coder.MaxMatch + 1]uint32) {
	high := t.one(m.Choice[0]) + t.one(m.Choice[1])
	for n := firstHigh; n <= l.most; n++ {
		into[n] = high + t.tree(m.High[:], uint32(n-firstHigh), 8)
	}
}
