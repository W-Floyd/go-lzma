// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package sdk

import (
	"github.com/W-Floyd/go-lzma/internal/coder"
)

const (
	nearDists = 128 // distances with a price of their own
	isLiteral = 1<<32 - 1
)

// cell is the cheapest known way to a position of the window.
type cell struct {
	price uint32
	len   uint32
	dist  uint32 // isLiteral, 0 to 3 for reps, or the distance less 1 and 4 more
	// extra is 0 for one item of len bytes. If not, the way ends in a literal and rep 0 of
	// len bytes, and before them is an item of extra-1 bytes, if that is not 0.
	extra uint32

	state uint8
	reps  [4]uint32
}

// normal is the parser for algo 1.
type normal struct {
	*encoder
	old    bool // before 18.06
	window int
	cells  [1 << 12]cell
	queue  []coder.Packet // the next is the last

	matchLen lengths
	repLen   lengths
	slots    [coder.LenStates][64]uint32
	near     [coder.LenStates][nearDists]uint32
	align    [16]uint32

	matches    int // coded since the prices are from
	repeated   int
	farMatches int
}

type lengths struct {
	prices [coder.PosStates][coder.MaxMatch + 1]uint32
	left   [coder.PosStates]int // for the old rules
}

// fill computes all prices.
func (n *normal) fill() {
	n.renewLengths(&n.matchLen, &n.MatchLen)
	n.renewLengths(&n.repLen, &n.RepLen)
	n.renewDistances()
	n.renewAlign()
	n.matches, n.repeated, n.farMatches = 0, 0, 0
}

func (n *normal) renewLengths(l *lengths, m *coder.LenModel) {
	for ps := range uint32(1) << n.Options.Props.PB {
		n.renew(l, m, ps)
	}
}

func (n *normal) renew(l *lengths, m *coder.LenModel, ps uint32) {
	m.LengthPrices(l.prices[ps][:], ps, n.FB)
	l.left[ps] = n.FB - 1
}

// count is told of each packet after it was coded.
func (n *normal) count(p coder.Packet, pos uint32) {
	ps := pos & (1<<n.Options.Props.PB - 1)
	l, m := &n.repLen, &n.RepLen
	switch p.Kind {
	case coder.Literal, coder.ShortRep:
		return
	case coder.Match:
		n.matches++
		if p.Dist >= nearDists {
			n.farMatches++
		}
		l, m = &n.matchLen, &n.MatchLen
	default:
		n.repeated++
	}
	if n.old {
		if l.left[ps]--; l.left[ps] == 0 {
			n.renew(l, m, ps)
		}
	}
}

func (n *normal) refresh() {
	if n.old {
		if n.matches >= 128 {
			n.renewDistances()
			n.matches = 0
		}
		if n.farMatches >= 16 {
			n.renewAlign()
			n.farMatches = 0
		}
		return
	}
	if n.matches >= 64 {
		n.renewAlign()
		n.renewDistances()
		n.renewLengths(&n.matchLen, &n.MatchLen)
		n.matches = 0
	}
	if n.repeated >= 64 {
		n.renewLengths(&n.repLen, &n.RepLen)
		n.repeated = 0
	}
}

func (n *normal) renewDistances() {
	for j := range n.slots {
		for s := range uint32(64) {
			price := coder.TreePrice(n.Slot[j][:], s, 6)
			if s >= coder.EndModel {
				price += coder.DirectPrice * (s/2 - 5)
			}
			n.slots[j][s] = price
		}
	}
	for d := range uint32(nearDists) {
		slot, low := coder.Slot(d), uint32(0)
		if slot >= coder.StartModel {
			base, below := coder.SlotBase(slot)
			low = coder.ReversePrice(n.Special[base-slot:], d-base, below)
		}
		for j := range n.near {
			n.near[j][d] = n.slots[j][slot] + low
		}
	}
}

