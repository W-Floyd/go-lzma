// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package seek_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"flag"
	"hash/crc32"
	"io"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
	"github.com/W-Floyd/go-lzma/lzip"
	"github.com/W-Floyd/go-lzma/lzma"
	"github.com/W-Floyd/go-lzma/seek"
	"github.com/W-Floyd/go-lzma/xz"
)

var update = flag.Bool("update", false, "rewrite the golden index")

var ctx = context.Background()

type build func(context.Context, io.ReaderAt, int64, seek.Options) (*seek.Index, error)

type sample struct {
	name       string
	file, data []byte
	build      build
	parts      int
	points     int // at least, with the least spacing
}

func must(t testing.TB) func(b []byte, err error) []byte {
	return func(b []byte, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
}

// jumps has what all branch filters change, and matches at all distances up to n.
func jumps(n int) []byte {
	r := lzmatest.NewRNG(5)
	b := lzmatest.Mixed(r, n)
	for i := 0; i+8 < n; i += 16 + 8*r.N(20) {
		copy(b[i:], [][]byte{
			{0xe8, 1, 2, 3, 0}, {0xe9, 0, 0xe8, 0xff, 0xff}, {0x48, 1, 2, 1}, {9, 9, 9, 0xeb},
			{1, 0xf0, 1, 0xf8}, {0x40, 0, 3, 3}, {0x11, 0, 0, 0x94}, {0xef, 0, 5, 6}, {0x97, 0x20, 0, 0, 0xe7, 0x80, 0, 0},
		}[r.N(9)])
	}
	return b
}

func samples(t testing.TB) (all []sample) {
	ok := must(t)
	data := jumps(700_000)
	noise := lzmatest.NewRNG(2).Noise(nil, 300_000, 256)
	mixed := slices.Concat(data[:200_000], noise, data[100_000:400_000])
	add := func(name string, file, data []byte, b build, parts, points int) {
		all = append(all, sample{name, file, data, b, parts, points})
	}
	program := func(change func(p *xz.Program)) xz.Program {
		p := xz.New(lzma.XZ5_8_5, 0, false)
		change(&p)
		return p
	}

	xz1 := ok(program(func(p *xz.Program) {}).Compress(context.Background(), nil, mixed))
	add("xz", xz1, mixed, xz.BuildIndex, 1, 5)
	add("xz, small dictionary", ok(program(func(p *xz.Program) { p.LZMA.DictSize = 4096 }).Compress(context.Background(), nil, data)), data, xz.BuildIndex, 1, 4)
	add("xz, only noise", ok(program(func(p *xz.Program) {}).Compress(context.Background(), nil, noise)), noise, xz.BuildIndex, 1, 2)
	blocks := ok(program(func(p *xz.Program) { p.Threaded, p.BlockSize = true, 150_000 }).Compress(context.Background(), nil, data))
	add("xz, blocks", blocks, data, xz.BuildIndex, 5, 3)
	joined := slices.Concat(xz1, make([]byte, 8192+4), blocks, ok(program(func(p *xz.Program) { p.Check = xz.SHA256 }).Compress(context.Background(), nil, nil)), xz1, make([]byte, 4))
	add("xz, joined", joined, slices.Concat(mixed, data, mixed), xz.BuildIndex, 7, 13)
	for _, id := range []xz.FilterID{xz.X86, xz.PowerPC, xz.IA64, xz.ARM, xz.ARMThumb, xz.SPARC, xz.ARM64, xz.RISCV} {
		p := program(func(p *xz.Program) { p.Filters, p.Check = []xz.Filter{{ID: id}}, xz.CRC32 })
		add("xz "+id.String(), ok(p.Compress(context.Background(), nil, data)), data, xz.BuildIndex, 1, 5)
	}
	for _, dist := range []uint32{1, 7, 256} {
		p := program(func(p *xz.Program) {
			p.Filters, p.Check = []xz.Filter{{ID: xz.Delta, Start: dist}, {ID: xz.X86, Start: 4096}, {ID: xz.IA64, Start: 0}}, xz.SHA256
		})
		add("xz, three filters", ok(p.Compress(context.Background(), nil, data)), data, xz.BuildIndex, 1, 5)
	}
	add("xz, nothing", ok(program(func(p *xz.Program) {}).Compress(context.Background(), nil, nil)), nil, xz.BuildIndex, 0, 0)

	lz := ok(lzip.New(lzip.Lzip, 126, 0).Compress(context.Background(), nil, mixed))
	add("lzip", lz, mixed, lzip.BuildIndex, 1, 8)
	add("lzip, joined", slices.Concat(lz, lz), slices.Concat(mixed, mixed), lzip.BuildIndex, 2, 16)
	add("lzip, and more", append(slices.Clone(lz), "more"...), mixed, lzip.BuildIndex, 1, 8)
	add("lzip version 0", versionZero(lz), mixed, lzip.BuildIndex, 1, 8)

	add("lzip 1.0, zeros", ok(lzip.New(lzip.Lzip, 100, 1).Compress(context.Background(), nil, make([]byte, 300_000))), make([]byte, 300_000), lzip.BuildIndex, 1, 3)

	e := lzma.XZ5_8_5.Preset(0, false)
	add("lzma", ok(e.Compress(context.Background(), nil, mixed)), mixed, lzma.BuildIndex, 1, 8)
	e.Props = lzma.Props{LC: 0, LP: 4, PB: 4}
	h := lzma.Header{Props: e.Props, DictSize: e.DictSize, Size: int64(len(mixed))}
	add("lzma with size", append(ok(e.CompressRaw(context.Background(), h.Append(nil), mixed, false)), "more"...), mixed, lzma.BuildIndex, 1, 8)
	zeros := make([]byte, 1_000_000) // points within matches
	raw := func(ctx context.Context, r io.ReaderAt, n int64, o seek.Options) (*seek.Index, error) {
		return lzma.BuildRawIndex(ctx, r, n, lzma.Header{Props: h.Props, DictSize: h.DictSize, Size: -1}, o)
	}
	add("raw, zeros", ok(e.CompressRaw(context.Background(), nil, zeros, true)), zeros, raw, 1, 10)

	// LZMA2 whose dictionary begins anew, with less than a dictionary since.
	two := ok(e.Compress2(context.Background(), nil, data[:100_000]))
	e.Props = lzma.Props{LC: 3, PB: 2}
	two = append(two[:len(two)-1], ok(e.Compress2(context.Background(), nil, mixed))...)
	add("LZMA2, anew", two, append(slices.Clone(data[:100_000]), mixed...),
		func(ctx context.Context, r io.ReaderAt, n int64, o seek.Options) (*seek.Index, error) {
			return seek.Build(ctx, r, n, []seek.Part{{Packed: n, Size: -1, LZMA2: true, DictSize: e.DictSize}}, o)
		}, 1, 6)
	return all
}

func versionZero(lz []byte) []byte {
	b := slices.Clone(lz[:len(lz)-8])
	b[4] = 0
	return b
}

func TestReadAt(t *testing.T) {
	for _, s := range samples(t) {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			for _, spacing := range []int64{1, 200_000, 0, -1} {
				x, err := s.build(ctx, bytes.NewReader(s.file), int64(len(s.file)), seek.Options{Spacing: spacing})
				if err != nil {
					t.Fatal(err)
				}
				points := 0
				for _, p := range x.Parts {
					points += len(p.Points)
				}
				if x.Size != int64(len(s.data)) || len(x.Parts) != s.parts || spacing == 1 && points < s.points || spacing < 0 && points > 0 {
					t.Fatalf("spacing %d: %d bytes of %d, %d parts, %d points", spacing, x.Size, len(s.data), len(x.Parts), points)
				}
				y, err := seek.Read(iotest.HalfReader(bytes.NewReader(x.Bytes())))
				if err != nil || !bytes.Equal(y.Bytes(), x.Bytes()) {
					t.Fatalf("spacing %d: not the same index after writing it, %v", spacing, err)
				}
				read(t, y, s)
			}
		})
	}
}

