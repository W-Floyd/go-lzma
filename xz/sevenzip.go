// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"context"
	"fmt"
	"strings"

	"github.com/W-Floyd/go-lzma/lzma"
)

// SevenZip is 7-Zip with its options, making an .xz file: "7z a -txz". NewSevenZip has the
// defaults. p7zip has the same numbers as the 7-Zip that it is made from.
type SevenZip struct {
	// LZMA has the release, which must be at least 9.04, and what -mx and -m0=lzma2 say. The
	// dictionary is made less for small files. Threads, Stream and BlockSize are not used.
	LZMA    lzma.SDK
	Filters []Filter // at most one, for -mf, with Start for Delta only
	Check   Check    // CRC32 by default
	// Threads is -mmt, or 0 for many. It matters if it is 1, and up to 3 with many data.
	Threads int
	// BlockSize is -m0=lzma2:c. 0 lets the program choose.
	BlockSize int64
	// Solid is -ms=on, from 17.01 on.
	Solid bool
}

// NewSevenZip is 7-Zip of a release with nothing but -mx, from 0 to 9. 5 is the default.
func NewSevenZip(release lzma.SDKRelease, level int) SevenZip {
	return SevenZip{LZMA: release.Level(level), Check: CRC32}
}

// plan has the encoder and layout of the blocks, and their sizes.
func (p SevenZip) plan(size int64) (e lzma.SDK, l layout, sizes []int64, err error) {
	e = p.LZMA
	r := e.Release.OrLatest()
	if r < 904 || len(p.Filters) > 1 || p.Threads < 0 || p.BlockSize < 0 || newSum(p.Check).Hash == nil && p.Check != None ||
		r < 921 && (len(p.Filters) > 0 || p.Check != CRC32) || r < 1701 && p.Solid {
		return e, l, nil, lzma.ErrOptions
	}
	for _, f := range p.Filters {
		if f.ID != Delta && f.Start != 0 || f.ID == ARM64 && r < 2301 || f.ID == RISCV && r < 2405 {
			return e, l, nil, lzma.ErrOptions
		}
		flags, err := f.flags()
		if err != nil {
			return e, l, nil, err
		}
		l.filters = append(l.filters, flags)
	}
	l.apply = p.Filters
	threads := int64(p.Threads)
	if threads == 0 {
		threads = 64
	}
	tree := e.Finder != lzma.HC4 && e.Finder != lzma.HC5
	e.Threads = tree && e.Algorithm != lzma.Fast && threads > 1
	if e.Threads {
		threads /= 2
	}
	threads = min(threads, 64)
	e.Stream = true
	e.BlockSize = 0
	block := p.BlockSize
	if r < 1701 {
		e = e.Reduced(size)
		if threads > 1 {
			if e.BlockSize = int(block); block == 0 {
				e.BlockSize = e.DefaultBlockSize()
			}
		}
		sizes = []int64{size}
	} else {
		switch {
		case p.Solid:
			block, threads = 0, 1
		case block == 0 && threads > 1:
			block = int64(e.Reduced(size).DefaultBlockSize())
		}
		if block == 0 {
			e = e.Reduced(size)
			sizes = []int64{size}
		} else {
			e = e.Reduced(min(size, block))
			for left := size; left > 0; left -= block {
				sizes = append(sizes, min(left, block))
			}
			threaded := threads > 1 && len(sizes) > 1
			if size%block == 0 && (!threaded || r < 2302) {
				sizes = append(sizes, 0)
			}
			l.packed, l.size = threaded, threaded
			e.Stream = !threaded || len(p.Filters) > 0
		}
	}
	l.filters = append(l.filters, filterFlags{idLZMA2, []byte{dictByte(e.DictSize)}})
	return e, l, sizes, nil
}

// Compress appends the .xz file to dst that the program makes of a file src.
func (p SevenZip) Compress(ctx context.Context, dst, src []byte) ([]byte, error) {
	return p.compress(ctx, dst, src, nil)
}

func (p SevenZip) compress(ctx context.Context, dst, src []byte, compress func(i int, dst, in []byte) ([]byte, error)) ([]byte, error) {
	e, l, sizes, err := p.plan(int64(len(src)))
	if err != nil {
		return dst, err
	}
	if compress == nil {
		compress = func(_ int, dst, in []byte) ([]byte, error) { return e.Compress2(ctx, dst, in) }
	}
	if _, err := e.Compress2(ctx, nil, nil); err != nil {
		return dst, err
	}
	return writeBlocks(dst, src, p.Check, sizes, func(int) layout { return l }, compress)
}

// String says it like the command: "7-Zip 23.01 -mx=9".
func (p SevenZip) String() string {
	e := p.LZMA
	e.Stream, e.BlockSize = false, 0
	e.Threads = e.Release.Level(5).Threads && e.Algorithm != lzma.Fast
	_, options, _ := strings.Cut(e.String(), ", level ")
	level, options, changed := strings.Cut(options, ",")
	if p.BlockSize > 0 {
		options = strings.TrimPrefix(fmt.Sprintf("%s,c=%db", options, p.BlockSize), ",")
		changed = true
	}
	s := "7-Zip " + e.Release.String() + " -mx=" + level
	if changed {
		o := strings.Split(options, ",")
		for i := range o {
			if strings.HasPrefix(o[i], "d=") {
				o[i] += "b"
			}
		}
		s += " -m0=lzma2:" + strings.Join(o, ":")
	}
	for _, f := range p.Filters {
		s += " -mf=" + f.ID.String()
		if f.ID == Delta {
			s += fmt.Sprint(":", f.Start)
		}
	}
	if p.Check != CRC32 {
		s += fmt.Sprint(" -mcrc=", p.Check.Size())
	}
	if p.Threads > 0 {
		s += fmt.Sprint(" -mmt=", p.Threads)
	}
	if p.Solid {
		s += " -ms=on"
	}
	return s
}
