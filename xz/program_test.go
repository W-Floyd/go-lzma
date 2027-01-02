// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"bytes"
	"context"
	"flag"
	"io"
	"strings"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
	"github.com/W-Floyd/go-lzma/lzma"
)

var update = flag.Bool("update", false, "rewrite the golden files with what the programs in LZMA_ORACLES say")

func programs(t testing.TB) (all []lzmatest.Compressor) {
	add := func(p Program, args string) {
		r := p.LZMA.Release
		all = append(all, lzmatest.Compressor{
			Name:    r.String() + strings.ReplaceAll(" "+args, " ", "_"),
			Program: "xz/cli/" + r.String() + "/xz",
			Args:    append([]string{"-c"}, strings.Fields(args)...),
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
	with := func(p Program, change func(p *Program)) Program {
		change(&p)
		return p
	}
	for _, r := range []lzma.XZRelease{lzma.XZ5_0_0, lzma.XZ5_2_5, lzma.XZ5_4_7, lzma.XZ5_6_0, lzma.XZ5_8_5} {
		add(New(r, 6, false), "")
		add(New(r, 0, false), "-0")
		add(with(New(r, 1, false), func(p *Program) { p.Check = CRC32 }), "-1 -C crc32")
		add(with(New(r, 1, false), func(p *Program) {
			p.Check = SHA256
			p.LZMA = r.Preset(6, false)
			p.LZMA.DictSize = 5000
			p.Filters = []Filter{{ID: X86}}
		}), "-C sha256 --x86 --lzma2=dict=5000")
		add(with(New(r, 1, false), func(p *Program) {
			p.Check = None
			p.LZMA = r.Preset(1, false)
			p.Filters = []Filter{{Delta, 4}, {ARM, 4096}, {IA64, 0}}
		}), "-C none --delta=dist=4 --arm=start=4096 --ia64 --lzma2=preset=1")
		if r < 50200 {
			continue
		}
		threads := func(p *Program) { p.Threaded = true }
		add(with(New(r, 1, false), threads), "-1 -T2")
		add(with(New(r, 1, false), func(p *Program) { p.Threaded, p.BlockSize = true, 5000 }), "-1 -T2 --block-size=5000")
		add(with(New(r, 1, false), func(p *Program) { p.Threaded, p.BlockSize = false, 5000 }), "-1 -T1 --block-size=5000")
		add(with(New(r, 1, false), func(p *Program) { p.Threaded, p.BlockList = false, []int64{3000, 3000, 700} }), "-1 -T1 --block-list=3000,,700")
		add(with(New(r, 1, false), func(p *Program) { p.Threaded, p.BlockList = true, []int64{10000, 10000, 3000} }),
			"-1 -T2 --block-list=10000,,3000")
		add(with(New(r, 1, false), func(p *Program) {
			p.Threaded, p.BlockSize, p.BlockList = true, 4000, []int64{10000, 10, 0}
		}), "-1 -T2 --block-size=4000 --block-list=10000,10,0")
	}
	for _, id := range []FilterID{PowerPC, ARMThumb, SPARC, ARM64, RISCV} {
		add(with(New(lzma.XZ5_8_5, 0, false), func(p *Program) { p.Filters = []Filter{{id, 0}} }), "--"+id.String()+" --lzma2=preset=0")
	}
	return all
}

func TestCompare(t *testing.T) {
	var some, small []lzmatest.Compressor
	for _, c := range programs(t) {
		if strings.Contains(c.Name, "--block-") {
			small = append(small, c)
		} else {
			some = append(some, c)
		}
	}
	inputs := func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "small", All: lzmatest.Generate([]int{0, 1, 3, 40, 20000}, seed, seeds)}}
	}
	lzmatest.Compare(t, small, inputs)
	lzmatest.Compare(t, some, inputs)
	lzmatest.Compare(t, some, func(int, int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "real", All: lzmatest.Real()}}
	})
}

// Blocks that do not compress are stored only if they are large.
func TestCompareStored(t *testing.T) {
	noise := lzmatest.NewRNG(1).Noise(nil, 26<<20, 256)
	var all []lzmatest.Compressor
	for _, c := range programs(t) {
		if strings.HasSuffix(c.Name, "_-1_-T2") {
			c.Args = append([]string{"--block-size=25165824"}, c.Args...)
			r, _ := lzma.ParseXZRelease(strings.Split(c.Name, "_")[0])
			p := New(r, 1, false)
			p.Threaded, p.BlockSize = true, 24<<20
			c.Compress = func(dst, src []byte) []byte { dst, _ = p.Compress(context.Background(), dst, src); return dst }
			all = append(all, c)
		}
	}
	lzmatest.Compare(t, all, func(int, int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "noise", All: []lzmatest.Input{{Name: "noise", Data: noise}}}}
	})
}

func TestGolden(t *testing.T) {
	all := lzmatest.Generate([]int{0, 1, 40, 20000}, 0, 1)
	lzmatest.Golden(t, programs(t), all, "testdata/xz.txt", *update)
}

func TestReader(t *testing.T) {
	all := lzmatest.Generate([]int{0, 1, 40, 20000, 300000}, 0, 1)
	for _, c := range programs(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var file, want []byte
			for i, in := range all {
				file = c.Compress(file, in.Data)
				file = append(file, make([]byte, i%3*4)...)
				want = append(want, in.Data...)
			}
			for _, workers := range []int{0, 1, 2, 5} {
				r := NewReader(bytes.NewReader(file))
				r.Workers = workers
				got, err := io.ReadAll(r)
				if err != nil || !bytes.Equal(got, want) {
					t.Errorf("%d workers: %d bytes of %d, %v", workers, len(got), len(want), err)
				}
			}
		})
	}
}

func TestCanceled(t *testing.T) {
	data := lzmatest.Words(lzmatest.NewRNG(5), 400_000)
	one, seven := New(lzma.XZ5_8_5, 6, false), NewSevenZip(2301, 5)
	blocks := one
	blocks.BlockSize = 100_000
	file, err := blocks.Compress(t.Context(), nil, data)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := Search{}.Find(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	lzmatest.Canceled(t, map[string]func(ctx context.Context) ([]byte, error){
		"one block": func(ctx context.Context) ([]byte, error) { return one.Compress(ctx, nil, data) },
		"blocks":    func(ctx context.Context) ([]byte, error) { return blocks.Compress(ctx, nil, data) },
		"recipe":    func(ctx context.Context) ([]byte, error) { return r.Compress(ctx, nil, data) },
		"7-Zip":     func(ctx context.Context) ([]byte, error) { return seven.Compress(ctx, nil, data) },
	})
}