func (n *normal) renewAlign() {
	for i := range n.align {
		n.align[i] = coder.ReversePrice(n.Align[:], uint32(i), coder.AlignBits)
	}
}

// matchPrice is that of a match behind the bits that say it is one.
func (n *normal) matchPrice(length, dist, ps uint32) uint32 {
	j := coder.LenState(length)
	price := n.matchLen.prices[ps&15][length]
	if dist < nearDists {
		return price + n.near[j][dist]
	}
	return price + n.slots[j][coder.Slot(dist)&63] + n.align[dist&15]
}

// repChoice is the price of the bits that say which rep it is, behind isRep.
func (n *normal) repChoice(i int, state uint8, ps uint32) uint32 {
	switch i {
	case 0:
		return coder.Price0(n.IsRep0[state]) + coder.Price1(n.IsRep0Long[state][ps])
	case 1:
		return coder.Price1(n.IsRep0[state]) + coder.Price0(n.IsRep1[state])
	}
	return coder.Price1(n.IsRep0[state]) + coder.Price1(n.IsRep1[state]) + coder.Price(n.IsRep2[state], uint32(i-2))
}

func (n *normal) literalAt(p int) *[0x300]uint16 {
	return n.Literal(n.Options.Props, uint32(p), n.data[p-1])
}

func (n *normal) packet() coder.Packet {
	if len(n.queue) == 0 {
		n.parse()
	}
	p := n.queue[len(n.queue)-1]
	n.queue = n.queue[:len(n.queue)-1]
	return p
}

// give queues the packet before those that are in the queue.
func (n *normal) give(p coder.Packet) { n.queue = append(n.queue, p) }

func (n *normal) parse() {
	avail := n.begin()
	p, state, reps := n.p, n.State, n.Reps
	ps := uint32(p) & (1<<n.Options.Props.PB - 1)
	if avail < 2 {
		n.give(literal)
		return
	}
	var repLens [4]int
	best := 0
	for i, d := range reps {
		if repLens[i] = n.repeats(p, d, avail); repLens[i] < 2 {
			repLens[i] = 0
		}
		if repLens[i] > repLens[best] {
			best = i
		}
	}
	if repLens[best] >= n.FB {
		n.skip(repLens[best] - 1)
		n.give(rep(best, reps[best], repLens[best]))
		return
	}
	list, longest := n.encoder.matches, n.longest
	if longest >= n.FB {
		n.skip(longest - 1)
		n.give(match(list[len(list)-1].dist, longest))
		return
	}
	cur, back := n.data[p], n.data[p-int(reps[0])-1]
	last := max(longest, repLens[best])
	if last < 2 && cur != back {
		n.give(literal)
		return
	}
	c := &n.cells
	c[0] = cell{state: state, reps: reps}
	c[1] = cell{
		price: coder.Price0(n.IsMatch[state][ps]) + coder.LiteralPrice(n.literalAt(p), state, cur, back),
		len:   1,
		dist:  isLiteral,
	}
	matchPrice := coder.Price1(n.IsMatch[state][ps])
	repPrice := matchPrice + coder.Price1(n.IsRep[state])
	if back == cur && (n.old || repLens[0] == 0) {
		price := repPrice + coder.Price0(n.IsRep0[state]) + coder.Price0(n.IsRep0Long[state][ps])
		if price < c[1].price {
			c[1] = cell{price: price, len: 1}
		}
	}
	if last < 2 {
		if c[1].dist == 0 {
			n.give(coder.Packet{Kind: coder.ShortRep, Dist: reps[0], Len: 1})
		} else {
			n.give(literal)
		}
		return
	}
	n.raise(1, last)
	for i, l := range repLens {
		if l < 2 {
			continue
		}
		base := repPrice + n.repChoice(i, state, ps)
		for ; l >= 2; l-- {
			n.offer(l, base+n.repLen.prices[ps][l], l, uint32(i), 0)
		}
	}
	base := matchPrice + coder.Price0(n.IsRep[state])
	for l, i := max(repLens[0]+1, 2), 0; l <= longest; l++ {
		for int(list[i].n) < l {
			i++
		}
		n.offer(l, base+n.matchPrice(uint32(l), list[i].dist, ps), l, list[i].dist+4, 0)
	}

	at := 1
	for ; at < last; at++ {
		if !n.old && at >= n.window-64 {
			best := at
			for i := at + 1; i <= last; i++ {
				if c[i].price <= c[best].price {
					best = i
				}
			}
			n.skip(best - at)
			at = best
			break
		}
		n.encoder.matches, n.longest = n.find()
		if n.longest >= n.FB {
			break
		}
		n.settle(at)
		last = n.extend(p, at, last)
	}
	n.walk(at)
}

