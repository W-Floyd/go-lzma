// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import (
	"bytes"
	"context"
	"encoding/binary"
	"math/bits"
)

// Target is what an encoder's output is compared with while it is made, so that a wrong one
// is given up early. A nil Target allows everything.
type Target struct {
	Ctx  context.Context
	Want []byte
	Any  bool // all output is right, so only Ctx stops the encoder
	// Enough, if it is not 0, is after how many right bytes to stop. Reached is then set, and
	// the encoder ends as if the output was wrong.
	Enough  int
	Reached bool
	// Progress, if there is one, gets how much more was coded.
	Progress func(n int)

	same  int // so much of the output is known to be right
	base  int // where the output of the range coder begins in Want, for LZMA2
	skip  bool
	calls int
}

// Until is a Target that allows everything until ctx is done.
func Until(ctx context.Context) *Target { return &Target{Ctx: ctx, Any: true} }

// every is how much the output grows between two comparisons.
const every = 32

// Begins says if Want begins with out, which must begin with what it was the last time.
func (t *Target) Begins(out []byte) bool {
	if t == nil {
		return true
	}
	return t.compare(out, 0)
}

// Due is a cheap Begins, which does nothing if out has hardly grown.
func (t *Target) Due(out []byte) bool {
	if t == nil {
		return true
	}
	if t.calls++; t.calls%256 == 0 && t.Ctx != nil && t.Ctx.Err() != nil {
		return false
	}
	return t.Any || t.skip || t.base+len(out)-t.same < every || t.compare(out, t.base)
}

func (t *Target) compare(out []byte, base int) bool {
	if t.Any {
		return true
	}
	end := base + len(out)
	if end > len(t.Want) {
		return false
	}
	from := max(t.same, base)
	if !bytes.Equal(out[from-base:], t.Want[from:end]) {
		return false
	}
	t.same = end
	if t.Enough > 0 && end >= t.Enough {
		t.Reached = true
		return false
	}
	return true
}

// Is says if out is all of Want.
func (t *Target) Is(out []byte) bool { return len(out) == len(t.Want) && t.Begins(out) }

// Chunk tells that the range coder begins a chunk of LZMA2 behind out. Due gets then only
// what is in the chunk, without its header.
func (t *Target) Chunk(out []byte) bool {
	if t == nil || t.Any {
		return true
	}
	if !t.compare(out, 0) || len(out) == len(t.Want) {
		return false
	}
	c := t.Want[len(out)]
	t.skip = c < ChunkLZMA
	t.base = len(out) + 5
	if c >= ChunkLZMA|ResetProps {
		t.base++
	}
	return true
}

// Same is how many bytes a and b have in common at their start.
func Same(a, b []byte) int {
	n := min(len(a), len(b))
	a, b = a[:n], b[:n]
	i := 0
	for ; i+8 <= n; i += 8 {
		if x := binary.LittleEndian.Uint64(a[i:]) ^ binary.LittleEndian.Uint64(b[i:]); x != 0 {
			return i + bits.TrailingZeros64(x)/8
		}
	}
	for ; i < n && a[i] == b[i]; i++ {
	}
	return i
}

// At tells that the range coder begins at an offset of Want. Due gets then only what is
// behind that.
func (t *Target) At(base int) bool {
	if t == nil || t.Any {
		return true
	}
	t.base, t.skip = base, false
	return base <= len(t.Want)
}
