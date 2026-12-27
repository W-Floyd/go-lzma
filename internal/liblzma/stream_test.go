// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"slices"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

// The window must move often, for tests to see that it keeps enough.
func init() { minSlack = 50 }

// The same for Workers: goroutines must meet often.
func init() { blockSize = 600 }

// randomOptions has all finders and modes with the seeds 0 to 9.
func randomOptions(seed int) (o Options, r *lzmatest.RNG) {
	r = lzmatest.NewRNG(seed)
	o = Options{
		Props:  coder.Props{LC: r.N(5), PB: r.N(5)},
		Dict:   uint32([]int{4096, 4097, 6000, 1 << 14, 50000, 1 << 20}[r.N(6)]),
		Normal: seed%2 == 0,
		Finder: HC3 + Finder(seed/2%5),
		Depth:  1 + r.N(60),
	}
	o.Props.LP = r.N(5 - o.Props.LC)
	o.Nice = max(o.Finder.Hashed(), []int{2, 8, 32, 64, 128, 273}[r.N(6)]+r.N(3)-2)
	return o, r
}

// streamInputs are larger than most dictionaries of randomOptions.
func streamInputs(seed int) []lzmatest.Input {
	r := lzmatest.NewRNG(seed)
	// Matches as far away as they can be, not too long for a search at every few bytes.
	o, _ := randomOptions(seed)
	far := r.Noise(nil, int(min(o.Dict, 50000)), 256)
	for size := len(far) + 40000; len(far) < size; {
		far = lzmatest.CopyBack(far, int(min(o.Dict, 50000)), 1+r.N(40))
		far = r.Noise(far, r.N(3), 256)
	}
	return []lzmatest.Input{
		{Name: "far", Data: far},
		{Name: "mixed", Data: lzmatest.Mixed(r, 90000)},
		{Name: "words", Data: lzmatest.Words(r, 60000)},
		{Name: "zeros", Data: make([]byte, 120000)},
		{Name: "noise", Data: r.Noise(nil, 40000, 256)},
		{Name: "short", Data: lzmatest.Mixed(r, r.N(9000))},
		{Name: "empty"},
	}
}

func eachStream(t *testing.T, do func(t *testing.T, o Options, r *lzmatest.RNG, data, want []byte)) {
	seeds := 40
	if testing.Short() {
		seeds = 10
	}
	for seed := range seeds {
		for _, in := range streamInputs(seed) {
			t.Run(fmt.Sprintf("%d-%s", seed, in.Name), func(t *testing.T) {
				t.Parallel()
				o, r := randomOptions(seed)
				do(t, o, r, in.Data, Encode(nil, in.Data, o, true, nil))
			})
		}
	}
}

func check(t *testing.T, what string, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Fatalf("%s: %d bytes, want %d, same up to %d", what, len(got), len(want), coder.Same(got, want))
	}
}

