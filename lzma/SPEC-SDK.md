# The LZMA SDK / 7-Zip encoder

What the LZMA and LZMA2 encoders of the LZMA SDK (and 7-Zip, same code, same version numbers) write,
byte for byte. The decoder side is assumed known (probabilities, states, tree coders). Files written
by programs, and what options they pass, are in SPEC-SDK-FILES.md.

Everything here (4.58 and later; older ones see section 12) was checked with a separate model written from these rules: about
25,000 runs with random options and 8 random inputs each against the oracles of 26 releases, and
inputs of 13 to 20 MiB. No difference was left.

## 1. Releases

`x.y` below is the SDK release. Releases in one row write the same bytes for the same normalized
parameters; 7-Zip releases of the same number contain the same encoder.

| Parser group | Differs from the next row by |
|---|---|
| 4.23 - 4.27 | tests against fb, composites (12.4) |
| 4.30 - 4.32, LZMA Utils 4.32.x | finder, both parsers, refresh (12.3) |
| 4.34 - 4.43 | near matches of the finder, end of input (12.2) |
| 4.49 - 4.57 | price scale, parameters (12.1) |
| 4.58 | fast parser, end of input (section 11) |
| 4.59 - 18.05 | 4096-cell optimum window, table refresh rules, some tie-breaks (section 10) |
| 18.06 - 26.06 | - (sections 5 to 9) |

Independent of the parser:

| Item | Boundaries |
|---|---|
| hash table size also limited by the data size | from 17.01 |
| five-byte hash (bt5, hc5) | from 21.02; before, 5 means 4 |
| default hash bytes without tree (levels 0-4) | 4; from 21.02: 5 |
| three-byte hash with a big table, threaded finder | another hash from 21.02 |
| `hashbits` parameter | from 23.01 |
| default dictionary | 4.58-17.00, 17.01-19.00, 21.02-24.08, 24.09-26.06 |
| dictionary limited by the data size (`reduce`) | none before 9.21; 9.21-9.22; 9.35-21.02; 21.03+ |
| dictionary as written in the 5 property bytes | 4.58-9.38; 15.05-21.02; 21.03+ |
| LZMA2 | from 9.04; block rules 9.04-9.22, 9.35-17.00, 17.01+ |

Encoders up to 4.57 have their own parameters, see section 12.

What the output depends on:

- **Threads.** The two-thread match finder (`threads` > 1, the default for levels 5-9) gives other
  bytes than the single-threaded one in rare cases (section 4.4). It is deterministic: neither
  timing nor the number of cores matters, only whether it is used. For LZMA2, the number of block
  threads decides whether the data is cut into blocks (section 9).
- **Data size.** From 17.01 the size known in advance limits the hash table. It is known for memory
  input, and for streams only when the caller announces it; otherwise it counts as infinite.
- **Not** on read sizes, buffer sizes, CPU type or endianness. (32-bit builds from 24.09 on have
  other default dictionaries.)

## 2. Parameters

Defaults and normalization, in this order. "unset" is -1 (0 for dict and mc).

1. level: unset (negative) means 5.
2. dict, if 0:

   | level | 4.58-17.00 | 17.01-19.00 | 21.02-24.08 | 24.09+ (64-bit) |
   |---|---|---|---|---|
   | 0 | 16K | 16K | 64K | 64K |
   | 1 | 64K | 64K | 256K | 256K |
   | 2 | 256K | 256K | 1M | 1M |
   | 3 | 1M | 1M | 4M | 4M |
   | 4 | 4M | 4M | 8M | 16M |
   | 5 | 16M | 16M | 16M | 32M |
   | 6 | 32M | 32M | 32M | 64M |
   | 7 | 64M | 32M | 32M | 128M |
   | 8 | 64M | 64M | 64M | 256M |
   | 9 | 64M | 64M | 64M | 256M |

   32-bit builds of 24.09+: levels 0-6 the same, 7 and up 64M.
3. If dict > reduce (reduce: known data size, unset = infinite):
   - before 9.21: no such parameter;
   - 9.21, 9.22: for i = 15..30: if reduce <= 2<<i take 2<<i, else if reduce <= 3<<i take 3<<i;
   - 9.35 - 21.02: the same for i = 11..30. (The result may exceed the dict asked for: dict 5000,
     reduce 4500 gives 6144.)
   - 21.03+: dict = min(dict, max(reduce, 4096)).
4. lc 3, lp 0, pb 2 if unset.
5. algo: 0 for level < 5, else 1. algo 0 is the **fast** parser, any other the **normal** one.
6. fb: 32 for level < 7, else 64. Later clamped to 5..273.
7. bt (tree instead of chains): 0 if algo = 0, else 1.
8. hash (bytes hashed): 4; from 21.02: 4 if bt, else 5. Then, in use:
   - bt: values < 2 become 2; 2 and 3 stay; 4 and up become 4, from 21.02 5 and up become 5;
   - no bt: 4, from 21.02 5 and up become 5.
