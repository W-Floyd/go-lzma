// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"context"
	"io"

	"github.com/W-Floyd/go-lzma/seek"
)

// BuildIndex makes an index of the .lzma file that r has in its first size bytes. What
// follows the stream is ignored.
func BuildIndex(ctx context.Context, r io.ReaderAt, size int64, o seek.Options) (*seek.Index, error) {
	var b [HeaderSize]byte
	if size < HeaderSize {
		return nil, io.ErrUnexpectedEOF
	}
	if n, err := r.ReadAt(b[:], 0); n < len(b) {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	h, err := ParseHeader(b[:])
	if err != nil {
		return nil, err
	}
	return buildIndex(ctx, r, size, HeaderSize, h, o)
}

// BuildRawIndex is BuildIndex for LZMA without a header.
func BuildRawIndex(ctx context.Context, r io.ReaderAt, size int64, h Header, o seek.Options) (*seek.Index, error) {
	return buildIndex(ctx, r, size, 0, h, o)
}

func buildIndex(ctx context.Context, r io.ReaderAt, size, at int64, h Header, o seek.Options) (*seek.Index, error) {
	if _, err := newDecoder(h); err != nil {
		return nil, err
	}
	return seek.Build(ctx, r, size, []seek.Part{{
		Offset: at, Packed: size - at, Size: h.Size, Props: h.Props.Byte(), DictSize: h.DictSize, Marker: h.Size < 0,
	}}, o)
}
