// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

var update = flag.Bool("update", false, "rewrite the golden files with what the programs in LZMA_ORACLES say")

func compressor(t testing.TB, p Program, args ...string) lzmatest.Compressor {
	dir := p.Tool.String()
	if p.Tool == Lzip {
		dir = "cli"
	}
	r := p.Tool.release(p.Release).String()
	return lzmatest.Compressor{
		Name:    p.Tool.String() + "-" + r + "-" + strings.Join(args, "-"),
		Program: "lzip/lzipenc",
		Args:    append([]string{"bin=ORACLES/lzip/" + dir + "/" + r + "/" + p.Tool.String()}, args...),
		Compress: func(dst, src []byte) []byte {
			dst, err := p.Compress(context.Background(), dst, src)
			if err != nil {
				t.Error(err)
			}
			return dst
		},
	}
}

func compressors(t testing.TB, levels ...int) (all []lzmatest.Compressor) {
	for tool := Lzip; tool <= Plzip; tool++ {
		for _, r := range tool.Releases() {
			for _, level := range levels {
				all = append(all, compressor(t, New(tool, r, level), fmt.Sprint("level=", level)))
			}
		}
	}
	return all
}

func TestCompareLevels(t *testing.T) {
	lzmatest.Compare(t, compressors(t, 1, 2, 3, 4, 5, 6, 7, 8, 9), func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: lzmatest.Generate([]int{0, 2000, 40000}, seed, seeds)[24:36]}}
	})
}

func fasts(t testing.TB) (all []lzmatest.Compressor) {
	for tool := Lzip; tool <= Plzip; tool++ {
		for _, r := range tool.Releases() {
			if New(tool, r, 0).Fast || tool != Lzip && r > 101 {
				all = append(all, compressor(t, New(tool, r, 0), "level=0"))
			}
		}
	}
	return all
}

func TestCompareFast(t *testing.T) {
	lzmatest.Compare(t, fasts(t), func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: lzmatest.Generate([]int{0, 2000, 70000}, seed, seeds)}}
	})
}

// Members, volumes and pieces.
func TestCompareSplit(t *testing.T) {
	var all []lzmatest.Compressor
	for tool := Lzip; tool <= Minilzip; tool++ {
		for _, r := range tool.Releases() {
			if tool == Lzip && r < 104 {
				continue
			}
			p := New(tool, r, 1)
			p.MemberSize = 100000
			all = append(all, compressor(t, p, "level=1", "b=100000"))
			p.VolumeSize = 170000
			all = append(all, compressor(t, p, "level=1", "b=100000", "S=170000"))
			if p = New(tool, r, 0); p.Fast {
				p.MemberSize = 123456
				all = append(all, compressor(t, p, "level=0", "b=123456"))
			}
		}
	}
	for _, r := range Plzip.Releases()[5:] {
		p := New(Plzip, r, 1)
		p.DataSize = 100000
		all = append(all, compressor(t, p, "level=1", "B=100000"))
	}
	lzmatest.Compare(t, all, func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: []lzmatest.Input{
			{Name: "mixed", Data: lzmatest.Mixed(lzmatest.NewRNG(seed), 1200000)},
			{Name: "noise", Data: lzmatest.NewRNG(seed).Noise(nil, 500000, 200)},
			{Name: "words", Data: lzmatest.Words(lzmatest.NewRNG(seed), 700000)},
		}}}
	})
}

func TestGolden(t *testing.T) {
	lzmatest.Golden(t, append(compressors(t, 1, 6, 9), fasts(t)...), lzmatest.Generate([]int{0, 1, 40, 300, 20000}, 0, 1), "testdata/lzip.txt", *update)
}

func TestReader(t *testing.T) {
	all := lzmatest.Generate([]int{0, 1, 40, 70000}, 0, 1)
	for _, r := range []Release{1, 103, 104, 126} {
		var file, want []byte
		for _, in := range all {
			file, _ = New(Lzip, r, 6).Compress(context.Background(), file, in.Data)
			want = append(want, in.Data...)
		}
		got, err := io.ReadAll(NewReader(bytes.NewReader(append(file, "trailing"...))))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%v: %d bytes of %d, %v", r, len(got), len(want), err)
		}
	}
}

func TestRelease(t *testing.T) {
	for tool := Lzip; tool <= Plzip; tool++ {
		for _, r := range tool.Releases() {
			if got, err := ParseRelease(r.String()); got != r || err != nil {
				t.Errorf("%v: %v, %v", r, got, err)
			}
		}
	}
	if got := New(Lzip, 0, 9).String(); got != "lzip 1.26 -9" {
		t.Error(got)
	}
}

func TestCanceled(t *testing.T) {
	data := lzmatest.Words(lzmatest.NewRNG(5), 400_000)
	all := map[string]func(ctx context.Context) ([]byte, error){}
	for _, p := range []Program{New(Lzip, 126, 0), New(Lzip, 126, 6), New(Plzip, 113, 6)} {
		all[p.String()] = func(ctx context.Context) ([]byte, error) { return p.Compress(ctx, nil, data) }
	}
	several := New(Plzip, 113, 6)
	several.DataSize = 100_000
	all["several members"] = func(ctx context.Context) ([]byte, error) { return several.Compress(ctx, nil, data) }
	lzmatest.Canceled(t, all)
}
