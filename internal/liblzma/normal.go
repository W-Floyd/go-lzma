// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"github.com/W-Floyd/go-lzma/internal/coder"
)

const (
	cells     = 1 << 12
	nearDists = 128 // distances with a price of their own
	isLiteral = 1<<32 - 1
)

// cell is the cheapest known way to a position of the window.
type cell struct {
	price uint32
	from  uint32
	sym   uint32 // isLiteral, 0 to 3 for reps, or the distance less 1 and 4 more

	// compound is for a literal and rep 0 behind it. from is then the cell between them.
	// before that there may be another symbol, xSym, from the cell xFrom.
	compound, long bool
	xFrom          uint32
	xSym           uint32

	state uint8
	reps  [4]uint32
}

// normal is the parser of normal mode.
type normal struct {
	*encoder
	cells [cells]cell
	queue []coder.Packet // the next is the last

	counted       int // lengths until their prices are renewed
	matchLen      lengths
	repLen        lengths
	slots         [coder.LenStates][64]uint32
	near          [coder.LenStates][nearDists]uint32
	align         [16]uint32
	matches       int // coded since the distance prices are from
	farMatches    int // the same for align
	stale, stale2 bool
}

type lengths struct {
	prices [coder.PosStates][coder.MaxMatch + 1]uint32
	left   [coder.PosStates]int
}

func (n *normal) reset() {
	for ps := range uint32(1) << n.Options.Props.PB {
		n.renew(&n.matchLen, &n.MatchLen, ps)
		n.renew(&n.repLen, &n.RepLen, ps)
	}
	n.stale, n.stale2 = true, true
	n.queue = n.queue[:0]
}

func (n *normal) renew(l *lengths, m *coder.LenModel, ps uint32) {
	m.LengthPrices(l.prices[ps][:], ps, n.Options.Nice)
	l.left[ps] = n.counted
}

// count is told of each packet before it is coded.
func (n *normal) count(p coder.Packet, pos uint32) {
	ps := pos & (1<<n.Options.Props.PB - 1)
	switch p.Kind {
	case coder.Literal, coder.ShortRep:
	case coder.Match:
		if n.matchLen.left[ps]--; n.matchLen.left[ps] == 0 {
			n.renew(&n.matchLen, &n.MatchLen, ps)
		}
		if n.matches++; n.matches >= 128 {
			n.stale = true
		}
		if coder.Slot(p.Dist) >= coder.EndModel {
			if n.farMatches++; n.farMatches >= 16 {
				n.stale2 = true
			}
		}
	default:
		if n.repLen.left[ps]--; n.repLen.left[ps] == 0 {
			n.renew(&n.repLen, &n.RepLen, ps)
		}
	}
}

