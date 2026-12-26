# The files that xz and lzma of XZ Utils write

What the command line programs of XZ Utils 5.0.0 to 5.8.5 (and 4.999.9beta) put around the compressed data,
and which data they compress into which block. Described from reading and experiment, not code. The .xz
format is specified in [xz-file-format.txt](https://tukaani.org/xz/xz-file-format.txt); names of fields are
from there. The LZMA2 and LZMA data and the .lzma header are in [../lzma/SPEC-XZ.md](../lzma/SPEC-XZ.md),
the filters before LZMA2 in [FILTERS.md](FILTERS.md).

`up4(n)` is n rounded up to a multiple of 4. `V(n)` is the number of bytes of n as a variable length
integer: one per 7 bits begun, at least 1.

## Which release does what

| releases | difference in output |
|---|---|
| 4.999.9beta | other [presets](../lzma/SPEC-XZ.md#presets-of-4999beta); no XZ_DEFAULTS |
| 5.0.0 to 5.0.4 | [`-e` and filter options](#the-filter-chain) combine in another way |
| up to 5.0.8 | always single-threaded; `-T` is accepted and ignored; no `--block-size`, `--block-list`, `--flush-timeout` |
| 5.1.4beta to 5.4.7 | [threaded](#threaded-files) with `-T` other than 1; default `-T1` |
| 5.1.4beta, 5.2.0 | the [fast mode](../lzma/SPEC-XZ.md#step-9-in-520) of LZMA differs (presets 0 to 3) |
| 5.1.4beta to 5.2.13 | threaded and over the memory limit: an error, where later releases [change the output](#memory-limit) |
| 5.5.2beta and up | **default is threaded**; `--filters`; a [`--block-list`](#block-list) influences the block size, thus the header size |

Within a group, and between groups for options that the table does not touch, files are byte for byte equal:
checked over all 47 releases. So the default command `xz FILE` has two results, one up to 5.4.7 and one from
5.5.2beta (in stable releases: 5.6.0) on. They differ only in the block headers and in the cutting into
blocks.

## What has no influence

The name and time of the file, whether its size is known, stdin or file, `-k`, `-c`, `-v`, `--no-sparse`
(that is for decompression), the number of threads once threaded mode is chosen, and the number of
processors (but for [`-T0` before 5.3](#threads)). Nothing in the file records any of these.

Several files give one .xz stream each; with `-c` they stand one after the other, without stream padding.

## Options

Read in the order XZ_DEFAULTS, XZ_OPT, command line, all as if on one line. Later options override earlier
ones, but see [the filter chain](#the-filter-chain).

| | default | |
|---|---|---|
| format | .xz | .lzma with `--format=lzma` or `alone`, or if the program's name contains `lzma`; `--format=raw`: the bare filter chain |
| check | crc64 | `none`, `crc32`, `crc64`, `sha256` are ids 0, 1, 4, 10 |
| preset | 6 | `-0` to `-9`; `--fast` is `-0`, `--best` is `-9`; `-e` |
| `-T` | see [Threads](#threads) | 0 to 16384 |

Numbers may have a suffix K, M or G (also `KiB`, `Ki`, `KB`, and lower case first letters): always powers of
1024. `max` is the highest value allowed.

### The filter chain

State: a level (first 6), an extreme flag (first off), and a chain (first empty).

1. `-0` to `-9` set the level, keep the extreme flag, and empty the chain. So `-e -1` is `-1e`.
2. `-e` sets the extreme flag and empties the chain. Up to 5.0.4 it leaves the chain as it is, so that a
   chain that is not empty wins and `-e` has no effect.
3. A filter option (`--lzma2`, `--lzma1`, `--x86`, `--delta`, ...) appends to the chain, 4 filters at most,
   and sets level 6 without extreme. Up to 5.0.4 it leaves level and flag as they are, which shows only if a
   preset option follows: `-9e --lzma2 -1` is `-1` from 5.0.5 on, and `-1e` before.
4. `--filters=` (5.5.2beta and up) replaces the chain and does as 3 with the level. A filter option after it
   starts a new chain. 1 and 2 forget it as they forget any chain.

At the end, an empty chain stands for one LZMA2 filter (LZMA1 for .lzma) with the preset. The .xz format
needs LZMA2 as the last filter and allows it nowhere else; .lzma needs exactly one LZMA1.

Options of `--lzma1=` and `--lzma2=`: `preset=`, `dict=`, `lc=`, `lp=`, `pb=`, `mode=`, `nice=`, `mf=`,
`depth=`, separated by commas. They start from preset 6 and apply from left to right; `preset=` (a digit and
perhaps `e`) sets all of them, so `dict=1MiB,preset=9` is just preset 9. Ranges are in SPEC-XZ.md.
`--delta=dist=N`, N from 1 to 256, default 1. The branch filters have `start=N`, default 0.

`--filters=` takes either a preset (`6e`, `-6e`) or filters by name, separated by spaces or `--`, each with
options after `:` or `=`: `x86:start=4096 lzma2:preset=1,dict=1MiB`. Defaults are as above.

### Threads

| release | default | `-T0` | `-T1` | `-T+1` | `-T2` and up |
|---|---|---|---|---|---|
| up to 5.0.8 | single | single | single | error | single |
| 5.1.4beta to 5.2.13 | single | threaded, but single on a machine with one processor | single | error | threaded |
| 5.3.5beta to 5.4.7 | single | threaded | single | threaded | threaded |
| 5.5.2beta and up | threaded, as `-T0` | threaded | single | threaded | threaded |

`-T+1` is threaded mode with one worker. Only .xz has a threaded mode: .lzma and raw files do not depend on
`-T`. `--flush-timeout` other than 0 turns it off. So can a [memory limit](#memory-limit). A build without
threads (`--disable-threads`) is always single; from 5.5.2beta on such a build is the only way, other than
`-T1`, to a single-threaded file.

## The stream

1. Stream header: version 0 and the check id.
2. The blocks. Each is compressed by itself: new dictionary, new filter state, all positions from 0. Block
   padding is the least possible, 0 to 3 bytes. No block is empty: an empty input gives a stream without
   blocks (32 bytes).
3. The index, one record per block, padded as little as possible.
4. The stream footer.

A block header is: size byte, flags byte, compressed size and uncompressed size if present, the filter
flags, zeros as padding, crc32. Filter flags of one filter: V(id) + 1 + (length of properties) bytes; for
LZMA2 it is 3. Let F be their sum over the chain.

## Single-threaded files

Neither size is in the block header; its length is up4(6 + F), 12 for LZMA2 alone.

There is one block for the whole input, unless `--block-size` or `--block-list` cut it. LZMA2 data are as
SPEC-XZ.md says, whatever becomes of them: there is no other treatment of data that do not shrink.

`--block-size=N` cuts after each N bytes. If the input ends on a cut, no block follows. 0 means no cut.

## Threaded files

Each block header has both sizes, and is longer than its content needs, because it is reserved before the
sizes are known.

### Block size

B, the largest size of a block, is

- `--block-size` if it is given and not 0;
- else max(3 * dict, 1048576) for the dict of the LZMA2 filter (as given, before any rounding). Presets 0 to
  9: 1, 3, 6, 12, 12, 24, 24, 48, 96, 192 MiB.

From 5.5.2beta on, only in the second case: with several chains used by the block list it is the largest
value over these; and if the largest entry of the block list is smaller, B is that entry.

The input is cut after each B bytes, or earlier where a [block list](#block-list) says. The number of
threads, or how fast they are, has no influence.

### Block header

Let S(n) = n + 3 * ceil(n / 65536) + 1, the length of n bytes as stored LZMA2 chunks of 65536 bytes with the
end marker; and A = 92 + up4(S(B)), the room for a block.

The header has the length

    H = up4(6 + V(A) + V(B) + F)

for every block of the file, also for a short last one. In it, the two sizes stand in their real, shortest
form, then the filter flags, then the padding. For presets alone H is 16 at `-0` (B = 1 MiB) and 20 at `-1`
to `-8`. This length is the only trace that B leaves if the file has just one block.

### Blocks that do not shrink

A block is first compressed as usual, with its c bytes of LZMA2 data. If

    H + up4(c) + (length of the check) > A

the result is dropped, and the block is stored:

1. The filter chain in the header is a single LZMA2 filter with dictionary property 0 (4 KiB). Other filters
   are left out, and the data are the unfiltered input.
2. The header is as short as possible: up4(6 + V(S(n)) + V(n) + 3) for a block of n bytes. Compressed size
   is S(n).
3. The data are chunks of 65536 bytes, the last one shorter: a control byte, 1 for the first and 2 for all
   others, the size - 1 as two bytes big endian, the bytes. Then a 0 byte.

Equality still keeps the compressed form. A depends on B, not on the length of the block, so only blocks
near the full size can get here. And since the encoder itself stores chunks that do not shrink, c is only a
little above S(n), by 3 for every additional chunk, because its stored chunks are often shorter than 65536
bytes. With random data the excess was 33 bytes at 8 MiB, 51 at 12 MiB and 66 at 16 MiB, where 66 just fits
with crc64: so it occurs for the default sizes of `-5` and up, and for smaller ones with sha256. The rule is
the same in all releases that have threads.

## Block list

`--block-list=L`, for .xz only: sizes separated by commas.

1. Entry i is the size of block i. The last entry is used again and again until the end of the input.
2. An empty entry means the same as the one before it. The first may not be empty.
3. 0 is allowed only as the last entry: the rest of the input is one block.
4. (5.5.2beta and up) `K:N`, K from 0 to 9: the block uses the chain of `--filtersK=`; without `K:`, or with
   0, the normal chain. Chains that are not given are an error. An empty entry takes the chain along.

An entry larger than the size limit is cut: into pieces of the limit and a rest, and then the next entry
begins. The limit is B in threaded mode, and `--block-size` in single-threaded mode, where there is no limit
without it. The pieces of an entry have the chain of the entry. When the input ends, nothing more is
written: no empty blocks.

In the threaded mode of 5.5.2beta and up, the largest entry (0 counts as infinite) also lowers B and with it
possibly H, by the rules above. `xz -T2 --block-list=10000,,30000` writes headers of 20 bytes up to 5.4.7
and of 16 from 5.5.2beta on; the rest is equal.

## Memory limit

There is none by default from 5.0.0 on; 4.999.9beta has 40 % of the physical memory. `-M` (`--memlimit`) and
`--memlimit-compress` set one; `N%` is a share of the physical memory, so it depends on the machine.

Single-threaded need of a chain in bytes, 64-bit builds. D is dict, H the number of bytes hashed by the
match finder:

    window = D + r + (4096 + 273 + 4097)/2 + 524288 + 4096 + 4097 + 273     with r = D/2, or D/4 if D/2 > 2^30
    heads  = 65536                              for bt2
             m + 1 + 1024                       for bt3, hc3
             m + 1 + 1024 + 65536               for bt4, hc4
    links  = (D + 1) * 2 for bt*, D + 1 for hc*
    need   = window + 4 * (heads + links) + k + 1024 for each branch filter

m is the hash mask of [SPEC-XZ.md](../lzma/SPEC-XZ.md#hashes). k is 348264 for LZMA2 and 282560 for LZMA1,
and 8 more in 5.1.4beta to 5.2.13; delta adds a few hundred bytes. k was measured on arm64 macOS; it
contains sizes of structures, which may differ a little elsewhere. For example preset 6 needs 97620491
bytes.

If the need is above the limit, single-threaded:

1. With `--no-adjust` or `--format=raw`: error, no output.
2. Else dict is rounded down to a whole MiB. While dict is at least 1 MiB and the need is above the limit,
   take 1 MiB away. Below 1 MiB: error. (5.5.2beta, 5.6.0 and 5.6.1 require the need to be *below* the
   limit, not equal to it.)
3. The file is as if this dict had been given. All other options stay, nice and depth of the preset
   included.

Threaded, for each number of threads t the need is about t * (need + B + 2 A) and 34 KB more:

1. The number of threads is lowered until it fits. This does not alter the output. (Up to 5.2.13
   `--no-adjust` forbids it: error.)
2. If even one thread does not fit: up to 5.2.13, error. From 5.3.5beta on, if `-T0` is in force and no
   limit was given, xz goes on with one worker; the limit was only its own guess (a quarter of the memory),
   and the output is that of threaded mode. If a limit was given: with `--no-adjust` error, else it changes
   to **single-threaded mode**, and the steps for that mode follow.

So from 5.5.2beta on `xz -M50MiB` with preset 6 writes a file with one block, without sizes in the header,
and with dict 4 MiB.

## Flush timeout

`--flush-timeout=T` (5.1.4beta and up, single-threaded only): when T milliseconds have passed since the
oldest input not yet written, and reading would wait, xz makes a [sync
flush](../lzma/SPEC-XZ.md#sync-flush). It ends no block. Where these occur depends on time and cannot be
known. If they never occur the output is the normal one. Branch filters are refused.

## .lzma files

One LZMA1 stream after a 13 byte header: properties, dictionary size rounded up, and always "unknown" as the
uncompressed size (8 bytes 0xFF), followed at the end by an end marker. This is so for files of known size,
too. See [SPEC-XZ.md](../lzma/SPEC-XZ.md#lzma-lzma_alone_encoder). An empty input gives 23 bytes. The
program has no way to write a known size or to leave out the marker, so a .lzma file with a size is not from
XZ Utils.

## Reading a file backwards

To find the options from a .xz file:

- No sizes in the block headers: single-threaded, thus up to 5.4.7 by default, or `-T1`.
- Sizes in the headers and more than one block: B is the size of the first, unless a list was used. If it is
  3 times the dictionary the options were a preset or an LZMA2 filter alone. dict in the header is rounded
  up, so B can show the exact value.
- Sizes in the headers and one block: the header length bounds B by the formula of H; the block is not
  longer than B.
- Headers with sizes but padding of 0 to 3 bytes and dictionary property 0: a block that did not shrink;
  look at the others for the chain.
- Dictionary sizes that are whole MiB but no preset can come from a memory limit.

## Other ways to a .xz file through liblzma

- `lzma_stream_encoder` and `lzma_easy_encoder` give the single-threaded form, `lzma_stream_encoder_mt` the
  threaded form, both as above. A full flush ends the block in both. The threaded form with `block_size` 0
  uses the default rule for B.
- `lzma_stream_buffer_encode` and `lzma_easy_buffer_encode` (all releases) write one block, or none for
  empty input, with both sizes in the header, whose length is up4(6 + V(S(n)) + V(n) + F) for n bytes. If c
  > S(n), the block is stored as [above](#blocks-that-do-not-shrink). This happens much earlier than with
  threads: 65536 random bytes are enough. If the output buffer of the caller is too small for the compressed
  form, that too leads to the stored form.
