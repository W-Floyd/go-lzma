// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import (
	"errors"
	"io"
)

// ErrCorrupt means that the data are not LZMA, or damaged.
var ErrCorrupt = errors.New("lzma: corrupt data")

// spare is more than what one packet can take of the input.
const spare = 64

// source is the input. Up to spare bytes of zeros are behind it.
type source struct {
	r    io.Reader
	buf  []byte
	pos  int
	end  int
	base int64 // read before buf
	done bool  // r has no more
	err  error
}

// need makes sure that a packet can be read without a look at the end of buf.
func (s *source) need() error {
	for s.end-s.pos < spare && !s.done {
		n := copy(s.buf, s.buf[s.pos:s.end])
		s.base += int64(s.pos)
		s.pos, s.end = 0, n
		if len(s.buf) < 1<<16 {
			s.buf = append(make([]byte, 0, 1<<16), s.buf[:n]...)[:1<<16]
		}
		for tries := 0; ; tries++ {
			got, err := s.r.Read(s.buf[n : len(s.buf)-spare])
			s.end += got
			if err == io.EOF {
				s.done = true
			} else if err != nil {
				s.err = err
				return err
			}
			if got > 0 || s.done {
				break
			}
			if tries == 100 {
				return io.ErrNoProgress
			}
		}
		if s.done {
			clear(s.buf[s.end : s.end+spare])
		}
	}
	if s.pos > s.end {
		return io.ErrUnexpectedEOF
	}
	return nil
}

// Decoder reads a stream. The zero value must get a Reset and an input.
type Decoder struct {
	Model
	Props Props
	Dict  uint32 // the greatest distance
	State uint8
	Reps  [4]uint32

	// W holds what was decoded, at least as much as Dict allows distances to reach.
	// Before Start is what does not belong to the stream.
	W     []byte
	Start int
	Pos   uint32 // counts all bytes since the dictionary was empty

	// Trace, if set, gets each packet.
	Trace func(Packet)

	Ended  bool // the end marker was there
	EndLen int  // its length
	source source
	code   uint32
	rng    uint32
	left   int // to copy yet of the last match
}

// SetBytes makes b the input.
func (d *Decoder) SetBytes(b []byte) {
	// The last bytes are read from a copy with zeros behind.
	if cap(d.source.buf) < len(b)+spare {
		d.source.buf = make([]byte, len(b)+spare)
	}
	buf := d.source.buf[:cap(d.source.buf)]
	copy(buf, b)
	clear(buf[len(b) : len(b)+spare])
	d.source = source{buf: buf, end: len(b), done: true}
}

// SetReader makes r the input. It is read ahead.
func (d *Decoder) SetReader(r io.Reader) { d.source = source{r: r, buf: d.source.buf} }

// Rest is the input that was read ahead but not used.
func (d *Decoder) Rest() []byte { return d.source.buf[min(d.source.pos, d.source.end):d.source.end] }

// Used is how much of what SetBytes got was read.
func (d *Decoder) Used() int { return min(d.source.pos, d.source.end) }

// Consumed is how much of all input was read.
func (d *Decoder) Consumed() int64 { return d.source.base + int64(d.Used()) }

// Reset makes the state that of the start.
func (d *Decoder) Reset(p Props) {
	d.Props, d.State, d.Reps, d.left = p, 0, [4]uint32{}, 0
	d.Model.Reset(p)
}

// Begin reads the first 5 bytes, of which the first must be 0.
func (d *Decoder) Begin() error {
	s := &d.source
	if err := s.need(); err != nil {
		return err
	}
	if s.end-s.pos < 5 {
		return io.ErrUnexpectedEOF
	}
	b := s.buf[s.pos:]
	if b[0] != 0 {
		return ErrCorrupt
	}
	d.rng = 1<<32 - 1
	d.code = uint32(b[1])<<24 | uint32(b[2])<<16 | uint32(b[3])<<8 | uint32(b[4])
	s.pos += 5
	d.Ended = false
	return nil
}

func (d *Decoder) normalize() {
	if d.rng < top {
		d.rng <<= 8
		d.code = d.code<<8 | uint32(d.source.buf[d.source.pos])
		d.source.pos++
	}
}

func (d *Decoder) bit(p *uint16) uint32 {
	d.normalize()
	v := uint32(*p)
	bound := d.rng >> 11 * v
	if d.code < bound {
		d.rng = bound
		*p = uint16(v + (ModelTotal-v)>>moveBits)
		return 0
	}
	d.rng -= bound
	d.code -= bound
	*p = uint16(v - v>>moveBits)
	return 1
}

