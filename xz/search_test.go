// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
	"github.com/W-Floyd/go-lzma/lzma"
)

func TestFind(t *testing.T) {
	rng := lzmatest.NewRNG(11)
	mixed := lzmatest.Mixed(rng, 700000)
	noisy := append(append([]byte(nil), mixed[:100000]...), rng.Noise(nil, 300000, 256)...)
	with := func(p Program, f func(*Program)) Program {
		f(&p)
		return p
	}
	latest := New(0, 6, false)
	old := New(lzma.XZ5_2_5, 6, false)
	zip := func(r lzma.SDKRelease, level int, f func(*SevenZip)) []byte {
		p := NewSevenZip(r, level)
		f(&p)
		out, err := p.Compress(context.Background(), nil, mixed)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for i, c := range []struct {
		want  string
		p     Program
		file  []byte
		plain []byte
	}{
		{want: "xz 5.8.5 -6", p: latest, plain: mixed},
		{want: "xz 5.4.7 -6", p: old, plain: mixed},
		{want: "xz 5.2.0 -1", p: New(lzma.XZ5_2_0, 1, false), plain: mixed},
		{want: "xz 5.8.5 -6", p: latest},
		{want: "xz 5.4.7 -9e", p: New(lzma.XZ5_4_0, 9, true), plain: mixed},
		{want: "xz 5.8.5 -0 --check=sha256", p: with(New(0, 0, false), func(p *Program) { p.Check = SHA256 }), plain: mixed},
		{want: "xz 5.8.5 -6 --block-size=100000", p: with(latest, func(p *Program) { p.BlockSize = 100000 }), plain: mixed},
		{want: "xz 5.8.5 -6 --block-size=100000", p: with(latest, func(p *Program) { p.BlockSize = 100000 }), plain: noisy},
		{want: "xz 5.4.7 -6 --block-size=100000", p: with(old, func(p *Program) { p.BlockSize = 100000 }), plain: noisy},
		{want: "xz 5.8.5 -6 --block-list=1000,300000,5000,0", p: with(latest, func(p *Program) { p.BlockList = []int64{1000, 300000, 5000, 0} }), plain: mixed},
		{want: "xz 5.8.5 -6 --block-size=34359738368", p: with(latest, func(p *Program) { p.BlockSize = 1 << 35 }), plain: mixed},
		{want: "xz 5.8.5 --x86 --delta=dist=4 --lzma2=preset=6", p: with(latest, func(p *Program) { p.Filters = []Filter{{ID: X86}, {Delta, 4}} }), plain: mixed},
		{want: "xz 5.8.5 --riscv=start=4096 --lzma2=preset=6 -T1", p: with(latest, func(p *Program) { p.Filters, p.Threaded = []Filter{{RISCV, 4096}}, false }), plain: mixed},
		{want: "xz 5.4.7 --lzma2=preset=7,lc=4", p: with(New(lzma.XZ5_2_5, 7, false), func(p *Program) { p.LZMA.Props.LC = 4 }), plain: mixed},
		{want: "7-Zip 26.06 -mx=5", file: zip(0, 5, func(p *SevenZip) {}), plain: mixed},
		{want: "7-Zip 26.06 -mx=9", file: zip(2301, 9, func(p *SevenZip) {}), plain: mixed},
		{want: "7-Zip 26.06 -mx=1 -m0=lzma2:c=200000b", file: zip(0, 1, func(p *SevenZip) { p.BlockSize = 200000 }), plain: mixed},
		{want: "7-Zip 23.01 -mx=5 -m0=lzma2:c=350000b", file: zip(2102, 5, func(p *SevenZip) { p.BlockSize = 350000 }), plain: mixed},
		{want: "7-Zip 19.00 -mx=1 -mf=delta:2 -mcrc=8", file: zip(1900, 1, func(p *SevenZip) { p.Filters, p.Check = []Filter{{Delta, 2}}, CRC64 }), plain: mixed},
	} {
		if testing.Short() && i%6 != 1 {
			continue
		}
		t.Run(c.want, func(t *testing.T) {
			t.Parallel()
			file := c.file
			if file == nil {
				var err error
				if file, err = c.p.Compress(context.Background(), nil, c.plain); err != nil {
					t.Fatal(err)
				}
			}
			r, plain, err := Search{}.Find(t.Context(), file)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(plain, c.plain) {
				t.Error("wrong data")
			}
			if r.String() != c.want {
				t.Errorf("%v", r)
			}
			if again, err := r.Compress(context.Background(), nil, plain); err != nil || !bytes.Equal(again, file) {
				t.Error("the recipe gives another file", err)
			}
			if p := r.Streams[0].Program; p != nil {
				if again, err := p.Compress(context.Background(), nil, plain); err != nil || !bytes.Equal(again, file) {
					t.Error("the program gives another file", err)
				}
			}
			if p := r.Streams[0].SevenZip; p != nil {
				if again, err := p.Compress(context.Background(), nil, plain); err != nil || !bytes.Equal(again, file) {
					t.Error("the program gives another file", err)
				}
			}
			if _, err := r.Compress(context.Background(), nil, append(plain, 0)); err != lzma.ErrOptions {
				t.Error("too much data:", err)
			}
		})
	}
}

func TestFindSeveral(t *testing.T) {
	a, b := lzmatest.Words(lzmatest.NewRNG(1), 40000), lzmatest.Mixed(lzmatest.NewRNG(2), 50000)
	file, _ := New(0, 6, false).Compress(context.Background(), nil, a)
	file = append(file, make([]byte, 8)...)
	file, _ = New(lzma.XZ5_2_5, 2, false).Compress(context.Background(), file, b)
	r, plain, err := Search{}.Find(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := r.Compress(context.Background(), nil, plain); err != nil || !bytes.Equal(again, file) || len(r.Streams) != 2 || r.Streams[0].Padding != 8 {
		t.Error(r, err)
	}
}

func TestFindNothing(t *testing.T) {
	plain := lzmatest.Mixed(lzmatest.NewRNG(2), 50000)
	good, _ := New(0, 6, false).Compress(context.Background(), nil, plain)
	if _, _, err := (Search{Limit: 49999}).Find(t.Context(), good); err != lzma.ErrTooLarge {
		t.Error(err)
	}
	for n := range 60 {
		if _, _, err := (Search{}).Find(t.Context(), good[:n]); err == nil {
			t.Error("found what made a part of", n)
		}
	}
	// What no encoder does: a match finder that finds little.
	odd := New(0, 6, false)
	odd.LZMA.Depth, odd.LZMA.Nice = 3, 77
	file, _ := odd.Compress(context.Background(), nil, plain)
	if r, _, err := (Search{}).Find(t.Context(), file); !errors.Is(err, lzma.ErrNotFound) {
		t.Error(r, err)
	}
}

// Damaged files give errors, or what is found makes them again.
func FuzzFind(f *testing.F) {
	plain := lzmatest.Words(lzmatest.NewRNG(5), 300)
	p := New(0, 1, false)
	p.Filters, p.BlockSize = []Filter{{Delta, 2}}, 200
	good, _ := p.Compress(context.Background(), nil, plain)
	f.Add(good)
	other, _ := NewSevenZip(0, 1).Compress(context.Background(), nil, plain)
	f.Add(append(good, other...))
	some := lzma.Search{Workers: 1, Encoders: []lzma.Encoder{lzma.LatestXZ.Preset(1, false), lzma.LatestSDK.Level(1)}}
	f.Fuzz(func(t *testing.T, file []byte) {
		r, plain, err := Search{Search: some, Limit: 1 << 20}.Find(t.Context(), file)
		if err != nil {
			return
		}
		if again, err := r.Compress(context.Background(), nil, plain); err != nil || !bytes.Equal(again, file) {
			t.Error("another file", err)
		}
	})
}
