# go-lzma

LZMA in pure Go, MIT licensed: `.lzma`, LZMA2, `.xz` and `.lz`. It compresses exactly as the
original programs do: the same input gives the same bytes. So data that they compressed can be
stored expanded and rebuilt, and it can tell what made a file. It reads these formats from any
compressor.

| | |
|---|---|
| XZ Utils, liblzma | 4.999.9beta, 5.0.0 to 5.8.5 |
| LZMA SDK, and 7-Zip with the same numbers | 4.23 to 26.06 |
| LZMA Utils | 4.32.7 |
| lzip, clzip, minilzip (lzlib), plzip | all releases up to 1.26, 1.16, 1.16 and 1.13 |

## Files

Package `xz` has the command `xz` with its options, `lzip` has lzip and its relatives, and `lzma`
has the encoders themselves and `.lzma` files.

```go
file, err := xz.New(lzma.XZ5_8_5, 6, false).Compress(ctx, nil, data) // xz -6

p := xz.New(lzma.XZ5_2_5, 9, true)                              // xz -9e
p.Filters = []xz.Filter{{ID: xz.X86}}                           // --x86
p.Check = xz.CRC32                                              // --check=crc32
p.Threaded = true                                               // -T0

file, err = xz.NewSevenZip(2301, 9).Compress(ctx, nil, data)    // 7z a -txz -mx=9

file, err = lzip.New(lzip.Plzip, 113, 9).Compress(ctx, nil, data)    // plzip -9

file, err = lzma.XZ5_8_5.Preset(6, false).Compress(ctx, nil, data)   // xz --format=lzma
file, err = lzma.Utils(7).Compress(ctx, nil, data)              // lzma of LZMA Utils
file, err = lzma.SDKRelease(1900).Alone(size).Compress(ctx, nil, data) // lzma e of the SDK

r := xz.NewReader(f)         // any .xz file
r := lzip.NewReader(f)       // any .lz file
r, err := lzma.NewReader(f)  // any .lzma file
```

The readers of `.xz` and `.lz` can decode several blocks or members at the same time, also from a pipe:

```go
r := xz.NewReader(f)   // or lzip.NewReader
r.Workers = 8
r.MaxMemory = 1 << 29  // about; 1 GiB if it is not set
```

For 244 MiB of source and programs, 2.0 s become 0.44 s with 8 and 0.28 s with 12, with 250 MB more memory.
It needs files with several: `xz` makes them with threads, as it does by default since 5.6, and plzip.

## Encoders

`lzma.XZ` and `lzma.SDK` have all options. They make LZMA with or without an end marker, and LZMA2,
without anything around it, as other formats have it.

```go
e := lzma.XZ5_8_5.Preset(6, false) // liblzma from xz 5.8.5, preset 6
e.DictSize, e.Nice = 1<<20, 100
out, err := e.CompressRaw(nil, data, false)

s := lzma.SDKRelease(2301).Level(9) // LZMA SDK 23.01, level 9
out, err = s.Compress2(nil, data)   // LZMA2
```

The output does not depend on the machine. With the same options, few releases differ:

| | the same bytes |
|---|---|
| liblzma | 4.999.9beta to 5.0.8 and 5.2.1 on / 5.1.4beta, 5.2.0. These two differ in the fast mode only |
| LZMA SDK | 4.23 to 4.27 / 4.30, 4.32 / 4.34 to 4.43 / 4.49, 4.57 / 4.58 / 4.59 to 17.00 / 17.01 to 18.05 / 18.06 on |

What the levels mean changed more often, and so did what is around the data. `Same` has the
releases that never differ from an encoder. `lzma.Alike` says if two encoders make the same of data
of a size.

### More than one processor for one stream

`Workers` makes liblzma's encoder search for matches on other goroutines, ahead of the one that needs
them. The output is the same, also for `xz.Program`, `Split` and `NewEncoder`:

```go
e.Workers = 4       // of lzma.XZ
p.LZMA.Workers = 4  // of xz.Program: for each block
```

For 61 MiB of source and programs, preset 6 takes 5.1 s and not 10.3 s, with 90 MB more memory. More than
4 hardly help. `NewEncoder` gains as much, and its pauses and states are the same with any number. It then
waits for more input before it codes, at least 1 MiB.

### Streams, and going on from the middle

`XZ.NewEncoder` makes the same as `CompressRaw` with an end marker from input in pieces, and holds
only a dictionary of it. It can pause, and another encoder can go on from there, also much later or
several at the same time:

```go
enc, err := e.NewEncoder(w)
n, at, ok, err := enc.PauseAt(1<<30, data) // the first place from there on where it can
state, err := enc.State()                  // e.StateLen() bytes; w has the output up to here
enc.Write(data[n:])                        // goes on as if nothing was
enc.Close()

// data[at-e.DictSize : at], or all before at, is what matches can still refer to.
enc, err = e.Resume(w2, at, state, history)
enc.Write(data[at:])                       // writes what the first one wrote after the pause
enc.Close()
err = enc.Resume(w3, at, state, history)   // the same without new memory
```

The [format of the state](lzma/STATE.md) does not change. `e.Memory()` says how much an encoder holds:
about 11 times the dictionary with `bt4`, and some 20 MiB more with `Workers`. Those also make `Resume`
faster, which first has to search the history.

`RawReader.Used` has the length of a stream that was read.

### Making one stream again in parallel

`Split` keeps states of the encoder from the first time,
and with them the same is made in parts at the same time:

```go
out, split, err := e.Split(ctx, nil, data, true, 0)  // CompressRaw, or Split2 for LZMA2
b := split.Bytes()                                   // lzma.ParseSplit reads it
again, err := split.Compress(ctx, nil, data, 8)      // the same as out, with 8 goroutines

file, splits, err := recipe.Split(ctx, nil, data, 0) // .xz, also with an xz.Program
file, err = recipe.CompressSplit(ctx, nil, data, splits, 8)
```

