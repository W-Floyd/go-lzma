// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package filter

import (
	"encoding/binary"
)

// The numbers that .xz files have for the filters.
const (
	Delta    = 3
	X86      = 4
	PowerPC  = 5
	IA64     = 6
	ARM      = 7
	ARMThumb = 8
	SPARC    = 9
	ARM64    = 10
	RISCV    = 11
)

var aligns = map[uint64]uint32{X86: 1, PowerPC: 4, IA64: 16, ARM: 4, ARMThumb: 2, SPARC: 4, ARM64: 4, RISCV: 2}

// New makes a filter that encodes or decodes, with the properties that a file has for it.
func New(id uint64, props []byte, encode bool) (Filter, error) {
	if id == Delta {
		if len(props) != 1 {
			return nil, ErrProps
		}
		return &delta{dist: int(props[0]) + 1, encode: encode}, nil
	}
	align, ok := aligns[id]
	if !ok {
		return nil, ErrUnknown
	}
	b := branch{encode: encode}
	switch len(props) {
	case 0:
	case 4:
		b.pos = binary.LittleEndian.Uint32(props)
	default:
		return nil, ErrProps
	}
	if b.pos%align != 0 {
		return nil, ErrProps
	}
	switch id {
	case X86:
		return &x86{branch: b}, nil
	case PowerPC:
		b.convert = powerPC
	case IA64:
		b.convert = ia64
	case ARM:
		b.convert = arm
	case ARMThumb:
		b.convert = armThumb
	case SPARC:
		b.convert = sparc
	case ARM64:
		b.convert = arm64
	case RISCV:
		b.convert = riscv
	}
	return &b, nil
}

type delta struct {
	dist   int
	encode bool
	last   [256]byte
	at     uint8
}

func (d *delta) Apply(b []byte) int {
	for i, x := range b {
		old := d.last[d.at-uint8(d.dist)]
		if d.encode {
			d.last[d.at] = x
			b[i] = x - old
		} else {
			b[i] = x + old
			d.last[d.at] = b[i]
		}
		d.at++
	}
	return len(b)
}

func (d *delta) AppendState(dst []byte) []byte {
	for i := range d.dist {
		dst = append(dst, d.last[d.at-uint8(d.dist)+uint8(i)])
	}
	return dst
}

func (d *delta) SetState(b []byte) ([]byte, error) {
	if len(b) < d.dist {
		return nil, ErrState
	}
	d.at = uint8(copy(d.last[:], b[:d.dist]))
	return b[d.dist:], nil
}

// branch is a filter for jumps. Relative targets become absolute ones when it encodes.
type branch struct {
	pos     uint32
	encode  bool
	convert func(b []byte, pos uint32, encode bool) (done int)
}

func (f *branch) Apply(b []byte) int {
	n := f.convert(b, f.pos, f.encode)
	f.pos += uint32(n)
	return n
}

func (f *branch) AppendState(dst []byte) []byte {
	return binary.LittleEndian.AppendUint32(dst, f.pos)
}

func (f *branch) SetState(b []byte) ([]byte, error) {
	if len(b) < 4 {
		return nil, ErrState
	}
	f.pos = binary.LittleEndian.Uint32(b)
	return b[4:], nil
}

func add(a, pos uint32, encode bool) uint32 {
	if encode {
		return a + pos
	}
	return a - pos
}

func powerPC(b []byte, pos uint32, encode bool) (i int) {
	for ; i+4 <= len(b); i += 4 {
		w := binary.BigEndian.Uint32(b[i:])
		if w>>26 == 0x12 && w&3 == 1 {
			a := add(w&0x03fffffc, pos+uint32(i), encode)
			binary.BigEndian.PutUint32(b[i:], 0x48000001|a&0x03fffffc)
		}
	}
	return i
}

func arm(b []byte, pos uint32, encode bool) (i int) {
	for ; i+4 <= len(b); i += 4 {
		if b[i+3] == 0xeb {
			w := binary.LittleEndian.Uint32(b[i:])
			a := add(w<<2, pos+uint32(i)+8, encode)
			binary.LittleEndian.PutUint32(b[i:], 0xeb000000|a>>2&0xffffff)
		}
	}
	return i
}

func armThumb(b []byte, pos uint32, encode bool) (i int) {
	for ; i+4 <= len(b); i += 2 {
		if b[i+1]>>3 != 0x1e || b[i+3]>>3 != 0x1f {
			continue
		}
		h, l := uint32(binary.LittleEndian.Uint16(b[i:])), uint32(binary.LittleEndian.Uint16(b[i+2:]))
		a := add((h&0x7ff<<11|l&0x7ff)<<1, pos+uint32(i)+4, encode)
		binary.LittleEndian.PutUint16(b[i:], uint16(0xf000|a>>12&0x7ff))
		binary.LittleEndian.PutUint16(b[i+2:], uint16(0xf800|a>>1&0x7ff))
		i += 2
	}
	return i
}

func sparc(b []byte, pos uint32, encode bool) (i int) {
	for ; i+4 <= len(b); i += 4 {
		w := binary.BigEndian.Uint32(b[i:])
		if top := w >> 22; top != 0x100 && top != 0x1ff {
			continue
		}
		a := add(w<<2, pos+uint32(i), encode) >> 2
		w = 0x40000000 | a&0x3fffff
		if a>>22&1 != 0 {
			w |= 0x3fc00000
		}
		binary.BigEndian.PutUint32(b[i:], w)
	}
	return i
}

// slots has a bit for each part of a bundle that can be a jump, by its template from 16 on.
var slots = [16]uint8{4, 4, 6, 6, 0, 0, 7, 7, 4, 4, 0, 0, 4, 4, 0, 0}

