// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"context"
	"flag"
	"fmt"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

var update = flag.Bool("update", false, "rewrite the golden files with what the programs in LZMA_ORACLES say")

func presetName(i int) string {
	s := fmt.Sprint(i % 10)
	if i >= 10 {
		s += "e"
	}
	return s
}

func compressorsXZ(t *testing.T, r XZRelease, format string, presets ...int) (all []lzmatest.Compressor) {
	for _, i := range presets {
		e := r.Preset(i%10, i >= 10)
		all = append(all, lzmatest.Compressor{
			Name:    r.String() + "-" + format + "-" + presetName(i),
			Program: "xz/xzenc/" + r.String(),
			Args:    []string{"format=" + format, "preset=" + presetName(i)},
			Compress: func(dst, src []byte) (out []byte) {
				var err error
				if format == "alone" {
					out, err = e.Compress(context.Background(), dst, src)
				} else {
					out, err = e.Compress2(context.Background(), dst, src)
				}
				if err != nil {
					t.Error(err)
				}
				return out
			},
		})
	}
	return all
}

func allXZ(t *testing.T) (all []lzmatest.Compressor) {
	all = append(all, compressorsXZ(t, XZ4_999_9, "alone", lzmatest.UpTo(20)...)...)
	all = append(all, compressorsXZ(t, XZ5_8_5, "alone", lzmatest.UpTo(20)...)...)
	all = append(all, compressorsXZ(t, XZ4_999_9, "raw2", 1, 6)...)
	all = append(all, compressorsXZ(t, XZ5_0_0, "raw2", 0, 6)...)
	all = append(all, compressorsXZ(t, XZ5_2_0, "raw2", 0, 1, 2, 6)...)
	all = append(all, compressorsXZ(t, XZ5_4_0, "raw2", 0, 6)...)
	return append(all, compressorsXZ(t, XZ5_8_5, "raw2", 0, 1, 2, 6, 16)...)
}

func TestCompareXZ(t *testing.T) {
	lzmatest.Compare(t, allXZ(t), func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{
			{Name: "small", All: lzmatest.Generate(lzmatest.UpTo(60), seed+1, seeds)},
			{Name: "large", All: lzmatest.Generate([]int{5000, 70000, 100000}, seed+1, seeds)},
		}
	})
}

// Every release gives what the ones that are said to be the same do.
func TestCompareReleasesXZ(t *testing.T) {
	var all []lzmatest.Compressor
	for _, r := range xzReleases {
		all = append(all, compressorsXZ(t, r, "raw2", 1, 6)...)
	}
	lzmatest.Compare(t, all, func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: lzmatest.Generate([]int{50, 3000, 70000}, seed+2, seeds)}}
	})
}

func TestGoldenXZ(t *testing.T) {
	lzmatest.Golden(t, allXZ(t), lzmatest.GoldenInputs(), "testdata/xz.txt", *update)
}

func TestXZString(t *testing.T) {
	own := XZ5_2_5.Preset(9, false)
	own.DictSize = 100000
	own.Nice = 100
	for want, e := range map[string]XZ{
		"liblzma from xz 5.8.5, preset 6e":                     XZRelease(0).Preset(6, true),
		"liblzma from xz 4.999.9beta, preset 0":                XZ4_999_9.Preset(0, false),
		"liblzma from xz 5.2.5, preset 4,dict=100000,nice=100": own,
		"liblzma from xz 5.1.4beta, preset 3,dict=8388608":     {Release: XZ5_1_4, Props: Props{3, 0, 2}, DictSize: 8 << 20, Fast: true, Finder: HC4, Nice: 273, Depth: 48},
	} {
		if got := e.String(); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	for _, r := range xzReleases {
		if got, err := ParseXZRelease(r.String()); got != r || err != nil {
			t.Errorf("%v: %v, %v", r, got, err)
		}
	}
}

// Random options, on inputs of all kinds.
func TestCompareOptionsXZ(t *testing.T) {
	var all []lzmatest.Compressor
	r := lzmatest.NewRNG(5)
	for i := range 60 {
		e := XZ{
			Release:  XZ5_8_5,
			DictSize: uint32(4096 + r.N(1<<(8+r.N(12)))),
			Fast:     r.N(4) == 0,
			Finder:   HC3 + Finder(r.N(5)),
			Nice:     2 + r.N(1+r.N(272)),
			Depth:    r.N(1 + r.N(60)),
		}
		e.Props.LC = r.N(5)
		e.Props.LP = r.N(5 - e.Props.LC)
		e.Props.PB = r.N(5)
		mode, format := "normal", "raw2"
		if e.Fast {
			mode = "fast"
		}
		if i%2 == 0 {
			format = "raw1"
		}
		all = append(all, lzmatest.Compressor{
			Name:    fmt.Sprintf("%d-%s", i, format),
			Program: "xz/xzenc/5.8.5",
			Args: []string{"format=" + format, "preset=6", fmt.Sprint("dict=", e.DictSize), "mode=" + mode, "mf=" + e.Finder.String(),
				fmt.Sprint("nice=", e.Nice), fmt.Sprint("depth=", e.Depth), fmt.Sprint("lc=", e.Props.LC),
				fmt.Sprint("lp=", e.Props.LP), fmt.Sprint("pb=", e.Props.PB)},
			Compress: func(dst, src []byte) []byte {
				if format == "raw1" {
					dst, _ = e.CompressRaw(context.Background(), dst, src, true)
				} else {
					dst, _ = e.Compress2(context.Background(), dst, src)
				}
				return dst
			},
		})
	}
	lzmatest.Compare(t, all, func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: lzmatest.Generate([]int{50, 700, 3000, 20000, 70000}, seed+3, seeds)}}
	})
}
