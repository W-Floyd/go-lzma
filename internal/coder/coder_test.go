// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"testing"

	. "github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

// packets makes random steps that are valid, and the data they stand for.
func packets(r *lzmatest.RNG, n int) (all []Packet, data []byte) {
	reps := [4]uint32{}
	for range n {
		p := Packet{Kind: Kind(r.N(int(Rep3) + 1))}
		dist := uint32(0)
		switch {
		case p.Kind == Match:
			if len(data) == 0 {
				continue
			}
			dist = uint32(r.N(1 + r.N(len(data))))
		case p.Kind == ShortRep:
			dist = reps[0]
		case p.Kind != Literal:
			dist = reps[p.Kind-Rep0]
		}
		if p.Kind == Literal {
			p.Len = 1
			all = append(all, p)
			data = append(data, byte(r.N(1+r.N(256))))
			continue
		}
		if int(dist) >= len(data) {
			continue
		}
		p.Dist, p.Len = dist, 1
		if p.Kind != ShortRep {
			p.Len = uint16(2 + r.N(1+r.N(272)))
		}
		switch p.Kind {
		case Match, Rep3:
			reps = [4]uint32{dist, reps[0], reps[1], reps[2]}
		case Rep1:
			reps[0], reps[1] = reps[1], reps[0]
		case Rep2:
			reps[0], reps[1], reps[2] = reps[2], reps[0], reps[1]
		}
		all = append(all, p)
		data = lzmatest.CopyBack(data, int(dist)+1, int(p.Len))
	}
	return all, data
}

func TestPackets(t *testing.T) {
	for seed := range 200 {
		r := lzmatest.NewRNG(seed)
		props := Props{LC: r.N(9), LP: r.N(5), PB: r.N(5)}
		want, data := packets(r, r.N(6000))
		var e Encoder
		e.Reset(props)
		e.Init()
		at := 0
		for _, p := range want {
			e.Put(p, data, at, uint32(at))
			at += int(p.Len)
		}
		marker := seed%2 == 0
		if marker {
			e.Put(Packet{Kind: End, Len: 2, Dist: Marker}, data, at, uint32(at))
			want = append(want, Packet{Kind: End, Len: 2, Dist: Marker})
		}
		e.Flush()

		for _, traced := range []bool{false, true} {
			d := Decoder{Dict: 1 << 30}
			var got []Packet
			if traced {
				d.Trace = func(p Packet) { got = append(got, p) }
			}
			d.Reset(props)
			behind := seed % 3 * 50
			d.SetBytes(append(e.Out[:len(e.Out):len(e.Out)], make([]byte, behind)...))
			if err := d.Begin(); err != nil {
				t.Fatal(err)
			}
			// In steps, so that matches go over the limit.
			for limit := 0; limit < len(data); {
				limit = min(limit+1+r.N(300), len(data))
				if err := d.Run(limit); err != nil {
					t.Fatal(err)
				}
			}
			if marker && seed%4 == 0 {
				if err := d.Run(len(data) + 1); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.Finish(true); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(d.W, data) || len(d.Rest()) != behind || d.Ended != marker {
				t.Fatalf("seed %d: wrong data", seed)
			}
			if traced && fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("seed %d: other packets", seed)
			}
		}
	}
}

func FuzzDecode2(f *testing.F) {
	f.Add([]byte("\x01\x00\x02abc\x00"))
	f.Add(binary.BigEndian.AppendUint32([]byte{0xe0, 0, 0, 0, 4, 0x5d}, 0))
	f.Fuzz(func(t *testing.T, b []byte) {
		var d Decoder2
		d.Reset2(bytes.NewReader(b), 1<<16)
		d.Run2(1 << 20)
	})
}