func (n *normal) renewDistances() {
	if n.stale {
		n.stale, n.matches = false, 0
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
	if n.stale2 {
		n.stale2, n.farMatches = false, 0
		for i := range n.align {
			n.align[i] = coder.ReversePrice(n.Align[:], uint32(i), coder.AlignBits)
		}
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
	var prev byte
	if p > 0 {
		prev = n.data[p-1]
	}
	return n.Literal(n.Options.Props, uint32(p), prev)
}

func (n *normal) packet() coder.Packet {
	if len(n.queue) == 0 {
		n.parse()
	}
	p := n.queue[len(n.queue)-1]
	n.queue = n.queue[:len(n.queue)-1]
	return p
}

// give is for a decision without a look at more than one position.
func (n *normal) give(p coder.Packet) { n.queue = append(n.queue, p) }

func (n *normal) parse() {
	if n.pos == n.p {
		n.renewDistances()
	}
	n.search()
	p, state, reps := n.p, n.State, n.Reps
	ps := uint32(p) & (1<<n.Options.Props.PB - 1)
	avail := min(coder.MaxMatch, len(n.data)-p)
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
	if repLens[best] >= n.Options.Nice {
		n.skip(repLens[best] - 1)
		n.give(rep(best, reps[best], repLens[best]))
		return
	}
	list, longest := n.encoder.matches, n.longest
	if longest >= n.Options.Nice {
		n.skip(longest - 1)
		n.give(match(list[len(list)-1].dist, longest))
		return
	}
	cur := n.data[p]
	var back byte
	hasBack := int(reps[0]) < p
	if hasBack {
		back = n.data[p-int(reps[0])-1]
	}
	if longest < 2 && cur != back && repLens[best] < 2 {
		n.give(literal)
		return
	}
	c := &n.cells
	c[0].state, c[0].reps = state, reps
	c[1] = cell{
		price: coder.Price0(n.IsMatch[state][ps]) + coder.LiteralPrice(n.literalAt(p), state, cur, back),
		sym:   isLiteral,
	}
	matchPrice := coder.Price1(n.IsMatch[state][ps])
	repPrice := matchPrice + coder.Price1(n.IsRep[state])
	if back == cur && hasBack {
		price := repPrice + coder.Price0(n.IsRep0[state]) + coder.Price0(n.IsRep0Long[state][ps])
		if price < c[1].price {
			c[1] = cell{price: price}
		}
	}
	end := max(longest, repLens[best])
	if end < 2 {
		if c[1].sym == 0 {
			n.give(coder.Packet{Kind: coder.ShortRep, Dist: reps[0], Len: 1})
		} else {
			n.give(literal)
		}
		return
	}
	for i := 2; i <= end; i++ {
		c[i].price = coder.Infinity
	}
	for i, l := range repLens {
		if l < 2 {
			continue
		}
		base := repPrice + n.repChoice(i, state, ps)
		for ; l >= 2; l-- {
			if price := base + n.repLen.prices[ps][l]; price < c[l].price {
				c[l] = cell{price: price, sym: uint32(i)}
			}
		}
	}
	base := matchPrice + coder.Price0(n.IsRep[state])
	for l, i := max(repLens[0]+1, 2), 0; l <= longest; l++ {
		for int(list[i].n) < l {
			i++
		}
		if price := base + n.matchPrice(uint32(l), list[i].dist, ps); price < c[l].price {
			c[l] = cell{price: price, sym: list[i].dist + 4}
		}
	}

	at := 1
	for ; at < end; at++ {
		n.encoder.matches, n.longest = n.find()
		if n.longest >= n.Options.Nice {
			break
		}
		n.settle(at)
		end = n.extend(p, at, end)
	}
	n.walk(at)
}

// after is what reps are after a symbol that is not a literal.
func after(reps [4]uint32, sym uint32) [4]uint32 {
	switch sym {
	case 0:
		return reps
	case 1:
		return [4]uint32{reps[1], reps[0], reps[2], reps[3]}
	case 2:
		return [4]uint32{reps[2], reps[0], reps[1], reps[3]}
	case 3:
		return [4]uint32{reps[3], reps[0], reps[1], reps[2]}
	}
	return [4]uint32{sym - 4, reps[0], reps[1], reps[2]}
}

func afterLong(state uint8, sym uint32) uint8 {
	if sym < 4 {
		return coder.AfterRep(state)
	}
	return coder.AfterMatch(state)
}

// settle finds the state and reps of a cell.
func (n *normal) settle(at int) {
	c := &n.cells[at]
	if c.compound {
		from := &n.cells[(c.from-1)%cells]
		c.state, c.reps = from.state, from.reps
		if c.long {
			from = &n.cells[c.xFrom%cells]
			c.state, c.reps = afterLong(from.state, c.xSym), after(from.reps, c.xSym)
		}
		c.state = coder.AfterRep(coder.AfterLiteral(c.state))
		return
	}
	from := &n.cells[c.from%cells]
	switch {
	case c.sym == isLiteral:
		c.state, c.reps = coder.AfterLiteral(from.state), from.reps
	case c.sym == 0 && int(c.from) == at-1:
		c.state, c.reps = coder.AfterShortRep(from.state), from.reps
	default:
		c.state, c.reps = afterLong(from.state, c.sym), after(from.reps, c.sym)
	}
}

// raise makes cells up to e.
func (n *normal) raise(end, e int) int {
	for end < e {
		end++
		n.cells[end].price = coder.Infinity
	}
	return end
}

// extend tries all ways on from a cell. p is the position of cell 0.
func (n *normal) extend(p, at, end int) int {
	c := &n.cells
	here := &c[at]
	price, state, reps := here.price, here.state, here.reps
	q := p + at
	mask := uint32(1)<<n.Options.Props.PB - 1
	ps := uint32(q) & mask
	nice := n.Options.Nice
	cur := n.data[q]
	back := n.data[q-int(reps[0])-1]
	full := min(len(n.data)-q, cells-1-at)
	limit := min(full, nice)

	litPrice := price + coder.Price0(n.IsMatch[state][ps]) + coder.LiteralPrice(n.literalAt(q), state, cur, back)
	next := &c[at+1]
	taken := false
	if litPrice < next.price {
		*next = cell{price: litPrice, from: uint32(at), sym: isLiteral}
		taken = true
	}
	matchPrice := price + coder.Price1(n.IsMatch[state][ps])
	repPrice := matchPrice + coder.Price1(n.IsRep[state])
	if back == cur && !(int(next.from) < at && next.sym == 0) {
		short := repPrice + coder.Price0(n.IsRep0[state]) + coder.Price0(n.IsRep0Long[state][ps])
		if short <= next.price {
			*next = cell{price: short, from: uint32(at)}
			taken = true
		}
	}
	if full < 2 {
		return end
	}
	if !taken && back != cur {
		t := n.repeats(q+1, reps[0], min(full, nice+1)-1)
		if t >= 2 {
			s2 := coder.AfterLiteral(state)
			ps2 := uint32(q+1) & mask
			total := litPrice + n.rep0Price(s2, ps2, t)
			e := at + 1 + t
			end = n.raise(end, e)
			if total < c[e].price {
				c[e] = cell{price: total, from: uint32(at + 1), compound: true}
			}
		}
	}
	start := 2
	for i, d := range reps {
		l := n.repeats(q, d, limit)
		if l < 2 {
			continue
		}
		end = n.raise(end, at+l)
		base := repPrice + n.repChoice(i, state, ps)
		for t := l; t >= 2; t-- {
			total := base + n.repLen.prices[ps][t]
			if to := &c[at+t]; total < to.price {
				*to = cell{price: total, from: uint32(at), sym: uint32(i)}
			}
		}
		if i == 0 {
			start = l + 1
		}
		end = n.long(q, at, end, l, full, d, uint32(i), coder.AfterRep(state), base+n.repLen.prices[ps][l])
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
		return end
	}
	end = n.raise(end, at+longest)
	base := matchPrice + coder.Price0(n.IsRep[state])
	i := 0
	for int(list[i].n) < start {
		i++
	}
	for t := start; t <= longest; t++ {
		d := list[i].dist
		total := base + n.matchPrice(uint32(t), d, ps)
		if to := &c[at+t]; total < to.price {
			*to = cell{price: total, from: uint32(at), sym: d + 4}
		}
		if t == int(list[i].n) {
			end = n.long(q, at, end, t, full, d, d+4, coder.AfterMatch(state), total)
			i++
		}
	}
	return end
}

// rep0Price is the price of a long rep 0 with all its bits.
func (n *normal) rep0Price(state uint8, ps uint32, length int) uint32 {
	return coder.Price1(n.IsMatch[state][ps]) + coder.Price1(n.IsRep[state]) + n.repChoice(0, state, ps) +
		n.repLen.prices[ps][length]
}

// long tries a symbol of length l, a literal, and rep 0. total and state are those behind
// the symbol.
func (n *normal) long(q, at, end, l, full int, dist, sym uint32, state uint8, total uint32) int {
	u := n.repeats(q+l+1, dist, min(full, l+1+n.Options.Nice)-(l+1))
	if u < 2 {
		return end
	}
	mask := uint32(1)<<n.Options.Props.PB - 1
	total += coder.Price0(n.IsMatch[state][uint32(q+l)&mask]) +
		coder.MatchedPrice(n.literalAt(q+l), n.data[q+l], n.data[q+l-int(dist)-1])
	state = coder.AfterLiteral(state)
	total += n.rep0Price(state, uint32(q+l+1)&mask, u)
	e := at + l + 1 + u
	end = n.raise(end, e)
	if to := &n.cells[e]; total < to.price {
		*to = cell{price: total, from: uint32(at + l + 1), compound: true, long: true, xFrom: uint32(at), xSym: sym}
	}
	return end
}

// walk queues the way to a cell.
func (n *normal) walk(at int) {
	n.queue = n.queue[:0]
	give := func(sym uint32, from, to int) {
		switch length := to - from; {
		case sym == isLiteral:
			n.give(literal)
		case sym == 0 && length == 1:
			n.give(coder.Packet{Kind: coder.ShortRep, Len: 1})
		case sym < 4:
			n.give(rep(int(sym), 0, length))
		default:
			n.give(match(sym-4, length))
		}
	}
	for at > 0 {
		c := &n.cells[at]
		from := int(c.from)
		give(c.sym, from, at)
		if c.compound {
			from--
			n.give(literal)
			if c.long {
				give(c.xSym, int(c.xFrom), from)
				from = int(c.xFrom)
			}
		}
		at = from
	}
}
