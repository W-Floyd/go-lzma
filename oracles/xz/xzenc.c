/* Black-box oracle around the public API of liblzma. The options are described in build.sh.
   stdin: records [u32le n][n bytes]; stdout: [u32le m][m bytes] for each. A failed record gives m = 0xFFFFFFFF. */
#include <lzma.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/* Named by number, so that one source builds against every release. */
#define ID_ARM64 0x0A
#define ID_RISCV 0x0B

static uint8_t *out;
static size_t out_cap;

static void die(const char *a, const char *b)
{
	fprintf(stderr, "xzenc: %s %s\n", a, b);
	exit(2);
}

static bool eq(const char *a, const char *b) { return strcmp(a, b) == 0; }

static uint64_t num(const char *s)
{
	char *e;
	uint64_t v = strtoull(s, &e, 0);
	if (e == s) die("bad number", s);
	if (*e == 'K' || *e == 'k') v <<= 10, e++;
	else if (*e == 'M' || *e == 'm') v <<= 20, e++;
	else if (*e == 'G' || *e == 'g') v <<= 30, e++;
	if (*e) die("bad number", s);
	return v;
}

static uint32_t preset_of(const char *s)
{
	uint32_t p = (uint32_t)strtoul(s, NULL, 10);
	if (s[strlen(s) - 1] == 'e') p |= LZMA_PRESET_EXTREME;
	return p;
}

/* Runs the coder: feed bytes per call (0: all with LZMA_FINISH), flushes after given offsets. */
static bool run(lzma_stream *s, const uint8_t *in, size_t n, uint64_t feed, size_t room,
		const uint64_t *fl, int nfl, lzma_action flact, size_t *m)
{
	size_t pos = 0, w = 0;
	int f = 0;
	if (out_cap == 0) out = malloc(out_cap = 1 << 16);
	s->avail_in = 0;
	for (;;) {
		lzma_action act = LZMA_RUN;
		if (s->avail_in == 0) {
			size_t k = n - pos;
			if (f < nfl && fl[f] < n && fl[f] - pos < k) k = fl[f] - pos;
			if (feed && k > feed) k = feed;
			s->next_in = in + pos;
			s->avail_in = k;
			pos += k;
		}
		if (f < nfl && pos == fl[f] && pos < n) act = flact;
		else if (pos == n) act = LZMA_FINISH;
		for (;;) {
			if (w == out_cap) out = realloc(out, out_cap *= 2);
			size_t r = out_cap - w;
			if (room && r > room) r = room;
			s->next_out = out + w;
			s->avail_out = r;
			lzma_ret ret = lzma_code(s, act);
			w += r - s->avail_out;
			if (ret == LZMA_STREAM_END) {
				if (act == LZMA_FINISH) {
					*m = w;
					return true;
				}
				f++;
				break;
			}
			if (ret != LZMA_OK) {
				fprintf(stderr, "xzenc: lzma_code gives %d\n", (int)ret);
				return false;
			}
			if (act == LZMA_RUN && s->avail_in == 0) break;
		}
	}
}

