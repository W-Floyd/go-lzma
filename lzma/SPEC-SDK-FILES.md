# Files written by the SDK tools, LZMA Utils and 7-Zip

What parameters these programs give to the encoders of SPEC-SDK.md, and what they write around the
streams. Section numbers "S.n" refer to SPEC-SDK.md. "Verified" means compared byte for byte with
the real program.

## 1. `.lzma` files

Header of 13 bytes: property byte (pb*5+lp)*9+lc, dictionary (4 bytes, little-endian, as in S.2 or
S.12), uncompressed size (8 bytes, little-endian; all FF = unknown). The LZMA stream follows. An end
marker is written exactly when the size is unknown (all programs below).

What the encoder knows, for all programs of this section: the data is read as a stream, its size is
**never** announced to the encoder (so the hash table follows the dictionary alone, S.4.1), and
`reduce` is not used. The dictionary only becomes smaller where a rule below says so.

### 1.1 `lzma e` of the SDK (LzmaAlone; `lzma.exe`)

Verified for 4.30, 4.32, 4.34, 4.43, 4.49, 4.57 to 4.61, 4.65, 9.06, 9.20, 9.38, 15.05 to 26.06.

Defaults, given to the encoder explicitly (the level is not used; `-x` is for the benchmark only):

| Option | Meaning | 4.23-4.43 | 4.49-9.38 | 15.05+ |
|---|---|---|---|---|
| `-a` | algo | 2 | 1 | 1 |
| `-d` | dictionary = 2^N | 23 | 23 | by file size, see below |
| `-fb` | fast bytes | 128 | 128 | 128 |
| `-mc` | cut value | (from 4.34) not given | not given | not given |
| `-lc -lp -pb` | | 3 0 2 | 3 0 2 | 3 0 2 |
| `-mf` | finder | bt4 | bt4 | bt4 |
| `-mt` | threads | - | 1 | 1 |
| `-eos` | end marker, size unknown | | | |
| `-si`, `-so` | stdin, stdout | | | |

- mc not given means 16 + fb/2, half of it for hc4 or hc5 (S.2, S.12.1); to 4.32 it is fixed
  (S.12.3).
- Dictionary from 15.05 without `-d`: the smallest 2^N >= file size, N = 16..24. For `-si`: 2^24.
  With `-eos` alone the file size still counts. Before 15.05 always 2^23, however small the file.
- The finder is given by name, so bt4 stays also for `-a0`: **fast parser with a tree**.
- Single-threaded finder by default in every release, also on Windows. `-mt` or `-mtN`, N > 1,
  selects the threaded one (S.4.4) with a tree and `-a1`; the makefile.gcc builds up to 19.00 are
  without threads and ignore it.
- `-si`: size field all FF and an end marker. Same for `-eos`.
- `-mf`: 4.23-4.32 bt2, bt3, bt4, bt4b, hc3, hc4 and Patricia finders; 4.34+ bt2, bt3, bt4, hc4;
  21.02+ also bt5, hc5.
- `-fb` more than 255 is not announced by 4.23-4.27 (see S.12.4). `-d` up to 28 (4.23-4.32), 30, 31
  (24.09+).

`-f86` (x86 filter) writes another format, 14 bytes of header: 1 if filtered, else 0; then property
byte, dictionary, size as above. Stream without marker. Encoder: up to 4.57 class defaults (S.12)
with algo 2, fb 64, finder bt4; from 4.58 level 5 of S.2 with all defaults (fb 32, normal parser,
bt4, threads 2 where built in) and memory input (size known to the hash table from 17.01).
Dictionary as for the plain format. The data is encoded filtered, then unfiltered, and the smaller
result is kept, unfiltered on equal size; `-f86+` (4.49 on) always filters. The filter is x86 BCJ,
start address 0. (Verified where the unfiltered
result wins, 4.43 to 26.06; the filtered case is from the source.)

### 1.2 LzmaUtil (`C/LzmaUtil`, later `C/Util/Lzma`, "7lzma"), from 4.58

`lzma e in out`, no options: level 5 of S.2 with every default, thus dictionary 16M (24.09+: 32M),
fb 32, bt4, mc 32. Size always in the header, no marker; the dictionary does **not** follow the file
size. Verified for 4.61 to 26.06.

