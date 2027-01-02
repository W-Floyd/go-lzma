// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

func workers(n int, memory int64) func(io.Reader) io.Reader {
	return func(in io.Reader) io.Reader {
		r := NewReader(in)
		r.Workers, r.MaxMemory = n, memory
		return r
	}
}

func aheadFiles(t testing.TB) map[string][]byte {
	compress := func(p Program, data []byte) []byte {
		file, err := p.Compress(context.Background(), nil, data)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	data := lzmatest.Mixed(lzmatest.NewRNG(4), 300_000)
	p := New(Plzip, 113, 1)
	p.DataSize = 20_000
	some := compress(p, data)
	p.DataSize = 1_000_000
	zeros := compress(p, make([]byte, 5_000_000))
	one := compress(New(Lzip, 126, 0), data[:50_000])
	old := slices.Clone(one[:len(one)-8])
	old[4] = 0
	nothing := compress(New(Lzip, 126, 0), nil)
	tiny := bytes.Repeat(slices.Concat(nothing, compress(New(Lzip, 126, 0), data[:9])), 40)

	// Bytes behind the last member that end like one, before what looks like another.
	like := append(slices.Clone(one), make([]byte, 30)...)
	like = binary.LittleEndian.AppendUint64(like, uint64(len(like)+8))
	like = append(like, one...)
	// The same within a member, which is damaged by it.
	within := slices.Clone(some)
	binary.LittleEndian.PutUint64(within[1000:], 1008)
	copy(within[1008:], some[:headerSize])

	return map[string][]byte{
		"members":  some,
		"one":      one,
		"tiny":     tiny,
		"zeros":    zeros,
		"joined":   slices.Concat(some, tiny, one, zeros),
		"old":      slices.Concat(some, old, some),
		"trailing": append(slices.Clone(some), "LZIP is trailing"...),
		"like":     like,
		"within":   within,
		"nothing":  nothing,
	}
}

func TestReaderWorkers(t *testing.T) {
	for name, file := range aheadFiles(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, c := range []struct {
				workers int
				memory  int64
			}{{1, 0}, {2, 0}, {8, 0}, {3, 60_000}, {3, 400_000}, {2, 1}} {
				lzmatest.SameRead(t, fmt.Sprint(c), file, workers(0, 0), workers(c.workers, c.memory))
			}
			rng := lzmatest.NewRNG(7)
			n := 90
			if testing.Short() {
				n = 30
			}
			for i := range n {
				b := lzmatest.Damage(rng, file, i)
				lzmatest.SameRead(t, fmt.Sprint("damage ", i), b, workers(0, 0), workers(2+i%4, int64(i%3)*200_000))
			}
		})
	}
	lzmatest.SameRead(t, "empty", nil, workers(0, 0), workers(3, 0))
}

func TestReaderWorkersDropped(t *testing.T) {
	file := aheadFiles(t)["members"]
	for _, n := range []int{1, 25_000} {
		lzmatest.NoGoroutines(t, func() {
			io.ReadFull(workers(4, 0)(bytes.NewReader(file)), make([]byte, n))
		})
	}
}

func FuzzReaderWorkers(f *testing.F) {
	for name, file := range aheadFiles(f) {
		if name != "zeros" && name != "joined" {
			f.Add(file, uint8(3), uint32(1_000_000), uint32(0))
		}
	}
	f.Fuzz(func(t *testing.T, b []byte, n uint8, memory, at uint32) {
		// Members are made to look right somewhere, so that more is reached.
		if k := int(at) % (len(b) + 1); k >= 26 && len(b)-k > headerSize {
			b = slices.Clone(b)
			binary.LittleEndian.PutUint64(b[k-8:], uint64(k))
			copy(b[k:], "LZIP\x01")
		}
		lzmatest.SameRead(t, "", b, workers(0, 0), workers(int(n%6), int64(memory%(1<<24))))
	})
}
