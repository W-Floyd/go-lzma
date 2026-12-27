// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"testing"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

func compressors() (all []lzmatest.Compressor) {
	std := coder.Props{LC: 3, LP: 0, PB: 2}
	for _, c := range []struct {
		name string
		args []string
		o    Options
	}{
		{"0", []string{"preset=0"}, Options{std, 1 << 18, false, HC3, 128, 4, false, false, 0}},
		{"1", []string{"preset=1"}, Options{std, 1 << 20, false, HC4, 128, 8, false, false, 0}},
		{"3", []string{"preset=3"}, Options{std, 1 << 22, false, HC4, 273, 48, false, false, 0}},
		{"4", []string{"preset=4"}, Options{std, 1 << 22, true, BT4, 16, 24, false, false, 0}},
		{"6", []string{"preset=6"}, Options{std, 1 << 23, true, BT4, 64, 48, false, false, 0}},
		{"5e", []string{"preset=5e"}, Options{std, 1 << 23, true, BT4, 192, 112, false, false, 0}},
		{"9e", []string{"preset=9e"}, Options{std, 1 << 26, true, BT4, 273, 512, false, false, 0}},
		{"small-bt2", []string{"preset=6", "dict=4096", "mf=bt2", "nice=2", "depth=3", "lc=0", "lp=2", "pb=0"},
			Options{coder.Props{LC: 0, LP: 2, PB: 0}, 4096, true, BT2, 2, 3, false, false, 0}},
		{"small-bt3", []string{"preset=6", "dict=5000", "mf=bt3", "nice=20", "depth=9", "lc=1", "lp=1", "pb=4"},
			Options{coder.Props{LC: 1, LP: 1, PB: 4}, 5000, true, BT3, 20, 9, false, false, 0}},
		{"small-hc3", []string{"preset=6", "dict=70000", "mf=hc3", "nice=273", "depth=20", "lc=4", "lp=0", "pb=1"},
			Options{coder.Props{LC: 4, LP: 0, PB: 1}, 70000, true, HC3, 273, 20, false, false, 0}},
		{"small-fast", []string{"preset=1", "dict=4096", "mf=bt4", "nice=5", "depth=3"},
			Options{std, 4096, false, BT4, 5, 3, false, false, 0}},
		{"fast-bt2", []string{"preset=1", "dict=65536", "mf=bt2", "nice=273", "depth=0"},
			Options{std, 65536, false, BT2, 273, 152, false, false, 0}},
	} {
		all = append(all, lzmatest.Compressor{
			Name:     "lzma-" + c.name,
			Program:  "xz/xzenc/5.8.5",
			Args:     append([]string{"format=raw1"}, c.args...),
			Compress: func(dst, src []byte) []byte { return Encode(dst, src, c.o, true, nil) },
		}, lzmatest.Compressor{
			Name:     "lzma2-" + c.name,
			Program:  "xz/xzenc/5.8.5",
			Args:     append([]string{"format=raw2"}, c.args...),
			Compress: func(dst, src []byte) []byte { return Encode2(dst, src, c.o, nil) },
		})
	}
	for _, c := range []struct {
		name, preset string
		o            Options
	}{
		{"0", "0", Options{std, 1 << 18, false, HC3, 128, 4, true, true, 0}},
		{"2", "2", Options{std, 1 << 21, false, HC4, 273, 24, true, true, 0}},
	} {
		all = append(all, lzmatest.Compressor{
			Name:     "lzma2-5.2.0-" + c.name,
			Program:  "xz/xzenc/5.2.0",
			Args:     []string{"format=raw2", "preset=" + c.preset},
			Compress: func(dst, src []byte) []byte { return Encode2(dst, src, c.o, nil) },
		})
	}
	return all
}

func TestCompare(t *testing.T) { lzmatest.Compare(t, compressors(), lzmatest.Groups) }
