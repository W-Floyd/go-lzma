// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func BenchmarkDecode(b *testing.B) {
	name := filepath.Join(runtime.GOROOT(), "bin", "go")
	info, err := os.Stat(name)
	if err != nil {
		b.Skip(err)
	}
	packed, err := exec.Command("xz", "--format=lzma", "-0", "-c", name).Output()
	if err != nil {
		b.Skip(err)
	}
	size := int(info.Size())
	p, _ := ParseProps(packed[0])
	d := &Decoder{Dict: 1 << 28, W: make([]byte, 0, size)}
	b.SetBytes(int64(size))
	for b.Loop() {
		d.W, d.Pos = d.W[:0], 0
		d.Reset(p)
		d.SetBytes(packed[13:])
		if err := d.Begin(); err != nil {
			b.Fatal(err)
		}
		if err := d.Run(size); err != nil {
			b.Fatal(err)
		}
	}
}
