// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import "slices"

// quick does the same as packet and copy until W has limit bytes, or less than spare is left of the
// input, or the stream ends. It does not call Trace.
//
// It is most of the time of a decoder, so it keeps all in local variables, and does what bit does in
// each place, as that is too large to be inlined.
func (d *Decoder) quick(limit int) error {
	at := len(d.W)
	d.W = slices.Grow(d.W, limit-at)
	w := d.W[:limit]
	before := d.Pos - uint32(at) // Pos where at is 0
	start, dict := d.Start, d.Dict
	posMask := uint32(1)<<d.Props.PB - 1
	litMask, lc := uint32(1)<<d.Props.LP-1, d.Props.LC
	state := d.State
	rep0, rep1, rep2, rep3 := d.Reps[0], d.Reps[1], d.Reps[2], d.Reps[3]
	buf, pos, last := d.source.buf, d.source.pos, d.source.end-spare
	rng, code := d.rng, d.code
	var err error

	for at < limit && pos <= last {
		posState := (before + uint32(at)) & posMask % PosStates
		s := state % 16 // for States, so there is no check for each table

		if rng < top {
			rng, code = rng<<8, code<<8|uint32(buf[pos])
			pos++
		}
		p := &d.IsMatch[s][posState]
		v := uint32(*p)
		if bound := rng >> 11 * v; code < bound {
			rng = bound
			*p = uint16(v + (ModelTotal-v)>>moveBits)

			prev := uint32(0)
			if at > start {
				prev = uint32(w[at-1])
			}
			lit := (*[0x300]uint16)(d.Lit[((before+uint32(at))&litMask<<lc|prev>>(8-lc))*0x300:])
			m := uint32(1)
			if state >= 7 {
				match, offs := uint32(w[at-int(rep0)-1]), uint32(0x100)
				for m < 0x100 {
					match <<= 1
					b := match & offs
					if rng < top {
						rng, code = rng<<8, code<<8|uint32(buf[pos])
						pos++
					}
					p := &lit[offs+b+m]
					v := uint32(*p)
					if bound := rng >> 11 * v; code < bound {
						rng = bound
						*p = uint16(v + (ModelTotal-v)>>moveBits)
						m <<= 1
						offs &^= b
					} else {
						rng, code = rng-bound, code-bound
						*p = uint16(v - v>>moveBits)
						m = m<<1 | 1
						offs = b
					}
				}
			} else {
				for m < 0x100 {
					if rng < top {
						rng, code = rng<<8, code<<8|uint32(buf[pos])
						pos++
					}
					p := &lit[m]
					v := uint32(*p)
					if bound := rng >> 11 * v; code < bound {
						rng = bound
						*p = uint16(v + (ModelTotal-v)>>moveBits)
						m <<= 1
					} else {
						rng, code = rng-bound, code-bound
						*p = uint16(v - v>>moveBits)
						m = m<<1 | 1
					}
				}
			}
			w[at] = byte(m)
			at++
			state = AfterLiteral(state)
			continue
		} else {
			rng, code = rng-bound, code-bound
			*p = uint16(v - v>>moveBits)
		}

		if rng < top {
			rng, code = rng<<8, code<<8|uint32(buf[pos])
			pos++
		}
		p = &d.IsRep[s]
		v = uint32(*p)
		lens, isRep := &d.MatchLen, false
		if bound := rng >> 11 * v; code < bound {
			rng = bound
			*p = uint16(v + (ModelTotal-v)>>moveBits)
			state = AfterMatch(state)
		} else {
			rng, code = rng-bound, code-bound
			*p = uint16(v - v>>moveBits)
			lens, isRep = &d.RepLen, true

			if rng < top {
				rng, code = rng<<8, code<<8|uint32(buf[pos])
				pos++
			}
			p = &d.IsRep0[s]
			v = uint32(*p)
			if bound := rng >> 11 * v; code < bound {
				rng = bound
				*p = uint16(v + (ModelTotal-v)>>moveBits)

				if rng < top {
					rng, code = rng<<8, code<<8|uint32(buf[pos])
					pos++
				}
				p = &d.IsRep0Long[s][posState]
				v = uint32(*p)
				if bound := rng >> 11 * v; code < bound {
					rng = bound
					*p = uint16(v + (ModelTotal-v)>>moveBits)
					state = AfterShortRep(state)
					if rep0 >= dict || int64(rep0) >= int64(at-start) {
						err = ErrCorrupt
						break
					}
					w[at] = w[at-int(rep0)-1]
					at++
					continue
				} else {
					rng, code = rng-bound, code-bound
					*p = uint16(v - v>>moveBits)
				}
			} else {
				rng, code = rng-bound, code-bound
				*p = uint16(v - v>>moveBits)

				if rng < top {
					rng, code = rng<<8, code<<8|uint32(buf[pos])
					pos++
				}
				p = &d.IsRep1[s]
				v = uint32(*p)
				if bound := rng >> 11 * v; code < bound {
					rng = bound
					*p = uint16(v + (ModelTotal-v)>>moveBits)
					rep0, rep1 = rep1, rep0
				} else {
					rng, code = rng-bound, code-bound
					*p = uint16(v - v>>moveBits)

					if rng < top {
						rng, code = rng<<8, code<<8|uint32(buf[pos])
						pos++
					}
					p = &d.IsRep2[s]
					v = uint32(*p)
					if bound := rng >> 11 * v; code < bound {
						rng = bound
						*p = uint16(v + (ModelTotal-v)>>moveBits)
						rep0, rep1, rep2 = rep2, rep0, rep1
					} else {
						rng, code = rng-bound, code-bound
						*p = uint16(v - v>>moveBits)
						rep0, rep1, rep2, rep3 = rep3, rep0, rep1, rep2
					}
				}
			}
			state = AfterRep(state)
		}

		// The length: a tree with so many leaves, of which the first is for base.
		var tree []uint16
		leaves, base := uint32(8), uint32(MinMatch)
		if rng < top {
			rng, code = rng<<8, code<<8|uint32(buf[pos])
			pos++
		}
		p = &lens.Choice[0]
		v = uint32(*p)
		if bound := rng >> 11 * v; code < bound {
			rng = bound
			*p = uint16(v + (ModelTotal-v)>>moveBits)
			tree = lens.Low[posState][:]
		} else {
			rng, code = rng-bound, code-bound
			*p = uint16(v - v>>moveBits)

			if rng < top {
				rng, code = rng<<8, code<<8|uint32(buf[pos])
				pos++
			}
			p = &lens.Choice[1]
			v = uint32(*p)
			if bound := rng >> 11 * v; code < bound {
				rng = bound
				*p = uint16(v + (ModelTotal-v)>>moveBits)
				tree, base = lens.Mid[posState][:], MinMatch+8
			} else {
				rng, code = rng-bound, code-bound
				*p = uint16(v - v>>moveBits)
				tree, leaves, base = lens.High[:], 256, MinMatch+16
			}
		}
		m := uint32(1)
		for m < leaves {
			if rng < top {
				rng, code = rng<<8, code<<8|uint32(buf[pos])
				pos++
			}
			p := &tree[m]
			v := uint32(*p)
			if bound := rng >> 11 * v; code < bound {
				rng = bound
				*p = uint16(v + (ModelTotal-v)>>moveBits)
				m <<= 1
			} else {
				rng, code = rng-bound, code-bound
				*p = uint16(v - v>>moveBits)
				m = m<<1 | 1
			}
		}
		n := int(m - leaves + base)

		if !isRep {
			slots := &d.Slot[LenState(uint32(n))%LenStates]
			m = 1
			for m < 64 {
				if rng < top {
					rng, code = rng<<8, code<<8|uint32(buf[pos])
					pos++
				}
				p := &slots[m]
				v := uint32(*p)
				if bound := rng >> 11 * v; code < bound {
					rng = bound
					*p = uint16(v + (ModelTotal-v)>>moveBits)
					m <<= 1
				} else {
					rng, code = rng-bound, code-bound
					*p = uint16(v - v>>moveBits)
					m = m<<1 | 1
				}
			}
			rep1, rep2, rep3 = rep0, rep1, rep2
			rep0 = m - 64
			if rep0 >= StartModel {
				slot := rep0
				base, below := SlotBase(slot)
				var low []uint16
				if slot < EndModel {
					low = d.Special[base-slot:]
				} else {
					v := uint32(0)
					for range below - AlignBits {
						if rng < top {
							rng, code = rng<<8, code<<8|uint32(buf[pos])
							pos++
						}
						rng >>= 1
						code -= rng
						mask := -(code >> 31)
						code += rng & mask
						v = v<<1 + mask + 1
					}
					base += v << AlignBits
					low, below = d.Align[:], AlignBits
				}
				m = 1
				for i := range below {
					if rng < top {
						rng, code = rng<<8, code<<8|uint32(buf[pos])
						pos++
					}
					p := &low[m]
					v := uint32(*p)
					if bound := rng >> 11 * v; code < bound {
						rng = bound
						*p = uint16(v + (ModelTotal-v)>>moveBits)
						m <<= 1
					} else {
						rng, code = rng-bound, code-bound
						*p = uint16(v - v>>moveBits)
						m = m<<1 | 1
						base += 1 << (i % 32)
					}
				}
				rep0 = base
				if rep0 == Marker {
					if rng < top {
						rng, code = rng<<8, code<<8|uint32(buf[pos])
						pos++
					}
					d.Ended, d.EndLen = true, n
					break
				}
			}
		}

		if rep0 >= dict || int64(rep0) >= int64(at-start) {
			err = ErrCorrupt
			break
		}
		if room := limit - at; n > room {
			d.left = n - room
			n = room
		}
		from := at - int(rep0) - 1
		if rep0 >= 15 && limit-at >= n+15 {
			for i := 0; i < n; i += 16 {
				*(*[16]byte)(w[at+i:]) = [16]byte(w[from+i:])
			}
		} else {
			to := w[at : at+n]
			for i, b := range w[from : from+n] {
				to[i] = b
			}
		}
		at += n
	}

	d.W, d.Pos, d.State = w[:at], before+uint32(at), state
	d.Reps = [4]uint32{rep0, rep1, rep2, rep3}
	d.source.pos, d.rng, d.code = pos, rng, code
	return err
}
