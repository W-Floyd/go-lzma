// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/liblzma"
)

// ErrOptions means that the original refuses the options, or cannot have them.
var ErrOptions = errors.New("lzma: options that the original does not take")

// XZRelease is a release of XZ Utils, whose library is liblzma. 0 is the latest that is known.
type XZRelease int

// They are 10000 times the first number, and so on, so other releases can be written too.
const (
	XZ4_999_9 XZRelease = 49999 // beta
	XZ5_0_0   XZRelease = 50000
	XZ5_0_1   XZRelease = 50001
	XZ5_0_2   XZRelease = 50002
	XZ5_0_3   XZRelease = 50003
	XZ5_0_4   XZRelease = 50004
	XZ5_0_5   XZRelease = 50005
	XZ5_0_6   XZRelease = 50006
	XZ5_0_7   XZRelease = 50007
	XZ5_0_8   XZRelease = 50008
	XZ5_1_4   XZRelease = 50104 // beta
	XZ5_2_0   XZRelease = 50200
	XZ5_2_1   XZRelease = 50201
	XZ5_2_2   XZRelease = 50202
	XZ5_2_3   XZRelease = 50203
	XZ5_2_4   XZRelease = 50204
	XZ5_2_5   XZRelease = 50205
	XZ5_2_6   XZRelease = 50206
	XZ5_2_7   XZRelease = 50207
	XZ5_2_8   XZRelease = 50208
	XZ5_2_9   XZRelease = 50209
	XZ5_2_10  XZRelease = 50210
	XZ5_2_11  XZRelease = 50211
	XZ5_2_12  XZRelease = 50212
	XZ5_2_13  XZRelease = 50213
	XZ5_3_5   XZRelease = 50305 // beta
	XZ5_4_0   XZRelease = 50400
	XZ5_4_1   XZRelease = 50401
	XZ5_4_2   XZRelease = 50402
	XZ5_4_3   XZRelease = 50403
	XZ5_4_4   XZRelease = 50404
	XZ5_4_5   XZRelease = 50405
	XZ5_4_6   XZRelease = 50406
	XZ5_4_7   XZRelease = 50407
	XZ5_6_0   XZRelease = 50600
	XZ5_6_1   XZRelease = 50601
	XZ5_6_2   XZRelease = 50602
	XZ5_6_3   XZRelease = 50603
	XZ5_6_4   XZRelease = 50604
	XZ5_8_0   XZRelease = 50800
	XZ5_8_1   XZRelease = 50801
	XZ5_8_2   XZRelease = 50802
	XZ5_8_3   XZRelease = 50803
	XZ5_8_4   XZRelease = 50804
	XZ5_8_5   XZRelease = 50805

	LatestXZ = XZ5_8_5
)

// xzReleases are all that are known, oldest first.
var xzReleases = []XZRelease{
	XZ4_999_9, XZ5_0_0, XZ5_0_1, XZ5_0_2, XZ5_0_3, XZ5_0_4, XZ5_0_5, XZ5_0_6, XZ5_0_7, XZ5_0_8, XZ5_1_4,
	XZ5_2_0, XZ5_2_1, XZ5_2_2, XZ5_2_3, XZ5_2_4, XZ5_2_5, XZ5_2_6, XZ5_2_7, XZ5_2_8, XZ5_2_9, XZ5_2_10,
	XZ5_2_11, XZ5_2_12, XZ5_2_13, XZ5_3_5, XZ5_4_0, XZ5_4_1, XZ5_4_2, XZ5_4_3, XZ5_4_4, XZ5_4_5, XZ5_4_6,
	XZ5_4_7, XZ5_6_0, XZ5_6_1, XZ5_6_2, XZ5_6_3, XZ5_6_4, XZ5_8_0, XZ5_8_1, XZ5_8_2, XZ5_8_3, XZ5_8_4, XZ5_8_5,
}

// OrLatest is LatestXZ for 0.
func (r XZRelease) OrLatest() XZRelease {
	if r == 0 {
		return LatestXZ
	}
	return r
}

func (r XZRelease) String() string {
	r = r.OrLatest()
	if r == XZ4_999_9 {
		return "4.999.9beta"
	}
	s := fmt.Sprintf("%d.%d.%d", r/10000, r/100%100, r%100)
	if r/100%2 == 1 {
		s += "beta"
	}
	return s
}

