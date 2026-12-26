// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzipenc

import (
	"github.com/W-Floyd/go-lzma/internal/coder"
)

const (
	nearDists = 128 // distances with a cost of their own
	isLiteral = 1<<32 - 1
)

// node is the cheapest known way to a position of the window.
type node struct {
	cost uint32
	len  uint32
	dist uint32 // isLiteral, 0 to 3 for reps, or the distance less 1 and 4 more
	// extra is 0 for a single packet of len bytes. If not, the way ends in a literal and rep 0
	// of len bytes, and before them is a match of extra-1 bytes, if that is not 0.
	extra uint32

	state uint8
	reps  [4]uint32
}

// normal is the encoder but for -0.
type normal struct {
	*encoder
	*finder
	t      *table
	window int
	nodes  [1 << 13]node
	queue  []coder.Packet // the next is the last

	matches []pair // at p, if they are kept
	longest int

	matchLen lengths
	repLen   lengths
	slots    [coder.LenStates][64]uint32
	near     [coder.LenStates][nearDists]uint32
	align    [16]uint32

	// Until the costs are computed again:
	all        int // bytes, engine 1.16
	distances  int // matches, or bytes up to engine 1.12
	farMatches int // far ones
	refuse     uint32
}

func newNormal(e *encoder) *normal {
	n := &normal{encoder: e, finder: newFinder(e.data, e.base, e.Options), t: e.costs(), window: 1 << 12, refuse: 1 << 31}
	switch {
	case e.Engine >= 116:
		n.window = 1 << 13
	case e.Engine < 105:
		n.refuse = 256
	case e.Engine < 114:
		n.refuse = 128
	}
	for _, l := range []*lengths{&n.matchLen, &n.repLen} {
		l.most = e.Limit
		l.shared = e.Engine >= 112
	}
	if e.Engine < 116 {
		n.renewLengths(&n.matchLen, &n.MatchLen, true)
		n.renewLengths(&n.repLen, &n.RepLen, true)
	}
	if e.Engine < 114 {
		n.renewAlign()
		n.farMatches = 16
	}
	return n
}

// renewLengths computes the costs for all positions whose turn it is.
func (n *normal) renewLengths(l *lengths, m *coder.LenModel, all bool) {
	some := false
	for ps := range uint32(posStates) {
		if !all && l.left[ps] > 0 {
			continue
		}
		some = true
		l.computeLow(n.t, m, ps)
		l.left[ps] = n.Limit - 1
		if n.Engine >= 116 && n.Limit > 12 {
			l.left[ps] = 1
		}
	}
	if some && l.shared {
		l.computeHigh(n.t, m, &l.high)
	}
}

func (n *normal) renewDistances() {
	for j := range n.slots {
		for s := range uint32(64) {
			cost := n.t.tree(n.Slot[j][:], s, 6)
			if s >= coder.EndModel {
				cost += 64 * (s/2 - 5)
			}
			n.slots[j][s] = cost
		}
	}
	for d := range uint32(nearDists) {
		slot, low := coder.Slot(d), uint32(0)
		if slot >= coder.StartModel {
			base, below := coder.SlotBase(slot)
			low = n.t.reverse(n.Special[base-slot:], d-base, below)
		}
		for j := range n.near {
			n.near[j][d] = n.slots[j][slot] + low
		}
	}
}

func (n *normal) renewAlign() {
	for i := range n.align {
		n.align[i] = n.t.reverse(n.Align[:], uint32(i), coder.AlignBits)
	}
}

// refresh is before each call of the parser.
func (n *normal) refresh() {
	kept := n.pos > n.p
	if n.Engine < 114 {
		if n.distances <= 0 {
			n.distances = 512
			if n.Engine >= 111 && n.Limit <= 12 {
				n.distances = 2048
			}
			n.renewDistances()
		}
		return
	}
	if kept {
		return
	}
	many, far := 128, 16
	if n.Engine >= 116 {
		if n.all > 0 {
			return
		}
		n.all = 4093
		if n.Limit > 36 {
			n.all = 1013
		}
		many, far = 1, 1
	}
	if n.distances <= 0 {
		if n.distances = 512; n.Limit > 12 {
			n.distances = many
		}
		n.renewDistances()
	}
	if n.farMatches <= 0 {
		if n.farMatches = 16; n.Limit > 12 {
			n.farMatches = far
		}
		n.renewAlign()
	}
	if n.Engine >= 116 {
		n.renewLengths(&n.matchLen, &n.MatchLen, false)
		n.renewLengths(&n.repLen, &n.RepLen, false)
	}
}

