// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz

import (
	"context"
	"encoding/binary"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/W-Floyd/go-lzma/internal/filter"
	"github.com/W-Floyd/go-lzma/lzma"
)

// Filter is one that is applied before LZMA2.
type Filter struct {
	ID FilterID
	// Start is the start offset, or for Delta the distance, from 1 to 256.
	Start uint32
}

// FilterID is the number that files have for a filter.
type FilterID uint8

const (
	Delta    FilterID = filter.Delta
	X86      FilterID = filter.X86
	PowerPC  FilterID = filter.PowerPC
	IA64     FilterID = filter.IA64
	ARM      FilterID = filter.ARM
	ARMThumb FilterID = filter.ARMThumb
	SPARC    FilterID = filter.SPARC
	ARM64    FilterID = filter.ARM64 // from 5.4.0 on
	RISCV    FilterID = filter.RISCV // from 5.6.0 on
)

// String is the name of xz's option.
func (id FilterID) String() string {
	names := [...]string{"delta", "x86", "powerpc", "ia64", "arm", "armthumb", "sparc", "arm64", "riscv"}
	if id < Delta || id > RISCV {
		return fmt.Sprint("filter ", uint8(id))
	}
	return names[id-Delta]
}

func (f Filter) flags() (filterFlags, error) {
	flags := filterFlags{id: uint64(f.ID)}
	if f.ID == Delta {
		if f.Start < 1 || f.Start > 256 {
			return flags, lzma.ErrOptions
		}
		flags.props = []byte{byte(f.Start - 1)}
	} else if f.Start != 0 {
		flags.props = binary.LittleEndian.AppendUint32(nil, f.Start)
	}
	_, err := filter.New(flags.id, flags.props, true)
	if err != nil {
		err = lzma.ErrOptions
	}
	return flags, err
}

// Program is the command xz with its options, or liblzma as it uses it. New has the defaults.
type Program struct {
	// LZMA is for --lzma2, and has the release.
	LZMA    lzma.XZ
	Filters []Filter // up to 3 that are before it
	Check   Check
	// Threaded is for -T with anything but 1, which is the default from 5.6.0 on. How many
	// threads there are does not matter. Releases before 5.2.0 do not have it.
	Threaded bool
	// BlockSize is --block-size. If it is 0, Threaded chooses one.
	BlockSize int64
	// BlockList is --block-list. The last size is used again and again, or is 0 for the rest.
	BlockList []int64
}

// New is xz of a release with nothing but a level from 0 to 9, which is 6 by default, and -e
// if extreme is set.
func New(release lzma.XZRelease, level int, extreme bool) Program {
	return Program{
		LZMA:     release.Preset(level, extreme),
		Check:    CRC64,
		Threaded: release.OrLatest() >= threadedByDefault,
	}
}

// String says it like the command: "xz 5.8.5 -6e --check=crc32".
func (p Program) String() string {
	r := p.LZMA.Release.OrLatest()
	s := "xz " + r.String()
	_, options, _ := strings.Cut(p.LZMA.String(), ", preset ")
	preset, options, changed := strings.Cut(options, ",")
	if !changed && len(p.Filters) == 0 {
		s += " -" + preset
	} else {
		for _, f := range p.Filters {
			s += " --" + f.ID.String()
			if f.ID == Delta {
				s += fmt.Sprintf("=dist=%d", f.Start)
			} else if f.Start != 0 {
				s += fmt.Sprintf("=start=%d", f.Start)
			}
		}
		s += " --lzma2=preset=" + preset
		if changed {
			s += "," + options
		}
	}
	if p.Check != CRC64 {
		s += " --check=" + p.Check.String()
	}
	if p.Threaded != (r >= threadedByDefault) {
		s += map[bool]string{false: " -T1", true: " -T0"}[p.Threaded]
	}
	if p.BlockSize > 0 {
		s += fmt.Sprint(" --block-size=", p.BlockSize)
	}
	for i, n := range p.BlockList {
		s += map[bool]string{false: ",", true: " --block-list="}[i == 0] + fmt.Sprint(n)
	}
	return s
}

