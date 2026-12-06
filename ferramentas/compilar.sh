#!/usr/bin/env bash
# Compila o LMA Transmissor para Windows (x64, programa de janela, com ficha, manifesto e ícone) e Linux (x64).
# Sem empacotador (UPX e afins fazem antivírus desconfiar). Saída em dist/.
# Precisa: Go (CGO) e zig (cc-windows / cc-linux), go-winres. No Mac da LMA: ~/.lma/ferramentas.
set -euo pipefail
cd "$(dirname "$0")/.."
VERSAO=$(sed -nE 's/^(var|const) Versao = "(.*)"$/\2/p' envio/envio.go)
[ -n "$VERSAO" ] || { echo "não achei a versão em envio/envio.go"; exit 1; }
IFS=. read -r V1 V2 V3 <<<"$VERSAO"
CCW=${CC_WINDOWS:-$HOME/.lma/ferramentas/build-transmissor/bin/cc-windows}
CCL=${CC_LINUX:-$HOME/.lma/ferramentas/build-transmissor/bin/cc-linux}
WINRES=${GO_WINRES:-go-winres}
mkdir -p dist winres
cat > winres/winres.json <<JSON
{
  "RT_GROUP_ICON": { "APP": { "0000": "../recursos/icone.ico" } },
  "RT_MANIFEST": { "#1": { "0409": {
    "identity": { "name": "LMADigital.Transmissor", "version": "$V1.$V2.$V3.0" },
    "description": "LMA Transmissor",
    "minimum-os": "win10",
    "execution-level": "as invoker",
    "dpi-awareness": "per monitor v2",
    "long-path-aware": true,
    "use-common-controls-v6": true
  } } },
  "RT_VERSION": { "#1": { "0000": {
    "fixed": { "file_version": "$V1.$V2.$V3.0", "product_version": "$V1.$V2.$V3.0" },
    "info": { "0416": {
      "CompanyName": "LMA Digital",
      "FileDescription": "LMA Transmissor - envia o áudio da rádio ao LMA Digital Streaming",
      "FileVersion": "$VERSAO",
      "InternalName": "lma-transmissor",
      "LegalCopyright": "© 2026 LMA Digital (lmadigital.com.br)",
      "OriginalFilename": "lma-transmissor.exe",
      "ProductName": "LMA Transmissor",
      "ProductVersion": "$VERSAO",
      "Comments": "Usa LAME (LGPL) e miniaudio. Licenças em LICENCAS.txt."
    } }
  } } }
}
JSON
"$WINRES" make --in winres/winres.json --arch amd64 --out rsrc
export CGO_ENABLED=1 GOARCH=amd64
GOOS=windows CC="$CCW" go build -trimpath -ldflags "-H windowsgui -extldflags=-Wl,--subsystem,windows" -o dist/lma-transmissor.exe .
GOOS=linux CC="$CCL" go build -trimpath -o dist/lma-transmissor-linux .
rm -f rsrc_windows_amd64.syso
# pacote Linux: binário + instalar/desinstalar + ícone + licenças
PL="dist/lma-transmissor-linux-$VERSAO"
rm -rf "$PL"; mkdir -p "$PL/licencas"
cp dist/lma-transmissor-linux "$PL/lma-transmissor"; cp instalador/linux/*.sh "$PL/"; cp recursos/icone-256.png "$PL/lma-transmissor.png"
cp licencas/*.txt "$PL/licencas/"
cp instalador/privacidade.txt "$PL/"; [ -f LICENSE ] && cp LICENSE "$PL/"
tar -C dist -czf "dist/lma-transmissor-linux-$VERSAO.tar.gz" "lma-transmissor-linux-$VERSAO"; rm -rf "$PL"
# instalador do Windows: só onde houver Inno Setup (no GitHub Actions, windows-latest)
if command -v iscc >/dev/null 2>&1; then iscc /Q "/DVersao=$VERSAO" "/DOrigem=..\dist" instalador/lma-transmissor.iss; fi
echo "LMA Transmissor $VERSAO"
ls -la dist/