func ia64(b []byte, pos uint32, encode bool) (i int) {
	for ; i+16 <= len(b); i += 16 {
		template := b[i] & 0x1f
		if template < 16 {
			continue
		}
		for k := range 3 {
			if slots[template-16]>>k&1 == 0 {
				continue
			}
			from := 5 + 41*k
			p := b[i+from/8 : i+from/8+6]
			shift := from % 8
			w := uint64(binary.LittleEndian.Uint32(p)) | uint64(binary.LittleEndian.Uint16(p[4:]))<<32
			s := w >> shift
			if s>>37&15 != 5 || s>>9&7 != 0 {
				continue
			}
			a := add((uint32(s>>36&1)<<20|uint32(s>>13)&0xfffff)<<4, pos+uint32(i), encode) >> 4
			s &^= 1<<36 | 0xfffff<<13
			s |= uint64(a>>20&1)<<36 | uint64(a&0xfffff)<<13
			w = w&(1<<shift-1) | s<<shift
			binary.LittleEndian.PutUint32(p, uint32(w))
			binary.LittleEndian.PutUint16(p[4:], uint16(w>>32))
		}
	}
	return i
}

func arm64(b []byte, pos uint32, encode bool) (i int) {
	for ; i+4 <= len(b); i += 4 {
		w := binary.LittleEndian.Uint32(b[i:])
		p := pos + uint32(i)
		switch {
		case w>>26 == 0x25:
			w = 0x94000000 | add(w, p>>2, encode)&0x03ffffff
		case w&0x9f000000 == 0x90000000:
			a := w>>5&0x7ffff<<2 | w>>29&3
			if (a+0x20000)&0x1c0000 != 0 {
				continue
			}
			a = add(a, p>>12, encode)
			w = w&0x9f00001f | a&3<<29 | a>>2&0xffff<<5
			if a>>17&1 != 0 {
				w |= 0xe00000
			}
		default:
			continue
		}
		binary.LittleEndian.PutUint32(b[i:], w)
	}
	return i
}

func riscv(b []byte, pos uint32, encode bool) (i int) {
	le, be := binary.LittleEndian, binary.BigEndian
	for i+8 <= len(b) {
		w, q := le.Uint32(b[i:]), le.Uint32(b[i+4:])
		p := pos + uint32(i)
		if b[i] == 0xef {
			if w&0xd00 != 0 {
				i += 2
				continue
			}
			if encode {
				a := w>>31<<20 | w>>21&0x3ff<<1 | w>>20&1<<11 | w>>12&0xff<<12
				a += p
				b[i+1] = b[i+1]&0x0f | byte(a>>17&15<<4)
				b[i+2], b[i+3] = byte(a>>9), byte(a>>1)
			} else {
				a := uint32(b[i+1]>>4)<<17 | uint32(b[i+2])<<9 | uint32(b[i+3])<<1
				a -= p
				le.PutUint32(b[i:], w&0xfff|a>>20&1<<31|a>>1&0x3ff<<21|a>>11&1<<20|a>>12&0xff<<12)
			}
			i += 4
			continue
		}
		if w&0x7f != 0x17 {
			i += 2
			continue
		}
		if rd := w >> 7 & 31; rd != 0 && rd != 2 {
			if q&3 != 3 || q>>15&31 != rd {
				i += 6
				continue
			}
			le.PutUint32(b[i:], 0x117|q<<12)
			if encode {
				be.PutUint32(b[i+4:], w&0xfffff000+uint32(int32(q)>>20)+p)
			} else {
				le.PutUint32(b[i+4:], w&0xfffff000|q>>20)
			}
			i += 8
			continue
		} else if r := w >> 27; rd == 0 || w>>12&3 != 3 || r == 0 || r == 2 {
			i += 4
			continue
		} else if encode {
			le.PutUint32(b[i:], 0x17|r<<7|q&0xfffff000)
			le.PutUint32(b[i+4:], w>>12|q<<20)
		} else {
			a := be.Uint32(b[i+4:]) - p
			le.PutUint32(b[i:], 0x17|r<<7|(a+0x800)&0xfffff000)
			le.PutUint32(b[i+4:], w>>12|a<<20)
		}
		i += 8
	}
	return i
}

type x86 struct {
	branch
	// skipped has a bit for each of the last 3 bytes that is an opcode and was left as it
	// is, the highest for the last.
	skipped uint32
}

func extreme(b byte) bool { return b == 0 || b == 0xff }

func (f *x86) Apply(b []byte) (i int) {
	mask := f.skipped
	for i+5 <= len(b) {
		if b[i]&0xfe != 0xe8 {
			mask >>= 1
			i++
			continue
		}
		one := mask == 1 || mask == 2 || mask == 4
		if !extreme(b[i+4]) || mask != 0 && !(one && !extreme(b[i+1+int(mask>>1)])) {
			mask = (mask | 8) >> 1
			i++
			continue
		}
		p := f.pos + uint32(i) + 5
		v := add(binary.LittleEndian.Uint32(b[i+1:]), p, f.encode)
		if mask != 0 {
			j := 8 * (mask >> 1)
			if extreme(byte(v >> j)) {
				v = add(v^(1<<(j+8)-1), p, f.encode)
			}
		}
		binary.LittleEndian.PutUint32(b[i+1:], uint32(int32(v<<7)>>7))
		mask = 0
		i += 5
	}
	f.skipped = mask
	f.pos += uint32(i)
	return i
}

func (f *x86) AppendState(dst []byte) []byte {
	return append(f.branch.AppendState(dst), byte(f.skipped))
}

func (f *x86) SetState(b []byte) ([]byte, error) {
	b, err := f.branch.SetState(b)
	if err != nil || len(b) == 0 || b[0] > 7 {
		return nil, ErrState
	}
	f.skipped = uint32(b[0])
	return b[1:], nil
}
