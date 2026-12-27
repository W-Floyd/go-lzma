// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/parallel"
)

// ahead finds members before they are decoded, and has them decoded on other goroutines.
//
// Only the end of a member has its size, so what looks like the header of one is taken as that
// if the bytes before it are the size up to there. If that was wrong, the member is not good,
// and Reader goes on alone from its start.
type ahead struct {
	r    io.Reader
	err  error  // of r
	buf  []byte // what was read, from the end of next on
	seen int    // there is no other member in buf before that
	next []byte // a member that waits for room
	last bool   // Reader goes on alone behind next

	jobs *parallel.Queue[*job]
	free *job
	out  []byte
	any  bool // member that was given
}

type job struct {
	raw  []byte
	out  []byte
	good bool
	d    coder.Decoder
}

const trailerSize = 20 // of version 1

// read gives data, or nothing if Reader must go on alone.
func (a *ahead) read(p []byte) int {
	for len(a.out) == 0 {
		had := a.jobs.Len()
		// At least one member is read for the one that was given, and more while there is
		// nothing to give.
		for a.jobs.Len() <= had || !a.jobs.Ready() {
			if a.next == nil && !a.last {
				a.find()
			}
			if a.next == nil || !a.jobs.Fits(a.cost()) {
				break
			}
			j := a.free
			a.free = nil
			if j == nil {
				j = &job{}
			}
			j.raw, j.good = a.next, false
			a.jobs.Push(j, a.cost(), j.run)
			a.next = nil
		}
		if a.jobs.Len() == 0 {
			return 0
		}
		j := a.jobs.Pop()
		if !j.good {
			a.back(j)
			return 0
		}
		a.out, a.free, a.any = j.out, j, true
	}
	n := copy(p, a.out)
	a.out = a.out[n:]
	return n
}

// size is that of the data of a member, if it is right.
func size(raw []byte) uint64 { return binary.LittleEndian.Uint64(raw[len(raw)-16:]) }

func (a *ahead) cost() int64 { return int64(len(a.next)) + int64(size(a.next)) }

// back puts j and all behind it before buf.
func (a *ahead) back(j *job) {
	all := j.raw
	for a.jobs.Len() > 0 {
		all = append(all[:len(all):len(all)], a.jobs.Pop().raw...)
	}
	a.buf = append(append(all[:len(all):len(all)], a.next...), a.buf...)
	a.next, a.last = nil, true
}

// rest is the input that is not given.
func (a *ahead) rest() io.Reader {
	if a.err != nil {
		return io.MultiReader(bytes.NewReader(a.buf), failing{a.err})
	}
	return io.MultiReader(bytes.NewReader(a.buf), a.r)
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

// find reads the next member. It sets last if there is none that can be decoded ahead.
func (a *ahead) find() {
	// Several members must fit, and a large one is not worth the wait.
	most := a.jobs.Most()
	for a.seen = headerSize; ; {
		if len(a.buf) >= headerSize {
			if h, ok := parseHeader(a.buf); !ok || h.version != 1 {
				break
			}
		}
		if n := a.end(); n > 0 {
			a.next, a.buf = a.buf[:n:n], a.buf[n:]
			if s := size(a.next); s > uint64(most) || a.cost() > most {
				a.buf, a.next = append(a.next, a.buf...), nil
				break
			}
			return
		}
		if a.err != nil || int64(len(a.buf)) > most/16 {
			break
		}
		if len(a.buf) == cap(a.buf) {
			a.buf = append(make([]byte, 0, max(2*len(a.buf), 1<<16)), a.buf...)
		}
		n, err := a.r.Read(a.buf[len(a.buf):min(cap(a.buf), len(a.buf)+1<<20)])
		a.buf, a.err = a.buf[:len(a.buf)+n], err
	}
	a.last = true
}

// end looks for that of the member at the start of buf.
func (a *ahead) end() int {
	is := func(n int) bool {
		return n >= headerSize+trailerSize && binary.LittleEndian.Uint64(a.buf[n-8:]) == uint64(n)
	}
	for a.seen < len(a.buf) {
		i := bytes.Index(a.buf[a.seen:], []byte(magic))
		if i < 0 {
			a.seen = max(a.seen, len(a.buf)-len(magic)+1)
			break
		}
		a.seen += i
		if len(a.buf)-a.seen < headerSize {
			break // until there is more
		}
		if _, ok := parseHeader(a.buf[a.seen:]); ok && is(a.seen) {
			return a.seen
		}
		a.seen++
	}
	if a.err == io.EOF && is(len(a.buf)) {
		return len(a.buf)
	}
	return 0
}

// run decodes the member. If anything is wrong, Reader does it again to see what.
func (j *job) run() {
	n := int(size(j.raw))
	// What is said to be so much more than its input may not be true.
	want := int(min(int64(n)+1, 64*int64(len(j.raw))))
	if j.out == nil || cap(j.out) < want || cap(j.out)-want > want/4+1<<16 {
		j.out = make([]byte, 0, want)
	}
	h, _ := parseHeader(j.raw)
	d := &j.d
	d.SetBytes(j.raw[headerSize : len(j.raw)-trailerSize])
	d.W = j.out[:0]
	err := h.begin(d)
	if err == nil {
		err = d.Run(n)
	}
	if err == nil && !d.Ended {
		err = d.Run(n + 1)
	}
	j.out, d.W = d.W, nil
	if err != nil || !d.Ended || d.EndLen != coder.MinMatch || len(j.out) != n || d.Finish(false) != nil || len(d.Rest()) != 0 {
		return
	}
	trailer := j.raw[len(j.raw)-trailerSize:]
	j.good = bytes.Equal(trailer, h.appendTrailer(nil, crc32.ChecksumIEEE(j.out), uint64(n), uint64(len(j.raw)-trailerSize)))
}
