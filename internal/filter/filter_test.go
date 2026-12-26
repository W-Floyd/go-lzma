// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package filter

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

// jumps makes data with many of what the filters look for.
func jumps(r *lzmatest.RNG, n int) (b []byte) {
	word := func() uint32 { return uint32(r.N(1<<16))<<16 | uint32(r.N(1<<16)) }
	for len(b) < n {
		w := word()
		switch r.N(13) {
		case 0:
			b = append(b, 0xe8+byte(r.N(2)), byte(w), byte(w>>8), byte(w>>16), byte(-r.N(2)))
		case 1:
			b = append(b, 0xe8, byte(-r.N(2)), 0xe9, byte(-r.N(2)), byte(-r.N(2)), byte(-r.N(2)))
		case 2:
			b = binary.BigEndian.AppendUint32(b, 0x48000001|w&0x03fffffc)
		case 3:
			b = binary.LittleEndian.AppendUint32(b, 0xeb000000|w&0xffffff)
		case 4:
			b = binary.LittleEndian.AppendUint32(b, 0xf800f000|w&0x07ff07ff)
		case 5:
			b = binary.BigEndian.AppendUint32(b, []uint32{0x40000000, 0x7fc00000}[r.N(2)]|w&0x3fffff)
		case 6:
			b = append(b, byte(16+r.N(16)))
			b = r.Noise(b, 3, 256)
			b = append(b, 0x50, 0, 0xa0)
			b = r.Noise(b, r.N(9), 256)
		case 7:
			b = binary.LittleEndian.AppendUint32(b, 0x94000000|w&0x03ffffff)
		case 8:
			b = binary.LittleEndian.AppendUint32(b, 0x90000000|w&[]uint32{0x60ffffff, 0x600fffff}[r.N(2)])
		case 9:
			b = binary.LittleEndian.AppendUint32(b, 0xef|w&^uint32(0xdff))
		case 10:
			rd := uint32(r.N(4))
			b = binary.LittleEndian.AppendUint32(b, 0x17|rd<<7|w&0xfffff000|uint32(r.N(2))*0x3000)
			b = binary.LittleEndian.AppendUint32(b, 3|rd<<15|word()&0xfff07ffc)
		case 11:
			b = r.Noise(b, r.N(9), 256)
		case 12:
			for range 20 {
				b = append(b, []byte{0xe8, 0xe9, 0, 0xff, 7}[r.N(5)])
			}
		}
	}
	return b[:n]
}

func Test(t *testing.T) {
	for id := uint64(Delta); id <= RISCV; id++ {
		for seed := range 300 {
			r := lzmatest.NewRNG(seed)
			data := jumps(r, r.N(5000))
			props := []byte{byte(seed)}
			if id != Delta {
				if props = nil; seed%2 == 0 {
					props = binary.LittleEndian.AppendUint32(nil, uint32(r.N(1<<28))*16)
				}
			}
			f, err := New(id, props, true)
			if err != nil {
				t.Fatal(err)
			}
			packed := bytes.Clone(data)
			f.Apply(packed)
			if f, err = New(id, props, false); err != nil {
				t.Fatal(err)
			}
			// Other readers go on from the states at some places.
			type place struct {
				state    []byte
				from, at int
			}
			var places []place
			var decoder *Reader
			in := &pieces{r: r, b: packed}
			in.before = func() {
				if len(places) == 0 || r.N(4) == 0 {
					from := len(packed) - len(in.b)
					places = append(places, place{append(decoder.AppendState(nil), 77), from, from - decoder.Pending()})
				}
			}
			decoder = NewReader(in, f)
			got, err := io.ReadAll(decoder)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("filter %d, seed %d: differs after decoding, %v", id, seed, err)
			}
			for n := range len(places[0].state) - 1 {
				g, _ := New(id, props, false)
				if _, err := NewReader(nil, g).SetState(places[0].state[:n]); err != ErrState {
					t.Fatalf("filter %d, seed %d: %d bytes of a state: %v", id, seed, n, err)
				}
			}
			for _, p := range places {
				f, _ = New(id, props, false)
				decoder = NewReader(bytes.NewReader(packed[p.from:]), f)
				if rest, err := decoder.SetState(p.state); err != nil || !bytes.Equal(rest, []byte{77}) {
					t.Fatalf("filter %d, seed %d: state: %v, %v", id, seed, rest, err)
				}
				if got, err := io.ReadAll(decoder); err != nil || !bytes.Equal(got, data[p.at:]) {
					t.Fatalf("filter %d, seed %d: differs from %d on, %v", id, seed, p.at, err)
				}
			}
		}
	}
}

// pieces reads a few bytes at a time.
type pieces struct {
	r      *lzmatest.RNG
	b      []byte
	before func()
}

func (p *pieces) Read(b []byte) (int, error) {
	p.before()
	if len(p.b) == 0 {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), 1+p.r.N(40))], p.b)
	p.b = p.b[n:]
	return n, nil
}
