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
		return &queue{finder: finder{data: data}, final: true, ahead: newAhead(o, min(int(o.Dict), len(data)))}
	}
	return &queue{finder: *newFinder(data, o, ring), final: true, pairs: make([]pair, 0, 4*coder.MaxMatch)}
}

// newStreamQueue is for data that come with begin and later.
func newStreamQueue(o Options) *queue {
	if o.Workers > 0 {
		return &queue{ahead: newAhead(o, int(o.Dict))}
	}
	return newQueue(nil, o, int(o.Dict)+1)
}

// stop must be called if there may be Workers.
func (q *queue) stop() {
	if q.ahead != nil {
		q.ahead.stop()
	}
}

// pause returns when no goroutine reads the data. Until then they must not change.
func (q *queue) pause() {
	if q.ahead != nil {
		q.ahead.pause()
	}
}

func (q *queue) forget() {
	if q.ahead != nil {
		q.ahead.forget()
		return
	}
	q.finder.forget()
}

// searched is where what is not yet in the finder begins. With Workers that can be before pos, as
// they stop when the parser skips what they had not come to.
func (q *queue) searched() int {
	if q.ahead != nil {
		return q.ahead.small.pos
	}
	return q.finder.pos
}

// move is for when the first n bytes of the data were dropped.
func (q *queue) move(n int) {
	q.pos -= n
	q.finder.pos -= n
	if q.ahead != nil {
		q.ahead.move(n)
	}
}

// begin is for other data, which start at the current position 0.
func (q *queue) begin(data []byte) {
	q.data, q.pos, q.finder.pos = data, 0, 0
	q.next, q.n = 0, 0
	if q.ahead != nil {
		q.ahead.begin()
	}
}

// find returns the matches at pos, and the length of the longest, which can be more than in
// the list. They are valid until the next call.
func (q *queue) find() ([]pair, int) {
	if q.ahead != nil {
		if q.ahead.quit == nil {
			end := len(q.data)
			if !q.final {
				end -= coder.MaxMatch
			}
			q.ahead.start(q.data, q.pos, end)
		}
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
