#!/usr/bin/env bash
# build-gui.sh — construye la GUI de Wails v2 de occtl en un entorno SIN
# gtk3/webkit2gtk instalado (como este sandbox), usando un prefijo local
# de .deb extraídos con dpkg -x (sin root).
#
# El build normal (con las deps del sistema) es simplemente:
#   go build -tags desktop,production -o occtl-gui ./cmd/occtl-gui
# (o `wails build`). Este script automatiza el prefijo local.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="${HERE%/*}"
PREFIX="${GTKLOCAL:-/tmp/gtklocal}"   # prefijo con usr/... extraído de los .deb
OUT="${1:-$ROOT/occtl-gui}"

[ -d "$PREFIX/usr/lib/x86_64-linux-gnu/pkgconfig" ] || {
  echo "Falta $PREFIX (ver cmds.gtklocal para crearlo) o pasa GTKLOCAL=<dir>"
  exit 1
}

# shim de pkg-config: wails pide webkit2gtk-4.0; en Debian 13 hay 4.1
mkdir -p "$PREFIX/pcshim"
for m in webkit2gtk-4.0 javascriptcoregtk-4.0; do
  src=${m//-4.0/-4.1}
  [ -f "$PREFIX/usr/lib/x86_64-linux-gnu/pkgconfig/$src.pc" ] &&
    sed 's/4\.1/4.0/g' "$PREFIX/usr/lib/x86_64-linux-gnu/pkgconfig/$src.pc" \
      > "$PREFIX/pcshim/$m.pc"
done
# symlink de libs 4.1 -> 4.0 para el linker
cd "$PREFIX/usr/lib/x86_64-linux-gnu"
for m in webkit2gtk-4.0 javascriptcoregtk-4.0; do
  src=${m//-4.0/-4.1}
  [ -f "lib$src.so" ] && ln -sf "lib$src.so" "lib$m.so"
done
cd - >/dev/null

export PKG_CONFIG_PATH="$PREFIX/usr/lib/x86_64-linux-gnu/pkgconfig:$PREFIX/pcshim"
export CGO_CFLAGS="-I$PREFIX/usr/include -I$PREFIX/usr/include/glib-2.0 \
 -I$PREFIX/usr/lib/x86_64-linux-gnu/glib-2.0/include -I$PREFIX/usr/include/gtk-3.0 \
 -I$PREFIX/usr/include/atk-1.0 -I$PREFIX/usr/include/webkitgtk-4.1 \
 -I$PREFIX/usr/include/libsoup-3.0 -I$PREFIX/usr/include/pango-1.0 \
 -I$PREFIX/usr/include/cairo -I$PREFIX/usr/include/harfbuzz \
 -I$PREFIX/usr/include/gdk-pixbuf-2.0 -I$PREFIX/usr/include/pixman-1 \
 -I$PREFIX/usr/include/freetype2 -I$PREFIX/usr/include/cloudproviders"
# NO_RPATH=1: para binarios de release (el usuario resuelve GTK desde el
# sistema). -rpath-link SIEMPRE queda: es solo build-time (ld lo usa para
# resolver las deps transitivas de webkit, ej. libsecret) y no se incrusta.
# El -rpath sí se incrusta en el binario, por eso es el que se saca.
RPATHLINK="-Wl,-rpath-link,$PREFIX/usr/lib/x86_64-linux-gnu"
RPATH="-Wl,-rpath,$PREFIX/usr/lib/x86_64-linux-gnu"
[ "${NO_RPATH:-0}" = "1" ] && RPATH=""
export CGO_LDFLAGS="-L$PREFIX/usr/lib/x86_64-linux-gnu $RPATHLINK $RPATH \
 -lmount -lselinux -lpcre2-8 -lffi -lsysprof-capture-4"

cd "$ROOT"
# -linkmode external: el linker interno de Go enlaza trozos de libc.a estáticos
# (ej. strcasecmp) y al cargar webkit (que arrastra libresolv con IFUNC) el
# loader muere con "unsatisfiable circular dependency". Con enlazado externo
# (gcc + libc dinámica) el binario carga bien.
go build -tags desktop,production -ldflags "-linkmode external" -o "$OUT" ./cmd/occtl-gui
echo "[+] binario: $OUT"
echo "    en runtime: LD_LIBRARY_PATH=$PREFIX/usr/lib/x86_64-linux-gnu $OUT"
