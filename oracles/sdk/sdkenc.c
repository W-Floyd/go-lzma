/* sdkenc: LZMA and LZMA2 encoding through the public C interface of one LZMA SDK release.
   Arguments are key=value, see "Oracle" in lzma/SPEC-SDK.md. SDK is the release times 100. */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "LzmaEnc.h"
#if SDK >= 904
#include "Lzma2Enc.h"
#endif

#if SDK >= 1700
#define IN_SELF const ISeqInStream *
#define OUT_SELF const ISeqOutStream *
#define ALLOC_SELF ISzAllocPtr
#else
#define IN_SELF void *
#define OUT_SELF void *
#define ALLOC_SELF void *
#endif

static void *do_alloc(ALLOC_SELF p, size_t n) { (void)p; return n ? malloc(n) : NULL; }
static void do_free(ALLOC_SELF p, void *q) { (void)p; free(q); }
static ISzAlloc heap = { do_alloc, do_free };

typedef struct { ISeqInStream vt; const Byte *p; size_t left, feed; } Source;
typedef struct { ISeqOutStream vt; Byte *p; size_t n, cap; } Sink;

static SRes src_read(IN_SELF q, void *buf, size_t *size)
{
  Source *s = (Source *)(void *)q;
  size_t k = *size;
  if (k > s->left) k = s->left;
  if (s->feed && k > s->feed) k = s->feed;
  memcpy(buf, s->p, k);
  s->p += k; s->left -= k; *size = k;
  return SZ_OK;
}

static void put(Sink *s, const void *p, size_t n)
{
  if (s->n + n > s->cap) {
    s->cap = (s->n + n) * 2;
    s->p = (Byte *)realloc(s->p, s->cap);
  }
  if (n) memcpy(s->p + s->n, p, n);
  s->n += n;
}

static size_t sink_write(OUT_SELF q, const void *p, size_t n)
{
  put((Sink *)(void *)q, p, n);
  return n;
}

static int nargs; static char **args;

static const char *opt(const char *key)
{
  size_t k = strlen(key);
  for (int i = 1; i < nargs; i++)
    if (!strncmp(args[i], key, k) && args[i][k] == '=')
      return args[i] + k + 1;
  return NULL;
}
static unsigned long long number(const char *key, unsigned long long dflt)
{
  const char *v = opt(key);
  if (!v) return dflt;
  char *e; unsigned long long x = strtoull(v, &e, 0);
  if (*e == 'k') x <<= 10; else if (*e == 'm') x <<= 20; else if (*e == 'g') x <<= 30;
  return x;
}
static void die(const char *what, int r) { fprintf(stderr, "sdkenc: %s: %d\n", what, r); exit(2); }

static void fill(CLzmaEncProps *p, size_t n)
{
  LzmaEncProps_Init(p);
  p->level = (int)number("level", 5);
  p->dictSize = (UInt32)number("dict", 0);
  if (opt("lc")) p->lc = (int)number("lc", 0);
  if (opt("lp")) p->lp = (int)number("lp", 0);
  if (opt("pb")) p->pb = (int)number("pb", 0);
  if (opt("algo")) p->algo = (int)number("algo", 0);
  if (opt("fb")) p->fb = (int)number("fb", 0);
  if (opt("bt")) p->btMode = (int)number("bt", 0);
  if (opt("hash")) p->numHashBytes = (int)number("hash", 0);
  if (opt("threads")) p->numThreads = (int)number("threads", 0);
  p->mc = (UInt32)number("mc", 0);
  p->writeEndMark = (unsigned)number("eos", 0);
#if SDK >= 921
  if (opt("reduce"))
    p->reduceSize = !strcmp(opt("reduce"), "auto") ? n : number("reduce", 0);
#endif
#if SDK >= 2301
  if (opt("hashbits")) p->numHashOutBits = (unsigned)number("hashbits", 0);
#endif
  (void)n;
}

