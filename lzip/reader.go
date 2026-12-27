// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"bytes"
	"hash"
	"hash/crc32"
	"io"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/parallel"
)

// Reader reads .lz files, also with several members.
type Reader struct {
	// Workers is how many members are decoded at the same time, if it is more than 1 when
	// reading begins. What Read gives is the same, but if reading the input fails, it
	// can be a bit more. Read then reads several members of the input before it gives anything. From the first member on whose compressed size is more
	// than a sixteenth of MaxMemory, or that is of version 0, they are decoded one at a time.
	// Goroutines end with their member, also if the Reader is dropped, and the input is used
	// only during calls of Read.
	Workers int
	// MaxMemory is about how much compressed and decoded data Workers may hold. 0 means 1 GiB,
	// or 256 MiB on 32-bit systems.
	MaxMemory int64

	ahead *ahead
	begun bool

	d       coder.Decoder
	r       *coder.Reader
	header  header
	members int
	crc     hash.Hash32
	size    uint64
	read    counter
	begin   int64
	err     error
	rest    []byte // behind the last member, as far as it was read

	seen *observer
}

// observer gets what Reader drops.
type observer struct {
	header func(header)
	packet func(coder.Packet)
	end    func(size, member uint64)
}

type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// NewReader reads r to its end. It reads ahead. Data behind the last member are ignored, as
// lzip does.
func NewReader(r io.Reader) *Reader {
	z := &Reader{read: counter{r: r}}
	z.d.SetReader(&z.read)
	return z
}

// at is how much of the input was used.
func (z *Reader) at() int64 { return z.read.n - int64(len(z.d.Rest())) }

func (z *Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if !z.begun {
		z.begun = true
		if z.Workers > 1 && z.seen == nil {
			z.ahead = &ahead{r: z.read.r, jobs: parallel.NewQueue[*job](z.Workers, z.MaxMemory)}
		}
	}
	if a := z.ahead; a != nil {
		if n := a.read(p); n > 0 {
			return n, nil
		}
		z.read.r, z.ahead = a.rest(), nil
		if a.any {
			z.members = 1
		}
	}
	for z.err == nil {
		if z.r == nil {
			z.err = z.start()
			continue
		}
		n, err := z.r.Read(p)
		z.crc.Write(p[:n])
		z.size += uint64(n)
		if err == io.EOF {
			err = z.end()
		}
		z.err = err
		if n > 0 {
			return n, nil
		}
	}
	return 0, z.err
}

func (z *Reader) start() error {
	z.begin = z.at()
	var b [headerSize]byte
	n, err := z.d.ReadFull(b[:])
	if err != nil {
		return err
	}
	h, ok := parseHeader(b[:n])
	switch {
	case !ok && z.members == 0:
		if n < headerSize && bytes.HasPrefix([]byte(magic), b[:min(n, 4)]) {
			return io.ErrUnexpectedEOF
		}
		return ErrCorrupt
	case !ok:
		z.rest = append([]byte(nil), b[:n]...)
		return io.EOF
	}
	z.header, z.size, z.crc = h, 0, crc32.NewIEEE()
	z.members++
	d := &z.d
	d.W = d.W[:0]
	if err := h.begin(d); err != nil {
		return err
	}
	if z.seen != nil {
		d.Trace = z.seen.packet
		z.seen.header(h)
	}
	z.r = coder.NewReader(d, func(limit int) error {
		if err := d.Run(limit); err != nil {
			return err
		}
		if !d.Ended {
			return nil
		}
		if d.EndLen != coder.MinMatch {
			return ErrCorrupt
		}
		if err := d.Finish(false); err != nil {
			return err
		}
		return io.EOF
	})
	return nil
}

// begin prepares d, whose W is empty, for what is behind the header.
func (h header) begin(d *coder.Decoder) error {
	d.Dict, _ = dictSize(h.dict)
	d.Start, d.Pos = 0, 0
	if h.version == 0 {
		// lzip up to 1.1 can begin with a repeated match, of a zero before the data.
		d.W = append(d.W, 0)
	}
	d.Reset(props)
	return d.Begin()
}

// end reads the trailer.
func (z *Reader) end() error {
	z.r = nil
	b := make([]byte, z.header.trailerSize())
	member := z.at() - z.begin
	n, err := z.d.ReadFull(b)
	if err != nil {
		return err
	}
	if n < len(b) {
		return io.ErrUnexpectedEOF
	}
	if !bytes.Equal(b, z.header.appendTrailer(nil, z.crc.Sum32(), z.size, uint64(member))) {
		return ErrChecksum
	}
	if z.seen != nil {
		z.seen.end(z.size, uint64(member))
	}
	return nil
}
