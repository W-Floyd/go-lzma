// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/sdk"
)

// SDKRelease is a release of the LZMA SDK, or of 7-Zip, which has the same numbers: 1900 is
// 19.00. 0 is the latest that is known. LZMA Utils 4.32 have the encoder of 4.32.
type SDKRelease int

// LatestSDK is the last release that is known.
const LatestSDK SDKRelease = 2606

// OrLatest is LatestSDK for 0.
func (r SDKRelease) OrLatest() SDKRelease {
	if r == 0 {
		return LatestSDK
	}
	return r
}

func (r SDKRelease) String() string {
	r = r.OrLatest()
	return fmt.Sprintf("%d.%02d", r/100, r%100)
}

// ParseSDKRelease is the reverse of String.
func ParseSDKRelease(s string) (SDKRelease, error) {
	a, b, _ := strings.Cut(s, ".")
	var major, minor int
	var rest string
	if n, _ := fmt.Sscanf(a+" "+b+" .", "%d %d %s", &major, &minor, &rest); n != 3 || rest != "." || len(b) != 2 || major < 4 || minor < 0 {
		return 0, fmt.Errorf("lzma: %q is not a release of the LZMA SDK", s)
	}
	return SDKRelease(major*100 + minor), nil
}

// Algorithm is a parser of the SDK, its option -a.
type Algorithm uint8

const (
	Fast   Algorithm = 0
	Normal Algorithm = 1
	Max    Algorithm = 2 // as Normal from 4.34 on
)

// SDK is the encoder of the LZMA SDK with its options. SDKRelease.Level has them for a level.
type SDK struct {
	Release   SDKRelease
	Props     Props
	DictSize  uint32
	Algorithm Algorithm
	// Finder is one of BT2, BT3, BT4 and HC4, or BT5 and HC5 from 21.02 on, or HC3 and BT4b
	// before 4.34.
	Finder Finder
	// FastBytes is -fb, from 5 to 273.
	FastBytes int
	// Cycles is -mc, from 4.34 on. 0 lets the encoder choose.
	Cycles int
	// Threads says that the match finder has threads of its own, which can change the output.
	// It is the default with trees from 4.58 on, but for programs that are built without.
	Threads bool
	// Stream says that the encoder did not know the size of the data. It matters from 17.01 on.
	Stream bool
	// BlockSize is for LZMA2 made by several threads, which divide the data into blocks of it.
	// If it is 0, there is only one.
	BlockSize int
}

// Level has the options of a level from 0 to 9. Releases before 4.58 have no levels, and give
// their defaults.
func (r SDKRelease) Level(level int) SDK {
	p := sdk.Unset
	p.Level = min(max(level, 0), 9)
	o, _ := p.Options(int(r.OrLatest()))
	return fromOptions(r, o)
}

func fromOptions(r SDKRelease, o sdk.Options) SDK {
	e := SDK{Release: r, Props: Props(o.Props), DictSize: o.Dict, FastBytes: o.FB, Threads: o.Threaded}
	if o.Normal {
		e.Algorithm = Normal
	}
	switch {
	case !o.Tree && o.Hash == 5:
		e.Finder = HC5
	case !o.Tree:
		e.Finder = HC4
	default:
		e.Finder = map[int]Finder{2: BT2, 3: BT3, 4: BT4, 5: BT5}[o.Hash]
	}
	return e
}

func (e SDK) options(size int) (o sdk.Options, err error) {
	r := int(e.Release.OrLatest())
	p := sdk.Unset
	p.Dict = e.DictSize
	p.LC, p.LP, p.PB = e.Props.LC, e.Props.LP, e.Props.PB
	p.Algo, p.FB, p.Cut, p.Threads = int(e.Algorithm), e.FastBytes, e.Cycles, 1
	if e.Threads {
		p.Threads = 2
	}
	p.Tree = 1
	switch e.Finder {
	case HC3, HC4, HC5:
		p.Tree = 0
		p.Hash = 3 + int(e.Finder-HC3)
		if e.Finder == HC5 {
			p.Hash = 5
		}
	case BT2, BT3, BT4:
		p.Hash = 2 + int(e.Finder-BT2)
	case BT5:
		p.Hash = 5
	case BT4b:
		p.Hash = sdk.BT4b
	default:
		return o, ErrOptions
	}
	switch {
	case e.DictSize < 1,
		e.FastBytes < 5 || e.FastBytes > coder.MaxMatch,
		e.Algorithm > Max,
		e.Cycles < 0,
		e.Finder == HC3 && r >= 434,
		e.Finder == BT4b && r >= 434,
		e.Finder == HC5 && r < 2102,
		e.Finder == BT5 && r < 2102:
		return o, ErrOptions
	}
	if !e.Stream {
		p.DataSize = int64(size)
	}
	o, ok := p.Options(r)
	if !ok {
		return o, ErrOptions
	}
	return o, nil
}

