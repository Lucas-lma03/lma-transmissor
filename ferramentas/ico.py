"""Junta PNGs num .ico (PNG dentro do ICO, aceito desde o Windows Vista). Uso: ico.py saida.ico a.png b.png ..."""
import struct, sys
saida, pngs = sys.argv[1], sys.argv[2:]
dados = [open(p, 'rb').read() for p in pngs]
cab = struct.pack('<HHH', 0, 1, len(dados))
entradas, corpo, pos = b'', b'', 6 + 16 * len(dados)
for d in dados:
    w, h = struct.unpack('>II', d[16:24])
    entradas += struct.pack('<BBBBHHII', w % 256, h % 256, 0, 0, 1, 32, len(d), pos)
    corpo += d; pos += len(d)
open(saida, 'wb').write(cab + entradas + corpo)
