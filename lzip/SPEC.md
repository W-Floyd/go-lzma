# lzip, clzip, plzip and lzlib: behaviour

What an encoder must reproduce to give the same .lz files as every release of lzip from 0.1 to 1.26, of
clzip, of plzip and of lzlib with its minilzip. Described from reading and experiment, not code. The file is
in [FORMAT.md](FORMAT.md), the LZMA stream in [../lzma/FORMAT.md](../lzma/FORMAT.md). Names of contexts
(*match*, *rep*, *rep0*, *rep0long*, *rep1*, *rep2*, *slot*, *align*), S, P and D are from the latter;
always lc = 3, lp = 0, pb = 2.

An own implementation written to these rules gave the bytes of the programs in some 11,000 cases, for all
engines below.

## Which release does what

There is one normal encoder, which changed over time, and from lzip 1.11 on a fast one for `-0`. An
**engine** is named here by the first lzip that had it. clzip and lzlib have no others; plzip has that of
the lzlib it was linked with.

| engine | lzip | clzip | lzlib, minilzip | what is new |
|---|---|---|---|---|
| [0.1](#engines-01-to-14) | 0.1, 0.2, 0.4 to 1.1 | | | |
| 0.3 | 0.3 | | | tree, only there |
| 1.2 | 1.2 | | | first byte always a literal |
| 1.3 | 1.3 | | | dictionary size from the file size |
| 1.4 | 1.4 | | | version 1 files, members, tree |
| [1.5](#engines-15-to-1112) | 1.5, 1.7 | | 0.1 to 0.5 | hash of 2, 3 and 4 bytes, any dictionary size |
| 1.8 | 1.8, 1.9, 1.10 | 1.0 | 0.6 to 1.0 | a member ends one byte earlier |
| 1.11 | 1.11 | 1.1 | 1.1 | refresh of distance costs, depth at 273 |
| 1.12 | 1.12, 1.13 | 1.2, 1.3 | 1.2, 1.3 | costs of high lengths shared |
| [1.14](#engine-114) | 1.14, 1.15 | 1.4, 1.5 | 1.4, 1.5 | cost table, combined steps, hash sizes |
| [1.16](#engine-116) | 1.16 to 1.26 | 1.6 to 1.16 | 1.6 to 1.16 | larger window, refresh by bytes |

lzip 1.6 cannot be had any more. Release candidates are as their releases. [The fast encoder](#fast-encoder)
has its own groups: 1.11 | 1.12, 1.13 | 1.14, 1.15 | 1.16 to 1.26 with clzip 1.7 and up and lzlib 1.7 and
up.

Besides the engine, releases differ in: the [levels](#options), the [dictionary size](#dictionary-size) in
the header (1.20 differs from 1.19 only in this), the version byte (0 up to lzip 1.3).

Within a group the same options give the same bytes. The machine, how input is fed, file or pipe do not
matter, except up to 1.1 ([first byte](#engines-01-to-14)), and with some builds of [plzip](#plzip).

## Options

Two numbers steer the normal encoder: the dictionary size and the *length limit* L. Options are taken from
left to right: a level sets both, `-s` and `-m` set one. Default `-6`.

L:

| release | -0 | -1 | -2 | -3 | -4 | -5 | -6 | -7 | -8 | -9 |
|---|---|---|---|---|---|---|---|---|---|---|
| lzip 0.1 | | 8 | 12 | 16 | 32 | 64 | 64 | 64 | 128 | 252 |
| lzip 0.2 to 0.4 | | 10 | 12 | 16 | 32 | 64 | 64 | 64 | 128 | 252 |
| lzip 0.5 to 1.4 | | 10 | 12 | 16 | 32 | 64 | 64 | 64 | 128 | 273 |
| lzip 1.5 to 1.9, lzlib 0.1 to 0.9, plzip 0.1 to 0.5 | | 10 | 12 | 17 | 26 | 44 | 80 | 108 | 163 | 273 |
| lzip 1.10, clzip 1.0, lzlib 1.0, plzip 0.6 | 5 | 10 | 12 | 17 | 26 | 44 | 80 | 108 | 163 | 273 |
| clzip 1.1 to 1.6, lzlib 1.1 to 1.6, plzip 0.7 to 1.3 | 5 | 5 | 6 | 8 | 12 | 20 | 36 | 68 | 132 | 273 |
| lzip 1.11 on, clzip 1.7 on, lzlib 1.7 on, plzip 1.4 on | fast | 5 | 6 | 8 | 12 | 20 | 36 | 68 | 132 | 273 |

Dictionary size (Ki, Mi: 2^10, 2^20):

| release | -0 | -1 | -2 | -3 | -4 | -5 | -6 | -7 | -8 | -9 |
|---|---|---|---|---|---|---|---|---|---|---|
| lzip 0.1 to 1.5, lzlib 0.1 to 0.3 | | 4 Mi | 4 Mi | 4 Mi | 4 Mi | 4 Mi | 8 Mi | 16 Mi | 16 Mi | 32 Mi |
| lzip 1.7 to 1.9, lzlib 0.4 to 0.9, plzip 0.1 to 0.5 | | 1 Mi | 1 Mi | 1 Mi | 2 Mi | 4 Mi | 8 Mi | 16 Mi | 16 Mi | 32 Mi |
| clzip 1.1 to 1.6, lzlib 1.1 to 1.6, plzip 0.7 to 1.3 | 1 Mi | 1 Mi | 1.5 Mi | 2 Mi | 3 Mi | 4 Mi | 8 Mi | 16 Mi | 24 Mi | 32 Mi |
| all others | 64 Ki | 1 Mi | 1.5 Mi | 2 Mi | 3 Mi | 4 Mi | 8 Mi | 16 Mi | 24 Mi | 32 Mi |

**`-s`** (`--dictionary-size`): a number of 12 to 29 is an exponent of 2. Others are bytes, 4096 to 2^29,
and are first rounded up to a size that can be coded (FORMAT.md). Up to lzip 1.4 only powers of two exist:
bytes, 2049 to 2^29, are rounded up to one. Up to 1.1 the greatest exponent is 30, but such an encoder does
not run.

**`-m`** (`--match-length`): L, 5 to 273. Up to 1.0 the short forms of these two were `-D` and `-L`.

**`-0`** with others:

- lzip 1.11 to 1.15: `-0` only switches the fast encoder on, and any later level, `-s` or `-m` off again. It
  does not touch the two numbers. So `-0 -m20` is `-6 -m20`, `-1 -0 -m20` is `-1 -m20`.
- lzip 1.16 on, clzip 1.7 on: `-0` also sets 64 Ki and L = 16; a later `-s` or `-m` switches the fast
  encoder off, and keeps the other number. So `-0 -m20` is `-s16 -m20`, and `-0 -m16` is `-s16 -m16`,
  normal.
- minilzip 1.7 on, plzip 1.4 on: `-0` sets the size 65535 and L = 16, and the fast encoder is that which has
  just these two. So `-0 -m16` is fast. A size of 65535 given by `-s` is taken as 65536.

**`-b`** (`--member-size`) and **`-S`** (`--volume-size`), from lzip 1.4 on, in clzip and minilzip: at least
100000 bytes. See [Members](#members). plzip has `-B`.

## Dictionary size

The size of the header, and of the encoder, is that of the options, except: with n the number of bytes of
input,

- lzip 1.5 on, clzip: if n is lower than the size, it is max(4096, n) (coded, thus rounded up, in the
  header).
- lzip 1.3 and 1.4: while the exponent is above 12 and 2^(exponent - 1) >= n, lower it by 1.
- lzip up to 1.2: always that of the options.
- lzip 1.4 with `-b` or `-S`: before anything else, let m be the lower of the two; if 4096 <= m < 2^29, the
  size is at most the lowest power of two that is not below m.

If there is more than one member, n is for lzip up to 1.19 and clzip up to 1.9 the size of the whole input,
and all members have the same size. From lzip 1.20 and clzip 1.10 on it is found anew for each member, n
being the bytes not yet coded. So the last members may have lower ones.

minilzip: up to 1.6 always that of the options; 1.7 to 1.9 as lzip 1.19; from 1.10 on as lzip 1.20.

A lower size cannot make a match impossible, but it changes the hash of engines 1.14 and 1.16.

## Members

Without `-b` and `-S` the file is one member. Else members end by the size of what was put out. *Out* is the
bytes of the member so far: 6 of the header, those that the range coder gave (the first zero byte included)
and those it holds back because a carry may change them (the count of pending FF bytes), but not its last
byte, held back too.

M is the size allowed to a member: min(b, S - v), where v is the size of the members already in the current
volume (a missing option is infinite).

**Engines 1.5 on:** after every packet put out, but the first literal of the member, the member is ended if
Out >= M - 36 (engine 1.5: M - 35). What remains of the parser's list, and any search that was kept, is
dropped. The fast encoder does the same test (from 1.12 on it does it before each packet instead of after;
no difference can be seen).

**Engine 1.4:** M = min(b, S - v - 512). The test is Out >= M, done only before a parser call, and only if
no search is being kept.

When a member has ended and input is left: v grows by its full size. If v >= S - 4096 (engine 1.4: S - 512),
a new volume starts: v = 0. To standard output volumes just follow each other. A member starts with
everything new: probabilities, costs, counters, hash tables, trees, and position 0.

If no input is left, there is no other member; an empty input gives one empty member.

**End of a member.** The marker: a new match with D = 0xFFFFFFFF and length 2, coded with the present S and
P. Then the low 5 bytes of the range coder (5 shifts). Then the trailer.

## Costs

A cost is an integer, 64 for one bit. With a table C of 512 entries, a bit 0 with probability p costs C[p >>
2], a bit 1 costs C[(2048 - p) >> 2]. A direct bit costs 64.

Table of engines 1.14 and 1.16: for entry i let v = 4i + 2 and b = 0. Six times: v = v * v, b = 2b, then
while v >= 65536: v >>= 1, b += 1. C[i] = 689 - b.

Table of engines up to 1.12: for i >= 1 let k be the integer part of log2(i). C[i] =
64 * (8 - k) + ((64 * (2^(k+1) - i)) >> k). (Entry 0 is never used.)

The cost of anything below is the sum over the bits that code it, with contexts as they are at that time, or
as at the last refresh where costs are kept in tables. These are kept:

- **distance costs**: for each of the 4 length classes, every slot with its direct bits (slot >= 14: ((slot
  >> 1) - 5) * 64), and every D < 128 whole;
- **align costs**: the 16 values of the align tree;
- **length costs**: for each of the two length coders, for each P, the lengths 2 to L.

Cost of a new match (D, l): length cost + for D < 128 the distance cost of D, else that of its slot + align
cost of D & 15. The length class is min(l, 5) - 2. The bits *match* and *rep* are not in it. All others
(literals, *match*, *rep*, ...) are computed when needed from the present probabilities.

"Low" lengths are 2 to 9, "mid" 10 to 17, "high" those from 18 on, whose tree does not depend on P.

## Engine 1.16

### Outline

The first byte of a member is a literal (S = 0, previous byte 0); its position is inserted in the [match
finder](#match-finder) without looking at the result. Then, until the input or the member ends:

1. [Refresh](#refresh) of costs.
2. The [parser](#parser) is called; it gives a list of packets.
3. They are put out one by one, with the test of [Members](#members) after each.

### Refresh

There is a counter in bytes R, one for distances, one for align, and for each length coder one for each P.
All are 0 at the start of a member.

Only if R <= 0 and no search is being kept from the last parser call:

1. R = 1013 if L > 36, else 4093.
2. Distance counter <= 0: compute all distance costs; the counter becomes 1 if L > 12, else 512.
3. Align counter <= 0: compute all align costs; the counter becomes 1 if L > 12, else 16.
4. For each of the two length coders: for each P with counter <= 0, compute low and mid costs of that P; the
   counter becomes 1 if L > 12, else L - 1. If this was done for any P, compute the high costs too, for all
   P.

After a parser call, R is lowered by the number of bytes its list covers (also if the member ends within
it). Putting out a new match lowers the distance counter by 1, and the align counter by 1 if D >= 128.
Coding a length lowers the counter of that coder and P by 1. Counters may become negative.

### Match finder

Positions count from the member's start; p is the present one, b its bytes from there on, n = min(L, bytes
left). If n < 4 the search finds nothing and inserts nothing.

T is the usual CRC-32 table of 256 entries (polynomial EDB88320). All numbers have 32 bits.

- t = T[b0] ^ b1, key2 = t & 1023
- t = t ^ (b2 << 8), key3 = t & 65535
- key4 = (t ^ (T[b3] << 5)) & (H - 1). H = 2^max(16, k - 2), k being the number of bits of the dictionary
  size - 1; halved if the dictionary size is above 2^26.

Three tables hold for each key the last position that had it. Only distances up to the dictionary size
(included) count. A candidate farther away is as none.

A search gives a list of pairs (D, length), lengths rising:

1. c2 = last position of key2, c3 = last of key3. If c2 exists, is in range and has its first byte equal to
   b0: pair (c2, 2). If c3 is not c2, exists, is in range and has its first byte equal to b0: pair (c3, 3).
   (The two or three bytes then are equal. Other data with the same key may have hidden a nearer match.)
2. If there is a pair, count the equal bytes of the last one on, up to n, as its length. If that is n, no
   more pairs are looked for, but step 4 is done all the same.
3. p becomes the last position of key2, key3 and key4.
4. Walk the tree of key4 (below), adding pairs for lengths above the *floor*: the length of the last pair,
   but 3 at least.
5. If the last pair has length L, and L < 273: count on, up to 273 or the end of the input.

To *insert* a position is to do the same without a list. Every position is searched or inserted exactly
once, in order, as long as n >= 4.

**The tree.** Every position has two children, *less* and *more*. Start: the candidate c is what was the
last position of key4 before p; two open places, less of p and more of p; two lengths, both 0; a budget of
16 + L / 2 candidates (rounded down), or 256 if L = 273. Loop:

1. If there is no c, or it is out of range, or the budget is used up: both open places become empty. End.
2. Lower the budget by one. Starting from the lower of the two lengths, count the equal bytes l of c and p,
   up to n.
3. If l is above the floor: add the pair (c, l), and the floor is l.
4. If l = n: the open less gets the less of c, the open more the more of c. End. (c is no more in the tree.)
5. If the byte of c at l is lower than b[l]: the open less gets c; the open place is now more of c; the next
   c is what was there; the first length is l.
6. Else: the open more gets c; the open place is now less of c; the next c is what was there; the second
   length is l.

The children of a position are not used any more once its distance is above the dictionary size.

"The D for a length l" is the D of the first pair whose length is l or more.

### Parser

p is the position at the call. *Main* is the greatest length of the list (0 if empty). A *repeated length*
for a distance is the number of equal bytes, up to 273 or the end of the input (not limited to L).

**Before the window:**

1. Search at p, or take the list kept by the last call.
2. Get the repeated lengths for D0 to D3. *Best* is the greatest; of equal ones the first.
3. If best >= L: the list is this rep match alone. Insert all positions within it, but p, which was already.
   Done.
4. If main >= L: the same with the last pair.
5. Cost of a literal: *match* = 0 and the literal, coded with the byte at D0 + 1 if S >= 7. If the byte at
   D0 + 1 is equal to the present one, and the cost of a short rep (*match* 1, *rep* 1, *rep0* 0, *rep0long*
   0) is lower, take the short rep, else the literal.
6. If both main and best are below 2: the list is this one packet. Done.

**The window** has nodes 0, 1, 2, ...; node j stands for position p + j. Each has a cost, how it was
reached, and S and D0 to D3 there. Node 0 has cost 0 and the present state. A node is reached in one of
three ways:

- by a *single* packet;
- by *literal + rep0*: a literal and a rep match with D0;
- by *match + literal + rep0*: a new or rep match, then a literal and a rep match with the distance of the
  first.

*To offer* a cost to a node: if it is **lower** than the cost the node has, it replaces the cost and the
way. Equal changes nothing. *To extend* the window to node j: new nodes have the cost 0x0FFFFFFF. *end* is
the last node.

7. Node 1 has the packet of step 5. end = max(main, best); nodes 2 to end are new.
8. For each of D0 to D3 in order whose repeated length r >= 2: offer to nodes l = 2 to r the cost of the rep
   match of length l.
9. If main > the repeated length of D0: offer to nodes l = max(that + 1, 2) to main the new match with the D
   for l.
10. c = 0. Loop:
    1. c += 1, the position moves on by one. If c = end: go to 11.
    2. Search at the position. If the greatest length, *newlen*, is >= L: keep the list for the next call,
       and go to 11.
    3. S and D0 to D3 of node c follow from those of the node it was reached from, by the packets of its
       way. (After a rep match that comes after a literal, S = 8.)
    4. Work out the [steps from c](#steps-from-a-node).
11. The list is the way back from node c to node 0, with the parts of combined ways as single packets, in
    forward order. It covers c bytes.

In 11 after 10.2, the position already searched is the first of the next call.

### Steps from a node

S, P, D0 to D3 are those of node c, and costs are added to that of node c. b is the byte at the position, q
the byte at D0 + 1.

1. **Literal.** Offer it to node c + 1. Let X be its total cost.
2. **Short rep.** If b = q, and node c + 1 was reached by a single packet that is neither a rep match of D0
   nor a short rep: its cost replaces the present one if it is lower **or equal**.
3. A = min(bytes left, 8191 - c). If A < 2, no more steps from this node. F = min(L, A).
4. **Literal + rep0.** Only if b is not q, and node c + 1 was not just reached by the literal of step 1.
   Count the equal bytes l at D0 + 1 from the next position on, up to min(L + 1, A) - 1. If l >= 2: extend
   to c + 1 + l and offer to it X + the cost of a rep match with D0 and length l, with S and P after the
   literal. (Only this length.)
5. *First* = 2.
6. **Rep matches.** For D0, D1, D2, D3 in order: count the equal bytes l up to F. If l < 2, next. Extend to
   c + l. Offer to the nodes for lengths 2 to l the rep match.
   - If this is D0: first = l + 1.
   - **Rep + literal + rep0:** from l + 1 on count further equal bytes at the same distance, l2, up to a
     total of min(L + l + 1, A). (The byte at l itself differs, unless l = F.) If l2 >= 2: extend to
     c + l + 1 + l2, and offer to that node the cost of the rep match of length l + a literal, with the S
     and P there and the byte at this distance + the rep match with D0 of length l2.
7. **New matches.** Only if first <= newlen <= F. Extend to c + newlen. For l = first to newlen: offer to
   c + l the new match with the D for l. Whenever l is the length of a pair of the list, right after that:
   **match + literal + rep0** with the D of that pair, as in step 6.

In all these the literal has the cost of one after a match, that is, with the byte at the distance.

Order matters: an offer needs a lower cost, so the first of equal ones stays.

## Engine 1.14

As 1.16, except:

- The window has 4096 nodes: A = min(bytes left, 4095 - c).
- Refresh. There is no counter R.
  - Distances: before a parser call, if no search is kept and the counter is <= 0; it becomes 128 if L > 12,
    else 512.
  - Align: the same, and it becomes 16.
  - Lengths: all are computed at the start of a member. After a length was coded, the counter of that coder
    and P (at first L - 1) is lowered by 1. If it is 0, the low and mid costs of that P and the high costs
    of all P are computed at once, and the counter is L - 1 again.

## Engines 1.5 to 1.12

These four have no combined ways. Their rules, where different from 1.16:

**Costs.** The older table C. A new match of length 2 with D >= 128 has the cost 0x0FFFFFFF.

**Refresh.**

- Distances: before each parser call, also if a search is kept, if a counter of bytes is <= 0 (0 at the
  start). It becomes 512; in engines 1.11 and 1.12, 2048 if L <= 12. Each call lowers it by the bytes its
  list covers.
- Align: at the start of a member, and at once after each 16th new match with D >= 128.
- Lengths: as in engine 1.14. But in engines 1.5 to 1.11 the high costs belong to a P too, and only those of
  the P that is refreshed are computed.

**Match finder.** Distances up to the dictionary size **- 1**. key2 is the first two bytes themselves; key3
= t & (2^18 - 1); key4 = (t ^ (T[b3] << 5)) & (2^20 - 1), whatever the dictionary size, t being as for key3
of engine 1.16. So:

1. Last position of key2 in range: pair (c2, 2), floor 2. Last position of key3 in range, with an equal
   first byte: pair (c3, 3), floor 3 (also if it is c2). Neither: floor 1.
2. These pairs are not lengthened, and the tree is always searched for more, with that floor.
3. The budget is 16 + L / 2. In engines 1.11 and 1.12 it is 256 if L = 273, before 152.

**Parser**, before the window. Steps 1 to 5 are the same. Then:

6. If main < 2: the list is the one packet, **even if best >= 2**.
7. If main <= best: end = best; no new match is offered. Else end = main, and nodes l = 2 to main get the
   new match with the D for l.
8. For each of D0 to D3: offer the rep matches of lengths 2 to its repeated length.

Steps from a node:

1. Literal, the same.
2. Short rep: only if **lower**, else the same.
3. F = min(4095 - c, bytes left **- 1**, L), bytes left being those from the present position on. So no
   match within a window reaches the last byte of the input. If F < 2, no more.
4. For D0 to D3: count equal bytes l up to F; if l >= 2 extend, and offer lengths 2 to l.
5. If 2 <= newlen <= F, and not (newlen = 2 and D >= 128): extend, and offer to lengths l = 2 to newlen the
   new match with the D for l (also those shorter than the rep match with D0).

## Engines 0.1 to 1.4

As engine 1.5, except what follows.

**Members.** Only engine 1.4 has more than one. Up to 1.3 files have version 0.

**Costs.** A new match of length 2 is refused from D >= **256** on (in the cost, and in step 5 from a node).

**Match finder.** One key, the first two bytes, and one table of 65536 last positions. n = min(L, bytes
left); n < 2: nothing is found and nothing inserted. Distances up to the dictionary size W (included). The
trees are in an array of cells, which must be kept as here, since cells are shared or read after they lost
their meaning. Position i has the cells (2i mod N) = less and (2i mod N) + 1 = more. N = 2W in engine 1.4,
**N = W before**, so that two positions W / 2 apart have the same cells.

Engine 1.4. Budget min(4L, 256). c is the last position of the key before p. Loop:

1. If there is no c, or its distance is above W, or the budget, lowered by one now, is 0: **both open cells
   get c** (whatever it is). End. So one candidate less than the budget is compared.
2. Count equal bytes l from 2 on, up to n. If l is above the floor (at first 1): pair (c, l), floor l.
3. l = n: the open cells get those of c, the less cell first. End.
4. Else as steps 5 and 6 of [the tree](#match-finder). A candidate at distance W has the same cells as p
   itself.

Engines 0.1 to 1.3. 256 candidates. Loop:

1. If there is no c or its distance is above W: both open cells become empty. End.
2. If one of the first two bytes of c and p differs (possible because of the shared cells): end, **the open
   cells stay as they are**. (Engine 0.3 lacks this step.)
3. Count equal bytes l, from 2 on (engine 0.3: from 0 on). Pair and floor as above.
4. l = n: as in 1.4.
5. Else as in 1.4. If this was the 256th candidate: end, the open cells stay as they are.

All cells are empty at the start in engines 1.2 to 1.4. Before, they are memory not set, on common systems
0, the position 0; no input was found where it matters.

**First byte.** From engine 1.2 on it is a literal, as in all later ones. Up to 1.1 it goes through the
parser as any other, at position 0 with S = 0 and all D 0. The byte before the data is then read; it is
memory before a buffer, 0 on common systems (some builds crash here instead, whatever the input: on macOS
those up to 1.0 do for dictionaries of 2^14 to 2^19, that of 0.3 for 2^12). With 0, the search finds
nothing, so the packet is a literal, or a short rep if the first byte is 0 and it costs less, or, if L zero
bytes or more are at the start, a rep match of all of them (up to 273) at distance 1. Input that does not
start with a zero byte gives the same as engine 1.2.

## Fast encoder

For `-0`, see [Options](#options). The dictionary size is 65536, or by the input size as for others. Costs
are needed for one decision only.

A 16-bit key: k = 0 at the start of a member; for each position p searched or inserted, k = (k << 4 ^
b[p + 3]) & 65535. A table holds the last position of each key, and each position has a *link* to an older
one.

- 1.16 on: before position 0 is inserted, k is made from the first bytes: three times (or as many as there
  are bytes) k = k << 4 ^ b[i], i = 0, 1, 2. So k is that of the 4 bytes at p.
- 1.11 to 1.15: this is not done, so the keys of positions 0, 1 and 2 are made from 1, 2 and 3 bytes (b3;
  b3, b4; b3, b4, b5).

**Search** at p, with *left* bytes left:

1. 1.16 on: if left < 16, nothing is found, and p is not inserted. Before: if left < 4. The compare limit is
   n = min(16, left).
2. c is the last position of the key, and p becomes that. The open link is that of p. Up to 4 candidates:
   1. If there is no c, or its distance is above W (up to 1.13: above W - 1), or it would be the fifth: the
      open link becomes empty. End. (This cuts the chain also behind an older position.)
   2. Count the equal bytes of c and p, up to n. Longer than the best so far: it is the best.
   3. Count = n: the open link gets the link of c. End.
   4. The open link gets c; the open link is now that of c, and the next c what was in it.
3. A best of 16 is counted on, up to 273 or the end of the input.

**Insert** p, if left >= 4 (else nothing):

- 1.16 on: p's link gets the last position of the key, and p becomes that.
- Before: the same, but if there is no c or it is out of range as above, the link is empty; and if the first
  min(16, left) bytes are equal to those of c, the link gets the link of c instead.

Outline: the first byte is a literal, and is inserted. Then at each position:

1. Search.
2. The repeated lengths for D0 to D3, up to 273; the greatest, r, of equal ones the first. m is the length
   of the best found.
3. Rep match, if r > 2 and: 1.11: always; 1.12 to 1.15: r + 4 > m; 1.16 on: r + 3 > m.
4. Else the new match, if m > 2; up to 1.15 also if m = 2 and D < 128.
5. Else a short rep, if the byte at D0 + 1 is the same and its cost is **lower** than that of a literal;
   else a literal. These costs are from the present probabilities, with the table C of the time (1.14 on:
   the new one).

Within a match, all positions but the first are inserted.

## plzip

plzip cuts the input into pieces of the *data size*, and makes a member of each. Each member is the one lzip
would make of that piece alone, with the engine of the lzlib in use. Threads do not matter. An empty input
gives one empty member; an input that is a multiple of the data size gives none at the end.

- Data size: twice the dictionary size, at least 131072. With the fast encoder 1 Mi.
- `-B` (`--data-size`) sets it, from 0.3 on: 8192 to 2^30 (0.3 and 0.4: at least 100000). If it is lower
  than the dictionary size, that is lowered to it (then rounded up to a size that can be coded); not with
  the fast encoder.
- Dictionary size of a member: from 0.3 on by the size of its piece, as in lzip 1.5; 0.1 and 0.2: always
  that of the options.
- plzip 0.1 ignores `-s` and `-m`; only the level counts.
- `-b` and `-S` do nothing.

Engine by lzlib: see the table above. The lzlib that was current at each release: 0.1: 0.7; 0.2 to 0.4: 0.8;
0.5, 0.6: 0.9; 0.7: 1.0; 0.8: 1.2; 0.9: 1.3; 1.0: 1.4; 1.1: 1.5; 1.2, 1.3: 1.6; 1.4: 1.7; 1.5: 1.7; 1.6:
1.9; 1.7 on: the lzlib of the same day. `-0` of plzip 1.4 on linked with an lzlib before 1.7 is the normal
encoder with 64 Ki and L = 16.

plzip 1.7 and up linked with lzlib up to 1.9: a thread that codes the last, shorter piece after another one
keeps the larger dictionary size, in the header too. So the last header, and nothing else in general,
depends on chance there.

## lzlib

minilzip has the options, members and volumes of lzip. The library gives the same bytes as minilzip if all
input is written, LZ_compress_finish called, and only then output read; how input is cut does not matter.
From 1.7 on LZ_compress_finish lowers the dictionary size if nothing of the member was coded yet, which is
so if all its data fit in the buffer. If output is read before, the size is that given to LZ_compress_open.
In lzlib up to 1.9 it is lowered once for all members, from 1.10 on for each. A dictionary size of 65535
with L = 16 is the fast encoder (1.7 on).

LZ_compress_sync_flush (0.4 on) puts sync markers into the stream (FORMAT.md) and makes the parser stop at
the end of the data given so far; no program uses it. Not described here.

## Telling them apart

- Version byte 0: lzip up to 1.3. Then a dictionary size above what the data need: up to 1.2.
- Version 1 with a power of two as size though the data are smaller (and not of a size that rounds to it):
  lzip 1.4, lzlib up to 1.6, plzip up to 0.2.
- More than one member, all but the last of the same data size: plzip. Members of nearly the same
  *compressed* size, 36 bytes or a little less below a round number: `-b`.
- The last member of several has a lower dictionary size: lzip 1.20 on, clzip or lzlib 1.10 on, or plzip.
- A match longer than L does not exist within a window, but all lengths up to 273 do, so L shows only by
  coding again.
