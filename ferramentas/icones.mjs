// Gera os ícones do LMA Transmissor a partir do símbolo oficial (SVG, sem redesenhar): quadrado navy com o
// símbolo no centro; na bandeja, ponto amarelo (conectando) ou vermelho (erro). Rodar com o Playwright da casa:
//   cp icones.mjs ~/.lma/ferramentas/playwright/ && cd ~/.lma/ferramentas/playwright && node icones.mjs <simbolo.svg> <pasta-saida>
import { chromium } from 'playwright';
import fs from 'fs';
import path from 'path';
const [svgArq, saida] = process.argv.slice(2);
const svg = fs.readFileSync(svgArq, 'utf8').replace('<svg ', '<svg style="width:100%;height:auto;display:block" ');
const b = await chromium.launch();
async function gerar(nome, tam, ponto) {
  const p = await b.newPage({ viewport: { width: tam, height: tam }, deviceScaleFactor: 1 });
  const raio = Math.round(tam * 0.22), larg = Math.round(tam * 0.84);
  const d = Math.round(tam * 0.42), borda = Math.max(1, Math.round(tam * 0.06));
  const pontoHtml = ponto ? `<div style="position:absolute;right:0;bottom:0;width:${d}px;height:${d}px;border-radius:50%;background:${ponto};box-shadow:0 0 0 ${borda}px #000"></div>` : '';
  await p.setContent(`<html><body style="margin:0;background:transparent"><div style="position:relative;width:${tam}px;height:${tam}px">
    <div style="position:absolute;inset:0;border-radius:${raio}px;background:#002434;display:grid;place-items:center"><div style="width:${larg}px">${svg}</div></div>${pontoHtml}</div></body></html>`);
  await p.screenshot({ path: path.join(saida, `${nome}-${tam}.png`), omitBackground: true });
  await p.close();
}
for (const t of [16, 20, 24, 32, 40, 48, 64, 256]) await gerar('icone', t, null);
for (const t of [16, 20, 24, 32, 64]) { await gerar('bandeja-alerta', t, '#FFFF01'); await gerar('bandeja-erro', t, '#FF5A5F'); }
await b.close();
