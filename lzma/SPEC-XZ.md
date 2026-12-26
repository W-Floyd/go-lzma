# The LZMA and LZMA2 encoder of XZ Utils (liblzma)

What an encoder must do to give the same bytes as liblzma, releases 5.0.0 to 5.8.5 (and 4.999.9beta).
Described from reading and experiment, not code. A model written from this text alone gives the same bytes
as 5.8.5 for some thousands of combinations of inputs and random options, in all formats below, preset
dictionaries and flushes included. The files made around this data are in [../xz/SPEC.md](../xz/SPEC.md),
the filters before it in [../xz/FILTERS.md](../xz/FILTERS.md).

All numbers are unsigned 32-bit unless said otherwise; no computation below overflows, except where noted.
`/` rounds down. `a[i..j]` includes both ends.

## Releases

For the same options the output of all releases is the same, but for these:

| releases | difference |
|---|---|
| 4.999.9beta | other [presets](#presets-of-4999beta), and hash chains have the default depth 8 + nice/4 |
| 5.0.0 to 5.0.8, and 5.2.1 and up | the behaviour described |
| 5.1.4beta, 5.2.0 | fast mode: a [different last test](#step-9-in-520). Normal mode is the same as in the others |
| up to 5.2.13 | nice below the number of bytes the match finder hashes is an error; from 5.3.5beta on it is raised to it |
| up to 5.8.4 | LZMA2: a [stored chunk above 65536 bytes](#stored-chunks-above-65536-bytes) comes out corrupt. No such input is known |
| 5.4.0 and up | have MicroLZMA (`lzma_microlzma_encoder`) and LZMA1 without end marker |

Checked: byte for byte equal within each group, over all match finders and both modes. 5.6.0 and 5.6.1 are
the same as their neighbours. Machine, endianness (from 5.0.0 on), word size, compiler options such as the
"small" build, and the sizes of the pieces in which the input is fed or the output fetched have no
influence. Threads do, see ../xz/SPEC.md.

## Options

| | meaning | range |
|---|---|---|
| lc, lp, pb | as in the format | lc + lp <= 4, pb <= 4 |
| dict | dictionary size | 4096 to 1610612736 (1.5 GiB), any value |
| mode | fast or normal | |
| mf | hc3, hc4, bt2, bt3, bt4 | H = 3, 4, 2, 3, 4 is the number of bytes hashed |
| nice | length that is good enough | 2 to 273 |
| depth | candidates per search | 0 means the default |

Normalization, in this order:

1. nice becomes max(nice, H). (Up to 5.2.13: nice < H is refused.) Everything below, prices too, uses this
   value.
2. depth 0 becomes 16 + nice/2 for bt*, and 4 + nice/4 for hc*. (4.999.9beta: 8 + nice/4 for hc*.) Any other
   depth is used as it is.

dict itself is used as given for the reach of matches, also when a header stores it rounded up.

### Presets

All have lc=3 lp=0 pb=2.

| preset | dict | mode | mf | nice | depth given | depth in effect |
|---|---|---|---|---|---|---|
| 0 | 2^18 | fast | hc3 | 128 | 4 | 4 |
| 1 | 2^20 | fast | hc4 | 128 | 8 | 8 |
| 2 | 2^21 | fast | hc4 | 273 | 24 | 24 |
| 3 | 2^22 | fast | hc4 | 273 | 48 | 48 |
| 4 | 2^22 | normal | bt4 | 16 | 0 | 24 |
| 5 | 2^23 | normal | bt4 | 32 | 0 | 32 |
| 6 | 2^23 | normal | bt4 | 64 | 0 | 48 |
| 7 | 2^24 | normal | bt4 | 64 | 0 | 48 |
| 8 | 2^25 | normal | bt4 | 64 | 0 | 48 |
| 9 | 2^26 | normal | bt4 | 64 | 0 | 48 |

Extreme (the "e" of -6e) keeps lc, lp, pb and dict, and sets normal, bt4, and

- 3e and 5e: nice 192, depth 0 (in effect 112);
- all others: nice 273, depth 512.

So 4e and 3e differ (same dict, other nice and depth); 5e and 6e too.

### Presets of 4.999beta

lc=3 lp=0 pb=2, dict 2^16 for 0 and 1, else 2^(17 + level). Depth is always 0, the default.

| preset | mode | mf | nice |
|---|---|---|---|
| 0 | fast | hc3 | 8 |
| 1 | fast | hc3 | 32 |
| 2 | fast | hc4 | 32 |
| 3, 4, 5 | normal | bt4 | 32 |
| 6 to 9 | normal | bt4 | 64 |

Extreme: normal, bt4, **lc 4**, nice 273, depth 512; dict of the level.

## The coder

This is that of the format; it is repeated to fix names and order.

**Probabilities** are 11 bits, start at 1024, and adapt by: bit 0: p += (2048 - p) >> 5; bit 1: p -= p >> 5.

**Range coder.** low (64 bits) = 0, range = 2^32 - 1, cache = 0, pending = 1. The operations of a symbol are
carried out in order; before **each** one (bit, direct bit, and the flush) stands the normalization: if
range < 2^24, shift, then range <<= 8. One test, not a loop.

- Shift: if low < 0xFF000000 or low >= 2^32: write the byte cache + (low >> 32), then pending - 1 times the
  byte 0xFF + (low >> 32) (mod 256), set pending = 0 and cache = (low >> 24) mod 256. In any case then
  pending += 1, low = (low mod 2^24) << 8.
- Bit with probability p: bound = (range >> 11) * p. 0: range = bound. 1: low += bound, range -= bound. Then
  adapt p.
- Direct bit, high bits first: range >>= 1; if the bit is 1, low += range.
- Flush: the normalization, then 5 shifts. Then the coder is as at the start again.

The first byte written is always 0.

The coded size, flush included, is always 5 + the number of shifts done by normalizations, the one before
the flush counted. The number of bytes written before the flush plus pending is 1 + the number of shifts so
far.

**State** 0 to 11, starts at 0. After a literal: 0 to 3 become 0, 4 to 9 become s - 3, 10 and 11 become s -
6. After a match: 7 if s < 7, else 10. After a long rep (length >= 2): 8 if s < 7, else 11. After a short
rep: 9 if s < 7, else 11.

**Reps** are four distances, all starting as 0. Distances are stored less 1: d stands for the byte d + 1
back.

**Position state** ps = pos mod 2^pb. pos counts the bytes since the last state reset, or since any point
before it: a constant added to all positions renames the contexts, and does not change the output. (The
releases do differ in this: with a preset dictionary, and after stored chunks, some count from another
point. It cannot be seen.)

**Order of the bits of a symbol**, with s the state before it:

| symbol | bits |
|---|---|
| literal | isMatch[s][ps]=0, literal |
| match, length l, distance d | isMatch[s][ps]=1, isRep[s]=0, matchLen(l), distance(d) |
| short rep | isMatch=1, isRep[s]=1, isRep0[s]=0, isRep0Long[s][ps]=0 |
| rep 0 | isMatch=1, isRep=1, isRep0[s]=0, isRep0Long[s][ps]=1, repLen(l) |
| rep 1 | isMatch=1, isRep=1, isRep0[s]=1, isRep1[s]=0, repLen(l) |
| rep 2, 3 | isMatch=1, isRep=1, isRep0[s]=1, isRep1[s]=1, isRep2[s]=0 or 1, repLen(l) |

Rep k moves its distance to the front, the ones before it one place back. A match pushes d in front and
drops the last.

**Literal** contexts: 2^(lc+lp) sets, chosen by ((pos mod 2^lp) << lc) + (previous byte >> (8 - lc)). The
previous byte is 0 before the first byte. If s < 7 a tree of 8 bits, else the "matched" form with the byte
at rep 0.

**Lengths** l - 2: 0 to 7: choice=0, low[ps] tree of 3 bits; 8 to 15: choice=1, choice2=0, mid[ps] of 3
bits; else choice=1, choice2=1, high of 8 bits. matchLen and repLen are two separate sets.

**Distance**: slot tree of 6 bits, set min(l - 2, 3). Slot of d: d itself for d < 4, else 2k + (bit k-1 of
d) where k is the number of the highest set bit. Slots 4 to 13: slot/2 - 1 low bits by a reverse tree, one
per slot. Slots 14 and up: slot/2 - 5 direct bits, then the low 4 bits with the reverse tree "align".

**End marker**: a match of length 2 and distance 0xFFFFFFFF, coded in the current state and position.

## Outline

The input is a preset dictionary (often empty), then the data. The match finder has a position m, the
encoder a position p <= m; m - p is the *read-ahead*. p and m start at the start of the data. *Search* gives
matches for position m and moves m by 1; *skip* of k moves m by k, with only the bookkeeping. avail is the
number of bytes from m to the end of the input.

LZMA1:

1. If there is no preset dictionary and there is at least one byte: skip 1, and code the first byte as a
   literal (state 0, pos 0, previous byte 0). p = 1. Normal mode does not run for it, so nothing is searched
   at 0.
2. While p is not at the end: the parser (fast or normal) gives one symbol; code it; p += its length.
3. Code the end marker, except where told otherwise. Flush.

LZMA2 has the same steps inside of [chunks](#lzma2). With a preset dictionary step 1 is left out: the first
byte goes through the parser as any other.

Not relevant to the output: the library works in a sliding buffer, and returns for more input when fewer
than 4370 bytes are ahead of m. That is enough for every look-ahead below, so the result is always that of
having the whole input at hand. (Checked with pieces of 1, 7, 1000 and 100000 bytes.) Only a [sync
flush](#sync-flush) changes it.

## Match finders

A search gives a list of pairs (length, distance), lengths strictly increasing, at most one per length.

### Hashes

T is the usual CRC-32 table (polynomial 0xEDB88320, reflected: T[1] = 0x77073096), b0 to b3 the bytes at m.

- h2 = (T[b0] xor b1) mod 2^10
- h3 = (T[b0] xor b1 xor (b2 << 8)) mod 2^16
- main hash of hc3, bt3: (T[b0] xor b1 xor (b2 << 8)) and mask
- main hash of hc4, bt4: (T[b0] xor b1 xor (b2 << 8) xor (T[b3] << 5)) and mask, the shift in 32 bits
- main hash of bt2: b0 + (b1 << 8)

mask: x = dict - 1; x |= x>>1; x |= x>>2; x |= x>>4; x |= x>>8; x = x >> 1; x |= 0xFFFF. If then x > 2^24,
it is 2^24 - 1 for hc3 and bt3, and x >> 1 for hc4 and bt4. For dict 2^k that is 2^(k-1) - 1, at least 2^16
- 1, and for four bytes with k >= 26: 2^(k-2) - 1.

Tables: each entry holds the last position with that hash, or none. hc3 and bt3 have h2 and main; hc4 and
bt4 have h2, h3 and main; bt2 only main.

A position q is *in reach* of m if m - q <= dict. Positions of a preset dictionary count too.

### Search

1. L = min(nice, avail). If avail < H: this position is not entered in any table, the result is empty; m +=
   1. End.
2. Read the entries for m in all tables (q2 from h2, q3 from h3, q from main), then put m in their place.
3. best = 1 for bt2, 2 for hc3 and bt3, 1 for hc4 and bt4. The list is empty.
4. hc3, bt3: if q2 is in reach and b[q2] = b[m]: best = the number of equal bytes at q2 and m, up to L (it
   is at least 2, given the hash); add (best, q2). Go to 6.
5. hc4, bt4:
   1. If q2 is in reach and b[q2] = b[m]: best = 2, add (2, q2), and r = q2.
   2. If q3 is in reach, q3 != q2, and b[q3] = b[m]: best = 3, add (3, q3), and r = q3.
   3. If the list is not empty: best = the number of equal bytes at r and m, up to L; the **last** pair gets
      this length. (An earlier pair keeps length 2.)
6. If the list is not empty and best = L: enter m in the chain or tree with q (as skip does), and go to 9.
7. hc4, bt4: best = max(best, 3).
8. Search the chain or tree from q, with best; this adds pairs and enters m.
9. m += 1.

bt2 has only steps 1, 2, 8 and 9.

**Extension.** M, the length of the longest match, is the length of the last pair, or 0. If it equals
**nice** (not L), M is extended: the number of equal bytes up to min(273, avail before the search). The pair
in the list keeps the length nice. M and the list are both used below.

### Chain (hc3, hc4)

next(m) = q, for each position entered. Then, with c = q and k = depth:

1. If k = 0 or c is none or not in reach of m: end. k -= 1.
2. c' = next(c).
3. If b[c + best] = b[m + best] and b[c] = b[m]: len = the number of equal bytes, up to L. If len > best:
   best = len, add (len, c); if len = L, end.
4. c = c'; go to 1.

next is kept for the last dict + 1 positions, so next(c) is always there for a c in reach. Up to depth
candidates are looked at.

### Tree (bt2, bt3, bt4)

Each position in reach has two children, *lower* (smaller strings) and *higher*. m becomes the root of the
tree of its main hash, and the old tree is split below it. There are two open places: S, to be filled with a
tree of strings smaller than that at m, is at first lower(m); G, for larger ones, higher(m). lenS = lenG =
0, c = q, k = depth.

1. If k = 0 or c is none or not in reach: S = none, G = none, end. k -= 1.
2. len = min(lenS, lenG). If b[c + len] = b[m + len]: len = the number of equal bytes from there on, up to L
   in all. Then
   1. in a search, if len > best: best = len, add (len, c);
   2. if len = L: S = lower(c), G = higher(c), end.
3. If b[c + len] < b[m + len]: S = c; the new S is the place higher(c); lenS = len; c = higher(c). Else: G =
   c; the new G is the place lower(c); lenG = len; c = lower(c).
4. Go to 1.

Children are kept for the last dict + 1 positions, as a ring. When a tree is cut at depth, the rest of it is
lost. A skip does the same without a list: it has the same depth and the same L, and its result, the tree,
does not depend on best.

### Skip

For each of the k positions:

1. If avail < H: enter nothing (as in a search).
2. Else read the main entry, enter m in **all** tables, and enter it in the chain (next(m) = q) or tree
   (with L = min(nice, avail)).
3. m += 1.

## Prices

Used by normal mode only. The price of a bit in 1/16 bits: P0(p) = R[p >> 4], P1(p) = R[(p xor 2047) >> 4],
where R is

	128 103  91  84  78  73  69  66  63  61  58  56  54  52  51  49
	 48  46  45  44  43  42  41  40  39  38  37  36  35  34  34  33
	 32  31  31  30  29  29  28  28  27  26  26  25  25  24  24  23
	 23  22  22  22  21  21  20  20  19  19  19  18  18  17  17  17
	 16  16  16  15  15  15  14  14  14  13  13  13  12  12  12  11
	 11  11  11  10  10  10  10   9   9   9   9   8   8   8   8   7
	  7   7   7   6   6   6   6   5   5   5   5   5   4   4   4   4
	  3   3   3   3   3   2   2   2   2   2   2   1   1   1   1   1

(R[i]: w = 16i + 8, c = 0; four times: w = w * w, c = 2c, and while w >= 65536: w = w >> 1, c += 1. R[i] =
161 - c.) The price of a tree symbol is the sum over its bits. A direct bit costs 16.

Prices of single flags, literals, and rep choices are always taken from the probabilities as they are at the
time of the search. These three are tables, which lag:

**Length prices**, for matchLen and repLen separately, and for each ps: the full price (choice bits
included) of each length 2 to nice. Each ps has a counter. The table for one ps is computed, and its counter
set to nice - 1, when the encoder starts and at each state reset (for all ps), and when the counter gets to
0. The counter goes down by 1 for each length *coded* with that set and that ps. The new table is computed
from the probabilities **before** they are adapted by this symbol: the refresh takes place when the symbol
has been determined but none of its bits coded. (The first bits of the symbol do not matter to the table,
its length bits do.)

**Distance prices.** For each length set j = min(l - 2, 3):

- slot price[j][slot] = price of the slot in its tree + 16 * (slot/2 - 5) for slots 14 and up;
- for d < 128 a table[j][d] = slot price[j][slot of d] + the price of the reverse tree bits of d (none for d
  < 4);
- a distance d >= 128 costs slot price[j][slot of d] + align price[d mod 16].

All of this but the align prices is computed at one time and remembered. nd counts the matches (not reps)
coded since; it is *due* at the start and after a state reset, and once nd >= 128.

**Align prices**: the 16 prices of the reverse tree align. na counts the matches with slot >= 14 coded
since; due at the start and after a state reset, and once na >= 16.

The two are refreshed, each if due (and its counter set to 0), only at the start of the normal parser with
no symbols queued and read-ahead 0. If the read-ahead is 1 there, the old prices stay for this round. The
end marker does not matter.

Match price(l, d, ps) = distance price + match length price[ps][l].

## Fast mode

list and M are the result of the search at p. b[p + ...] is the current text. far(a, b) means (b >> 7) > a:
b is much farther than a.

1. If the read-ahead is 0, search. If it is 1, use the list and M kept from the last call. Now m = p + 1.
2. av = min(273, bytes from p to the end). If av < 2: literal.
3. For each rep i = 0 to 3: if the first two bytes match, len = equal bytes up to av. If len >= nice: take
   rep i with len, at once (skip len - 1). Keep the longest in (repLen, repIdx), the first one among equals.
4. If M >= nice: take the match (M, distance of the last pair), skip M - 1.
5. If M >= 2: D = distance of the last pair. While the list has more than one pair, and M = length of the
   pair before the last + 1, and far(that pair's distance, D): drop the last pair, and take M and D from the
   new last one. After that, if M = 2 and D >= 128: M = 1. (If M was below 2, D = 0.)
6. If repLen >= 2 and one of: repLen + 1 >= M; repLen + 2 >= M and D > 512; repLen + 3 >= M and D > 32768:
   take rep repIdx with repLen, skip repLen - 1.
7. If M < 2 or av <= 2: literal. (The read-ahead is now 0.)
8. Search at p + 1; keep its list and its M' for the next call. If M' >= 2, with D' the distance of its last
   pair, code a **literal** (read-ahead 1) if any of:
   - M' >= M and D' < D
   - M' = M + 1 and not far(D, D')
   - M' > M + 1
   - M' + 1 >= M and M >= 3 and far(D', D)
9. For each rep i: if max(2, M - 1) bytes at p + 1 are equal to those at the rep's distance: literal
   (read-ahead 1).
10. Take the match (M, D), skip M - 2.

"Literal" is always a literal: fast mode never makes a short rep. In steps 3, 4, 6 the search at p was the
only one, so the skip counts from p + 1.

### Step 9 in 5.2.0

5.1.4beta and 5.2.0 compare M - 1 bytes, thus **one** byte when M = 2; the others two.

## Normal mode

The parser finds the cheapest way through a window of cells 0 to at most 4095; cell c stands for position p
+ c. It then hands out the symbols found one per call.

A cell has: price; from, the cell it is reached from; sym: literal, rep k with k = 0 to 3 (rep 0 of length 1
is a short rep), or match d; and the flags *compound* and *long compound*: the cell is reached by "literal,
then rep 0" or by "X, literal, then rep 0" where X is a match or rep, and for these X's symbol and the cell
where X starts. Its state and its four reps are settled when the cell becomes the current one.

### A call

1. If symbols are queued, hand out the next one. No search, no price refresh.
2. If the read-ahead is 0, refresh the distance and align prices that are due.
3. **Start.** If the read-ahead is 0, search. If it is 1, use the list and M that ended the last window. Now
   m = p + 1. s and reps are those of the coder, ps of p.
   1. av = min(273, bytes from p to the end). If av < 2: hand out a literal.
   2. repLens[i] for i = 0 to 3: equal bytes up to av, 0 if fewer than 2. r = the index of the longest, the
      first among equals.
   3. If repLens[r] >= nice: hand out rep r with that length; skip length - 1.
   4. If M >= nice: hand out the match (M, last distance); skip M - 1.
   5. cb = b[p], mb = the byte at rep 0. If M < 2 and cb != mb and repLens[r] < 2: literal.
   6. Cell 1: price of a literal (isMatch 0, then the literal in the form s asks for), from 0.
   7. If mb = cb: the price of a short rep: isMatch 1 + isRep 1 + isRep0 0 + isRep0Long 0. If **less** than
      cell 1's, it takes the cell.
   8. E = max(M, repLens[r]). If E < 2: hand out what cell 1 has (literal or short rep), length 1.
   9. Cells 2 to E get the price infinity (2^30).
   10. For i = 0 to 3 with repLens[i] >= 2, for l from repLens[i] down to 2: price = isMatch 1 + isRep 1 +
       choice of rep i + rep length price[ps][l]. If less than cell l's: it takes the cell. ("Choice" for
       rep 0 includes isRep0Long 1.)
   11. For l from (repLens[0] + 1 if repLens[0] >= 2, else 2) to M: d = the distance of the first pair in
       the list with length >= l; price = isMatch 1 + isRep 0 + match price. If less than cell l's: it takes
       the cell.
4. **Go on.** c = 1. While c < E:
   1. Search at p + c, giving list and M (kept, see step 3).
   2. If M >= nice: stop here, with this c. The read-ahead then includes the byte p + c.
   3. Settle cell c and extend from it (below); this may raise E.
   4. c += 1.
5. Walk back from cell c, and queue the symbols from 0 to c. Hand out the first.

When the loop ends with c = E, all bytes up to p + E have been searched, and once the queue is empty the
read-ahead is 0. When it ends by 4.2 it is 1, and the next call starts with the list kept, without a price
refresh.

### Settling cell c

From the cell's way: f = from.

- Not compound: st = state of cell f, then updated by the symbol (literal; short rep, if rep 0 and f = c -
  1; long rep; match). A cell reached from c - 1 by "rep 0" is always a short rep.
- Compound: the way is, in sequence, [X from cell x], literal, rep 0 to c. st = the state of the cell where
  it begins, updated by X (long rep or match; only if long compound), by a literal, and by a long rep.

The reps are those of the cell where the way begins, changed by the symbols (literals, short reps and rep 0
change nothing).

### Extending from cell c

P is the price of cell c, st and reps its state and reps, q = p + c, ps of q; cb = b[q]; mb = the byte at
reps[0]. full = min(bytes from q to the end, 4095 - c); lim = min(full, nice).

*Trying* a price for cell e: it takes the cell if **less** than the price there. Before a try beyond E, the
new cells E + 1 to e get the price infinity, and E = e. Cells between that get no way of their own keep
infinity; the literal step from the cell before gives them one.

1. litP = P + isMatch 0 + the literal's price. Try cell c + 1. nx = whether it took the cell. (c + 1 <= E
   always.)
2. matchP = P + isMatch 1; repP = matchP + isRep 1.
3. If mb = cb, and not (cell c + 1 has from < c and its sym is rep 0): the short rep's price is repP +
   isRep0 0 + isRep0Long 0. It takes cell c + 1 if **less than or equal**; then nx = true. (from and sym are
   those after step 1. "sym is rep 0" is true for compound cells too.)
4. If full < 2: done.
5. **Literal, rep 0.** If not nx and mb != cb: t = the number of equal bytes at q + 1 and reps[0], up to
   min(full, nice + 1) - 1. If t >= 2: with st2 = st after a literal and ps2 of q + 1: price = litP +
   isMatch[st2][ps2] 1 + isRep[st2] 1 + choice of rep 0[st2][ps2] + rep length price[ps2][t]. Try cell c + 1
   + t: compound. Only this length t, not the shorter ones.
6. start = 2. **Reps.** For i = 0 to 3, if the first two bytes at q match those at reps[i]:
   1. l = equal bytes up to lim. Raise E to c + l if it is lower (new cells: infinity).
   2. base = repP + choice of rep i. For t from l down to 2: try cell c + t with base + rep length
      price[ps][t].
   3. If i = 0: start = l + 1.
   4. **Rep, literal, rep 0.** u = the number of equal bytes after the byte q + l, that is from q + l + 1 on
      at the same distance, up to min(full, l + 1 + nice) - (l + 1); 0 if that limit is not positive. If u
      >= 2: st2 = st after a long rep, ps2 of q + l; price = base + rep length price[ps][l] +
      isMatch[st2][ps2] 0 + the literal b[q + l] in **matched** form (previous byte b[q + l - 1], match byte
      the one at the rep's distance); then st3 = st2 after a literal, ps3 of q + l + 1: + isMatch[st3][ps3]
      1 + isRep[st3] 1 + choice of rep 0[st3][ps3] + rep length price[ps3][u]. Try cell c + l + 1 + u: long
      compound, with X = rep i from c.
7. **Matches.** If M > lim: M = lim, and the list is cut: the first pair with length >= lim gets length lim
   and is the last.
8. If M >= start: raise E to c + M if it is lower. For t from start to M: d = the distance of the first pair
   with length >= t; price = matchP + isRep 0 + match price(t, d, ps). Try cell c + t. And if t is the
   length of that pair: **match, literal, rep 0**, with the same rule as in 6.4: l = t, distance d, st2 = st
   after a match, and the price of the match in place of that of the rep.

Since the tries come in this order, and ties keep the earlier one, the order matters.

Prices of literals in steps 1 and 6.4 use the position's context as in the coder. Only the matched form at
step 1 depends on st >= 7.

E stays at 4095 at most, as full is limited by 4095 - c.

### Walking back

The way ending in cell c is followed through "from". A compound cell stands for: rep 0 from cell from (which
is the one after the literal), a literal from from - 1, and if long compound X from its start to from - 1.
For compound cells "from" is the cell after the literal: c + 1 in step 5, c + l + 1 in step 6.4.

## LZMA2

A dictionary size is not in the data. The stream is a series of chunks and the byte 0x00.

**A chunk** begins when bytes not yet coded are left (p not at the end); at most the queue and the
read-ahead of the parser come over from the last chunk.

1. If a state reset is needed (below): all probabilities, the state, the reps and all prices are reset; the
   queue is empty.
2. The very first chunk without preset dictionary codes the first byte as a literal, as in LZMA1.
3. Before each symbol: the chunk ends if
   - U >= 2^21 - 273 = 2096879, with U the uncompressed bytes in this chunk so far; or
   - (bytes written by the range coder in this chunk) + pending + 4 >= 65536 - 4097 = 61439, that is, the
     size if flushed now without the last normalization is 61439 or more; or
   - no input is left (p at the end).
4. Flush the range coder. There is no end marker. C is the compressed size, flush included, headers not.
5. If C < U it is an LZMA chunk:
   - control byte: bits 0 to 4 are (U - 1) >> 16; the base is 0xE0 with new properties and dictionary reset,
     0xC0 new properties, 0xA0 state reset, 0x80 none;
   - (U - 1) mod 65536, big endian; C - 1, big endian; the properties byte (pb * 5 + lp) * 9 + lc, only for
     0xE0 and 0xC0; the C bytes.
6. If C >= U it is stored: U grows by the read-ahead, p = m, the queue is dropped (the bytes searched but
   not coded go into the chunk). Header: 0x01 with dictionary reset, else 0x02, then U - 1 big endian in 2
   bytes, then the U bytes. The next chunk needs a state reset. The match finder goes on as it is.

Properties and dictionary reset are due once, for the first chunk: properties until an LZMA chunk is
written, the dictionary reset until any chunk is written. With a preset dictionary there is no dictionary
reset. So:

| | first | after stored chunks only | after an LZMA chunk | after a stored chunk, later |
|---|---|---|---|---|
| LZMA | E0 | C0 | 80 | A0 |
| stored | 01 | 02 | 02 | 02 |

With a preset dictionary the first LZMA chunk is C0, a first stored one 02.

The probabilities, state, reps, length prices and their counters, nd and na all go on from an LZMA chunk to
the next. Only the range coder begins anew.

At the end of input: 0x00. Empty input gives only that byte.

**Example** of the size rule: random bytes give stored chunks of about 60600 bytes, not of 65536.

### Stored chunks above 65536 bytes

U plus read-ahead may exceed 65536 by a few bytes, if U is near 61440, C >= U, and the read-ahead is near
its maximum of 4094. 5.8.5 then writes two stored chunks, the first of 65536 bytes, the second (0x02) with
the rest. Up to 5.8.4 the size field has just the low 16 bits of U - 1, followed by all U bytes, which is
corrupt. From reading only: the release notes of 5.8.5 say that no file is known, and neither was one made
here.

## Dictionary size in headers

LZMA2 (one byte in the filter flags of .xz) and .lzma (4 bytes) both store dict rounded up to the next 2^n
or 2^n + 2^(n-1). In .lzma that is the number itself; in LZMA2 the byte is 2(n - 12) or 2(n - 12) + 1. The
encoder uses the size as given. raw LZMA1 filter properties (5 bytes, not used by .xz) have the exact size.

## .lzma (lzma_alone_encoder)

The properties byte, the dictionary size rounded up as above (4 bytes little endian), 8 bytes 0xFF (size
unknown), then the LZMA1 data, always with end marker. No release writes the size. Empty input too has the
end marker.

## LZMA1 raw

Same data without the 13 bytes. From 5.4.0 on there is a second filter id (LZMA1EXT) with which the end
marker can be left out; nothing else changes.

## MicroLZMA

lzma_microlzma_encoder, 5.4.0 (5.3.x alpha and beta too) and up; used by mkfs.erofs. An LZMA1 stream,
without end marker, of limited size, whose first byte (always 0) is replaced by the complement of the
properties byte. The output limit is the room in the output buffer; it has to be 6 or more.

As LZMA1, but after each symbol from the parser, *before* coding it: let Z be the coded size (see [the
coder](#the-coder)) if the stream ended with this symbol: 5 + the shifts done so far + those that this
symbol needs, the normalization before the flush included. If Z > limit, this symbol is dropped, and the
stream ends (flush) without it. No shorter or other symbol is tried. The first literal, that of step 1, is
not tested, and always fits.

The number of input bytes in the output is the sum of the lengths of the symbols coded; the caller is told
by the amount of input consumed. The output is often a few bytes shorter than the limit. Parsing does not
know of the limit, so the symbols are a prefix of those of the unlimited LZMA1 stream.

## Preset dictionary

Only for raw streams. If longer than the history buffer, only its tail is used; as matches reach dict bytes
at most, bytes farther than dict before the data do not matter as match sources. The tail beyond dict can
matter for the shape of trees (they are built from all positions given), so keep up to

    before + dict + dict/2 + (before + 273 + 4097)/2 + 2^19 + 4370

bytes, where before = 4096, or for LZMA2, if 4096 + dict < 65536 + 4097 (up to 5.8.4: < 65536): 65536 + 4097
- dict (up to 5.8.4: 65536 - dict).

The positions of the dictionary are skipped with the match finder, as if a sync flush followed (next
section). Then: no first literal; the previous byte of the first literal is the last of the dictionary; the
reps are 0 as always, so rep 0 is the last byte of the dictionary.

## Sync flush

LZMA_SYNC_FLUSH, raw LZMA2 and .xz only; xz uses it only for --flush-timeout. The input up to the flush is
treated as the end: chunk rules as above, no 0x00. Differences for the match finders:

- bt*: a position with avail < nice (not only < H) is not searched and not entered; hc*: avail < H as usual.
- Such positions are remembered, and are entered by a skip, in order, as soon as there is more input to
  code; with a new flush or end, the rules apply anew to them, now with the real avail.

After the flush the next chunk goes on without any reset (0x80). The search at the end of the flushed part
sees no more bytes than there are; reps are compared as at the end.

A full flush ends the .xz block; everything starts from nothing in the next one.
