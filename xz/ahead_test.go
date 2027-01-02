// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
	"github.com/W-Floyd/go-lzma/lzma"
)

func workers(n int, memory int64) func(io.Reader) io.Reader {
	return func(in io.Reader) io.Reader {
		r := NewReader(in)
		r.Workers, r.MaxMemory = n, memory
		return r
	}
}

func inBlocks(t testing.TB, data []byte, size int64, change func(p *Program)) []byte {
	p := New(lzma.XZ5_8_5, 0, false)
	p.Threaded, p.BlockSize = true, size
	if change != nil {
		change(&p)
	}
	file, err := p.Compress(context.Background(), nil, data)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

// aheadFiles has files with blocks that can be decoded at the same time, and others between them.
func aheadFiles(t testing.TB) map[string][]byte {
	data := lzmatest.Mixed(lzmatest.NewRNG(4), 300_000)
	noise := lzmatest.NewRNG(1).Noise(nil, 150_000, 256)
	some := inBlocks(t, data, 20_000, nil)
	one := inBlocks(t, data[:70_000], 0, func(p *Program) { p.Threaded = false })
	filters := inBlocks(t, data, 33_333, func(p *Program) {
		p.Filters, p.Check = []Filter{{Delta, 3}, {X86, 0}, {ARM, 4096}}, SHA256
	})
	return map[string][]byte{
		"blocks":  some,
		"tiny":    inBlocks(t, data[:3000], 10, func(p *Program) { p.Check = CRC32 }),
		"noise":   inBlocks(t, noise, 50_000, func(p *Program) { p.Check = None }),
		"filters": filters,
		"joined":  slices.Concat(some, one, make([]byte, 8), filters, one, some, make([]byte, 4)),
		"zeros":   inBlocks(t, make([]byte, 5_000_000), 1_000_000, nil),
		"nothing": inBlocks(t, nil, 0, nil),
	}
}

func TestReaderWorkers(t *testing.T) {
	for name, file := range aheadFiles(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, c := range []struct {
				workers int
				memory  int64
			}{{1, 0}, {2, 0}, {8, 0}, {3, 30_000}, {3, 100_000}, {2, 1}} {
				lzmatest.SameRead(t, fmt.Sprint(c), file, workers(0, 0), workers(c.workers, c.memory))
			}
			rng := lzmatest.NewRNG(7)
			n := 90
			if testing.Short() || len(file) > 200_000 {
				n = 30
			}
			for i := range n {
				b := lzmatest.Damage(rng, file, i)
				lzmatest.SameRead(t, fmt.Sprint("damage ", i), b, workers(0, 0), workers(2+i%4, int64(i%3)*60_000))
			}
		})
	}
}

// Sizes in the header of the second block that are not right, with a right checksum.
func TestReaderWorkersWrongSizes(t *testing.T) {
	data := lzmatest.Words(lzmatest.NewRNG(4), 90_000)
	file := inBlocks(t, data, 30_000, nil)
	first := headerSize + int(file[headerSize]+1)*4
	h, err := parseBlockHeader(file[headerSize:first])
	if err != nil {
		t.Fatal(err)
	}
	second := first + int(up4(h.packed)) + 8
	size := int(file[second]+1) * 4
	h, err = parseBlockHeader(file[second : second+size])
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ packed, size int64 }{
		{0, 0}, {-1, 0}, {1, 0}, {-4, 0}, {4, 0}, {0, -1}, {0, 1}, {0, -30_000}, {500, 0}, {1 << 20, 0}, {1 << 29, 0}, {0, 1 << 29}, {1 << 61, 0}, {0, 1 << 61},
	} {
		g := h
		g.packed += c.packed
		g.size += c.size
		b := slices.Concat(file[:second], g.appendSized(nil, 32), file[second+size:])
		got, err := io.ReadAll(workers(4, 0)(bytes.NewReader(b)))
		right := c.packed == 0 && c.size == 0
		if len(got) < 30_000 || right != (err == nil) && size == 32 {
			t.Errorf("%v: %d bytes, %v", c, len(got), err)
		}
		lzmatest.SameRead(t, fmt.Sprint(c), b, workers(0, 0), workers(4, 0))
	}
}

// strict fails if it is read while Read is not called.
type strict struct {
	io.Reader
	allowed bool
	t       *testing.T
}

func (s *strict) Read(p []byte) (int, error) {
	if !s.allowed {
		s.t.Error("read outside of Read")
	}
	return s.Reader.Read(p)
}

func TestReaderWorkersDropped(t *testing.T) {
	file := aheadFiles(t)["blocks"]
	for _, n := range []int{1, 25_000} {
		lzmatest.NoGoroutines(t, func() {
			in := &strict{bytes.NewReader(file), true, t}
			r := workers(4, 0)(in)
			io.ReadFull(r, make([]byte, n))
			in.allowed = false
		})
	}
}

func FuzzReaderWorkers(f *testing.F) {
	for name, file := range aheadFiles(f) {
		if name != "zeros" {
			f.Add(file, uint8(3), uint32(100_000))
		}
	}
	f.Add(inBlocks(f, []byte("some data, some data"), 6, nil), uint8(2), uint32(0))
	f.Fuzz(func(t *testing.T, b []byte, n uint8, memory uint32) {
		// Checksums of headers are made right, so that more is reached.
		if len(b) > headerSize+8 {
			if end := headerSize + (int(b[headerSize])+1)*4; b[headerSize] != 0 && end <= len(b) {
				b = slices.Clone(b)
				copy(b[end-4:], appendCRC(nil, b[headerSize:end-4]))
			}
		}
		lzmatest.SameRead(t, "", b, workers(0, 0), workers(int(n%6), int64(memory%(1<<22))))
	})
}
