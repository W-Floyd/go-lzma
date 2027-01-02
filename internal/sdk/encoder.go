// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package sdk makes the LZMA and LZMA2 that the LZMA SDK and 7-Zip make, from 4.23 on. See
// lzma/SPEC-SDK.md.
package sdk

import (
	"github.com/W-Floyd/go-lzma/internal/coder"
)

// Options are those of the encoder after normalization, so none of them is a default.
type Options struct {
	Release  int // as in 1900 for 19.00
	Props    coder.Props
	Dict     uint32
	Normal   bool // algo
	FB       int
	Tree     bool  // btMode
	Hash     int   // bytes, 2 to 5
	Cut      int   // mc
	Threaded bool  // the match finder has threads of its own
	DataSize int64 // that is known in advance, or -1
	// More is for algo 2 and up of releases before 4.34.
	More bool
}

// encoder is what LZMA and LZMA2 have in common.
type encoder struct {
	coder.Encoder
	Options
	*finder
	p int // what is coded; pos is ahead of it

	matches []pair // at p, if pos is p+1
	longest int

	normal *normal // or nil
}

func newEncoder(data []byte, o Options) *encoder {
	e := &encoder{Options: o, finder: newFinder(data, o)}
	if o.Release < 449 && !o.Normal {
		e.window = newWindow(data, o)
	}
	if o.Normal {
		e.normal = &normal{encoder: e, t: coder.Costs16, window: 1 << 11}
		if o.Release < 1806 {
			e.normal.window, e.normal.old = 1<<12, true
		}
		if o.Release < 458 {
			e.normal.t = coder.CostsOld
		}
	}
	e.Reset(o.Props)
	return e
}

// item codes the next one, and says if the finder is not ahead of it.
func (e *encoder) item() bool {
	if e.normal == nil {
		p := e.fast()
		e.Put(p, e.data, e.p, uint32(e.p))
		e.p += int(p.Len)
		return e.p == e.pos
	}
	n := e.normal
	p := n.packet()
	at := uint32(e.p)
	e.Put(p, e.data, e.p, at)
	e.p += int(p.Len)
	n.count(p, at)
	if e.p != e.pos {
		return false
	}
	n.refresh()
	return true
}

// first codes the first byte.
func (e *encoder) first() {
	e.find()
	e.Put(literal, e.data, 0, 0)
	e.p = 1
}

// Encode appends LZMA to dst. It returns nil if that is not what target wants.
func Encode(dst, data []byte, o Options, marker bool, target *coder.Target) []byte {
	if o.Release < 434 {
		return encodeAncient(dst, data, o, marker, target)
	}
	e := newEncoder(data, o)
	defer freeTable(e.main)
	e.Out = dst
	e.Init()
	if e.normal != nil {
		e.normal.fill()
	}
	if len(data) > 0 {
		e.first()
	}
	for e.p < len(data) {
		e.item()
		if !target.Due(e.Out) {
			return nil
		}
	}
	if marker {
		e.Put(coder.Packet{Kind: coder.End, Len: coder.MinMatch}, data, e.p, uint32(e.p))
	}
	e.Flush()
	if !target.Begins(e.Out) {
		return nil
	}
	return e.Out
}

// Encode2 is Encode for LZMA2 in blocks of a size, or in one if that is 0. options is asked
// with the size of each block.
func Encode2(dst, data []byte, block int, target *coder.Target, options func(size int) Options) []byte {
	for len(data) > 0 {
		n := len(data)
		if block > 0 {
			n = min(n, block)
		}
		if dst = encodeBlock(dst, data[:n], options(n), target); dst == nil {
			return nil
		}
		data = data[n:]
	}
	dst = append(dst, coder.ChunkEnd)
	if !target.Begins(dst) {
		return nil
	}
	return dst
}

// model is what is kept to be restored after a stored chunk.
type model struct {
	coder.Model
	lit   []uint16
	state uint8
	reps  [4]uint32
}

func (m *model) save(e *encoder) {
	m.Model, m.state, m.reps = e.Model, e.State, e.Reps
	m.lit = append(m.lit[:0], e.Lit...)
}

func (m *model) restore(e *encoder) {
	lit := e.Lit
	copy(lit, m.lit)
	e.Model, e.State, e.Reps = m.Model, m.state, m.reps
	e.Lit = lit
}

func encodeBlock(dst, data []byte, o Options, target *coder.Target) []byte {
	e := newEncoder(data, o)
	defer freeTable(e.main)
	window, fullPacked := 1<<11, 49152
	if o.Release < 1806 {
		window, fullPacked = 1<<12, 57343
	}
	var kept model
	coded := false
	for begin := 0; begin < len(data); begin = e.p {
		if !target.Chunk(dst) {
			return nil
		}
		if !coded {
			e.Reset(o.Props)
		}
		kept.save(e)
		e.Out = e.Out[:0]
		e.Init()
		if e.normal != nil {
			e.normal.fill()
		}
		if begin == 0 {
			e.first()
		}
		for e.p < len(data) {
			if e.item() && e.p < len(data) &&
				(e.p-begin+window+300 >= coder.MaxChunk || e.Shifts() >= fullPacked) {
				break
			}
			if !target.Due(e.Out) {
				return nil
			}
		}
		e.Flush()
		size, packed := e.p-begin, len(e.Out)
		if packed+2 >= size || packed > coder.MaxPackedChunk {
			control := byte(coder.ChunkStored)
			if begin == 0 {
				control = coder.ChunkStoredDict
			}
			for rest := data[begin:e.p]; len(rest) > 0; {
				n := min(len(rest), 1<<16)
				dst = append(coder.Chunk{Control: control, Size: n}.Append(dst), rest[:n]...)
				rest = rest[n:]
				control = coder.ChunkStored
			}
			kept.restore(e)
			continue
		}
		c := coder.Chunk{Control: coder.ChunkLZMA, Size: size, Packed: packed, Props: o.Props.Byte()}
		switch {
		case begin == 0:
			c.Control |= coder.ResetDict
		case !coded:
			c.Control |= coder.ResetProps
		}
		coded = true
		dst = append(c.Append(dst), e.Out...)
	}
	return dst
}

