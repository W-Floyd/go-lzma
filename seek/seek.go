// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package seek reads from anywhere in compressed files, with an index of places where
// decoding can begin. BuildIndex of the packages xz, lzip and lzma makes one, or Build for
// LZMA in other formats.
package seek

import (
	"errors"
	"hash"
	"hash/crc32"
	"io"
	"math"
	"sort"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/filter"
)

var (
	// ErrCorrupt means that the compressed data are damaged.
	ErrCorrupt = coder.ErrCorrupt
	// ErrChecksum means that the data are damaged.
	ErrChecksum = errors.New("seek: wrong checksum")
	// ErrIndex means that an index is damaged, or not one that this version can read.
	ErrIndex = errors.New("seek: bad index")
	// ErrMismatch means that the index is of another file.
	ErrMismatch = errors.New("seek: the index is of another file")
)

// Index says where decoding can begin. It does not change, and can be used by several
// goroutines.
type Index struct {
	FileSize int64
	Size     int64 // of the data
	Parts    []Part

	print uint32 // of the file
}

// Part is what can be decoded alone: a block of .xz, a member of .lz or a stream of LZMA.
type Part struct {
	Offset int64 // in the file, of LZMA or LZMA2 without what is around it
	Packed int64 // the size there. LZMA may be shorter
	Start  int64 // in the data. Build sets it
	Size   int64 // of the data, or -1 for Build if it is unknown and there is an end marker

	LZMA2  bool
	Props  byte // (pb * 5 + lp) * 9 + lc, for LZMA
	Marker bool // LZMA must have an end marker. It may in any case
	// Zero is for lzip's version 0: there is a zero before the data that matches can refer to.
	Zero     bool
	DictSize uint32
	Filters  []Filter // as .xz has them, without LZMA2

	// Check has a hash and what it must be. Build calls it if it decodes the part.
	Check func() (hash.Hash, []byte, error)

	Points []Point // Build sets it
}

// Filter is a filter of .xz with its properties.
type Filter struct {
	ID    uint64
	Props []byte
}

// Point is a place in a part from which decoding can go on.
type Point struct {
	In  int64 // from Offset
	Out int64 // from Start

	raw    int64  // the size of the state
	packed []byte // the state
}

// StateSize is how much of the index the point takes.
func (p *Point) StateSize() int { return len(p.packed) }

// check looks at all that the code relies on.
func (p *Part) check(fileSize int64) error {
	if _, ok := coder.ParseProps(p.Props); !ok || p.Offset < 0 || p.Packed < 0 ||
		p.Offset > fileSize || p.Packed > fileSize-p.Offset ||
		p.Size < 0 && (p.Size != -1 || !p.LZMA2 && !p.Marker) ||
		p.LZMA2 && (p.Marker || p.Zero) || !p.LZMA2 && len(p.Filters) > 0 || len(p.Filters) > 3 {
		return ErrCorrupt
	}
	for _, f := range p.Filters {
		if _, err := filter.New(f.ID, f.Props, false); err != nil {
			return err
		}
	}
	return nil
}

// arrange sets where the parts start.
func (x *Index) arrange() error {
	x.Size = 0
	for i := range x.Parts {
		p := &x.Parts[i]
		if p.Size > math.MaxInt64-x.Size {
			return ErrCorrupt
		}
		p.Start = x.Size
		x.Size += p.Size
	}
	return nil
}

// find is the part that has the byte at off, which must be less than Size.
func (x *Index) find(off int64) int {
	return sort.Search(len(x.Parts), func(i int) bool { p := &x.Parts[i]; return p.Start+p.Size > off })
}

// from is the last point that is not behind off. That at the start is not in Points.
func (p *Part) from(off int64) *Point {
	i := sort.Search(len(p.Points), func(i int) bool { return p.Points[i].Out > off })
	if i == 0 {
		return &Point{}
	}
	return &p.Points[i-1]
}

// fingerprint is of both ends of a file, where the formats have checksums and sizes, or
// what all data had an effect on.
func fingerprint(r io.ReaderAt, size int64) (uint32, error) {
	var b [128]byte
	n := min(size, 64)
	if err := readFull(r, b[:n], 0); err != nil {
		return 0, err
	}
	if err := readFull(r, b[n:2*n], size-n); err != nil {
		return 0, err
	}
	return crc32.ChecksumIEEE(b[:2*n]), nil
}

func readFull(r io.ReaderAt, b []byte, off int64) error {
	n, err := r.ReadAt(b, off)
	switch {
	case n == len(b):
		return nil
	case err == io.EOF:
		return io.ErrUnexpectedEOF
	}
	return err
}
