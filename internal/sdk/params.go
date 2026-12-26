// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package sdk

import (
	"github.com/W-Floyd/go-lzma/internal/coder"
)

// Params are options as they are given to the SDK. Unset is -1, and 0 for Dict and Cut.
type Params struct {
	Level      int
	Dict       uint32
	LC, LP, PB int
	Algo       int
	FB         int
	Tree       int
	Hash       int
	Cut        int
	Threads    int
	Reduce     int64 // the size of the data, if it may limit the dictionary
	DataSize   int64 // the same for the hash table
}

// Unset has nothing set.
var Unset = Params{Level: -1, LC: -1, LP: -1, PB: -1, Algo: -1, FB: -1, Tree: -1, Hash: -1, Threads: -1, Reduce: -1, DataSize: -1}

// DefaultDict is the dictionary of a level.
func DefaultDict(release, level int) uint32 {
	var log [10]int
	switch {
	case release < 1701:
		log = [10]int{14, 16, 18, 20, 22, 24, 25, 26, 26, 26}
	case release < 2102:
		log = [10]int{14, 16, 18, 20, 22, 24, 25, 25, 26, 26}
	case release < 2409:
		log = [10]int{16, 18, 20, 22, 23, 24, 25, 25, 26, 26}
	default:
		log = [10]int{16, 18, 20, 22, 24, 25, 26, 27, 28, 28}
	}
	return 1 << log[min(max(level, 0), 9)]
}

// ReduceDict limits a dictionary to what data of a size need.
func ReduceDict(release int, dict uint32, size int64) uint32 {
	if release < 921 || size < 0 || int64(dict) <= size {
		return dict
	}
	if release >= 2103 {
		return min(dict, uint32(max(size, 4096)))
	}
	from := 11
	if release < 935 {
		from = 15
	}
	for i := from; i <= 30; i++ {
		if size <= 2<<i {
			return 2 << i
		}
		if size <= 3<<i {
			return 3 << i
		}
	}
	return dict
}

// HeaderDict is the dictionary as the property bytes have it.
func HeaderDict(release int, dict uint32) uint32 {
	if release < 458 {
		return dict
	}
	const mb = 1<<20 - 1
	switch {
	case release >= 2103 && dict >= 2<<20, release >= 1505 && release < 2103 && dict >= 4<<20:
		if dict < 1<<32-1-mb {
			dict = (dict + mb) &^ mb
		}
		return dict
	case release >= 2103 && dict <= 4096:
		return 4096
	}
	for i := 11; i <= 30; i++ {
		if dict <= 2<<i {
			return 2 << i
		}
		if dict <= 3<<i {
			return 3 << i
		}
	}
	return dict
}

func or(v, otherwise int) int {
	if v < 0 {
		return otherwise
	}
	return v
}

// Options normalizes p. ok is false for what the SDK refuses.
func (p Params) Options(release int) (o Options, ok bool) {
	if release < 458 {
		return p.old(release)
	}
	level := or(p.Level, 5)
	o = Options{Release: release, Dict: p.Dict, DataSize: p.DataSize}
	if o.Dict == 0 {
		o.Dict = DefaultDict(release, level)
	}
	o.Dict = ReduceDict(release, o.Dict, p.Reduce)
	o.Props = coder.Props{LC: or(p.LC, 3), LP: or(p.LP, 0), PB: or(p.PB, 2)}
	algo := 1
	if level < 5 {
		algo = 0
	}
	o.Normal = or(p.Algo, algo) != 0
	fb := 32
	if level >= 7 {
		fb = 64
	}
	fb = or(p.FB, fb)
	o.FB = min(max(fb, 5), coder.MaxMatch)
	tree := 1
	if !o.Normal {
		tree = 0
	}
	o.Tree = or(p.Tree, tree) != 0
	most := 4
	if release >= 2102 {
		most = 5
	}
	hash := 4
	if !o.Tree {
		hash = most
	}
	hash = or(p.Hash, hash)
	if o.Tree {
		o.Hash = min(max(hash, 2), most)
	} else {
		o.Hash = min(max(hash, 4), most)
	}
	if o.Cut = p.Cut; o.Cut <= 0 {
		o.Cut = 16 + fb/2
		if !o.Tree {
			o.Cut /= 2
		}
	}
	threads := 1
	if o.Tree && o.Normal {
		threads = 2
	}
	o.Threaded = or(p.Threads, threads) > 1 && o.Tree && o.Normal
	switch {
	case release >= 2103:
		o.Dict = min(o.Dict, 3840<<20)
	case release >= 1505:
		ok = o.Dict <= 3<<29
	default:
		ok = o.Dict <= 1<<30
	}
	ok = (ok || release >= 2103) && o.Props.Valid()
	return o, ok
}

// old is Options for releases that have no levels. Algo is 2 or more for the most of releases
// before 4.34, and Hash is BT4b for that finder of theirs.
func (p Params) old(release int) (o Options, ok bool) {
	o = Options{
		Release: release, Dict: p.Dict, DataSize: -1,
		Props:  coder.Props{LC: or(p.LC, 3), LP: or(p.LP, 0), PB: or(p.PB, 2)},
		Normal: or(p.Algo, 1) != 0, More: or(p.Algo, 1) > 1,
		FB: or(p.FB, 32), Tree: or(p.Tree, 1) != 0, Hash: or(p.Hash, 4), Cut: p.Cut,
	}
	if o.Dict == 0 {
		if o.Dict = 1 << 22; release < 434 {
			o.Dict = 1 << 20
		}
	}
	if o.Cut <= 0 {
		if o.Cut = 16 + o.FB/2; !o.Tree {
			o.Cut /= 2
		}
	}
	o.Threaded = p.Threads > 1 && o.Tree && release >= 449
	most := uint32(1 << 30)
	switch {
	case release < 434:
		most = 1 << 28
		if o.Cut = 255; !o.Tree {
			o.Cut = 16
		}
		ok = o.Tree && o.Hash >= 2 && o.Hash <= BT4b || !o.Tree && (o.Hash == 3 || o.Hash == 4)
		if release < 430 && o.FB == coder.MaxMatch {
			ok = false
		}
	case o.Tree:
		ok = o.Hash >= 2 && o.Hash <= 4
	default:
		ok = o.Hash == 4
	}
	return o, ok && o.Props.Valid() && o.Dict >= 1 && o.Dict <= most && o.FB >= 5 && o.FB <= coder.MaxMatch
}

// BT4b is a value of Hash.
const BT4b = 5

// Block is the size of the blocks of LZMA2 with several threads, if none is given.
func Block(release int, dict uint32) int {
	const mb = 1 << 20
	n := max(min(max(int64(dict)*4, mb), 256*mb), int64(dict))
	if release >= 1701 {
		n = (n + mb - 1) &^ (mb - 1)
	}
	return int(n)
}
