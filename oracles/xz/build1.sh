#!/bin/sh
# build1.sh OUT RELEASE: builds one release from OUT/src/RELEASE. Called by build.sh.
set -e
out=$1 r=$2
here=$(cd "$(dirname "$0")" && pwd)
top=$out/src/$r/src
obj=$out/obj/$r
mkdir -p "$obj/liblzma" "$obj/xz" "$out/cli/$r" "$out/xzenc"
inc="-I$here -I$top/common -I$top/liblzma/api"
for d in common check lz rangecoder lzma delta simple subblock; do inc="$inc -I$top/liblzma/$d"; done
cc="cc -std=gnu99 -O2 -w -DHAVE_CONFIG_H"
for f in $(find "$top/liblzma" -name '*.c' ! -name '*tablegen.c' ! -name '*_small.c' ! -name '*consts_gen.c' ! -name chunk_size.c ! -path '*/subblock/*'); do
	$cc $inc -DTUKLIB_SYMBOL_PREFIX=lzma_ -c "$f" -o "$obj/liblzma/$(basename "$f" .c).o"
done
for f in tuklib_physmem tuklib_cpucores; do
	[ -f "$top/common/$f.c" ] && $cc $inc -DTUKLIB_SYMBOL_PREFIX=lzma_ -c "$top/common/$f.c" -o "$obj/liblzma/$f.o"
done
rm -f "$obj/liblzma.a"
ar rcs "$obj/liblzma.a" "$obj"/liblzma/*.o 2>/dev/null
$cc -I"$top/liblzma/api" "$here/xzenc.c" "$obj/liblzma.a" -lpthread -o "$out/xzenc/$r"
for f in "$top"/xz/*.c "$top"/common/tuklib_*.c; do
	# list.c of 4.999.9beta is unfinished; its own makefile leaves it out.
	[ -f "$f" ] || continue
	case $r/$(basename "$f") in 4.999*/list.c) continue ;; esac
	$cc $inc -DLOCALEDIR='"/nonexistent"' -c "$f" -o "$obj/xz/$(basename "$f" .c).o"
done
$cc "$obj"/xz/*.o "$obj/liblzma.a" -lpthread -o "$out/cli/$r/xz"
ln -sf xz "$out/cli/$r/lzma"
echo "$r ok"
