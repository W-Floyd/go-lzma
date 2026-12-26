// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import (
	"bytes"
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