// ParseXZRelease is the reverse of String.
func ParseXZRelease(s string) (XZRelease, error) {
	s = strings.TrimSuffix(s, "beta")
	if s == "4.999.9" {
		return XZ4_999_9, nil
	}
	var a, b, c int
	if n, err := fmt.Sscanf(s, "%d.%d.%d", &a, &b, &c); n != 3 || err != nil || a < 5 || b > 99 || c > 99 || b < 0 || c < 0 {
		return 0, fmt.Errorf("lzma: %q is not a release of xz", s)
	}
	return XZRelease(a*10000 + b*100 + c), nil
}

// Finder is a match finder: hash chains or binary trees, with the number of bytes that are
// hashed.
type Finder uint8

const (
	HC3 = Finder(liblzma.HC3)
	HC4 = Finder(liblzma.HC4)
	BT2 = Finder(liblzma.BT2)
	BT3 = Finder(liblzma.BT3)
	BT4 = Finder(liblzma.BT4)
	// These are not in liblzma.
	HC5  = BT4 + 1
	BT5  = BT4 + 2
	BT4b = BT4 + 3
)

func (f Finder) String() string {
	if f < HC3 || f > BT4b {
		return "?"
	}
	return [...]string{"hc3", "hc4", "bt2", "bt3", "bt4", "hc5", "bt5", "bt4b"}[f-HC3]
}

// XZ is the encoder of liblzma with its options. XZRelease.Preset has them for a level.
type XZ struct {
	Release  XZRelease
	Props    Props
	DictSize uint32
	Fast     bool // mode=fast; the other is mode=normal
	Finder   Finder
	Nice     int // 2 to 273
	Depth    int // 0 lets the library choose

	// Workers is on how many goroutines matches are searched for, while another one makes the
	// output, which is the same with any number. Without them, as with 0, all is done by one. It
	// needs some 20 MiB more memory, and up to 100 MiB until that is collected. More than 4 are
	// hardly faster, and with hash chains one or two can be slower than none. Split.Compress does
	// not use it.
	Workers int
}

// Preset has the options of a level from 0 to 9, and of the one with an "e" behind it if
// extreme is set. Other levels are taken as the nearest.
func (r XZRelease) Preset(level int, extreme bool) XZ {
	level = min(max(level, 0), 9)
	e := XZ{Release: r, Props: Props{LC: 3, LP: 0, PB: 2}, Finder: BT4, Nice: 64}
	if r.OrLatest() < XZ5_0_0 {
		e.DictSize = 1 << (17 + max(level, 1))
		if level < 2 {
			e.DictSize = 1 << 16
		}
		switch {
		case extreme:
			e.Props.LC, e.Nice, e.Depth = 4, 273, 512
		case level == 0:
			e.Fast, e.Finder, e.Nice = true, HC3, 8
		case level == 1:
			e.Fast, e.Finder, e.Nice = true, HC3, 32
		case level == 2:
			e.Fast, e.Finder, e.Nice = true, HC4, 32
		case level < 6:
			e.Nice = 32
		}
		return e
	}
	e.DictSize = 1 << [...]int{18, 20, 21, 22, 22, 23, 23, 24, 25, 26}[level]
	switch {
	case extreme && (level == 3 || level == 5):
		e.Nice = 192
	case extreme:
		e.Nice, e.Depth = 273, 512
	case level == 0:
		e.Fast, e.Finder, e.Nice, e.Depth = true, HC3, 128, 4
	case level == 1:
		e.Fast, e.Finder, e.Nice, e.Depth = true, HC4, 128, 8
	case level < 4:
		e.Fast, e.Finder, e.Nice, e.Depth = true, HC4, 273, 24*(level-1)
	case level < 6:
		e.Nice = 16 * (level - 3)
	}
	return e
}

