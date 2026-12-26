#!/bin/bash
# Builds the black-box oracles: every release of lzip, clzip, minilzip (lzlib) and plzip, and lzipenc.
#
#   build.sh DIR        JOBS=4 by default
#
# DIR/src gets archives, sources and logs; DIR/bin gets lzipenc, cli/REL/lzip, clzip/REL/clzip,
# minilzip/REL/minilzip and plzip/REL/plzip. Progress goes to stdout, one line per program.
set -eu
here=$(cd "$(dirname "$0")" && pwd)

if [ "${1:-}" = --one ]; then
  dir=$2 mode=$3 name=$4
  prog=${name%%-*} rel=${name#*-} t=$dir/src/t/$name log=$dir/src/log/$mode-$name
  fl="-O2 -w"
  put() { mkdir -p "$dir/bin/$1/$rel"; cp "$t/$2" "$dir/bin/$1/$rel/$2"; }
  step() {
    case $mode in
    fetch)
      read -r _ sum path < <(grep "^$name " "$here/sources.txt")
      a=$dir/src/dl/${path##*/}
      [ -s "$a" ] || { curl -sfL --retry 3 -o "$a.part" "https://download.savannah.gnu.org/releases/lzip/$path"; mv "$a.part" "$a"; }
      [ "$(shasum -a 256 <"$a" | cut -d' ' -f1)" = "$sum" ] || { echo "$name: bad checksum"; return 1; }
      ;;
    unpack)
      read -r _ _ path < <(grep "^$name " "$here/sources.txt")
      a=$dir/src/dl/${path##*/}
      rm -rf "$t" "$t.x"; mkdir -p "$t.x"
      case $a in
        *.lz) "$dir/bin/cli/1.26/lzip" -dc "$a" | tar xf - -C "$t.x" ;;
        *) tar xf "$a" -C "$t.x" ;;
      esac
      mv "$t.x/$name" "$t"; rmdir "$t.x"
      ;;
    build)
      cd "$t"
      case $prog in
      lzip)
        # Mixed integer types, which 64-bit compilers reject.
        case $rel in 0.[123]) sed -i.orig 's/longest_name = std::max(/longest_name = std::max<size_t>(/' lzip.h ;; esac
        sh ./configure; make CXXFLAGS="$fl" lzip; put cli lzip ;;
      clzip) # gnu89-inline: 1.0 relies on it
        sh ./configure; make CFLAGS="$fl -std=gnu99 -fgnu89-inline" clzip; put clzip clzip ;;
      lzlib)
        sh ./configure --enable-static --disable-shared
        make CFLAGS="$fl" CXXFLAGS="$fl" liblz.a
        make CFLAGS="$fl" CXXFLAGS="$fl" minilzip; put minilzip minilzip ;;
      plzip)
        l=$dir/src/t/lzlib-$(pair "$rel") x=()
        [ "$rel" = 0.1 ] && x=(-D_DARWIN_C_SOURCE -include pthread.h)
        "${CXX:-c++}" -O2 -w -std=gnu++98 "-DPROGVERSION=\"$rel\"" ${x[@]+"${x[@]}"} "-I$l" -o plzip ./*.cc "$l/liblz.a" -lpthread
        put plzip plzip ;;
      esac ;;
    esac
  }
  pair() { # lzlib release of about the same date
    case $1 in
      0.1) echo 0.7 ;; 0.[234]) echo 0.8 ;; 0.[56]) echo 0.9 ;; 0.7) echo 1.0 ;; 0.8) echo 1.2 ;; 0.9) echo 1.3 ;;
      1.[012]) echo "1.$((${1#1.} + 4))" ;; 1.3) echo 1.6 ;; 1.[45]) echo 1.7 ;; 1.13-rc1) echo 1.16-rc1 ;;
      *) echo "1.$((${1#1.} + 3))" ;;
    esac
  }
  # Not in an "if": that would switch set -e off within step.
  set +e; (set -e; step) >"$log" 2>&1; st=$?; set -e
  if [ $st = 0 ]; then echo "$(date +%T) $mode $name"; else echo "$(date +%T) $mode $name FAILED, see $log"; exit 1; fi
  exit
fi

dir=${1:?usage: build.sh DIR}
mkdir -p "$dir/src/dl" "$dir/src/t" "$dir/src/log" "$dir/bin"; dir=$(cd "$dir" && pwd)
names() { grep -v '^#' "$here/sources.txt" | cut -d' ' -f1 | grep "$@"; }
all() { xargs -P "${JOBS:-4}" -n 1 "$here/build.sh" --one "$dir" "$1"; }

"${CC:-cc}" -O2 -o "$dir/bin/lzipenc" "$here/lzipenc.c"
names . | all fetch
# The .tar.lz archives need an lzip.
for m in unpack build; do echo lzip-1.26 | all $m; done
names -vx lzip-1.26 | all unpack
names -vx -e lzip-1.26 -e 'plzip-.*' | all build
names '^plzip-' | all build
echo "$(date +%T) done"
