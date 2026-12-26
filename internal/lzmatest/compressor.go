// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzmatest

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Compressor is one that reproduces another, which Program, in the directory named
// by the environment variable LZMA_ORACLES, runs when given Args.
type Compressor struct {
	Name     string
	Compress func(dst, src []byte) []byte
	Program  string
	Args     []string // ORACLES in them is that directory
	// Command says that Program is a usual one, that compresses its input to its output.
	Command bool
	// Fresh is for one whose output depends on what was in memory: it runs for each input.
	Fresh bool
}

func (c Compressor) run(in Input) []byte { return c.Compress(nil, in.Data) }

func (c Compressor) ask(t testing.TB, all []Input) [][]byte {
	c.Args = slices.Clone(c.Args)
	for i, a := range c.Args {
		c.Args[i] = strings.ReplaceAll(a, "ORACLES", os.Getenv("LZMA_ORACLES"))
	}
	if c.Command {
		return command(t, all, filepath.Join(os.Getenv("LZMA_ORACLES"), c.Program), c.Args...)
	}
	if c.Fresh {
		var outs [][]byte
		for i := range all {
			outs = append(outs, oracle(t, all[i:i+1], filepath.Join(os.Getenv("LZMA_ORACLES"), c.Program), c.Args...)...)
		}
		return outs
	}
	return oracle(t, all, filepath.Join(os.Getenv("LZMA_ORACLES"), c.Program), c.Args...)
}

// sums has the start of the SHA-256 of all outputs for each kind of input.
func sums(all []Input, outs func(i int) []byte) (names, sums []string) {
	for i := 0; i < len(all); {
		h := sha256.New()
		kind := all[i].kind()
		for ; i < len(all) && all[i].kind() == kind; i++ {
			out := outs(i)
			fmt.Fprintln(h, len(out))
			h.Write(out)
		}
		names = append(names, kind)
		sums = append(sums, fmt.Sprintf("%x", h.Sum(nil)[:5]))
	}
	return names, sums
}

func (in Input) kind() string {
	kind, _, _ := strings.Cut(in.Name, "-")
	return kind
}

// Golden checks the compressors against a file with a line for each: its name, and
// sums of what the original writes. In short mode it checks only some of them. The inputs
// must be sorted by kind. A line "=name"
// has the sums of the line of that name. With update it first makes the file.
func Golden(t *testing.T, compressors []Compressor, all []Input, file string, update bool) {
	if update {
		var b strings.Builder
		names := map[string]string{}
		lines := make([]string, len(compressors))
		var wg sync.WaitGroup
		slots := make(chan bool, 8)
		for i, c := range compressors {
			slots <- true
			wg.Go(func() {
				defer func() { <-slots }()
				outs := c.ask(t, all)
				_, all := sums(all, func(i int) []byte { return outs[i] })
				lines[i] = strings.Join(all, " ")
			})
		}
		wg.Wait()
		for i, c := range compressors {
			line := lines[i]
			if same, ok := names[line]; ok {
				line = "=" + same
			} else {
				names[line] = c.Name
			}
			fmt.Fprintln(&b, c.Name, line)
		}
		if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	golden, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{}
	for line := range strings.Lines(string(golden)) {
		f := strings.Fields(line)
		if strings.HasPrefix(f[1], "=") {
			want[f[0]] = want[f[1][1:]]
			continue
		}
		want[f[0]] = f[1:]
	}
	if len(want) != len(compressors) {
		t.Errorf("%d golden lines for %d compressors", len(want), len(compressors))
	}
	for i, c := range compressors {
		if testing.Short() && i%8 > 0 {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			names, got := sums(all, func(i int) []byte { return c.run(all[i]) })
			want := want[c.Name]
			if len(want) != len(got) {
				t.Fatalf("%d sums for %d kinds", len(want), len(got))
			}
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("%s differs", names[i])
				}
			}
		})
	}
}

// Group is a set of inputs that go to one run of an oracle.
type Group struct {
	Name string
	All  []Input
}

// Compare compares each compressor with the original on groups of inputs. It skips
// if LZMA_ORACLES is not set.
func Compare(t *testing.T, compressors []Compressor, groups func(seed, seeds int) []Group) {
	if os.Getenv("LZMA_ORACLES") == "" {
		t.Skip("LZMA_ORACLES is not set")
	}
	all := groups(number("LZMA_SEED", 1000), number("LZMA_SEEDS", 1))
	for _, c := range compressors {
		for _, g := range all {
			t.Run(c.Name+"/"+g.Name, func(t *testing.T) {
				t.Parallel()
				wrong := 0
				for i, want := range c.ask(t, g.All) {
					if got := c.run(g.All[i]); !bytes.Equal(got, want) {
						if wrong++; wrong <= 3 {
							at := 0
							for at < min(len(got), len(want)) && got[at] == want[at] {
								at++
							}
							t.Errorf("%s: differs at %d of %d, length %d", g.All[i].Name, at, len(want), len(got))
						}
					}
				}
				t.Logf("%d cases, %d wrong", len(g.All), wrong)
			})
		}
	}
}

func number(name string, otherwise int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return otherwise
}

// UpTo is 0 to n-1.
func UpTo(n int) []int {
	all := make([]int, n)
	for i := range all {
		all[i] = i
	}
	return all
}

// GoldenInputs are few, as each is compressed by every release.
func GoldenInputs() []Input {
	return Generate([]int{0, 1, 2, 3, 4, 5, 6, 8, 13, 20, 40, 300, 4097, 30000, 70001}, 0, 1)
}

// Groups has inputs for comparisons with the originals.
func Groups(seed, seeds int) []Group {
	return []Group{
		{"tiny", Tiny(map[int]int{2: 10, 3: 6})},
		{"small", Generate(UpTo(150), seed, seeds)},
		{"pages", Generate([]int{1000, 4096, 5001}, seed, 3*seeds)},
		{"edges", Generate([]int{65535, 65536, 65537}, seed, seeds)},
		{"large", Generate([]int{17000, 200000}, seed, seeds)},
		{"huge", []Input{
			{Name: "mixed-2500000", Data: Mixed(NewRNG(seed), 2500000)},
			{Name: "words-1500000", Data: Words(NewRNG(seed), 1500000)},
			{Name: "constant-4300000", Data: make([]byte, 4300000)},
			{Name: "noise-300000", Data: NewRNG(seed).Noise(nil, 300000, 256)},
		}},
		{"real", Real()},
	}
}

// Real has a program and source code, from Go itself.
func Real() []Input {
	root := runtime.GOROOT()
	program, _ := os.ReadFile(filepath.Join(root, "bin", "go"))
	if len(program) > 5<<20 {
		program = program[1<<20 : 5<<20]
	}
	var source []byte
	names, _ := filepath.Glob(filepath.Join(root, "src", "net", "http", "*.go"))
	for _, name := range names {
		b, _ := os.ReadFile(name)
		source = append(source, b...)
	}
	return []Input{{Name: "program", Data: program}, {Name: "source", Data: source}}
}
