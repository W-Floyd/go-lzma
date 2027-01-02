// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/W-Floyd/go-lzma/lzma"
)

func Example() {
	data := []byte(strings.Repeat("LZMA in pure Go. ", 20))
	file, _ := lzma.XZ5_8_5.Preset(6, false).Compress(context.Background(), nil, data)
	back, err := lzma.Decompress(nil, file, 1<<20)
	fmt.Println(len(data), len(file), bytes.Equal(back, data), err)
	// Output: 340 46 true <nil>
}

func ExampleSearch() {
	data := []byte(strings.Repeat("what made this? ", 10000) + "nobody knows")
	file, _ := lzma.Utils(7).Compress(context.Background(), nil, data)

	recipe, plain, err := lzma.Search{}.Find(context.Background(), file, 1<<30)
	if err != nil {
		panic(err)
	}
	again, _ := recipe.Compress(context.Background(), nil, plain)
	fmt.Println(bytes.Equal(again, file))
	// Output: true
}
