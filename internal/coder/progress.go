// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

import "context"

type progressKey struct{}

// WithProgress is lzma.WithProgress.
func WithProgress(ctx context.Context, f func(n int)) context.Context {
	return context.WithValue(ctx, progressKey{}, f)
}

// ProgressOf is what WithProgress was given, or nil.
func ProgressOf(ctx context.Context) func(n int) {
	f, _ := ctx.Value(progressKey{}).(func(n int))
	return f
}
