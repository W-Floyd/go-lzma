// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import "context"

// Alone has the options of "lzma e" of the SDK for a file of a size, or -1 for standard input.
func (r SDKRelease) Alone(size int64) SDK {
	e := SDK{Release: r, Props: Props{3, 0, 2}, DictSize: 1 << 23, Algorithm: Normal, Finder: BT4, FastBytes: 128, Stream: true}
	if r.OrLatest() < 449 {
		e.Algorithm = Max
	}
	if r.OrLatest() >= 1505 {
		e.DictSize = 1 << 24
		for size >= 0 && e.DictSize > 1<<16 && int64(e.DictSize/2) >= size {
			e.DictSize /= 2
		}
	}
	return e
}

// Util has the options of LzmaUtil, a smaller program of the SDK from 4.58 on, that has none
// to choose.
func (r SDKRelease) Util() SDK {
	e := r.Level(5)
	e.Stream = true
	e.Threads = r.OrLatest() >= 2102
	return e
}

// Utils has the options of a level from 1 to 9 of the command lzma of LZMA Utils 4.32, which
// was there before xz. 7 is its default.
func Utils(level int) SDK {
	level = min(max(level, 1), 9)
	e := SDK{Release: 432, Props: Props{3, 0, 2}, DictSize: 1 << (16 + level), Algorithm: Max, Finder: BT4, FastBytes: 64, Stream: true}
	switch {
	case level == 1:
		e.DictSize, e.Algorithm, e.Finder = 1<<16, Fast, HC3
	case level == 2:
		e.DictSize, e.Algorithm, e.Finder = 1<<20, Fast, HC4
	case level == 3:
		e.Algorithm = Normal
	case level >= 8:
		e.FastBytes = 255
	case level >= 5:
		e.FastBytes = 128
	}
	return e
}

// Compress appends a .lzma file to dst as the programs above make it of a file: its size is in
// the header.
func (e SDK) Compress(ctx context.Context, dst, src []byte) ([]byte, error) {
	return Recipe{Header: Header{e.Props, e.HeaderDict(), int64(len(src))}, Encoder: e}.Compress(ctx, dst, src)
}

// CompressStream appends a .lzma file to dst as the programs above make it of their standard
// input: the size is not in the header, and there is an end marker.
func (e SDK) CompressStream(ctx context.Context, dst, src []byte) ([]byte, error) {
	return Recipe{Header: Header{e.Props, e.HeaderDict(), -1}, Marker: true, Encoder: e}.Compress(ctx, dst, src)
}
