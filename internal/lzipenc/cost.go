// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzipenc

import (
	"github.com/W-Floyd/go-lzma/internal/coder"
)

const posStates = 4

// lengths has the costs of the lengths of one coder. The last row is for high lengths, if
// they are shared.
type lengths struct {
	cost   [posStates][coder.MaxMatch + 1]uint32
	high   [coder.MaxMatch + 1]uint32
	left   [posStates]int // codings until they are computed again
	shared bool
	most   int // the length limit
}

const firstHigh = 18

func (l *lengths) of(n int, ps uint32) uint32 {
	if l.shared && n >= firstHigh {
		return l.high[n]
	}
	return l.cost[ps&(posStates-1)][n]
}

func (l *lengths) computeLow(t *coder.Costs, m *coder.LenModel, ps uint32) {
	low, mid := t.Zero(m.Choice[0]), t.One(m.Choice[0])+t.Zero(m.Choice[1])
	for n := 2; n <= min(l.most, firstHigh-1); n++ {
		if n < 10 {
			l.cost[ps][n] = low + t.Tree(m.Low[ps][:], uint32(n-2), 3)
		} else {
			l.cost[ps][n] = mid + t.Tree(m.Mid[ps][:], uint32(n-10), 3)
		}
	}
	if !l.shared {
		l.computeHigh(t, m, &l.cost[ps])
	}
}

func (l *lengths) computeHigh(t *coder.Costs, m *coder.LenModel, into *[coder.MaxMatch + 1]uint32) {
	high := t.One(m.Choice[0]) + t.One(m.Choice[1])
	for n := firstHigh; n <= l.most; n++ {
		into[n] = high + t.Tree(m.High[:], uint32(n-firstHigh), 8)
	}
}
