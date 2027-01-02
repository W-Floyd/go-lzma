// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzip

import (
	"context"
	"fmt"
	"hash/crc32"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/lzipenc"
	"github.com/W-Floyd/go-lzma/internal/parallel"
	"github.com/W-Floyd/go-lzma/lzma"
)

// ErrOptions means that the original refuses the options.
var ErrOptions = lzma.ErrOptions

// Tool is one of the programs that write .lz files.
type Tool uint8

const (
	Lzip Tool = iota
	Clzip
	Minilzip // also for lzlib, whose releases have the same numbers
	Plzip    // with the lzlib that was current at its release
)

func (t Tool) String() string {
	if t > Plzip {
		return "?"
	}
	return [...]string{"lzip", "clzip", "minilzip", "plzip"}[t]
}

// Release is that of a tool, 100 times the first number and the second: 126 is 1.26, and 5 is
// 0.5. 0 is the latest that is known.
type Release int

func (r Release) String() string { return fmt.Sprintf("%d.%d", r/100, r%100) }

// ParseRelease is the reverse of String.
func ParseRelease(s string) (Release, error) {
	var a, b int
	// Something behind it makes n more than 2.
	var rest string
	if n, _ := fmt.Sscanf(s, "%d.%d%s", &a, &b, &rest); n != 2 || a < 0 || b < 0 || b > 99 {
		return 0, fmt.Errorf("lzip: %q is not a release", s)
	}
	return Release(a*100 + b), nil
}

// Latest is the last release of a tool that is known.
func (t Tool) Latest() Release { return [...]Release{126, 116, 116, 113}[t] }

func (t Tool) release(r Release) Release {
	if r == 0 {
		return t.Latest()
	}
	return r
}

// Releases are all of a tool that are known, oldest first.
func (t Tool) Releases() (all []Release) {
	add := func(from, to Release) {
		for r := from; r <= to; r++ {
			all = append(all, r)
		}
	}
	switch t {
	case Lzip:
		add(1, 5)
		add(100, 105)
		add(107, 126)
	case Clzip:
		add(100, 116)
	case Minilzip:
		add(1, 9)
		add(100, 116)
	case Plzip:
		add(1, 9)
		add(100, 113)
	}
	return all
}

// lzlib is the library's release that a release of plzip has, or r for the others.
func (t Tool) lzlib(r Release) Release {
	if t != Plzip {
		return r
	}
	switch {
	case r < 2:
		return 7
	case r < 5:
		return 8
	case r < 7:
		return 9
	case r < 8:
		return 100
	case r < 9:
		return 102
	case r < 100:
		return 103
	case r < 101:
		return 104
	case r < 102:
		return 105
	case r < 104:
		return 106
	case r < 106:
		return 107
	case r < 107:
		return 109
	case r < 108:
		return 109
	}
	return 110
}

// engine is that of lzip which a release has, for Options of lzipenc.
func (t Tool) engine(r Release) int {
	lib := t.lzlib(r)
	if t == Lzip {
		switch {
		case r == 3:
			return 3
		case r < 102:
			return 1
		case r < 105:
			return int(r)
		case r < 108:
			return 105
		case r < 111:
			return 108
		case r < 112:
			return 111
		case r < 114:
			return 112
		case r < 116:
			return 114
		}
		return 116
	}
	switch {
	case lib < 6:
		return 105
	case lib < 101:
		return 108
	case lib < 102:
		return 111
	case lib < 104:
		return 112
	case lib < 106:
		return 114
	}
	return 116
}

func (t Tool) hasFast(r Release) bool {
	switch t {
	case Lzip:
		return r >= 111
	case Plzip:
		return r >= 104
	}
	return r >= 107
}

// Program is one of the tools with its options. New has those of a level.
type Program struct {
	Tool    Tool
	Release Release
	// DictSize is -s, and MatchLength -m.
	DictSize    uint32
	MatchLength int
	// Fast is for -0 of releases that have another encoder for it. The numbers above are then
	// 65536 and 16.
	Fast bool
	// MemberSize is -b, and VolumeSize -S, from lzip 1.4 on. The volumes follow each other in
	// what Compress returns. 0 is no limit.
	MemberSize, VolumeSize int64
	// DataSize is -B of plzip from 0.3 on. 0 lets it choose.
	DataSize int64
}

