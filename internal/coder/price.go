// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

// Prices of bits in 1/16 bits, by their probability / 16. liblzma and the LZMA SDK use the
// same.
var bitPrice = func() (r [ModelTotal >> 4]uint8) {
	for i := range r {
		w, c := uint32(i*16+8), 0
		for range 4 {
			w *= w
			c *= 2
			for ; w >= 1<<16; w >>= 1 {
				c++
			}
		}
		r[i] = uint8(161 - c)
	}
	return r
}()

// DirectPrice is that of a bit without a model.
const DirectPrice = 16

// Infinity is more than any price.
const Infinity = 1 << 30

func Price0(p uint16) uint32 { return uint32(bitPrice[p>>4&127]) }
func Price1(p uint16) uint32 { return uint32(bitPrice[(p^(ModelTotal-1))>>4&127]) }

func Price(p uint16, bit uint32) uint32 {
	return uint32(bitPrice[(uint32(p)^-bit&(ModelTotal-1))>>4&127])
}

// TreePrice is that of the lowest n bits of v, as Tree writes them.
func TreePrice(p []uint16, v, n uint32) (sum uint32) {
	for v |= 1 << n; v > 1; v >>= 1 {
		sum += Price(p[v>>1], v&1)
	}
	return sum
}

// ReversePrice is that of the lowest n bits of v, as Reverse writes them.
func ReversePrice(p []uint16, v, n uint32) (sum uint32) {
	m := uint32(1)
	for ; n > 0; n-- {
		bit := v & 1
		v >>= 1
		sum += Price(p[m], bit)
		m = m<<1 | bit
	}
	return sum
}

// LiteralPrice is that of a literal, without the bit that says it is one.
func LiteralPrice(p *[0x300]uint16, state, b, match uint8) (sum uint32) {
	if state < 7 {
		v := uint32(b)
		return Price(p[1], v>>7) + Price(p[2|v>>7], v>>6&1) + Price(p[4|v>>6], v>>5&1) + Price(p[8|v>>5], v>>4&1) +
			Price(p[16|v>>4], v>>3&1) + Price(p[32|v>>3], v>>2&1) + Price(p[64|v>>2], v>>1&1) + Price(p[128|v>>1], v&1)
	}
	return MatchedPrice(p, b, match)
}

// MatchedPrice is LiteralPrice for the states behind matches.
func MatchedPrice(p *[0x300]uint16, b, match uint8) (sum uint32) {
	sym, offs, mb := uint32(b)|0x100, uint32(0x100), uint32(match)
	for sym < 0x10000 {
		mb <<= 1
		sum += Price(p[(offs+mb&offs+sym>>8)&0x3ff%0x300], sym>>7&1)
		sym <<= 1
		offs &= ^(mb ^ sym)
	}
	return sum
}

// LengthPrices sets into[n] to the price of the length n, with the bits that choose the
// tree, for n from MinMatch to most.
func (l *LenModel) LengthPrices(into []uint32, posState uint32, most int) {
	low, high := Price0(l.Choice[0]), Price1(l.Choice[0])
	mid := high + Price0(l.Choice[1])
	high += Price1(l.Choice[1])
	for n := MinMatch; n <= most; n++ {
		switch v := uint32(n - MinMatch); {
		case v < 8:
			into[n] = low + TreePrice(l.Low[posState][:], v, 3)
		case v < 16:
			into[n] = mid + TreePrice(l.Mid[posState][:], v-8, 3)
		default:
			into[n] = high + TreePrice(l.High[:], v-16, 8)
		}
	}
}