// offer takes a way to a cell if it is cheaper.
func (n *normal) offer(to int, price uint32, length int, dist uint32, extra int) bool {
	c := &n.cells[to]
	if price >= c.price {
		return false
	}
	c.price, c.len, c.dist, c.extra = price, uint32(length), dist, uint32(extra)
	return true
}

// raise makes the cells behind last up to e.
func (n *normal) raise(last, e int) int {
	for last < e {
		last++
		n.cells[last] = cell{price: coder.Infinity}
	}
	return last
}

// after is what reps are after an item that is not a literal.
func after(reps [4]uint32, dist uint32) [4]uint32 {
	switch dist {
	case 0:
		return reps
	case 1:
		return [4]uint32{reps[1], reps[0], reps[2], reps[3]}
	case 2:
		return [4]uint32{reps[2], reps[0], reps[1], reps[3]}
	case 3:
		return [4]uint32{reps[3], reps[0], reps[1], reps[2]}
	}
	return [4]uint32{dist - 4, reps[0], reps[1], reps[2]}
}

// settle finds the state and reps of a cell.
func (n *normal) settle(at int) {
	c := &n.cells[at]
	from := &n.cells[at-int(c.len+c.extra)]
	switch {
	case c.extra > 0:
		c.state, c.reps = 8, from.reps
		if c.extra > 1 {
			c.reps = after(from.reps, c.dist)
		}
	case c.dist == isLiteral:
		c.state, c.reps = coder.AfterLiteral(from.state), from.reps
	case c.len == 1:
		c.state, c.reps = coder.AfterShortRep(from.state), from.reps
	case c.dist < 4:
		c.state, c.reps = coder.AfterRep(from.state), after(from.reps, c.dist)
	default:
		c.state, c.reps = coder.AfterMatch(from.state), after(from.reps, c.dist)
	}
}

