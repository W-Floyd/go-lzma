# Format of an index

What `Index.Bytes` returns. The format is fixed: version 1 will always be read. Numbers are varints
as in Go's `encoding/binary` and Protocol Buffers, unless a size is given: those are little-endian.

| size | |
|---|---|
| 7 | `LZMAIDX` |
| 1 | version, 1 |
| 4 | CRC-32 of the first 64 bytes of the file and its last 64, or of all of it twice if it is shorter |
| | size of the file |
| | number of parts, and then the parts in the order of the data |
| 4 | CRC-32 (IEEE) of all before it |

A part:

| size | |
|---|---|
| 1 | flags: 1 LZMA2, 2 there must be an end marker, 4 a zero is before the data, as in version 0 of lzip |
| 1 | (pb * 5 + lp) * 9 + lc, not used for LZMA2 |
| 4 | dictionary size |
| | offset in the file |
| | size in the file |
| | size of the data |
| | number of filters, and for each its number in `.xz`, the size of its properties, and those |
| | number of points, and then the points |

A point:

| | |
|---|---|
| offset in the file | from the last point, or from the start of the part |
| offset in the data | the same |
| size of the state | |
| compressed size of the state | |
| the state | LZMA with lc 3, lp 0, pb 2, without header and end marker |

A state is of what is before the offset in the file. It has:

1. For each filter, in the order of the file:
   - What it keeps: for Delta the last bytes of output, as many as its distance. For others its
     position, 4 bytes, and for x86 one more: a bit for each of the last 3 bytes that is an opcode and
     was not changed, 4 for the last.
   - 1 byte, how many bytes it got but could not give yet, and those. The offset in the data is before
     them.
2. A byte: 0 if LZMA2 empties the dictionary next, and then there is nothing else, or 1.
3. For LZMA2, a byte: 1 if there was no LZMA chunk yet, then the position in 4 bytes and the window
   follow. 2 if new properties must come before the next LZMA, or 0.
4. The decoder:

| size | |
|---|---|
| 1 | (pb * 5 + lp) * 9 + lc |
| 1 | state, 0 to 11 |
| 4 | position, modulo 2^32 |
| 4 * 4 | last four distances, less 1 |
| 4 | range |
| 4 | code |
| 2 | how many bytes of the last match are not in the data yet |
| | probabilities, 2 bytes each, in the order of [STATE.md](../lzma/STATE.md) |
| to the end | the window: the data before, up to the size of the dictionary |

For LZMA2, points are only between chunks, and range and code are not used.
