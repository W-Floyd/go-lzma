// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import "github.com/W-Floyd/go-lzma/internal/coder"

// batch is how many positions a tree is searched for at a time.
const batch = 32

// queue is a finder that searches ahead of what the parser asks for. For trees that costs hardly
// more than to skip, and they become the same. It is faster, as one search can then begin
// before the one before it is through, without the parser between them.
type queue struct {
	finder
	pos   int  // of the parser. The one of the finder is ahead by what is in the queue
	final bool // there is no more data

	next, n int
	pairs   []pair
	ends    [batch + 1]int
	longest [batch]int

	// ahead, if it is set, does all instead of finder.
	ahead *aheadFinder
}

func newQueue(data []byte, o Options, ring int) *queue {
	if o.Workers > 0 && len(data) >= blockSize {
		return &queue{finder: finder{data: data}, ahead: newAhead(data, o)}
	}
	return &queue{finder: *newFinder(data, o, ring), final: true, pairs: make([]pair, 0, 4*coder.MaxMatch)}
}

// stop must be called if there may be Workers.
func (q *queue) stop() {
	if q.ahead != nil {
		q.ahead.stop()
	}
}

// begin is for other data, which start at the current position 0.
func (q *queue) begin(data []byte) {
	q.data, q.pos, q.finder.pos = data, 0, 0
	q.next, q.n = 0, 0
}

// find returns the matches at pos, and the length of the longest, which can be more than in
// the list. They are valid until the next call.
func (q *queue) find() ([]pair, int) {
	if q.ahead != nil {
		q.pos++
		return q.ahead.find(q.pos - 1)
	}
	if q.next == q.n {
		q.fill()
	}
	i := q.next
	q.next++
	q.pos++
	return q.pairs[q.ends[i]:q.ends[i+1]], q.longest[i]
}

func (q *queue) fill() {
	n := 1
	if q.kind.tree() {
		// What a search finds depends on up to a longest match behind it.
		n = len(q.data) - q.finder.pos
		if !q.final {
			n -= coder.MaxMatch
		}
		n = max(1, min(n, batch))
	}
	q.pairs = q.pairs[:0]
	for i := range n {
		q.pairs, q.longest[i] = q.finder.find(q.pairs)
		q.ends[i+1] = len(q.pairs)
	}
	q.next, q.n = 0, n
}

// skip goes on by n without a search.
func (q *queue) skip(n int) {
	q.pos += n
	if q.ahead != nil {
		return
	}
	k := min(n, q.n-q.next)
	q.next += k
	q.finder.skip(n - k)
}
