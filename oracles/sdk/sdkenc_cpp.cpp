// sdkenc for SDK releases before 4.58 (and LZMA Utils 4.32.x), whose encoder is a C++ class.
// Same records and arguments as sdkenc.c; mf= is the name of the match finder (bt2, bt4, hc4, pat2h...).

#include "StdAfx.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <string>
#include "Common/MyInitGuid.h"
#include "LZMAEncoder.h"

struct Source : ISequentialInStream, CMyUnknownImp {
  MY_UNKNOWN_IMP
  const unsigned char *p; size_t left, feed;
  STDMETHOD(Read)(void *d, UInt32 n, UInt32 *done) {
    size_t k = n;
    if (k > left) k = left;
    if (feed && k > feed) k = feed;
    memcpy(d, p, k); p += k; left -= k;
    if (done) *done = (UInt32)k;
    return S_OK;
  }
#ifdef HAVE_READPART
  STDMETHOD(ReadPart)(void *d, UInt32 n, UInt32 *done) { return Read(d, n, done); }
#endif
};
struct Sink : ISequentialOutStream, CMyUnknownImp {
  MY_UNKNOWN_IMP
  std::string s;
  STDMETHOD(Write)(const void *d, UInt32 n, UInt32 *done) {
    s.append((const char *)d, n);
    if (done) *done = n;
    return S_OK;
  }
#ifdef HAVE_CLOSE
  STDMETHOD(Close)() { return S_OK; }
#endif
#ifdef HAVE_READPART
  STDMETHOD(WritePart)(const void *d, UInt32 n, UInt32 *done) { return Write(d, n, done); }
#endif
};

static int nargs; static char **args;
static const char *opt(const char *key) {
  size_t k = strlen(key);
  for (int i = 1; i < nargs; i++)
    if (!strncmp(args[i], key, k) && args[i][k] == '=') return args[i] + k + 1;
  return 0;
}
static unsigned long number(const char *key, unsigned long dflt) {
  const char *v = opt(key);
  if (!v) return dflt;
  char *e; unsigned long x = strtoul(v, &e, 0);
  if (*e == 'k') x <<= 10; else if (*e == 'm') x <<= 20; else if (*e == 'g') x <<= 30;
  return x;
}
static void die(const char *what, long r) { fprintf(stderr, "sdkenc: %s: %lx\n", what, r); exit(2); }

int main(int argc, char **argv) {
  nargs = argc; args = argv;
  unsigned char h[4];
  bool alone = opt("format") && !strcmp(opt("format"), "alone");
  while (fread(h, 1, 4, stdin) == 4) {
    size_t n = h[0] | h[1] << 8 | h[2] << 16 | (size_t)h[3] << 24;
    unsigned char *in = (unsigned char *)malloc(n + 1);
    if (fread(in, 1, n, stdin) != n) die("short input", 0);
    PROPID id[16]; PROPVARIANT v[16]; int k = 0;
    static const struct { const char *name; PROPID id; } ui[] = {
      {"dict", NCoderPropID::kDictionarySize}, {"pb", NCoderPropID::kPosStateBits},
      {"lc", NCoderPropID::kLitContextBits}, {"lp", NCoderPropID::kLitPosBits},
      {"fb", NCoderPropID::kNumFastBytes}, {"algo", NCoderPropID::kAlgorithm},
#ifdef HAVE_CYCLES
      {"mc", NCoderPropID::kMatchFinderCycles},
#endif
    };
    for (size_t i = 0; i < sizeof ui / sizeof *ui; i++)
      if (opt(ui[i].name)) { id[k] = ui[i].id; v[k].vt = VT_UI4; v[k++].ulVal = (UInt32)number(ui[i].name, 0); }
    if (opt("threads")) { id[k] = NCoderPropID::kMultiThread; v[k].vt = VT_BOOL; v[k++].boolVal = number("threads", 1) > 1 ? VARIANT_TRUE : VARIANT_FALSE; }
    if (opt("eos")) { id[k] = NCoderPropID::kEndMarker; v[k].vt = VT_BOOL; v[k++].boolVal = number("eos", 0) ? VARIANT_TRUE : VARIANT_FALSE; }
    wchar_t mf[16] = {0};
    if (opt("mf")) {
      for (int i = 0; i < 15 && opt("mf")[i]; i++) mf[i] = opt("mf")[i];
      id[k] = NCoderPropID::kMatchFinder; v[k].vt = VT_BSTR; v[k++].bstrVal = mf;
    }
    NCompress::NLZMA::CEncoder *e = new NCompress::NLZMA::CEncoder;
    e->AddRef();
    long r = e->SetCoderProperties(id, v, k);
    if (r) die("props", r);
    Source src; src.p = in; src.left = n; src.feed = number("feed", 0); src.AddRef();
    Sink out; out.AddRef();
    if (alone || number("props", 0)) e->WriteCoderProperties(&out);
    if (alone) {
      unsigned long long size = number("eos", 0) ? ~0ull : n;
      for (int i = 0; i < 8; i++) out.s += (char)(size >> (8 * i));
    }
    r = e->Code(&src, &out, 0, 0, 0);
    if (r) die("encode", r);
    e->Release();
    size_t m = out.s.size();
    for (int i = 0; i < 4; i++) h[i] = (unsigned char)(m >> (8 * i));
    fwrite(h, 1, 4, stdout); fwrite(out.s.data(), 1, m, stdout); fflush(stdout);
    free(in);
  }
  return 0;
}
