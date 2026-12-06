#!/bin/sh
# Remove o LMA Transmissor do usuário atual. A configuração (ativação) fica em ~/.config/lma-transmissor;
# para apagar também: ./desinstalar.sh --tudo
DEST="$HOME/.local/share/lma-transmissor"
[ -x "$DEST/lma-transmissor" ] && "$DEST/lma-transmissor" --encerrar || true
rm -f "$HOME/.local/share/applications/lma-transmissor.desktop" "$HOME/.config/autostart/lma-transmissor.desktop" \
      "$HOME/.local/share/icons/hicolor/256x256/apps/lma-transmissor.png"
rm -rf "$DEST"
[ "$1" = "--tudo" ] && rm -rf "${XDG_CONFIG_HOME:-$HOME/.config}/lma-transmissor"
echo "LMA Transmissor removido."