// count is told of each packet after it was coded.
func (n *normal) count(p coder.Packet, ps uint32) {
	l, m := &n.repLen, &n.RepLen
	switch p.Kind {
	case coder.Literal, coder.ShortRep:
		return
	case coder.Match:
		if n.Engine >= 114 {
			n.distances--
		}
		if p.Dist >= nearDists {
			if n.farMatches--; n.farMatches == 0 && n.Engine < 114 {
				n.farMatches = 16
				n.renewAlign()
			}
		}
		l, m = &n.matchLen, &n.MatchLen
	}
	if l.left[ps]--; l.left[ps] == 0 && n.Engine < 116 {
		n.renewLengths(l, m, false)
	}
}

func (n *normal) run(target *coder.Target) bool {
	if n.Engine >= 102 {
		n.skip(1)
		n.put(literal)
	}
	for n.p < len(n.encoder.data) {
		if n.Engine < 105 && n.pos == n.p && n.full() {
			break
		}
		n.refresh()
		n.queue = n.queue[:0]
		n.parse()
		bytes := 0
		for _, p := range n.queue {
			bytes += int(p.Len)
		}
		n.all -= bytes
		if n.Engine < 114 {
			n.distances -= bytes
		}
		for i := len(n.queue) - 1; i >= 0; i-- {
			p := n.queue[i]
			ps := n.position() & (posStates - 1)
			n.put(p)
			n.count(p, ps)
			if n.Engine >= 105 && n.full() {
				return true
			}
		}
		if !target.Due(n.Out) {
			return false
		}
	}
	return true
}

// matchCost is that of a match behind the bits that say it is one.
func (n *normal) matchCost(length int, dist, ps uint32) uint32 {
	if length == 2 && dist >= n.refuse {
		return infinity
	}
	j := coder.LenState(uint32(length))
	cost := n.matchLen.of(length, ps)
	if dist < nearDists {
		return cost + n.near[j][dist]
	}
	return cost + n.slots[j][coder.Slot(dist)&63] + n.align[dist&15]
}

// repChoice is the cost of the bits that say which rep it is, behind isRep.
func (n *normal) repChoice(i int, state uint8, ps uint32) uint32 {
	switch i {
	case 0:
		return n.t.zero(n.IsRep0[state]) + n.t.one(n.IsRep0Long[state][ps])
	case 1:
		return n.t.one(n.IsRep0[state]) + n.t.zero(n.IsRep1[state])
	}
	return n.t.one(n.IsRep0[state]) + n.t.one(n.IsRep1[state]) + n.t.bit(n.IsRep2[state], uint32(i-2))
}

// give queues a packet before those that are in the queue.
func (n *normal) give(p coder.Packet) { n.queue = append(n.queue, p) }

func (n *normal) parse() {
	if n.pos == n.p {
		n.matches, n.longest = n.find()
	}
	p, state, reps := n.p, n.State, n.Reps
	data := n.encoder.data
	ps := n.position() & (posStates - 1)
	most := min(coder.MaxMatch, len(data)-p)
	var repLens [4]int
	best := 0
	for i, d := range reps {
		if repLens[i] = n.repeats(p, d, most); repLens[i] > repLens[best] {
			best = i
		}
	}
	if repLens[best] >= n.Limit {
		n.skip(repLens[best] - 1)
		n.give(rep(best, reps[best], repLens[best]))
		return
	}
	list, longest := n.matches, n.longest
	if longest >= n.Limit {
		n.skip(longest - 1)
		n.give(match(list[len(list)-1].dist, longest))
		return
	}
	c := &n.nodes
	c[0] = node{state: state, reps: reps}
	short, lit := n.single(p)
	c[1] = node{cost: lit, len: 1, dist: isLiteral}
	if short < lit {
		c[1] = node{cost: short, len: 1}
	}
	old := n.Engine < 114
	if longest < 2 && (old || repLens[best] < 2) {
		if c[1].dist == 0 {
			n.give(coder.Packet{Kind: coder.ShortRep, Dist: reps[0], Len: 1})
		} else {
			n.give(literal)
		}
		return
	}
	end := n.extend(1, max(longest, repLens[best]))
	matchCost := n.t.one(n.IsMatch[state][ps])
	repCost := matchCost + n.t.one(n.IsRep[state])
	matchCost += n.t.zero(n.IsRep[state])
	offerMatches := func(from int) {
		for l, i := from, 0; l <= longest; l++ {
			for list[i].n < l {
				i++
			}
			n.offer(l, matchCost+n.matchCost(l, list[i].dist, ps), l, list[i].dist+4, 0)
		}
	}
	if old && longest > repLens[best] {
		offerMatches(2)
	}
	for i, l := range repLens {
		base := repCost + n.repChoice(i, state, ps)
		for k := 2; k <= l; k++ {
			n.offer(k, base+n.repLen.of(k, ps), k, uint32(i), 0)
		}
	}
	if !old {
		offerMatches(max(repLens[0]+1, 2))
	}
	at := 1
	for ; at < end; at++ {
		n.matches, n.longest = n.find()
		if n.longest >= n.Limit {
			break
		}
		n.settle(at)
		end = n.steps(p, at, end)
	}
	n.walk(at)
}

