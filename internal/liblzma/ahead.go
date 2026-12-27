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
)

// blockSize is how many positions are searched before all goroutines wait for each other. Less
// data are searched without them.
var blockSize = 1 << 16

// ahead finds what a finder does for all of the data, with several goroutines and before the
// parser asks for it. That is possible as what is found does not depend on the parser: to skip
// changes a finder just like to search.
type aheadFinder struct {
	small finder // with only the small tables
	large finder // with only the main table and next
	shift int    // of a main hash, for its part

	free, hashed, ready chan *block
	quit                chan struct{}
	stopped             atomic.Bool
	running             sync.WaitGroup

	now *block // that the parser reads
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

func newAhead(data []byte, o Options) *aheadFinder {
	size := blockSize
	// In next, a block must not overwrite what its first position can reach.
	f := newFinder(data, o, min(int(o.Dict), len(data))+size)
	a := &aheadFinder{
		small:  *f,
		large:  *f,
		shift:  max(0, bits.Len32(f.mask)-bits.Len32(parts-1)),
		free:   make(chan *block, blocks),
		hashed: make(chan *block, 1),
		ready:  make(chan *block, 1),
		quit:   make(chan struct{}),
	}
	a.small.main, a.small.next = nil, nil
	a.large.hash2, a.large.hash3 = nil, nil
	for range blocks {
		all := make([]uint32, 5*size)
		cut := func() (s []uint32) { s, all = all[:size:size], all[size:]; return s }
		a.free <- &block{hash: cut(), back2: cut(), back3: cut(), order: cut(), from: cut(), count: make([]uint16, size)}
	}
	a.running.Add(2)
	go a.hashAll(size)
	go a.searchAll(size, min(o.Workers, parts))
	return a
}

// stop returns when nothing reads the data any more.
func (a *aheadFinder) stop() {
	a.stopped.Store(true)
	close(a.quit)
	a.running.Wait()
}

func (a *aheadFinder) hashAll(size int) {
	defer a.running.Done()
	defer close(a.hashed)
	f := &a.small
	for f.pos < len(f.data) {
		select {
		case b := <-a.free:
			f.room(size)
			a.hash(b, min(size, len(f.data)-f.pos))
			select {
			case a.hashed <- b:
			case <-a.quit:
				return
			}
		case <-a.quit:
			return
		}
	}
}

func (a *aheadFinder) searchAll(size, workers int) {
	defer a.running.Done()
	f := &a.large
	for b := range a.hashed {
		f.room(size)
		var next atomic.Int64
		var all sync.WaitGroup
		for range workers {
			all.Add(1)
			go func() {
				defer all.Done()
				own := *f
				for !a.stopped.Load() {
					i := int(next.Add(1)) - 1
					if i >= parts {
						return
					}
					own.searchPart(b, i, f)
				}
			}()
		}
		all.Wait()
		f.pos += b.n
		f.now += uint32(b.n)
		if f.at += b.n; f.at >= f.ring {
			f.at -= f.ring
		}
		select {
		case a.ready <- b:
		case <-a.quit:
			return
		}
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
	b.start, b.n = f.pos, n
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

// searchPart does part k of a block. start is the finder at the start of the block.
func (f *finder) searchPart(b *block, k int, start *finder) {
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
	for a.now == nil || pos >= a.now.start+a.now.n {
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
	return list, a.large.longest(list, pos)
}
