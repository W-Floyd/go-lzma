// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash"
	"io"
	"slices"

	"github.com/W-Floyd/go-lzma/seek"
)

// BuildIndex makes an index of the .xz file that r has in its first size bytes. Where the
// blocks are is known from the indexes that the file has.
func BuildIndex(ctx context.Context, r io.ReaderAt, size int64, o seek.Options) (*seek.Index, error) {
	parts, err := blocks(r, size)
	if err != nil {
		return nil, err
	}
	return seek.Build(ctx, r, size, parts, o)
}

func readAt(r io.ReaderAt, b []byte, off int64) error {
	if len(b) == 0 {
		return nil
	}
	n, err := r.ReadAt(b, off)
	if n == len(b) {
		return nil
	}
	return unexpected(err)
}

// blocks finds all blocks from the end on.
func blocks(r io.ReaderAt, end int64) (parts []seek.Part, err error) {
	if end%4 != 0 || end == 0 {
		return nil, ErrCorrupt
	}
	for end > 0 {
		if end, err = padding(r, end); err != nil {
			return nil, err
		}
		if end < 2*headerSize {
			return nil, ErrCorrupt
		}
		var b [headerSize]byte
		if err := readAt(r, b[:], end-headerSize); err != nil {
			return nil, err
		}
		check, size := Check(b[9]), (int64(binary.LittleEndian.Uint32(b[4:]))+1)*4
		if size > end-2*headerSize || !bytes.Equal(b[:], appendFooter(nil, check, int(size))) {
			return nil, ErrCorrupt
		}
		end -= headerSize + size
		index := make([]byte, size)
		if err := readAt(r, index, end); err != nil {
			return nil, err
		}
		records, err := parseIndex(index)
		if err != nil {
			return nil, err
		}
		for _, k := range slices.Backward(records) {
			if k.unpadded > uint64(end) {
				return nil, ErrCorrupt
			}
			if end -= int64(k.unpadded+3) &^ 3; end < headerSize {
				return nil, ErrCorrupt
			}
			p, err := block(r, end, k, check)
			if err != nil {
				return nil, err
			}
			parts = append(parts, p)
		}
		end -= headerSize
		if end < 0 {
			return nil, ErrCorrupt
		}
		if err := readAt(r, b[:], end); err != nil {
			return nil, err
		}
		if c, err := parseStreamHeader(b[:]); err != nil {
			return nil, err
		} else if c != check {
			return nil, ErrCorrupt
		}
	}
	slices.Reverse(parts)
	return parts, nil
}

// padding skips zeros before end, 4 at a time.
func padding(r io.ReaderAt, end int64) (int64, error) {
	buf := make([]byte, 4096)
	for end > 0 {
		b := buf[:min(end, int64(len(buf)))]
		if err := readAt(r, b, end-int64(len(b))); err != nil {
			return 0, err
		}
		left := (len(bytes.TrimRight(b, "\x00")) + 3) &^ 3
		end -= int64(len(b) - left)
		if left > 0 {
			break
		}
	}
	return end, nil
}

func parseIndex(b []byte) ([]record, error) {
	if b[0] != 0 {
		return nil, ErrCorrupt
	}
	n, at, err := uvarint(b[1:])
	if err != nil || n > uint64(len(b)/2) {
		return nil, ErrCorrupt
	}
	at++
	records := make([]record, n)
	for i := range records {
		for _, v := range []*uint64{&records[i].unpadded, &records[i].size} {
			var k int
			if *v, k, err = uvarint(b[at:]); err != nil {
				return nil, err
			}
			at += k
		}
	}
	if !bytes.Equal(appendIndex(nil, records), b) {
		return nil, ErrCorrupt
	}
	return records, nil
}

// block reads the header of the one at off.
func block(r io.ReaderAt, off int64, k record, check Check) (p seek.Part, err error) {
	b := make([]byte, min(k.unpadded, 1024))
	if err := readAt(r, b, off); err != nil {
		return p, err
	}
	if len(b) < 8 || b[0] == 0 || len(b) < (int(b[0])+1)*4 {
		return p, ErrCorrupt
	}
	b = b[:(int(b[0])+1)*4]
	h, err := parseBlockHeader(b)
	if err != nil {
		return p, err
	}
	packed := int64(k.unpadded) - int64(len(b)) - int64(check.Size())
	if packed <= 0 || h.packed >= 0 && h.packed != packed || h.size >= 0 && h.size != int64(k.size) {
		return p, ErrCorrupt
	}
	// The padding is between the packed data and the check.
	pad := make([]byte, -k.unpadded&3)
	if err := readAt(r, pad, off+int64(len(b))+packed); err != nil {
		return p, err
	}
	if len(bytes.Trim(pad, "\x00")) != 0 {
		return p, ErrCorrupt
	}
	last := len(h.filters) - 1
	dict, err := h.filters[last].dict()
	if err != nil {
		return p, err
	}
	p = seek.Part{Offset: off + int64(len(b)), Packed: packed, Size: int64(k.size), LZMA2: true, DictSize: dict}
	for _, f := range h.filters[:last] {
		if _, err := newFilter(f); err != nil {
			return p, err
		}
		p.Filters = append(p.Filters, seek.Filter{ID: f.id, Props: f.props})
	}
	if s := newSum(check); s.Hash != nil {
		p.Check = func() (hash.Hash, []byte, error) {
			want := make([]byte, check.Size())
			err := readAt(r, want, off+int64(k.unpadded+3)&^3-int64(len(want))) // behind the padding
			if check != SHA256 {
				slices.Reverse(want) // as Sum has it
			}
			return newSum(check).Hash, want, err
		}
	}
	return p, nil
}
