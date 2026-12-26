// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzmatest

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// oracle gives all inputs to one run of a program that reads and answers records.
func oracle(t testing.TB, all []Input, name string, args ...string) [][]byte {
	t.Helper()
	cmd := exec.Command(name, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		w := bufio.NewWriter(stdin)
		for _, in := range all {
			binary.Write(w, binary.LittleEndian, uint32(len(in.Data)))
			w.Write(in.Data)
		}
		w.Flush()
		stdin.Close()
	}()
	r := bufio.NewReader(stdout)
	outs := make([][]byte, len(all))
	for i := range outs {
		if outs[i], err = Record(r); err != nil {
			t.Fatalf("answer %d of the oracle: %v", i, err)
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	return outs
}

// command runs a program for each input. IN and OUT in args are files.
func command(t testing.TB, all []Input, name string, args ...string) [][]byte {
	t.Helper()
	outs := make([][]byte, len(all))
	for i, in := range all {
		args := slices.Clone(args)
		dir := t.TempDir()
		at := map[string]string{"IN": filepath.Join(dir, "in"), "OUT": filepath.Join(dir, "out")}
		if slices.Contains(args, "IN") {
			if err := os.WriteFile(at["IN"], in.Data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		toFile := slices.Contains(args, "OUT")
		for i, a := range args {
			if file, ok := at[a]; ok {
				args[i] = file
			}
		}
		cmd := exec.Command(name, args...)
		cmd.Env = []string{} // no XZ_OPT and the like
		cmd.Stdin = bytes.NewReader(in.Data)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		var err error
		if outs[i], err = cmd.Output(); err != nil {
			t.Fatalf("%s %q: %v, %s", name, args, err, stderr.Bytes())
		}
		if toFile {
			if outs[i], err = os.ReadFile(at["OUT"]); err != nil {
				t.Fatal(err)
			}
		}
	}
	return outs
}

// Record reads [u32le n][n bytes].
func Record(r io.Reader) ([]byte, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}