// tree reads n bits, and leaves the 1 above them.
func (d *Decoder) tree(p []uint16, n uint32) uint32 {
	rng, code, pos, buf := d.rng, d.code, d.source.pos, d.source.buf
	m := uint32(1)
	for ; n > 0; n-- {
		if rng < top {
			rng <<= 8
			code = code<<8 | uint32(buf[pos])
			pos++
		}
		q := &p[m]
		v := uint32(*q)
		bound := rng >> 11 * v
		if code < bound {
			rng = bound
			*q = uint16(v + (ModelTotal-v)>>moveBits)
			m <<= 1
		} else {
			rng -= bound
			code -= bound
			*q = uint16(v - v>>moveBits)
			m = m<<1 | 1
		}
	}
	d.rng, d.code, d.source.pos = rng, code, pos
	return m
}

func (d *Decoder) reverse(p []uint16, n uint32) (sym uint32) {
	m := uint32(1)
	for i := uint32(0); i < n; i++ {
		bit := d.bit(&p[m])
		m = m<<1 | bit
		sym |= bit << i
	}
	return sym
}

func (d *Decoder) length(l *LenModel, posState uint32) uint32 {
	switch {
	case d.bit(&l.Choice[0]) == 0:
		return d.tree(l.Low[posState][:], 3) - 8 + MinMatch
	case d.bit(&l.Choice[1]) == 0:
		return d.tree(l.Mid[posState][:], 3) + MinMatch
	}
	return d.tree(l.High[:], 8) - 256 + 16 + MinMatch
}

func (d *Decoder) literal(prev byte) byte {
	p := d.Literal(d.Props, d.Pos, prev)
	if d.State < 7 {
		return byte(d.tree(p[:], 8))
	}
	mb := uint32(d.W[len(d.W)-int(d.Reps[0])-1])
	offs, m := uint32(0x100), uint32(1)
	rng, code, pos, buf := d.rng, d.code, d.source.pos, d.source.buf
	for m < 0x100 {
		mb <<= 1
		b := mb & offs
		if rng < top {
			rng <<= 8
			code = code<<8 | uint32(buf[pos])
			pos++
		}
		q := &p[offs+b+m]
		v := uint32(*q)
		bound := rng >> 11 * v
		if code < bound {
			rng = bound
			*q = uint16(v + (ModelTotal-v)>>moveBits)
			m <<= 1
			offs &^= b
		} else {
			rng -= bound
			code -= bound
			*q = uint16(v - v>>moveBits)
			m = m<<1 | 1
			offs = b
		}
	}
	d.rng, d.code, d.source.pos = rng, code, pos
	return byte(m)
}

func (d *Decoder) distance(n uint32) uint32 {
	slot := d.tree(d.Slot[LenState(n)][:], 6) - 64
	if slot < StartModel {
		return slot
	}
	base, below := SlotBase(slot)
	if slot < EndModel {
		return base + d.reverse(d.Special[base-slot:], below)
	}
	v := uint32(0)
	rng, code, pos, buf := d.rng, d.code, d.source.pos, d.source.buf
	for range below - AlignBits {
		if rng < top {
			rng <<= 8
			code = code<<8 | uint32(buf[pos])
			pos++
		}
		// The bit cannot be predicted: mask is all ones if it is 0.
		rng >>= 1
		code -= rng
		mask := -(code >> 31)
		code += rng & mask
		v = v<<1 + mask + 1
	}
	d.rng, d.code, d.source.pos = rng, code, pos
	return base + v<<AlignBits + d.reverse(d.Align[:], AlignBits)
}

// copy appends up to d.left bytes from the last distance.
func (d *Decoder) copy(limit int) {
	n := min(d.left, limit-len(d.W))
	d.left -= n
	d.Pos += uint32(n)
	dist := int(d.Reps[0]) + 1
	for n > 0 {
		from := len(d.W) - dist
		k := min(n, dist)
		d.W = append(d.W, d.W[from:from+k]...)
		n -= k
	}
}

