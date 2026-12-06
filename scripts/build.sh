#!/usr/bin/env bash
# Compila Arca para Windows (y arca-lic para Windows y Linux) desde Linux. No necesita CGO.
#
#   scripts/build.sh                                    # versión de desarrollo (llave de desarrollo)
#   ARCA_PUBKEY=<llave pública> scripts/build.sh 1.0.0  # versión para vender
#
# La llave pública debe ser la misma con la que se compila Atta (ATTA_PUBKEY): un solo código
# del cliente sirve en los dos.
set -euo pipefail
cd "$(dirname "$0")/.."

VERSION="${1:-0.1.0-dev}"
DIST=dist
LDFLAGS="-s -w -X main.version=${VERSION}"

if [[ "$VERSION" != *-dev ]]; then
  if [[ -z "${ARCA_PUBKEY:-}" ]]; then
    echo "ERROR: una versión de venta necesita ARCA_PUBKEY (arca-lic publica -llave <tu llave>)." >&2
    exit 1
  fi
  if grep -q "\"${ARCA_PUBKEY}\"" internal/license/license.go; then
    echo "ERROR: ARCA_PUBKEY es la llave de DESARROLLO. Usa la tuya." >&2
    exit 1
  fi
fi
if [[ -n "${ARCA_PUBKEY:-}" ]]; then
  LDFLAGS="$LDFLAGS -X github.com/miguelacaceresrios/arca/internal/license.PublicKeyB64=${ARCA_PUBKEY}"
fi

# Ícono y datos de versión del .exe (si hay windres; si no, sale sin ícono).
IFS=. read -r V1 V2 V3 <<<"${VERSION%%-*}"
if command -v x86_64-w64-mingw32-windres >/dev/null; then
  sed -e "s/@VERSION@/${VERSION}/g" -e "s/@V1@/${V1:-0}/g" -e "s/@V2@/${V2:-0}/g" -e "s/@V3@/${V3:-0}/g" \
    packaging/windows/arca.rc.in > packaging/windows/arca.rc
  (cd packaging/windows && x86_64-w64-mingw32-windres -i arca.rc -o ../../cmd/arca/rsrc_windows_amd64.syso)
  cp cmd/arca/rsrc_windows_amd64.syso cmd/arca-lic/rsrc_windows_amd64.syso
fi

rm -rf "$DIST" && mkdir -p "$DIST"
export CGO_ENABLED=0
echo "→ arca.exe ($VERSION)"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS -H windowsgui" -o "$DIST/arca.exe" ./cmd/arca
echo "→ arca-lic.exe"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$DIST/arca-lic.exe" ./cmd/arca-lic
echo "→ arca-lic (Linux)"
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$DIST/arca-lic" ./cmd/arca-lic
( cd "$DIST" && sha256sum arca.exe arca-lic.exe arca-lic > SHA256SUMS.txt )
echo "Listo: $DIST/"