int main(int argc, char **argv)
{
	const char *format = "raw2", *filters = NULL;
	uint32_t preset = 6;
	uint64_t feed = 0, room = 0, limit = 0, block = 0;
	uint32_t threads = 0;
	int check = LZMA_CHECK_CRC64, eopm = 1, consumed = 0, decode = 0;
	uint64_t fl[64];
	int nfl = 0;
	lzma_action flact = LZMA_SYNC_FLUSH;
	uint8_t *dict = NULL;
	lzma_options_lzma o;

	for (int i = 1; i < argc; i++)
		if (strncmp(argv[i], "preset=", 7) == 0) preset = preset_of(argv[i] + 7);
	memset(&o, 0, sizeof o);
	if (lzma_lzma_preset(&o, preset)) die("bad", "preset");
	for (int i = 1; i < argc; i++) {
		char *v = strchr(argv[i], '=');
		if (!v) die("not key=value:", argv[i]);
		*v++ = 0;
		const char *k = argv[i];
		if (eq(k, "preset")) ;
		else if (eq(k, "format")) format = v;
		else if (eq(k, "lc")) o.lc = (uint32_t)num(v);
		else if (eq(k, "lp")) o.lp = (uint32_t)num(v);
		else if (eq(k, "pb")) o.pb = (uint32_t)num(v);
		else if (eq(k, "nice")) o.nice_len = (uint32_t)num(v);
		else if (eq(k, "depth")) o.depth = (uint32_t)num(v);
		else if (eq(k, "dict")) o.dict_size = (uint32_t)num(v);
		else if (eq(k, "mode")) o.mode = eq(v, "fast") ? LZMA_MODE_FAST : LZMA_MODE_NORMAL;
		else if (eq(k, "mf")) o.mf = eq(v, "hc3") ? LZMA_MF_HC3 : eq(v, "hc4") ? LZMA_MF_HC4
				: eq(v, "bt2") ? LZMA_MF_BT2 : eq(v, "bt3") ? LZMA_MF_BT3 : LZMA_MF_BT4;
		else if (eq(k, "check")) check = eq(v, "none") ? 0 : eq(v, "crc32") ? 1 : eq(v, "crc64") ? 4 : 10;
		else if (eq(k, "feed")) feed = num(v);
		else if (eq(k, "room")) room = num(v);
		else if (eq(k, "limit")) limit = num(v);
		else if (eq(k, "block")) block = num(v);
		else if (eq(k, "threads")) threads = (uint32_t)num(v);
		else if (eq(k, "eopm")) eopm = (int)num(v);
		else if (eq(k, "consumed")) consumed = (int)num(v);
		else if (eq(k, "decode")) decode = (int)num(v);
		else if (eq(k, "filters")) filters = v;
		else if (eq(k, "flush")) {
			for (char *t = strtok(v, ","); t && nfl < 64; t = strtok(NULL, ",")) fl[nfl++] = num(t);
		} else if (eq(k, "flushkind")) flact = eq(v, "full") ? LZMA_FULL_FLUSH : LZMA_SYNC_FLUSH;
		else if (eq(k, "presetdict")) {
			FILE *f = fopen(v, "rb");
			if (!f) die("cannot open", v);
			fseek(f, 0, SEEK_END);
			o.preset_dict_size = (uint32_t)ftell(f);
			rewind(f);
			dict = malloc(o.preset_dict_size + 1);
			if (fread(dict, 1, o.preset_dict_size, f) != o.preset_dict_size) die("cannot read", v);
			fclose(f);
			o.preset_dict = dict;
		} else die("unknown option", k);
	}

	lzma_filter fs[LZMA_FILTERS_MAX + 1];
	static lzma_options_bcj bcj[4];
	static lzma_options_delta delta[4];
	int nf = 0;
	if (filters && *filters)
		for (char *t = strtok((char *)filters, ","); t; t = strtok(NULL, ",")) {
			char *a = strchr(t, ':');
			if (nf == 3) die("too many", "filters");
			if (a) *a++ = 0;
			if (eq(t, "delta")) {
				delta[nf].type = LZMA_DELTA_TYPE_BYTE;
				delta[nf].dist = a ? (uint32_t)num(a) : 1;
				fs[nf].id = LZMA_FILTER_DELTA;
				fs[nf].options = &delta[nf];
				nf++;
				continue;
			}
			fs[nf].id = eq(t, "x86") ? LZMA_FILTER_X86 : eq(t, "powerpc") ? LZMA_FILTER_POWERPC
				: eq(t, "ia64") ? LZMA_FILTER_IA64 : eq(t, "arm") ? LZMA_FILTER_ARM
				: eq(t, "armthumb") ? LZMA_FILTER_ARMTHUMB : eq(t, "sparc") ? LZMA_FILTER_SPARC
				: eq(t, "arm64") ? ID_ARM64 : eq(t, "riscv") ? ID_RISCV : LZMA_VLI_UNKNOWN;
			if (fs[nf].id == LZMA_VLI_UNKNOWN) die("unknown filter", t);
			fs[nf].options = NULL;
			if (a) {
				bcj[nf].start_offset = (uint32_t)num(a);
				fs[nf].options = &bcj[nf];
			}
			nf++;
		}
	fs[nf].id = eq(format, "raw1") ? 0x4000000000000001ULL : LZMA_FILTER_LZMA2;
	if (eq(format, "raw1") && !eopm) {
#if LZMA_VERSION >= 50040002U
		fs[nf].id = LZMA_FILTER_LZMA1EXT;
		o.ext_flags = 0;
		lzma_set_ext_size(o, UINT64_MAX);
#else
		die("eopm=0 needs", "5.4.0");
#endif
	}
	fs[nf++].options = &o;
	fs[nf].id = LZMA_VLI_UNKNOWN;
	fs[nf].options = NULL;

	uint8_t *in = NULL;
	size_t in_cap = 0;
	lzma_stream s = LZMA_STREAM_INIT;
	for (;;) {
		uint8_t h[4];
		size_t got = fread(h, 1, 4, stdin);
		if (got == 0) break;
		if (got != 4) die("short", "record");
		size_t n = h[0] | h[1] << 8 | h[2] << 16 | (size_t)h[3] << 24, m = 0;
		if (n + 1 > in_cap) in = realloc(in, in_cap = n + 1);
		if (fread(in, 1, n, stdin) != n) die("short", "record");
		lzma_ret r;
		bool ok = true;
		uint64_t used = n;
		if (eq(format, "raw1") || eq(format, "raw2"))
			r = decode ? lzma_raw_decoder(&s, fs) : lzma_raw_encoder(&s, fs);
		else if (decode) r = lzma_auto_decoder(&s, UINT64_MAX, LZMA_CONCATENATED);
		else if (eq(format, "alone")) r = lzma_alone_encoder(&s, &o);
		else if (eq(format, "xz") && !threads) r = lzma_stream_encoder(&s, fs, (lzma_check)check);
		else if (eq(format, "xz")) {
#if LZMA_VERSION >= 50010042U
			lzma_mt mt;
			memset(&mt, 0, sizeof mt);
			mt.threads = threads;
			mt.block_size = block;
			mt.filters = fs;
			mt.check = (lzma_check)check;
			r = lzma_stream_encoder_mt(&s, &mt);
#else
			die("threads need", "5.2.0");
			r = LZMA_PROG_ERROR;
#endif
		} else if (eq(format, "xzbuf")) {
			/* The one-call interface, lzma_stream_buffer_encode. */
			size_t cap = lzma_stream_buffer_bound(n);
			if (cap > out_cap) out = realloc(out, out_cap = cap);
			r = lzma_stream_buffer_encode(fs, (lzma_check)check, NULL, in, n, out, &m, out_cap);
			ok = r == LZMA_OK;
			goto answer;
		} else if (eq(format, "microlzma")) {
#if LZMA_VERSION >= 50040002U
			if (limit == 0) die("microlzma needs", "limit");
			r = lzma_microlzma_encoder(&s, &o);
			if (r == LZMA_OK) {
				if (limit > out_cap) out = realloc(out, out_cap = limit);
				s.next_in = in;
				s.avail_in = n;
				s.next_out = out;
				s.avail_out = limit;
				r = lzma_code(&s, LZMA_FINISH);
				ok = r == LZMA_STREAM_END;
				m = limit - s.avail_out;
				used = s.total_in;
				goto answer;
			}
#else
			die("microlzma needs", "5.4.0");
			r = LZMA_PROG_ERROR;
#endif
		} else { die("unknown format", format); return 2; }
		if (r != LZMA_OK) ok = false;
		else ok = run(&s, in, n, feed, room, fl, nfl, flact, &m);
answer:
		if (!ok) {
			fprintf(stderr, "xzenc: failed, %d\n", (int)r);
			memset(h, 0xFF, 4);
			fwrite(h, 1, 4, stdout);
			fflush(stdout);
			continue;
		}
		size_t t = m + (consumed ? 4 : 0);
		for (int i = 0; i < 4; i++) h[i] = (uint8_t)(t >> 8 * i);
		fwrite(h, 1, 4, stdout);
		if (consumed) {
			for (int i = 0; i < 4; i++) h[i] = (uint8_t)(used >> 8 * i);
			fwrite(h, 1, 4, stdout);
		}
		fwrite(out, 1, m, stdout);
		fflush(stdout);
	}
	lzma_end(&s);
	return 0;
}
