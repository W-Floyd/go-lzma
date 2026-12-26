// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import (
	"encoding/binary"
	"io"
)

// Chunk is what is said before a piece of LZMA2.
type Chunk struct {
	Control byte
	Size    int // of the data
	Packed  int
	Props   byte // if the control byte says that it is there
}

const (
	ChunkEnd        = 0
	ChunkStoredDict = 1 // uncompressed, and the dictionary is empty before it
	ChunkStored     = 2
	ChunkLZMA       = 0x80 // the start of the size is in the low 5 bits
	// What is reset, in Control&0x60 of LZMA chunks.
	ResetNothing = 0x00
	ResetState   = 0x20
	ResetProps   = 0x40
	ResetDict    = 0x60

	MaxChunk       = 1 << 21
	MaxPackedChunk = 1 << 16
)

func (c Chunk) Stored() bool { return c.Control < ChunkLZMA }

// Append writes the header.
func (c Chunk) Append(dst []byte) []byte {
	if c.Stored() {
		return binary.BigEndian.AppendUint16(append(dst, c.Control), uint16(c.Size-1))
	}
	dst = append(dst, c.Control|byte((c.Size-1)>>16))
	dst = binary.BigEndian.AppendUint16(dst, uint16(c.Size-1))
	dst = binary.BigEndian.AppendUint16(dst, uint16(c.Packed-1))
	if c.Control&0x60 >= ResetProps {
		dst = append(dst, c.Props)
	}
	return dst
}

// Decoder2 reads LZMA2.
type Decoder2 struct {
	Decoder
	R io.Reader // the input

	// TraceChunk, if set, gets the header of each chunk.
	TraceChunk func(Chunk)

	Read int64 // from R

	// Step makes Run2 stop between chunks.
	Step bool

	chunk      Chunk
	rest       int // of the data of the chunk
	needsDict  bool
	needsProps bool
	needsState bool
	finished   bool
	packed     []byte
}

// Reset2 prepares for a new stream. What is in W is its preset dictionary.
func (d *Decoder2) Reset2(r io.Reader, dict uint32) {
	d.R, d.Dict, d.Read, d.rest, d.Pos = r, dict, 0, 0, 0
	d.needsDict = len(d.W) == d.Start
	d.needsProps, d.needsState, d.finished = true, true, false
}

func (d *Decoder2) full(b []byte) error {
	n, err := io.ReadFull(d.R, b)
	d.Read += int64(n)
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// next reads the header of a chunk, and all of it if it is compressed.
func (d *Decoder2) next() error {
	var b [5]byte
	if err := d.full(b[:1]); err != nil {
		return err
	}
	c := Chunk{Control: b[0]}
	switch {
	case c.Control == ChunkEnd:
		d.finished = true
		if d.TraceChunk != nil {
			d.TraceChunk(c)
		}
		return nil
	case c.Control > ChunkStored && c.Control < ChunkLZMA:
		return ErrCorrupt
	}
	fresh := c.Control == ChunkStoredDict || c.Control >= ChunkLZMA|ResetDict
	if fresh {
		d.needsDict = false
		d.Start, d.Pos = len(d.W), 0
	} else if d.needsDict {
		return ErrCorrupt
	}
	if c.Stored() {
		if err := d.full(b[:2]); err != nil {
			return err
		}
		c.Size = int(binary.BigEndian.Uint16(b[:])) + 1
		c.Packed = c.Size
		if fresh {
			d.needsProps = true
		}
	} else {
		if err := d.full(b[:4]); err != nil {
			return err
		}
		c.Size = int(c.Control&0x1f)<<16 + int(binary.BigEndian.Uint16(b[:])) + 1
		c.Packed = int(binary.BigEndian.Uint16(b[2:])) + 1
		c.Control &= 0xe0
		reset := c.Control & 0x60
		if reset >= ResetProps {
			if err := d.full(b[:1]); err != nil {
				return err
			}
			c.Props = b[0]
			p, ok := ParseProps(b[0])
			if !ok || p.LC+p.LP > 4 {
				return ErrCorrupt
			}
			d.Props, d.needsProps = p, false
		} else if d.needsProps {
			return ErrCorrupt
		}
		if reset >= ResetState {
			d.Reset(d.Props)
			d.needsState = false
		} else if d.needsState {
			return ErrCorrupt
		}
		if cap(d.packed) < MaxPackedChunk {
			d.packed = make([]byte, MaxPackedChunk)
		}
		d.packed = d.packed[:c.Packed]
		if err := d.full(d.packed); err != nil {
			return err
		}
		d.SetBytes(d.packed)
		if c.Packed < 5 {
			return ErrCorrupt
		}
		if err := d.Begin(); err != nil {
			return err
		}
	}
	d.chunk, d.rest = c, c.Size
	if d.TraceChunk != nil {
		d.TraceChunk(c)
	}
	return nil
}

// Run2 decodes until W has limit bytes, or to the end, for which it returns io.EOF.
func (d *Decoder2) Run2(limit int) error {
	had := len(d.W)
	for {
		if d.rest == 0 {
			if d.Step && len(d.W) > had {
				return nil
			}
			if d.finished {
				return io.EOF
			}
			// The end is looked for even if there is no room, so that EOF comes with
			// the last bytes.
			if err := d.next(); err != nil {
				return err
			}
			continue
		}
		if len(d.W) >= limit {
			return nil
		}
		n := min(d.rest, limit-len(d.W))
		at := len(d.W)
		if d.chunk.Stored() {
			d.W = append(d.W, make([]byte, n)...)
			if err := d.full(d.W[at:]); err != nil {
				d.W = d.W[:at]
				return err
			}
			d.Pos += uint32(n)
		} else if err := d.Run(at + n); err != nil {
			return corrupt(err)
		} else if d.Ended {
			return ErrCorrupt // LZMA2 has no end marker
		}
		if d.rest -= n; d.rest == 0 && !d.chunk.Stored() {
			if err := d.Finish(false); err != nil {
				return corrupt(err)
			}
			if len(d.Rest()) != 0 {
				return ErrCorrupt
			}
		}
	}
}

// corrupt is for errors within a chunk, whose end is not that of the input.
func corrupt(err error) error {
	if err == io.ErrUnexpectedEOF {
		return ErrCorrupt
	}
	return err
}