func read(t *testing.T, x *seek.Index, s sample) {
	open := func() *seek.Reader {
		r, err := x.NewReader(bytes.NewReader(s.file))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	check := func(r *seek.Reader, off, n int) {
		got := make([]byte, n)
		k, err := r.ReadAt(got, int64(off))
		want := s.data[min(off, len(s.data)):min(off+n, len(s.data))]
		if !bytes.Equal(got[:k], want) || (err == nil) != (k == n) || err != nil && err != io.EOF {
			t.Errorf("%d bytes at %d: %d, %v", n, off, k, err)
		}
	}
	// A new Reader for each, so that nothing but the point is used.
	for _, p := range x.Parts {
		check(open(), int(p.Start), 10)
		for _, pt := range p.Points {
			at := int(p.Start + pt.Out)
			check(open(), at, 70_000)
			check(open(), at-1, 3)
		}
	}
	r := open()
	if err := iotest.TestReader(io.NewSectionReader(r, r.Size()-min(r.Size(), 3000), min(r.Size(), 3000)), s.data[max(0, len(s.data)-3000):]); err != nil {
		t.Error(err)
	}
	if got, err := io.ReadAll(r.Data()); err != nil || !bytes.Equal(got, s.data) {
		t.Errorf("all: %d bytes, %v", len(got), err)
	}
	for _, c := range []struct {
		workers int
		memory  int64
	}{{0, 0}, {2, 0}, {8, 0}, {3, 1_000_000}, {2, 1}} {
		r := open()
		r.Workers, r.MaxMemory = c.workers, c.memory
		var got bytes.Buffer
		if n, err := r.WriteTo(&got); err != nil || n != int64(len(s.data)) || !bytes.Equal(got.Bytes(), s.data) {
			t.Errorf("WriteTo, %v: %d bytes, %v", c, n, err)
		}
	}
	var all sync.WaitGroup
	for g := range 6 {
		all.Go(func() {
			rng := lzmatest.NewRNG(g)
			for range 10 {
				check(r, rng.N(len(s.data)+10), rng.N(100_000))
			}
		})
	}
	all.Wait()
	if _, err := r.ReadAt(make([]byte, 1), -1); err == nil {
		t.Error("nothing wrong with -1")
	}
}

// What the ordinary readers refuse, BuildIndex must refuse as well.
func TestDamagedFile(t *testing.T) {
	readers := map[string]func(io.Reader) (io.Reader, error){
		"xz, blocks":     func(r io.Reader) (io.Reader, error) { return xz.NewReader(r), nil },
		"xz x86":         func(r io.Reader) (io.Reader, error) { return xz.NewReader(r), nil },
		"lzip":           func(r io.Reader) (io.Reader, error) { return lzip.NewReader(r), nil },
		"lzip version 0": func(r io.Reader) (io.Reader, error) { return lzip.NewReader(r), nil },
		"lzma":           lzma.NewReader,
		"lzma with size": lzma.NewReader,
	}
	for _, s := range samples(t) {
		open := readers[s.name]
		if open == nil {
			continue
		}
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			rng := lzmatest.NewRNG(1)
			for i := range 60 {
				b := slices.Clone(s.file)
				switch at := rng.N(len(b)); {
				case i%3 == 0:
					b = b[:at]
				case i < 30:
					b[at] ^= 1 << rng.N(8)
				case i%2 == 0:
					b[rng.N(60)] ^= 1 << rng.N(8)
				default:
					b[len(b)-1-rng.N(60)] ^= 1 << rng.N(8)
				}
				var want []byte
				r, wantErr := open(bytes.NewReader(b))
				if wantErr == nil {
					want, wantErr = io.ReadAll(r)
				}
				x, err := s.build(ctx, bytes.NewReader(b), int64(len(b)), seek.Options{Spacing: 1})
				if (err == nil) != (wantErr == nil) {
					t.Errorf("%d: %v, but the reader says %v", i, err, wantErr)
				} else if err == nil {
					if got := all(t, x, b); !bytes.Equal(got, want) {
						t.Errorf("%d: wrong data", i)
					}
				}
			}
		})
	}
}

