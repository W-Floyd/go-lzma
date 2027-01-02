// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package sdk

import "sync"

// tables are main tables. They may take hundreds of MiB, even for little data, and without reuse
// a busy system allocates them faster than it collects them: on 32 bits, until out of memory.
var tables sync.Pool

// newTable has n zeros.
func newTable(n int) []uint32 {
	// One that is too small is dropped, so that those kept come to be large enough for all.
	if t, ok := tables.Get().(*[]uint32); ok && cap(*t) >= n {
		s := (*t)[:n]
		clear(s)
		return s
	}
	return make([]uint32, n)
}

// freeTable takes one from newTable, which must not be used after that.
func freeTable(t []uint32) { tables.Put(&t) }