// String says it like "liblzma from xz 5.8.5, preset 6e", or with what differs from a preset.
func (e XZ) String() string {
	s := "liblzma from xz " + e.Release.String() + ", "
	best, fewest := "", 100
	for i := range 20 {
		p := e.Release.Preset(i%10, i >= 10)
		var d []string
		add := func(differs bool, format string, v ...any) {
			if differs {
				d = append(d, fmt.Sprintf(format, v...))
			}
		}
		add(e.DictSize != p.DictSize, "dict=%d", e.DictSize)
		add(e.Props.LC != p.Props.LC, "lc=%d", e.Props.LC)
		add(e.Props.LP != p.Props.LP, "lp=%d", e.Props.LP)
		add(e.Props.PB != p.Props.PB, "pb=%d", e.Props.PB)
		mode := "normal"
		if e.Fast {
			mode = "fast"
		}
		add(e.Fast != p.Fast, "mode=%s", mode)
		add(e.Finder != p.Finder, "mf=%s", e.Finder)
		add(e.Nice != p.Nice, "nice=%d", e.Nice)
		add(e.Depth != p.Depth, "depth=%d", e.Depth)
		if len(d) < fewest {
			fewest = len(d)
			best = fmt.Sprintf("preset %d", i%10)
			if i >= 10 {
				best += "e"
			}
			best = strings.Join(slices.Insert(d, 0, best), ",")
		}
	}
	return s + best
}

func (e XZ) options() (o liblzma.Options, err error) {
	r := e.Release.OrLatest()
	hashed := 0
	if e.Finder >= HC3 && e.Finder <= BT4 {
		hashed = liblzma.Finder(e.Finder).Hashed()
	}
	switch p := coder.Props(e.Props); {
	case !p.Valid() || p.LC+p.LP > 4,
		e.DictSize < minDict || e.DictSize > 3<<29,
		hashed == 0,
		e.Nice < coder.MinMatch || e.Nice > coder.MaxMatch,
		e.Nice < hashed && r < XZ5_3_5,
		e.Depth < 0:
		return o, ErrOptions
	}
	o = liblzma.Options{
		Props:    coder.Props(e.Props),
		Dict:     e.DictSize,
		Normal:   !e.Fast,
		Finder:   liblzma.Finder(e.Finder),
		Nice:     max(e.Nice, hashed),
		Depth:    e.Depth,
		OneByte:  r == XZ5_1_4 || r == XZ5_2_0,
		Overflow: r < XZ5_8_5,
		Workers:  e.Workers,
	}
	if o.Depth == 0 {
		switch {
		case e.Finder >= BT2:
			o.Depth = 16 + o.Nice/2
		case r < XZ5_0_0:
			o.Depth = 8 + o.Nice/4
		default:
			o.Depth = 4 + o.Nice/4
		}
	}
	return o, nil
}

// roundDict is the next 2^n or 2^n + 2^(n-1), as headers have it.
func roundDict(n uint32) uint32 {
	n = max(n, minDict)
	for b := uint32(minDict); b != 0; b <<= 1 {
		if n <= b {
			return b
		}
		if n <= b+b>>1 {
			return b + b>>1
		}
	}
	return 1<<32 - 1
}

// Compress appends the .lzma file to dst that lzma_alone_encoder makes of src, which the
// programs lzma and xz --format=lzma write too.
func (e XZ) Compress(ctx context.Context, dst, src []byte) ([]byte, error) {
	dst = Header{Props: e.Props, DictSize: roundDict(e.DictSize), Size: -1}.Append(dst)
	return e.CompressRaw(ctx, dst, src, true)
}

// CompressRaw appends LZMA without a header to dst, with an end marker if marker is set, as
// raw encoders do by default.
func (e XZ) CompressRaw(ctx context.Context, dst, src []byte, marker bool) ([]byte, error) {
	if _, err := e.options(); err != nil {
		return dst, err
	}
	return compress(ctx, e, job{marker: marker, size: len(src)}, dst, src)
}

// Compress2 appends LZMA2 to dst.
func (e XZ) Compress2(ctx context.Context, dst, src []byte) ([]byte, error) {
	if _, err := e.options(); err != nil {
		return dst, err
	}
	return compress(ctx, e, job{two: true, size: len(src)}, dst, src)
}

func (e XZ) encode(j job, dst, src []byte, target *coder.Target) []byte {
	o, err := e.options()
	switch {
	case err != nil:
		return nil
	case j.two:
		return liblzma.Encode2(dst, src, o, target)
	}
	return liblzma.Encode(dst, src, o, j.marker, target)
}

func (e XZ) class(size int) any {
	o, err := e.options()
	if err != nil {
		return nil
	}
	return o.Class(size)
}

// Same are the releases that always give the same LZMA with the options of e, oldest first.
func (e XZ) Same() (all []XZRelease) {
	r := e.Release.OrLatest()
	for _, s := range xzReleases {
		q := e
		q.Release = s
		if s == r || q.class(math.MaxInt32) == e.class(math.MaxInt32) {
			all = append(all, s)
		}
	}
	return all
}
