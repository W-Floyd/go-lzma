// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"context"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

// Place is all that must be known to go on with an encoder from the middle of the data, but for
// those. Unlike a pause, it can be behind any packet or chunk.
type Place struct {
	Pos int64 // in the data, more than 0
	Out int64 // in the output. The range coder can hold some back that is in State
	// Reset and Props are for LZMA2. With Reset there is no State.
	Reset, Props bool
	// Ahead is how far the finder is ahead, and Packets are what the parser decided for there.
	Ahead   int
	Packets []coder.Packet
	State   []byte
}

// MostAhead is more than Ahead can be.
const MostAhead = ahead

// Kind is what a stream is.
type Kind struct {
	LZMA2  bool
	Marker bool // for LZMA
}

// take is only for an encoder of all data.
func (e *encoder) take(out int, c *chunks) Place {
	p := Place{Pos: int64(e.p), Out: int64(out), Ahead: e.pos - e.p}
	if c != nil {
		p.Reset, p.Props = c.needsState, c.needsProps
		e.Init()
	}
	if p.Reset {
		return p
	}
	p.State = e.state(p.Pos)
	if e.normal != nil {
		for i := len(e.normal.packets) - 1; i >= 0; i-- {
			p.Packets = append(p.Packets, e.normal.packets[i])
		}
	}
	return p
}

// EncodePlaces is Encode or Encode2 of all data. It also returns places that are at least spacing
// apart.
func EncodePlaces(ctx context.Context, data []byte, o Options, k Kind, spacing int) ([]byte, []Place, error) {
	e := newEncoder(data, o, nil)
	e.progress = coder.ProgressOf(ctx)
	defer e.stop()
	var places []Place
	var out []byte
	var c *chunks
	if k.LZMA2 {
		c = &chunks{encoder: e, needsProps: true, needsDict: true}
	} else {
		e.Init()
	}
	for stop := spacing; ; stop = e.p + spacing {
		var err error
		if out, err = e.upTo(ctx, out, c, min(stop, len(data))); err != nil {
			return nil, nil, err
		}
		if e.p >= len(data) {
			return e.finish(out, k), places, nil
		}
		if c == nil && e.Held() > maxHeld {
			continue
		}
		n := len(out)
		if c == nil {
			n = len(e.Out)
		}
		places = append(places, e.take(n, c))
	}
}

// upTo codes at least up to stop. LZMA2 is appended to out, and LZMA to e.Out.
func (e *encoder) upTo(ctx context.Context, out []byte, c *chunks, stop int) ([]byte, error) {
	for i := 0; e.p < stop; i++ {
		if c != nil || i%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			e.tell()
		}
		switch {
		case c != nil:
			out = c.chunk(out)
		case e.p == 0:
			e.first()
		default:
			e.put(e.packet())
		}
	}
	e.tell()
	return out, nil
}

func (e *encoder) finish(out []byte, k Kind) []byte {
	if k.LZMA2 {
		return append(out, coder.ChunkEnd)
	}
	if k.Marker {
		e.end()
	}
	e.Flush()
	return e.Out
}

// EncodePart appends to dst what is from one place to another. from is nil for the start, and to
// for the end. The error is ErrState if from is not right for data. If it is wrong in other ways,
// so is the output.
func EncodePart(ctx context.Context, dst, data []byte, o Options, k Kind, from, to *Place) ([]byte, error) {
	before, pos := 0, 0
	if from != nil {
		if from.Pos < 1 || from.Pos > int64(len(data)) {
			return nil, ErrState
		}
		pos = int(from.Pos)
		before = max(0, pos-int(o.Dict))
	}
	stop := len(data)
	if to != nil {
		if to.Pos < int64(pos) || to.Pos > int64(len(data)) {
			return nil, ErrState
		}
		stop = int(to.Pos)
	}
	e := newEncoder(data[before:], o, nil)
	defer e.stop()
	e.base = uint32(before)
	var c *chunks
	if k.LZMA2 {
		c = &chunks{encoder: e, needsProps: true, needsDict: true}
	} else {
		e.Out = dst
		e.Init()
	}
	if from != nil {
		if c != nil {
			c.needsDict, c.needsProps, c.needsState = false, from.Props, from.Reset
		}
		if err := e.goOn(from, pos-before); err != nil {
			return nil, err
		}
	}
	e.progress, e.told = coder.ProgressOf(ctx), pos-before
	dst, err := e.upTo(ctx, dst, c, stop-before)
	switch {
	case err != nil:
		return nil, err
	case e.p != stop-before:
		return nil, ErrState
	case to == nil:
		return e.finish(dst, k), nil
	case c == nil:
		return e.Out, nil
	}
	return dst, nil
}

// goOn makes e as it was at a place, which is at p of the data.
func (e *encoder) goOn(from *Place, p int) error {
	e.p = p
	if from.Reset {
		if from.Ahead != 0 || len(from.Packets) != 0 {
			return ErrState
		}
	} else if err := e.setState(from.State, from.Pos); err != nil {
		return err
	}
	if from.Ahead < 0 || from.Ahead > min(MostAhead, len(e.data)-p) || !e.fit(from) {
		return ErrState
	}
	if n := e.normal; n != nil {
		for i := len(from.Packets) - 1; i >= 0; i-- {
			n.packets = append(n.packets, from.Packets[i])
		}
	}
	if from.Ahead == 0 {
		e.skip(p)
		return nil
	}
	// The parser may begin with what was found last.
	e.skip(p + from.Ahead - 1)
	e.matches, e.longest = e.find()
	return nil
}

// fit says if the packets are right for the data, as Put relies on that.
func (e *encoder) fit(from *Place) bool {
	if e.normal == nil && len(from.Packets) > 0 {
		return false
	}
	p, reps := e.p, e.Reps
	for _, k := range from.Packets {
		n := int(k.Len)
		i := 0
		switch {
		case p+n > len(e.data) || n > coder.MaxMatch:
			return false
		case k.Kind == coder.Literal && n == 1:
			p++
			continue
		case k.Kind == coder.ShortRep && n == 1:
		case n < coder.MinMatch:
			return false
		case k.Kind == coder.Match:
			i = -1
			if k.Dist >= e.Options.Dict {
				return false
			}
			reps = [4]uint32{k.Dist, reps[0], reps[1], reps[2]}
		case k.Kind >= coder.Rep0 && k.Kind <= coder.Rep3:
			i = int(k.Kind - coder.Rep0)
		default:
			return false
		}
		if i > 0 {
			reps = after(reps, uint32(i))
		}
		if int64(reps[0]) >= int64(p) || coder.Same(e.data[p-int(reps[0])-1:], e.data[p:p+n]) != n {
			return false
		}
		p += n
	}
	return p == e.p+from.Ahead || p == e.p+from.Ahead-1
}