const (
	hasThreads        = 50104
	threadedByDefault = 50502
)

// layout is what the header of a block has.
type layout struct {
	filters []filterFlags
	apply   []Filter
	header  int // the size, or 0 for as much as it needs
	packed  bool
	size    bool
	room    int64 // what a block may take before it is stored, or 0 if there is no limit
	stored  bool  // it always is
}

// storedSize is that of n bytes in LZMA2 that does not compress.
func storedSize(n int64) int64 { return n + (n+0xffff)>>16*3 + 1 }

func uvarintSize(n int64) int { return len(binary.AppendUvarint(nil, uint64(n))) }

func up4(n int64) int64 { return (n + 3) &^ 3 }

func (h blockHeader) len() int { return len(h.append(nil)) }

// layout also returns the size of the largest block, or 0 if there is no limit.
func (p Program) layout() (l layout, block int64, err error) {
	r := p.LZMA.Release.OrLatest()
	if len(p.Filters) > 3 || p.BlockSize < 0 || p.Threaded && r < hasThreads || newSum(p.Check).Hash == nil && p.Check != None {
		return l, 0, lzma.ErrOptions
	}
	for i, n := range p.BlockList {
		if n < 0 || n == 0 && i < len(p.BlockList)-1 {
			return l, 0, lzma.ErrOptions
		}
	}
	for _, f := range p.Filters {
		if f.ID == ARM64 && r < lzma.XZ5_4_0 || f.ID == RISCV && r < 50502 {
			return l, 0, lzma.ErrOptions
		}
		flags, err := f.flags()
		if err != nil {
			return l, 0, err
		}
		l.filters = append(l.filters, flags)
	}
	l.filters = append(l.filters, filterFlags{idLZMA2, []byte{dictByte(p.LZMA.DictSize)}})
	l.apply = p.Filters
	h := blockHeader{packed: -1, size: -1, filters: l.filters}
	block = p.BlockSize
	if !p.Threaded {
		l.header = h.len()
		return l, block, nil
	}
	if block == 0 {
		block = max(3*int64(p.LZMA.DictSize), 1<<20)
		if len(p.BlockList) > 0 && r >= threadedByDefault && slices.Min(p.BlockList) > 0 {
			block = min(block, slices.Max(p.BlockList))
		}
	}
	l.packed, l.size = true, true
	l.room = 92 + up4(storedSize(block))
	h.packed, h.size = l.room, block
	l.header = h.len()
	return l, block, nil
}

// cut divides n bytes into blocks.
func (p Program) cut(n, block int64) (sizes []int64) {
	list := p.BlockList
	left := int64(0) // of the entry
	for n > 0 {
		if left == 0 {
			left = n
			if len(list) > 0 {
				if list[0] > 0 {
					left = list[0]
				}
				if len(list) > 1 {
					list = list[1:]
				}
			}
		}
		size := min(left, n)
		if block > 0 {
			size = min(size, block)
		}
		sizes = append(sizes, size)
		n -= size
		left -= size
	}
	return sizes
}

// Compress appends the .xz file to dst that the program makes of a file src.
func (p Program) Compress(ctx context.Context, dst, src []byte) ([]byte, error) {
	return p.compress(dst, src, func(_ int, dst, in []byte) ([]byte, error) { return p.LZMA.Compress2(ctx, dst, in) })
}

func (p Program) compress(dst, src []byte, compress func(i int, dst, in []byte) ([]byte, error)) ([]byte, error) {
	l, block, err := p.layout()
	if err != nil {
		return dst, err
	}
	// To find wrong options before there are blocks.
	if _, err := p.LZMA.Compress2(context.Background(), nil, nil); err != nil {
		return dst, err
	}
	return writeBlocks(dst, src, p.Check, p.cut(int64(len(src)), block), func(int) layout { return l }, compress)
}

