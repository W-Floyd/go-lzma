// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"math/bits"
	"sync"
	"sync/atomic"
)

const (
	// parts is how many parts the main table is divided into. Positions whose hashes are in
	// different parts are never in the same tree or chain, so each part can be searched by
	// itself.
	parts = 64

	// blocks are hashed, searched, and read by the parser at the same time.
	blocks = 3

	positionSize = 22 // of all in a block but pairs
	// usualPairs is how many pairs there is room for after a while, for each position. It is
	// more for few data. Noise of two values has most.
	usualPairs = 10
)

// blockSize is how many positions are searched before all goroutines wait for each other. Less
// data are searched without them.
var blockSize = 1 << 16

// aheadFinder finds what a finder does with several goroutines, and before the parser asks for it.
// That is possible as what is found does not depend on the parser: to skip changes a finder just
// like to search.
type aheadFinder struct {
	small   finder // with only the small tables
	large   finder // with only the main table and next
	shift   int    // of a main hash, for its part
	size    int    // of blocks
	workers int

	free, ready chan *block // each has room for all
	now         *block      // that the parser reads
	moved       int         // what the starts of blocks count more than positions, modulo the size of an int

	running sync.WaitGroup
	quit    chan struct{} // or nil if nothing runs
	stopped atomic.Bool
}

// block has the matches of the positions from start on.
type block struct {
	start, n int

	hash []uint32
	// How far back the last position with the same small hash is, which can be out of reach.
	back2, back3 []uint32

	order []uint32       // positions by part
	ends  [parts + 1]int // of the parts in order, each behind the one before it

	pairs [parts][]pair
	from  []uint32 // in the pairs of the part
	count []uint16
}

// newAhead is for distances up to most. The data come with start.
func newAhead(o Options, most int) *aheadFinder {
	size := blockSize
	// In next, a block must not overwrite what its first position can reach.
	f := newFinder(nil, o, most+size)
	a := &aheadFinder{
		small:   *f,
		large:   *f,
		shift:   max(0, bits.Len32(f.mask)-bits.Len32(parts-1)),
		size:    size,
		workers: min(o.Workers, parts),
		free:    make(chan *block, blocks),
		ready:   make(chan *block, blocks),
	}
	a.small.main, a.small.next = nil, nil
	a.large.hash2, a.large.hash3 = nil, nil
	for range blocks {
		all := make([]uint32, 5*size)
		cut := func() (s []uint32) { s, all = all[:size:size], all[size:]; return s }
		a.free <- &block{hash: cut(), back2: cut(), back3: cut(), order: cut(), from: cut(), count: make([]uint16, size)}
	}
	return a
}

// start lets goroutines search the positions before end that are not yet. Those before from are
// only entered, as the parser does not ask for them. It goes on until all is done or pause.
func (a *aheadFinder) start(data []byte, from, end int) {
	a.small.data, a.large.data = data, data
	a.quit = make(chan struct{})
	hashed := make(chan *block, blocks)
	a.running.Add(2)
	go a.hashAll(hashed, end, a.quit)
	go a.searchAll(hashed, from)
}

// pause returns when nothing runs. What was found is kept.
func (a *aheadFinder) pause() {
	if a.quit != nil {
		close(a.quit)
		a.running.Wait()
		a.quit = nil
	}
}

// stop is pause for when nothing is needed any more.
func (a *aheadFinder) stop() {
	a.stopped.Store(true)
	a.pause()
}

// begin is for other data, of which nothing was searched.
func (a *aheadFinder) begin() {
	if a.now != nil {
		a.free <- a.now
		a.now = nil
	}
	for len(a.ready) > 0 {
		a.free <- <-a.ready
	}
	a.small.pos, a.large.pos = 0, 0
}

// forget is that of finder.
func (a *aheadFinder) forget() {
	a.small.forget()
	a.large.forget()
}

// move is for when the first n bytes of the data are dropped.
func (a *aheadFinder) move(n int) {
	a.small.pos -= n
	a.large.pos -= n
	a.moved += n
}

func (a *aheadFinder) hashAll(hashed chan<- *block, end int, quit <-chan struct{}) {
	defer a.running.Done()
	defer close(hashed)
	f := &a.small
	for f.pos < end {
		select {
		case <-quit:
			return
		default:
		}
		select {
		case b := <-a.free:
			f.room(a.size)
			a.hash(b, min(a.size, end-f.pos))
			hashed <- b
		case <-quit:
			return
		}
	}
}

