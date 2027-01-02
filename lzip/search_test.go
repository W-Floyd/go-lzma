// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"bytes"
	"context"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
	"github.com/W-Floyd/go-lzma/lzma"
)

func TestFind(t *testing.T) {
	rng := lzmatest.NewRNG(12)
	mixed := lzmatest.Mixed(rng, 600000)
	split := New(Lzip, 122, 3)
	split.MemberSize = 100000
	volumes := New(Clzip, 0, 6)
	volumes.VolumeSize = 1 << 17
	blocks := New(Plzip, 0, 6)
	blocks.DataSize = 200000
	i := 0
	for want, p := range map[string]Program{
		"lzip 1.26 -6":            New(Lzip, 0, 6),
		"lzip 1.26 -9":            New(Lzip, 118, 9),
		"lzip 1.26 -0":            New(Lzip, 0, 0),
		"lzip 1.15 -6":            New(Lzip, 115, 6),
		"lzip 1.3 -9":             New(Lzip, 103, 9),
		"lzip 1.2 -5":             New(Lzip, 100, 5),
		"lzip 1.26 -3 -b 100000":  split,
		"lzip 1.26 -6 -b 131072":  volumes,
		"plzip 1.13 -6 -B 200000": blocks,
		"plzip 1.13 -1 -B 100000": {Tool: Plzip, DictSize: 1 << 20, MatchLength: 5, DataSize: 100000},
		"lzip 1.26 -6 -s 65536":   {Tool: Lzip, DictSize: 1 << 16, MatchLength: 36},
	} {
		if i++; testing.Short() && i > 2 {
			continue
		}
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			file, err := p.Compress(context.Background(), nil, mixed)
			if err != nil {
				t.Fatal(err)
			}
			all, plain, err := Search{}.Find(t.Context(), file)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(plain, mixed) {
				t.Error("wrong data")
			}
			if all[0].String() != want {
				t.Errorf("%v of %d", all[0], len(all))
			}
			for i := 0; i < len(all); i += 1 + len(all)/7 {
				if again, err := all[i].Compress(context.Background(), nil, plain); err != nil || !bytes.Equal(again, file) {
					t.Errorf("%v gives another file, %v", all[i], err)
				}
			}
		})
	}
}

func TestFindNothing(t *testing.T) {
	plain := lzmatest.Mixed(lzmatest.NewRNG(2), 50000)
	p := New(Lzip, 0, 6)
	p.MatchLength = 24
	file, _ := p.Compress(context.Background(), nil, plain)
	if all, _, err := (Search{}).Find(t.Context(), file); err != lzma.ErrNotFound {
		t.Error(all, err)
	}
	if all, _, err := (Search{Thorough: true}).Find(t.Context(), file); err != nil || all[0] != (Program{Lzip, 126, 53248, 24, false, 0, 0, 0}) {
		t.Error(all, err)
	}
	if _, _, err := (Search{Limit: 49999}).Find(t.Context(), file); err != lzma.ErrTooLarge {
		t.Error(err)
	}
	for n := range len(file) {
		if n%97 == 0 || n > len(file)-30 {
			if _, _, err := (Search{}).Find(t.Context(), file[:n]); err == nil {
				t.Error("found what made a part of", n)
			}
		}
	}
	if _, _, err := (Search{}).Find(t.Context(), append(file, 1, 2, 3)); err != lzma.ErrNotFound {
		t.Error("data behind it:", err)
	}
}
