// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

// RangeEncoder appends to Out.
type RangeEncoder struct {
	Out   []byte
	low   uint64
	rng   uint32
	cache byte
	held  uint64 // bytes that a carry may still change, with cache
}

// Init starts a new stream after what is in Out.
func (r *RangeEncoder) Init() { r.low, r.rng, r.cache, r.held = 0, 1<<32-1, 0, 1 }

// Pending is how many bytes Flush would append, but for one more if Late.
func (r *RangeEncoder) Pending() int { return int(r.held) + 4 }

// Held is how many bytes a carry may still change.
func (r *RangeEncoder) Held() uint64 { return r.held }

// MinRange is less than the range ever gets.
const MinRange = 1 << 17

// RangeState is all that the output depends on.
type RangeState struct {
	Low   uint64
	Range uint32
	Held  uint64
	Cache byte
}

func (r *RangeEncoder) State() RangeState {
	return RangeState{Low: r.low, Range: r.rng, Held: r.held, Cache: r.cache}
}

func (r *RangeEncoder) SetState(s RangeState) {
	r.low, r.rng, r.held, r.cache = s.Low, s.Range, s.Held, s.Cache
}

// Late says that a shift is due, which is not done until the next bit.
func (r *RangeEncoder) Late() bool { return r.rng < top }

// Shifts is how many bytes were moved out of the range since Init, with one that is due. Out
// must have been empty.
func (r *RangeEncoder) Shifts() int {
	n := len(r.Out) + int(r.held) - 1
	if r.Late() {
		n++
	}
	return n
}

func (r *RangeEncoder) normalize() {
	if r.rng < top {
		r.rng <<= 8
		r.shift()
	}
}

func (r *RangeEncoder) shift() {
	if r.low < 0xff000000 || r.low >= 1<<32 {
		carry := byte(r.low >> 32)
		r.Out = append(r.Out, r.cache+carry)
		for ; r.held > 1; r.held-- {
			r.Out = append(r.Out, 0xff+carry)
		}
		r.held = 0
		r.cache = byte(r.low >> 24)
	}
	r.held++
	r.low = r.low & 0xffffff << 8
}

// Flush ends the stream.
func (r *RangeEncoder) Flush() {
	r.normalize()
	for range 5 {
		r.shift()
	}
}

func (r *RangeEncoder) Bit(p *uint16, bit uint32) {
	r.normalize()
	v := uint32(*p)
	bound := r.rng >> 11 * v
	if bit == 0 {
		r.rng = bound
		*p = uint16(v + (ModelTotal-v)>>moveBits)
	} else {
		r.low += uint64(bound)
		r.rng -= bound
		*p = uint16(v - v>>moveBits)
	}
}

// Direct writes the lowest n bits of v, the highest first, without a model.
func (r *RangeEncoder) Direct(v uint32, n uint32) {
	for n > 0 {
		n--
		r.normalize()
		r.rng >>= 1
		if v>>n&1 != 0 {
			r.low += uint64(r.rng)
		}
	}
}

// Tree writes the lowest n bits of v, the highest first. p has 1<<n probabilities.
func (r *RangeEncoder) Tree(p []uint16, v uint32, n uint32) {
	m := uint32(1)
	for n > 0 {
		n--
		bit := v >> n & 1
		r.Bit(&p[m], bit)
		m = m<<1 | bit
	}
}

// Reverse writes the lowest n bits of v, the lowest first.
func (r *RangeEncoder) Reverse(p []uint16, v uint32, n uint32) {
	m := uint32(1)
	for ; n > 0; n-- {
		bit := v & 1
		v >>= 1
		r.Bit(&p[m], bit)
		m = m<<1 | bit
	}
}

// Encoder writes packets.
type Encoder struct {
	RangeEncoder
	Model
	Props Props
	State uint8
	Reps  [4]uint32 // distances less 1
}

// Reset makes the state that of the start, but for the range encoder.
func (e *Encoder) Reset(p Props) {
	e.Props, e.State, e.Reps = p, 0, [4]uint32{}
	e.Model.Reset(p)
}

