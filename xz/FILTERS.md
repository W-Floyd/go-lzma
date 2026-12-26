# The branch filters and delta of XZ Utils

The filters that may stand before LZMA2 in .xz, as liblzma 5.0.0 to 5.8.5 (and 4.999.9beta) computes them.
Described from reading and experiment, not code: a model that follows these rules gives the same bytes as
every release, in both directions, for data made to hit the special cases, for several start offsets, and
for all sizes of input pieces.

No release differs in what a filter does. They differ only in which filters they have:

| id | name | A | L | in |
|---|---|---|---|---|
| 3 | [delta](#delta) | | | all |
| 4 | [x86](#x86) | 1 | 5 | all |
| 5 | [powerpc](#powerpc) (big endian) | 4 | 4 | all |
| 6 | [ia64](#ia64) | 16 | 16 | all |
| 7 | [arm](#arm) (32-bit, little endian) | 4 | 4 | all |
| 8 | [armthumb](#armthumb) | 2 | 4 | all |
| 9 | [sparc](#sparc) | 4 | 4 | all |
| 10 | [arm64](#arm64) | 4 | 4 | 5.4.0 and up |
| 11 | [riscv](#riscv) | 2 | 8 | 5.5.2beta and up (stable: 5.6.0) |

5.3.5beta has the arm64 filter with today's transform, but under the temporary id 0x3FDB87B33B27020B and as
`--experimental-arm64`. Later releases do not know that id.

## Common rules of the branch filters (4 to 11)

**What they do.** They keep the length of the data. A filter goes from the first byte to the last and, where
it sees a branch instruction, replaces the relative target by an absolute one (encoding) or back (decoding).

**Position.** `pos` is the start offset plus the index of the byte in the filter's input, modulo 2^32. Each
block begins again at the start offset, with fresh state.

**Start offset** is a multiple of A below 2^32; others are an error. Default 0.

**Properties in the filter flags.** None (length 0) if the start offset is 0, also if it was given as 0.
Else 4 bytes, the start offset little endian.

**The end.** An instruction is looked at only if L bytes from its first byte on are there. The last bytes,
too few for that, are copied. (For x86 that is any opcode in the last 4 bytes; for riscv any instruction
that begins in the last 7, even a 4 byte one.) The end is that of the block, never that of a buffer: the
sizes of the pieces in which the data come have no influence.

**In a chain** each filter sees the output of the one before it. What LZMA2 gets is exactly the filtered
block, and its result is the same as if those data came without a filter. The branch filters refuse a sync
flush. At most three filters stand before LZMA2, and the same one may occur twice.

Below, `+-` means + when encoding and - when decoding. All arithmetic is modulo 2^32. `w[a..b]` are bits a
down to b of w, bit 0 is the lowest. The state of all but x86 is nothing but pos.

## x86

Opcodes E8 and E9 with a 32-bit little endian displacement after them. A byte is *extreme* if it is 00 or
FF.

State: `mask`, 3 bits, first 0. Bit 2 stands for the byte 1 before the current one, bit 1 for the one 2
before, bit 0 for the one 3 before. A bit is set if an opcode stood there and was skipped.

At byte i, with at least 5 bytes from i on:

1. If b[i] is not E8 or E9: mask = mask >> 1, go to i + 1.
2. Convert only if b[i+4] is extreme, and
   - mask is 0, or
   - mask has exactly one bit set and the byte b[i + 1 + (mask >> 1)] is not extreme. (For mask 1, 2, 4
     these are b[i+1], b[i+2], b[i+3]: the byte that was the highest one of the displacement of the skipped
     opcode.)
3. If not: mask = (mask | 8) >> 1, go to i + 1.
4. Converting: p = pos + 5; v = the 4 bytes from i + 1; v = v +- p.
5. If mask is not 0: let j = 8 * (mask >> 1). If the byte v[j+7..j] is extreme, then v = (v xor (2^(j+8) -
   1)) +- p. This is done once at most.
6. Keep the low 25 bits of v, and set bits 25 to 31 all to the value of bit 24. Store v at i + 1.
7. mask = 0, go to i + 5.

Decoding is the same with the other sign; all tests look at the bytes as they are at that moment, in the
encoded data.

5.8.5 has a new version of this filter, with the same result. Before it, says the release note, data could
be corrupted if one call passed the filter more than 4 GiB. The programs never do; this was not tried.

## powerpc

Words big endian at every multiple of 4. If w[31..26] is 010010 and w[1..0] is 01:

    a = w & 0x03FFFFFC
    a = a +- pos
    w = 0x48000001 | (a & 0x03FFFFFC)

## arm

Words little endian at every multiple of 4. If w[31..24] is EB:

    a = w[23..0] * 4
    a = a +- (pos + 8)
    w = 0xEB000000 | a[25..2]

## armthumb

Halfwords h, l little endian, at i and i + 2, i going in steps of 2. If h[15..11] is 11110 and l[15..11] is
11111:

    a = (h[10..0] * 2048 + l[10..0]) * 2
    a = a +- (pos + 4)
    h = 0xF000 | a[22..12],  l = 0xF800 | a[11..1]

and go on at i + 4. Else at i + 2.

## sparc

Words big endian at every multiple of 4. If w[31..22] is 0100000000 or 0111111111:

    a = w * 4            (the top two bits are lost)
    a = a +- pos
    a = a / 4            (logical shift)
    w = 0x40000000 | (0x3FC00000 if a[22] else 0) | a[21..0]

## ia64

Bundles of 16 bytes, as a 128-bit little endian number, at every multiple of 16. The low 5 bits are the
template. It says which of the slots 0, 1, 2 may hold a branch:

| template | slots |
|---|---|
| 16, 17, 24, 25, 28, 29 | 2 |
| 18, 19 | 1, 2 |
| 22, 23 | 0, 1, 2 |
| others | none |

Slot k is the 41 bits s from bit 5 + 41 k on. If s[40..37] is 5 and s[11..9] is 0:

    a = (s[36] * 2^20 + s[32..13]) * 16
    a = a +- pos                         (pos of the bundle, for all slots)
    a = a / 16                           (logical shift)
    s[32..13] = a[19..0],  s[36] = a[20]

The other bits stay, s[35..33] too.

## arm64

Words little endian at every multiple of 4.

**BL**, w[31..26] is 100101:

    w = 0x94000000 | ((w +- pos/4) & 0x03FFFFFF)

**ADRP**, w[31] is 1 and w[28..24] is 10000:

    a = w[23..5] * 4 + w[30..29]         (21 bits)
    if (a + 0x20000) & 0x1C0000 is not 0: leave w as it is
    a = a +- pos/4096
    w[30..29] = a[1..0],  w[20..5] = a[17..2],  w[23..21] = 111 if a[17] else 000

The other bits stay. The test lets through only targets within 512 MiB. Encoded words pass it, too, so that
decoding finds them. Both divisions of pos are logical shifts of the 32-bit value.

## riscv

Everything little endian unless said otherwise. i goes in steps of 2, with at least 8 bytes from i on. w is
the word at i, q the word at i + 4. Go by the first byte and the low 7 bits:

### JAL: the first byte is EF

If any of w[11], w[10], w[8] is set, go to i + 2. (Only the registers 1 and 5 pass, as w[7] is set and w[9]
is free.)

The 20 bits above w[11..0] hold bits 20 to 1 of an offset, normally in a mixed order: w[31] is bit 20,
w[30..21] bits 10 to 1, w[20] bit 11, w[19..12] bits 19 to 12. The encoded form holds bits 20 to 1 of the
address in big endian order: bits 20 to 17 are in the high half of the byte i + 1, bits 16 to 9 in the byte
i + 2, bits 8 to 1 in the byte i + 3.

- Encoding: gather the offset, add pos, store as the encoded form.
- Decoding: gather the address, subtract pos, store as the normal form.

The low half of byte i + 1 stays. Go to i + 4.

### AUIPC: w[6..0] is 0010111

Let rd = w[11..7].

**rd is not 0 or 2.** If q[1..0] is not 11, or q[19..15] is not rd: go to i + 6. Else, a pair:

- Encoding: a = (w & 0xFFFFF000) + (q[31..20] as a signed 12-bit number) + pos. The word at i becomes 0x117
  | (q[19..0] << 12), and the four bytes from i + 4 on become a, **big endian**.
- Decoding: the word at i becomes 0x117 | (q[19..0] << 12), and the word at i + 4 becomes (w & 0xFFFFF000) |
  q[31..20]. (No pos, no sign.)

Go to i + 8.

**rd is 0 or 2.** Let r = w[31..27]. If rd is 0, or w[13..12] is not 11, or r is 0 or 2: go to i + 4. Else:

- Encoding: the word at i becomes 0x17 | (r << 7) | (q & 0xFFFFF000), and the word at i + 4 becomes
  w[31..12] | (q[11..0] << 20).
- Decoding: a = the four bytes from i + 4 on, **big endian**, minus pos. The word at i becomes 0x17 | (r <<
  7) | ((a + 0x800) & 0xFFFFF000), and the word at i + 4 becomes w[31..12] | (a[11..0] << 20).

Go to i + 8.

So the first case of encoding and the second of decoding are the real conversion; the other two exist to
make the transform reversible for data that look encoded already.

### Everything else

Go to i + 2.

## delta

`dist` is 1 to 256. The property is one byte, dist - 1, and always there.

    encoding: out[i] = in[i] - in[i - dist]
    decoding: out[i] = in[i] + out[i - dist]

modulo 256, with 0 for all bytes before the start of the block. There is no end case and no start offset,
and a sync flush is allowed.