func finish(t *testing.T, s *Stream, rest []byte) {
	t.Helper()
	if _, err := s.Write(rest); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStream(t *testing.T) {
	eachStream(t, func(t *testing.T, o Options, r *lzmatest.RNG, data, want []byte) {
		var out bytes.Buffer
		s := NewStream(&out, o)
		for _, most := range []int{1, 100, 30000, 1 << 20} {
			out.Reset()
			s.Reset(&out)
			for rest := data; len(rest) > 0; {
				n := min(1+r.N(most), len(rest))
				if _, err := s.Write(rest[:n]); err != nil {
					t.Fatal(err)
				}
				rest = rest[n:]
			}
			finish(t, s, nil)
			check(t, fmt.Sprint("pieces up to ", most), out.Bytes(), want)
		}
	})
}

func TestPause(t *testing.T) {
	eachStream(t, func(t *testing.T, o Options, r *lzmatest.RNG, data, want []byte) {
		type pause struct {
			at    int64
			out   int
			state []byte
		}
		var pauses []pause
		var out bytes.Buffer
		s := NewStream(&out, o)
		rest := data
		last := int64(-1)
		for pos := int64(0); ; pos = last + 1 + int64(r.N(8000)) {
			n, at, ok, err := s.PauseAt(pos, rest)
			if err != nil {
				t.Fatal(err)
			}
			rest = rest[n:]
			if !ok {
				if pos+2*ahead < int64(len(data)) {
					t.Fatalf("no pause from %d on", pos)
				}
				break
			}
			if at < pos || at <= last || at > pos+2*ahead {
				t.Fatalf("paused at %d, wanted %d after %d", at, pos, last)
			}
			last = at
			state, err := s.State()
			if err != nil || len(state) != o.StateLen() {
				t.Fatal(len(state), o.StateLen(), err)
			}
			pauses = append(pauses, pause{at, out.Len(), state})
		}
		finish(t, s, rest)
		check(t, "with pauses", out.Bytes(), want)

		again := NewStream(nil, o)
		for _, p := range pauses {
			var tail bytes.Buffer
			history := data[max(0, p.at-int64(o.Dict)):p.at]
			if err := again.Resume(&tail, p.at, p.state, history); err != nil {
				t.Fatal(err)
			}
			if state, err := again.State(); err != nil || !bytes.Equal(state, p.state) {
				t.Fatal("another state after Resume", err)
			}
			// A state from a resumed encoder must be as good.
			rest := data[p.at:]
			if n, at, ok, err := again.PauseAt(p.at+1+int64(r.N(3000)), rest); err != nil {
				t.Fatal(err)
			} else if rest = rest[n:]; ok {
				for _, q := range pauses {
					if q.at == at {
						if state, _ := again.State(); !bytes.Equal(state, q.state) {
							t.Fatalf("the state at %d depends on where it began", at)
						}
					}
				}
			}
			finish(t, again, rest)
			check(t, fmt.Sprint("resumed at ", p.at), tail.Bytes(), want[p.out:])
		}
	})
}

// What the queue finds must not depend on where the data end for now.
func TestQueue(t *testing.T) {
	for seed := range 10 {
		o, r := randomOptions(seed)
		for _, in := range streamInputs(seed) {
			all, part := newQueue(in.Data, o, int(o.Dict)+1), newQueue(nil, o, int(o.Dict)+1)
			part.final = false
			for all.pos+coder.MaxMatch < len(in.Data) {
				part.data = in.Data[:max(len(part.data), min(len(in.Data), all.pos+coder.MaxMatch+r.N(100)))]
				want, longest := all.find()
				got, longest2 := part.find()
				if !slices.Equal(got, want) || longest != longest2 {
					t.Fatalf("%d-%s: at %d: %v, want %v", seed, in.Name, all.pos-1, got, want)
				}
			}
		}
	}
}

// It must not run with others, as it changes rebaseAt.
func TestRebase(t *testing.T) {
	defer func(old uint32) { rebaseAt = old }(rebaseAt)
	for seed := range 10 {
		o, _ := randomOptions(seed)
		o.Dict = 4096
		for _, in := range streamInputs(seed) {
			rebaseAt = math.MaxUint32
			want := Encode(nil, in.Data, o, true, nil)
			for _, at := range []uint32{8200, 9001, 20000} {
				rebaseAt = at
				var out bytes.Buffer
				s := NewStream(&out, o)
				ahead := NewStream(&out, with(o, 3))
				for range 3 {
					for _, s := range []*Stream{s, ahead} {
						out.Reset()
						s.Reset(&out)
						finish(t, s, in.Data)
						check(t, in.Name, out.Bytes(), want)
					}
				}
				for _, workers := range []int{0, 3} {
					o := o
					o.Workers = workers
					check(t, fmt.Sprint(in.Name, " at once ", workers), Encode(nil, in.Data, o, true, nil), want)
				}
			}
		}
	}
}

func TestFarPosition(t *testing.T) {
	o := Options{coder.Props{LC: 1, LP: 2, PB: 3}, 4096, true, BT4, 32, 20, false, false, 0}
	data := lzmatest.Mixed(lzmatest.NewRNG(1), 60000)
	run := func(add int64) []byte {
		var out bytes.Buffer
		s := NewStream(&out, o)
		n, at, ok, err := s.PauseAt(5000, data)
		if !ok || err != nil {
			t.Fatal(n, ok, err)
		}
		state, err := s.State()
		if err != nil {
			t.Fatal(err)
		}
		binary.LittleEndian.PutUint64(state[8:], uint64(at+add))
		seal(state)
		out.Reset()
		if err := s.Resume(&out, at+add, state, data[at-4096:at]); err != nil {
			t.Fatal(err)
		}
		finish(t, s, data[at:])
		if s.Position() != int64(len(data))+add {
			t.Fatal(s.Position())
		}
		return out.Bytes()
	}
	// The contexts have at most 4 bits of the position.
	want := run(0)
	for _, add := range []int64{1<<32 - 30000, 1 << 32, 5 << 32} {
		check(t, fmt.Sprint(add), run(add&^15), want)
	}
}

func seal(state []byte) {
	n := len(state) - 4
	binary.LittleEndian.PutUint32(state[n:], crc32.ChecksumIEEE(state[:n]))
}

func someState(t testing.TB, o Options, data []byte) (state []byte, at int64) {
	s := NewStream(new(bytes.Buffer), o)
	_, at, ok, err := s.PauseAt(5000, data)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	if state, err = s.State(); err != nil {
		t.Fatal(err)
	}
	return state, at
}

func TestDamagedState(t *testing.T) {
	data := lzmatest.Mixed(lzmatest.NewRNG(5), 12000)
	for seed := range 10 {
		o, r := randomOptions(seed)
		o.Workers = seed % 3
		state, at := someState(t, o, data)
		s := NewStream(nil, o)
		history := data[max(0, at-int64(o.Dict)):at]
		try := func(b []byte, pos int64, history []byte) error {
			var out bytes.Buffer
			err := s.Resume(&out, pos, b, history)
			if err != nil {
				if _, werr := s.Write(data); werr != err {
					t.Fatal("goes on after an error:", werr)
				}
				return err
			}
			finish(t, s, data[at:])
			return nil
		}
		for n := range len(state) {
			if n%97 == 0 && try(state[:n], at, history) != ErrState {
				t.Fatal("took a short state")
			}
		}
		for i := range 300 {
			b := bytes.Clone(state)
			b[r.N(len(b))] ^= byte(1 + r.N(255))
			if try(b, at, history) != ErrState {
				t.Fatal("took a damaged state")
			}
			// With a right sum, the other checks have to do.
			if i%2 == 0 {
				b[r.N(stateHeader)] = byte(r.N(256))
			}
			seal(b)
			try(b, at, history)
		}
		le := binary.LittleEndian
		for name, change := range map[string]func(b []byte){
			"version":        func(b []byte) { b[0] = 2 },
			"props":          func(b []byte) { b[1]++ },
			"mode":           func(b []byte) { b[2] ^= 1 },
			"state":          func(b []byte) { b[3] = 12 },
			"nice":           func(b []byte) { b[4]++ },
			"matches":        func(b []byte) { b[6] = 129 },
			"far matches":    func(b []byte) { b[7] = 17 },
			"position":       func(b []byte) { b[8]++ },
			"rep at history": func(b []byte) { le.PutUint32(b[16:], uint32(len(history))) },
			"rep 4 far":      func(b []byte) { le.PutUint32(b[28:], 1<<32-1) },
			"low":            func(b []byte) { le.PutUint64(b[32:], 1<<33) },
			"no range":       func(b []byte) { le.PutUint32(b[40:], 0) },
			"range":          func(b []byte) { le.PutUint32(b[40:], 1<<17-1) },
			"none held":      func(b []byte) { le.PutUint32(b[44:], 0) },
			"held":           func(b []byte) { le.PutUint32(b[44:], 1<<16+1) },
			"probability 0":  func(b []byte) { le.PutUint16(b[50:], 0) },
			"probability 1":  func(b []byte) { le.PutUint16(b[50:], 2048) },
			"last":           func(b []byte) { le.PutUint16(b[len(b)-6:], 4096) },
		} {
			b := bytes.Clone(state)
			change(b)
			seal(b)
			if err := try(b, at, history); err != ErrState {
				t.Errorf("%d: %s: %v", seed, name, err)
			}
		}
		for _, h := range [][]byte{nil, history[1:], data[:len(history)+1]} {
			if err := try(state, at, h); err != ErrHistory {
				t.Errorf("history of %d: %v", len(h), err)
			}
		}
		if err := try(state, -1, nil); err != ErrHistory {
			t.Error("position -1:", err)
		}
		if err := try(state, at, history); err != nil {
			t.Error(err)
		}
	}
	// Nothing is before position 0.
	o := usual()
	s := NewStream(new(bytes.Buffer), o)
	s.PauseAt(0, nil)
	state, err := s.State()
	if err != nil {
		t.Fatal(err)
	}
	state[3] = 7
	seal(state)
	if err := s.Resume(nil, 0, state, nil); err != ErrState {
		t.Error("a match before the start:", err)
	}
}

func usual() Options {
	return Options{coder.Props{LC: 2, LP: 0, PB: 1}, 1 << 16, true, BT4, 64, 48, false, false, 0}
}

func FuzzState(f *testing.F) {
	data := lzmatest.Mixed(lzmatest.NewRNG(5), 12000)
	for seed := range 10 {
		o, _ := randomOptions(seed)
		state, _ := someState(f, o, data)
		f.Add(seed, state)
	}
	f.Fuzz(func(t *testing.T, seed int, state []byte) {
		o, _ := randomOptions(seed & 0xff)
		o.Workers = seed >> 8 & 3
		if len(state) < stateHeader+4 {
			return
		}
		pos := int64(binary.LittleEndian.Uint64(state[8:]) >> 1)
		binary.LittleEndian.PutUint64(state[8:], uint64(pos))
		seal(state)
		s := NewStream(new(bytes.Buffer), o)
		if s.Resume(new(bytes.Buffer), pos, state, make([]byte, min(pos, int64(o.Dict)))) != nil {
			return
		}
		finish(t, s, data)
	})
}

type failing struct{ left int }

func (f *failing) Write(p []byte) (int, error) {
	if f.left--; f.left < 0 {
		return 0, fmt.Errorf("full")
	}
	return len(p), nil
}

func TestStreamErrors(t *testing.T) {
	data := lzmatest.NewRNG(1).Noise(nil, 300000, 256)
	var s *Stream
	for left := range 3 {
		s = NewStream(&failing{left: left}, usual())
		if _, err := s.Write(data); err == nil || err.Error() != "full" {
			t.Error(err)
		}
	}
	if err := s.Close(); err == nil {
		t.Error("closed after an error")
	}
	s.Reset(new(bytes.Buffer))
	r := s.e.RangeEncoder.State()
	r.Held = 1<<16 + 1
	s.e.SetState(r)
	if _, err := s.State(); err != ErrPause {
		t.Error("a state that cannot be resumed:", err)
	}
	s.Reset(new(bytes.Buffer))
	if _, err := s.Write(data[:100000]); err != nil {
		t.Error(err)
	}
	finish(t, s, nil)
	if _, err := s.Write(data); err != ErrClosed {
		t.Error(err)
	}
	if _, err := s.State(); err != ErrClosed {
		t.Error(err)
	}
	if err := s.Close(); err != nil {
		t.Error(err)
	}
}