9. mc (cut value): 16 + fb/2 (integer division, with fb **before** clamping), halved (integer) if
   not bt.
10. threads: 2 if bt and algo, else 1. The threaded finder is used if threads > 1 and bt and algo
    != 0.

Errors: lc > 8, lp > 4, pb > 4; dict > 1G (4.58-9.38), > 1.5G (15.05-21.02). From 21.03 dict is
capped at 3840M, no error. From 21.03 a dictionary of exactly 2G or 3G searches one byte less far.

**Property bytes**: byte 0 = (pb*5+lp)*9+lc, bytes 1-4 the dictionary, little-endian, rounded:

- 4.58 - 9.38: smallest of 2<<i, 3<<i (i = 11..30) that is >= dict.
- 15.05 - 21.02: dict >= 4M: up to a multiple of 1M (unchanged if within 1M of 4G); smaller: as
  above.
- 21.03+: dict >= 2M: up to a multiple of 1M (unchanged if that overflows); smaller: smallest of the
  2<<i, 3<<i >= dict, starting at 4096.

The rounded value is only written, never used by the encoder.

## 3. Prices

All prices are unsigned 32-bit integers in 1/16 bit. INF = 2^30.

- `P[k]`, k = 0..127: w = 16k+8, b = 0; four times: w = w*w, b = 2b, while w >= 2^16: w = w>>1, b =
  b+1. Then P[k] = 176 - 15 - b.
- cost(p, bit) for an 11-bit probability p of a 0 bit: P[p>>4] for bit 0, P[(p XOR 2047)>>4] for
  bit 1.
- Tree and reverse tree symbols, literals (plain or matched) cost the sum over their bits, each with
  the probability that would be used to code it, all taken at the current state of the model.

**Tables**, computed now and then, used stale in between (refresh: sections 7 and 10):

- `LEN[ps][len]` and `REPLEN[ps][len]`, len 2..fb, for the match and the repeat length coder.
- `SLOT[ls][slot]`, ls = min(len-2, 3), slot < 2*n where n is the smallest number >= 7 with dict <=
  2^n (at most 32): cost of the 6-bit slot tree, plus for slot >= 14 16*(slot/2 - 1 - 4) for the
  direct bits.
- `DIST[ls][d]` for d (distance - 1) < 128: SLOT of its slot plus the reverse tree bits for d >= 4.
- `ALIGN[a]`, a = 0..15: the 4-bit reverse align tree.

Match distance cost with length len: DIST[ls][d] if d < 128, else SLOT[ls][slot(d)] + ALIGN[d AND
15].

Choice costs (isMatch, isRep, isRepG0.., isRep0Long) and literals are **not** tabled: they always
use the probabilities of the moment. (During one optimum search nothing is coded, so they are
constant.)

## 4. Match finders

Positions count from 0 here. "None" is an empty table entry. `avail` = bytes from the position to
the end of the input. The finder is called for every position in order, either to get matches or to
only insert. Matches come as pairs (len, d), d = distance - 1, len strictly growing.

### 4.1 Hashes

crc[] is the CRC-32 byte table (polynomial 0xEDB88320, reflected). For the bytes b0..b4 at a
position:

    t  = crc[b0] XOR b1
    h2 = t AND 1023
    u  = t XOR (b2 << 8)
    h3 = u AND 65535
    v  = u XOR (crc[b3] << 5)
    hash 2 bytes: b0 + 256*b1
    hash 3 bytes: u AND mask
    hash 4 bytes: v AND mask
    hash 5 bytes: (v XOR (crc[b4] << 10)) AND mask

`mask` (not for 2 bytes): with s = dict, from 17.01 s = min(dict, data size if known):

1. x = max(s,1) - 1 with all bits below its top bit set to 1; x = x >> 1.
2. If x >= 2^24: for 3 bytes x = 2^24 - 1; otherwise x = x >> 1.
3. x = x OR 0xFFFF; for 5 bytes also OR 0x3FFFF.

mask only shows in the output because colliding positions use up the cut value.

With `hashbits` = b > 0 (23.01+), b limited to 24 (3 bytes) or 32: mask = (2^b - 1) OR 0xFFFF (OR
0x3FFFF for 5 bytes), then limited by m(dict) and m(data size), m(s) being the steps above without
the shifts (for 3 bytes at most 2^24 - 1).

There are up to three head tables: H2 (by h2) if 3 or more bytes are hashed, H3 (by h3) if 4 or
more, and HM (by the main hash). Each keeps the last position inserted.

### 4.2 One position, single-threaded

lim = min(fb, avail). A candidate q for position p is **valid** if not none and p - q <= dict.

