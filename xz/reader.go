// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"bufio"
	"bytes"
	"errors"
	"io"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/filter"
	"github.com/W-Floyd/go-lzma/internal/parallel"
)

// input counts what is read.
type input struct {
	r *bufio.Reader
	n int64
}

func (r *input) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.n += int64(n)
	return n, err
}

func (r *input) ReadByte() (byte, error) {
	b, err := r.r.ReadByte()
	if err == nil {
		r.n++
	}
	return b, err
}

// full reads all of b, whose end must not be that of the input.
func (r *input) full(b []byte) error {
	_, err := io.ReadFull(r, b)
	return unexpected(err)
}

func unexpected(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// Reader reads .xz files, also several that follow each other, with zeros between them.
type Reader struct {
	// Workers is how many blocks are decoded at the same time, if it is more than 1 when
	// reading begins. What Read gives is the same. It is only for blocks whose headers have
	// their sizes, as xz writes them with several threads; others are decoded one at a time. Read
	// then reads several blocks of the input before it gives anything. Goroutines end with their
	// block, also if the Reader is dropped, and the input is used only during calls of Read.
	Workers int
	// MaxMemory is about how much compressed and decoded data Workers may hold. Blocks that
	// need more are decoded as without them. 0 means 1 GiB, or 256 MiB on 32-bit systems.
	MaxMemory int64

	in    input
	err   error
	check Check
	state int

	records []record
	begin   int64 // where the block begins
	header  int   // the size of its header
	flags   blockHeader
	size    int64 // so much of it was read
	data    io.Reader
	sum     sum
	lz      *coder.Decoder2

	jobs *parallel.Queue[*job]
	out  []byte // of a block that is decoded
	free *job

	seen *observer
}

// observer gets what Reader drops.
type observer struct {
	stream  func(Check)
	block   func(header int, h blockHeader)
	packet  func(coder.Packet)
	chunk   func(coder.Chunk)
	padding func(n int) // after a stream
}

const (
	atStart  = iota // of a stream that must be there
	atHeader        // of a block, or at the index
	atBlock         // whose header was read
	inBlock
)

// NewReader reads r to its end. It reads ahead.
func NewReader(r io.Reader) *Reader {
	return &Reader{in: input{r: bufio.NewReaderSize(r, 1<<16)}, lz: &coder.Decoder2{}}
}

func (r *Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if len(r.out) > 0 {
			n := copy(p, r.out)
			r.out = r.out[n:]
			return n, nil
		}
		had := 0
		if r.jobs != nil {
			had = r.jobs.Len()
		}
		if had == 0 && r.err != nil {
			return 0, r.err
		}
		if had == 0 && r.state == inBlock {
			if n := r.read(p); n > 0 {
				return n, nil
			}
			continue
		}
		// At least one block is read for the one that was given, and more while there is
		// nothing to give.
		for r.err == nil && r.state != inBlock && (r.jobs == nil || r.jobs.Len() <= had || !r.jobs.Ready()) {
			if r.state == atBlock && r.ahead() && !r.jobs.Fits(r.cost()) {
				break
			}
			r.err = r.step()
		}
		if r.jobs != nil && r.jobs.Len() > 0 {
			if j := r.jobs.Pop(); j.good {
				r.out, r.free = j.out, j
			} else {
				r.again(j)
			}
		}
	}
}

// step reads what is between the data of blocks.
func (r *Reader) step() error {
	switch r.state {
	case atStart:
		return r.start()
	case atHeader:
		return r.next()
	}
	if r.ahead() {
		return r.push()
	}
	return r.open()
}

// read gives data of the block, and sets err.
func (r *Reader) read(p []byte) int {
	n, err := r.data.Read(p)
	r.size += int64(n)
	if r.flags.size >= 0 && r.size > r.flags.size {
		n -= int(r.size - r.flags.size)
		err = ErrCorrupt
	}
	r.sum.write(p[:n])
	if err == io.EOF {
		err = r.end()
	}
	r.err = err
	return n
}

func (r *Reader) start() error {
	var b [headerSize]byte
	if err := r.in.full(b[:]); err != nil {
		return err
	}
	c, err := parseStreamHeader(b[:])
	if err != nil {
		return err
	}
	r.check, r.records, r.state = c, r.records[:0], atHeader
	if r.seen != nil {
		r.seen.stream(c)
	}
	return nil
}