// Run decodes until W has limit bytes, or the stream has its end marker.
func (d *Decoder) Run(limit int) error {
	if d.Ended {
		return nil
	}
	if d.left > 0 {
		d.copy(limit)
	}
	for len(d.W) < limit {
		if d.source.end-d.source.pos < spare {
			if err := d.source.need(); err != nil {
				return err
			}
		}
		if d.Trace == nil && d.source.end-d.source.pos >= spare {
			// W grows only as there is input for it.
			if err := d.quick(min(limit, len(d.W)+piece)); err != nil {
				return err
			}
			if d.Ended {
				break
			}
			if d.left > 0 {
				d.copy(limit)
			}
			continue
		}
		had := len(d.W)
		err := d.packet()
		if d.source.pos > d.source.end {
			// What it decoded is from the zeros behind the input.
			d.W, d.left, d.Ended = d.W[:had], 0, false
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		if d.Ended {
			break
		}
		if d.left > 0 {
			d.copy(limit)
		}
	}
	return nil
}

func (d *Decoder) packet() error {
	posState := d.Pos & (1<<d.Props.PB - 1)
	s := d.State
	if d.bit(&d.IsMatch[s][posState]) == 0 {
		var prev byte
		if len(d.W) > d.Start {
			prev = d.W[len(d.W)-1]
		}
		d.W = append(d.W, d.literal(prev))
		d.Pos++
		d.State = AfterLiteral(s)
		if d.Trace != nil {
			d.Trace(Packet{Kind: Literal, Len: 1})
		}
		return nil
	}
	p := Packet{Kind: Match}
	if d.bit(&d.IsRep[s]) == 0 {
		n := d.length(&d.MatchLen, posState)
		dist := d.distance(n)
		d.Reps = [4]uint32{dist, d.Reps[0], d.Reps[1], d.Reps[2]}
		d.State = AfterMatch(s)
		p.Len = uint16(n)
		if dist == Marker {
			d.normalize()
			d.Ended, d.EndLen = true, int(n)
			p.Kind = End
			p.Dist = dist
			if d.Trace != nil {
				d.Trace(p)
			}
			return nil
		}
	} else {
		switch {
		case d.bit(&d.IsRep0[s]) == 0:
			p.Kind = Rep0
			if d.bit(&d.IsRep0Long[s][posState]) == 0 {
				p.Kind = ShortRep
			}
		case d.bit(&d.IsRep1[s]) == 0:
			p.Kind = Rep1
			d.Reps[0], d.Reps[1] = d.Reps[1], d.Reps[0]
		case d.bit(&d.IsRep2[s]) == 0:
			p.Kind = Rep2
			d.Reps[0], d.Reps[1], d.Reps[2] = d.Reps[2], d.Reps[0], d.Reps[1]
		default:
			p.Kind = Rep3
			d.Reps = [4]uint32{d.Reps[3], d.Reps[0], d.Reps[1], d.Reps[2]}
		}
		if p.Kind == ShortRep {
			p.Len = 1
			d.State = AfterShortRep(s)
		} else {
			p.Len = uint16(d.length(&d.RepLen, posState))
			d.State = AfterRep(s)
		}
	}
	if d.Reps[0] >= d.Dict || int64(d.Reps[0]) >= int64(len(d.W)-d.Start) {
		return ErrCorrupt
	}
	p.Dist = d.Reps[0]
	d.left = int(p.Len)
	if d.Trace != nil {
		d.Trace(p)
	}
	return nil
}

// Unfinished says that the last match goes on behind the limit of Run.
func (d *Decoder) Unfinished() bool { return d.left > 0 }

// Finish is for the end of a stream whose length was known. It reads an end marker if
// there is one, and reports whether the range coder is at its end.
func (d *Decoder) Finish(marker bool) error {
	if d.left > 0 {
		return ErrCorrupt
	}
	if err := d.source.need(); err != nil {
		return err
	}
	d.normalize()
	if d.code != 0 && marker && !d.Ended {
		n := len(d.W)
		if err := d.packet(); d.source.pos > d.source.end {
			return io.ErrUnexpectedEOF
		} else if err != nil {
			return err
		}
		if !d.Ended {
			d.W, d.left = d.W[:n], 0
			return ErrCorrupt
		}
	}
	switch {
	case d.source.pos > d.source.end:
		return io.ErrUnexpectedEOF
	case d.code != 0:
		return ErrCorrupt
	}
	return nil
}

// ReadFull reads input that does not belong to a stream. If there is less, it returns how
// much there is.
func (d *Decoder) ReadFull(b []byte) (n int, err error) {
	s := &d.source
	for n < len(b) {
		if err := s.need(); err != nil {
			return n, err
		}
		k := copy(b[n:], s.buf[s.pos:s.end])
		if k == 0 {
			return n, nil
		}
		s.pos += k
		n += k
	}
	return n, nil
}