// repeats is how many bytes at p are as those at a distance less 1.
func (e *encoder) repeats(p int, dist uint32, most int) int {
	from := p - int(dist) - 1
	if from < 0 || most <= 0 {
		return 0
	}
	return coder.Same(e.data[from:], e.data[p:p+most])
}

func rep(i int, dist uint32, n int) coder.Packet {
	return coder.Packet{Kind: coder.Rep0 + coder.Kind(i), Dist: dist, Len: uint16(n)}
}

func match(dist uint32, n int) coder.Packet {
	return coder.Packet{Kind: coder.Match, Dist: dist, Len: uint16(n)}
}

var literal = coder.Packet{Kind: coder.Literal, Len: 1}

// begin is for a parser: it makes sure that matches are those at p, and returns how many
// bytes there are for it.
func (e *encoder) begin() (avail int) {
	avail = len(e.data) - e.p
	if e.pos == e.p {
		e.matches, e.longest = e.find()
	} else if e.Release < 459 && e.Release >= 449 {
		avail--
	}
	return min(avail, coder.MaxMatch)
}

// farther says that b is much farther than a.
func farther(a, b uint32) bool { return b>>7 > a }

// fast is the parser for algo 0.
func (e *encoder) fast() coder.Packet {
	avail := e.begin()
	p := e.p
	if avail < 2 {
		return literal
	}
	repLen, repIndex := 0, 0
	for i, d := range e.Reps {
		n := e.repeats(p, d, avail)
		if n < 2 {
			continue
		}
		if n >= e.FB {
			e.skip(n - 1)
			return rep(i, d, n)
		}
		if n > repLen {
			repLen, repIndex = n, i
		}
	}
	m, d := e.longest, uint32(0)
	list := e.matches
	if len(list) > 0 {
		d = list[len(list)-1].Dist
	}
	if m >= e.FB {
		e.skip(m - 1)
		return match(d, m)
	}
	if m >= 2 {
		for len(list) > 1 && m == int(list[len(list)-2].N)+1 && farther(list[len(list)-2].Dist, d) {
			list = list[:len(list)-1]
			m, d = int(list[len(list)-1].N), list[len(list)-1].Dist
		}
		if m == 2 && d >= 128 {
			m = 1
		}
	}
	more := uint32(0)
	if e.Release < 459 {
		more = 1
	}
	if repLen >= 2 && (repLen+1 >= m || repLen+2 >= m && d >= 512+more || repLen+3 >= m && d >= 32768+more) {
		e.skip(repLen - 1)
		return rep(repIndex, e.Reps[repIndex], repLen)
	}
	if m < 2 || avail <= 2 {
		return literal
	}
	e.matches, e.longest = e.find()
	if m2 := e.longest; m2 >= 2 {
		d2 := e.matches[len(e.matches)-1].Dist
		if m2 >= m && d2 < d || m2 == m+1 && !farther(d, d2) || m2 > m+1 ||
			m2+1 >= m && m >= 3 && farther(d2, d) {
			return literal
		}
	}
	for _, d := range e.Reps {
		if e.Release < 459 {
			if e.repeats458(p+1, d)+1 >= m {
				return literal
			}
			continue
		}
		n := max(m-1, 2)
		if e.repeats(p+1, d, min(n, len(e.data)-p-1)) == n {
			return literal
		}
	}
	e.skip(m - 2)
	return match(d, m)
}

// repeats458 is what releases up to 4.58 have for repeats at p, behind p-1 of the parser. It
// does not look at the first byte, and may look at some behind the end.
func (e *encoder) repeats458(p int, dist uint32) int {
	from := p - int(dist) - 1
	at := func(i int) byte {
		if i < len(e.data) {
			return e.data[i]
		}
		return 0
	}
	most := len(e.data) - p
	if e.window != nil {
		at = e.window.at
		most = min(most, coder.MaxMatch)
	}
	if from < 0 || at(from+1) != at(p+1) || at(from+2) != at(p+2) {
		return -1
	}
	n := 2
	for n < most && at(from+n) == at(p+n) {
		n++
	}
	return n
}

// window is where in memory the input is, for releases up to 4.43. They read from an old
// address when the data have just been moved.
type window struct {
	data                 []byte
	before, behind, size int
	base                 int
	bases                []int // that it had
	shifted              int   // by the last step
}

func newWindow(data []byte, o Options) *window {
	w := &window{data: data, before: int(o.Dict) + 4096, behind: o.FB + 274}
	w.size = (w.before+w.behind)*3/2 + 256
	return w
}

// step tells that the finder is now at p.
func (w *window) step(p int) {
	w.shifted = 0
	if p > w.base+w.size-w.behind {
		o := p - w.base - w.before
		if o > 0 {
			o--
		}
		w.bases = append(w.bases, w.base)
		w.base += o
		w.shifted = o
	}
}

// at is what is read for a position by an address from before the last step.
func (w *window) at(p int) byte {
	p -= w.base - w.shifted // from the start of the memory
	for i, base := len(w.bases), w.base; ; base = w.bases[i] {
		if p+base < len(w.data) && p < w.size {
			return w.data[p+base]
		}
		if i--; i < 0 {
			return 0
		}
	}
}