// New is a tool of a release with nothing but a level from 0 to 9, which is 6 by default.
// Before lzip 1.10, and its contemporaries, 0 is as 1.
func New(tool Tool, release Release, level int) Program {
	p := Program{Tool: tool, Release: release}
	r := tool.release(release)
	level = min(max(level, 0), 9)
	const mb = 1 << 20
	mid := tool == Clzip && r >= 101 && r <= 106 || tool == Minilzip && r >= 101 && r <= 106 || tool == Plzip && r >= 7 && r <= 103
	late := mid || tool == Lzip && r >= 111 || tool == Clzip && r >= 107 || tool == Minilzip && r >= 107 || tool == Plzip && r >= 104
	ten := tool == Lzip && r == 110 || tool == Clzip && r == 100 || tool == Minilzip && r == 100 || tool == Plzip && r == 6
	first := tool == Lzip && r <= 105 || tool == Minilzip && r <= 3
	if level == 0 && !late && !ten {
		level = 1
	}
	switch {
	case late:
		p.MatchLength = [...]int{16, 5, 6, 8, 12, 20, 36, 68, 132, 273}[level]
		if mid && level == 0 {
			p.MatchLength = 5
		}
	case tool == Lzip && r <= 104:
		p.MatchLength = [...]int{0, 10, 12, 16, 32, 64, 64, 64, 128, 273}[level]
		switch {
		case r == 1 && level == 1:
			p.MatchLength = 8
		case r < 5 && level == 9:
			p.MatchLength = 252
		}
	default:
		p.MatchLength = [...]int{5, 10, 12, 17, 26, 44, 80, 108, 163, 273}[level]
	}
	switch {
	case first:
		p.DictSize = [...]uint32{0, 4 * mb, 4 * mb, 4 * mb, 4 * mb, 4 * mb, 8 * mb, 16 * mb, 16 * mb, 32 * mb}[level]
	case !late && !ten:
		p.DictSize = [...]uint32{0, mb, mb, mb, 2 * mb, 4 * mb, 8 * mb, 16 * mb, 16 * mb, 32 * mb}[level]
	default:
		p.DictSize = [...]uint32{1 << 16, mb, 3 * mb / 2, 2 * mb, 3 * mb, 4 * mb, 8 * mb, 16 * mb, 24 * mb, 32 * mb}[level]
		if mid && level == 0 {
			p.DictSize = mb
		}
	}
	p.Fast = level == 0 && tool.hasFast(r)
	return p
}

// String says it like "lzip 1.26 -9", with what differs from a level.
func (p Program) String() string {
	best := ""
	for level := 9; level >= 0; level-- {
		q := New(p.Tool, p.Release, level)
		s := fmt.Sprintf("%v %v -%d", p.Tool, p.Tool.release(p.Release), level)
		if q.Fast != p.Fast {
			continue
		}
		if q.DictSize != p.DictSize {
			s += fmt.Sprintf(" -s %d", p.DictSize)
		}
		if q.MatchLength != p.MatchLength {
			s += fmt.Sprintf(" -m %d", p.MatchLength)
		}
		if best == "" || len(s) < len(best) {
			best = s
		}
	}
	for _, o := range []struct {
		name string
		n    int64
	}{{"-b", p.MemberSize}, {"-S", p.VolumeSize}, {"-B", p.DataSize}} {
		if o.n != 0 {
			best += fmt.Sprintf(" %s %d", o.name, o.n)
		}
	}
	return best
}

// member is what the encoder of a member depends on.
type member struct {
	o      lzipenc.Options
	header header
}

func (p Program) check() error {
	r := p.Tool.release(p.Release)
	split := p.MemberSize != 0 || p.VolumeSize != 0
	switch {
	case p.Tool > Plzip, r < 1,
		p.DictSize < minDict || p.DictSize > maxDict,
		p.MatchLength < 5 || p.MatchLength > coder.MaxMatch,
		p.Fast && !p.Tool.hasFast(r),
		split && (p.Tool == Plzip || p.Tool == Lzip && r < 104),
		p.MemberSize != 0 && p.MemberSize < 100000 || p.VolumeSize != 0 && p.VolumeSize < 100000,
		p.DataSize != 0 && (p.Tool != Plzip || r < 3 || p.DataSize < 8192 || p.DataSize > 1<<30):
		return ErrOptions
	}
	return nil
}

