// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"context"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

// WithProgress gives a context for Search, Split and Split.Compress, and those of package xz. They
// call f with how many more bytes of the data are compressed, often, and from several goroutines at
// the same time. It changes nothing else.
//
// To split, or to compress what was split, is all of the data once. A search counts what is tried on
// all of the data with liblzma's encoders: it is once for most files, more if several encoders make
// the same, and less if none does.
func WithProgress(ctx context.Context, f func(n int)) context.Context {
	return coder.WithProgress(ctx, f)
}
