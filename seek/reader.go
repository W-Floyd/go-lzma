// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package seek

import (
	"errors"
	"io"
	"slices"
	"sync"
)

// Reader reads the data of a file at any place. Several goroutines can use it at the same
// time. Checksums are not checked, as they are of whole parts.
//
// It keeps the last few decoders, so that to read on where a ReadAt ended costs no more
// than reading in order. Each holds two to three dictionaries at most.
type Reader struct {
	x *Index
	r io.ReaderAt

	mu   sync.Mutex
	idle []*cursor // the last used is the last
}

const maxIdle = 4

// cursor is a decoder and where it is.
type cursor struct {
	*decoder
	at int64 // from the start of the part
}

// NewReader reads r, of which x must be the index. It looks only at both ends of r to see that,
// so with a file that was changed in the middle, reads give errors or wrong data.
func (x *Index) NewReader(r io.ReaderAt) (*Reader, error) {
	print, err := fingerprint(r, x.FileSize)
	switch {
	case err == io.ErrUnexpectedEOF || err == nil && print != x.print:
		return nil, ErrMismatch
	case err != nil:
		return nil, err
	}
	return &Reader{x: x, r: r}, nil
}

// Size is that of the data.
func (r *Reader) Size() int64 { return r.x.Size }

// Data is all data, to Read and Seek in.
func (r *Reader) Data() *io.SectionReader { return io.NewSectionReader(r, 0, r.x.Size) }

// ReadAt is as io.ReaderAt says.
func (r *Reader) ReadAt(p []byte, off int64) (n int, err error) {
	if off < 0 {
		return 0, errors.New("seek: negative offset")
	}
	for n < len(p) {
		if off >= r.x.Size {
			return n, io.EOF
		}
		part := &r.x.Parts[r.x.find(off)]
		want := p[n:]
		if left := part.Start + part.Size - off; int64(len(want)) > left {
			want = want[:left]
		}
		c, err := r.take(part, off-part.Start)
		if err != nil {
			return n, err
		}
		k, err := io.ReadFull(c, want)
		n += k
		off += int64(k)
		if err != nil {
			return n, short(err)
		}
		if c.at += int64(k); c.at < part.Size {
			r.give(c)
		}
	}
	return n, nil
}

// short is for data that end before the index says.
func short(err error) error {
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return ErrCorrupt
	}
	return err
}

// take returns a decoder that is at off.
func (r *Reader) take(p *Part, off int64) (*cursor, error) {
	pt := p.from(off)
	c := r.nearest(p, pt.Out, off)
	if c == nil {
		d, err := open(r.r, p, pt, nil)
		if err != nil {
			return nil, short(err)
		}
		c = &cursor{d, pt.Out}
	}
	n, err := io.CopyN(io.Discard, c, off-c.at)
	c.at += n
	if err != nil {
		return nil, short(err)
	}
	return c, nil
}

// nearest takes the idle decoder that is nearest before off, but not before least.
func (r *Reader) nearest(p *Part, least, off int64) *cursor {
	r.mu.Lock()
	defer r.mu.Unlock()
	best := -1
	for i, c := range r.idle {
		if c.part == p && c.at >= least && c.at <= off && (best < 0 || c.at > r.idle[best].at) {
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	c := r.idle[best]
	r.idle = slices.Delete(r.idle, best, best+1)
	return c
}

func (r *Reader) give(c *cursor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.idle) == maxIdle {
		r.idle = slices.Delete(r.idle, 0, 1)
	}
	r.idle = append(r.idle, c)
}
