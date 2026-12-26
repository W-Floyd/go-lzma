#!/bin/bash
# Builds the black-box oracles of LZMA SDK releases, LZMA Utils, 7-Zip and p7zip.
#
#   build.sh DIR [RELEASE...]     (release as in the archive name: 465, 920, 1900, 2606, ...)
#
# DIR/src gets the archives and sources, DIR/bin/RELEASE/sdkenc the wrapper of each release.
# With CLI=1 also the real command-line programs, as far as they build here:
#   lzma      LzmaAlone of the SDK (4.30 on, not 9.04), LZMA Utils (utils4327)
#   lzmautil  the C program LzmaUtil (4.61 on)
#   7zr       7-Zip with 7z, xz and lzma (21.02 on)
#   7za       p7zip (releases p7zip920, p7zip1602: the 7-Zip releases 9.20 and 16.02)
# For the options of sdkenc see lzma/SPEC-SDK.md, "Oracle". Needs a C compiler and 7zz (or 7z) to unpack.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
dir=${1:?usage: build.sh DIR [RELEASE...]}; shift
mkdir -p "$dir/src/dl" "$dir/bin"; dir=$(cd "$dir" && pwd)
CC=${CC:-cc}
un7z=$(command -v 7zz || command -v 7z)
sf=https://downloads.sourceforge.net/project/sevenzip/LZMA%20SDK

list() { grep -v '^#' "$here/sources.txt"; }

fetch() { # release: download, check, unpack
  local rel=$1 line sum name path
  line=$(list | awk -v r="$rel" '$1==r')
  [ -n "$line" ] || { echo "unknown release $rel" >&2; return 1; }
  read -r _ sum path <<<"$line"; name=${path##*/}
  case $path in http*) ;; *) path=$sf/$path ;; esac
  [ -s "$dir/src/dl/$name" ] || curl -sfL --retry 3 -o "$dir/src/dl/$name" "$path"
  [ "$(shasum -a 256 <"$dir/src/dl/$name" | cut -d' ' -f1)" = "$sum" ] || { echo "$name: bad checksum" >&2; return 1; }
  [ -d "$dir/src/t/$rel" ] && return
  mkdir -p "$dir/src/t/$rel"
  case $name in
    *.7z) "$un7z" x -y -bd "-o$dir/src/t/$rel" "$dir/src/dl/$name" >/dev/null ;;
    *.tar.*) tar xf "$dir/src/dl/$name" -C "$dir/src/t/$rel" ;;
  esac
}

