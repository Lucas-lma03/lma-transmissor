// LMA Transmissor: tela. Todo texto vindo do programa (títulos, nomes de arquivo) entra por textContent.
"use strict";

const $ = (id) => document.getElementById(id);
let ultimo = null;          // último estado recebido
let modoAtivar = false;     // tela de ativação aberta por pedido (já ativado)
let entradasCarregadas = false;
let encerrado = false;      // saiu pela janela: para de perguntar
let ultimaListaEntradas = 0;
let volumeMexido = 0;       // quando o volume foi mexido na janela (não sobrescrever enquanto mexe)
let tVolume = null;

async function api(caminho, corpo) {
  const opcoes = { credentials: "same-origin", cache: "no-store", headers: { "X-LMA": "1" } };
  if (corpo !== undefined) {
    opcoes.method = "POST";
    opcoes.headers["Content-Type"] = "application/json";
    opcoes.body = JSON.stringify(corpo);
  }
  const r = await fetch(caminho, opcoes);
  let dados = {};
  try { dados = await r.json(); } catch (_) { /* sem corpo */ }
  if (!r.ok) throw new Error(dados.erro || `erro ${r.status}`);
  return dados;
}

// ---------- situação ----------
const SITUACOES = {
  no_ar:          { rotulo: "No ar",           tom: "ok",     desc: (e) => `Transmitindo desde ${hora(e.situacao_desde)}.` },
  conectando:     { rotulo: "Conectando",      tom: "alerta", desc: () => "Ligando na LMA Digital Streaming." },
  sem_conexao:    { rotulo: "Sem conexão",     tom: "erro",   desc: () => "Sem internet ou servidor fora do ar. O transmissor tenta de novo sozinho; não precisa fazer nada." },
  senha_recusada: { rotulo: "Senha recusada",  tom: "erro",   desc: () => "A senha desta rádio foi trocada. Chame a LMA Digital para ativar de novo.", acao: true },
  ocupada:        { rotulo: "Rádio ocupada",   tom: "alerta", desc: () => "Outro transmissor (ou o BUTT) já está ligado nesta rádio. Desligue o outro: este entra no ar sozinho em seguida." },
  erro_servidor:  { rotulo: "Erro no servidor", tom: "erro",  desc: () => "O servidor da LMA recusou a conexão. O transmissor tenta de novo sozinho." },
  sem_audio:      { rotulo: "Sem som",         tom: "alerta", desc: () => "A entrada de áudio parou de mandar som. Assim que voltar, a rádio volta ao ar sozinha." },
  parado:         { rotulo: "Desligado",       tom: "neutro", desc: () => "" },
};

// Senha recusada com a senha automática ligada: o transmissor busca a senha nova na LMA sozinho (0.2.0).
function situacao(e) {
  if (e.situacao === "senha_recusada" && e.senha_automatica) {
    if (e.renovacao === "recusado") {
      return { rotulo: "Aparelho desativado", tom: "erro", acao: true,
        desc: () => "Este computador foi desativado na LMA Digital. Para voltar ao ar, ative com um código novo." };
    }
    return { rotulo: "Trocando a senha", tom: "alerta",
      desc: () => e.renovacao === "erro"
        ? "A senha desta rádio mudou. A LMA Digital não respondeu agora; o transmissor tenta de novo a cada minuto."
        : "A senha desta rádio mudou. O transmissor está buscando a senha nova na LMA Digital e volta ao ar sozinho." };
  }
  return SITUACOES[e.situacao] || SITUACOES.parado;
}

function duracao(seg) {
  if (seg < 60) return `${seg} s`;
  const min = Math.floor(seg / 60);
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60), m = min % 60;
  if (h < 48) return m ? `${h} h ${m} min` : `${h} h`;
  return `${Math.floor(h / 24)} dias`;
}

function db(v) {
  const n = Math.round(v * 10) / 10;
  if (n === 0) return "0 dB";
  return `${n > 0 ? "+" : "−"}${Math.abs(n).toFixed(1).replace(".", ",")} dB`;
}

function hora(unix) {
  if (!unix) return "—";
  const d = new Date(unix * 1000);
  const hoje = new Date();
  const h = d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
  if (d.toDateString() === hoje.toDateString()) return h;
  return `${d.toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit" })} às ${h}`;
}

function texto(id, t) { const el = $(id); if (el.textContent !== t) el.textContent = t; }