Threads: builds with makefile.gcc up to 19.00 single-threaded, from 21.02 two-threaded (also Windows
builds: the default of 2 applies whenever threads are compiled in).

### 1.3 LZMA Utils 4.32.x: `lzma`

Verified with 4.32.7 (the other 4.32 releases are no longer offered; the change log names no change
of the encoder or the levels). Encoder S.12.3.

| Level | dict | fb | algo | finder |
|---|---|---|---|---|
| -1, --fast | 2^16 | 64 | 0 | hc3 |
| -2 | 2^20 | 64 | 0 | hc4 |
| -3 | 2^19 | 64 | 1 | bt4 |
| -4 | 2^20 | 64 | 2 | bt4 |
| -5 | 2^21 | 128 | 2 | bt4 |
| -6 | 2^22 | 128 | 2 | bt4 |
| -7 (default) | 2^23 | 128 | 2 | bt4 |
| -8 | 2^24 | 255 | 2 | bt4 |
| -9, --best | 2^25 | 255 | 2 | bt4 |

lc 3, lp 0, pb 2 always. Single-threaded. The dictionary never follows the file size.

- Files named on the command line: size in the header, no marker (also with `-c`).
- No file name (stdin to stdout): size all FF, end marker.
- Undocumented: `-A n` algo 0..2, `-D n` dictionary 2^n (0..28), `-F n` fast bytes; each replaces
  that column of the level, the finder stays.

### 1.4 Telling them apart

| | dictionary in the header | |
|---|---|---|
| SDK 4.23-9.38 | 2^23 | fb 128 |
| SDK 15.05+ | 2^16..2^24 by size | fb 128 |
| LzmaUtil | 2^24, 2^25 (24.09+) | fb 32 |
| LZMA Utils | table above | default 2^23 like the old SDK, fb 128 |

LZMA Utils -7 equals `lzma e` of SDK 4.30 and 4.32 byte for byte; both use S.12.3 with the same
parameters.

## 2. 7-Zip's `.xz` (`7z a -txz`)

One stream, no stream padding. Method always LZMA2 with lc 3, lp 0, pb 2 by default and at most one
filter in front of it.

Verified (default options, all levels, `-mmt`, `-ms`, `-m0=lzma2:...`, `-mcrc`, sizes 0 to 20 MiB):
7zz 26.06, 7zr built from the SDKs 21.02, 21.07, 22.01, 23.01, 24.09, 25.00, and p7zip 9.20.1 and
16.02 (which are 7-Zip 9.20 and 16.02). 17.01 to 19.00: from the source, where this part is the same
as in 21.02.

| Releases | Blocks | Dictionary limited by file size | Check |
|---|---|---|---|
| 9.04 - 9.20 | one xz block | no | `-mcrc` ignored, always CRC32 |
| 9.21 - 17.00 | one xz block | yes (S.2 step 3) | `-mcrc` |
| 17.01 - 23.01 | many, see 2.3; perhaps a last empty one | yes, by block or file size | `-mcrc` |
| 24.05+ (23.02) | as before, no last empty one if threaded | same | same |

### 2.1 Containers

- Check: CRC32 (id 1) by default. `-mcrc0`: none (0), `-mcrc4`: CRC32, `-mcrc8`: CRC64 (4),
  `-mcrc32`: SHA-256 (10).
- Block header, two forms:
  - **plain**: flags = number of filters - 1, no sizes. Without filter it is always `02 00 21 01 pp
    00 00 00` and CRC32.
  - **with sizes**: flags + 0xC0, then compressed size and uncompressed size as shortest
    variable-length numbers.

  Then the filters: extra filter first, LZMA2 last (id 0x21, size 1, dictionary byte pp of S.8).
  Zero bytes up to a multiple of 4 - no more than needed - then CRC32.
- Index and footer as the format demands, numbers in shortest form.
- An empty file still gets a block (with the LZMA2 data `00`), in all releases. Stream of no blocks
  at all: only for an update without any item (not reachable by `7z a file`).

### 2.2 Up to 17.00

One block with a plain header. Inside, LZMA2 as in S.8 and S.9 with