// extend offers all ways on from a cell. p is the position of cell 0.
func (n *normal) extend(p, at, last int) int {
	here := &n.cells[at]
	price, state, reps := here.price, here.state, here.reps
	q := p + at
	mask := uint32(1)<<n.Options.Props.PB - 1
	ps := uint32(q) & mask
	cur, back := n.data[q], n.data[q-int(reps[0])-1]
	full := min(len(n.data)-q, n.window-1-at)

	litPrice := price + coder.Price0(n.IsMatch[state][ps])
	next := &n.cells[at+1]
	won, tried := false, true
	if !n.old && (next.price < coder.Infinity && back == cur || litPrice > next.price) {
		tried = false
	} else {
		litPrice += coder.LiteralPrice(n.literalAt(q), state, cur, back)
		won = n.offer(at+1, litPrice, 1, isLiteral, 0)
	}
	matchPrice := price + coder.Price1(n.IsMatch[state][ps])
	repPrice := matchPrice + coder.Price1(n.IsRep[state])
	short := repPrice + coder.Price0(n.IsRep0[state]) + coder.Price0(n.IsRep0Long[state][ps])
	switch {
	case back != cur:
	case n.old:
		if !(next.price < coder.Infinity && next.len >= 2 && (next.dist == 0 || next.extra > 0)) && short <= next.price {
			next.price, next.len, next.dist, next.extra = short, 1, 0, 0
			won = true
		}
	case state < 7 && repPrice < next.price && (next.len < 2 || next.dist != 0):
		if n.offer(at+1, short, 1, 0, 0) {
			won = false
		}
	}
	if full < 2 {
		return last
	}
	limit := min(full, n.FB)
	if !won && tried && back != cur && full > 2 {
		if k := n.repeats(q+1, reps[0], min(n.FB+1, full)-1); k >= 2 {
			last = n.raise(last, at+1+k)
			total := litPrice + n.rep0Price(coder.AfterLiteral(state), uint32(q+1)&mask, k)
			n.offer(at+1+k, total, k, 0, 1)
		}
	}
	start := 2
	for i, d := range reps {
		l := n.repeats(q, d, limit)
		if l < 2 {
			continue
		}
		last = n.raise(last, at+l)
		base := repPrice + n.repChoice(i, state, ps)
		for t := l; t >= 2; t-- {
			n.offer(at+t, base+n.repLen.prices[ps][t], t, uint32(i), 0)
		}
		if i == 0 {
			start = l + 1
		}
		last = n.long(q, at, last, l, full, d, uint32(i), coder.AfterRep(state), base+n.repLen.prices[ps][l])
	}
	list, longest := n.encoder.matches, n.longest
	if longest > limit {
		longest = limit
		i := 0
		for int(list[i].n) < limit {
			i++
		}
		list[i].n = uint32(limit)
		list = list[:i+1]
	}
	if longest < start {
		return last
	}
	last = n.raise(last, at+longest)
	base := matchPrice + coder.Price0(n.IsRep[state])
	i := 0
	for int(list[i].n) < start {
		i++
	}
	for t := start; t <= longest; t++ {
		d := list[i].dist
		total := base + n.matchPrice(uint32(t), d, ps)
		n.offer(at+t, total, t, d+4, 0)
		if t == int(list[i].n) {
			last = n.long(q, at, last, t, full, d, d+4, coder.AfterMatch(state), total)
			i++
		}
	}
	return last
}

// rep0Price is the price of a long rep 0 with all its bits.
func (n *normal) rep0Price(state uint8, ps uint32, length int) uint32 {
	return coder.Price1(n.IsMatch[state][ps]) + coder.Price1(n.IsRep[state]) + n.repChoice(0, state, ps) +
		n.repLen.prices[ps][length]
}

// long offers an item of l bytes, a literal, and rep 0. total and state are those behind the
// item.
func (n *normal) long(q, at, last, l, full int, dist, item uint32, state uint8, total uint32) int {
	k := n.repeats(q+l+1, dist, min(l+1+n.FB, full)-(l+1))
	if k < 2 {
		return last
	}
	mask := uint32(1)<<n.Options.Props.PB - 1
	total += coder.Price0(n.IsMatch[state][uint32(q+l)&mask]) +
		coder.MatchedPrice(n.literalAt(q+l), n.data[q+l], n.data[q+l-int(dist)-1])
	total += n.rep0Price(coder.AfterLiteral(state), uint32(q+l+1)&mask, k)
	e := at + l + 1 + k
	last = n.raise(last, e)
	n.offer(e, total, k, item, l+1)
	return last
}

// walk queues the way to a cell.
func (n *normal) walk(at int) {
	give := func(dist uint32, length int) {
		switch {
		case dist == isLiteral:
			n.give(literal)
		case dist == 0 && length == 1:
			n.give(coder.Packet{Kind: coder.ShortRep, Len: 1})
		case dist < 4:
			n.give(rep(int(dist), 0, length))
		default:
			n.give(match(dist-4, length))
		}
	}
	for at > 0 {
		c := &n.cells[at]
		if c.extra == 0 {
			give(c.dist, int(c.len))
		} else {
			give(0, int(c.len))
			n.give(literal)
			if c.extra > 1 {
				give(c.dist, int(c.extra)-1)
			}
		}
		at -= int(c.len + c.extra)
	}
}
