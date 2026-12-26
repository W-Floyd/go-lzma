// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package sdk

import (
	"fmt"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

// releases are those that there are programs for, by their names.
var releases = []int{
	458, 459, 460, 461, 462, 463, 465, 904, 906, 910, 911, 918, 920, 921, 922, 935, 936, 938, 1505, 1506, 1512, 1514,
	1600, 1602, 1604, 1700, 1701, 1800, 1801, 1805, 1806, 1900, 2102, 2103, 2104, 2107, 2201, 2301, 2408, 2409, 2501, 2602, 2606,
}

// one is a compressor with options given as to the SDK.
func one(t *testing.T, release int, format string, p Params) lzmatest.Compressor {
	args := []string{"format=" + format, "input=mem"}
	add := func(name string, v int) {
		if v >= 0 {
			args = append(args, fmt.Sprint(name, "=", v))
		}
	}
	add("level", p.Level)
	if p.Dict > 0 {
		add("dict", int(p.Dict))
	}
	add("lc", p.LC)
	add("lp", p.LP)
	add("pb", p.PB)
	add("algo", p.Algo)
	add("fb", p.FB)
	add("bt", p.Tree)
	add("hash", p.Hash)
	if p.Cut > 0 {
		add("mc", p.Cut)
	}
	add("threads", p.Threads)
	if format == "raw2" {
		args = append(args, "blockthreads=1", "totalthreads=1")
		if p.Threads < 0 {
			t.Fatal("set the threads")
		}
	}
	return lzmatest.Compressor{
		Name:    fmt.Sprintf("%d-%s-%v", release, format, args[2:]),
		Program: fmt.Sprintf("sdk/%d/sdkenc", release),
		Args:    args,
		Compress: func(dst, src []byte) []byte {
			p := p
			if format == "raw1" || release >= 1701 {
				p.DataSize = int64(len(src))
			}
			o, ok := p.Options(release)
			if !ok {
				t.Error("refused")
				return nil
			}
			if format == "raw1" {
				return Encode(dst, src, o, false, nil)
			}
			return Encode2(dst, src, 0, nil, func(int) Options { return o })
		},
	}
}

func groups(sizes ...int) func(seed, seeds int) []lzmatest.Group {
	return func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: lzmatest.Generate(sizes, seed, seeds)}}
	}
}

func TestCompareLevels(t *testing.T) {
	var all []lzmatest.Compressor
	for _, r := range []int{458, 465, 920, 1604, 1805, 1900, 2102, 2301, 2409, 2606} {
		for level := range 10 {
			p := Unset
			p.Level = level
			all = append(all, one(t, r, "raw1", p))
			if r > 900 && level%4 == 1 {
				p.Threads = 1 + level/4%2
				all = append(all, one(t, r, "raw2", p))
			}
		}
	}
	lzmatest.Compare(t, all, groups(0, 1, 2, 3, 4, 5, 6, 7, 30, 500, 70000))
}

func TestCompareReleases(t *testing.T) {
	var all []lzmatest.Compressor
	for _, r := range releases {
		for _, level := range []int{1, 5} {
			p := Unset
			p.Level = level
			all = append(all, one(t, r, "raw1", p))
			if p.Threads = 1; r > 900 {
				all = append(all, one(t, r, "raw2", p))
			}
		}
	}
	lzmatest.Compare(t, all, groups(33, 4000, 80000))
}

func TestCompareOptions(t *testing.T) {
	var all []lzmatest.Compressor
	rng := lzmatest.NewRNG(8)
	for i := range 150 {
		r := releases[rng.N(len(releases))]
		p := Params{
			Level: rng.N(10), Dict: uint32(4096 + rng.N(1<<(8+rng.N(12)))), LC: rng.N(5), PB: rng.N(5),
			Algo: min(rng.N(4), 1), FB: 5 + rng.N(1+rng.N(269)), Tree: rng.N(2), Hash: 2 + rng.N(4), Cut: 1 + rng.N(1+rng.N(60)),
			Threads: 1 + rng.N(2), Reduce: -1, DataSize: -1,
		}
		p.LP = rng.N(5 - p.LC)
		format := "raw1"
		if r > 900 && i%3 == 0 {
			format = "raw2"
		}
		all = append(all, one(t, r, format, p))
	}
	lzmatest.Compare(t, all, groups(4, 5, 60, 700, 20000, 70000))
}

func TestCompareLarge(t *testing.T) {
	var all []lzmatest.Compressor
	for _, r := range []int{465, 920, 1604, 1900, 2301, 2606} {
		for _, level := range []int{1, 5, 9} {
			p := Unset
			p.Level, p.Threads = level, 1+level/9
			all = append(all, one(t, r, "raw1", p))
			if r > 900 {
				all = append(all, one(t, r, "raw2", p))
			}
		}
	}
	lzmatest.Compare(t, all, func(seed, seeds int) []lzmatest.Group { return lzmatest.Groups(seed, seeds)[5:] })
}

// Releases without levels, with random options.
func TestCompareOld(t *testing.T) {
	var all []lzmatest.Compressor
	rng := lzmatest.NewRNG(9)
	finders := []struct {
		name       string
		tree, hash int
	}{{"bt4", 1, 4}, {"bt2", 1, 2}, {"bt3", 1, 3}, {"hc4", 0, 4}, {"hc3", 0, 3}, {"bt4b", 1, BT4b}}
	for i := range 220 {
		r := []int{457, 449, 443, 439, 434, 432, 430, 427, 423, 4327}[i%10]
		p := Unset
		p.Dict, p.Algo = uint32(1)<<(12+rng.N(9)), rng.N(3)
		p.FB = 5 + rng.N(1+rng.N(268))
		p.LC = rng.N(5)
		p.LP, p.PB = rng.N(5-p.LC), rng.N(5)
		name, release := fmt.Sprint(r), r
		n := 6
		if r == 4327 {
			name, release = "utils4327", 432
		} else if r >= 434 {
			n = 4
		}
		f := finders[rng.N(n)]
		if r == 4327 && f.name != "hc3" && f.name != "hc4" {
			f = finders[0]
		}
		p.Tree, p.Hash = f.tree, f.hash
		args := []string{"format=raw1", "mf=" + f.name, fmt.Sprint("dict=", p.Dict), fmt.Sprint("algo=", p.Algo), fmt.Sprint("fb=", p.FB),
			fmt.Sprint("lc=", p.LC), fmt.Sprint("lp=", p.LP), fmt.Sprint("pb=", p.PB)}
		if r >= 434 && r < 500 && i%3 == 0 {
			p.Cut = 1 + rng.N(40)
			args = append(args, fmt.Sprint("mc=", p.Cut))
		}
		o, ok := p.Options(release)
		if !ok {
			t.Fatal("refused", args)
		}
		all = append(all, lzmatest.Compressor{
			Name:     fmt.Sprintf("%s-%v", name, args[1:]),
			Program:  "sdk/" + name + "/sdkenc",
			Fresh:    p.Algo == 0 && p.Hash < 4 && r < 500, // it reads behind the end
			Args:     args,
			Compress: func(dst, src []byte) []byte { return Encode(dst, src, o, false, nil) },
		})
	}
	lzmatest.Compare(t, all, groups(0, 1, 2, 3, 4, 5, 6, 60, 700, 20000, 70000))
}
