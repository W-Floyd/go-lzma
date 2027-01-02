// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
	"github.com/W-Floyd/go-lzma/lzma"
)

func allSevenZip(t *testing.T) (all []lzmatest.Compressor) {
	for _, r := range []lzma.SDKRelease{920, 1602, 2102, 2301, 2409, 2606} {
		program := fmt.Sprintf("sdk/%d/7zr", r)
		if r < 1700 {
			program = fmt.Sprintf("sdk/p7zip%d/7za", r)
		}
		add := func(p SevenZip, args ...string) {
			all = append(all, lzmatest.Compressor{
				Name:    fmt.Sprint(r, strings.Join(args, "")),
				Program: program,
				Args:    slices.Concat([]string{"a", "-txz", "-an", "-so"}, args, []string{"IN"}),
				Command: true,
				Compress: func(dst, src []byte) []byte {
					out, err := p.Compress(context.Background(), dst, src)
					if err != nil {
						t.Error(err)
					}
					return out
				},
			})
		}
		for level := range 10 {
			add(NewSevenZip(r, level), fmt.Sprint("-mx=", level))
		}
		p := NewSevenZip(r, 5)
		p.Threads = 1
		add(p, "-mmt=1")
		if r < 921 {
			continue
		}
		p.BlockSize = 20000
		add(p, "-mmt=1", "-m0=lzma2:c=20000b")
		p.Threads = 4
		add(p, "-mmt=4", "-m0=lzma2:c=20000b")
		p.Check, p.Filters = CRC64, []Filter{{Delta, 3}}
		add(p, "-mmt=4", "-m0=lzma2:c=20000b", "-mf=delta:3", "-mcrc=8")
		if r < 1700 {
			continue
		}
		p = NewSevenZip(r, 1)
		p.Solid, p.Filters = true, []Filter{{ID: X86}}
		add(p, "-mx=1", "-ms=on", "-mf=bcj")
		p = NewSevenZip(r, 1)
		p.BlockSize = 5000
		add(p, "-mx=1", "-mmt=8", "-m0=lzma2:c=5000b")
	}
	return all
}

func TestCompareSevenZip(t *testing.T) {
	lzmatest.Compare(t, allSevenZip(t), func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: lzmatest.Generate([]int{0, 7, 20000, 40000, 65000, 300000}, seed+6, seeds)}}
	})
}

func TestGoldenSevenZip(t *testing.T) {
	lzmatest.Golden(t, allSevenZip(t), lzmatest.Generate([]int{0, 1, 300, 40000, 70001}, 0, 1), "testdata/7zip.txt", *update)
}
