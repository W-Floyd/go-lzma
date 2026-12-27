// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

var workerNumbers = []int{1, 2, 4, 8}

func with(o Options, workers int) Options {
	o.Workers = workers
	return o
}

// writeIn gives data in pieces.
func writeIn(t *testing.T, s *Stream, data []byte, piece int) {
	t.Helper()
	for len(data) > 0 {
		n := min(piece, len(data))
		if _, err := s.Write(data[:n]); err != nil {
			t.Fatal(err)
		}
		data = data[n:]
	}
}

func TestStreamWorkers(t *testing.T) {
	pieces := []int{1, 4095, 1 << 16, math.MaxInt}
	eachStream(t, func(t *testing.T, o Options, r *lzmatest.RNG, data, want []byte) {
		turn := r.N(4)
		for i, workers := range workerNumbers {
			piece := pieces[(i+turn)%4]
			var out bytes.Buffer
			s := NewStream(&out, with(o, workers))
			writeIn(t, s, data, piece)
			finish(t, s, nil)
			check(t, fmt.Sprintf("%d workers, pieces of %d", workers, piece), out.Bytes(), want)

			// Nothing of a stream that was given up may be in the next one.
			s.Reset(io.Discard)
			writeIn(t, s, data[:r.N(len(data)+1)], pieces[1+r.N(3)])
			out.Reset()
			s.Reset(&out)
			finish(t, s, data)
			check(t, fmt.Sprintf("%d workers after a Reset", workers), out.Bytes(), want)
		}
	})
}

// The last positions must see all bytes behind them, wherever the data end.
func TestStreamWorkersEnds(t *testing.T) {
	for seed := range 10 {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			o, r := randomOptions(seed)
			o.Dict = min(o.Dict, 6000)
			o.Workers = 1 + seed%4
			buf := int(o.Dict) + o.slack() + ahead
			mixed := lzmatest.Mixed(r, buf+3*o.slack())
			var out bytes.Buffer
			s := NewStream(&out, o)
			for name, data := range map[string][]byte{"mixed": mixed, "one byte": make([]byte, len(mixed))} {
				for _, edge := range []int{blockSize, 2 * blockSize, buf - ahead, buf, buf + o.slack()} {
					for _, by := range []int{-coder.MaxMatch - 1, -coder.MaxMatch, -5, -1, 0, 1, 3, coder.MaxMatch, coder.MaxMatch + 1} {
						data := data[:edge+by]
						out.Reset()
						s.Reset(&out)
						finish(t, s, data)
						check(t, fmt.Sprintf("%s: %d%+d", name, edge, by), out.Bytes(), Encode(nil, data, with(o, 0), true, nil))
					}
				}
			}
		})
	}
}

func TestPauseWorkers(t *testing.T) {
	eachStream(t, func(t *testing.T, o Options, r *lzmatest.RNG, data, want []byte) {
		type pause struct {
			at    int64
			out   int
			state []byte
		}
		var targets []int64
		for pos := 0; pos <= len(data); pos += 1 + r.N(9000) {
			targets = append(targets, int64(pos))
		}
		pausesOf := func(o Options, piece int) (all []pause) {
			var out bytes.Buffer
			s := NewStream(&out, o)
			rest := data
			for _, pos := range targets {
				for {
					n, at, ok, err := s.PauseAt(pos, rest[:min(piece, len(rest))])
					if err != nil {
						t.Fatal(err)
					}
					rest = rest[n:]
					if ok {
						state, err := s.State()
						if err != nil {
							t.Fatal(err)
						}
						all = append(all, pause{at, out.Len(), state})
						break
					}
					if len(rest) == 0 {
						break
					}
				}
			}
			finish(t, s, rest)
			check(t, fmt.Sprintf("%d workers with pauses", o.Workers), out.Bytes(), want)
			return all
		}
		serial := pausesOf(o, math.MaxInt)
		for i, workers := range workerNumbers {
			got := pausesOf(with(o, workers), []int{math.MaxInt, 700, 5000, 1 << 16}[i])
			if len(got) != len(serial) {
				t.Fatalf("%d workers: %d pauses, want %d", workers, len(got), len(serial))
			}
			for k, p := range got {
				if q := serial[k]; p.at != q.at || p.out != q.out || !bytes.Equal(p.state, q.state) {
					t.Fatalf("%d workers: paused at %d after %d bytes, want %d after %d, or another state", workers, p.at, p.out, q.at, q.out)
				}
			}
		}
		for _, workers := range []int{0, 3} {
			s := NewStream(nil, with(o, workers))
			for k := r.N(3); k < len(serial); k += 3 {
				p := serial[k]
				var tail bytes.Buffer
				if err := s.Resume(&tail, p.at, p.state, data[max(0, p.at-int64(o.Dict)):p.at]); err != nil {
					t.Fatal(err)
				}
				// Sometimes only to the next pause.
				if k%2 > 0 && k+1 < len(serial) && serial[k+1].at > p.at {
					q := serial[k+1]
					_, at, ok, err := s.PauseAt(q.at, data[p.at:])
					state, err2 := s.State()
					if !ok || err != nil || err2 != nil || at != q.at || !bytes.Equal(state, q.state) {
						t.Fatalf("%d workers: from %d to %d: %v %v %v, or another state", workers, p.at, q.at, at, err, err2)
					}
					check(t, "part", tail.Bytes(), want[p.out:q.out])
					continue
				}
				finish(t, s, data[p.at:])
				check(t, fmt.Sprintf("%d workers from %d", workers, p.at), tail.Bytes(), want[p.out:])
			}
		}
	})
}

// goroutines waits for those that are at their end.
func goroutines(t *testing.T, most int) {
	t.Helper()
	n := 0
	for range 200 {
		if n = runtime.NumGoroutine(); n <= most {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("%d goroutines, %d before", n, most)
}

// It must not run with others, as it counts all goroutines.
func TestStreamWorkersEnd(t *testing.T) {
	data := lzmatest.Mixed(lzmatest.NewRNG(2), 200_000)
	noise := lzmatest.NewRNG(1).Noise(nil, 300_000, 256)
	o := with(usual(), 4)
	before := runtime.NumGoroutine()
	state, at := someState(t, o, data)
	for name, do := range map[string]func(t *testing.T, s *Stream){
		"written":   func(t *testing.T, s *Stream) { s.Write(data) },
		"paused":    func(t *testing.T, s *Stream) { s.PauseAt(30_000, data) },
		"closed":    func(t *testing.T, s *Stream) { finish(t, s, data) },
		"reset":     func(t *testing.T, s *Stream) { s.Write(data); s.Reset(io.Discard) },
		"resumed":   func(t *testing.T, s *Stream) { s.Write(data); s.Resume(io.Discard, at, state, data[:at]) },
		"bad state": func(t *testing.T, s *Stream) { s.Write(data); s.Resume(io.Discard, at, state[1:], data[:at]) },
		"failed": func(t *testing.T, s *Stream) {
			s.Reset(&failing{left: 1})
			if _, err := s.Write(noise); err == nil {
				t.Error("no error")
			}
			// It can be used again.
			var out bytes.Buffer
			s.Reset(&out)
			finish(t, s, data)
			check(t, "after an error", out.Bytes(), Encode(nil, data, usual(), true, nil))
		},
		"panic": func(t *testing.T, s *Stream) {
			defer func() { recover() }()
			s.Reset(nil)
			s.Write(noise)
			t.Error("no panic")
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := runtime.NumGoroutine()
			do(t, NewStream(io.Discard, o))
			goroutines(t, before)
		})
	}
	goroutines(t, before)
}
