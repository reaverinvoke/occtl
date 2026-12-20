#!/usr/bin/env bash
# make-gtk-prefix.sh — arma un prefijo local GTK3/WebKit2GTK (sin root),
# extrayendo los .deb de Debian trixie que necesita Wails v2 para compilar
# cmd/occtl-gui. Útil en sandboxes/servidores sin las deps del sistema.
#
# Uso: scripts/make-gtk-prefix.sh [/ruta/de/destino]   (default /tmp/gtklocal)
# Después: GTKLOCAL=/tmp/gtklocal scripts/build-gui.sh
set -euo pipefail

PREFIX="${1:-/tmp/gtklocal}"

# paquetes raíz: gtk3, webkit2gtk 4.1 (shim a 4.0 en build-gui.sh), soup3 y
# las libs de sistema que enlaza CGO_LDFLAGS (mount/selinux/pcre2/ffi/sysprof)
ROOTS="libgtk-3-dev libwebkit2gtk-4.1-dev libsoup-3.0-dev libglib2.0-dev \
  libmount-dev libselinux1-dev libpcre2-dev libffi-dev libsysprof-capture-4-dev"

mkdir -p "$PREFIX/debs"
cd "$PREFIX/debs"

# sin root: estado de apt propio (lists/cache) dentro del prefijo
APT_OPTS=(-o Debug::NoLocking=1)
if [ "$(id -u)" != "0" ]; then
  mkdir -p "$PREFIX/apt/lists" "$PREFIX/apt/cache/archives/partial"
  APT_OPTS+=(
    -o "Dir::State=$PREFIX/apt/state"
    -o "Dir::State::Lists=$PREFIX/apt/lists"
    -o "Dir::Cache=$PREFIX/apt/cache"
  )
fi

echo "[+] apt-get update"
apt-get "${APT_OPTS[@]}" update -qq

echo "[+] resolviendo dependencias recursivas de: $ROOTS"
pkgs=$(apt-cache "${APT_OPTS[@]}" depends --recurse --no-recommends --no-suggests \
  --no-conflicts --no-breaks --no-replaces --no-enhances \
  $ROOTS 2>/dev/null | grep '^[[:alnum:]]' | sort -u || true)

echo "[+] descargando $(echo "$pkgs" | wc -l) paquetes"
for p in $pkgs; do
  apt-get "${APT_OPTS[@]}" download "$p" >/dev/null 2>&1 || echo "    (sin .deb: $p)"
done

echo "[+] extrayendo en $PREFIX"
for d in ./*.deb; do
  [ -e "$d" ] || continue
  dpkg -x "$d" "$PREFIX/"
done

# los .pc traen prefix=/usr: reescribir al prefijo local para que pkg-config
# resuelva headers y libs dentro de $PREFIX
echo "[+] reescribiendo prefijos en los .pc"
find "$PREFIX/usr/lib/x86_64-linux-gnu/pkgconfig" "$PREFIX/usr/lib/pkgconfig" \
  "$PREFIX/usr/share/pkgconfig" -name '*.pc' 2>/dev/null |
while read -r pc; do
  sed -i "s|^prefix=/usr|prefix=$PREFIX/usr|; \
          s|^libdir=/usr|libdir=$PREFIX/usr|; \
          s|^includedir=/usr|includedir=$PREFIX/usr|" "$pc"
done

# libc6-dev mete libc.so/libm.so/libm.a como "linker scripts" ASCII; el linker
# real usa los .so.6/.a del sistema. Los borramos porque cgo valida todo
# *.so/*.a de los -L y rechaza los scripts (solo conserva ELF y !<arch>).
echo "[+] quitando linker scripts ASCII (libc.so, libm.so, libm.a, ...)"
for f in "$PREFIX"/usr/lib/x86_64-linux-gnu/*.so "$PREFIX"/usr/lib/x86_64-linux-gnu/*.a; do
  [ -e "$f" ] || continue
  head -c4 "$f" | grep -q 'ELF' || head -c8 "$f" | grep -q '!<arch>' || rm -f "$f"
done

# Sin el script libc.so del prefijo, -lc resolvería libc.a (estática: mete
# IFUNCs de strcasecmp al binario y el loader muere al cargar webkit).
# Symlinks a la libc dinámica del sistema:
ln -sf /lib/x86_64-linux-gnu/libc.so.6 "$PREFIX/usr/lib/x86_64-linux-gnu/libc.so"
ln -sf /lib/x86_64-linux-gnu/libm.so.6 "$PREFIX/usr/lib/x86_64-linux-gnu/libm.so"

echo "[+] prefijo listo: $PREFIX"
echo "    siguiente paso: GTKLOCAL=$PREFIX scripts/build-gui.sh"
