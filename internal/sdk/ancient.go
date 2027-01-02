// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package sdk

import (
	"hash/crc32"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

// ancient is the encoder of 4.23 to 4.32, which LZMA Utils have too.
type ancient struct {
	normal   // for the prices and cells
	finder   *ancientFinder
	oldest   bool // before 4.30
	at       int  // of the finder
	longest  int  // match at the last position that was searched
	priced   int  // where the prices of distances are from
	prefer   bool // the normal parser
	composed bool // algo 2: with more ways that go over a literal
}

func encodeAncient(dst, data []byte, o Options, marker bool, target *coder.Target) []byte {
	a := &ancient{finder: newAncientFinder(data, o), oldest: o.Release < 430, prefer: o.Normal, composed: o.More}
	defer freeTable(a.finder.main)
	a.encoder = &encoder{Options: o, finder: &finder{data: data, fb: o.FB}}
	a.t = coder.CostsOld
	a.Reset(o.Props)
	a.Out = dst
	a.Init()
	if a.prefer {
		for ps := range uint32(1) << o.Props.PB {
			a.renewAncient(&a.matchLen, &a.MatchLen, ps)
			a.renewAncient(&a.repLen, &a.RepLen, ps)
		}
		a.renewDistances()
		a.renewAlign()
	}
	if len(data) > 0 {
		a.read()
		a.item(literal)
	}
	for a.p < len(data) {
		if !a.prefer {
			a.item(a.fastAncient())
		} else {
			if len(a.queue) == 0 {
				a.parseAncient()
			}
			p := a.queue[len(a.queue)-1]
			a.queue = a.queue[:len(a.queue)-1]
			a.item(p)
		}
		if !target.Due(a.Out) {
			return nil
		}
	}
	if marker {
		a.Put(coder.Packet{Kind: coder.End, Len: coder.MinMatch}, data, a.p, uint32(a.p))
	}
	a.Flush()
	if !target.Begins(a.Out) {
		return nil
	}
	return a.Out
}

func (a *ancient) renewAncient(l *lengths, m *coder.LenModel, ps uint32) {
	most := a.FB
	if a.oldest {
		most++
	}
	a.t.Lengths(m, l.prices[ps][:], ps, min(most, coder.MaxMatch))
	l.left[ps] = most - 1
}

func (a *ancient) item(p coder.Packet) {
	at := uint32(a.p)
	a.Put(p, a.data, a.p, at)
	a.p += int(p.Len)
	if !a.prefer {
		return
	}
	ps := at & (1<<a.Options.Props.PB - 1)
	switch p.Kind {
	case coder.Literal, coder.ShortRep:
	case coder.Match:
		if p.Dist >= nearDists {
			if a.farMatches++; a.farMatches == 16 {
				a.farMatches = 0
				a.renewAlign()
			}
		}
		if a.matchLen.left[ps]--; a.matchLen.left[ps] == 0 {
			a.renewAncient(&a.matchLen, &a.MatchLen, ps)
		}
	default:
		if a.repLen.left[ps]--; a.repLen.left[ps] == 0 {
			a.renewAncient(&a.repLen, &a.RepLen, ps)
		}
	}
	if a.p-a.priced >= 512 {
		a.priced = a.p
		a.renewDistances()
	}
}

// read searches at the next position.
func (a *ancient) read() {
	f := a.finder
	avail := len(a.data) - a.at
	a.longest = f.next(a.at, true)
	if a.longest == a.FB {
		most := a.data[a.at:min(len(a.data), a.at+min(avail, coder.MaxMatch))]
		a.longest += coder.Same(a.data[a.at-int(f.dists[a.FB])-1+a.FB:], most[a.FB:])
	}
	a.at++
}

func (a *ancient) skip(n int) {
	for ; n > 0; n-- {
		a.finder.next(a.at, false)
		a.at++
	}
}

// much says that b is much farther than a.
func much(a, b uint32) bool { return a < 1<<25 && b >= 128*a }

// repeated has the lengths of the reps, and which is the longest.
func (a *ancient) repeated(avail int) (lens [4]int, best int) {
	for i, d := range a.Reps {
		if lens[i] = a.repeats(a.p, d, avail); lens[i] > lens[best] {
			best = i
		}
	}
	return lens, best
}

func (a *ancient) fastAncient() coder.Packet {
	if a.at == a.p {
		a.read()
	}
	d := &a.finder.dists
	lens, best := a.repeated(min(coder.MaxMatch, len(a.data)-a.p))
	r := lens[best]
	if r >= a.FB {
		a.skip(r - 1)
		return rep(best, a.Reps[best], r)
	}
	m := a.longest
	if m >= a.FB {
		a.skip(m - 1)
		return match(d[a.FB], m)
	}
	for m > 2 && much(d[m-1], d[m]) {
		m--
	}
	if m == 2 && d[2] >= 128 {
		m = 1
	}
	dist := uint32(0)
	if m >= 1 {
		dist = d[m]
	}
	if r >= 2 && (r+1 >= m || r+2 >= m && dist > 4096) {
		a.skip(r - 1)
		return rep(best, a.Reps[best], r)
	}
	if m < 2 {
		return literal
	}
	a.read()
	if n := a.longest; n >= 2 && (n >= m && d[m] < dist || n == m+1 && !much(dist, d[n]) || n > m+1 ||
		n+1 >= m && m >= 3 && much(d[m-1], dist)) {
		return literal
	}
	for _, back := range a.Reps {
		if l := a.repeats(a.p+1, back, min(coder.MaxMatch, len(a.data)-a.p-1)); l >= 2 && l+1 >= m {
			return literal
		}
	}
	a.skip(m - 2)
	return match(dist, m)
}

// ancientPrice is that of a match behind the bits that say it is one.
func (a *ancient) ancientPrice(length, dist, ps uint32) uint32 {
	if length == 2 && dist >= nearDists {
		return a.t.Infinity
	}
	return a.matchPrice(length, dist, ps)
}

func (a *ancient) parseAncient() {
	if a.at == a.p {
		a.read()
	}
	p, state, reps := a.p, a.State, a.Reps
	ps := uint32(p) & (1<<a.Options.Props.PB - 1)
	enough := a.FB
	if a.oldest {
		enough++
	}
	lens, best := a.repeated(min(coder.MaxMatch, len(a.data)-p))
	if lens[best] >= enough {
		a.skip(lens[best] - 1)
		a.give(rep(best, reps[best], lens[best]))
		return
	}
	d := &a.finder.dists
	if a.longest >= enough {
		dist := d[a.FB]
		a.skip(a.longest - 1)
		a.give(match(dist, a.longest))
		return
	}
	c := &a.cells
	cur, back := a.data[p], a.data[p-int(reps[0])-1]
	c[0] = cell{state: state, reps: reps}
	c[1] = cell{
		price: a.t.Zero(a.IsMatch[state][ps]) + a.t.Literal(a.literalAt(p), state, cur, back),
		len:   1,
		dist:  isLiteral,
	}
	matchPrice := a.t.One(a.IsMatch[state][ps])
	repPrice := matchPrice + a.t.One(a.IsRep[state])
	matchPrice += a.t.Zero(a.IsRep[state])
	if cur == back {
		a.offer(1, repPrice+a.t.Zero(a.IsRep0[state])+a.t.Zero(a.IsRep0Long[state][ps]), 1, 0, 0)
	}
	if a.longest < 2 {
		if c[1].dist == 0 {
			a.give(coder.Packet{Kind: coder.ShortRep, Len: 1})
		} else {
			a.give(literal)
		}
		return
	}
	m := a.longest
	if m <= lens[best] {
		m = 0
	}
	last := max(m, lens[best])
	for l := 2; l <= m; l++ {
		c[l] = cell{price: matchPrice + a.ancientPrice(uint32(l), d[l], ps), len: uint32(l), dist: d[l] + 4}
	}
	a.raise(max(m, 1), last)
	for i, l := range lens {
		base := repPrice + a.repChoice(i, state, ps)
		for k := 2; k <= l; k++ {
			a.offer(k, base+a.repLen.prices[ps][k], k, uint32(i), 0)
		}
	}
	at := 1
	for ; at < last; at++ {
		a.settle(at)
		a.read()
		if a.longest >= enough {
			break
		}
		last = a.extendAncient(p, at, last)
	}
	a.walk(at)
}

func (a *ancient) extendAncient(p, at, last int) int {
	c := &a.cells
	here := &c[at]
	price, state, reps := here.price, here.state, here.reps
	q := p + at
	mask := uint32(1)<<a.Options.Props.PB - 1
	ps := uint32(q) & mask
	cur, back := a.data[q], a.data[q-int(reps[0])-1]

	litPrice := price + a.t.Zero(a.IsMatch[state][ps]) + a.t.Literal(a.literalAt(q), state, cur, back)
	won := a.offer(at+1, litPrice, 1, isLiteral, 0)
	matchPrice := price + a.t.One(a.IsMatch[state][ps])
	repPrice := matchPrice + a.t.One(a.IsRep[state])
	matchPrice += a.t.Zero(a.IsRep[state])
	next := &c[at+1]
	if cur == back && !(next.len >= 2 && (next.dist == 0 || next.extra > 0)) {
		if short := repPrice + a.t.Zero(a.IsRep0[state]) + a.t.Zero(a.IsRep0Long[state][ps]); short <= next.price {
			next.price, next.len, next.dist, next.extra = short, 1, 0, 0
		}
	}
	full := min(len(a.data)-q, len(c)-1-at)
	if a.oldest {
		full = min(full, a.FB)
	}
	if full < 2 {
		return last
	}
	limit := min(full, a.FB)
	if limit >= 3 && !won {
		if k := a.repeats(q+1, reps[0], limit-1); k >= 2 {
			last = a.raise(last, at+1+k)
			a.offer(at+1+k, litPrice+a.rep0Price(coder.AfterLiteral(state), uint32(q+1)&mask, k), k, 0, 1)
		}
	}
	for i, d := range reps {
		l := a.repeats(q, d, limit)
		if l < 2 {
			continue
		}
		last = a.raise(last, at+l)
		base := repPrice + a.repChoice(i, state, ps)
		for k := l; k >= 2; k-- {
			a.offer(at+k, base+a.repLen.prices[ps][k], k, uint32(i), 0)
		}
		if a.composed && !a.oldest {
			last = a.long(q, at, last, l, full, d, uint32(i), coder.AfterRep(state), base+a.repLen.prices[ps][l])
		}
	}
	d := &a.finder.dists
	m := min(a.longest, limit)
	if m < 2 || m == 2 && d[2] >= nearDists {
		return last
	}
	last = a.raise(last, at+m)
	for l := m; l >= 2; l-- {
		total := matchPrice + a.ancientPrice(uint32(l), d[l], ps)
		a.offer(at+l, total, l, d[l]+4, 0)
		if a.composed && (a.oldest || l == m || d[l] != d[l+1]) {
			last = a.long(q, at, last, l, full, d[l], d[l]+4, coder.AfterMatch(state), total)
		}
	}
	return last
}

// ancientFinder gives the nearest distance for each length.
type ancientFinder struct {
	data   []byte
	dict   int
	fb     int
	cut    int
	hash   int // as in Options
	tree   bool
	direct int // bytes that are known to be equal
	bytes  int
	hash2  []uint32
	hash3  []uint32
	main   []uint32
	links  []uint32
	ring   int
	dists  [coder.MaxMatch + 2]uint32 // less 1
}

func newAncientFinder(data []byte, o Options) *ancientFinder {
	f := &ancientFinder{data: data, dict: int(o.Dict), fb: o.FB, cut: o.Cut, hash: o.Hash, tree: o.Tree, bytes: min(o.Hash, 4)}
	size := 1 << 20
	switch {
	case o.Hash == 2:
		size, f.direct = 1<<16, 2
	case o.Hash == 3 && o.Tree:
		size, f.direct = 1<<24, 3
	case o.Hash == 3:
		size = 1 << 16
	case o.Hash == BT4b:
		size = 1 << 23
	}
	f.main = newTable(size)
	if f.bytes >= 3 {
		f.hash2 = make([]uint32, 1<<10)
	}
	if f.bytes >= 4 {
		f.hash3 = make([]uint32, 1<<18)
	}
	f.ring = min(f.dict, len(data)) + 1
	n := f.ring
	if f.tree {
		n *= 2
	}
	f.links = make([]uint32, n)
	return f
}

// next enters p, and if want is set, finds matches. It returns the length of the longest.
func (f *ancientFinder) next(p int, want bool) (longest int) {
	avail := len(f.data) - p
	if avail < f.bytes {
		return 0
	}
	limit := min(f.fb, avail)
	b := f.data[p:]
	now := uint32(p) + 1
	reaches := func(q uint32) bool { return q != 0 && int(now-q) <= f.dict }
	var q2, q3 uint32
	t := crc32.IEEETable[b[0]] ^ uint32(b[1])
	h := t
	if f.bytes >= 3 {
		h2 := t & (1<<10 - 1)
		q2, f.hash2[h2] = f.hash2[h2], now
		h ^= uint32(b[2]) << 8
	}
	if f.bytes >= 4 {
		h3 := h & (1<<18 - 1)
		q3, f.hash3[h3] = f.hash3[h3], now
		h ^= crc32.IEEETable[b[3]] << 5
	}
	switch f.direct {
	case 2:
		h = uint32(b[0]) | uint32(b[1])<<8
	case 3:
		h = uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])
	}
	h &= uint32(len(f.main) - 1)
	c := f.main[h]
	f.main[h] = now
	d := &f.dists
	if want {
		if f.bytes >= 3 {
			if d[2] = 1<<32 - 1; reaches(q2) && f.data[q2-1] == b[0] {
				d[2], longest = now-q2-1, 2
			}
		}
		if f.bytes >= 4 {
			if d[3] = 1<<32 - 1; reaches(q3) && f.data[q3-1] == b[0] {
				d[3], longest = now-q3-1, 3
			}
		}
		d[f.bytes] = 1<<32 - 1
	}
	reach := func(n int) {
		if want {
			for longest < n {
				longest++
				d[longest] = now - c - 1
			}
		}
	}
	slot := func(q uint32) int { return int(q-1) % f.ring }
	switch {
	case !f.tree:
		f.links[slot(now)] = c
		if !want {
			break
		}
		for cut := f.cut; cut > 0 && reaches(c); cut-- {
			n := coder.Same(f.data[c-1:], b[:limit])
			reach(n)
			if n == limit {
				break
			}
			c = f.links[slot(c)]
		}
	case limit == f.direct:
		if reaches(c) {
			reach(limit)
		}
	default:
		smaller, greater := &f.links[2*slot(now)], &f.links[2*slot(now)+1]
		lenS, lenG := f.direct, f.direct
		for cut := f.cut; ; cut-- {
			if cut == 0 || !reaches(c) {
				*smaller, *greater = 0, 0
				break
			}
			i := 2 * slot(c)
			old := f.data[c-1:]
			n := min(lenS, lenG)
			n += coder.Same(old[n:], b[n:limit])
			reach(n)
			if n == limit {
				*smaller, *greater = f.links[i], f.links[i+1]
				break
			}
			if old[n] < b[n] {
				*smaller = c
				smaller = &f.links[i+1]
				c, lenS = *smaller, n
			} else {
				*greater = c
				greater = &f.links[i]
				c, lenG = *greater, n
			}
		}
	}
	if want {
		if f.bytes >= 4 && d[4] < d[3] {
			d[3] = d[4]
		}
		if f.bytes >= 3 && d[3] < d[2] {
			d[2] = d[3]
		}
	}
	return longest
}
