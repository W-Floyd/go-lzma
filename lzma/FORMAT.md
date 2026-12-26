# LZMA1, the .lzma file and LZMA2: format

What a decoder needs. Written from the public lzma-specification.txt (Igor Pavlov, 2015, public domain) and
from what xz 5.8.5 and 7-Zip 26.06 do with crafted streams. The .lz container is in
[../lzip/FORMAT.md](../lzip/FORMAT.md).

All numbers are unsigned. `x >> n`, `x << n`, `&`, `|` as usual, `[a, b)` is a half-open range. *Distance* is
the real distance, 1 for the byte before; D is distance - 1, which is what the stream holds.

## Parameters

| name | meaning | range |
|---|---|---|
| lc | high bits of the previous byte that choose the literal table | 0 to 8 |
| lp | low bits of the position that choose the literal table | 0 to 4 |
| pb | low bits of the position that choose other contexts | 0 to 4 |
| dictionary size | no distance may be greater | up to 2^32 - 1 |

They are packed in a **properties byte**: (pb * 5 + lp) * 9 + lc. A value of 225 or more is invalid.
The default 3, 0, 2 gives 0x5D. LZMA2, .xz and all of xz-utils refuse lc + lp > 4; 7-Zip takes them in LZMA1.

## Range decoder

State: *range* and *code*, both 32 bits.

- **Start.** Read 5 bytes. The first must be 0 (every decoder tested refuses anything else). The next four, highest first, are
  code. range = 0xFFFFFFFF.
- **Normalize.** If range < 2^24: range <<= 8, code = (code << 8 | next byte) mod 2^32. One step is always enough.
- **Bit with a probability p** (11 bits, the chance of a 0, out of 2048; starts at 1024). Normalize.
  bound = (range >> 11) * p.
  - code < bound: the bit is 0, range = bound, p += (2048 - p) >> 5.
  - else the bit is 1, code -= bound, range -= bound, p -= p >> 5.
- **Direct bit.** Normalize. range >>= 1. code >= range: the bit is 1, code -= range. Else 0. Highest bit first.

