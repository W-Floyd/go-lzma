// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"context"
	"fmt"
	"testing"

	"github.com/W-Floyd/go-lzma/internal/lzmatest"
)

func must(t *testing.T, f func(ctx context.Context, dst, src []byte) ([]byte, error)) func(dst, src []byte) []byte {
	return func(dst, src []byte) []byte {
		out, err := f(t.Context(), dst, src)
		if err != nil {
			t.Error(err)
		}
		return out
	}
}

var releasesSDKTest = []SDKRelease{458, 465, 904, 920, 1604, 1700, 1701, 1805, 1806, 1900, 2102, 2301, 2409, 2606}

func levelsSDK(t *testing.T, releases ...SDKRelease) (all []lzmatest.Compressor) {
	for _, r := range releases {
		for level := range 10 {
			e := r.Level(level)
			all = append(all, lzmatest.Compressor{
				Name:    fmt.Sprintf("%v-raw1-%d", r, level),
				Program: fmt.Sprintf("sdk/%d/sdkenc", r),
				Args:    []string{"format=raw1", "input=mem", fmt.Sprint("level=", level)},
				Compress: must(t, func(ctx context.Context, dst, src []byte) ([]byte, error) {
					return e.CompressRaw(ctx, dst, src, false)
				}),
			})
			if r < 904 || level%4 != 1 {
				continue
			}
			e.Threads = false
			all = append(all, lzmatest.Compressor{
				Name:     fmt.Sprintf("%v-raw2-%d", r, level),
				Program:  fmt.Sprintf("sdk/%d/sdkenc", r),
				Args:     []string{"format=raw2", "input=mem", fmt.Sprint("level=", level), "threads=1", "blockthreads=1", "totalthreads=1"},
				Compress: must(t, e.Compress2),
			})
		}
	}
	return all
}

func filesSDK(t *testing.T) (all []lzmatest.Compressor) {
	for _, r := range []SDKRelease{430, 432, 434, 443, 449, 457, 458, 465, 906, 920, 938, 1505, 1604, 1700, 1900, 2102, 2301, 2409, 2606} {
		all = append(all, lzmatest.Compressor{
			Name:    fmt.Sprintf("%v-alone", r),
			Program: fmt.Sprintf("sdk/%d/lzma", r),
			Args:    []string{"e", "IN", "OUT"},
			Command: true,
			Compress: must(t, func(ctx context.Context, dst, src []byte) ([]byte, error) {
				return r.Alone(int64(len(src))).Compress(ctx, dst, src)
			}),
		})
		if r >= 1505 {
			all = append(all, lzmatest.Compressor{
				Name:     fmt.Sprintf("%v-stdin", r),
				Program:  fmt.Sprintf("sdk/%d/lzma", r),
				Args:     []string{"e", "-si", "-so"},
				Command:  true,
				Compress: must(t, r.Alone(-1).CompressStream),
			})
		}
		if r >= 465 {
			all = append(all, lzmatest.Compressor{
				Name:     fmt.Sprintf("%v-util", r),
				Program:  fmt.Sprintf("sdk/%d/lzmautil", r),
				Args:     []string{"e", "IN", "OUT"},
				Command:  true,
				Compress: must(t, r.Util().Compress),
			})
		}
	}
	for level := 1; level < 10; level++ {
		all = append(all, lzmatest.Compressor{
			Name:     fmt.Sprintf("utils-stdin-%d", level),
			Program:  "sdk/utils4327/lzma",
			Args:     []string{fmt.Sprint("-", level)},
			Command:  true,
			Compress: must(t, Utils(level).CompressStream),
		}, lzmatest.Compressor{
			Name:     fmt.Sprintf("utils-%d", level),
			Program:  "sdk/utils4327/lzma",
			Args:     []string{fmt.Sprint("-", level), "-c", "IN"},
			Command:  true,
			Compress: must(t, Utils(level).Compress),
		})
	}
	return all
}

func TestCompareSDK(t *testing.T) {
	lzmatest.Compare(t, levelsSDK(t, releasesSDKTest...), func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: lzmatest.Generate([]int{9, 200, 5000, 100000}, seed+4, seeds)}}
	})
}

func TestCompareFilesSDK(t *testing.T) {
	lzmatest.Compare(t, filesSDK(t), func(seed, seeds int) []lzmatest.Group {
		return []lzmatest.Group{{Name: "all", All: lzmatest.Generate([]int{1, 60, 5000, 65536, 65537, 300000}, seed+5, seeds)}}
	})
}

func TestGoldenSDK(t *testing.T) {
	lzmatest.Golden(t, append(levelsSDK(t, 458, 920, 1701, 1805, 2606), filesSDK(t)...), lzmatest.GoldenInputs()[1:], "testdata/sdk.txt", *update)
}

func TestSDKString(t *testing.T) {
	blocks := SDKRelease(2301).Level(5)
	blocks.BlockSize, blocks.Threads = 1<<27, false
	for want, e := range map[string]SDK{
		"LZMA SDK 26.06, level 9":                       SDKRelease(0).Level(9),
		"LZMA SDK 19.00, level 5":                       SDKRelease(1900).Level(5),
		"LZMA SDK 23.01, level 5,mt=1,blocks=134217728": blocks,
		"LZMA SDK 9.20, lzma e":                         SDKRelease(920).Alone(5),
		"LZMA Utils 4.32.7, level 7":                    Utils(7),
		"LZMA Utils 4.32.7, level 1":                    Utils(1),
	} {
		if got := e.String(); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	for _, r := range releasesSDKTest {
		if got, err := ParseSDKRelease(r.String()); got != r || err != nil {
			t.Errorf("%v: %v, %v", r, got, err)
		}
	}
	for _, s := range []string{"", "19", "19.0", "19.000", "x.00", "-9.20", "9.20 ", "3.12"} {
		if r, err := ParseSDKRelease(s); err == nil {
			t.Errorf("%q is %v", s, r)
		}
	}
}

func TestSameSDK(t *testing.T) {
	for _, c := range []struct {
		e           SDK
		first, last SDKRelease
	}{
		{SDKRelease(1900).Level(1), 1806, 2606},
		{SDKRelease(1900).Level(5), 1806, 2606},
		{SDKRelease(1801).Level(9), 1701, 1805},
		{SDKRelease(920).Alone(1), 459, 1805},
		{SDKRelease(439).Alone(1), 434, 443},
		{Utils(7), 430, 432},
	} {
		if s := c.e.Same(); s[0] != c.first || s[len(s)-1] != c.last {
			t.Errorf("%v: %v", c.e, s)
		}
	}
}