func (a *aheadFinder) searchAll(hashed <-chan *block, from int) {
	defer a.running.Done()
	f := &a.large
	for b := range hashed {
		f.room(a.size)
		var next atomic.Int64
		var all sync.WaitGroup
		for range a.workers {
			all.Add(1)
			go func() {
				defer all.Done()
				own := *f
				for !a.stopped.Load() {
					i := int(next.Add(1)) - 1
					if i >= parts {
						return
					}
					own.searchPart(b, i, f, from)
				}
			}()
		}
		all.Wait()
		f.pos += b.n
		f.now += uint32(b.n)
		if f.at += b.n; f.at >= f.ring {
			f.at -= f.ring
		}
		a.ready <- b
	}
}

// room makes sure that now does not overflow within a block.
func (f *finder) room(size int) {
	if f.now >= rebaseAt-min(rebaseAt, uint32(size)) {
		f.rebase()
	}
}

// hash enters the next n positions into the small tables, and divides them by their main hash.
func (a *aheadFinder) hash(b *block, n int) {
	f := &a.small
	b.start, b.n = f.pos+a.moved, n
	hashed := max(0, min(n, len(f.data)-f.pos-f.kind.Hashed()+1))
	clear(b.count[hashed:n])
	b.ends = [parts + 1]int{}
	for i := range hashed {
		h2, h3, h := f.hash(f.data[f.pos+i:])
		now := f.now + uint32(i)
		if f.hash2 != nil {
			b.back2[i], f.hash2[h2] = now-f.hash2[h2], now
		}
		if f.hash3 != nil {
			b.back3[i], f.hash3[h3] = now-f.hash3[h3], now
		}
		b.hash[i] = h
		b.ends[h>>a.shift+1]++
	}
	for i := range parts {
		b.ends[i+1] += b.ends[i]
	}
	at := b.ends
	for i := range hashed {
		k := &at[b.hash[i]>>a.shift]
		b.order[*k] = uint32(i)
		*k++
	}
	f.pos += n
	f.now += uint32(n)
}

// searchPart does part k of a block. start is the finder at the start of the block. Positions before
// from are only entered.
func (f *finder) searchPart(b *block, k int, start *finder, from int) {
	list := b.pairs[k][:0]
	order := b.order[b.ends[k]:b.ends[k+1]]
	const soon = 4
	for n, i := range order {
		if n+soon < len(order) {
			f.touchSoon(b.hash[order[n+soon]], order[n+soon], start)
		}
		f.pos, f.now, f.at = start.pos+int(i), start.now+i, start.at+int(i)
		if f.at >= f.ring {
			f.at -= f.ring
		}
		h := b.hash[i]
		q := f.main[h]
		f.main[h] = f.now
		if f.pos < from {
			f.insert(q, min(f.nice, len(f.data)-f.pos))
			b.count[i] = 0
			continue
		}
		had := len(list)
		list = f.search(list, f.now-b.back2[i], f.now-b.back3[i], q)
		b.from[i], b.count[i] = uint32(had), uint16(len(list)-had)
	}
	b.pairs[k] = list
}

// touchSoon is touch for one position, i behind start, and its hash.
func (f *finder) touchSoon(h, i uint32, start *finder) {
	back := start.now + i - f.main[h]
	if back > uint32(f.dict) {
		return
	}
	at := start.at + int(i) - int(back)
	if at < 0 {
		at += f.ring
	} else if at >= f.ring {
		at -= f.ring
	}
	if f.kind.tree() {
		at *= 2
	}
	f.touched += f.next[at] + uint32(f.data[start.pos+int(i)-int(back)])
}

// find returns the matches at a position, which must not be before that of the last call. They
// are valid until the next one.
func (a *aheadFinder) find(pos int) ([]pair, int) {
	pos += a.moved
	for a.now == nil || pos-a.now.start >= a.now.n {
		if a.now != nil {
			a.free <- a.now
		}
		a.now = <-a.ready
	}
	b := a.now
	i := pos - b.start
	n := int(b.count[i])
	if n == 0 {
		return nil, 0
	}
	from := b.from[i]
	list := b.pairs[b.hash[i]>>a.shift][from:][:n]
	return list, a.large.longest(list, pos-a.moved)
}
