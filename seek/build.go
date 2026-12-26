// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package seek

import (
	"bytes"
	"context"
	"hash"
	"io"
	"sync"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/parallel"
)

// Options are for making an index.
type Options struct {
	// Spacing is about how much data there is from one point to the next in a part. A point
	// has up to a dictionary of data, compressed. 0 means 4 times the dictionary of the
	// part, or 16 MiB if that is more. If it is negative there are no points, so there is
	// nothing to decode if all sizes are known.
	Spacing int64
	// Workers is how many parts are decoded at the same time, and how many states are
	// compressed. 0 is as many as there are processors.
	Workers int
}

const (
	// minSpacing is also how far apart points without a state are at least.
	minSpacing     = 1 << 16
	defaultSpacing = 16 << 20
)

func (o Options) spacing(p *Part) int64 {
	switch {
	case o.Spacing < 0:
		return 0
	case o.Spacing == 0:
		return max(defaultSpacing, 4*int64(p.DictSize))
	}
	return max(o.Spacing, minSpacing)
}

// Build makes an index of a file of a size that has the parts, in the order of the data. It
// decodes those of unknown size and those larger than the spacing, and only checks them.
func Build(ctx context.Context, r io.ReaderAt, size int64, parts []Part, o Options) (*Index, error) {
	x := &Index{FileSize: size, Parts: append([]Part(nil), parts...)}
	var todo []*Part
	for i := range x.Parts {
		p := &x.Parts[i]
		p.Points = nil
		if err := p.check(size); err != nil {
			return nil, err
		}
		if s := o.spacing(p); p.Size < 0 || s > 0 && p.Size > s {
			todo = append(todo, p)
		}
	}
	var err error
	if x.print, err = fingerprint(r, size); err != nil {
		return nil, err
	}
	errs := make([]error, len(todo))
	compress := make(chan struct{}, parallel.Workers(o.Workers))
	if !parallel.Each(ctx, o.Workers, len(todo), func(i int) bool {
		errs[i] = build(ctx, r, todo[i], o.spacing(todo[i]), compress)
		return errs[i] == nil
	}) {
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
		return nil, ctx.Err()
	}
	for i := range x.Parts {
		x.Parts[i].Check = nil
	}
	return x, x.arrange()
}

func build(ctx context.Context, r io.ReaderAt, p *Part, spacing int64, compress chan struct{}) error {
	var points []*Point
	var busy sync.WaitGroup
	defer busy.Wait()
	var d *decoder
	last := int64(0)
	take := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		since := d.at - last
		if spacing == 0 || since < minSpacing || p.LZMA2 && !d.d.Between() || d.at == p.Size {
			return nil
		}
		fresh := false
		if p.LZMA2 {
			// An error comes again when it is read.
			if b, err := d.in.Peek(1); err != nil || b[0] == coder.ChunkEnd {
				return nil
			} else {
				fresh = coder.Fresh(b[0])
			}
		}
		if !fresh && since < spacing {
			return nil
		}
		last = d.at
		pt := &Point{In: d.used(), Out: d.out()}
		points = append(points, pt)
		compress <- struct{}{} // before there is a copy of the window
		state := d.state(fresh)
		busy.Add(1)
		go func() {
			defer busy.Done()
			pt.setState(state)
			<-compress
		}()
		return nil
	}
	d, err := open(r, p, &Point{}, func() error { return take() })
	if err != nil {
		return err
	}
	var sum hash.Hash
	var want []byte
	if p.Check != nil {
		if sum, want, err = p.Check(); err != nil {
			return err
		}
	}
	size := int64(0)
	for buf := make([]byte, 1<<16); ; {
		n, err := d.Read(buf)
		size += int64(n)
		if sum != nil {
			sum.Write(buf[:n])
		}
		if p.Size >= 0 && size > p.Size {
			return ErrCorrupt
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if p.Size >= 0 && size != p.Size || p.LZMA2 && d.used() != p.Packed {
		return ErrCorrupt
	}
	if sum != nil && !bytes.Equal(sum.Sum(nil), want) {
		return ErrChecksum
	}
	busy.Wait()
	p.Size, p.Packed = size, d.used()
	for _, pt := range points {
		p.Points = append(p.Points, *pt)
	}
	return nil
}