// limited takes only so much.
type limited struct {
	bytes.Buffer
	left int
}

func (l *limited) Write(p []byte) (int, error) {
	n, _ := l.Buffer.Write(p[:min(len(p), l.left)])
	if l.left -= n; n < len(p) {
		return n, io.ErrClosedPipe
	}
	return n, nil
}

// What is written before an error does not depend on Workers. No goroutine goes on.
func TestWriteToErrors(t *testing.T) {
	for _, s := range samples(t) {
		if s.name != "xz, blocks" && s.name != "lzip, joined" && s.name != "xz x86" {
			continue
		}
		x, err := s.build(ctx, bytes.NewReader(s.file), int64(len(s.file)), seek.Options{Spacing: 100_000})
		if err != nil {
			t.Fatal(err)
		}
		damaged := slices.Clone(s.file)
		for i := range 100 {
			damaged[len(damaged)*2/3+i] ^= 0x55
		}
		for i, c := range []struct {
			file []byte
			room int
		}{{s.file, 0}, {s.file, 1}, {s.file, 250_000}, {damaged, 1 << 30}} {
			var want []byte
			var wantErr error
			for _, workers := range []int{0, 1, 2, 7} {
				lzmatest.NoGoroutines(t, func() {
					r, err := x.NewReader(bytes.NewReader(c.file))
					if err != nil {
						t.Fatal(err)
					}
					r.Workers = workers
					w := &limited{left: c.room}
					n, err := r.WriteTo(w)
					if workers == 0 {
						want, wantErr = w.Bytes(), err
					}
					if err == nil || err != wantErr || n != int64(w.Len()) || !bytes.Equal(w.Bytes(), want) {
						t.Errorf("%s, %d, %d workers: %d bytes and %v, not %d and %v", s.name, i, workers, n, err, len(want), wantErr)
					}
				})
			}
		}
	}
}

