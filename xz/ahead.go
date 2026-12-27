// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"bufio"
	"bytes"
	"io"
	"slices"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/filter"
	"github.com/W-Floyd/go-lzma/internal/parallel"
)

// job is a block that is decoded on another goroutine.
type job struct {
	flags  blockHeader
	header int // its size
	check  Check
	raw    []byte // what follows the header, up to the next block
	err    error  // why raw is not all
	out    []byte
	good   bool

	lz coder.Decoder2
}

// ahead says if the block whose header was read can be decoded on another goroutine.
func (r *Reader) ahead() bool {
	if r.Workers < 2 || r.seen != nil || r.flags.packed < 0 || r.flags.size < 0 {
		return false
	}
	filters := r.flags.filters
	if _, err := filters[len(filters)-1].dict(); err != nil {
		return false
	}
	for _, f := range filters[:len(filters)-1] {
		if _, err := newFilter(f); err != nil {
			return false
		}
	}
	if r.jobs == nil {
		r.jobs = parallel.NewQueue[*job](r.Workers, r.MaxMemory)
	}
	most := r.jobs.Most()
	return r.flags.packed <= most/2 && r.flags.size <= most/2 && r.cost() <= most
}

func (r *Reader) cost() int64 { return up4(r.flags.packed) + int64(r.check.Size()) + r.flags.size }

// push reads the block whose header was read, and has it decoded.
func (r *Reader) push() error {
	j := r.free
	r.free = nil
	if j == nil {
		j = &job{}
	}
	j.flags, j.header, j.check, j.err, j.good = r.flags, r.header, r.check, nil, false
	n := int(up4(r.flags.packed)) + r.check.Size()
	j.raw = fitting(j.raw, n)
	for len(j.raw) < n && j.err == nil {
		// Memory is taken only as there is input for it.
		at := len(j.raw)
		j.raw = slices.Grow(j.raw, min(n-at, max(at, 1<<20)))
		var k int
		k, j.err = io.ReadFull(&r.in, j.raw[at:min(n, cap(j.raw))])
		j.raw = j.raw[:at+k]
	}
	if j.err != nil {
		if j.err == io.ErrUnexpectedEOF {
			j.err = io.EOF
		}
		r.jobs.Push(j, r.cost(), nil)
		return j.err
	}
	r.records = append(r.records, record{uint64(int64(r.header) + r.flags.packed + int64(r.check.Size())), uint64(r.flags.size)})
	r.jobs.Push(j, r.cost(), j.run)
	r.state = atHeader
	return nil
}

// fitting is b without data if it is good for n bytes and not much too large.
func fitting(b []byte, n int) []byte {
	if cap(b) >= n && cap(b)-n <= n/4+1<<16 {
		return b[:0]
	}
	return nil
}

// run decodes the block. If anything is wrong, Reader does it again to see what.
func (j *job) run() {
	size, packed := int(j.flags.size), int(j.flags.packed)
	if j.out = fitting(j.out, size); j.out == nil {
		// What is said to be so much more than its input may not be true.
		j.out = make([]byte, 0, min(j.flags.size, 64*(j.flags.packed+1024)))
	}
	last := len(j.flags.filters) - 1
	dict, _ := j.flags.filters[last].dict()
	d := &j.lz
	d.W, d.Start = j.out, 0
	d.Reset2(bytes.NewReader(j.raw[:packed]), dict)
	err := d.Run2(size)
	if err == nil {
		err = d.Run2(size + 1)
	}
	j.out, d.W, d.R = d.W, nil, nil
	if err != io.EOF || len(j.out) != size || d.Read != int64(packed) {
		return
	}
	for i := last - 1; i >= 0; i-- {
		f, _ := newFilter(j.flags.filters[i])
		filter.All(f, j.out)
	}
	s := newSum(j.check)
	s.write(j.out)
	end := len(j.raw) - j.check.Size()
	j.good = len(bytes.Trim(j.raw[packed:end], "\x00")) == 0 && (s.Hash == nil || bytes.Equal(s.append(nil), j.raw[end:]))
}

// again makes r read the block of j as if there were no other goroutines. That ends with an
// error, so nothing behind it matters.
func (r *Reader) again(j *job) {
	r.jobs, r.err = nil, nil
	r.in = input{r: bufio.NewReader(io.MultiReader(bytes.NewReader(j.raw), failing{j.err}))}
	r.flags, r.header, r.check, r.begin = j.flags, j.header, j.check, -int64(j.header)
	r.err = r.open()
}

// failing gives an error, or the end if that is nil.
type failing struct{ err error }

func (f failing) Read([]byte) (int, error) {
	if f.err == nil {
		return 0, io.EOF
	}
	return 0, f.err
}
