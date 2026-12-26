// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/parallel"
	"github.com/W-Floyd/go-lzma/lzma"
)

// Search finds how a file was made, by trying all that differ. The zero value tries the
// options that the levels have.
type Search struct {
	// Thorough is for all match lengths (-m).
	Thorough bool
	// Workers is how many are tried at a time. If it is less than 1, it is chosen.
	Workers int
	// Limit is the most bytes that the file may expand to. 0 is no limit.
	Limit int64
}

// foundMember is one in a file.
type foundMember struct {
	header       header
	size, packed int64
}

// Find returns all programs that make the file again, and what it holds. The best guess is the
// first. The error is lzma.ErrNotFound if there is none, or if something is behind the last
// member.
func (s Search) Find(ctx context.Context, file []byte) ([]Program, []byte, error) {
	members, plain, err := parse(file, s.Limit)
	if err != nil {
		return nil, nil, err
	}
	// Those with the same plan give the same file.
	var plans []string
	groups := map[string][]Program{}
	for _, p := range s.candidates(members) {
		if plan, ok := p.plan(members, int64(len(plain))); ok {
			if groups[plan] == nil {
				plans = append(plans, plan)
			}
			groups[plan] = append(groups[plan], p)
		}
	}
	good := make([]bool, len(plans))
	workers := s.Workers
	if workers < 1 {
		workers = min(parallel.Workers(0), 8)
	}
	parallel.Each(ctx, workers, len(plans), func(i int) bool {
		target := &coder.Target{Ctx: ctx, Want: file}
		out := groups[plans[i]][0].compress(nil, plain, target)
		good[i] = out != nil && bytes.Equal(out, file)
		return true
	})
	if err := ctx.Err(); err != nil {
		return nil, plain, err
	}
	var all []Program
	for i, plan := range plans {
		if good[i] {
			all = append(all, groups[plan]...)
		}
	}
	if len(all) == 0 {
		return nil, plain, lzma.ErrNotFound
	}
	return all, plain, nil
}

func parse(file []byte, limit int64) (members []foundMember, plain []byte, err error) {
	if limit <= 0 {
		limit = 1 << 62
	}
	r := NewReader(bytes.NewReader(file))
	var h header
	r.seen = &observer{
		header: func(got header) { h = got },
		end: func(size, member uint64) {
			members = append(members, foundMember{h, int64(size), int64(member) + int64(h.trailerSize())})
		},
	}
	b := make([]byte, 1<<16)
	for err == nil {
		var n int
		n, err = r.Read(b)
		if int64(len(plain)+n) > limit {
			return nil, nil, lzma.ErrTooLarge
		}
		plain = append(plain, b[:n]...)
	}
	if err != io.EOF {
		return nil, nil, err
	}
	return members, plain, nil
}

// plan says all that the output depends on but for the data, if it can be the file at all.
func (p Program) plan(members []foundMember, all int64) (string, bool) {
	if p.check() != nil || len(members) == 0 {
		return "", false
	}
	if p.Tool == Plzip {
		size, _ := p.dataSize()
		for i, m := range members {
			if m.size > size || m.size < size && i < len(members)-1 {
				return "", false
			}
		}
	} else if len(members) > 1 && p.MemberSize == 0 && p.VolumeSize == 0 {
		return "", false
	}
	var plan []byte
	rest := all
	var last member
	for i, m := range members {
		var q member
		if p.Tool == Plzip {
			_, r := p.dataSize()
			q = r.member(m.size, m.size)
		} else {
			q = p.member(all, rest)
		}
		if q.header != m.header {
			return "", false
		}
		if i == 0 || q != last {
			plan = fmt.Append(plan, i, q)
		}
		last = q
		rest -= m.size
	}
	return string(fmt.Append(plan, p.MemberSize, p.VolumeSize)), true
}

// candidates are those to try, the most likely first.
func (s Search) candidates(members []foundMember) (all []Program) {
	if len(members) == 0 {
		return nil
	}
	dict, _ := dictSize(members[0].header.dict)
	tools := []Tool{Lzip, Clzip, Minilzip, Plzip}
	limits := []int64{0}
	if len(members) > 1 {
		tools = []Tool{Plzip, Lzip, Clzip, Minilzip}
		limits = near(members[0].packed)
	}
	add := func(p Program) {
		if len(members) == 1 {
			all = append(all, p)
			return
		}
		if p.Tool == Plzip {
			all = append(all, p)
			p.DataSize = members[0].size
			all = append(all, p)
			return
		}
		for _, n := range limits {
			q := p
			q.MemberSize = n
			all = append(all, q)
			q.MemberSize, q.VolumeSize = 0, n
			all = append(all, q)
		}
	}
	for _, own := range []bool{false, true} {
		for _, t := range tools {
			releases := t.Releases()
			for i := range releases {
				r := releases[len(releases)-1-i]
				for level := range 10 {
					p := New(t, r, (6+level)%10)
					if !own {
						add(p)
						continue
					}
					if p.DictSize != dict && !p.Fast {
						p.DictSize = dict
						add(p)
					}
				}
				if own && s.Thorough {
					for n := 5; n <= coder.MaxMatch; n++ {
						add(Program{Tool: t, Release: r, DictSize: dict, MatchLength: n})
					}
				}
			}
		}
	}
	return all
}

// near are round numbers that can be the limit for a member of n bytes.
func near(n int64) (all []int64) {
	const most = 1 << 13 // more than what is left free
	seen := map[int64]bool{}
	for _, base := range []int64{10, 2} {
		units := []int64{1}
		for u := base; u <= n+most; u *= base {
			units = append(units, u)
		}
		for i := len(units) - 1; i >= 0 && units[i] >= 1000; i-- {
			if m := (n + units[i] - 1) / units[i] * units[i]; m <= n+most && !seen[m] {
				seen[m] = true
				all = append(all, m)
			}
		}
	}
	return all
}
