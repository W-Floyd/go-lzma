// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import (
	"encoding/binary"
	"errors"
)

// ErrState means that the state of a decoder is damaged.
var ErrState = errors.New("lzma: bad decoder state")

// Each calls do with all probabilities that p uses.
func (m *Model) Each(p Props, do func([]uint16)) {
	used := 1 << p.PB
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
	for _, l := range []*LenModel{&m.MatchLen, &m.RepLen} {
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

// The format of the states is in seek/INDEX.md.

// AppendState appends all that decoding depends on after a Run, but for the options. What
// distances can reach comes last.
func (d *Decoder) AppendState(dst []byte) []byte {
	le := binary.LittleEndian
	dst = append(dst, d.Props.Byte(), d.State)
	dst = le.AppendUint32(dst, d.Pos)
	for _, r := range d.Reps {
		dst = le.AppendUint32(dst, r)
	}
	dst = le.AppendUint32(dst, d.rng)
	dst = le.AppendUint32(dst, d.code)
	dst = le.AppendUint16(dst, uint16(d.left))
	d.Each(d.Props, func(p []uint16) {
		for _, v := range p {
			dst = le.AppendUint16(dst, v)
		}
	})
	return d.appendWindow(dst)
}

func (d *Decoder) appendWindow(dst []byte) []byte {
	w := d.W[d.Start:]
	return append(dst, w[len(w)-int(min(int64(d.Dict), int64(len(w)))):]...)
}

// SetState takes the place of Reset and Begin. It keeps b. The input must be what follows
// Consumed. Probabilities that cannot be only give wrong data.
func (d *Decoder) SetState(b []byte) error {
	const fixed = 2 + 4 + 16 + 4 + 4 + 2
	le := binary.LittleEndian
	if len(b) < fixed {
		return ErrState
	}
	p, ok := ParseProps(b[0])
	if !ok || b[1] >= States {
		return ErrState
	}
	d.Reset(p)
	d.State, d.Pos = b[1], le.Uint32(b[2:])
	for i := range d.Reps {
		d.Reps[i] = le.Uint32(b[6+4*i:])
	}
	d.rng, d.code, d.left = le.Uint32(b[22:]), le.Uint32(b[26:]), int(le.Uint16(b[30:]))
	b = b[fixed:]
	d.Each(p, func(p []uint16) {
		if len(b) < 2*len(p) {
			ok = false
			return
		}
		for i := range p {
			p[i] = le.Uint16(b[2*i:])
		}
		b = b[2*len(p):]
	})
	// The last distance is used without a look at it for the rest of a match and for a
	// literal behind one.
	if !ok || d.left > MaxMatch || (d.left > 0 || d.State >= 7) && int64(d.Reps[0]) >= int64(len(b)) {
		return ErrState
	}
	d.W, d.Start, d.Ended = b, 0, false
	return nil
}

// Between says that the last chunk was read, and there may be another.
func (d *Decoder2) Between() bool { return d.rest == 0 && !d.finished }

// Fresh says if a chunk with this control byte needs nothing of what is before it.
func Fresh(control byte) bool { return control == ChunkStoredDict || control >= ChunkLZMA|ResetDict }

// AppendState2 is AppendState for between chunks.
func (d *Decoder2) AppendState2(dst []byte) []byte {
	if d.needsState {
		return d.appendWindow(binary.LittleEndian.AppendUint32(append(dst, 1), d.Pos))
	}
	flag := byte(0)
	if d.needsProps {
		flag = 2
	}
	return d.AppendState(append(dst, flag))
}

// SetState2 is for after Reset2.
func (d *Decoder2) SetState2(b []byte) error {
	if len(b) < 5 || b[0] > 2 {
		return ErrState
	}
	d.needsDict = false
	if b[0] == 1 {
		d.Pos, d.W, d.Start = binary.LittleEndian.Uint32(b[1:]), b[5:], 0
		return nil
	}
	d.needsState, d.needsProps = false, b[0] == 2
	return d.SetState(b[1:])
}
