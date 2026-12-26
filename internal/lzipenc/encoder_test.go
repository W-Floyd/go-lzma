// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzipenc

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

// releases has a release for each engine.
var releases = []struct {
	name   string
	engine int
}{
	{"0.2", 1}, {"0.3", 3}, {"1.1", 1}, {"1.2", 102}, {"1.3", 103}, {"1.4", 104}, {"1.5", 105}, {"1.7", 105}, {"1.8", 108},
	{"1.10", 108}, {"1.11", 111}, {"1.12", 112}, {"1.13", 112}, {"1.14", 114}, {"1.15", 114}, {"1.16", 116}, {"1.19", 116}, {"1.26", 116},
}

func compressors() (all []lzmatest.Compressor) {
	add := func(name string, engine int, args string, dict uint32, limit int, fast bool) {
		// These crash on macOS.
		if name == "0.2" && dict >= 1<<14 && dict < 1<<20 || (name == "0.3" || name == "1.1") && dict == 1<<12 {
			return
		}
		list := []string{"bin=" + "ORACLES/lzip/cli/" + name + "/lzip"}
		for len(args) > 0 {
			var a string
			fmt.Sscan(args, &a)
			list = append(list, a)
			args = args[min(len(args), len(a)+1):]
		}
		all = append(all, lzmatest.Compressor{
			Name:    fmt.Sprintf("%s-%v", name, list[1:]),
			Program: "lzip/lzipenc",
			Args:    list,
			// The header and trailer are only as far as needed to compare.
			Compress: func(dst, src []byte) []byte {
				o := Options{Engine: engine, Dict: dict, Limit: limit, Fast: fast}
				code := byte(0)
				for 1<<code < o.Dict {
					code++
				}
				switch n := uint32(max(4096, len(src))); {
				case engine >= 105:
					o.Dict = min(o.Dict, n)
					code = 0
					for 1<<code < o.Dict {
						code++
					}
					if code > 12 {
						code |= byte((uint32(1)<<code-o.Dict)/(1<<code/16)) << 5
					}
				case engine >= 103:
					for code > 12 && 1<<(code-1) >= len(src) {
						code--
					}
					o.Dict = 1 << code
				}
				version := byte(0)
				if engine >= 104 {
					version = 1
				}
				at := len(dst)
				dst, _ = Encode(append(dst, 'L', 'Z', 'I', 'P', version, code), src, o, nil)
				dst = binary.LittleEndian.AppendUint32(dst, crc32.ChecksumIEEE(src))
				dst = binary.LittleEndian.AppendUint64(dst, uint64(len(src)))
				if version > 0 {
					dst = binary.LittleEndian.AppendUint64(dst, uint64(len(dst)-at+8))
				}
				return dst
			},
		})
	}
	for _, r := range releases {
		add(r.name, r.engine, "s=65536 m=8", 1<<16, 8, false)
		add(r.name, r.engine, "s=4096 m=36", 1<<12, 36, false)
		add(r.name, r.engine, "s=1048576 m=64", 1<<20, 64, false)
		add(r.name, r.engine, "s=8388608 m=252", 1<<23, 252, false)
		add(r.name, r.engine, "s=32768 m=13", 1<<15, 13, false)
		if r.engine > 3 {
			add(r.name, r.engine, "s=33554432 m=273", 1<<25, 273, false)
		}
		if r.engine >= 111 {
			add(r.name, r.engine, "level=0", 1<<16, 16, true)
		}
	}
	return all
}

func TestCompare(t *testing.T) {
	lzmatest.Compare(t, compressors(), func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{
			{Name: "small", All: lzmatest.Generate([]int{0, 1, 2, 3, 4, 5, 15, 16, 17, 40, 500}, seed, seeds)},
			{Name: "large", All: lzmatest.Generate([]int{5000, 70000}, seed, seeds)},
			{Name: "real", All: lzmatest.Real()[1:]},
		}
	})
}
