// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"encoding/binary"
	"errors"
	"math/bits"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

var (
	// ErrCorrupt means that the data are not of the format, or damaged.
	ErrCorrupt = coder.ErrCorrupt
	// ErrChecksum means that the data are damaged.
	ErrChecksum = errors.New("lzip: wrong checksum")
)

const (
	magic      = "LZIP"
	headerSize = 6
	minDict    = 1 << 12
	maxDict    = 1 << 29
)

// props are the same in all files.
var props = coder.Props{LC: 3, LP: 0, PB: 2}

// header is that of a member.
type header struct {
	version byte // 0 or 1
	dict    byte // the size, coded
}

func parseHeader(b []byte) (h header, ok bool) {
	if len(b) < headerSize || string(b[:4]) != magic || b[4] > 1 {
		return h, false
	}
	h = header{version: b[4], dict: b[5]}
	_, ok = dictSize(b[5])
	return h, ok
}

func (h header) append(dst []byte) []byte { return append(append(dst, magic...), h.version, h.dict) }

func (h header) trailerSize() int {
	if h.version == 0 {
		return 12
	}
	return 20
}

// appendTrailer gets the size of the member without the trailer.
func (h header) appendTrailer(dst []byte, crc uint32, size, member uint64) []byte {
	dst = binary.LittleEndian.AppendUint32(dst, crc)
	dst = binary.LittleEndian.AppendUint64(dst, size)
	if h.version > 0 {
		dst = binary.LittleEndian.AppendUint64(dst, member+uint64(h.trailerSize()))
	}
	return dst
}

// dictSize is what the byte in the header means: a power of 2, less up to 7/16 of it.
func dictSize(b byte) (uint32, bool) {
	n := uint32(1) << (b & 0x1f)
	if n < minDict || n > maxDict {
		return 0, false
	}
	n -= n / 16 * uint32(b>>5)
	return n, n >= minDict
}

// dictByte is that of the least size that is not below n.
func dictByte(n uint32) byte {
	n = min(max(n, minDict), maxDict)
	log := bits.Len32(n - 1)
	base := uint32(1) << log
	b := byte(log)
	if base > minDict {
		b |= byte((base-n)/(base/16)) << 5
	}
	return b
}
