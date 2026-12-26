# State of a paused encoder

What `XZEncoder.State` returns. The format is fixed: version 1 will always be read. All numbers are
little-endian. The same input, options and position give the same bytes on every machine.

The state is without the dictionary size, the match finder and its depth. `Resume` must get the same
options as the encoder that was paused, and does not notice if those three differ.

P is 2^pb, and L is 2^(lc+lp).

| offset | size | |
|---|---|---|
| 0 | 1 | version, 1 |
| 1 | 1 | (pb * 5 + lp) * 9 + lc |
| 2 | 1 | mode: 0 fast, 1 normal |
| 3 | 1 | state, 0 to 11 |
| 4 | 2 | nice |
| 6 | 1 | matches since the distance prices are from, 0 to 127, or 128: they are renewed next. 0 in fast mode |
| 7 | 1 | the same for the align prices: 0 to 15, or 16. 0 in fast mode |
| 8 | 8 | position in the input |
| 16 | 4 * 4 | last four distances, less 1 |
| 32 | 8 | range coder: low, less than 2^33 |
| 40 | 4 | range coder: range |
| 44 | 4 | range coder: bytes held back that a carry can change, with cache, 1 to 65536 |
| 48 | 1 | range coder: cache |
| 49 | 1 | 0 |
| 50 | | probabilities, 2 bytes each |
| | | in normal mode: counters and prices, 2 bytes each |
| end - 4 | 4 | CRC-32 (IEEE) of all before it |

Probabilities are of 2048, that the bit is 0. A tree of n bits has 2^n of them, by the bits so far with a 1
in front; the first is not used and stays 1024. In this order:

| | count |
|---|---|
| is match | [12 states][P] |
| is rep, is rep 0, is rep 1, is rep 2 | 4 * [12] |
| is rep 0 long | [12][P] |
| distance slots | [4 length classes][64] |
| the bits below slots 4 to 13 | 115 |
| align | 16 |
| match lengths: choice, low, mid, high | 2, [P][8], [P][8], 256 |
| rep lengths | the same |
| literals | [L][0x300] |

In the 115, the probabilities of a slot are from (first distance - slot) on, each by the bits so far with a 1
in front.

Counters and prices, the latter in 1/16 bits, as [SPEC-XZ.md](SPEC-XZ.md) has them:

| | count |
|---|---|
| match lengths to code until their prices are renewed | [P] |
| the same for rep lengths | [P] |
| prices of match lengths 2 to nice | [P][nice - 1] |
| prices of rep lengths 2 to nice | [P][nice - 1] |
| prices of distance slots | [4][64] |
| prices of distances less 1 below 128 | [4][128] |
| prices of the lowest 4 bits | 16 |

`XZ.StateLen` has the length: 10,404 bytes for lc 2, lp 0, pb 1, nice 64 in normal mode.
