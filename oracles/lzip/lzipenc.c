/* Runs an lzip-like program once per record.
 *
 *   lzipenc bin=PROGRAM [level=0..9] [s=DICT] [m=LEN] [b=MEMBER] [S=VOLUME] [B=BLOCK] [n=THREADS] [arg=RAW]
 *
 * stdin: records [u32le n][n bytes]; stdout: [u32le m][m bytes] for each. Options are passed on in the order
 * given. With S= the volumes are joined. A failure of the program ends lzipenc with status 1.
 */
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

static void die(const char *what) {
	fprintf(stderr, "lzipenc: %s\n", what);
	exit(1);
}

static char *join(const char *a, const char *b) {
	size_t n = strlen(a) + strlen(b) + 1;
	char *p = malloc(n);
	if (!p) die("no memory");
	snprintf(p, n, "%s%s", a, b);
	return p;
}

/* Appends the file to *buf and removes it; 0 if there is none. */
static int slurp(const char *path, char **buf, size_t *len) {
	FILE *f = fopen(path, "rb");
	if (!f) return 0;
	for (;;) {
		*buf = realloc(*buf, *len + 65536);
		if (!*buf) die("no memory");
		size_t n = fread(*buf + *len, 1, 65536, f);
		*len += n;
		if (n < 65536) break;
	}
	fclose(f);
	unlink(path);
	return 1;
}

int main(int argc, char **argv) {
	/* Long names: the short ones differ in lzip 1.0 and before. */
	static const struct { const char *key, *opt; } names[] = {
		{"s=", "--dictionary-size="}, {"m=", "--match-length="}, {"b=", "--member-size="},
		{"S=", "--volume-size="}, {"B=", "--data-size="}, {"n=", "--threads="}, {"level=", "-"}, {"arg=", ""},
	};
	char **av = calloc(argc + 4, sizeof *av);
	const char *bin = NULL;
	int ac = 1, volumes = 0;
	for (int i = 1; i < argc; i++) {
		size_t k, kn = sizeof names / sizeof *names;
		if (!strncmp(argv[i], "bin=", 4)) { bin = argv[i] + 4; continue; }
		for (k = 0; k < kn && strncmp(argv[i], names[k].key, strlen(names[k].key)); k++) {}
		if (k == kn) die(join("unknown option ", argv[i]));
		if (names[k].key[0] == 'S') volumes = 1;
		av[ac++] = join(names[k].opt, argv[i] + strlen(names[k].key));
	}
	if (!bin) die("bin= is missing");
	av[0] = (char *)bin;

	const char *tmp = getenv("TMPDIR");
	char *dir = join(tmp && *tmp ? tmp : "/tmp", "/lzipenc.XXXXXX");
	if (!mkdtemp(dir)) die("no temporary directory");
	char *in = join(dir, "/in"), *out = join(dir, "/out");
	if (volumes) { av[ac++] = "-o"; av[ac++] = out; }
	else av[ac++] = "-c";

	unsigned char h[4];
	int status = 0;
	while (fread(h, 1, 4, stdin) == 4) {
		size_t n = h[0] | h[1] << 8 | h[2] << 16 | (size_t)h[3] << 24, len = 0;
		char *data = malloc(n + 1), *res = NULL;
		if (!data || fread(data, 1, n, stdin) != n) die("short record");
		FILE *f = fopen(in, "wb");
		if (!f || fwrite(data, 1, n, f) != n || fclose(f)) die("cannot write the input");
		free(data);

		pid_t pid = fork();
		if (pid < 0) die("fork");
		if (!pid) {
			int i = open(in, O_RDONLY), o = volumes ? 2 : open(out, O_WRONLY | O_CREAT | O_TRUNC, 0600);
			if (i < 0 || o < 0) _exit(127);
			dup2(i, 0);
			dup2(o, 1);
			execv(bin, av);
			_exit(127);
		}
		int st;
		if (waitpid(pid, &st, 0) != pid || st) {
			fprintf(stderr, "lzipenc: %s: wait status %#x\n", bin, st);
			status = 1;
			break;
		}
		if (volumes) {
			for (int v = 1;; v++) {
				char ext[32];
				snprintf(ext, sizeof ext, "%05d.lz", v);
				char *p = join(out, ext);
				int ok = slurp(p, &res, &len);
				free(p);
				if (!ok) break;
			}
			/* plzip ignores the option and writes one file. */
			char *p = join(out, ".lz");
			if (!len && !slurp(p, &res, &len) && !slurp(out, &res, &len)) die("no output");
			free(p);
		} else if (!slurp(out, &res, &len)) die("no output");
		for (int i = 0; i < 4; i++) h[i] = (uint32_t)len >> 8 * i;
		if (fwrite(h, 1, 4, stdout) != 4 || fwrite(res, 1, len, stdout) != len || fflush(stdout)) die("write");
		free(res);
	}
	unlink(in);
	unlink(out);
	rmdir(dir);
	return status;
}
