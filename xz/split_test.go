// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
	"github.com/W-Floyd/go-lzma/lzma"
)

func TestSplit(t *testing.T) {
	ctx := context.Background()
	r := lzmatest.NewRNG(4)
	data := lzmatest.Words(lzmatest.NewRNG(4), 600_000)
	data = r.Noise(data, 300_000, 256)
	one := New(lzma.XZ5_8_5, 1, false)
	one.Threaded, one.Filters = false, []Filter{{ID: X86}}
	one.LZMA.DictSize = 1 << 16
	blocks := New(lzma.XZ5_8_5, 0, false)
	blocks.BlockSize = 290_000 // the last one is stored
	var files []byte
	for _, p := range []Program{one, blocks} {
		want, err := p.Compress(nil, data)
		if err != nil {
			t.Fatal(err)
		}
		got, s, err := p.Split(ctx, []byte("a"), data, 1)
		if err != nil || !bytes.Equal(got[1:], want) {
			t.Fatal("another output with Split", err)
		}
		if s, err = ParseSplits(s.Bytes()); err != nil {
			t.Fatal(err)
		}
		for _, workers := range []int{0, 1, 3, 9} {
			if got, err := p.CompressSplit(ctx, []byte("a"), data, s, workers); err != nil || !bytes.Equal(got[1:], want) {
				t.Fatal("another output with the splits", err)
			}
		}
		q := p
		q.LZMA.Nice++
		for name, wrong := range map[string]func() ([]byte, error){
			"options": func() ([]byte, error) { return q.CompressSplit(ctx, nil, data, s, 0) },
			"data":    func() ([]byte, error) { return p.CompressSplit(ctx, nil, data[1:], s, 0) },
			"none":    func() ([]byte, error) { return p.CompressSplit(ctx, nil, data, nil, 0) },
			"more":    func() ([]byte, error) { return p.CompressSplit(ctx, nil, data, append(slices.Clone(s), nil), 0) },
			"nil":     func() ([]byte, error) { return p.CompressSplit(ctx, nil, data, make(Splits, len(s)), 0) },
		} {
			if _, err := wrong(); err != lzma.ErrSplit {
				t.Errorf("%s: %v", name, err)
			}
		}
		files = append(files, want...)
	}
	seven, err := NewSevenZip(2301, 1).Compress(nil, data[:100_000])
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, seven...)

	recipe, plain, err := Search{}.Find(ctx, files)
	if err != nil {
		t.Fatal(err)
	}
	got, s, err := recipe.Split(ctx, nil, plain, 1)
	if err != nil || !bytes.Equal(got, files) {
		t.Fatal("another output with Split", err)
	}
	if n := len(s); n != 1+4+1 || s[0] == nil || s[0].Places() < 3 || s[5] != nil {
		t.Error(n, "splits")
	}
	if got, err := recipe.CompressSplit(ctx, nil, plain, s, 0); err != nil || !bytes.Equal(got, files) {
		t.Error("another output with the splits", err)
	}

	b := s.Bytes()
	for i := 0; i < len(b); i += 1 + i/50 {
		c := bytes.Clone(b)
		c[i] ^= 1
		if _, err := ParseSplits(c); err != lzma.ErrSplit {
			t.Fatalf("byte %d changed: %v", i, err)
		}
		if _, err := ParseSplits(b[:i]); err != lzma.ErrSplit {
			t.Fatalf("%d bytes: %v", i, err)
		}
	}
}
