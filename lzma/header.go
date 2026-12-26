// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"encoding/binary"
	"errors"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

var (
	// ErrCorrupt means that the data are not of the format, or damaged.
	ErrCorrupt = coder.ErrCorrupt
	// ErrTooLarge means that there would be more output than allowed.
	ErrTooLarge = errors.New("lzma: output is larger than allowed")
)

// HeaderSize is the size of the header of a .lzma file.
const HeaderSize = 13

// minDict is what decoders use for smaller dictionaries.
const minDict = 1 << 12

// Props are the numbers of literal context bits, literal position bits and position bits.
type Props struct{ LC, LP, PB int }

// Byte is how LZMA stores them.
func (p Props) Byte() byte { return coder.Props(p).Byte() }

// ParseProps is the reverse of Byte.
func ParseProps(b byte) (Props, error) {
	p, ok := coder.ParseProps(b)
	if !ok {
		return Props{}, ErrCorrupt
	}
	return Props(p), nil
}

// Header is that of a .lzma file, or what must be known to read raw LZMA.
type Header struct {
	Props    Props
	DictSize uint32
	Size     int64 // of the data, or -1 if it is unknown and the stream has an end marker
}

// Append appends the 13 bytes to dst.
func (h Header) Append(dst []byte) []byte {
	dst = append(dst, h.Props.Byte())
	dst = binary.LittleEndian.AppendUint32(dst, h.DictSize)
	return binary.LittleEndian.AppendUint64(dst, uint64(h.Size))
}

// ParseHeader reads the first 13 bytes of b.
func ParseHeader(b []byte) (h Header, err error) {
	if len(b) < HeaderSize {
		return h, ErrCorrupt
	}
	if h.Props, err = ParseProps(b[0]); err != nil {
		return h, err
	}
	h.DictSize = binary.LittleEndian.Uint32(b[1:])
	h.Size = int64(binary.LittleEndian.Uint64(b[5:]))
	if h.Size < -1 {
		return h, ErrCorrupt
	}
	return h, nil
}