// offer takes a way to a node if it is cheaper.
func (n *normal) offer(to int, cost uint32, length int, dist uint32, extra int) bool {
	c := &n.nodes[to]
	if cost >= c.cost {
		return false
	}
	c.cost, c.len, c.dist, c.extra = cost, uint32(length), dist, uint32(extra)
	return true
}

// extend makes the nodes behind end up to e.
func (n *normal) extend(end, e int) int {
	for end < e {
		end++
		n.nodes[end] = node{cost: infinity}
	}
	return end
}

// after is what reps are after a packet that is not a literal.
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

// settle finds the state and reps of a node.
func (n *normal) settle(at int) {
	c := &n.nodes[at]
	from := &n.nodes[at-int(c.len+c.extra)]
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

// steps offers all ways on from a node. p is the position of node 0.
func (n *normal) steps(p, at, end int) int {
	here := &n.nodes[at]
	cost, state, reps := here.cost, here.state, here.reps
	q := p + at
	data := n.encoder.data
	pos := uint32(q - n.encoder.base)
	ps := pos & (posStates - 1)
	cur, back := data[q], data[q-int(reps[0])-1]
	old := n.Engine < 114

	litCost := cost + n.t.zero(n.IsMatch[state][ps]) + n.t.literal(n.literalAt(q), state, cur, back)
	next := &n.nodes[at+1]
	won := n.offer(at+1, litCost, 1, isLiteral, 0)
	matchCost := cost + n.t.one(n.IsMatch[state][ps])
	repCost := matchCost + n.t.one(n.IsRep[state])
	matchCost += n.t.zero(n.IsRep[state])
	if cur == back && next.extra == 0 && next.dist != 0 {
		short := repCost + n.t.zero(n.IsRep0[state]) + n.t.zero(n.IsRep0Long[state][ps])
		if short < next.cost || short == next.cost && !old {
			next.cost, next.len, next.dist = short, 1, 0
		}
	}
	full := min(len(data)-q, n.window-1-at)
	limit := min(full, n.Limit)
	if old {
		limit = min(limit, len(data)-q-1)
	}
	if limit < 2 {
		return end
	}
	if !old && cur != back && !won {
		if l := n.repeats(q+1, reps[0], min(n.Limit+1, full)-1); l >= 2 {
			end = n.extend(end, at+1+l)
			n.offer(at+1+l, litCost+n.rep0Cost(coder.AfterLiteral(state), pos+1, l), l, 0, 1)
		}
	}
	first := 2
	for i, d := range reps {
		l := n.repeats(q, d, limit)
		if l < 2 {
			continue
		}
		end = n.extend(end, at+l)
		base := repCost + n.repChoice(i, state, ps)
		for k := 2; k <= l; k++ {
			n.offer(at+k, base+n.repLen.of(k, ps), k, uint32(i), 0)
		}
		if old {
			continue
		}
		if i == 0 {
			first = l + 1
		}
		end = n.long(q, at, end, l, full, d, uint32(i), coder.AfterRep(state), base+n.repLen.of(l, ps))
	}
	list, longest := n.matches, n.longest
	if longest < first || longest > limit || longest == 2 && list[len(list)-1].dist >= n.refuse {
		return end
	}
	end = n.extend(end, at+longest)
	i := 0
	for l := first; l <= longest; l++ {
		for list[i].n < l {
			i++
		}
		d := list[i].dist
		total := matchCost + n.matchCost(l, d, ps)
		n.offer(at+l, total, l, d+4, 0)
		if !old && l == list[i].n {
			end = n.long(q, at, end, l, full, d, d+4, coder.AfterMatch(state), total)
		}
	}
	return end
}

// rep0Cost is that of a long rep 0 with all its bits.
func (n *normal) rep0Cost(state uint8, pos uint32, length int) uint32 {
	ps := pos & (posStates - 1)
	return n.t.one(n.IsMatch[state][ps]) + n.t.one(n.IsRep[state]) + n.repChoice(0, state, ps) + n.repLen.of(length, ps)
}

// long offers a match of l bytes, a literal, and rep 0. total and state are those behind the
// match.
func (n *normal) long(q, at, end, l, full int, dist, item uint32, state uint8, total uint32) int {
	k := n.repeats(q+l+1, dist, min(n.Limit+l+1, full)-(l+1))
	if k < 2 {
		return end
	}
	data := n.encoder.data
	pos := uint32(q + l - n.encoder.base)
	total += n.t.zero(n.IsMatch[state][pos&(posStates-1)]) + n.t.matched(n.literalAt(q+l), data[q+l], data[q+l-int(dist)-1])
	total += n.rep0Cost(coder.AfterLiteral(state), pos+1, k)
	end = n.extend(end, at+l+1+k)
	n.offer(at+l+1+k, total, k, item, l+1)
	return end
}

// walk queues the way to a node.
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
		c := &n.nodes[at]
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