- level = `-mx` (default 5); -mx0 is level 0, not "store";
- `totalthreads` = `-mmtN`, default the number of processors; `threads` and `blockthreads` unset;
- stream input; from 9.21 `reduce` = file size;
- everything from `-m0=lzma2:...`: `d`, `fb`, `mf`, `mc`, `a`, `lc`, `lp`, `pb`; `c` = `blocksize`;
  `mt` is overruled by `-mmt`.

So with 4 or more processors at level 5 and up (2 or more below), the LZMA2 data is cut in blocks of
max(4*dict, 1M) - at most 256M, at least dict - each starting with a dictionary reset. With fewer
threads: one LZMA2 block, and `c` has no effect.

In 9.04 to 9.20 with a method given by `-m0=lzma2:...`, level parameters come from section 3.2, not
from S.2 (differs for even levels: 2, 4, 6, 8).

### 2.3 From 17.01

Options: `-mxN` (level, default 5), `-mmtN` (T = threads, default number of processors), `-ms`:

- `-ms=on` (or `-ms`): solid; `-ms=off` and none: automatic; `-ms=SIZE` with b, k, m, g, t: block
  size.
- `-m0=lzma2:c=SIZE`: LZMA2 block size.
- `-m0=lzma2:mtN` is the same as `-mmtN` for T.

Steps:

1. L = threads of one LZMA encoder: 2 with a tree and the normal parser (level >= 5 by default),
   else 1.
2. t = T / L. If this is 0: L = 1, t = T. At most 64. So at level 5+: T = 1 gives the
   single-threaded match finder, everything else the threaded one.
3. Block size B:
   - solid: none. t = 1.
   - `-ms=SIZE`: B = SIZE.
   - automatic, `c` given: B = c, also if t = 1.
   - automatic, t = 1: none, everything in one block.
   - automatic, t > 1: B = clamp(4*dict, 1M, 256M), at least dict, rounded up to a multiple of 1M,
     with dict **after** limiting it by the file size (S.2 step 3).
4. dict = limited again, by min(file size, B). (S.2 step 3 with that value as `reduce`.)
5. n = number of blocks, file size / B rounded up. t = min(t, n), at least 1.
6. If t > 1: blocks of B bytes, headers **with sizes**. Each block is compressed as if alone and
   from memory (the hash table size follows the size of this block).

   To 23.01: if the file size is a multiple of B, an empty block follows (with sizes: 1 and 0). From
   23.02 not (24.05 is the first SDK with this).
7. If t = 1: blocks of B bytes, headers **plain**, sizes unknown to the encoder. The hash table size
   follows dict, and with B automatic or from `c`, also B. If the file size is a multiple of B (0
   included), an **empty block** follows, in all releases: e.g. a file of exactly B bytes gives two
   blocks. (An empty file gives only the one empty block.)
8. LZMA2 inside a block: one LZMA2 block, S.8 only. Exception: `-ms=SIZE` together with a smaller
   `c`: the xz block is cut again into LZMA2 blocks of c bytes (dictionary reset each).

The number of processors shows: t = 1 or t > 1 decides plain headers or headers with sizes, and T =
1 the match finder. Beyond that the number of threads does not matter. `-mmemuse=` can lower T (from
21.03); not described.

### 2.4 Filters

`-mf=NAME` (from 9.21): BCJ (x86, id 4), PPC 5, IA64 6, ARM 7, ARMT 8, SPARC 9, from 23.01 ARM64
0xA, from 24.05 RISCV 0xB; no properties. `-mf=delta:N`, N = 1..256: id 3, property N-1; N is
required. None is used on its own account, also not for executables. The filter starts anew with
each xz block (offset 0). With a filter the encoder reads a stream also if t > 1. (Verified for
delta.)

## 3. LZMA and LZMA2 streams in `.7z`

Only the encoder's parameters. Verified for one file, levels 1 to 9, `-m0=lzma` and `-m0=lzma2`, one
and many threads, 3 KB to 20 MiB with 7zz 26.06, 7zr 21.02, p7zip 16.02 and 9.20.1: the packed
stream is the oracle's with these parameters.

Default method: LZMA to 9.22, LZMA2 from 9.35 (7-Zip 9.30). `-mx0` without a method: Copy.

