// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"bytes"
	"encoding/hex"
	"io"
	"strings"
	"testing"
)

// Streams made by hand: 0 bytes without and with an end marker.
func TestReaderEdges(t *testing.T) {
	const zeros = "0000000000"
	for _, c := range []struct {
		name, file string
		err        error
	}{
		{"empty", "5d00001000" + "0000000000000000" + zeros, nil},
		{"empty, any dictionary", "5d01000000" + "0000000000000000" + zeros, nil},
		{"short header", "5d000010", ErrCorrupt},
		{"wrong properties", "e100001000" + "0000000000000000" + zeros, ErrCorrupt},
		{"negative size", "5d00001000" + "feffffffffffffff" + zeros, ErrCorrupt},
		{"first byte not 0", "5d00001000" + "0000000000000000" + "0100000000", ErrCorrupt},
		{"code not 0", "5d00001000" + "0000000000000000" + "0000000001" + "0000000000", ErrCorrupt},
		{"cut", "5d00001000" + "0000000000000000" + "00000000", io.ErrUnexpectedEOF},
		{"no marker", "5d00001000" + "ffffffffffffffff" + zeros, io.ErrUnexpectedEOF},
		{"larger than allowed", "5d00001000" + "0000000001000000" + zeros, ErrTooLarge},
	} {
		b, err := hex.DecodeString(strings.ReplaceAll(c.file, " ", ""))
		if err != nil {
			t.Fatal(err)
		}
		if out, err := Decompress(nil, b, 1000); err != c.err || c.err == nil && len(out) != 0 {
			t.Errorf("%s: %d bytes, %v", c.name, len(out), err)
		}
	}
}

func FuzzReader(f *testing.F) {
	f.Add(append(Header{Props: Props{3, 0, 2}, DictSize: 1 << 16, Size: -1}.Append(nil), 0, 0, 0, 0, 0, 0, 0, 0))
	f.Fuzz(func(t *testing.T, b []byte) {
		const limit = 1 << 18
		want, wantErr := Decompress(nil, b, limit)
		if wantErr == ErrTooLarge {
			return
		}
		r, err := NewReader(bytes.NewReader(b))
		var got []byte
		if err == nil {
			got, err = io.ReadAll(r)
		}
		if (err == nil) != (wantErr == nil) || err == nil && !bytes.Equal(got, want) {
			t.Fatalf("%d bytes, %v; %d bytes, %v", len(got), err, len(want), wantErr)
		}
	})
}