function tamanho(bytes) {
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  if (bytes < 1024 ** 3) return `${(bytes / 1024 / 1024).toFixed(1).replace(".", ",")} MB`;
  return `${(bytes / 1024 ** 3).toFixed(2).replace(".", ",")} GB`;
}

function medidor(barra, rotulo, nivel) {
  const minimo = -60;
  const v = Math.max(0, Math.min(1, (nivel - minimo) / -minimo));
  $(barra).style.transform = `scaleX(${v.toFixed(3)})`;
  $(barra).classList.toggle("alto", nivel > -3);
  texto(rotulo, nivel <= -89 ? "—" : `${Math.round(nivel)} dB`.replace("-0 dB", "0 dB").replace("-", "−"));
}

function mostrarVolume(v) {
  texto("volume-valor", db(v));
  $("volume").setAttribute("aria-valuetext", db(v));
}

function mostrar(e) {
  const ativando = !e.ativada || modoAtivar;
  $("carregando").hidden = true;
  $("tela-ativar").hidden = !ativando;
  $("tela-painel").hidden = ativando;
  $("voltar").hidden = !(e.ativada && modoAtivar);
  if (ativando) return;

  texto("radio", e.radio || "Rádio");
  document.title = `${e.radio || "Rádio"} · LMA Transmissor`;

  const s = situacao(e);
  $("status").dataset.tom = s.tom;
  texto("st-rotulo", s.rotulo);
  texto("st-desc", s.desc(e));
  const detalhe = e.situacao !== "no_ar" && e.erro ? `Detalhe: ${e.erro}` : "";
  texto("st-detalhe", detalhe);
  $("st-acao").hidden = !s.acao;
  const ha = e.situacao_desde && e.agora ? Math.max(0, e.agora - e.situacao_desde) : -1;
  texto("st-tempo", ha < 0 ? "" : `há ${duracao(ha)}`);

  texto("ouvintes", e.ouvintes < 0 ? "—" : String(e.ouvintes));
  $("qualidade").firstChild.textContent = String(e.kbps || 96);

  medidor("m-l", "m-l-db", e.nivel_l);
  medidor("m-r", "m-r-db", e.nivel_r);
  const semSinalHa = e.sem_sinal_desde ? e.agora - e.sem_sinal_desde : 0;
  let aviso = "";
  if (!e.entrada_ok) {
    aviso = "A entrada de áudio não abriu. Confira se a placa de som está ligada ou escolha outra entrada.";
  } else if (semSinalHa >= 5) {
    aviso = `Sem som chegando na entrada há ${semSinalHa >= 120 ? Math.floor(semSinalHa / 60) + " min" : semSinalHa + " s"}. Confira a mesa e o cabo.`;
    if (e.sistema === "windows" && e.entrada.tipo !== "loopback") {
      aviso += " Se o som está tocando, veja em Configurações › Privacidade e segurança › Microfone se o acesso de aplicativos da área de trabalho está ligado.";
    }
  }
  else if (e.entrada_estourando) {
    aviso = "O som está chegando estourado (cortado) na entrada. Baixe o volume na mesa ou no programa da rádio: o limitador não conserta som já distorcido.";
  }
  texto("m-aviso", aviso);
  $("m-aviso").hidden = !aviso;

  const ganho = Number(e.ganho_db || 0);
  if (Date.now() - volumeMexido > 2000 && document.activeElement !== $("volume")) {
    if (Number($("volume").value) !== ganho) $("volume").value = String(ganho);
    mostrarVolume(ganho);
  }
  const lim = Number(e.limitador_db || 0);
  texto("v-nota", lim < -6
    ? `O limitador está segurando ${db(lim).replace("−", "")} agora. Se for o tempo todo, baixe o volume aqui.`
    : "Ajusta o volume que sai para os ouvintes. O limitador segura os picos.");
  texto("entrada-erro", e.entrada_erro || "");

  texto("t-titulo", e.titulo || "Sem título");
  let tsit = "";
  if (!e.arquivo_titulo) tsit = "Nenhum arquivo escolhido: a rádio vai sem o nome da música.";
  else if (e.titulo_erro) tsit = e.titulo_erro;
  else if (e.titulo && e.titulo_ok) tsit = "Enviado aos ouvintes.";
  else if (e.titulo) tsit = "Aguardando a rádio entrar no ar para enviar.";
  texto("t-situacao", tsit);
  texto("t-arquivo", e.arquivo_titulo || "nenhum");
  $("t-tirar").hidden = !e.arquivo_titulo;
  $("t-reenviar").hidden = !e.arquivo_titulo;

  texto("d-envio", e.endereco_envio ? `${e.endereco_envio} · 443 · SSL` : "—");
  texto("d-formato", `MP3 ${e.kbps} kbps · ${((e.taxa_envio || 44100) / 1000).toString().replace(".", ",")} kHz · estéreo`);
  texto("d-placa", e.taxa_aparelho ? `${e.entrada_nome} · ${e.taxa_aparelho} Hz` : e.entrada_nome);
  texto("d-volume", db(ganho));
  texto("d-senha", e.senha_automatica ? "ligada: senha nova chega sozinha da LMA" : "desligada (ative com um código novo para ligar)");
  const sd = e.saude || {};
  texto("d-inicio", e.saude ? (sd.inicio_com_windows ? "sim" : "não: o atalho de inicialização foi desligado") : "—");
  texto("d-login", e.saude ? (sd.login_automatico ? "sim" : "não: depois de faltar energia, alguém precisa entrar no Windows") : "—");
  texto("d-ligado", e.saude && sd.windows_ligado_ha_s > 0 ? duracao(sd.windows_ligado_ha_s) : "—");
  texto("d-bytes", tamanho(e.bytes || 0));
  texto("d-conexoes", String(e.conexoes || 0));
  texto("d-titulos", `${e.titulos_ok} ok${e.titulos_falha ? ` · ${e.titulos_falha} com falha` : ""}`);
  texto("d-ativado", e.ativado_em ? new Date(e.ativado_em).toLocaleString("pt-BR") : "—");
  texto("d-versao", e.versao);

  if (!entradasCarregadas || Date.now() - ultimaListaEntradas > 15000) carregarEntradas();
}

