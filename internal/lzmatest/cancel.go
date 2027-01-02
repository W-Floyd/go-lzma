// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzmatest

import (
	"context"
	"sync/atomic"
	"testing"
)

// after is canceled once it was asked n times.
type after struct {
	context.Context
	n atomic.Int64
}

func (a *after) Err() error {
	if a.n.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

// Canceled checks that compressors stop when their context is done: before they begin, and while
// they encode, so the data they are given must take more than 1000 packets, or parses.
func Canceled(t *testing.T, all map[string]func(ctx context.Context) ([]byte, error)) {
	t.Helper()
	for name, f := range all {
		for _, n := range []int64{0, 3} {
			ctx := &after{Context: t.Context()}
			ctx.n.Store(n)
			if _, err := f(ctx); err != context.Canceled {
				t.Errorf("%s, canceled when asked %d times: %v", name, n, err)
			}
			if asked := n - ctx.n.Load(); asked > 100 {
				t.Errorf("%s: went on, and asked %d times", name, asked)
			}
		}
	}
}