// next reads the header of a block, or the index and what follows.
func (r *Reader) next() error {
	r.begin = r.in.n
	first, err := r.in.ReadByte()
	if err != nil {
		return unexpected(err)
	}
	if first == 0 {
		return r.index()
	}
	b := make([]byte, (int(first)+1)*4)
	b[0] = first
	if err := r.in.full(b[1:]); err != nil {
		return err
	}
	h, err := parseBlockHeader(b)
	if err != nil {
		return err
	}
	r.header = len(b)
	r.flags, r.state = h, atBlock
	return nil
}

// open prepares to read the data of the block.
func (r *Reader) open() error {
	h := r.flags
	dict, err := h.filters[len(h.filters)-1].dict()
	if err != nil {
		return err
	}
	r.lz.W = r.lz.W[:0]
	r.lz.Start = 0
	in := io.Reader(&r.in)
	if h.packed >= 0 {
		in = &limited{&r.in, h.packed}
	}
	r.lz.Reset2(in, dict)
	r.data = coder.NewReader(&r.lz.Decoder, r.lz.Run2)
	for i := len(h.filters) - 2; i >= 0; i-- {
		f, err := newFilter(h.filters[i])
		if err != nil {
			return err
		}
		r.data = filter.NewReader(r.data, f)
	}
	if r.seen != nil {
		r.lz.Trace, r.lz.TraceChunk = r.seen.packet, r.seen.chunk
		r.seen.block(r.header, h)
	}
	r.size, r.sum, r.state = 0, newSum(r.check), inBlock
	return nil
}

// limited is a block of a known size, behind which it must not go on.
type limited struct {
	r    io.Reader
	left int64
}

func (l *limited) Read(p []byte) (int, error) {
	if l.left == 0 {
		return 0, ErrCorrupt
	}
	n, err := l.r.Read(p[:min(int64(len(p)), l.left)])
	l.left -= int64(n)
	return n, err
}

// dict is the size of the dictionary if f is LZMA2.
func (f filterFlags) dict() (uint32, error) {
	if f.id != idLZMA2 {
		return 0, ErrUnsupported
	}
	if len(f.props) != 1 {
		return 0, ErrCorrupt
	}
	n, ok := dictSize(f.props[0])
	if !ok {
		return 0, ErrCorrupt
	}
	return n, nil
}

func newFilter(f filterFlags) (filter.Filter, error) {
	d, err := filter.New(f.id, f.props, false)
	if errors.Is(err, filter.ErrUnknown) {
		return nil, ErrUnsupported
	}
	if err != nil {
		return nil, ErrCorrupt
	}
	return d, nil
}

// end reads what follows the data of a block.
func (r *Reader) end() error {
	packed := r.in.n - r.begin - int64(r.header)
	if r.flags.packed >= 0 && r.flags.packed != packed || r.flags.size >= 0 && r.flags.size != r.size {
		return ErrCorrupt
	}
	size := r.check.Size()
	unpadded := r.in.n - r.begin + int64(size)
	b := make([]byte, int(-packed&3)+size)
	if err := r.in.full(b); err != nil {
		return err
	}
	pad := b[:len(b)-size]
	if len(bytes.Trim(pad, "\x00")) != 0 {
		return ErrCorrupt
	}
	if r.sum.Hash != nil && !bytes.Equal(r.sum.append(nil), b[len(pad):]) {
		return ErrChecksum
	}
	r.records = append(r.records, record{uint64(unpadded), uint64(r.size)})
	r.state = atHeader
	return nil
}

// index reads the rest of the index and the footer, and looks for another stream.
func (r *Reader) index() error {
	// It can only be this if it is right.
	want := appendIndex(nil, r.records)
	got := make([]byte, len(want))
	for at := 1; at < len(want); {
		n := min(len(want)-at, 1<<16)
		if err := r.in.full(got[at : at+n]); err != nil {
			return err
		}
		if !bytes.Equal(got[at:at+n], want[at:at+n]) {
			return ErrCorrupt
		}
		at += n
	}
	var b [headerSize]byte
	if err := r.in.full(b[:]); err != nil {
		return err
	}
	if !bytes.Equal(b[:], appendFooter(nil, r.check, len(want))) {
		return ErrCorrupt
	}
	zeros := 0
	for {
		next, err := r.in.r.Peek(4)
		if len(next) == 4 && [4]byte(next) == [4]byte{} {
			r.in.r.Discard(4)
			zeros += 4
			continue
		}
		if r.seen != nil {
			r.seen.padding(zeros)
		}
		if len(next) == 0 {
			return err
		}
		if len(next) < 4 {
			return ErrCorrupt
		}
		r.state = atStart
		return nil
	}
}
