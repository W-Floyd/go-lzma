// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"io"
	"os"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

// benchData is a program and source code, or the file that LZMA_BENCH names.
func benchData(b *testing.B) (data []byte) {
	if name := os.Getenv("LZMA_BENCH"); name != "" {
		data, err := os.ReadFile(name)
		if err != nil {
			b.Fatal(err)
		}
		return data
	}
	for _, in := range lzmatest.Real() {
		data = append(data, in.Data...)
	}
	return data
}

var benchOptions = []struct {
	name string
	o    Options
}{
	{"bt4", Options{coder.Props{LC: 2, PB: 1}, 1 << 24, true, BT4, 64, 48, false, false, 0}},
	{"hc4", Options{coder.Props{LC: 3, PB: 2}, 1 << 22, true, HC4, 64, 20, false, false, 0}},
	{"fast", Options{coder.Props{LC: 3, PB: 2}, 1 << 20, false, HC4, 128, 8, false, false, 0}},
}

func BenchmarkEncode(b *testing.B) {
	data := benchData(b)
	for _, c := range benchOptions {
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			s := NewStream(io.Discard, c.o)
			for b.Loop() {
				s.Reset(io.Discard)
				s.Write(data)
				s.Close()
			}
		})
	}
}

func BenchmarkSkip(b *testing.B) {
	data := benchData(b)
	for _, c := range benchOptions {
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			f := newFinder(data, c.o, int(c.o.Dict)+1)
			for b.Loop() {
				f.forget()
				f.pos = 0
				f.skip(len(data))
			}
		})
	}
}

func BenchmarkFind(b *testing.B) {
	data := benchData(b)
	for _, c := range benchOptions {
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			f := newFinder(data, c.o, int(c.o.Dict)+1)
			for b.Loop() {
				f.forget()
				f.pos = 0
				list := make([]pair, 0, 1000)
				for range data {
					list, _ = f.find(list[:0])
				}
			}
		})
	}
}
