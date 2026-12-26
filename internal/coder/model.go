// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package coder turns LZMA's bits into packets and packets into bits. Which packets to
// use is up to the packages of the programs.
package coder

import "math/bits"

const (
	States     = 12
	PosStates  = 16
	LenStates  = 4 // of distance slots, by length
	MinMatch   = 2
	MaxMatch   = 273
	ModelTotal = 1 << 11 // probabilities are of so much
	moveBits   = 5
	top        = 1 << 24

	StartModel = 4 // the first distance slot with modelled bits below it
	EndModel   = 14
	AlignBits  = 4

	// Marker is the distance, less 1, that ends a stream.
	Marker = 1<<32 - 1
)

// Props are what a stream's first byte says.
type Props struct{ LC, LP, PB int }

func (p Props) Byte() byte { return byte((p.PB*5+p.LP)*9 + p.LC) }

// ParseProps is the reverse of Byte.
func ParseProps(b byte) (p Props, ok bool) {
	if b >= 9*5*5 {
		return p, false
	}
	return Props{LC: int(b) % 9, LP: int(b) / 9 % 5, PB: int(b) / 45}, true
}

func (p Props) Valid() bool {
	return p.LC >= 0 && p.LC <= 8 && p.LP >= 0 && p.LP <= 4 && p.PB >= 0 && p.PB <= 4
}

// Kind says what a packet is.
type Kind uint8

const (
	Literal Kind = iota
	Match
	ShortRep // one byte at the last distance
	Rep0
	Rep1
	Rep2
	Rep3
	End // the end marker
)

// Packet is a step of a stream.
type Packet struct {
	Dist uint32 // the distance less 1, but for Literal
	Len  uint16
	Kind Kind
}

// LenModel has the probabilities of match lengths.
type LenModel struct {
	Choice [2]uint16
	Low    [PosStates][8]uint16
	Mid    [PosStates][8]uint16
	High   [256]uint16
}

// Model has all probabilities.
type Model struct {
	IsMatch    [States][PosStates]uint16
	IsRep      [States]uint16
	IsRep0     [States]uint16 // 0 is the last distance
	IsRep1     [States]uint16
	IsRep2     [States]uint16
	IsRep0Long [States][PosStates]uint16
	Slot       [LenStates][64]uint16
	Special    [115]uint16 // the bits below slots 4 to 13, each tree at SpecialBase
	Align      [1 << AlignBits]uint16
	MatchLen   LenModel
	RepLen     LenModel
	Lit        []uint16 // 0x300 for each context
}

func fill(p []uint16) {
	for i := range p {
		p[i] = ModelTotal / 2
	}
}

func (l *LenModel) reset() {
	fill(l.Choice[:])
	for i := range l.Low {
		fill(l.Low[i][:])
		fill(l.Mid[i][:])
	}
	fill(l.High[:])
}

func (m *Model) Reset(p Props) {
	for i := range m.IsMatch {
		fill(m.IsMatch[i][:])
		fill(m.IsRep0Long[i][:])
	}
	fill(m.IsRep[:])
	fill(m.IsRep0[:])
	fill(m.IsRep1[:])
	fill(m.IsRep2[:])
	for i := range m.Slot {
		fill(m.Slot[i][:])
	}
	fill(m.Special[:])
	fill(m.Align[:])
	m.MatchLen.reset()
	m.RepLen.reset()
	n := 0x300 << (p.LC + p.LP)
	if cap(m.Lit) < n {
		m.Lit = make([]uint16, n)
	}
	m.Lit = m.Lit[:n]
	fill(m.Lit)
}

// Literal returns the probabilities for a literal at pos after the byte prev.
func (m *Model) Literal(p Props, pos uint32, prev byte) *[0x300]uint16 {
	ctx := pos&(1<<p.LP-1)<<p.LC | uint32(prev)>>(8-p.LC)
	return (*[0x300]uint16)(m.Lit[ctx*0x300:])
}

// Slot is the distance slot of a distance less 1.
func Slot(dist uint32) uint32 {
	if dist < 4 {
		return dist
	}
	n := uint32(31 - bits.LeadingZeros32(dist))
	return n<<1 | dist>>(n-1)&1
}

// SlotBase is the least distance, less 1, of a slot from StartModel on, and how many bits
// are below it.
func SlotBase(slot uint32) (base uint32, below uint32) {
	below = slot>>1 - 1
	return (2 | slot&1) << below, below
}

// LenState is the index into Slot for a length.
func LenState(n uint32) uint32 { return min(n, MinMatch+LenStates-1) - MinMatch }

// The state after each kind of packet.

func AfterLiteral(s uint8) uint8 {
	switch {
	case s < 4:
		return 0
	case s < 10:
		return s - 3
	}
	return s - 6
}

func AfterMatch(s uint8) uint8 {
	if s < 7 {
		return 7
	}
	return 10
}

func AfterRep(s uint8) uint8 {
	if s < 7 {
		return 8
	}
	return 11
}

func AfterShortRep(s uint8) uint8 {
	if s < 7 {
		return 9
	}
	return 11
}
