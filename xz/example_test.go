// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xz_test

import (
	"bytes"
	"context"
	"fmt"

	"github.com/W-Floyd/go-lzma/lzma"
	"github.com/W-Floyd/go-lzma/xz"
)

func ExampleSearch() {
	var data []byte
	for i := range 20000 {
		data = fmt.Appendf(data, "%d squared is %d\n", i, i*i)
	}
	file, _ := xz.New(lzma.XZ5_8_5, 9, true).Compress(context.Background(), nil, data)

	recipe, plain, err := xz.Search{}.Find(context.Background(), file)
	if err != nil {
		panic(err)
	}
	again, _ := recipe.Compress(context.Background(), nil, plain)
	fmt.Println(recipe, bytes.Equal(again, file))
	// Output: xz 5.8.5 -9e true
}
