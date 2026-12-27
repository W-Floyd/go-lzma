// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"bytes"
	"context"
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/coder"
	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

func TestPlaces(t *testing.T) {
	ctx := context.Background()
	seeds := 40
	if testing.Short() {
		seeds = 10
	}
	var ahead, resets atomic.Int64
	t.Cleanup(func() {
		if ahead.Load() == 0 || resets.Load() == 0 {
			t.Errorf("%d places with something ahead, %d resets", ahead.Load(), resets.Load())
		}
	})
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			o, r := randomOptions(seed)
			// LZMA2 has places only between chunks, so it needs more data, and noise.
			noise := r.Noise(nil, 200_000, 256)
			long := append(append(append(noise, lzmatest.Mixed(r, 300_000)...), noise[:90_000]...), lzmatest.Words(r, 100_000)...)
			inputs := append(streamInputs(seed), lzmatest.Input{Name: "long", Data: long})
			for _, in := range inputs {
				for _, k := range []Kind{{}, {Marker: true}, {LZMA2: true}} {
					var want []byte
					if k.LZMA2 {
						want = Encode2(nil, in.Data, o, nil)
					} else {
						want = Encode(nil, in.Data, o, k.Marker, nil)
					}
					o := o
					o.Workers = r.N(5)
					got, places, err := EncodePlaces(ctx, in.Data, o, k, 1+len(in.Data)/40+r.N(len(in.Data)/8+1))
					if err != nil {
						t.Fatal(err)
					}
					check(t, in.Name+" with places", got, want)
					for i := range places {
						p := &places[i]
						if p.Ahead > 0 {
							ahead.Add(1)
						}
						if p.Reset {
							resets.Add(1)
						}
						to, end := (*Place)(nil), len(want)
						if i+1 < len(places) && i%3 > 0 {
							to, end = &places[i+1], int(places[i+1].Out)
						}
						got, err := EncodePart(ctx, []byte("before"), in.Data, o, k, p, to)
						if err != nil {
							t.Fatalf("%s %v: place at %d: %v", in.Name, k, p.Pos, err)
						}
						check(t, fmt.Sprintf("%s %v from %d", in.Name, k, p.Pos), got, append([]byte("before"), want[p.Out:end]...))
					}
				}
			}
		})
	}
}

// The caller may change the data when an encoder is done, also if it gave up.
func TestWorkersEnd(t *testing.T) {
	data := lzmatest.Mixed(lzmatest.NewRNG(1), 100_000)
	o := usual()
	o.Workers = 4
	want := Encode(nil, data, o, true, nil)
	_, places, err := EncodePlaces(context.Background(), data, o, Kind{}, 40_000)
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, do := range map[string]func(data []byte){
		"all":         func(data []byte) { Encode(nil, data, o, true, nil) },
		"wrong LZMA":  func(data []byte) { Encode(nil, data, o, true, &coder.Target{Want: want[:100]}) },
		"wrong LZMA2": func(data []byte) { Encode2(nil, data, o, &coder.Target{Want: want}) },
		"canceled":    func(data []byte) { EncodePlaces(canceled, data, o, Kind{}, 1000) },
		"part":        func(data []byte) { EncodePart(context.Background(), nil, data, o, Kind{}, nil, &places[0]) },
		"wrong place": func(data []byte) { EncodePart(context.Background(), nil, data, o, Kind{}, &Place{Pos: 9}, nil) },
	} {
		before := runtime.NumGoroutine()
		for range 5 {
			data := bytes.Clone(data)
			do(data)
			clear(data) // for the race detector
		}
		if n := runtime.NumGoroutine(); n > before {
			t.Errorf("%s: %d goroutines, %d before", name, n, before)
		}
	}
}

// Packets that do not fit the data must be refused, not coded.
func TestWrongPackets(t *testing.T) {
	ctx := context.Background()
	data := append(bytes.Repeat([]byte("abcdefgh"), 1000), lzmatest.Words(lzmatest.NewRNG(1), 20000)...)
	o := usual()
	_, places, err := EncodePlaces(ctx, data, o, Kind{}, 9000)
	if err != nil || len(places) == 0 {
		t.Fatal(places, err)
	}
	good := places[0]
	for name, change := range map[string]func(p *Place){
		"position 0":      func(p *Place) { p.Pos = 0 },
		"position -1":     func(p *Place) { p.Pos = -1 },
		"behind the end":  func(p *Place) { p.Pos = int64(len(data)) + 1 },
		"ahead -1":        func(p *Place) { p.Ahead = -1 },
		"too far ahead":   func(p *Place) { p.Ahead = MostAhead + 1 },
		"nothing ahead":   func(p *Place) { p.Ahead, p.Packets = 300, nil },
		"empty packet":    func(p *Place) { p.Ahead, p.Packets = 1, []coder.Packet{{Kind: coder.Literal}} },
		"long literal":    func(p *Place) { p.Ahead, p.Packets = 2, []coder.Packet{{Kind: coder.Literal, Len: 2}} },
		"short match":     func(p *Place) { p.Ahead, p.Packets = 1, []coder.Packet{{Kind: coder.Match, Len: 1}} },
		"long match":      func(p *Place) { p.Ahead, p.Packets = 274, []coder.Packet{{Kind: coder.Match, Len: 274}} },
		"wrong match":     func(p *Place) { p.Ahead, p.Packets = 200, []coder.Packet{{Kind: coder.Match, Dist: 7, Len: 200}} },
		"far match":       func(p *Place) { p.Ahead, p.Packets = 2, []coder.Packet{{Kind: coder.Match, Dist: 1 << 16, Len: 2}} },
		"before the data": func(p *Place) { p.Ahead, p.Packets = 2, []coder.Packet{{Kind: coder.Match, Dist: 60000, Len: 2}} },
		"wrong rep":       func(p *Place) { p.Ahead, p.Packets = 200, []coder.Packet{{Kind: coder.Rep3, Len: 200}} },
		"end marker":      func(p *Place) { p.Ahead, p.Packets = 2, []coder.Packet{{Kind: coder.End, Len: 2}} },
		"reset and more":  func(p *Place) { p.Reset, p.Ahead = true, 1 },
		"no state":        func(p *Place) { p.State = nil },
	} {
		p := good
		change(&p)
		if _, err := EncodePart(ctx, nil, data, o, Kind{}, &p, nil); err != ErrState {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := EncodePart(ctx, nil, data, o, Kind{}, &good, &Place{Pos: good.Pos - 1}); err != ErrState {
		t.Error("backward:", err)
	}
	o.Normal = false
	_, places, _ = EncodePlaces(ctx, data, o, Kind{}, 9000)
	places[0].Packets = []coder.Packet{literal}
	places[0].Ahead = 1
	if _, err := EncodePart(ctx, nil, data, o, Kind{}, &places[0], nil); err != ErrState {
		t.Error("packets in fast mode:", err)
	}
}