// writeBlocks appends a stream.
func writeBlocks(dst, src []byte, c Check, sizes []int64, layouts func(i int) layout, compress func(i int, dst, in []byte) ([]byte, error)) ([]byte, error) {
	w := newStream(dst, c)
	from := make([]int64, len(sizes)+1)
	for i, n := range sizes {
		from[i+1] = from[i] + n
	}
	next := ordered(len(sizes), func(i int) builtBlock {
		return layouts(i).build(src[from[i]:from[i+1]], c, func(dst, in []byte) ([]byte, error) { return compress(i, dst, in) })
	})
	var err error
	for i := range sizes {
		// All must be waited for.
		b := next(i)
		if err == nil {
			err = b.err
		}
		w.add(b)
	}
	if err != nil {
		return dst, err
	}
	return w.end(), nil
}

// ordered calls f for 0 to n-1, some at a time, and returns a function that must be called for
// each of them in turn and waits for the result.
func ordered(n int, f func(int) builtBlock) func(int) builtBlock {
	workers := min(runtime.GOMAXPROCS(0), n)
	if workers < 2 {
		return f
	}
	results := make([]chan builtBlock, n)
	for i := range results {
		results[i] = make(chan builtBlock, 1)
	}
	var mu sync.Mutex
	started := 0
	start := func() {
		mu.Lock()
		i := started
		started++
		mu.Unlock()
		if i < n {
			go func() { results[i] <- f(i) }()
		}
	}
	for range workers {
		start()
	}
	return func(i int) builtBlock {
		b := <-results[i]
		start()
		return b
	}
}

// builtBlock is a block with its header, but without padding and check.
type builtBlock struct {
	bytes []byte
	size  int64
	check []byte
	err   error
}

// build makes a block.
func (l layout) build(src []byte, check Check, compress func(dst, src []byte) ([]byte, error)) (b builtBlock) {
	sum := newSum(check)
	sum.write(src)
	b.check, b.size = sum.append(nil), int64(len(src))
	if l.stored {
		b.bytes = stored(src)
		return b
	}
	in, err := applyAll(l.apply, src)
	if err != nil {
		return builtBlock{err: err}
	}
	room := l.header
	if room == 0 {
		room = 1 << 10 // the most there can be
	}
	data, err := compress(make([]byte, room, room+len(src)/2+64), in)
	if err != nil {
		return builtBlock{err: err}
	}
	packed := int64(len(data) - room)
	if l.room > 0 && int64(l.header)+up4(packed)+int64(check.Size()) > l.room {
		b.bytes = stored(src)
		return b
	}
	h := blockHeader{packed: -1, size: -1, filters: l.filters}
	if l.packed {
		h.packed = packed
	}
	if l.size {
		h.size = b.size
	}
	if l.header == 0 {
		header := h.append(nil)
		data = data[room-len(header):]
		copy(data, header)
	} else {
		h.appendSized(data[:0], l.header)
	}
	b.bytes = data
	return b
}

// stored makes a block, with its header, that does not compress.
func stored(src []byte) []byte {
	n := int64(len(src))
	h := blockHeader{packed: storedSize(n), size: n, filters: []filterFlags{{idLZMA2, []byte{0}}}}
	dst := h.append(make([]byte, 0, storedSize(n)+64))
	control := byte(1)
	for len(src) > 0 {
		k := min(len(src), 1<<16)
		dst = append(dst, control, byte((k-1)>>8), byte(k-1))
		dst = append(dst, src[:k]...)
		src = src[k:]
		control = 2
	}
	return append(dst, 0)
}

// stream writes what is around the blocks.
type stream struct {
	dst     []byte
	check   Check
	records []record
}

func newStream(dst []byte, c Check) *stream {
	return &stream{dst: appendStreamHeader(dst, c), check: c}
}

func (s *stream) add(b builtBlock) {
	s.dst = append(s.dst, b.bytes...)
	s.dst = append(s.dst, make([]byte, -len(b.bytes)&3)...)
	s.dst = append(s.dst, b.check...)
	s.records = append(s.records, record{uint64(len(b.bytes) + len(b.check)), uint64(b.size)})
}

func (s *stream) end() []byte {
	at := len(s.dst)
	s.dst = appendIndex(s.dst, s.records)
	return appendFooter(s.dst, s.check, len(s.dst)-at)
}