// Parts that are not as they are said to be.
func TestWrongPart(t *testing.T) {
	ok := must(t)
	data := lzmatest.Words(lzmatest.NewRNG(1), 100_000)
	e := lzma.XZ5_8_5.Preset(0, false)
	marker, none := ok(e.CompressRaw(context.Background(), nil, data, true)), ok(e.CompressRaw(context.Background(), nil, data, false))
	two := append(ok(e.Compress2(context.Background(), nil, data)), 0, 0)
	size := int64(len(data))
	one := func(file []byte, change func(p *seek.Part)) ([]byte, seek.Part) {
		p := seek.Part{Packed: int64(len(file)), Size: size, Props: e.Props.Byte(), DictSize: e.DictSize}
		change(&p)
		return file, p
	}
	for i, c := range []struct {
		file   []byte
		change func(p *seek.Part)
		good   bool
	}{
		{marker, func(p *seek.Part) { p.Marker = true }, true},
		{marker, func(p *seek.Part) {}, true},
		{marker, func(p *seek.Part) { p.Marker, p.Size = true, -1 }, true},
		{marker, func(p *seek.Part) { p.Size = -1 }, false},
		{marker, func(p *seek.Part) { p.Marker = true; p.Size-- }, false},
		{marker, func(p *seek.Part) { p.Marker = true; p.Size++ }, false},
		{none, func(p *seek.Part) {}, true},
		{none, func(p *seek.Part) { p.Marker = true }, false},
		{none, func(p *seek.Part) { p.DictSize, p.Filters = 0, []seek.Filter{{ID: 4}} }, false},
		{none, func(p *seek.Part) { p.Packed++ }, false},
		{none, func(p *seek.Part) { p.Offset = -1 }, false},
		{two, func(p *seek.Part) { p.LZMA2 = true; p.Packed -= 2 }, true},
		{two, func(p *seek.Part) { p.LZMA2 = true; p.Packed-- }, false},
		{two, func(p *seek.Part) { p.LZMA2 = true; p.Packed -= 3 }, false},
		{two, func(p *seek.Part) { p.LZMA2 = true; p.Packed -= 2; p.Size-- }, false},
		{two, func(p *seek.Part) { p.LZMA2 = true; p.Packed -= 2; p.Size++ }, false},
		{two, func(p *seek.Part) { p.LZMA2 = true; p.Packed -= 2; p.Filters = []seek.Filter{{ID: 99}} }, false},
	} {
		file, p := one(c.file, c.change)
		x, err := seek.Build(ctx, bytes.NewReader(file), int64(len(file)), []seek.Part{p}, seek.Options{Spacing: 1})
		if (err == nil) != c.good {
			t.Errorf("%d: %v", i, err)
		} else if c.good && !bytes.Equal(all(t, x, file), data) {
			t.Errorf("%d: wrong data", i)
		}
	}
}

