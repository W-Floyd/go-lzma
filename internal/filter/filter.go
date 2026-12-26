// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package filter has the filters that .xz files can have besides LZMA2.
package filter

import (
	"errors"
	"io"
)

// ErrUnknown means that there is no such filter.
var ErrUnknown = errors.New("filter: unknown filter")

// ErrProps means that the properties are not right.
var ErrProps = errors.New("filter: wrong properties")

// Filter changes data in place. It gets all data in turn, and returns how much of b it is
// done with. The rest is given again with more behind it, or left as it is at the end.
type Filter interface {
	Apply(b []byte) int
}

// Reader applies a filter to what it reads.
type Reader struct {
	r    io.Reader
	f    Filter
	buf  []byte
	pos  int // given
	done int // filtered
	end  int
	err  error
}

func NewReader(r io.Reader, f Filter) *Reader {
	return &Reader{r: r, f: f, buf: make([]byte, 1<<16)}
}

func (r *Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for r.pos == r.done {
		if r.err != nil {
			return 0, r.err
		}
		r.end = copy(r.buf, r.buf[r.pos:r.end])
		r.pos, r.done = 0, 0
		n, err := r.r.Read(r.buf[r.end:])
		r.end += n
		r.err = err
		r.done = r.f.Apply(r.buf[:r.end])
		if err == io.EOF {
			r.done = r.end
		}
	}
	n := copy(p, r.buf[r.pos:r.done])
	r.pos += n
	return n, nil
}

// All applies a filter to all data at once.
func All(f Filter, b []byte) { f.Apply(b) }
