#!/usr/bin/env bash
# build-release.sh — compila los binarios de occtl (CLI + plugin) para varias
# plataformas y arma los bundles que van como assets del release en GitHub.
#
# Uso:
#   GO=/ruta/a/go scripts/build-release.sh [dir-salida]
#
# Notas:
#   - CLI y plugin son Go puro: CGO_ENABLED=0, cross-compile trivial.
#   - La GUI (CGO + GTK) se construye aparte con scripts/build-gui.sh.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="${HERE%/*}"
OUT="${1:-$ROOT/dist/release}"
VER="$(grep -oP 'const version = "\K[0-9.]+' "$ROOT/cmd/occtl/main.go" | head -1)"

mkdir -p "$OUT"
rm -rf "$OUT"/*

build_one() {
  local os="$1" arch="$2" tmp
  tmp="$(mktemp -d)"
  local ext="" arc="tar.gz"
  [ "$os" = "windows" ] && { ext=".exe"; arc="zip"; }

  echo "[+] build occtl $os/$arch"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" "$GO" build -trimpath -ldflags "-s -w" \
    -o "$tmp/occtl$ext" ./cmd/occtl
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" "$GO" build -trimpath -ldflags "-s -w" \
    -o "$tmp/occtl-plugin$ext" ./cmd/occtl-plugin
  cp "$ROOT/README.md" "$ROOT/LICENSE" "$tmp/"

  local name="occtl_${VER}_${os}_${arch}.${arc}"
  ( cd "$tmp" && {
      if [ "$arc" = "zip" ]; then
        "${ZIP:-zip}" -q -r "$OUT/$name" occtl"$ext" occtl-plugin"$ext" README.md LICENSE
      else
        tar czf "$OUT/$name" occtl occtl-plugin README.md LICENSE
      fi
    } )
  rm -rf "$tmp"
  echo "    -> $name"
}

: "${GO:?exportá GO=/ruta/a/go}"
: "${ZIP:=zip}"

for plat in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  build_one "${plat%/*}" "${plat#*/}"
done

echo "[+] checksums"
( cd "$OUT" && sha256sum --tag *.tar.gz *.zip > ../checksums.txt 2>/dev/null || sha256sum *.tar.gz *.zip > checksums.txt )
mv "$OUT/../checksums.txt" "$OUT/checksums.txt" 2>/dev/null || true
echo "[+] listo en $OUT (occtl $VER)"