1. If lim < number of hash bytes: no matches, **nothing is inserted**.
2. Take the candidates c2 = H2[h2], c3 = H3[h3], c = HM[hash]; put p into all of them.
3. If only inserting, go to 6 with nothing to report.
4. Near candidates. best = hash bytes - 1.
   - 2 bytes: none.
   - 3 bytes: if c2 is valid and its first byte equals b0, it is the near match with n = 2.
   - 4 or 5 bytes: if c2 is valid and its first byte equals b0: report (2, c2); if its third byte
     also equals b2, this is the near match with n = 3 (changes the reported length). If that did
     not give n = 3, and c3 is valid with first byte b0: report (3, c3), this is the near match with
     n = 3.
   Comparing the first byte is enough, the hash settles the others.
5. If there is a near match (n = 3, or n = 2 for 3 bytes): extend it from n on, up to lim. Its
   reported length becomes the length L found. best = max(best, L). If L = lim: insert into the tree
   or chain without reporting (6), done. (A (2, c2) pair without third byte stays as it is.)
6. Search the tree or chain from c, reporting only lengths > best.

**Tree** (bt). Every position has a left and a right link. left = right = the two links of p to be
filled, lenL = lenR = 0, cut = mc.

1. If c is not valid or cut = 0: set both open links to none, stop. (Test before each visit.)
2. cut = cut - 1. len = min(lenL, lenR); extend len while bytes of c and p are equal and len < lim.
3. If reporting and len > best: best = len, report (len, c).
4. If len = lim: the open "smaller" link takes c's left link, the open "greater" link takes c's
   right link, stop.
5. If c's byte at len is smaller than p's: the open "smaller" link is set to c; from now on the open
   "smaller" link is c's right link, next c = its old value, lenL = len. Otherwise the open
   "greater" link is set to c, becomes c's left link, next c = its old value, lenR = len.

Initially the open "smaller" link is p's left link and the open "greater" one p's right link. A
position whose tree insertion is skipped does not exist (step 4.2.1 happens only at the end of the
input).

**Chain** (hc). Each position has one link: link[p] = c. Reporting: cut = mc; while c is valid and
cut > 0: cut = cut - 1; q = c; c = link[c]; if the byte of q at offset `best` equals p's, compare
from the start up to lim; if len > best: best = len, report (len, q), stop if len = lim. Inserting
only sets the link.

The chain test at offset `best` never reads behind the input because best < lim there.

### 4.3 What the parser sees

`read` = get the matches of the next position. `longest` = length of the last pair (0 if none); if
it equals fb it is extended by further comparison up to min(avail, 273). The pair itself keeps fb.
`skip n` = insert n positions without matches.

### 4.4 The threaded finder

Only with bt. The tree part is computed ahead by other threads, the near candidates later; results
are deterministic. Differences to 4.2:

1. **Tree part**: done if avail >= hash bytes (lim = min(fb, avail)), always over all lengths, with
   best starting at hash bytes - 1; the pairs T are found without any regard to near candidates.
2. **Near part** (3, 4, 5 bytes): c2 and c3 are taken from H2, H3, and these updated, whenever avail
   allows it (H2 needs 2 bytes, H3 3). If T is empty and avail < 4: nothing is reported. Otherwise a
   candidate is used if its first byte equals b0 and its distance is <= the first d of T, that is,
   it is strictly nearer than T's first match; or <= dict if T is empty.
   - 3 bytes: c2 is reported with length 2, never longer.
   - 4 bytes: c2 is reported with length 3 if its third byte equals b2, and c3 is not looked at;
     else with length 2, and then c3 with length 3.
   - 5 bytes: the same, but length 3 becomes 4 if the fourth byte also equals b3.
   Lengths are never extended beyond that. T follows.
3. **Big hash**: another main hash if the table is large, namely mask >= 2^24 - 1 (which needs
   dict > 16M and data > 16M, or `hashbits`); before 17.01 if dict > 16M, whatever the data size. With
   r = b1 + 256*b2 + 65536*b3:
   - 3 bytes: b0 + 256*b1 + 65536*b2; before 21.02 the normal hash
   - 4 bytes: (crc[b0] XOR r) AND mask
   - 5 bytes: (crc[b0] XOR r XOR (crc[b4] << 5)) AND mask

So the output differs from the single-threaded one only if a near match is not met in the tree
within the cut value, if big-hash collisions differ, or at the last 3 or 4 positions: with exactly 3
bytes left 3-byte hashing gives nothing (single-threaded: c2), and with exactly 4 left 5-byte
hashing still gives near candidates (single-threaded: nothing).

## 5. Frame of the encoder

State 0, all four reps 1 (stored as distance - 1 = 0), all probabilities 1024.

Range coder: low = 0 (33 bits), range = 2^32 - 1; bound = (range >> 11) * p; bit 0: p += (2048-p) >>
5; bit 1: p -= p >> 5; after each bit, while range < 2^24, shift out 8 bits. The first byte written
is always 0. At the end five shifts (the low 32 bits and the pending byte). Nothing is trimmed.

1. Empty input: only the end marker, if asked for, and the five shifts.
2. The first byte is always a literal, coded plainly (state 0, position 0, previous byte 0), after
   one `read`, whose result is dropped.
