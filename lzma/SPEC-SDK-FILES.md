# Files written by the SDK tools, LZMA Utils and 7-Zip

What parameters these programs give to the encoders of SPEC-SDK.md, and what they write around the
streams. Section numbers "S.n" refer to SPEC-SDK.md. "Verified" means compared byte for byte with the
real program.

## 1. `.lzma` files

Header of 13 bytes: property byte (pb*5+lp)*9+lc, dictionary (4 bytes, little-endian, as in S.2 or
S.12), uncompressed size (8 bytes, little-endian; all FF = unknown). The LZMA stream follows. An end marker is
written exactly when the size is unknown (all programs below).

What the encoder knows, for all programs of this section: the data is read as a stream, its size is **never**
announced to the encoder (so the hash table follows the dictionary alone, S.4.1), and `reduce` is not
used. The dictionary only becomes smaller where a rule below says so.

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

- mc not given means 16 + fb/2, half of it for hc4 or hc5 (S.2, S.12.1); to 4.32 it is fixed (S.12.3).
- Dictionary from 15.05 without `-d`: the smallest 2^N >= file size, N = 16..24. For `-si`: 2^24. With `-eos` alone the
  file size still counts. Before 15.05 always 2^23, however small the file.
- The finder is given by name, so bt4 stays also for `-a0`: **fast parser with a tree**.
- Single-threaded finder by default in every release, also on Windows. `-mt` or `-mtN`, N > 1, selects the threaded one
  (S.4.4) with a tree and `-a1`; the makefile.gcc builds up to 19.00 are without threads and ignore it.
- `-si`: size field all FF and an end marker. Same for `-eos`.
- `-mf`: 4.23-4.32 bt2, bt3, bt4, bt4b, hc3, hc4 and Patricia finders; 4.34+ bt2, bt3, bt4, hc4; 21.02+ also bt5, hc5.
- `-fb` more than 255 is not announced by 4.23-4.27 (see S.12.4). `-d` up to 28 (4.23-4.32), 30, 31 (24.09+).

`-f86` (x86 filter) writes another format, 14 bytes of header: 1 if filtered, else 0; then property byte, dictionary, size as
above. Stream without marker. Encoder: up to 4.57 class defaults (S.12) with algo 2, fb 64, finder bt4; from 4.58 level 5
of S.2 with all defaults (fb 32, normal parser, bt4, threads 2 where built in) and memory input (size known to the hash table from
17.01). Dictionary as for the plain format. The data is encoded filtered, then unfiltered, and the smaller result is kept, unfiltered on equal
size; `-f86+` (4.49 on) always filters. The filter is x86 BCJ, start address 0. (Read from the source; not verified.)

### 1.2 LzmaUtil (`C/LzmaUtil`, later `C/Util/Lzma`, "7lzma"), from 4.58

`lzma e in out`, no options: level 5 of S.2 with every default, thus dictionary 16M (24.09+: 32M), fb 32, bt4, mc 32. Size always
in the header, no marker; the dictionary does **not** follow the file size. Verified for 4.61 to 26.06.

Threads: builds with makefile.gcc up to 19.00 single-threaded, from 21.02 two-threaded (also Windows builds: the default of 2
applies whenever threads are compiled in).

### 1.3 LZMA Utils 4.32.x: `lzma`

Verified with 4.32.7 (the other 4.32 releases are no longer offered; the change log names no change of the encoder or the
levels). Encoder S.12.3.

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
- Undocumented: `-A n` algo 0..2, `-D n` dictionary 2^n (0..28), `-F n` fast bytes; each replaces that column of the level,
  the finder stays.

### 1.4 Telling them apart

| | dictionary in the header | |
|---|---|---|
| SDK 4.23-9.38 | 2^23 | fb 128 |
| SDK 15.05+ | 2^16..2^24 by size | fb 128 |
| LzmaUtil | 2^24, 2^25 (24.09+) | fb 32 |
| LZMA Utils | table above | default 2^23 like the old SDK, fb 128 |

LZMA Utils -7 equals `lzma e` of SDK 4.30 and 4.32 byte for byte; both use S.12.3 with the same parameters.