async function laco() {
  if (encerrado) return;
  try {
    const e = await api("/api/estado");
    ultimo = e;
    $("sem-motor").hidden = true;
    mostrar(e);
  } catch (_) {
    if (encerrado) return;
    $("sem-motor").hidden = false;
  }
  setTimeout(laco, document.hidden ? 1500 : 250);
}

// ---------- entrada de áudio ----------
async function carregarEntradas() {
  entradasCarregadas = true;
  ultimaListaEntradas = Date.now();
  try {
    const d = await api("/api/entradas");
    const sel = $("entrada");
    if (document.activeElement === sel) return;
    sel.replaceChildren();
    const padrao = new Option("Entrada padrão do sistema", "");
    sel.add(padrao);
    for (const x of d.entradas) {
      const o = new Option(x.rotulo + (x.padrao ? " (padrão)" : ""), x.id);
      o.dataset.tipo = x.tipo;
      sel.add(o);
    }
    const atual = [...sel.options].find((o) => o.value === d.atual.id && (o.dataset.tipo || "") === (d.atual.tipo || ""));
    sel.value = atual ? atual.value : "";
    if (atual) atual.selected = true;
  } catch (err) {
    texto("entrada-erro", err.message);
  }
}

$("entrada").addEventListener("change", async (ev) => {
  const o = ev.target.selectedOptions[0];
  texto("entrada-erro", "");
  try {
    await api("/api/entrada", { id: o.value, tipo: o.dataset.tipo || "" });
  } catch (err) {
    texto("entrada-erro", err.message);
  }
});

// ---------- volume ----------
function enviarVolume(v) {
  volumeMexido = Date.now();
  mostrarVolume(v);
  clearTimeout(tVolume);
  tVolume = setTimeout(() => {
    api("/api/volume", { ganho_db: v }).catch((err) => texto("entrada-erro", err.message));
  }, 120);
}
$("volume").addEventListener("input", (ev) => enviarVolume(Number(ev.target.value)));
$("volume-zero").addEventListener("click", () => { $("volume").value = "0"; enviarVolume(0); });

// ---------- título ----------
$("t-reenviar").addEventListener("click", () => api("/api/titulo/reenviar", {}).catch(() => {}));
$("t-tirar").addEventListener("click", () => api("/api/titulo", { arquivo: "" }).catch(() => {}));
$("t-escolher").addEventListener("click", () => { $("d-arquivo").showModal(); abrirPasta(""); });
$("a-ir").addEventListener("submit", (ev) => { ev.preventDefault(); abrirPasta($("a-caminho").value.trim()); });