wrapper() { # release: build sdkenc from a flat copy of the C directory
  local rel=$1 w="$dir/src/w/$1" f
  local c=() flags=(-O2 -w -std=gnu11 "-DSDK=$1" -DCOMPRESS_MF_MT -DCOMPRESS_MT -D_REENTRANT -include string.h)
  mkdir -p "$w" "$dir/bin/$rel"
  for f in "$dir/src/t/$rel"/C/*.[ch]; do tr -d '\r' <"$f" >"$w/${f##*/}"; done
  if [ "$rel" -lt 2102 ]; then
    cp "$here/shim/Threads.h" "$w/"; : >"$w/Threads.c"
    cat "$w"/*Types.h | grep -q 'WRes;' || flags+=(-DSHIM_NEEDS_WRES)
  fi
  # The archive of 21.03 lacks this file; 21.04 has the same LzFindMt.c and ships it.
  if [ "$rel" = 2103 ]; then tr -d '\r' <"$dir/src/t/2104/C/LzFindOpt.c" >"$w/LzFindOpt.c"; fi
  for f in LzmaEnc LzFind LzFindMt LzFindOpt Lzma2Enc MtCoder MtDec Threads 7zStream CpuArch; do
    [ -f "$w/$f.c" ] && c+=("$w/$f.c")
  done
  "$CC" "${flags[@]}" "-I$w" -o "$dir/bin/$rel/sdkenc" "$here/sdkenc.c" "${c[@]}" -lpthread
}

wrapper_cpp() { # release < 4.58: the encoder is a C++ class; build in a CR-stripped copy of the tree
  local rel=$1 w="$dir/src/w/$1" f lz a
  local c=() flags=(-O2 -w -std=gnu++98 -fpermissive "-I$w/obj")
  mkdir -p "$w" "$dir/bin/$rel"
  (cd "$dir/src/t/$rel" && find . \( -name '*.cpp' -o -name '*.c' -o -name '*.h' \) -not -path '*/Java/*') | while read -r f; do
    mkdir -p "$w/$(dirname "$f")"; tr -d '\r' <"$dir/src/t/$rel/$f" >"$w/$f"
  done
  lz=$(cd "$(find "$w" -name LZMAEncoder.cpp -exec dirname {} \;)" && pwd); a=$lz/../../../Common
  grep -q kMatchFinderCycles "$lz/../../ICoder.h" && flags+=(-DHAVE_CYCLES)
  grep -q ReadPart "$lz/../../IStream.h" && flags+=(-DHAVE_READPART)
  [ "$rel" = utils4327 ] && flags+=(-DHAVE_CONFIG_H -DHAVE_CLOSE -DCOMPRESS_MF_BT -DCOMPRESS_MF_BT4 -DCOMPRESS_MF_HC)
  for f in "$lz/LZMAEncoder.cpp" "$lz/../RangeCoder/RangeCoderBit.cpp" "$lz/../LZ/LZInWindow.cpp" \
      "$lz/../../Common/OutBuffer.cpp" "$lz/../../Common/StreamUtils.cpp" "$a/Alloc.cpp" "$a/CRC.cpp" "$a/MyWindows.cpp" \
      "$lz/../../../../C/Alloc.c" "$lz/../../../../C/7zCrc.c" "$lz/../../../../C/Compress/Lz/MatchFinder.c"; do
    [ -f "$f" ] && c+=("$f")
  done
  mkdir -p "$w/obj"; f=()
  printf '#define HAVE_INTTYPES_H 1\n#define HAVE_STDINT_H 1\n' >"$w/obj/config.h" # LZMA Utils only
  local o x
  for x in "$here/sdkenc_cpp.cpp" "${c[@]}"; do
    o=$w/obj/$(basename "$x").o
    case $x in
      *.c) "$CC" -O2 -w -std=gnu99 -c "$x" -o "$o" ;;
      *) "${CXX:-c++}" "${flags[@]}" "-I$lz" "-I$a/.." -c "$x" -o "$o" ;;
    esac
    f+=("$o")
  done
  "${CXX:-c++}" -o "$dir/bin/$rel/sdkenc" "${f[@]}"
}

cli_tree() { # release: CR-stripped copy of the whole tree
  local f; mkdir -p "$2"
  (cd "$dir/src/t/$1" && find . -type f \( -name '*.cpp' -o -name '*.c' -o -name '*.h' -o -name '*.gcc' -o -name '*.mak' \) -not -path '*/Java/*' -not -path '*/CS/*') |
    while read -r f; do mkdir -p "$2/$(dirname "$f")"; tr -d '\r' <"$dir/src/t/$1/$f" >"$2/$f"; done
}

cli() { # release: programs with the release's own makefile.gcc
  local rel=$1 w="$dir/src/cli/$1" p out f
  cli_tree "$rel" "$w"
  for p in '*LZMA_Alone*:lzma' '*LzmaCon*:lzma' '*LzmaUtil*:lzmautil' '*Util/Lzma*:lzmautil' '*Alone7z*:7zr'; do
    out=${p##*:}; p=$(find "$w" -name makefile.gcc -path "${p%:*}" -exec dirname {} \; | head -1)
    [ -n "$p" ] || continue
    if [ "$rel" -ge 2102 ]; then
      # shim/sys: 22.00 and 22.01 want a header macOS does not have
      make -C "$p" -f makefile.gcc "CC=${CC} -I$here/shim" "CXX=${CXX:-c++} -I$here/shim" CFLAGS_WARN_WALL=-w CFLAGS_WARN=-w || continue
      f=$(find "$p/_o" -type f -perm +111 ! -name '*.o' | head -1)
    else
      make -C "$p" -f makefile.gcc "CXX=${CXX:-c++} -O2 -w -std=gnu++98 -fpermissive" "CXX_C=${CC} -O2 -w -std=gnu99" LDFLAGS= LIB2= || continue
      f=$(find "$p" -maxdepth 1 -type f -perm +111 -iname 'lzma*' | head -1)
    fi
    [ -z "$f" ] || cp "$f" "$dir/bin/$rel/$out"
  done
}

cli_utils() { # LZMA Utils; the old config.guess does not know arm64
  local w="$dir/src/cli/$1"; mkdir -p "$w" "$dir/bin/$1"; cp -R "$dir/src/t/$1/"*/ "$w/"
  [ -x "$w/configure" ] || w=$(dirname "$(find "$w" -maxdepth 2 -name configure | head -1)")
  (cd "$w" && ./configure --build=i386-apple-darwin --disable-shared CXXFLAGS='-O2 -w -std=gnu++98 -fpermissive' CFLAGS='-O2 -w -std=gnu89' && make -k) || true
  cp "$w/src/lzma/lzma" "$dir/bin/$1/lzma"
}

p7zip() { # 7za
  local w f
  mkdir -p "$dir/bin/$1"; w=$(dirname "$(find "$dir/src/t/$1" -maxdepth 2 -name makefile.macosx_llvm_64bits)")
  f="-O2 -DENV_MACOSX -D_FILE_OFFSET_BITS=64 -D_LARGEFILE_SOURCE -D_REENTRANT -DENV_UNIX -DBREAK_HANDLER -DUNICODE -D_UNICODE"
  cp "$w/makefile.macosx_llvm_64bits" "$w/makefile.machine"
  make -C "$w" 7za "CC=$CC -Wno-everything -std=gnu89 $f" "CXX=${CXX:-c++} -Wno-everything -std=gnu++98 $f"
  cp "$w/bin/7za" "$dir/bin/$1/7za"
}

one() {
  fetch "$1"
  case $1 in
    p7zip*) p7zip "$1"; return ;;
  esac
  [ -z "${CLI:-}" ] || case $1 in
    utils*) cli_utils "$1" ;;
    *) mkdir -p "$dir/bin/$1"; cli "$1" ;;
  esac
  case $1 in
    utils*) wrapper_cpp "$1" ;;
    *) if [ "$1" -ge 458 ]; then wrapper "$1"; else wrapper_cpp "$1"; fi ;;
  esac
}

if [ $# = 0 ]; then set -- $(list | awk -v c="${CLI:-}" 'c || $1 !~ /^p7zip/ {print $1}'); fi
for r in "$@"; do
  while [ "$(jobs -r | wc -l)" -ge "${JOBS:-4}" ]; do sleep 0.1; done
  if [ "$r" = 2103 ]; then fetch 2104; fi
  { one "$r" >"$dir/src/$r.log" 2>&1 && echo "ok $r" || echo "FAILED $r, see $dir/src/$r.log"; } &
done
wait
