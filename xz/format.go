// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"hash/crc64"
	"math"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

var (
	// ErrCorrupt means that the data are not of the format, or damaged.
	ErrCorrupt = coder.ErrCorrupt
	// ErrChecksum means that the data are damaged, or were decoded wrongly.
	ErrChecksum = errors.New("xz: wrong checksum")
	// ErrUnsupported means that the file has a filter or check that this package does
	// not know.
	ErrUnsupported = errors.New("xz: unsupported filter or check")
)

const (
	headerMagic = "\xfd7zXZ\x00"
	footerMagic = "YZ"
	headerSize  = 12 // of a stream, and also of its footer
)

// Check is what tells if a block is damaged.
type Check uint8

// The values are those of the format.
const (
	None   Check = 0
	CRC32  Check = 1
	CRC64  Check = 4
	SHA256 Check = 10
)

// Size is the size of the check in bytes, also for values that have no name yet.
func (c Check) Size() int {
	if c == 0 {
		return 0
	}
	return 4 << ((c - 1) / 3)
}

// String is the name of xz's option.
func (c Check) String() string {
	switch c {
	case None:
		return "none"
	case CRC32:
		return "crc32"
	case CRC64:
		return "crc64"
	case SHA256:
		return "sha256"
	}
	return fmt.Sprint("check ", uint8(c))
}

var ecma = crc64.MakeTable(crc64.ECMA)

// sum has the check of what is written to it.
type sum struct {
	hash.Hash
	check Check
}

func newSum(c Check) sum {
	switch c {
	case CRC32:
		return sum{crc32.NewIEEE(), c}
	case CRC64:
		return sum{crc64.New(ecma), c}
	case SHA256:
		return sum{sha256.New(), c}
	}
	return sum{nil, c}
}

func (s sum) write(b []byte) {
	if s.Hash != nil {
		s.Write(b)
	}
}

// append appends the check as files have it.
func (s sum) append(dst []byte) []byte {
	switch s.check {
	case CRC32:
		return binary.LittleEndian.AppendUint32(dst, s.Hash.(hash.Hash32).Sum32())
	case CRC64:
		return binary.LittleEndian.AppendUint64(dst, s.Hash.(hash.Hash64).Sum64())
	case SHA256:
		return s.Sum(dst)
	}
	return dst
}

func appendCRC(dst []byte, of []byte) []byte {
	return binary.LittleEndian.AppendUint32(dst, crc32.ChecksumIEEE(of))
}

func appendStreamHeader(dst []byte, c Check) []byte {
	flags := []byte{0, byte(c)}
	return appendCRC(append(append(dst, headerMagic...), flags...), flags)
}

func parseStreamHeader(b []byte) (Check, error) {
	switch {
	case string(b[:6]) != headerMagic:
		return 0, ErrCorrupt
	case binary.LittleEndian.Uint32(b[8:]) != crc32.ChecksumIEEE(b[6:8]):
		return 0, ErrChecksum
	case b[6] != 0 || b[7] > 15:
		return 0, ErrUnsupported
	}
	return Check(b[7]), nil
}

func appendFooter(dst []byte, c Check, index int) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(index/4-1))
	b = append(b, 0, byte(c))
	return append(append(appendCRC(dst, b), b...), footerMagic...)
}

// record is what the index says of a block.
type record struct{ unpadded, size uint64 }

func appendIndex(dst []byte, records []record) []byte {
	at := len(dst)
	dst = binary.AppendUvarint(append(dst, 0), uint64(len(records)))
	for _, r := range records {
		dst = binary.AppendUvarint(dst, r.unpadded)
		dst = binary.AppendUvarint(dst, r.size)
	}
	for (len(dst)-at)%4 != 0 {
		dst = append(dst, 0)
	}
	return appendCRC(dst, dst[at:])
}

// idLZMA2 is the number of LZMA2 as a filter.
const idLZMA2 = 0x21

// filterFlags is a filter as a block header has it.
type filterFlags struct {
	id    uint64
	props []byte
}

// blockHeader is what is before the data of a block. Sizes are -1 if they are not there.
type blockHeader struct {
	packed, size int64
	filters      []filterFlags
}

func (h blockHeader) append(dst []byte) []byte { return h.appendSized(dst, 0) }

// appendSized pads the header to a size, if that is more than it needs.
func (h blockHeader) appendSized(dst []byte, size int) []byte {
	at := len(dst)
	flags := byte(len(h.filters) - 1)
	if h.packed >= 0 {
		flags |= 0x40
	}
	if h.size >= 0 {
		flags |= 0x80
	}
	dst = append(dst, 0, flags)
	if h.packed >= 0 {
		dst = binary.AppendUvarint(dst, uint64(h.packed))
	}
	if h.size >= 0 {
		dst = binary.AppendUvarint(dst, uint64(h.size))
	}
	for _, f := range h.filters {
		dst = binary.AppendUvarint(dst, f.id)
		dst = binary.AppendUvarint(dst, uint64(len(f.props)))
		dst = append(dst, f.props...)
	}
	for (len(dst)-at)%4 != 0 || len(dst)-at < size-4 {
		dst = append(dst, 0)
	}
	dst[at] = byte((len(dst) - at) / 4)
	return appendCRC(dst, dst[at:])
}

// uvarint reads a number of the format, which has at most 9 bytes and no more than needed.
func uvarint(b []byte) (v uint64, n int, err error) {
	v, n = binary.Uvarint(b)
	if n <= 0 || v > math.MaxInt64 || n > 1 && b[n-1] == 0 {
		return 0, 0, ErrCorrupt
	}
	return v, n, nil
}

// parseBlockHeader reads all of a header.
func parseBlockHeader(b []byte) (h blockHeader, err error) {
	end := len(b) - 4
	if binary.LittleEndian.Uint32(b[end:]) != crc32.ChecksumIEEE(b[:end]) {
		return h, ErrChecksum
	}
	flags := b[1]
	if flags&0x3c != 0 {
		return h, ErrUnsupported
	}
	b = b[2:end]
	number := func() (v uint64) {
		if err == nil {
			var n int
			v, n, err = uvarint(b)
			b = b[n:]
		}
		return v
	}
	h.packed, h.size = -1, -1
	if flags&0x40 != 0 {
		h.packed = int64(number())
		if h.packed == 0 {
			err = ErrCorrupt
		}
	}
	if flags&0x80 != 0 {
		h.size = int64(number())
	}
	for range flags&3 + 1 {
		f := filterFlags{id: number()}
		n := number()
		if err != nil {
			return h, err
		}
		if n > uint64(len(b)) {
			return h, ErrCorrupt
		}
		f.props = append([]byte(nil), b[:n]...)
		b = b[n:]
		h.filters = append(h.filters, f)
	}
	for _, x := range b {
		if x != 0 {
			return h, ErrUnsupported
		}
	}
	return h, err
}

// dictSize is what the byte of LZMA2's properties means.
func dictSize(b byte) (uint32, bool) {
	switch {
	case b > 40:
		return 0, false
	case b == 40:
		return 1<<32 - 1, true
	}
	return (2 | uint32(b)&1) << (b/2 + 11), true
}

// dictByte is that of the least size that is not below n.
func dictByte(n uint32) byte {
	for b := byte(0); b < 40; b++ {
		if v, _ := dictSize(b); v >= n {
			return b
		}
	}
	return 40
}
