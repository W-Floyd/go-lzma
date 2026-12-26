# The .lz file: format

What lzip, clzip, plzip and lzlib write and read. From the published description of the format in lzip's
manual, and from what lzip 0.1 to 1.26 (every release but 1.6, which cannot be had) and lzlib's minilzip 0.1
to 1.16 do with crafted files. The LZMA stream is in [../lzma/FORMAT.md](../lzma/FORMAT.md); names such as D
or *rep* are from there. What bytes an encoder chooses is in [SPEC.md](SPEC.md).

All numbers in files are lowest byte first. `[a, b)` is a half-open range.

## Member

A file is one or more members, one after the other. Each stands alone: probabilities, distances and
dictionary start afresh, and the position counts from the member's start. The data are those of all members
joined.

| offset | size | |
|---|---|---|
| 0 | 4 | `LZIP` (4C 5A 49 50) |
| 4 | 1 | version, 0 or 1 |
| 5 | 1 | dictionary size, [coded](#dictionary-size) |
| 6 | | LZMA1 stream, always lc = 3, lp = 0, pb = 2, always with an end marker |
| end | 20, or 12 in version 0 | trailer |

The trailer:

| offset | size | |
|---|---|---|
| 0 | 4 | CRC-32 of the member's data (the usual one, polynomial EDB88320 reflected, as in gzip) |
| 4 | 8 | size of the member's data |
| 12 | 8 | size of the member, header and trailer included. Not in version 0 |

A member without data is valid: only the end marker is in its stream. In version 1 it has 36 bytes, in
version 0 it has 28.

## Dictionary size

For the byte c, let n = c & 31 and f = c >> 5. n must be 12 to 29, else the header is invalid. The size is
2^n - f * 2^(n-4), but 4096 if n = 12, whatever f is. Version 0 and the version 1 of lzip 1.3 and 1.4 know
no f: they write 0, and lzip up to 1.3 refuses others, and up to 1.1 takes and writes n = 30 too.

Coding a size s, 4096 to 2^29, gives the smallest size not below s: n is the number of bits of s - 1; then
if s > 4096, f is the greatest of 7, 6, ..., 1 with 2^n - f * 2^(n-4) >= s, or 0 if none has it.

## End of a member

The stream ends with the marker D = 0xFFFFFFFF, *length 2*, and the encoder's 5 last bytes; the trailer
follows at once. The first byte of the LZMA stream is 0.

- Another length in the marker is an error, except:
- **Length 3 is the sync marker** of lzlib (LZ_compress_sync_flush). It ends no member. S and D0 to D3 stay
  as before the marker; the probabilities stay as the marker left them; the range coder starts again: 5 new
  bytes, the first 0. Any number of them may follow each other at one position (the encoder repeats it until
  the decoder's look-ahead is filled). Read by lzip 1.7 to 1.24 and by lzlib 0.4 and up; an error in lzip
  1.25 and up. No program writes it, only the library when asked. lzip's manual says it is not valid in a
  file.
- No end marker is an error, though the size is known: nothing tells the size before the stream.

## Versions

| | version 0 | version 1 |
|---|---|---|
| written by lzip | 0.1 to 1.3 | 1.4 and up |
| read by lzip | 0.1 to 1.17 | 1.3 and up |
| written by the others | never | always |
| many members | the format allows it, no lzip writes it | `-b`, `-S`, plzip |

Any other version is an error. In version 0 the end of a member can be found only by decoding it.

## A repeated match before any data

lzip up to 1.1 looks for a repeated match at position 0 too. Its distances are all 1 then, and the byte
before the data counts as 0 (see SPEC.md). So **a file that starts with a zero byte gives a stream that
starts with a rep match or a short rep**, which is an error by the LZMA specification and in xz and 7-Zip.
All lzip and lzlib decoders read it: a rep match or short rep may reach before the data, and gets zero bytes
there. A new match may not: D >= position is an error (in lzip from 1.11, lzlib from 1.1; before, zero bytes
too).

A reader of .lz files should therefore accept rep matches that reach before the start of a member.

## Reading a file

What follows the first member:

1. Nothing: done.
2. A valid header: another member.
3. Fewer than 6 bytes, which are the beginning of a header (one byte `L` is enough): a truncated header, an
   error from lzip 1.18 on.
4. `LZIP` with a bad version or dictionary size: an error, in all releases that read more than one member.
5. 6 bytes or more, with 2 or 3 of the 4 magic bytes right, each in its place: a corrupt header, an error
   from 1.20 on; not with `--loose-trailing`.
6. Else *trailing data*: ignored without a message, or an error with `-a` (`--trailing-error`), all data
   being put out before.

Before those releases, cases 3 and 5 were trailing data.

An **empty member** in a file of more than one is an error from lzip 1.25 on when the input is a file that
can be sought, not when it is a pipe. A file that is just one empty member is always valid.

Other checks, errors in every release if not said otherwise:

- CRC, data size, member size.
- First byte of the LZMA stream not 0: from 1.25 on.
- D + 1 greater than the dictionary size.
- Input that ends within a member; an empty input; an input that does not start with a header.