Whether to normalize before or after each bit is the same for the values, but not for the number of bytes read: a stream
ends normalized, so **normalize once more after the last bit** (or before looking at the end). A whole stream from any encoder then
has used exactly all its bytes and has **code = 0**. See [End](#end).

p stays within 31 to 2017, so it never becomes 0 or 2048.

**Trees.** A tree of n bits has probabilities t[1] to t[2^n - 1]. m = 1; n times: read a bit b with t[m], m = 2m + b.
The value is m - 2^n (the first bit read is the highest). A **reverse tree** is walked the same way, but the first bit read is
the lowest of the value.

## Contexts

Everything below is a probability, set to 1024 at the start (and at a state reset of LZMA2). S is the state (0 to 11),
P = position & (2^pb - 1), position being the number of bytes put out so far.

| name | size | use |
|---|---|---|
| match | 12 x 16, by S and P | 0 literal, 1 anything else |
| rep | 12, by S | 0 new distance, 1 one of the last four |
| rep0 | 12, by S | 0 the last distance, 1 an older one |
| rep0long | 12 x 16, by S and P | 0 a single byte, 1 a length follows |
| rep1 | 12, by S | 0 the second last, 1 older |
| rep2 | 12, by S | 0 the third last, 1 the fourth last |
| literal | 2^(lc+lp) x 0x300 | |
| slot | 4 trees of 6 bits | by length: 0 for 2, 1 for 3, 2 for 4, 3 for 5 and more |
| low distance bits | for each slot 4 to 13, a reverse tree of (slot >> 1) - 1 bits | |
| align | 1 reverse tree of 4 bits | |
| two length coders | choice, choice2, 16 low trees and 16 mid trees of 3 bits (by P), 1 high tree of 8 bits | one for new distances, one for repeated ones |

## Packets

Start: S = 0, D0 = D1 = D2 = D3 = 0. Loop:

1. match[S][P] = 0: **literal**. S = 0 if S < 4, S - 3 if S < 10, else S - 6, *after* the literal was read with the old S.
2. Else rep[S] = 0: **new match**. D3 = D2, D2 = D1, D1 = D0. Read a length with the first length coder, then D0
   (below). S = 7 if S < 7, else 10. D0 = 0xFFFFFFFF is a marker, not a match.
3. Else rep0[S] = 0 and rep0long[S][P] = 0: **short rep**: one byte from distance D0 + 1. S = 9 if S < 7, else 11.
4. Else a **rep match**: which distance is told by rep0[S], rep1[S], rep2[S] (stop at the first 0; for D0, rep0long[S][P]
   was 1). The chosen one moves to the front and those before it move back one place. Read a length with the second length
   coder. S = 8 if S < 7, else 11.

A match copies *length* bytes from distance D0 + 1, one after the other (so it may overlap itself).

**Literal.** The table is number ((position & (2^lp - 1)) << lc) + (previous byte >> (8 - lc)). The previous byte is
0 if there is none. With S < 7: a tree of 8 bits at offset 0 of the table. With S >= 7: let B be the byte at distance D0 + 1.
Walk with m = 1; for each bit take q, the next bit of B from the highest on, and use the probability at 0x100 * (1 + q) + m;
once a bit read differs from its q, use the offset 0 for the rest: the probability at m.

**Length.** choice = 0: 2 + low tree P. Else choice2 = 0: 10 + mid tree P. Else 18 + high tree. So 2 to 273.

**Distance.** Read a slot. Slot < 4: D = slot. Else n = (slot >> 1) - 1, D = (2 | slot & 1) << n plus n more bits:
slot < 14, the reverse tree of that slot; else n - 4 direct bits, shifted up by 4, plus the align tree.

P in steps 1 to 4 is that of the position at the start of the packet, for the length too.

## Markers and invalid packets

- D = 0xFFFFFFFF is the **end marker**. Encoders write it with length 2. xz and 7-Zip accept any length in it; lzip does not
  (there length 3 was once a sync marker, see lzip/FORMAT.md).
- Distance greater than the bytes put out so far, or than the dictionary size: an error in every decoder tested. This is so for
  the short rep and rep matches too: as the first packet they are errors, though D0 is 0. After one byte, a rep of any of the four
  is valid, at distance 1.
- The dictionary size to compare with is the one in the header, raised to 4096 if lower.
- A stream may start with a literal only (see above).

## End

A stream ends by its known size or by the end marker. Then, after a last normalization, code must be 0:

| | xz (.lzma) | 7-Zip (.lzma) |
|---|---|---|
| known size reached, no marker | ok | ok |
| known size reached, then marker | ok | ok |
| size unknown, marker | ok | ok |
| size unknown, no marker, input ends | error | error |
| marker before the known size | error | error |
| a literal or match goes on past the known size (match: the part that fits is put out) | error | error |
| code not 0 at the end | error | error |
| input ends within the 5 bytes of the encoder's flush | error | error |
| any byte after the end | error, all output given | error ("data after the end"), all output given |

Known size reached: if code (normalized) is 0 the stream is finished, and no marker is looked for; else a marker must follow. An encoder's
flush gives code 0, and a marker always makes it nonzero before.

An encoder that flushes writes the low 5 bytes of its range coder; so LZMA streams are 5 bytes at least, and an empty
one without marker is 5 zero bytes.

## The .lzma file

| offset | size | |
|---|---|---|
| 0 | 1 | properties byte |
| 1 | 4 | dictionary size, lowest byte first |
| 5 | 8 | uncompressed size, lowest byte first; all ones for "unknown", and then there must be an end marker |
| 13 | | the LZMA1 stream |

One stream per file, no checksum, no magic number. So real programs guess, and refuse valid files:

- Dictionary size: the xz command and 7-Zip take only 2^n, 2^n + 2^(n-1) (from 1 up) and 0xFFFFFFFF. 0, 4095, 5000, 65537 and
  0xFFFFFFFE are refused. The bare specification takes any.
- xz refuses lc + lp > 4.
- 7-Zip also refuses, as not an archive, a file whose first packets are bad.

A decoder for data of unknown origin should take all of these and leave refusals to an option.

## LZMA2

A sequence of chunks in one dictionary, ending in a byte 0x00. The properties hold only the dictionary size,
in one byte k: 40 is 2^32 - 1, less is (2 | k & 1) << (k / 2 + 11), and more than 40 is invalid. lc + lp <= 4.

A chunk starts with a control byte:

| control | then | what |
|---|---|---|
| 0x00 | nothing | the end |
| 0x01 | size - 1 in 2 bytes, the bytes | not compressed, dictionary reset |
| 0x02 | the same | not compressed, no reset |
| 0x03 to 0x7F | | invalid |
| 0x80 to 0x9F | sizes, stream | LZMA, nothing reset |
| 0xA0 to 0xBF | sizes, stream | LZMA, state reset |
| 0xC0 to 0xDF | sizes, properties byte, stream | LZMA, state reset, new properties |
| 0xE0 to 0xFF | sizes, properties byte, stream | the same and a dictionary reset |

Sizes (all highest byte first, unlike the rest): uncompressed size - 1 is 21 bits, the low 5 bits of the control byte and the next
two bytes; compressed size - 1 is the next two bytes. The properties byte is not counted in it. So an LZMA chunk gives
at most 2 MiB from at most 64 KiB; an uncompressed one holds at most 64 KiB.

- **State reset**: all probabilities 1024, S = 0, D0 to D3 = 0.
- **Dictionary reset**: nothing before it can be referred to, and the previous byte of the first literal counts as 0.
- Without a state reset, S, the distances and all probabilities go on from the last LZMA chunk, also over uncompressed chunks between.
- The range coder starts anew in every LZMA chunk (5 bytes, the first 0) and ends flushed: after the uncompressed size is reached, code
  is 0 and all bytes of the compressed size are used. Anything else is an error: too many bytes, too few, code not 0.
- No end marker within a chunk; no packet goes past the end of its chunk. Both are errors.
- The position goes on over chunks of either kind. Where it counts from is of no consequence: it only matters since the last state reset.
- The first chunk must reset the dictionary (0x01, or 0xE0 and up). After a dictionary reset the next LZMA chunk must set
  properties (0xC0 and up): also after an 0x01 in the middle of the stream, though properties were known. All these are checked by both
  decoders.
- Between 0x01 or 0x02 and 0x80: allowed, if there was an LZMA chunk since the last dictionary reset.

xz and 7-Zip agree on every case above.
