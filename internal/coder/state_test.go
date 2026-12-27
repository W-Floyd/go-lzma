// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"testing"
)

// Whatever a state says, decoding on from it must end without a panic.
func FuzzState(f *testing.F) {
	input := bytes.Repeat([]byte{0x12, 0xfe, 0x80, 0x03, 0x77}, 300)
	for _, p := range []Props{{3, 0, 2}, {0, 4, 4}, {0, 0, 0}} {
		d := Decoder{Dict: 1 << 12}
		d.Reset(p)
		d.SetBytes(append([]byte{0, 0x55}, input...))
		if d.Begin() != nil {
			f.Fatal("cannot begin")
		}
		d.Run(300) // the input is nothing in particular
		f.Add(d.AppendState(nil))
		d.State, d.left = 7, 9
		f.Add(d.AppendState(nil))
	}
	f.Fuzz(func(t *testing.T, state []byte) {
		d := Decoder{Dict: 1 << 12}
		if d.SetState(slices.Clone(state)) == nil {
			d.SetBytes(input)
			d.Run(len(d.W) + 1<<14)
		}
		d2 := Decoder2{}
		d2.Reset2(bytes.NewReader(append([]byte{0x80, 1, 0, 2, 0}, input...)), 1<<12)
		if d2.SetState2(slices.Clone(state)) == nil {
			d2.Run2(len(d2.W) + 1<<14)
		}
	})
}

// quick must do the same as packet, whatever the input is. Trace turns it off.
func FuzzQuick(f *testing.F) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 300 {
		b := make([]byte, 5+r.IntN(5000))
		for k := range b {
			b[k] = byte(r.Uint32())
		}
		// Few bits that are 1 make long streams without far matches.
		for k := range b {
			if i%3 > 0 && r.IntN(4) > 0 {
				b[k] &= byte(i)
			}
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) < 4 {
			return
		}
		p, ok := ParseProps(b[0] % (9 * 5 * 5))
		if !ok {
			t.Fatal("bad test")
		}
		dict, step := uint32(b[1])<<4+1, int(b[2])*8+1
		input := append([]byte{0}, b[3:]...)
		var quick, slow Decoder
		slow.Trace = func(Packet) {}
		var errs [2]error
		for i, d := range []*Decoder{&quick, &slow} {
			// There can be something before the stream, which matches must not reach.
			d.W, d.Start, d.Dict = []byte("before"), 6, dict
			d.Reset(p)
			d.SetBytes(input)
			errs[i] = d.Begin()
		}
		for limit := step; errs == [2]error{} && !slow.Ended && limit < 1<<17; limit += step {
			errs = [2]error{quick.Run(limit), slow.Run(limit)}
			if errs == [2]error{} && !bytes.Equal(quick.AppendState(nil), slow.AppendState(nil)) {
				t.Fatal("another state")
			}
		}
		if errs[0] != errs[1] || !bytes.Equal(quick.W, slow.W) || quick.Ended != slow.Ended || quick.EndLen != slow.EndLen {
			t.Fatalf("%v, want %v; %d bytes, want %d", errs[0], errs[1], len(quick.W), len(slow.W))
		}
		if errs[0] == nil && quick.Consumed() != slow.Consumed() {
			t.Fatal(quick.Consumed(), "bytes read, not", slow.Consumed())
		}
	})
}
