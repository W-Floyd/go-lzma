// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

// The search must find what made some data, or what always does the same.
func TestSearch(t *testing.T) {
	long := lzmatest.Mixed(lzmatest.NewRNG(3), 400000)
	short := lzmatest.Words(lzmatest.NewRNG(4), 30000)
	small := XZ5_2_5.Preset(6, false)
	small.DictSize, small.Props = 1<<16, Props{0, 2, 0}
	utils := SDKRelease(432).Level(0)
	utils.DictSize, utils.FastBytes, utils.Algorithm = 1<<23, 64, Max
	for i, e := range []Encoder{
		XZ5_8_5.Preset(6, false), XZ5_0_0.Preset(0, false), XZ5_2_0.Preset(2, false), XZ5_4_0.Preset(3, true), XZ4_999_9.Preset(3, false), small,
		SDKRelease(1900).Level(5), SDKRelease(2301).Level(9), SDKRelease(2301).Level(1), SDKRelease(920).Level(9), SDKRelease(457).Level(5), utils,
	} {
		if testing.Short() && i%6 != 1 {
			continue
		}
		t.Run(e.String(), func(t *testing.T) {
			t.Parallel()
			for _, plain := range [][]byte{long, short} {
				for _, two := range []bool{false, true} {
					var packed []byte
					var found []Encoder
					var err error
					if two {
						if packed, err = e.Compress2(context.Background(), nil, plain); err != nil {
							continue
						}
						found, err = Search{}.Find2(t.Context(), packed, plain, 0)
					} else {
						if packed, err = e.CompressRaw(context.Background(), nil, plain, true); err != nil {
							t.Fatal(err)
						}
						h := Header{Props: Props{3, 0, 2}, DictSize: 0}
						if e == Encoder(small) {
							h.Props, h.DictSize = small.Props, small.DictSize
						}
						found, err = Search{}.FindRaw(t.Context(), packed, plain, h)
					}
					if two && e == Encoder(small) {
						continue // the dictionary is not in the data
					}
					if err != nil {
						t.Fatal(err)
					}
					if !slices.ContainsFunc(found, func(f Encoder) bool { return f.class(len(plain)) == e.class(len(plain)) }) {
						t.Errorf("not found, but %v", found)
					}
				}
			}
		})
	}
}

func TestFindFile(t *testing.T) {
	plain := lzmatest.Mixed(lzmatest.NewRNG(5), 200000)
	file, _ := XZ5_2_5.Preset(7, false).Compress(context.Background(), nil, plain)
	r, got, err := Search{}.Find(t.Context(), file, 1<<20)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatal(err)
	}
	if r.String() != "liblzma from xz 5.8.5, preset 7" {
		t.Error(r)
	}
	if again, err := r.Compress(context.Background(), nil, plain); err != nil || !bytes.Equal(again, file) {
		t.Error("not the same file", err)
	}
	if n := len(r.Encoder.(XZ).Same()); n != 45 {
		t.Error(n, "releases")
	}
	file[len(file)/2]++
	if _, _, err := (Search{}).Find(t.Context(), file, 1<<20); err == nil {
		t.Error("found what made damaged data")
	}
}

func TestAlike(t *testing.T) {
	plain := lzmatest.Mixed(lzmatest.NewRNG(6), 300_000)
	xz, sdk := XZ5_8_5.Preset(6, false), SDKRelease(2301).Level(5)
	blocks := sdk
	blocks.BlockSize = 200_000
	xzWith := func(f func(e *XZ)) XZ { e := xz; f(&e); return e }
	sdkWith := func(e SDK, f func(e *SDK)) SDK { f(&e); return e }
	for name, c := range map[string]struct {
		a, b  Encoder
		alike bool
	}{
		"itself":              {xz, xz, true},
		"release":             {xz, xzWith(func(e *XZ) { e.Release = XZ5_0_0 }), true},
		"workers":             {xz, xzWith(func(e *XZ) { e.Workers = 3 }), true},
		"nice":                {xz, xzWith(func(e *XZ) { e.Nice = 65 }), false},
		"depth":               {xz, xzWith(func(e *XZ) { e.Depth = 5 }), false},
		"dictionary":          {xz, xzWith(func(e *XZ) { e.DictSize = 1 << 17 }), false},
		"refused":             {xzWith(func(e *XZ) { e.Nice = 1 }), xzWith(func(e *XZ) { e.Nice = 1 }), false},
		"another program":     {xz, sdk, false},
		"SDK":                 {sdk, sdkWith(sdk, func(e *SDK) { e.Release = 1900 }), true},
		"SDK fast bytes":      {sdk, sdkWith(sdk, func(e *SDK) { e.FastBytes = 33 }), false},
		"SDK blocks":          {sdk, blocks, false},
		"SDK other blocks":    {blocks, sdkWith(blocks, func(e *SDK) { e.BlockSize = 150_000 }), false},
		"SDK blocks and size": {blocks, sdkWith(blocks, func(e *SDK) { e.Stream = true }), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if Alike(c.a, c.b, len(plain)) != c.alike || Alike(c.b, c.a, len(plain)) != c.alike {
				t.Error("want", c.alike)
			}
			if c.alike {
				a, err := c.a.Compress2(context.Background(), nil, plain)
				b, err2 := c.b.Compress2(context.Background(), nil, plain)
				if err != nil || err2 != nil || !bytes.Equal(a, b) {
					t.Error("another output", err, err2)
				}
			}
		})
	}
}

func TestCanceled(t *testing.T) {
	data := lzmatest.Words(lzmatest.NewRNG(5), 400_000)
	all := map[string]func(ctx context.Context) ([]byte, error){}
	for _, e := range []Encoder{XZ5_8_5.Preset(0, false), XZ5_8_5.Preset(6, false), Utils(7), SDKRelease(1900).Level(1), SDKRelease(1900).Level(5)} {
		all[e.String()] = func(ctx context.Context) ([]byte, error) { return e.CompressRaw(ctx, nil, data, true) }
		if s, ok := e.(SDK); !ok || s.Release != 432 {
			all[e.String()+", LZMA2"] = func(ctx context.Context) ([]byte, error) { return e.Compress2(ctx, nil, data) }
		}
	}
	lzmatest.Canceled(t, all)
}
