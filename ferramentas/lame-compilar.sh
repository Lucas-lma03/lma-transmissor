#!/bin/bash
# Refaz as bibliotecas estáticas do LAME 3.100 (terceiros/lame-<sistema>/) a partir de terceiros/lame-3.100.tar.gz.
# Só é preciso se trocar a versão do LAME: as .a já estão no repositório (a compilação normal não roda isto).
# Precisa de zig (cc cruzado). Pasta de trabalho sem espaços (o configure do LAME não aceita espaço no caminho).
set -e
P="$(cd "$(dirname "$0")/../terceiros" && pwd)"
Z=${ZIG:-$HOME/.lma/ferramentas/zig/zig}
B=${TRABALHO:-$HOME/.lma/ferramentas/build-transmissor}
mkdir -p "$B/bin"
printf '#!/bin/sh\nexec %s cc -target x86_64-windows-gnu "$@"\n' "$Z" > "$B/bin/cc-windows"
printf '#!/bin/sh\nexec %s cc -target x86_64-linux-gnu.2.28 "$@"\n' "$Z" > "$B/bin/cc-linux"
chmod +x "$B/bin/cc-windows" "$B/bin/cc-linux"
[ -d "$B/lame-3.100" ] || tar -xzf "$P/lame-3.100.tar.gz" -C "$B"
compilar() { # $1 nome  $2 alvo do zig  $3 host do configure
  D="$B/b-$1"
  if [ ! -f "$D/config.h" ]; then
    rm -rf "$D"; cp -R "$B/lame-3.100" "$D"
    ( cd "$D" && CC="$B/bin/cc-$1" CFLAGS="-O2" ./configure --host=$3 --disable-shared --enable-static \
        --disable-frontend --disable-decoder --disable-gtktest > "$B/cfg-$1.txt" 2>&1 )
  fi
  cd "$D/libmp3lame"; rm -f ./*.o vector/*.o
  for f in bitstream encoder fft gain_analysis id3tag lame newmdct presets psymodel quantize quantize_pvt reservoir \
           set_get tables takehiro util vbrquantize VbrTag version mpglib_interface; do
    "$Z" cc -target "$2" -O2 -DHAVE_CONFIG_H -I.. -I../include -I. -I../mpglib -c $f.c -o $f.o 2>>"$B/cc-$1.txt"
  done
  "$Z" cc -target "$2" -O2 -msse -DHAVE_CONFIG_H -I.. -I../include -I. -I../mpglib -c vector/xmm_quantize_sub.c -o vector/xmm_quantize_sub.o 2>>"$B/cc-$1.txt"
  rm -f libmp3lame.a; "$Z" ar rcs libmp3lame.a ./*.o vector/*.o
  mkdir -p "$P/lame-$1/lib" "$P/lame-$1/include/lame"
  cp libmp3lame.a "$P/lame-$1/lib/"; cp ../include/lame.h "$P/lame-$1/include/lame/"
  echo "$1: $(wc -c < libmp3lame.a) bytes"
}
compilar windows x86_64-windows-gnu x86_64-w64-mingw32
compilar linux x86_64-linux-gnu.2.28 x86_64-pc-linux-gnu
