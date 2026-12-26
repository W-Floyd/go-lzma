// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"testing"
	"testing/iotest"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

var updateState = flag.Bool("update-state", false, "write testdata/state.bin, which must not change")

// goldenState is the encoder whose state at the first pause from 100000 on is in testdata.
var goldenState = XZ{Props: Props{LC: 2, LP: 0, PB: 1}, DictSize: 1 << 16, Finder: BT4, Nice: 64}

// The format must never change, as states are stored.
func TestGoldenState(t *testing.T) {
	const file = "testdata/state.bin"
	data := lzmatest.Mixed(lzmatest.NewRNG(7), 200000)
	var out bytes.Buffer
	e, err := goldenState.NewEncoder(&out)
	if err != nil {
		t.Fatal(err)
	}
	n, at, ok, err := e.PauseAt(100000, data)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	before := out.Len()
	state, err := e.State()
	if err != nil {
		t.Fatal(err)
	}
	if *updateState {
		if err := os.WriteFile(file, state, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(state, want) {
		t.Error("the state is another one")
	}
	if n := goldenState.StateLen(); n != 10404 || len(want) != n {
		t.Error("StateLen:", n, "file:", len(want))
	}
	if at != goldenAt || before != goldenBefore {
		t.Errorf("paused at %d after %d bytes", at, before)
	}
	if _, err := e.Write(data[n:]); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(out.Bytes())); got != goldenSum {
		t.Error("the output has the sum", got)
	}

	var tail bytes.Buffer
	r, err := goldenState.Resume(&tail, goldenAt, want, data[goldenAt-1<<16:goldenAt])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(r, bytes.NewReader(data[goldenAt:])); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(tail.Bytes(), out.Bytes()[goldenBefore:]) {
		t.Error("another output after Resume")
	}
}

func TestXZEncoderOptions(t *testing.T) {
	bad := goldenState
	bad.Nice = 1
	if _, err := bad.NewEncoder(io.Discard); err != ErrOptions {
		t.Error(err)
	}
	if _, err := bad.Resume(io.Discard, 0, nil, nil); err != ErrOptions {
		t.Error(err)
	}
	if bad.StateLen() != 0 || bad.Memory() != 0 {
		t.Error("bad options have a size")
	}
	if _, err := goldenState.Resume(io.Discard, 0, []byte("?"), nil); err != ErrState {
		t.Error(err)
	}
	if _, err := goldenState.Resume(io.Discard, 5, nil, nil); err != ErrHistory {
		t.Error(err)
	}
}

func TestMemory(t *testing.T) {
	for _, c := range []struct {
		finder Finder
		dict   uint32
		most   int64 // MiB
	}{
		{BT4, 1 << 24, 190}, {BT4, 48 << 20, 510}, {BT2, 1 << 24, 160}, {HC4, 1 << 24, 130}, {HC3, 1 << 12, 2},
	} {
		e := goldenState
		e.Finder, e.DictSize = c.finder, c.dict
		says := e.Memory()
		if says > c.most<<20 {
			t.Errorf("%v %d: %d MiB", c.finder, c.dict, says>>20)
		}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		enc, err := e.NewEncoder(io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		enc.Write(make([]byte, 100000))
		runtime.GC()
		runtime.ReadMemStats(&after)
		is := int64(after.HeapAlloc) - int64(before.HeapAlloc)
		if is > says+says/20 || is < says-says/5 {
			t.Errorf("%v %d: says %d, holds %d", c.finder, c.dict, says, is)
		}
		// The next one needs nothing new.
		data := make([]byte, 100000)
		if n := testing.AllocsPerRun(5, func() { enc.Reset(io.Discard); enc.Write(data); enc.Close() }); n > 1 {
			t.Errorf("%v allocations for a Reset", n)
		}
		runtime.KeepAlive(enc)
	}
}

func TestRawReader(t *testing.T) {
	data := lzmatest.Mixed(lzmatest.NewRNG(3), 150000)
	packed, err := goldenState.CompressRaw(nil, data, true)
	if err != nil {
		t.Fatal(err)
	}
	h := Header{Props: goldenState.Props, DictSize: goldenState.DictSize, Size: -1}
	read := func(b []byte) ([]byte, int64, error) {
		r, err := NewRawReader(iotest.OneByteReader(bytes.NewReader(b)), h)
		if err != nil {
			return nil, 0, err
		}
		out, err := io.ReadAll(r)
		return out, r.Used(), err
	}
	for _, more := range []int{0, 1, 100000} {
		r, err := NewRawReader(bytes.NewReader(append(bytes.Clone(packed), make([]byte, more)...)), h)
		if err != nil {
			t.Fatal(err)
		}
		out, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(out, data) || r.Used() != int64(len(packed)) {
			t.Errorf("%d bytes behind: %v, used %d of %d", more, err, r.Used(), len(packed))
		}
	}
	for _, n := range []int{0, 1, 4, 5, 6, 100, 5000, len(packed) / 2, len(packed) - 6, len(packed) - 5, len(packed) - 1} {
		out, used, err := read(packed[:n])
		if err != io.ErrUnexpectedEOF {
			t.Errorf("cut at %d: %v", n, err)
		}
		if !bytes.HasPrefix(data, out) || used > int64(n) {
			t.Errorf("cut at %d: wrong data, or used %d", n, used)
		}
	}
	for n := range 400 {
		if out, _, err := read(packed[:n]); err != io.ErrUnexpectedEOF || !bytes.HasPrefix(data, out) {
			t.Errorf("cut at %d: %v", n, err)
		}
	}
	b := bytes.Clone(packed)
	b[0] = 1
	if _, _, err := read(b); err != ErrCorrupt {
		t.Error(err)
	}
}

const (
	goldenAt     = 101088
	goldenBefore = 32256
	goldenSum    = "623669643a7cac670ea80015323ea66b4cde8b0ab64d327ca61bbcfb28694386" // of xz 5.8.5 too
)