// member has the settings for one of which rest bytes are left. all is the size of the input.
func (p Program) member(all, rest int64) member {
	r := p.Tool.release(p.Release)
	engine := p.Tool.engine(r)
	version := byte(1)
	if p.Tool == Lzip && r < 104 {
		version = 0
	}
	code := dictByte(p.DictSize)
	if engine < 105 && code>>5 != 0 {
		code &= 0x1f
	}
	dict, _ := dictSize(code)
	limits := true // by the size of the input
	n := all
	switch p.Tool {
	case Lzip:
		if r >= 120 {
			n = rest
		}
	case Clzip:
		if r >= 110 {
			n = rest
		}
	case Minilzip:
		if r >= 110 {
			n = rest
		}
		limits = r >= 107
	case Plzip:
		limits = r >= 3
	}
	if engine == 104 {
		if m := min(orMax(p.MemberSize), orMax(p.VolumeSize)); m < maxDict {
			for code > 12 && int64(1)<<(code-1) >= m {
				code--
			}
		}
	}
	switch {
	case engine == 103 || engine == 104:
		for code > 12 && int64(1)<<(code-1) >= n {
			code--
		}
		dict = 1 << code
	case engine >= 105 && limits && n < int64(dict):
		dict = uint32(max(minDict, n))
		code = dictByte(dict)
	}
	return member{
		o:      lzipenc.Options{Engine: engine, Dict: dict, Limit: p.MatchLength, Fast: p.Fast},
		header: header{version: version, dict: code},
	}
}

func orMax(n int64) int64 {
	if n == 0 {
		return 1 << 62
	}
	return n
}

// Compress appends to dst the .lz file that the program makes of a file src.
func (p Program) Compress(ctx context.Context, dst, src []byte) ([]byte, error) {
	if err := p.check(); err != nil {
		return dst, err
	}
	if err := ctx.Err(); err != nil {
		return dst, err
	}
	if out := p.compress(dst, src, coder.Until(ctx)); out != nil {
		return out, nil
	}
	return dst, ctx.Err()
}

// dataSize is how much plzip gives to a member, and the program with the dictionary for it.
func (p Program) dataSize() (int64, Program) {
	size := p.DataSize
	if size == 0 {
		size = max(2*int64(p.DictSize), 1<<17)
		if p.Fast {
			size = 1 << 20
		}
	} else if size < int64(p.DictSize) && !p.Fast {
		p.DictSize = uint32(size)
	}
	return size, p
}

// compress returns nil if the file is not what target wants.
func (p Program) compress(dst, src []byte, target *coder.Target) []byte {
	if p.Tool == Plzip {
		size, p := p.dataSize()
		if target.Any {
			return p.members(target.Ctx, dst, src, size)
		}
		for first := true; first || len(src) > 0; first = false {
			n := min(size, int64(len(src)))
			if dst, _ = p.member(n, n).append(dst, src[:n], target); dst == nil {
				return nil
			}
			src = src[n:]
		}
		return dst
	}
	all := int64(len(src))
	reserve := int64(4096)
	old := p.Tool.engine(p.Tool.release(p.Release)) == 104
	if old {
		reserve = 512
	}
	volume := int64(0) // so much of it is full
	for {
		m := p.member(all, int64(len(src)))
		if p.MemberSize != 0 || p.VolumeSize != 0 {
			left := orMax(p.VolumeSize) - volume
			if old {
				left -= 512
			}
			m.o.Most = min(orMax(p.MemberSize), left)
		}
		at := len(dst)
		var used int
		if dst, used = m.append(dst, src, target); dst == nil {
			return nil
		}
		if src = src[used:]; len(src) == 0 {
			return dst
		}
		if volume += int64(len(dst) - at); volume >= orMax(p.VolumeSize)-reserve {
			volume = 0
		}
	}
}

// members appends one for each size bytes of src. It makes them at the same time. It returns nil if ctx is
// done before.
func (p Program) members(ctx context.Context, dst, src []byte, size int64) []byte {
	n := max(1, int((int64(len(src))+size-1)/size))
	all := make([][]byte, n)
	parallel.Each(ctx, 0, n, func(i int) bool {
		in := src[int64(i)*size:]
		in = in[:min(size, int64(len(in)))]
		all[i], _ = p.member(int64(len(in)), int64(len(in))).append(nil, in, coder.Until(ctx))
		return all[i] != nil
	})
	for _, m := range all {
		if m == nil {
			return nil
		}
		dst = append(dst, m...)
	}
	return dst
}

// append makes a member, and returns how much of src is in it.
func (m member) append(dst, src []byte, target *coder.Target) ([]byte, int) {
	at := len(dst)
	dst, used := lzipenc.Encode(m.header.append(dst), src, m.o, target)
	if dst == nil {
		return nil, 0
	}
	dst = m.header.appendTrailer(dst, crc32.ChecksumIEEE(src[:used]), uint64(used), uint64(len(dst)-at))
	if !target.Begins(dst) {
		return nil, 0
	}
	return dst, used
}