By default there is a state every 4 MiB, each about 16 KB with lc 3. For 61 MiB of source and programs
that `xz -6 -T1` compresses, 11 s become 3 s with 8 cores. Each part must first search the dictionary
before it, so the gain is less with large ones, and each needs the memory of an encoder. The output is
checked with sums. The [format](lzma/SPLIT.md) does not change.

Blocks of `.xz` and members of plzip are always made in parallel.

`lzma.WithProgress` gives a context that tells how far a search, `Split` or `CompressSplit` is.

## Reading from the middle

Package `seek` has indexes with which reading can begin anywhere in a file:

```go
x, err := xz.BuildIndex(ctx, f, size, seek.Options{}) // or lzip.BuildIndex, lzma.BuildIndex
os.WriteFile("file.xz.idx", x.Bytes(), 0o644)         // seek.Parse reads it

r, err := x.NewReader(f)
n, err := r.ReadAt(p, 1<<30)                          // also from several goroutines
io.Copy(w, r.Data())                                  // an io.ReadSeeker
```

With `r.Workers`, `r.WriteTo(w)` decodes what is between the points at the same time, so files with only
one block gain too: 61 MiB with 8 workers take 0.25 s and not 0.5 s. With `Spacing: 8 << 20` it is 0.19 s, but
then the index is as large as the file.

Blocks of `.xz` and members of `.lz` are found without decoding. In those that are large, as `xz -T1` and
`lzip` make them, the index has points to go on from. Each has the state of the decoder and up to a
dictionary of data, so points that are close make a large index. By default they are 4 dictionaries
apart, at least 16 MiB. With a negative `Spacing` there are none.

Building checks the checksums of what it decodes, but reading does not. `seek.Build` makes indexes for
LZMA and LZMA2 in other formats. The [format of the index](seek/INDEX.md) does not change.

## What made it

`Search` finds what writes exactly the same bytes, by trying all that differ:

```go
recipe, data, err := xz.Search{}.Find(ctx, file) // lzma.ErrNotFound if nothing does
fmt.Println(recipe)                              // xz 5.8.5 -9e --check=crc32
again, err := recipe.Compress(ctx, nil, data)    // the same file

recipe, data, err := lzma.Search{}.Find(ctx, file, 1<<30)  // .lzma, up to 1 GB
programs, data, err := lzip.Search{}.Find(ctx, file)       // all that do

// In other formats, such as .7z:
encoders, err := lzma.Search{}.FindRaw(ctx, packed, data, header)
encoders, err := lzma.Search{}.Find2(ctx, packed, data, dictSize)
```

Often several fit, above all for short data. Any of them rebuilds the data, so the one given need
not be the one that made it: it is the latest of those that do the same.

It tries all levels, with the dictionary and the properties that the data say, and usual match
lengths with all parsers of the SDK. `Thorough` is for all match lengths and match finders.
Numbers for `-mc` and `depth=` are not tried; `Search.Encoders` takes encoders to try instead.

A recipe for `.xz` holds how the blocks are divided and what their headers have, so it is also found
for other programs that use liblzma or the SDK, and for files that were joined. If it is known, it has
the command of XZ Utils or 7-Zip too.

## Missing

- `Split` and `Workers` for the SDK's encoders and lzip's.
- Preset dictionaries, MicroLZMA, and flushing before the end (`--flush-timeout`).
- Filters that `--block-list` changes from block to block are found by `Search`, but `xz.Program`
  does not have them. Nor does it have `--memlimit-compress`, which can change other options.
- `-ms=` with a size for 7-Zip's `.xz`, and its option `-mmemuse=`.
- The `.7z` format itself, and BCJ2.
- The Patricia tree match finders that the SDK had up to 4.32.
- Other encoders, like those of Go, Rust or Java packages, or of the SDK in C# and Java.
- Compressing in a stream, but for raw LZMA with an end marker as liblzma makes it (`XZ.NewEncoder`):
  the other encoders take all data at once.
- In the fast mode with `bt2` or `bt3`, the SDK from 4.34 to 4.57 reads what is in memory
  behind the data. It is taken as in a new process.

## How it was made

XZ Utils is in the public domain or under 0BSD, the LZMA SDK is in the public domain, and lzip and
its relatives are under the GPL, version 2 or later, or the BSD 2-Clause License. The code here was
written without access to their source, from descriptions of the
encoders' behaviour ([liblzma](lzma/SPEC-XZ.md), [LZMA SDK](lzma/SPEC-SDK.md) and [its
programs](lzma/SPEC-SDK-FILES.md), [lzip](lzip/SPEC.md), [xz](xz/SPEC.md), [filters](xz/FILTERS.md))
and the formats ([LZMA](lzma/FORMAT.md), [lzip](lzip/FORMAT.md)), and compared with the originals as
black boxes. The descriptions were a separate step before it: they come from reading the originals
and from experiment, and hold none of their text or code.

## Tests

`go test ./...` compares with sums of the originals' output, in `testdata`. To compare with the
originals, build them and set `LZMA_ORACLES` to a directory with these links:

```sh
for p in xz sdk lzip; do CLI=1 oracles/$p/build.sh "$PWD/build/$p"; done
mkdir oracles.dir
ln -s "$PWD/build/xz" oracles.dir/xz
ln -s "$PWD/build/sdk/bin" oracles.dir/sdk
ln -s "$PWD/build/lzip/bin" oracles.dir/lzip
LZMA_ORACLES="$PWD/oracles.dir" go test ./lzma -run CompareXZ -v
```
