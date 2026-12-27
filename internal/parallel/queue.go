// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package parallel

import "math"

// MaxMemory is what a Queue may hold if nothing else is said.
const MaxMemory = min(1<<30, math.MaxInt/8)

// Queue runs functions at the same time, and gives their results in the order they came in.
// Each has a goroutine that ends with it, so a Queue can just be dropped.
type Queue[T any] struct {
	slots chan struct{}
	depth int
	most  int64
	used  int64
	all   []queued[T]
}

type queued[T any] struct {
	v    T
	cost int64
	done chan struct{}
}

// NewQueue is for so many workers and so much memory, or MaxMemory if most is not above 0.
func NewQueue[T any](workers int, most int64) *Queue[T] {
	if most <= 0 {
		most = MaxMemory
	}
	// Some more wait, so that none is idle while a result is used.
	return &Queue[T]{slots: make(chan struct{}, workers), depth: workers + workers/4 + 1, most: min(most, math.MaxInt/2)}
}

// Most is how much a function can take to be run at all.
func (q *Queue[T]) Most() int64 { return q.most }

func (q *Queue[T]) Len() int { return len(q.all) }

// Fits says if Push would keep to the limits.
func (q *Queue[T]) Fits(cost int64) bool {
	return len(q.all) < q.depth && cost <= q.most-q.used
}

// Push runs f, which v is the result of, or nothing if f is nil.
func (q *Queue[T]) Push(v T, cost int64, f func()) {
	done := make(chan struct{})
	q.all = append(q.all, queued[T]{v, cost, done})
	q.used += cost
	if f == nil {
		close(done)
		return
	}
	go func() {
		q.slots <- struct{}{}
		defer func() { <-q.slots; close(done) }()
		f()
	}()
}

// Ready says if Pop would not wait.
func (q *Queue[T]) Ready() bool {
	if len(q.all) == 0 {
		return false
	}
	select {
	case <-q.all[0].done:
		return true
	default:
		return false
	}
}

// Pop waits for the first result. There must be one.
func (q *Queue[T]) Pop() T {
	first := q.all[0]
	<-first.done
	q.all[0] = queued[T]{}
	q.all = q.all[1:]
	q.used -= first.cost
	return first.v
}
