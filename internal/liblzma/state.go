// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"unsafe"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

const cellSize = int64(unsafe.Sizeof(cell{}))

// ErrState means that a state is damaged, or is from other options.
var ErrState = errors.New("lzma: bad encoder state")

// The format is in lzma/STATE.md.
const (
	stateVersion = 1
	stateHeader  = 50

	leastProb  = 31 // what probabilities can get to
	mostProb   = coder.ModelTotal - leastProb
	leastRange = coder.MinRange
	mostPrice  = 1<<12 - 1 // more than any
)

// probs calls do with all probabilities that the options use.
func (e *encoder) probs(do func([]uint16)) {
	m, used := &e.Model, 1<<e.Options.Props.PB
	for i := range m.IsMatch {
		do(m.IsMatch[i][:used])
	}
	do(m.IsRep[:])
	do(m.IsRep0[:])
	do(m.IsRep1[:])
	do(m.IsRep2[:])
	for i := range m.IsRep0Long {
		do(m.IsRep0Long[i][:used])
	}
	for i := range m.Slot {
		do(m.Slot[i][:])
	}
	do(m.Special[:])
	do(m.Align[:])
	for _, l := range []*coder.LenModel{&m.MatchLen, &m.RepLen} {
		do(l.Choice[:])
		for i := range used {
			do(l.Low[i][:])
		}
		for i := range used {
			do(l.Mid[i][:])
		}
		do(l.High[:])
	}
	do(m.Lit)
}

// prices calls do with all prices that the options use.
func (n *normal) prices(do func([]uint32)) {
	for _, l := range []*lengths{&n.matchLen, &n.repLen} {
		for i := range 1 << n.Options.Props.PB {
			do(l.prices[i][coder.MinMatch : n.Options.Nice+1])
		}
	}
	for i := range n.slots {
		do(n.slots[i][:])
	}
	for i := range n.near {
		do(n.near[i][:])
	}
	do(n.align[:])
}

// StateLen is the length of a state.
func (o *Options) StateLen() int {
	used := 1 << o.Props.PB
	lens := 2 + 2*8*used + 256
	n := 2*coder.States*used + 4*coder.States + coder.LenStates*64 + 115 + 16 + 2*lens + 0x300<<(o.Props.LC+o.Props.LP)
	if o.Normal {
		n += 2*used*(1+o.Nice-1) + coder.LenStates*(64+nearDists) + 16
	}
	return stateHeader + 2*n + 4
}

func (o *Options) mode() byte {
	if o.Normal {
		return 1
	}
	return 0
}

func (e *encoder) state(pos int64) []byte {
	le := binary.LittleEndian
	b := make([]byte, 0, e.Options.StateLen())
	b = append(b, stateVersion, e.Options.Props.Byte(), e.mode(), e.State)
	b = le.AppendUint16(b, uint16(e.Options.Nice))
	matches, far := 0, 0
	if n := e.normal; n != nil {
		// The counters do not matter once the prices are stale.
		if matches = n.matches; n.stale {
			matches = staleAfter
		}
		if far = n.farMatches; n.stale2 {
			far = staleAfter2
		}
	}
	b = append(b, byte(matches), byte(far))
	b = le.AppendUint64(b, uint64(pos))
	for _, d := range e.Reps {
		b = le.AppendUint32(b, d)
	}
	r := e.RangeEncoder.State()
	b = le.AppendUint64(b, r.Low)
	b = le.AppendUint32(b, r.Range)
	b = le.AppendUint32(b, uint32(r.Held))
	b = le.AppendUint16(b, uint16(r.Cache))
	e.probs(func(p []uint16) {
		for _, v := range p {
			b = le.AppendUint16(b, v)
		}
	})
	if n := e.normal; n != nil {
		for _, l := range []*lengths{&n.matchLen, &n.repLen} {
			for _, v := range l.left[:1<<e.Options.Props.PB] {
				b = le.AppendUint16(b, uint16(v))
			}
		}
		n.prices(func(p []uint32) {
			for _, v := range p {
				b = le.AppendUint16(b, uint16(v))
			}
		})
	}
	return le.AppendUint32(b, crc32.ChecksumIEEE(b))
}

// setState is the reverse of state. If it fails, the encoder needs a reset.
func (e *encoder) setState(b []byte, pos int64) error {
	le := binary.LittleEndian
	if len(b) != e.Options.StateLen() || b[0] != stateVersion || b[1] != e.Options.Props.Byte() ||
		b[2] != e.mode() || int(le.Uint16(b[4:])) != e.Options.Nice || le.Uint64(b[8:]) != uint64(pos) ||
		le.Uint32(b[len(b)-4:]) != crc32.ChecksumIEEE(b[:len(b)-4]) {
		return ErrState
	}
	e.reset()
	matches, far := int(b[6]), int(b[7])
	e.State = b[3]
	ok := e.State < coder.States && (pos > 0 || e.State == 0)
	for i := range e.Reps {
		d := le.Uint32(b[16+4*i:])
		e.Reps[i] = d
		ok = ok && (d == 0 || int64(d) < min(pos, int64(e.Options.Dict)))
	}
	r := coder.RangeState{Low: le.Uint64(b[32:]), Range: le.Uint32(b[40:]), Held: uint64(le.Uint32(b[44:])), Cache: b[48]}
	ok = ok && r.Low < 1<<33 && r.Range >= leastRange && r.Held >= 1 && r.Held <= maxHeld && b[49] == 0
	if !ok {
		return ErrState
	}
	e.SetState(r)

	b = b[stateHeader:]
	next := func() (v uint16) {
		v, b = le.Uint16(b), b[2:]
		return v
	}
	e.probs(func(p []uint16) {
		for i := range p {
			p[i] = next()
			ok = ok && p[i] >= leastProb && p[i] <= mostProb
		}
	})
	n := e.normal
	if n == nil {
		if !ok || matches != 0 || far != 0 {
			return ErrState
		}
		return nil
	}
	ok = ok && matches <= staleAfter && far <= staleAfter2
	n.matches, n.stale = matches, matches == staleAfter
	n.farMatches, n.stale2 = far, far == staleAfter2
	for _, l := range []*lengths{&n.matchLen, &n.repLen} {
		for i := range 1 << e.Options.Props.PB {
			l.left[i] = int(next())
			ok = ok && l.left[i] >= 1 && l.left[i] <= n.counted
		}
	}
	n.prices(func(p []uint32) {
		for i := range p {
			p[i] = uint32(next())
			ok = ok && p[i] <= mostPrice
		}
	})
	if !ok {
		return ErrState
	}
	return nil
}
