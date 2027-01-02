// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"flag"
	"math"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if math.MaxInt == math.MaxInt32 {
		// As in Search: several encoders at a time may not fit. -parallel says otherwise.
		flag.Set("test.parallel", "1")
	}
	os.Exit(m.Run())
}