func (e *Encoder) length(l *LenModel, n, posState uint32) {
	switch n -= MinMatch; {
	case n < 8:
		e.Bit(&l.Choice[0], 0)
		e.Tree(l.Low[posState][:], n, 3)
	case n < 16:
		e.Bit(&l.Choice[0], 1)
		e.Bit(&l.Choice[1], 0)
		e.Tree(l.Mid[posState][:], n-8, 3)
	default:
		e.Bit(&l.Choice[0], 1)
		e.Bit(&l.Choice[1], 1)
		e.Tree(l.High[:], n-16, 8)
	}
}

func (e *Encoder) literal(p *[0x300]uint16, b, match byte) {
	sym := uint32(b) | 0x100
	if e.State < 7 {
		m := uint32(1)
		for i := 7; i >= 0; i-- {
			bit := sym >> i & 1
			e.Bit(&p[m], bit)
			m = m<<1 | bit
		}
		return
	}
	offs, mb := uint32(0x100), uint32(match)
	for sym < 0x10000 {
		mb <<= 1
		e.Bit(&p[offs+mb&offs+sym>>8], sym>>7&1)
		sym <<= 1
		offs &= ^(mb ^ sym)
	}
}

// Put writes a packet for the bytes data[at:]. pos is what positions are counted from,
// for the contexts. The packet must be right for the data.
func (e *Encoder) Put(p Packet, data []byte, at int, pos uint32) {
	posState := pos & (1<<e.Props.PB - 1)
	s := e.State
	if p.Kind == Literal {
		e.Bit(&e.IsMatch[s][posState], 0)
		var prev, match byte
		if at > 0 {
			prev = data[at-1]
		}
		if s >= 7 {
			match = data[at-int(e.Reps[0])-1]
		}
		e.literal(e.Literal(e.Props, pos, prev), data[at], match)
		e.State = AfterLiteral(s)
		return
	}
	e.Bit(&e.IsMatch[s][posState], 1)
	if p.Kind == Match || p.Kind == End {
		e.match(p, posState)
		return
	}
	e.Bit(&e.IsRep[s], 1)
	switch p.Kind {
	case ShortRep:
		e.Bit(&e.IsRep0[s], 0)
		e.Bit(&e.IsRep0Long[s][posState], 0)
		e.State = AfterShortRep(s)
		return
	case Rep0:
		e.Bit(&e.IsRep0[s], 0)
		e.Bit(&e.IsRep0Long[s][posState], 1)
	case Rep1:
		e.Bit(&e.IsRep0[s], 1)
		e.Bit(&e.IsRep1[s], 0)
		e.Reps[0], e.Reps[1] = e.Reps[1], e.Reps[0]
	default:
		e.Bit(&e.IsRep0[s], 1)
		e.Bit(&e.IsRep1[s], 1)
		i := int(p.Kind - Rep0)
		e.Bit(&e.IsRep2[s], uint32(i-2))
		d := e.Reps[i]
		copy(e.Reps[1:], e.Reps[:i])
		e.Reps[0] = d
	}
	e.length(&e.RepLen, uint32(p.Len), posState)
	e.State = AfterRep(s)
}

func (e *Encoder) match(p Packet, posState uint32) {
	e.Bit(&e.IsRep[e.State], 0)
	n, dist := uint32(p.Len), p.Dist
	if p.Kind == End {
		dist = Marker
	}
	e.length(&e.MatchLen, n, posState)
	slot := Slot(dist)
	e.Tree(e.Slot[LenState(n)][:], slot, 6)
	if slot >= StartModel {
		base, below := SlotBase(slot)
		if slot < EndModel {
			e.Reverse(e.Special[base-slot:], dist-base, below)
		} else {
			e.Direct((dist-base)>>AlignBits, below-AlignBits)
			e.Reverse(e.Align[:], dist, AlignBits)
		}
	}
	e.Reps = [4]uint32{dist, e.Reps[0], e.Reps[1], e.Reps[2]}
	e.State = AfterMatch(e.State)
}
