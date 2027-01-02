// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"slices"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

var ctx = context.Background()

func splitData() []byte {
	r := lzmatest.NewRNG(4)
	b := lzmatest.Mixed(r, 500_000)
	b = r.Noise(b, 200_000, 256)
	return append(b, lzmatest.Words(r, 800_000)...)
}

func splitEncoders() []XZ {
	small := goldenState
	small.DictSize = 1 << 18
	old := XZ5_2_0.Preset(0, false)
	workers := XZ5_8_5.Preset(3, false)
	workers.Workers = 3
	return []XZ{XZ5_8_5.Preset(6, false), old, small, goldenState, workers}
}

func TestSplit(t *testing.T) {
	data := splitData()
	for i, e := range splitEncoders() {
		for _, kind := range []string{"raw", "raw with marker", "LZMA2"} {
			t.Run(fmt.Sprint(i, " ", kind), func(t *testing.T) {
				t.Parallel()
				one := e
				one.Workers = 0
				for _, src := range [][]byte{data, data[:70_000], nil} {
					var want, got []byte
					var s *Split
					var err, err2 error
					if kind == "LZMA2" {
						want, err = one.Compress2(context.Background(), nil, src)
						got, s, err2 = e.Split2(ctx, []byte("a"), src, 1)
					} else {
						want, err = one.CompressRaw(context.Background(), nil, src, kind != "raw")
						got, s, err2 = e.Split(ctx, []byte("a"), src, kind != "raw", 1)
					}
					if err != nil || err2 != nil || !bytes.Equal(got[1:], want) {
						t.Fatal("another output with Split", err, err2)
					}
					if len(src) == len(data) && s.Places() < 5 {
						t.Fatal(s.Places(), "places")
					}
					b := s.Bytes()
					if s, err = ParseSplit(b); err != nil || !bytes.Equal(s.Bytes(), b) {
						t.Fatal("not the same after writing it", err)
					}
					for _, workers := range []int{1, 2, 3, 5, 100, 0} {
						got, err := s.Compress(ctx, []byte("b"), src, workers)
						if err != nil || got[0] != 'b' || !bytes.Equal(got[1:], want) {
							t.Fatalf("%d workers: %d bytes of %d, %v", workers, len(got)-1, len(want), err)
						}
					}
				}
			})
		}
	}
}

func TestCuts(t *testing.T) {
	e := goldenState // with a dictionary of 65536
	_, s, err := e.Split(ctx, nil, splitData(), true, 1)
	if err != nil {
		t.Fatal(err)
	}
	for parts := 1; parts < 40; parts++ {
		cuts := s.cuts(parts)
		if len(cuts) > parts+1 || cuts[0] != 0 || cuts[len(cuts)-1] != s.Places() || !slices.IsSorted(cuts) {
			t.Fatal(parts, cuts)
		}
		// Even parts, with half a dictionary each, and one from place to place too much.
		if most := s.size/int64(parts) + 1<<15 + 1<<17; s.longest(cuts) > most {
			t.Errorf("%d parts: %d is the longest, not %d", parts, s.longest(cuts), most)
		}
	}
}

func TestWrongSplit(t *testing.T) {
	data := lzmatest.Words(lzmatest.NewRNG(4), 300_000)
	_, s, err := goldenState.Split2(ctx, nil, data, 1)
	if err != nil {
		t.Fatal(err)
	}
	b := s.Bytes()
	for i := range b {
		if i%7 != 0 && i > 200 {
			continue
		}
		c := bytes.Clone(b)
		c[i] ^= 1 << (i % 8)
		if _, err := ParseSplit(c); err != ErrSplit {
			t.Fatalf("byte %d changed: %v", i, err)
		}
		if _, err := ParseSplit(b[:i]); err != ErrSplit {
			t.Fatalf("%d bytes: %v", i, err)
		}
	}
	for _, at := range []int{0, 1000, 150_000, len(data) - 1} {
		other := bytes.Clone(data)
		other[at] ^= 1
		if out, err := s.Compress(ctx, []byte("a"), other, 2); err != ErrSplit || string(out) != "a" {
			t.Errorf("data changed at %d: %v", at, err)
		}
	}
	for _, other := range [][]byte{nil, data[1:], append(bytes.Clone(data), 0)} {
		if _, err := s.Compress(ctx, nil, other, 2); err != ErrSplit {
			t.Errorf("%d bytes of data: %v", len(other), err)
		}
	}
	stop, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Compress(stop, nil, data, 2); err != context.Canceled {
		t.Error(err)
	}
	if _, _, err := goldenState.Split(stop, nil, data, true, 0); err != context.Canceled {
		t.Error(err)
	}
	if _, _, err := (XZ{}).Split(ctx, nil, data, true, 0); err != ErrOptions {
		t.Error(err)
	}
}

// The format must never change, as splits are stored.
func TestGoldenSplit(t *testing.T) {
	const file = "testdata/split.bin"
	data := lzmatest.Mixed(lzmatest.NewRNG(7), 150_000)
	want, s, err := goldenState.Split(ctx, nil, data, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	if *updateState {
		if err := os.WriteFile(file, s.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	golden, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(golden, s.Bytes()) {
		t.Error("the split is another one")
	}
	if s, err = ParseSplit(golden); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Compress(ctx, nil, data, s.Places()); err != nil || !bytes.Equal(got, want) || s.Places() != 3 {
		t.Error("another output", err, s.Places())
	}
}

// With a right sum but anything in it, there may be errors but no panic.
func FuzzSplit(f *testing.F) {
	r := lzmatest.NewRNG(7)
	data := r.Noise(lzmatest.Mixed(r, 80_000), 90_000, 256)
	e := goldenState
	e.DictSize = 4096
	e.Props = Props{}
	for _, two := range []bool{false, true} {
		e.Fast = two
		_, s, err := e.Split(ctx, nil, data, true, 1)
		if two {
			_, s, err = e.Split2(ctx, nil, data, 1)
		}
		if err != nil || s.Places() < 2 {
			f.Fatal(err, s.Places())
		}
		b := s.Bytes()
		f.Add(b[:len(b)-4])
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := ParseSplit(binary.LittleEndian.AppendUint32(bytes.Clone(b), crc32.ChecksumIEEE(b)))
		if err != nil || s.e.DictSize > 1<<20 || s.e.Depth > 1000 {
			return
		}
		s.Compress(ctx, nil, data, 2)
	})
}