let pedidoPasta = 0; // pasta da rede pode demorar: só vale a resposta do último pedido
async function abrirPasta(caminho) {
  const meu = ++pedidoPasta;
  texto("a-erro", "");
  texto("a-situacao", "Abrindo…");
  $("a-abrir").disabled = true;
  try {
    const d = await api("/api/pastas?caminho=" + encodeURIComponent(caminho));
    if (meu !== pedidoPasta) return;
    $("a-caminho").value = d.caminho;
    $("a-subir").disabled = !d.pai;
    $("a-subir").onclick = () => d.pai && abrirPasta(d.pai);
    const raizes = $("a-raizes");
    raizes.replaceChildren(...d.raizes.map((r) => {
      const b = document.createElement("button");
      b.type = "button"; b.textContent = r.nome; b.onclick = () => abrirPasta(r.caminho);
      return b;
    }));
    const lista = $("a-itens");
    lista.replaceChildren(...d.itens.map((it) => {
      const li = document.createElement("li");
      const b = document.createElement("button");
      b.type = "button";
      b.textContent = it.nome;
      b.className = it.pasta ? "pasta" : (/\.(txt|log|xml|json|nfo)$/i.test(it.nome) ? "texto" : "outro");
      b.onclick = () => (it.pasta ? abrirPasta(it.caminho) : escolherArquivo(it.caminho));
      li.append(b);
      return li;
    }));
    if (!d.itens.length) {
      const li = document.createElement("li");
      li.className = "miudo"; li.textContent = "Pasta vazia.";
      lista.append(li);
    }
  } catch (err) {
    if (meu === pedidoPasta) texto("a-erro", err.message);
  } finally {
    if (meu === pedidoPasta) { texto("a-situacao", ""); $("a-abrir").disabled = false; }
  }
}

async function escolherArquivo(caminho) {
  try {
    await api("/api/titulo", { arquivo: caminho });
    $("d-arquivo").close();
  } catch (err) {
    texto("a-erro", err.message);
  }
}

// ---------- ativação ----------
async function enviarForm(form, botao, erroId, caminho, corpo) {
  texto(erroId, "");
  botao.disabled = true;
  const original = botao.textContent;
  botao.textContent = "Conferindo…";
  try {
    await api(caminho, corpo);
    modoAtivar = false;
    form.reset();
    entradasCarregadas = false;
  } catch (err) {
    texto(erroId, err.message);
  } finally {
    botao.disabled = false;
    botao.textContent = original;
  }
}

$("f-ativar").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const codigo = $("codigo").value.trim();
  if (!codigo) { texto("ativar-erro", "Digite o código."); $("codigo").focus(); return; }
  enviarForm(ev.target, ev.submitter || ev.target.querySelector("button"), "ativar-erro", "/api/ativar", { codigo });
});

$("m-slug").addEventListener("input", (ev) => {
  const s = ev.target.value.trim().toLowerCase();
  texto("m-host", s ? `${s}.streaming.lmadigital.com.br` : "…streaming.lmadigital.com.br");
});
$("f-manual").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const radio = $("m-radio").value.trim(), slug = $("m-slug").value.trim(), senha = $("m-senha").value;
  if (!radio || !slug || !senha) { texto("manual-erro", "Preencha os três campos."); return; }
  enviarForm(ev.target, ev.submitter || ev.target.querySelector("button"), "manual-erro", "/api/manual", { radio, slug, senha });
});

function abrirAtivacao() {
  modoAtivar = true;
  if (ultimo) mostrar(ultimo);
  $("codigo").focus();
}
$("st-acao").addEventListener("click", abrirAtivacao);
$("reativar").addEventListener("click", abrirAtivacao);
$("voltar").addEventListener("click", () => { modoAtivar = false; if (ultimo) mostrar(ultimo); });

// ---------- registros e saída ----------
$("registros").addEventListener("click", () => api("/api/registros", {}).catch((err) => alert(err.message)));
$("sair").addEventListener("click", () => $("d-sair").showModal());
$("sair-sim").addEventListener("click", async () => {
  encerrado = true;
  try { await api("/api/sair", {}); } catch (_) { /* já saiu */ }
  document.body.replaceChildren(Object.assign(document.createElement("p"), { className: "assinatura", textContent: "Transmissor encerrado. Pode fechar esta janela." }));
  setTimeout(() => window.close(), 800);
});
document.querySelectorAll("[data-fechar]").forEach((b) => b.addEventListener("click", () => b.closest("dialog").close()));

laco();
