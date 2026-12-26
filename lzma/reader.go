// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"io"
	"math"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

// NewReader reads a .lzma file. It may read more of r than that.
func NewReader(r io.Reader) (io.Reader, error) {
	var b [HeaderSize]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	h, err := ParseHeader(b[:])
	if err != nil {
		return nil, err
	}
	return NewRawReader(r, h)
}

// RawReader reads LZMA without a header.
type RawReader struct{ r *coder.Reader }

func (r *RawReader) Read(p []byte) (int, error) { return r.r.Read(p) }

// Used is how many bytes of the stream were decoded. After io.EOF that is its length, with the
// end marker.
func (r *RawReader) Used() int64 { return r.r.D.Consumed() }

// NewRawReader reads LZMA without a header. It may read more of r than that. If the stream
// is cut short, the error is io.ErrUnexpectedEOF.
func NewRawReader(r io.Reader, h Header) (*RawReader, error) {
	d, err := newDecoder(h)
	if err != nil {
		return nil, err
	}
	d.SetReader(r)
	if err := d.Begin(); err != nil {
		return nil, err
	}
	left := h.Size
	return &RawReader{coder.NewReader(d, func(limit int) error {
		n := limit - len(d.W)
		if left >= 0 && int64(n) > left {
			n = int(left)
		}
		at := len(d.W)
		err := d.Run(at + n)
		if left >= 0 {
			left -= int64(len(d.W) - at)
		}
		switch {
		case err != nil:
			return err
		case left == 0:
			if err := d.Finish(true); err != nil {
				return err
			}
			return io.EOF
		case d.Ended && left > 0:
			return ErrCorrupt
		case d.Ended:
			if err := d.Finish(false); err != nil {
				return err
			}
			return io.EOF
		}
		return nil
	})}, nil
}

func newDecoder(h Header) (*coder.Decoder, error) {
	if p := coder.Props(h.Props); !p.Valid() || h.Size < -1 {
		return nil, ErrCorrupt
	}
	d := &coder.Decoder{Dict: max(h.DictSize, minDict)}
	d.Reset(coder.Props(h.Props))
	return d, nil
}

// Decompress appends to dst what the .lzma file src holds, at most limit bytes. What
// follows the stream is ignored.
func Decompress(dst, src []byte, limit int) ([]byte, error) {
	h, err := ParseHeader(src)
	if err != nil {
		return dst, err
	}
	dst, _, err = DecompressRaw(dst, src[HeaderSize:], h, limit)
	return dst, err
}

// DecompressRaw appends to dst what raw LZMA holds, at most limit bytes, and returns how
// many bytes of src it took.
func DecompressRaw(dst, src []byte, h Header, limit int) (out []byte, used int, err error) {
	return decompress(dst, src, h, limit, nil)
}

func decompress(dst, src []byte, h Header, limit int, trace func(coder.Packet)) ([]byte, int, error) {
	d, err := newDecoder(h)
	if err != nil {
		return dst, 0, err
	}
	d.Trace = trace
	d.W, d.Start = dst, len(dst)
	d.SetBytes(src)
	if err := d.Begin(); err != nil {
		return dst, 0, err
	}
	limit = min(limit, math.MaxInt-len(dst)-1)
	if h.Size > int64(limit) {
		return dst, 0, ErrTooLarge
	}
	if h.Size >= 0 {
		if err = d.Run(len(dst) + int(h.Size)); err == nil {
			if len(d.W)-len(dst) != int(h.Size) {
				err = ErrCorrupt
			} else {
				err = d.Finish(true)
			}
		}
	} else {
		if err = d.Run(len(dst) + limit + 1); err == nil {
			if len(d.W)-len(dst) > limit {
				d.W, err = d.W[:len(dst)+limit], ErrTooLarge
			} else {
				err = d.Finish(false)
			}
		}
	}
	return d.W, len(src) - len(d.Rest()), err
}

// NewReader2 reads LZMA2 and nothing behind it.
func NewReader2(r io.Reader, dictSize uint32) io.Reader {
	d := &coder.Decoder2{}
	d.Reset2(r, max(dictSize, minDict))
	return coder.NewReader(&d.Decoder, d.Run2)
}
