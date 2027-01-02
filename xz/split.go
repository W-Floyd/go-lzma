// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"context"
	"encoding/binary"
	"hash/crc32"

	"github.com/W-Floyd/go-lzma/internal/parallel"
	"github.com/W-Floyd/go-lzma/lzma"
)

// Splits are what it takes to make large blocks again in parts at the same time: for each block
// of a file one, or nil if it is stored or no lzma.XZ makes it.
type Splits []*lzma.Split

// compressor is what Program and Recipe have in common. use gets the number of a block in the
// file and its encoder, or nil.
type compressor func(dst, src []byte, use func(i int, e lzma.Encoder, dst, in []byte) ([]byte, error)) ([]byte, int, error)

func (p Program) blocks(dst, src []byte, use func(i int, e lzma.Encoder, dst, in []byte) ([]byte, error)) ([]byte, int, error) {
	_, block, err := p.layout()
	if err != nil {
		return dst, 0, err
	}
	out, err := p.compress(dst, src, func(i int, dst, in []byte) ([]byte, error) { return use(i, p.LZMA, dst, in) })
	return out, len(p.cut(int64(len(src)), block)), err
}

// Split is Compress, and returns what makes the same faster the next time. Places to begin at are
// spacing bytes apart, or lzma.DefaultSpacing if it is 0.
func (p Program) Split(ctx context.Context, dst, src []byte, spacing int) ([]byte, Splits, error) {
	return split(ctx, p.blocks, dst, src, spacing)
}

// Split is Program.Split.
func (r Recipe) Split(ctx context.Context, dst, src []byte, spacing int) ([]byte, Splits, error) {
	return split(ctx, r.compress, dst, src, spacing)
}

// CompressSplit is Compress with what Split returned for the same program and src. It uses up
// to about so many goroutines, or as many as there are processors if workers is 0. The error is
// lzma.ErrSplit if the splits are of something else.
func (p Program) CompressSplit(ctx context.Context, dst, src []byte, s Splits, workers int) ([]byte, error) {
	return compressSplit(ctx, p.blocks, dst, src, s, workers)
}

// CompressSplit is Program.CompressSplit.
func (r Recipe) CompressSplit(ctx context.Context, dst, src []byte, s Splits, workers int) ([]byte, error) {
	return compressSplit(ctx, r.compress, dst, src, s, workers)
}

func split(ctx context.Context, all compressor, dst, src []byte, spacing int) ([]byte, Splits, error) {
	type found struct {
		i int
		s *lzma.Split
	}
	// Blocks are made at the same time.
	results := make(chan found)
	done := make(chan map[int]*lzma.Split)
	go func() {
		m := map[int]*lzma.Split{}
		for f := range results {
			m[f.i] = f.s
		}
		done <- m
	}()
	out, n, err := all(dst, src, func(i int, e lzma.Encoder, dst, in []byte) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return dst, err
		}
		x, ok := e.(lzma.XZ)
		if !ok {
			return e.Compress2(ctx, dst, in)
		}
		out, s, err := x.Split2(ctx, dst, in, spacing)
		if err == nil {
			results <- found{i, s}
		}
		return out, err
	})
	close(results)
	m := <-done
	if err != nil {
		return dst, nil, err
	}
	s := make(Splits, n)
	for i, x := range m {
		s[i] = x
	}
	return out, s, nil
}

func compressSplit(ctx context.Context, all compressor, dst, src []byte, s Splits, workers int) ([]byte, error) {
	workers = parallel.Workers(workers)
	blocks := make(chan struct{}, max(1, min(workers, len(s))))
	each := (workers + cap(blocks) - 1) / cap(blocks)
	out, n, err := all(dst, src, func(i int, e lzma.Encoder, dst, in []byte) ([]byte, error) {
		blocks <- struct{}{}
		defer func() { <-blocks }()
		if err := ctx.Err(); err != nil {
			return dst, err
		}
		x, ok := e.(lzma.XZ)
		switch {
		case i >= len(s) || ok != (s[i] != nil):
			return dst, lzma.ErrSplit
		case !ok:
			return e.Compress2(ctx, dst, in)
		}
		x.Release = x.Release.OrLatest()
		if s[i].Encoder() != x || !s[i].LZMA2() {
			return dst, lzma.ErrSplit
		}
		return s[i].Compress(ctx, dst, in, each)
	})
	if err == nil && n != len(s) {
		err = lzma.ErrSplit
	}
	if err != nil {
		return dst, err
	}
	return out, nil
}

// The format is in ../lzma/SPLIT.md.
const splitsMagic = "XZSPLIT\x01"

// Bytes returns the splits as ParseSplits takes them.
func (s Splits) Bytes() []byte {
	b := binary.AppendUvarint([]byte(splitsMagic), uint64(len(s)))
	for _, x := range s {
		if x == nil {
			b = append(b, 0)
			continue
		}
		one := x.Bytes()
		b = append(binary.AppendUvarint(b, uint64(len(one))), one...)
	}
	return binary.LittleEndian.AppendUint32(b, crc32.ChecksumIEEE(b))
}

// ParseSplits keeps b.
func ParseSplits(b []byte) (Splits, error) {
	end := len(b) - 4
	if end < len(splitsMagic) || string(b[:len(splitsMagic)]) != splitsMagic ||
		binary.LittleEndian.Uint32(b[end:]) != crc32.ChecksumIEEE(b[:end]) {
		return nil, lzma.ErrSplit
	}
	b = b[len(splitsMagic):end]
	number := func() (int, bool) {
		v, n := binary.Uvarint(b)
		if n <= 0 || v > uint64(len(b)-n) {
			return 0, false
		}
		b = b[n:]
		return int(v), true
	}
	count, ok := number() // each has a byte at least
	if !ok {
		return nil, lzma.ErrSplit
	}
	s := make(Splits, count)
	for i := range s {
		n, ok := number()
		if !ok {
			return nil, lzma.ErrSplit
		}
		if n == 0 {
			continue
		}
		var err error
		if s[i], err = lzma.ParseSplit(b[:n:n]); err != nil {
			return nil, err
		}
		b = b[n:]
	}
	if len(b) != 0 {
		return nil, lzma.ErrSplit
	}
	return s, nil
}
