// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package seek

import (
	"bufio"
	"io"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/filter"
	"github.com/W-Floyd/go-lzma/internal/liblzma"
)

// decoder reads a part from a point on.
type decoder struct {
	io.Reader
	part    *Part
	d       coder.Decoder2
	in      *bufio.Reader // of LZMA2
	from    int64         // In of the point
	filters []*filter.Reader
	at      int64 // of what is before the filters
	before  func() error
}

// The first byte of a state behind those of the filters.
const (
	stateFresh = iota // there is nothing else, as LZMA2 begins anew
	stateGoesOn
)

// open makes a decoder. If before is set, it is called when all before at was given, and
// can take a point.
func open(r io.ReaderAt, p *Part, pt *Point, before func() error) (*decoder, error) {
	d := &decoder{part: p, from: pt.In, at: pt.Out, before: before}
	state, err := pt.state()
	if err != nil {
		return nil, err
	}
	var source io.Reader = io.NewSectionReader(r, p.Offset+pt.In, p.Packed-pt.In)
	run := d.run
	if p.LZMA2 {
		run = d.run2
	}
	top := &coder.Reader{D: &d.d.Decoder, Run: run}
	d.Reader = top
	d.filters = make([]*filter.Reader, len(p.Filters))
	for i := len(p.Filters) - 1; i >= 0; i-- {
		f, err := filter.New(p.Filters[i].ID, p.Filters[i].Props, false)
		if err != nil {
			return nil, err
		}
		d.filters[i] = filter.NewReader(d.Reader, f)
		d.Reader = d.filters[i]
	}
	if state != nil {
		for _, f := range d.filters {
			if state, err = f.SetState(state); err != nil {
				return nil, ErrIndex
			}
			d.at += int64(f.Pending())
		}
		if len(state) == 0 || state[0] > stateGoesOn || state[0] == stateFresh && (!p.LZMA2 || len(state) > 1) {
			return nil, ErrIndex
		}
	}
	goesOn := len(state) > 1

	l := &d.d
	if p.LZMA2 {
		d.in = bufio.NewReaderSize(source, 1<<16)
		l.Reset2(d.in, max(p.DictSize, minDict))
		l.Step = before != nil
		if goesOn {
			err = l.SetState2(state[1:])
		}
	} else {
		l.SetReader(source)
		l.Dict = max(p.DictSize, minDict)
		if goesOn {
			err = l.SetState(state[1:])
		} else {
			if p.Zero {
				l.W = append(l.W, 0)
			}
			props, _ := coder.ParseProps(p.Props)
			l.Reset(props)
			err = l.Begin()
		}
	}
	if err == coder.ErrState {
		err = ErrIndex
	}
	*top = *coder.NewReader(&l.Decoder, run)
	return d, err
}

const minDict = 1 << 12

// used is how much of the part was read.
func (d *decoder) used() int64 {
	if d.part.LZMA2 {
		return d.from + d.d.Read
	}
	return d.from + d.d.Consumed()
}

func (d *decoder) run(limit int) error {
	l, size := &d.d, d.part.Size
	if d.before != nil {
		if err := d.before(); err != nil {
			return err
		}
	}
	at := len(l.W)
	if size >= 0 {
		limit = at + int(min(int64(limit-at), size-d.at))
	}
	err := l.Run(limit)
	d.at += int64(len(l.W) - at)
	switch {
	case err != nil:
		return err
	case l.Ended && size >= 0 && d.at != size:
		return ErrCorrupt
	case !l.Ended && d.at != size:
		return nil
	}
	if err := l.Finish(true); err != nil {
		return err
	}
	if d.part.Marker && !l.Ended {
		return ErrCorrupt
	}
	return io.EOF
}

func (d *decoder) run2(limit int) error {
	if d.before != nil {
		if err := d.before(); err != nil {
			return err
		}
	}
	at := len(d.d.W)
	err := d.d.Run2(limit)
	d.at += int64(len(d.d.W) - at)
	return err
}

// out is how much came out of the filters.
func (d *decoder) out() int64 {
	at := d.at
	for _, f := range d.filters {
		at -= int64(f.Pending())
	}
	return at
}

// state is that of now, for a call of before.
func (d *decoder) state(fresh bool) []byte {
	b := make([]byte, 0, int(min(int64(d.d.Dict), int64(len(d.d.W))))+2*len(d.d.Lit)+1<<13)
	for _, f := range d.filters {
		b = f.AppendState(b)
	}
	switch {
	case fresh:
		return append(b, stateFresh)
	case d.part.LZMA2:
		return d.d.AppendState2(append(b, stateGoesOn))
	}
	return d.d.AppendState(append(b, stateGoesOn))
}

// The states are compressed quickly. What it takes to read them is fixed: these properties.
var stateProps = coder.Props{LC: 3, LP: 0, PB: 2}

func (p *Point) setState(b []byte) {
	p.raw = int64(len(b))
	p.packed = liblzma.Encode(nil, b, liblzma.Options{
		Props: stateProps, Dict: 1 << 20, Finder: liblzma.HC4, Nice: 128, Depth: 8,
	}, false, nil)
}

func (p *Point) state() ([]byte, error) {
	if p.packed == nil {
		return nil, nil
	}
	d := coder.Decoder{Dict: 1<<32 - 1, W: make([]byte, 0, min(p.raw, 1<<26))}
	d.Reset(stateProps)
	d.SetBytes(p.packed)
	if d.Begin() != nil || d.Run(int(p.raw)) != nil || int64(len(d.W)) != p.raw || d.Finish(false) != nil {
		return nil, ErrIndex
	}
	return d.W, nil
}