### 3.1 From 9.21

Level = `-mxN` (default 5), everything else as in S.2 unless given (`d fb mf mc a lc lp pb`), and

- `reduce` = R: the sum of the sizes of **all** new files of the archive if solid (more than one
  file per block allowed), otherwise the size of the largest one. Not the size of the folder. When
  folders of an old archive are packed anew, at least the largest of them.
- LZMA: `threads` = T (2 if T > 1; ineffective for the fast parser), T = `-mmt`, default number of
  processors.
- LZMA2: `totalthreads` = T, blocks by S.9, `c` = `blocksize`. (dict after limiting by R decides the
  block size.)
- Input: a stream. From 17.01 the size of the folder is announced (sizes the hash table, S.4.1).
- LZMA without end marker, no header: the five property bytes are the coder's properties; LZMA2: the
  one dictionary byte.

So the result depends on T: T = 1 or not for LZMA; for LZMA2 also whether T is enough for two blocks
(T >= 4 with a tree, >= 2 with the fast parser); below that there is one LZMA2 block.

### 3.2 4.49 - 9.20

These releases give every parameter themselves:

| `-mx` | dict | algo | fb | finder |
|---|---|---|---|---|
| 0 (method given), 1, 2 | 64K | 0 | 32 | hc4 |
| 3, 4 | 1M | 0 | 32 | hc4 |
| 5 (default), 6 | 16M | 1 | 32 | bt4 |
| 7, 8 | 32M | 1 | 64 | bt4 |
| 9 | 64M | 1 | 64 | bt4 |

lc 3, lp 0, pb 2, mc not given, threads T as above. The same for `-m0=lzma2` in `.xz` of 9.04-9.20
(without the following limit).

Limit: s = max(R, 65536), R as in 3.1; dict = min(dict, smallest number of the series 1024, 1536,
2048, 3072, 4096, 6144 ... that is >= s). Applies to LZMA, from 9.04 also to LZMA2, also to a
dictionary given with `d`.

4.49 and 4.57 contain the same rules, but their two-thread finder is not in the SDK; with T > 1
those programs are not covered. Older 7-Zip sources are not in the SDK.

### 3.3 Streams with other parameters

- Compressed archive headers (all releases): LZMA, level 5 (algo 1), bt2, fb 273, dict 1M, one
  thread, lc 3 lp 0 pb 2; the dictionary limited as above with R = size of the header (to 9.20
  without the 65536 minimum); size announced from 17.01. mc is then 16 + 273/2 = 152. (Verified for
  26.06, 16.02, 9.20.1.)
- The filter streams below are from the source, not verified.
- Executables with the x86 filter BCJ2: main stream as above. The two address streams: LZMA, dict 1M
  (also limited by R), algo 1, one thread, and to 9.20: bt2, fb 64, lc 3, lp 0; from 9.21: bt4, fb
  128, lc 0, lp 2.
- Other automatic filters (from 15.05): data recognized with elements of 2, 4, 8, 16 bytes set lp =
  1, 2, 3, 4 and lc = 2, 1, 0, 0 for LZMA and LZMA2, and pb = lp if lp > 2 or if the filter is
  Delta; unless one of lc, lp, pb was given. The property bytes show it for LZMA; for LZMA2 the
  first chunk does.

## 4. Oracle programs

`CLI=1 oracles/sdk/build.sh DIR [RELEASE...]` builds, beside `sdkenc`, into `DIR/bin/RELEASE/`:

| Program | Releases | Use |
|---|---|---|
| `lzma` | SDK 4.30 to 26.06 except 9.04 | `lzma e IN OUT [options]`, `lzma e -si -so` |
| `lzma` | `utils4327` | `lzma -N -c <IN` or `lzma -N -c -k FILE` |
| `lzmautil` | SDK 4.61 to 26.06 | `lzmautil e IN OUT` |
| `7zr` | SDK 21.02 to 26.06 | `7zr a -txz X.xz FILE`, `7zr a -m0=lzma -mx5 X.7z FILE` |
| `7za` | `p7zip920`, `p7zip1602` | the same for 7-Zip 9.20 and 16.02 |

In a `.7z` with one file, the packed stream starts at offset 32.