static void encode1(const Byte *in, size_t n, Sink *out, int alone)
{
  CLzmaEncProps props;
  Byte head[13]; SizeT hs = 5;
  int r, eos = (int)number("eos", 0);
  int stream = opt("input") && !strcmp(opt("input"), "stream");
  CLzmaEncHandle e = LzmaEnc_Create(&heap);
  if (!e) die("create", 0);
  fill(&props, n);
  if ((r = LzmaEnc_SetProps(e, &props)) != 0) die("props", r);
  LzmaEnc_WriteProperties(e, head, &hs);
  for (int i = 0; i < 8; i++)
    head[5 + i] = (Byte)((eos ? ~0ull : (unsigned long long)n) >> (8 * i));
  if (alone) put(out, head, 13);
  else if (number("props", 0)) put(out, head, 5);
#if SDK >= 1701
  if (opt("datasize"))
    LzmaEnc_SetDataSize(e, !strcmp(opt("datasize"), "auto") ? n : number("datasize", 0));
#endif
  if (stream) {
    Source s; memset(&s, 0, sizeof s);
    s.vt.Read = src_read; s.p = in; s.left = n; s.feed = number("feed", 0);
    out->vt.Write = sink_write;
    r = LzmaEnc_Encode(e, &out->vt, &s.vt, NULL, &heap, &heap);
  } else {
    SizeT cap = n + n / 2 + 65536;
    Byte *buf = (Byte *)malloc(cap);
    r = LzmaEnc_MemEncode(e, buf, &cap, in, n, eos, NULL, &heap, &heap);
    put(out, buf, cap);
    free(buf);
  }
  if (r) die("encode", r);
  LzmaEnc_Destroy(e, &heap, &heap);
}

#if SDK >= 904
static void encode2(const Byte *in, size_t n, Sink *out)
{
  CLzma2EncProps props;
  int r;
  int stream = opt("input") && !strcmp(opt("input"), "stream");
  CLzma2EncHandle e = Lzma2Enc_Create(&heap, &heap);
  if (!e) die("create", 0);
  Lzma2EncProps_Init(&props);
  fill(&props.lzmaProps, n);
  if (opt("blocksize"))
    props.blockSize = !strcmp(opt("blocksize"), "solid") ? ~(size_t)0 : number("blocksize", 0);
#if SDK >= 1701
  if (opt("blockthreads")) props.numBlockThreads_Max = (int)number("blockthreads", 0);
#else
  if (opt("blockthreads")) props.numBlockThreads = (int)number("blockthreads", 0);
#endif
  if (opt("totalthreads")) props.numTotalThreads = (int)number("totalthreads", 0);
  if ((r = Lzma2Enc_SetProps(e, &props)) != 0) die("props", r);
  if (number("props", 0)) { Byte b = Lzma2Enc_WriteProperties(e); put(out, &b, 1); }
  Source s; memset(&s, 0, sizeof s);
  s.vt.Read = src_read; s.p = in; s.left = n; s.feed = number("feed", 0);
  out->vt.Write = sink_write;
#if SDK >= 1701
  if (opt("datasize"))
    Lzma2Enc_SetDataSize(e, !strcmp(opt("datasize"), "auto") ? n : number("datasize", 0));
  if (stream)
    r = Lzma2Enc_Encode2(e, &out->vt, NULL, NULL, &s.vt, NULL, 0, NULL);
  else
    r = Lzma2Enc_Encode2(e, &out->vt, NULL, NULL, NULL, in, n, NULL);
#else
  (void)stream;
  r = Lzma2Enc_Encode(e, &out->vt, &s.vt, NULL);
#endif
  if (r) die("encode", r);
  Lzma2Enc_Destroy(e);
}
#endif

int main(int argc, char **argv)
{
  Byte h[4];
  nargs = argc; args = argv;
  const char *f = opt("format");
  if (!f) f = "raw1";
  while (fread(h, 1, 4, stdin) == 4) {
    size_t n = h[0] | h[1] << 8 | h[2] << 16 | (size_t)h[3] << 24;
    Byte *in = (Byte *)malloc(n + 1);
    if (fread(in, 1, n, stdin) != n) die("short input", 0);
    Sink out; memset(&out, 0, sizeof out);
    if (!strcmp(f, "raw1")) encode1(in, n, &out, 0);
    else if (!strcmp(f, "alone")) encode1(in, n, &out, 1);
#if SDK >= 904
    else if (!strcmp(f, "raw2")) encode2(in, n, &out);
#endif
    else die("unknown format", 0);
    for (int i = 0; i < 4; i++) h[i] = (Byte)(out.n >> (8 * i));
    fwrite(h, 1, 4, stdout);
    fwrite(out.p, 1, out.n, stdout);
    fflush(stdout);
    free(out.p); free(in);
  }
  return 0;
}