// String says it like "LZMA SDK 19.00, level 9", or with what differs from a level.
func (e SDK) String() string {
	s := "LZMA SDK " + e.Release.String()
	if e.Release == 432 {
		for level := 1; level < 10; level++ {
			if e == Utils(level) {
				return fmt.Sprintf("LZMA Utils 4.32.7, level %d", level)
			}
		}
	}
	if q := e.Release.Alone(int64(e.DictSize)); e == q {
		return s + ", lzma e"
	}
	best, fewest := "", 100
	for _, i := range []int{5, 9, 1, 7, 3, 0, 2, 4, 6, 8} {
		q := e.Release.Level(i)
		var d []string
		add := func(differs bool, format string, v ...any) {
			if differs {
				d = append(d, fmt.Sprintf(format, v...))
			}
		}
		add(e.DictSize != q.DictSize, "d=%d", e.DictSize)
		add(e.Algorithm != q.Algorithm, "a=%d", e.Algorithm)
		add(e.Finder != q.Finder, "mf=%s", e.Finder)
		add(e.FastBytes != q.FastBytes, "fb=%d", e.FastBytes)
		add(e.Props.LC != q.Props.LC, "lc=%d", e.Props.LC)
		add(e.Props.LP != q.Props.LP, "lp=%d", e.Props.LP)
		add(e.Props.PB != q.Props.PB, "pb=%d", e.Props.PB)
		add(e.Cycles != 0, "mc=%d", e.Cycles)
		if e.Threads != q.Threads {
			add(true, "mt=%d", map[bool]int{false: 1, true: 2}[e.Threads])
		}
		add(e.Stream, "size unknown")
		add(e.BlockSize != 0, "blocks=%d", e.BlockSize)
		if e.Release != 0 && e.Release < 458 {
			d = append([]string{"defaults"}, d...)
		} else {
			d = append([]string{fmt.Sprint("level ", i)}, d...)
		}
		if len(d) < fewest {
			fewest, best = len(d), strings.Join(d, ",")
		}
	}
	return s + ", " + best
}

// CompressRaw appends LZMA without a header to dst, with an end marker if marker is set.
func (e SDK) CompressRaw(ctx context.Context, dst, src []byte, marker bool) ([]byte, error) {
	if _, err := e.options(len(src)); err != nil {
		return dst, err
	}
	return compress(ctx, e, job{marker: marker, size: len(src)}, dst, src)
}

// Compress2 appends LZMA2 to dst. Releases have it from 9.04 on.
func (e SDK) Compress2(ctx context.Context, dst, src []byte) ([]byte, error) {
	if e.Release != 0 && e.Release < 904 || e.Props.LC+e.Props.LP > 4 || e.BlockSize < 0 {
		return dst, ErrOptions
	}
	if _, err := e.options(0); err != nil {
		return dst, err
	}
	return compress(ctx, e, job{two: true, size: len(src)}, dst, src)
}

// Reduced is e with the dictionary that the release takes for data of a size, if it knows that
// before. "lzma e" does not.
func (e SDK) Reduced(size int64) SDK {
	e.DictSize = sdk.ReduceDict(int(e.Release.OrLatest()), e.DictSize, size)
	return e
}

// DefaultBlockSize is the BlockSize of several threads, if none is given to them.
func (e SDK) DefaultBlockSize() int { return sdk.Block(int(e.Release.OrLatest()), e.DictSize) }

func (e SDK) encode(j job, dst, src []byte, target *coder.Target) []byte {
	if !j.two {
		o, err := e.options(j.size)
		if err != nil {
			return nil
		}
		return sdk.Encode(dst, src, o, j.marker, target)
	}
	return sdk.Encode2(dst, src, e.BlockSize, target, func(int) sdk.Options {
		// The last block may be shorter.
		n := j.size
		if e.BlockSize > 0 {
			n = min(n, e.BlockSize)
			j.size -= n
		}
		o, _ := e.options(n)
		return o
	})
}

func (e SDK) class(size int) any {
	if e.BlockSize > 0 {
		size = min(size, e.BlockSize)
	}
	o, err := e.options(size)
	if err != nil {
		return nil
	}
	return [2]any{o.Class(size), e.BlockSize}
}

// HeaderDict is the dictionary as this release writes it before the data, which can be more
// than it is.
func (e SDK) HeaderDict() uint32 { return sdk.HeaderDict(int(e.Release.OrLatest()), e.DictSize) }

var sdkReleases = []SDKRelease{
	423, 426, 427, 430, 432, 434, 435, 437, 439, 442, 443, 449, 457, 458, 459, 460,
	461, 462, 463, 465, 904, 906, 910, 911, 912, 918, 920, 921, 922, 935, 936, 938,
	1505, 1506, 1507, 1508, 1509, 1510, 1511, 1512, 1513, 1514, 1600, 1601, 1602, 1603, 1604, 1700,
	1701, 1800, 1801, 1803, 1805, 1806, 1900, 2102, 2103, 2104, 2106, 2107, 2200, 2201, 2301, 2405,
	2406, 2407, 2408, 2409, 2500, 2501, 2600, 2601, 2602, 2603, 2604, 2605, 2606,
}

// Same are the releases that always give the same LZMA with the options of e, oldest first.
func (e SDK) Same() (all []SDKRelease) {
	r := e.Release.OrLatest()
	for _, s := range sdkReleases {
		q := e
		q.Release = s
		// Some limit things by the size of the data.
		if s == r || q.class(1) == e.class(1) && q.class(math.MaxInt32) == e.class(math.MaxInt32) {
			all = append(all, s)
		}
	}
	return all
}
