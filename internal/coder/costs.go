// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import "math/bits"

// Costs has what a bit costs, by its probability. Encoders differ in that.
type Costs struct {
	zero, one [ModelTotal]uint16
	Direct    uint32 // of a bit without a model
	Infinity  uint32
}

func newCosts(direct, infinity uint32, zero, one func(p uint32) uint32) *Costs {
	c := &Costs{Direct: direct, Infinity: infinity}
	// Probabilities stay between 31 and 2017.
	for p := uint32(4); p < ModelTotal-4; p++ {
		c.zero[p], c.one[p] = uint16(zero(p)), uint16(one(p))
	}
	return c
}

// squared computes prices by squaring.
func squared(v uint32, times int, from uint32) uint32 {
	b := uint32(0)
	for range times {
		v *= v
		b *= 2
		for ; v >= 1<<16; v >>= 1 {
			b++
		}
	}
	return from - b
}

// straight goes in straight lines between the powers of 2.
func straight(i uint32) uint32 {
	k := uint32(bits.Len32(i) - 1)
	return 64*(8-k) + 64*(2<<k-i)>>k
}

var (
	// Costs16 are those of the LZMA SDK from 4.58 on, in 1/16 bits.
	Costs16 = newCosts(16, 1<<30,
		func(p uint32) uint32 { return squared(p>>4<<4+8, 4, 161) },
		func(p uint32) uint32 { return squared((p^2047)>>4<<4+8, 4, 161) })
	// CostsOld are those of the SDK before, in 1/64 bits.
	CostsOld = newCosts(64, 1<<28-1,
		func(p uint32) uint32 { return straight(p >> 2) },
		func(p uint32) uint32 { return straight((ModelTotal - p) >> 2) })
	// CostsLzip are those of lzip from 1.14 on.
	CostsLzip = newCosts(64, 1<<28-1,
		func(p uint32) uint32 { return squared(p>>2<<2+2, 6, 689) },
		func(p uint32) uint32 { return squared((ModelTotal-p)>>2<<2+2, 6, 689) })
)

func (c *Costs) Zero(p uint16) uint32 { return uint32(c.zero[p&(ModelTotal-1)]) }
func (c *Costs) One(p uint16) uint32  { return uint32(c.one[p&(ModelTotal-1)]) }

func (c *Costs) Bit(p uint16, bit uint32) uint32 {
	if bit == 0 {
		return c.Zero(p)
	}
	return c.One(p)
}

// Tree is for the lowest n bits of v, as RangeEncoder.Tree writes them.
func (c *Costs) Tree(p []uint16, v, n uint32) (sum uint32) {
	for v |= 1 << n; v > 1; v >>= 1 {
		sum += c.Bit(p[v>>1], v&1)
	}
	return sum
}

// Reverse is for the lowest n bits of v, as RangeEncoder.Reverse writes them.
func (c *Costs) Reverse(p []uint16, v, n uint32) (sum uint32) {
	m := uint32(1)
	for ; n > 0; n-- {
		sum += c.Bit(p[m], v&1)
		m = m<<1 | v&1
		v >>= 1
	}
	return sum
}

// Matched is for a literal in the states behind matches.
func (c *Costs) Matched(p *[0x300]uint16, b, match byte) (sum uint32) {
	sym, offs, mb := uint32(b)|0x100, uint32(0x100), uint32(match)
	for sym < 0x10000 {
		mb <<= 1
		sum += c.Bit(p[offs+mb&offs+sym>>8], sym>>7&1)
		sym <<= 1
		offs &= ^(mb ^ sym)
	}
	return sum
}

// Literal is without the bit that says it is one.
func (c *Costs) Literal(p *[0x300]uint16, state, b, match byte) uint32 {
	if state < 7 {
		return c.Tree(p[:], uint32(b), 8)
	}
	return c.Matched(p, b, match)
}

// Lengths sets into[n] for the lengths n from MinMatch to most, with the bits that choose the
// tree.
func (c *Costs) Lengths(l *LenModel, into []uint32, posState uint32, most int) {
	low, high := c.Zero(l.Choice[0]), c.One(l.Choice[0])
	mid := high + c.Zero(l.Choice[1])
	high += c.One(l.Choice[1])
	for n := MinMatch; n <= most; n++ {
		switch v := uint32(n - MinMatch); {
		case v < 8:
			into[n] = low + c.Tree(l.Low[posState][:], v, 3)
		case v < 16:
			into[n] = mid + c.Tree(l.Mid[posState][:], v-8, 3)
		default:
			into[n] = high + c.Tree(l.High[:], v-16, 8)
		}
	}
}

// Distances computes what the slots of distances cost, with the bits without a model, and
// all of the distances less 1 below 128, by LenState.
func (c *Costs) Distances(m *Model, slots *[LenStates][64]uint32, near *[LenStates][128]uint32) {
	for j := range slots {
		for s := range uint32(64) {
			cost := c.Tree(m.Slot[j][:], s, 6)
			if s >= EndModel {
				cost += c.Direct * (s/2 - 5)
			}
			slots[j][s] = cost
		}
	}
	for d := range uint32(128) {
		slot, low := Slot(d), uint32(0)
		if slot >= StartModel {
			base, below := SlotBase(slot)
			low = c.Reverse(m.Special[base-slot:], d-base, below)
		}
		for j := range near {
			near[j][d] = slots[j][slot] + low
		}
	}
}

// Aligns computes what the last bits of far distances cost.
func (c *Costs) Aligns(m *Model, into *[16]uint32) {
	for i := range into {
		into[i] = c.Reverse(m.Align[:], uint32(i), AlignBits)
	}
}