3. Until the input ends: the parser chooses an item, it is coded, position += its length. `ahead` is
   the number of positions the finder is ahead of the coder (0 or more). Whenever ahead = 0 after an
   item: refresh tables (normal parser), stop at the end of the input, for LZMA2 check the chunk
   limits.
4. End marker (`eos`): a match of length 2 with slot 63 in the current state, 26 direct 1-bits and 4
   align bits 1.

After an item the state, reps and probabilities follow the format. A match is "aligned" if d >= 128
- these use the align tree.

"Literal context matched" below: state >= 7 codes the literal with the match byte at rep0.

## 6. Fast parser (algo 0), 4.59 and later

One call returns one item. No prices are used. n = min(avail, 273), all d = distance - 1.

1. If ahead = 0: `read`. Otherwise use the matches saved by the previous call.
2. If n < 2: literal.
3. For rep i = 0..3: if its first two bytes match, L = its length up to n. If L >= fb: emit rep i
   with L at once, `skip` L-1. Remember the first of the longest (strict >), length R.
4. If longest >= fb: emit the last pair's d with `longest`, skip longest-1.
5. If longest >= 2: M, D = last pair. While there is an earlier pair (M', D') with M = M'+1 and
   (D >> 7) > D': take it as (M, D). Then if M = 2 and D >= 128: M = 1.
6. If R >= 2 and (R+1 >= M, or R+2 >= M and D >= 512, or R+3 >= M and D >= 32768): emit the rep,
   skip R-1. (D = 0 without a match.)
7. If M < 2 or n <= 2: literal.
8. `read` the next position (its result is kept for the next call); N, E = its `longest` and last d.
   If N >= 2 and any of
   - N >= M and E < D
   - N = M+1 and not (E >> 7) > D
   - N > M+1
   - N+1 >= M and M >= 3 and (D >> 7) > E

   then literal.
9. If at the next position any rep (the current ones, unchanged) matches max(2, M-1) or more bytes:
   literal.
10. Emit the match (M, D), skip M-2.

A literal decided in steps 8 and 9 leaves ahead = 1.

## 7. Normal parser, 18.06 and later

W = 2048. Cells C[0..W-1] with: price, len, dist (LIT, 0..3 for a rep, 4+d for a match), extra,
state, reps. A cell describes the best known way to arrive at its offset:

- extra = 0: one item of len bytes. len = 1 is a literal or (dist 0) a short rep.
- extra = 1: a literal, then rep0 of len bytes.
- extra = e > 1: an item (dist) of e-1 bytes, a literal, then rep0 of len bytes.

"Offer (price, ...) to cell k" means: replace it if price is **strictly** less, unless said
otherwise. All cells not written yet have price INF. ps = position AND (2^pb - 1).

One search gives a list of items, handed out one per call; nothing else happens until all are coded.

**Start**, at position pos:

1. If ahead = 0: read; otherwise use the saved matches (the last position read by the previous
   search). n = min(avail, 273). If n < 2: a literal.
2. R[i] = length of rep i up to n, 0 if less than 2. best = first index with the longest (strict >).
3. If R[best] >= fb: that rep, skip its length - 1. Then if longest >= fb: last pair's d with
   `longest`, skip longest - 1.
4. last = max(longest, R[best]). If last < 2 and the current byte != the byte at rep0: a literal.
5. C[1] = literal: cost(isMatch, 0) + literal cost (matched context if state >= 7).
6. If the byte equals the rep0 byte and R[0] = 0: offer a short rep to C[1]: isMatch 1, isRep 1, G0
   0, isRep0Long 0. (R[0] >= 2 rules it out here.) If last < 2: emit C[1]'s item.
7. For i = 0..3, for len = R[i] down to 2: offer rep i: isMatch 1, isRep 1, rep choice,
   REPLEN[ps][len]. (Rep choice for i = 0: G0 0, isRep0Long 1; 1: G0 1, G1 0; 2, 3: G0 1, G1 1, G2
   i-2.)
8. For len = max(2, R[0]+1) .. longest: offer the match with the first pair whose length >= len:
   isMatch 1, isRep 0, LEN[ps][len], distance cost.
9. cur = 0.

**Loop**:

1. cur = cur + 1. If cur = last: finish at cur.
2. If cur >= W - 64: among C[cur..last] take the lowest price, the **last** one among equals; if it
   is behind cur, skip by the difference; finish there. No matches are read for it.
3. read. If longest >= fb: finish at cur; this read stays saved for the next search.
4. State and reps of cell cur, from the cell its (first) item starts at: apply the items. After a
   composite the state is 8 and the reps are those after the first item (extra = 1: unchanged).
