#!/bin/sh
# Instala o LMA Transmissor para o usuário atual (sem root): programa em ~/.local/share/lma-transmissor,
# atalho no menu e início automático junto com a sessão. Rodar de dentro da pasta extraída: ./instalar.sh
set -e
AQUI=$(cd "$(dirname "$0")" && pwd)
DEST="$HOME/.local/share/lma-transmissor"
mkdir -p "$DEST" "$HOME/.local/share/applications" "$HOME/.config/autostart" "$HOME/.local/share/icons/hicolor/256x256/apps"
[ -x "$DEST/lma-transmissor" ] && "$DEST/lma-transmissor" --encerrar || true
cp "$AQUI/lma-transmissor" "$DEST/lma-transmissor"; chmod 755 "$DEST/lma-transmissor"
cp -R "$AQUI/licencas" "$DEST/"
cp "$AQUI/lma-transmissor.png" "$HOME/.local/share/icons/hicolor/256x256/apps/lma-transmissor.png"
cat > "$HOME/.local/share/applications/lma-transmissor.desktop" <<D
[Desktop Entry]
Type=Application
Name=LMA Transmissor
Comment=Transmissor da rádio para o LMA Digital Streaming
Exec=$DEST/lma-transmissor
Icon=lma-transmissor
Terminal=false
Categories=AudioVideo;Audio;
D
cat > "$HOME/.config/autostart/lma-transmissor.desktop" <<D
[Desktop Entry]
Type=Application
Name=LMA Transmissor
Comment=Liga o transmissor junto com a sessão
Exec=$DEST/lma-transmissor --inicio
Icon=lma-transmissor
Terminal=false
X-GNOME-Autostart-enabled=true
D
echo "LMA Transmissor instalado em $DEST"
nohup "$DEST/lma-transmissor" >/dev/null 2>&1 &
echo "Abrindo… (o ícone fica perto do relógio; no GNOME, precisa da extensão AppIndicator para o ícone aparecer)"
