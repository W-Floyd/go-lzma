// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"context"
	"encoding/binary"
	"hash"
	"hash/crc32"
	"io"
	"slices"

	"github.com/W-Floyd/go-lzma/seek"
)

// BuildIndex makes an index of the .lz file that r has in its first size bytes. Where the
// members are is known without decoding them, if there is nothing behind them and no file
// from before lzip 1.0. Else all is decoded first.
func BuildIndex(ctx context.Context, r io.ReaderAt, size int64, o seek.Options) (*seek.Index, error) {
	parts, ok := backward(r, size)
	if !ok {
		var err error
		if parts, err = forward(ctx, r, size); err != nil {
			return nil, err
		}
	}
	return seek.Build(ctx, r, size, parts, o)
}

// part gets the CRC-32 as it is in the file.
func (h header) part(offset, packed, size int64, crc [4]byte) seek.Part {
	dict, _ := dictSize(h.dict)
	slices.Reverse(crc[:]) // as Sum has it
	return seek.Part{
		Offset: offset, Packed: packed, Size: size,
		Props: props.Byte(), DictSize: dict, Marker: true, Zero: h.version == 0,
		Check: func() (hash.Hash, []byte, error) { return crc32.NewIEEE(), crc[:], nil },
	}
}

// backward finds the members by the sizes at their ends.
func backward(r io.ReaderAt, size int64) (parts []seek.Part, ok bool) {
	for end := size; end > 0; {
		var t [20]byte
		var b [headerSize]byte
		if end < int64(len(b)+len(t)) {
			return nil, false
		}
		if n, _ := r.ReadAt(t[:], end-int64(len(t))); n < len(t) {
			return nil, false
		}
		data, member := binary.LittleEndian.Uint64(t[4:]), binary.LittleEndian.Uint64(t[12:])
		if member < uint64(len(b)+len(t)) || member > uint64(end) || int64(data) < 0 {
			return nil, false
		}
		end -= int64(member)
		if n, _ := r.ReadAt(b[:], end); n < len(b) {
			return nil, false
		}
		h, ok := parseHeader(b[:])
		if !ok || h.version == 0 {
			return nil, false
		}
		parts = append(parts, h.part(end+headerSize, int64(member)-headerSize-int64(len(t)), int64(data), [4]byte(t[:])))
	}
	slices.Reverse(parts)
	return parts, len(parts) > 0
}

func forward(ctx context.Context, r io.ReaderAt, size int64) (parts []seek.Part, err error) {
	z := NewReader(io.NewSectionReader(r, 0, size))
	z.seen = &observer{
		header: func(header) {},
		end: func(size, member uint64) {
			crc := binary.LittleEndian.AppendUint32(nil, z.crc.Sum32())
			parts = append(parts, z.header.part(z.begin+headerSize, int64(member)-headerSize, int64(size), [4]byte(crc)))
		},
	}
	for buf := make([]byte, 1<<16); ; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := z.Read(buf); err == io.EOF {
			return parts, nil
		} else if err != nil {
			return nil, err
		}
	}
}