5. curByte, repByte (at the cell's rep0), base = C[cur].price, next = C[cur+1].
6. Literal. L = base + isMatch 0.
   - If (next.price < INF and repByte = curByte) or L > next.price: do not try it, set L = 0.
   - Else add the literal cost to L and offer it to next. `won` if it replaced next.
7. full = min(avail, W - 1 - cur). (avail at the current position)
8. Short rep: only if state < 7, repByte = curByte, base + isMatch 1 + isRep 1 < next.price, and
   (next.len < 2 or next.dist != 0). Offer it to next; if it replaces, `won` is false. (An untouched
   cell counts as next.len < 2.)
9. If full < 2: next loop. n = min(full, fb).
10. Literal + rep0: if not won, L != 0, repByte != curByte and full > 2: k = number of equal bytes
    at rep0 from offset 1 on, up to offset min(fb+1, full). If k >= 2: offer to C[cur+1+k] L +
    (state after the literal, ps of the next position) isMatch 1, isRep 1, G0 0, isRep0Long 1,
    REPLEN[ps'][k]; as len k, dist 0, extra 1. Only the full k is tried.
11. from = 2. For i = 0..3: len = rep i's length up to n; if < 2 next i.
    - For j = len down to 2: offer to C[cur+j] rep i with length j.
    - If i = 0: from = len + 1.
    - Composite: lim = min(len+1+fb, full). If len+3 <= lim and the two bytes behind the mismatch
      (offsets len+1, len+2) are equal: k = equal bytes from offset len+1 up to lim. Offer to
      C[cur+len+1+k]: price of rep i with len, plus in the state after a rep: isMatch 0 and the
      literal at offset len (always matched context, match byte at the same distance), plus in the
      state after that literal: rep0 with REPLEN[ps''][k]; each ps by its position. Stored as len k,
      dist i, extra len+1.
12. Matches: m = longest. If m > n: m = n, and the pair list is cut at the first pair with length >=
    n, whose length becomes n. If m >= from: for len = from .. m, with the first pair with length >=
    len: offer to C[cur+len]; and if len is exactly this pair's length, try the composite as in 11
    (state after a match, dist 4+d), then go to the next pair.
13. `last` grows to every cell offered to in 10, 11 and 12 - also if the offer was not taken.

**Finish** at cell e: walk back over the cells to 0; composites give two or three items. In this
walk cells hold what the last accepted offer left.

**Refresh**, after an item with ahead = 0 only:

1. If 64 or more matches (not reps) were coded since the last time: recompute ALIGN, SLOT, DIST, and
   LEN for all ps; count from 0.
2. If 64 or more repeat lengths (reps of 2 or more bytes) were coded since the last time: recompute
   REPLEN for all ps; count from 0.

At the start (and at each LZMA2 chunk) all tables are computed from the then current model and both
counts are 0.

## 8. LZMA2 chunks

From 9.04. lc + lp must be <= 4. The data is split into blocks (section 9), each coded as if alone:
new dictionary, new match finder. The property byte is the smallest i in 0..40 with (2 + (i AND 1))
<< (i/2 + 11) >= dict (40: 4G - 1). After the last block one 0 byte; for empty data this is all.

A block is a sequence of chunks:

1. Keep a copy of the model (probabilities, state, reps). If no LZMA chunk was written in this block
   yet, reset the model.
2. Fill all price tables, start the range coder. Parse and code as in 5; the first byte of the
   *block* only is the forced literal. The match finder and the matches saved ahead run on over
   chunk borders; ahead is always 0 there.
3. At ahead = 0, after the refresh, if input is left: stop if u + W + 300 >= 2^21, where u = bytes
   coded in this chunk and W the optimum window (2048; 4096 before 18.06), **or** if s >= 49152
   (before 18.06: s >= 57343), where s = number of 8-bit shifts of the range coder in this chunk so
   far (bytes written or pending, without the five final ones). There is no check after the forced
   literal alone.
4. Flush (5 shifts): p bytes, the first being 0, which is stored.
5. If p + 2 >= u or p > 65536: store it. Pieces of 65536 bytes: control 1 for the first chunk of the
   block, else 2; size - 1 in 2 bytes (big-endian); data. Then **restore the model** from step 1.
   The match finder is not touched.
6. Else control 0x80 + (mode << 5) + ((u-1) >> 16), 2 bytes u-1, 2 bytes p-1, big-endian; the
   lc/lp/pb byte if mode >= 2; data. mode is 3 if this is the first chunk of the block; else 2 if no
   LZMA chunk was written in the block yet; else 0. Mode 1 is never written.

Because of the restore, an LZMA chunk behind stored ones continues with the old state, without a
reset (mode 0).

## 9. LZMA2 blocks

Parameters: t1 = `threads` (of one LZMA encoder), t2 = `blockthreads`, t3 = `totalthreads`, and
`blocksize`.

1. t1n = threads after normalization (1 or 2 if unset). t2 is limited to 64 (before 17.01: 32).
2. t3 unset (<= 0): t2 = 1 if unset. Else, t2 unset: t2 = t3 / t1n; if 0, t1 = 1 and t2 = t3; limit
   t2 again. Else, t1 unset: t1 = max(1, t3 / t2).
3. 17.01+: if a block size is given and is smaller than `reduce`, it is taken as `reduce` for the
   dictionary.
4. Normalize as in section 2.
5. 17.01+: blocksize = solid, or not given and t2 <= 1: one block. Before 17.01: with t2 <= 1 always
   one block, **blocksize is ignored**.
6. blocksize not given: clamp(4*dict, 1M, 256M), at least dict; from 17.01 rounded up to a multiple
   of 1M.
7. If t2 > 1 and `reduce` is known, t2 is limited to the number of blocks (from 9.35). When it
   becomes 1, before 17.01 the result is still one block (there is only one).

Every block has blocksize bytes, the last one the rest. The number of threads has no other
influence. For the hash size (17.01+) the data size of a block is its real size; in single-threaded
stream input, where the total is unknown, it is blocksize, or infinite for a solid stream; if
announced, min(rest, blocksize).

## 10. Normal parser, 4.59 to 18.05

As section 7, but:

- W = 4096. Loop step 2 does not exist; `full` limits everything to cell 4095, so the loop ends at
  cur = last.
- Start step 6: the short rep is offered whenever the bytes are equal, also with R[0] >= 2.
- Loop step 6: the literal is always priced and offered (L is never 0).
- Loop step 8: the short rep is tried in every state, if repByte = curByte, unless next is reached
  from an earlier cell than cur by an item ending in rep0 of two or more bytes: next.price < INF and
  next.len >= 2 and (next.dist = 0 or next.extra > 0). It replaces next also at an **equal** price,
  and then `won` is **true** (so step 10 is not tried).
- Refresh, at ahead = 0: if 128 or more matches since the last time: SLOT and DIST. Then if 16 or
  more aligned distances since the last time: ALIGN.
- LEN and REPLEN: one counter for each table and ps, set to fb - 1 when that row is computed; each
  coded length of that kind with this ps lowers it by one; at 0 the row (only this ps) is recomputed
  at once, right after coding the length, also if ahead > 0.

## 11. 4.58

As 4.59, but `avail` is asked for at the beginning of a parser call. When the previous call left a
saved position (ahead = 1), this is one less than the true number of bytes at the current position.
This holds for step 1 of both parsers (n < 2, rep lengths); it does not change the matches.

Fast parser:

- Step 6 uses D > 512 and D > 32768.
- Step 9: for each rep, if the bytes at offsets 1 and 2 (**not** 0) of the next position are equal:
  count from offset 2 on to len, up to the bytes available there (not limited to 273); literal if
  len+1 >= M. The byte at offset 0 is never compared. With exactly 3 bytes left before the call,
  offset 2 is behind the end of the input; what is there depends on the buffer (0 in fresh memory).

## 12. Releases up to 4.57

The older encoder has the same model, range coder and frame (section 5). Groups: 4.49-4.57,
4.34-4.43, 4.30-4.32 with LZMA Utils 4.32.x, 4.23-4.27. Each was fuzzed against its oracles like the
newer ones (4,000 to 7,000 runs of 8 inputs per group, no difference left).

### 12.1 4.49 - 4.57

As 4.58 (section 11), but:

**Parameters.** No levels, nothing derived. Defaults: dict 4M, fb 32, lc 3, lp 0, pb 2, normal
parser, bt4, one thread. The finder is named: bt2, bt3, bt4, hc4 (tree or chain and the hash bytes,
any case). Limits: dict 1..2^30, fb 5..273, lc 0..8, lp 0..4, pb 0..4, anything else is an error.
algo 0 is the fast parser, every other value the normal one. mc 0 means 16 + fb/2, halved for hc4.
The dictionary is written into the property bytes **exactly as given**.

**Prices** are in 1/64 bit, INF = 2^28 - 1:

- `P[j]`, j = 1..511: with t the largest number with 2^t <= j: (8-t)*64 + (((2^(t+1) - j)*64) >> t).
  (P[0] is never used: a probability never gets that small.)
- cost(p, 0) = P[p >> 2], cost(p, 1) = P[(2048 - p) >> 2]. (2048 - p, not the XOR.)
- Direct bits cost 64 each, so SLOT adds 64*(slot/2 - 1 - 4).

Both parsers, refresh rules and finders are those of 4.58.

### 12.2 4.34 - 4.43

As 12.1, but:

**avail** is always the true number of bytes at the current position (the 4.58 peculiarity of
section 11 is missing), in both parsers.

**Fast parser**, step 9: as in section 11, comparing offsets 1 and 2 and so on, now up to min(avail,
273) at the next position; and see "stale window" below.

**Finder**, single-threaded, instead of 4.2 steps 1 and 4 to 6 (same hashes, mask, tables,
candidates and cut):

1. If avail < hash bytes (3 for bt2): no matches, nothing inserted.
2. best = 1.
3. bt2: if c is valid and its third byte differs from b2: report (2, c), best = 2.
4. bt3, bt4, hc4: if c2 is valid and its first byte equals b0: report (2, c2), best = 2, near = c2.
   bt4, hc4: if c3 is valid and its first byte equals b0: if c3 = c2 drop the pair (2, c2); report
   (3, c3), best = 3, near = c3. The lengths are never extended.
5. If something was reported in step 4 and near = c: drop the last pair, best = 1.
6. Tree or chain from c over all of it, reporting lengths > best. (Colliding positions may give
   lengths 2 and 3.) The chain tests the byte at offset `best` first, as later.

**Stale window.** The input lies in a sliding buffer. The step-9 test above reads through an address
taken before the `read` of step 8. If that `read` moved the buffer, the test compares other bytes.
To get the same bytes, model the buffer:

- before = dict + 4096, behind = fb + 274, size = before + behind + (before + behind)/2 + 256;
  zeroed at the start, base = 0 (input position of its first byte). Fill it to its end from the
  input at once.
- After every step of the finder to position p: if p > limit, where limit = (end of the data in the
  buffer) - behind while the input lasts, and the smaller of (end of the data) and (base + size -
  behind) after its end: if p > base + size - behind, move: o = p - base - before, minus 1 if > 0;
  copy the data from offset o on to the front, base += o; bytes behind the moved data keep their old
  content. Then fill up again.
- A test through an address from before a move sees the buffer after it: the byte meant at position
  x is that at x + o.

Reads that return less than asked for shift the moment when this happens; the programs read whole
blocks from files.

Only inputs longer than about 1.5*dict can be affected.

### 12.3 4.30 - 4.32 and LZMA Utils 4.32.x

Prices as in 12.1 (1/64 bit). Everything else is described in full here.

**Parameters.** Default dict 1M (the class; programs set their own), maximum 2^28. No mc: cut is 255
for trees and 16 for chains. algo 0: fast; 1: normal; 2 and more: "max", normal with more
composites. Finders: bt2, bt3, bt4, bt4b, hc3, hc4. (The SDK also has seven Patricia finders, pat2,
pat2h, pat3h, pat4h, pat2r..., not described here. LZMA Utils only have bt4, hc3 and hc4.)

**Finder.** Tables, with t, u, v as in 4.1:

| | H2 | H3 | main | direct bytes |
|---|---|---|---|---|
| bt2 | - | - | b0 + 256*b1 | 2 |
| bt3 | t AND 1023 | - | 65536*b0 + 256*b1 + b2 | 3 |
| bt4 | same | u AND (2^18 - 1) | v AND (2^20 - 1) | 0 |
| bt4b | same | same | v AND (2^23 - 1) | 0 |
| hc3 | same | - | u AND 65535 | 0 |
| hc4 | same | same | v AND (2^20 - 1) | 0 |

It gives, instead of pairs, a distance D[len] for every len from 2 to `longest`:

1. avail < hash bytes: longest = 0, nothing inserted. lim = min(fb, avail). Look up and replace c2,
   c3, c.
2. longest = 0. With H2: D[2] = c2's d and longest = 2 if c2 is valid and its first byte equals b0,
   otherwise D[2] = 2^32 - 1. With H3, the same for c3, D[3] and longest = 3. Then D[hash bytes] =
   2^32 - 1.
3. Trees with direct bytes, if lim = direct bytes: if c is valid, set D for longest+1 .. lim to c's
   d, longest = lim. No insertion into the tree (the head was replaced; the links of this position
   are never set, and no later position can use them, being at the end). Go to 5.
4. Tree as in 4.2 with cut 255, lenL = lenR = direct bytes at the start; chain with cut 16 without
   the test at offset `best`. Whenever a position gives len > longest: D[longest+1 .. len] = its d,
   longest = len. Stop at len = lim.
5. Corrections: 4 bytes hashed: if D[4] < D[3], D[3] = D[4]. 3 or 4 bytes hashed: if D[3] < D[2],
   D[2] = D[3]. (Also if longest is smaller; the values are then not used.)

`read`: if longest = fb, extend it by comparison at D[fb] up to min(avail, 273); D stays filled up
to fb. Only inserting does the same without results.

**Fast parser.** n = min(avail, 273). near(a, b) means a < 2^25 and b >= 128*a.

1. If ahead = 0, `read`; else use the saved result. There is no rule for few bytes left.
2. Rep lengths up to n from the first byte on (1 is possible). R = the longest, first among equals.
   R >= fb: emit the rep.
3. longest >= fb: emit D[fb] with `longest`.
4. M = longest. While M > 2 and near(D[M-1], D[M]): M = M-1. If M = 2 and D[2] >= 128: M = 1. D0 =
   D[M].
5. R >= 2 and (R+1 >= M, or R+2 >= M and D0 > 4096): emit the rep.
6. M < 2: literal.
7. `read` the next position, N = its longest, E[] its distances. If N >= 2 and any of: N >= M and
   E[M] < D0; N = M+1 and not near(D0, E[N]); N > M+1; N+1 >= M and M >= 3 and near(E[M-1], D0):
   literal.
8. If one of the reps matches at the next position with L >= 2 and L+1 >= M bytes, counted from its
   first byte: literal.
9. Emit (M, D0).

**Normal parser.** W = 4096, cells and offers as in section 7.

Start:

1. If ahead = 0, `read`; else use the saved result. n = min(avail, 273). No rule for few bytes left.
2. Rep lengths R[i] up to n, 1 included; best = first longest. R[best] >= fb: emit it. Then
   longest >= fb: emit D[fb] with `longest`.
3. C[1] = literal; if the byte equals the rep0 byte, offer a short rep.
4. If longest < 2: emit C[1]'s item, **even if a rep of 2 or more bytes exists**.
5. m = longest, but 0 if longest <= R[best]. Cells 2..m = match (len, D[len]) with its price,
   whatever it is. Cells up to last = max(m, R[best]) behind them: INF.
6. For i = 0..3, len = 2..R[i]: offer rep i.

For a match of length 2 with d >= 128, length and distance together cost INF; the price of the
start and the isMatch/isRep costs are added to that as usual.

Loop:

1. cur = cur + 1. If cur = last: finish.
2. State and reps of cell cur. `read`; longest >= fb: finish here, the result is saved.
3. Offer the literal to C[cur+1]; `won` if taken.
4. Short rep: if the bytes are equal and C[cur+1] was not reached from before cur by an item ending
   in rep0 of 2 or more bytes (len >= 2 and (dist = 0 or extra > 0)): offer it, taken also at an
   **equal** price. `won` does not change.
5. full = min(avail, 4095 - cur); full < 2: next loop. n = min(full, fb).
6. Literal + rep0: if n >= 3 and not `won` (the bytes at cur may be equal): k = equal bytes at rep0
   from offset 1 on up to offset n. k >= 2: offer to C[cur+1+k].
7. For i = 0..3: L = rep length up to n, only if >= 2. Offer lengths L down to 2. With algo >= 2:
   composite rep + literal + rep0 from offset L+1 on up to min(L+1+fb, full), if at least 2 bytes
   are equal there.
8. m = min(longest, n). Skip if m < 2, or if m = 2 and D[2] >= 128. For len = m down to 2: offer the
   match (len, D[len]). With algo >= 2, and len = m or D[len] != D[len+1]: composite match +
   literal + rep0, as in 7.
9. `last` grows as in section 7.

There is no rule "from the first rep's length on": matches are offered for all lengths.

**Refresh**, normal parser:

- LEN, REPLEN: per ps, counter fb - 1, as in section 10.
- ALIGN: right after coding every 16th aligned distance since the last time, also if ahead > 0.
- SLOT, then DIST: after **every** item (also with ahead > 0), if the position after it is 512 or
  more bytes behind the position of the last time (0 at the start). This comes after the ALIGN and
  LEN updates of that item. When LZMA is encoded as one stream, positions count from its start.

### 12.4 4.23 - 4.27

As 12.3, but:

- Normal parser: "longer than fb" instead of ">= fb" in start step 2 (both tests) and loop step 2.
- Loop step 5: full = n = min(avail, 4095 - cur, fb).
- Composite rep + literal + rep0 does not exist. Composite match + literal + rep0 (algo >= 2) is
  tried for every len from m down to 2, and only up to offset n.
- LEN, REPLEN: rows go up to len fb + 1, counters start at fb.
- fb = 273 writes over the end of a table; my builds crash. Take it as unsupported.

## Oracle

`oracles/sdk/build.sh DIR [RELEASE...]` builds `DIR/bin/RELEASE/sdkenc` for releases 458 to 2606
(names as in the archives: 465, 920, 1900...). stdin: records of u32le length and data; stdout: the
same for each result; records are independent.

| Option | Meaning |
|---|---|
| `format=` | `raw1` LZMA stream without header (default), `alone` with 13-byte header, `raw2` LZMA2 |
| `props=1` | put the 5 property bytes (raw1) or the dictionary byte (raw2) in front |
| `level= dict= lc= lp= pb= algo= fb= bt= hash= mc= threads= eos=` | section 2; unset if not given; dict and sizes take k, m, g |
| `reduce=N` or `auto` | known size for the dictionary (9.21+); auto = record length |
| `input=mem` or `stream` | memory (default) or stream interface; LZMA2 before 17.01 always streams |
| `feed=N` | stream: at most N bytes per read |
| `datasize=N` or `auto` | announce the size for the hash table (17.01+); memory input of raw1 always does |
| `hashbits=N` | 23.01+ |
| `blocksize=N` or `solid`, `blockthreads=`, `totalthreads=` | section 9; `solid` with several block threads fails before 17.01 |

Up to 4.57 (423 426 427 430 432 434 435 437 439 442 443 449 457, and `utils4327` for LZMA Utils) the
same protocol, with only `format=raw1|alone props= eos= dict= lc= lp= pb= fb= algo= mc=` (mc from
434) and `mf=bt2|bt3|bt4|bt4b|hc3|hc4`.

The archive of 21.03 lacks one source file; the build takes that of 21.04. Releases before 21.02
only know Windows threads; `shim/Threads.h` replaces that header, so their threaded finder runs too.
