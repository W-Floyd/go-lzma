// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzmatest

import (
	"bytes"
	"errors"
	"io"
	"runtime"
	"slices"
	"testing"
	"testing/iotest"
	"time"
)

var errBroken = errors.New("broken")

// SameRead checks that two readers give the same data, and then the same error. If reading the
// input fails, the parallel one may give more, as a decoder alone wants to look a bit ahead.
func SameRead(t testing.TB, what string, file []byte, serial, parallel func(io.Reader) io.Reader) {
	t.Helper()
	for name, in := range map[string]func() io.Reader{
		"all":  func() io.Reader { return bytes.NewReader(file) },
		"half": func() io.Reader { return iotest.HalfReader(bytes.NewReader(file)) },
		"broken": func() io.Reader {
			return io.MultiReader(bytes.NewReader(file[:len(file)*2/3]), iotest.ErrReader(errBroken))
		},
	} {
		want, wantErr := io.ReadAll(serial(in()))
		got, err := io.ReadAll(parallel(in()))
		same := bytes.Equal(got, want) || name == "broken" && bytes.HasPrefix(got, want)
		if !same || err != wantErr {
			t.Errorf("%s, %s: %d bytes and %v, but with workers %d bytes and %v", what, name, len(want), wantErr, len(got), err)
		}
	}
}

// Damage changes a file in one of several ways.
func Damage(r *RNG, file []byte, i int) []byte {
	b := slices.Clone(file)
	switch at := r.N(len(b)); i % 6 {
	case 0:
		return b[:at]
	case 1:
		b[at] ^= 1 << r.N(8)
	case 2:
		b[r.N(min(60, len(b)))] ^= 1 << r.N(8)
	case 3:
		b[len(b)-1-r.N(min(60, len(b)))] ^= 1 << r.N(8)
	case 4:
		return slices.Delete(b, at, min(at+1+r.N(9), len(b)))
	case 5:
		return slices.Insert(b, at, r.Noise(nil, 1+r.N(9), 256)...)
	}
	return b
}

// NoGoroutines checks that those of f end. It must not run with other tests.
func NoGoroutines(t *testing.T, f func()) {
	t.Helper()
	before := runtime.NumGoroutine()
	f()
	n := 0
	for range 400 {
		if n = runtime.NumGoroutine(); n <= before {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("%d goroutines, %d before", n, before)
}