func all(t *testing.T, x *seek.Index, file []byte) []byte {
	r, err := x.NewReader(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	return must(t)(io.ReadAll(r.Data()))
}

func small(t testing.TB) (file, data, index []byte) {
	data = lzmatest.Words(lzmatest.NewRNG(3), 150_000)
	p := xz.New(lzma.XZ5_8_5, 0, false)
	p.LZMA.DictSize = 4096
	p.Filters = []xz.Filter{{ID: xz.Delta, Start: 3}, {ID: xz.X86, Start: 0}}
	file = must(t)(p.Compress(context.Background(), nil, data))
	x, err := xz.BuildIndex(ctx, bytes.NewReader(file), int64(len(file)), seek.Options{Spacing: 1})
	if err != nil {
		t.Fatal(err)
	}
	return file, data, x.Bytes()
}

func TestWrongIndex(t *testing.T) {
	file, _, index := small(t)
	for i := range index {
		b := slices.Clone(index)
		b[i] ^= 1 << (i % 8)
		if _, err := seek.Parse(b); err != seek.ErrIndex {
			t.Fatalf("byte %d changed: %v", i, err)
		}
		if _, err := seek.Parse(index[:i]); err != seek.ErrIndex {
			t.Fatalf("%d bytes: %v", i, err)
		}
	}
	x, err := seek.Parse(index)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"nothing": nil, "cut": file[:len(file)-4],
		"other start": append([]byte{1}, file[1:]...), "other end": append(file[:len(file)-1:len(file)-1], 1),
	} {
		if _, err := x.NewReader(bytes.NewReader(b)); err != seek.ErrMismatch {
			t.Errorf("%s: %v", name, err)
		}
	}
	stop, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := xz.BuildIndex(stop, bytes.NewReader(file), int64(len(file)), seek.Options{Spacing: 1}); err != context.Canceled {
		t.Errorf("canceled: %v", err)
	}
}

// The format of indexes must not change.
func TestGolden(t *testing.T) {
	file, data, index := small(t)
	const name = "testdata/index.bin"
	if *update {
		if err := os.WriteFile(name, index, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	golden := must(t)(os.ReadFile(name))
	if !bytes.Equal(index, golden) {
		t.Error("the index is not that of before")
	}
	x, err := seek.Parse(golden)
	if err != nil {
		t.Fatal(err)
	}
	read(t, x, sample{file: file, data: data})
}

// Indexes with a right checksum but anything in them must not do worse than give errors or
// wrong data.
func FuzzIndex(f *testing.F) {
	file, _, index := small(f)
	f.Add(index[:len(index)-4])
	for _, s := range samples(f)[:4] {
		x, err := s.build(ctx, bytes.NewReader(s.file), int64(len(s.file)), seek.Options{Spacing: 300_000})
		if err != nil {
			f.Fatal(err)
		}
		b := x.Bytes()
		f.Add(b[:len(b)-4])
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		b = slices.Clone(b)
		if len(b) >= 12 { // so that the file is taken
			copy(b[8:], index[8:12])
		}
		x, err := seek.Parse(binary.LittleEndian.AppendUint32(b, crc32.ChecksumIEEE(b)))
		if err != nil {
			return
		}
		r, err := x.NewReader(bytes.NewReader(file))
		if err != nil {
			return
		}
		buf := make([]byte, 100)
		for i, p := range x.Parts[:min(len(x.Parts), 5)] {
			r.ReadAt(buf, p.Start)
			for _, pt := range p.Points[:min(len(p.Points), 5)] {
				r.ReadAt(buf, p.Start+pt.Out+int64(i))
			}
		}
	})
}
