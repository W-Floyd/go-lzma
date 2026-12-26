# Format of a split

What `Split.Bytes` returns. The format is fixed: version 1 will always be read. Numbers are varints
as in Go's `encoding/binary` and Protocol Buffers, unless a size is given: those are little-endian.

| size | |
|---|---|
| 7 | `LZMASPL` |
| 1 | version, 1 |
| 1 | flags: 1 LZMA2, 2 LZMA with an end marker, 4 fast mode |
| 1 | (pb * 5 + lp) * 9 + lc |
| 1 | match finder: 1 hc3, 2 hc4, 3 bt2, 4 bt3, 5 bt4 |
| | release of XZ Utils, like 50805 |
| | dictionary size |
| | nice |
| | depth, 0 for the default |
| | size of the data |
| | size of the output |
| | number of places |
| 4 | CRC-32 of the output up to the first place, or to the end |
| | the places |
| 4 | CRC-32 (IEEE) of all before it |

A place is behind any packet of LZMA, or any chunk of LZMA2:

| size | |
|---|---|
| | position in the data, from the last place or the start |
| | the same for the output. What the range coder holds back is not in it |
| 4 | CRC-32 of the output from here to the next place, or to the end |
| 1 | flags, for LZMA2: 1 the next chunk resets the state, 2 it needs properties |

With flag 1 that is all. Else there follow:

| size | |
|---|---|
| | how many positions the match finder is ahead |
| | number of packets that the parser has chosen but not coded, and those |
| | the state, as in [STATE.md](STATE.md). For LZMA2 the range coder is at its start |

A packet has a byte for its kind: 0 literal, 1 match, 2 short rep, 3 to 6 rep 0 to 3. For all but
literal and short rep its length follows, and for a match the distance less 1.

## Splits of .xz

`xz.Splits.Bytes`: `XZSPLIT`, the version 1 in a byte, the number of blocks, for each the size of its
split and the split, or 0 if it has none, and the CRC-32 of all that in 4 bytes.
