#!/bin/bash
# Builds the black-box oracles of all XZ Utils releases in sources.txt.
#
#   build.sh DIR [RELEASE...]
#
# DIR/src gets the sources, DIR/cli/RELEASE/xz (and lzma) the program, DIR/xzenc/RELEASE the wrapper around the
# library. Needs git and a C compiler. The sources are taken from the repository and only src/ is unpacked:
# the backdoor of 5.6.0 and 5.6.1 needs files of the release archives and of tests/, which never get here.
#
# xzenc reads records [u32le n][n bytes] from stdin and answers each with [u32le m][m bytes]; m = 0xFFFFFFFF and no
# bytes for a record that failed. Records are independent. Options, all key=value:
#
#   format=   raw2 (LZMA2), raw1 (LZMA1 with end marker), alone (.lzma), xz (stream encoder, threaded if threads= is
#             given), xzbuf (one-call .xz), microlzma (5.4.0 and up)
#   preset=   0..9, with or without e; default 6. The next ones change single options of it:
#   lc= lp= pb= dict= mode=fast|normal mf=hc3|hc4|bt2|bt3|bt4 nice= depth=
#   filters=  filters before LZMA2: x86[:start],powerpc,ia64,arm,armthumb,sparc,arm64,riscv,delta:dist,...
#   check=    none|crc32|crc64|sha256
#   threads=  number of threads, block= block size (0: the default rule)
#   presetdict=FILE    preset dictionary, for the raw formats
#   flush=off,off,...  flush after these input offsets, flushkind=sync|full
#   limit=    output limit for microlzma; consumed=1 puts the input bytes used, u32le, before the answer
#   eopm=0    raw1 without end marker (5.4.0 and up)
#   feed= room=        input and output bytes per library call; must not change anything
#   decode=1  decode instead, with the same options
set -eu
here=$(cd "$(dirname "$0")" && pwd)
dir=${1:?usage: build.sh DIR [RELEASE...]}; shift
mkdir -p "$dir/src"; dir=$(cd "$dir" && pwd)
repo=$dir/src/xz.git
[ -d "$repo" ] || git clone -q --bare https://github.com/tukaani-project/xz.git "$repo"
[ $# -gt 0 ] || set -- $(grep -v '^#' "$here/sources.txt" | cut -d' ' -f1)

for r in "$@"; do
	want=$(awk -v r="$r" '$1 == r { print $2 }' "$here/sources.txt")
	[ -n "$want" ] || { echo "unknown release $r" >&2; exit 1; }
	[ -d "$dir/src/$r" ] && continue
	git --git-dir="$repo" archive "v$r" src >"$dir/src/$r.tar"
	[ "$(shasum -a 256 <"$dir/src/$r.tar" | cut -d' ' -f1)" = "$want" ] || { echo "$r: bad checksum" >&2; exit 1; }
	mkdir "$dir/src/$r"
	tar xf "$dir/src/$r.tar" -C "$dir/src/$r"
	rm "$dir/src/$r.tar"
done
printf '%s\n' "$@" | xargs -n 1 -P "${JOBS:-4}" sh "$here/build1.sh" "$dir"
rm -rf "$dir/obj"
