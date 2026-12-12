// Pacote motor: liga entrada de áudio → codificador MP3 → envio, cuida do título e da contagem de ouvintes.
// Regra de ouro: nada para sozinho. Entrada que some é reaberta, conexão que cai é refeita, sem limite.
package motor

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lmadigital.com.br/transmissor/audio"
	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/envio"
	"lmadigital.com.br/transmissor/mp3"
	"lmadigital.com.br/transmissor/sistema"
	"lmadigital.com.br/transmissor/titulo"
)

// Estado é o que a tela mostra (e o que o modo de teste imprime).
type Estado struct {
	Versao        string        `json:"versao"`
	Ativada       bool          `json:"ativada"`
	Radio         string        `json:"radio"`
	Ouvinte       string        `json:"ouvinte"`
	Situacao      string        `json:"situacao"`
	SituacaoDesde int64         `json:"situacao_desde"`
	Erro          string        `json:"erro"`
	Entrada       audio.Entrada `json:"entrada"`
	EntradaNome   string        `json:"entrada_nome"`
	EntradaOk     bool          `json:"entrada_ok"`
	EntradaErro   string        `json:"entrada_erro"`
	TaxaAparelho  int           `json:"taxa_aparelho"`
	NivelL        float64       `json:"nivel_l"` // dBFS (-90 = nada)
	NivelR        float64       `json:"nivel_r"`
	SemSinalDesde int64         `json:"sem_sinal_desde"` // 0 = tem sinal
	Titulo        string        `json:"titulo"`
	TituloOk      bool          `json:"titulo_ok"`
	TituloErro    string        `json:"titulo_erro"`
	ArquivoTitulo string        `json:"arquivo_titulo"`
	Ouvintes      int           `json:"ouvintes"` // -1 = ainda não sabe
	Kbps          int           `json:"kbps"`
	Bytes         uint64        `json:"bytes"`
	Conexoes      uint64        `json:"conexoes"`
	Descartes     uint64        `json:"descartes"`
	TitulosOk     uint64        `json:"titulos_ok"`
	TitulosFalha  uint64        `json:"titulos_falha"`
	GanhoDB       float64       `json:"ganho_db"`           // ajuste de volume
	LimitadorDB   float64       `json:"limitador_db"`       // quanto o limitador baixa agora (0 = nada)
	Estourando    bool          `json:"entrada_estourando"` // a entrada chega cortada (baixar na mesa)
	// SenhaAutomatica: este PC tem a credencial da Central e pega sozinho a senha nova (ativado na 0.2.0+).
	SenhaAutomatica bool           `json:"senha_automatica"`
	Saude           *sistema.Saude `json:"saude,omitempty"` // quadro "Volta sozinho" (0.2.1)
	Renovacao       string         `json:"renovacao"`
}

type Motor struct {
	Registro        func(string)
	Tom             bool         // modo de teste: tom gerado no lugar da entrada (servidor/CI sem placa de som)
	EnderecoRenovar string       // padrão: ativacao.EnderecoRenovar()
	ClienteCentral  *http.Client // padrão: cliente com 20 s

	caminho string
	ctxA    *audio.Contexto
	env     *envio.Envio

	mu            sync.Mutex
	cfg           *config.Config
	entradaOk     bool
	entradaErro   string
	taxaAparelho  int
	titulo        string
	tituloOk      bool
	tituloErro    string // erro do envio do título ao servidor
	arquivoErro   string // erro da leitura do arquivo (some sozinho quando a leitura volta)
	semSinalDesde time.Time
	ouvintes      int

	nivelL, nivelR atomic.Uint64
	ganhoDB        atomic.Uint64 // float64: lido a cada bloco de áudio sem trava
	limitadorDB    atomic.Uint64 // float64
	estourando     atomic.Bool
	descartes      atomic.Uint64
	titulosOk      atomic.Uint64
	titulosFalha   atomic.Uint64
	trocarEntrada  chan struct{}
	reenviarTitulo chan struct{}
	acordarTitulo  chan struct{}
	trocarArquivo  chan struct{}
	recusouSenha   chan struct{}
	renovacao      atomic.Value // string: situação da renovação da senha ("" = nada a fazer)
}

func Novo(caminhoConfig string, cfg *config.Config, ctxA *audio.Contexto) *Motor {
	m := &Motor{caminho: caminhoConfig, cfg: cfg, ctxA: ctxA, env: envio.Novo(), ouvintes: -1,
		trocarEntrada: make(chan struct{}, 1), reenviarTitulo: make(chan struct{}, 1), trocarArquivo: make(chan struct{}, 1),
		acordarTitulo: make(chan struct{}, 1), recusouSenha: make(chan struct{}, 1)}
	m.renovacao.Store("")
	m.nivelL.Store(math.Float64bits(-90))
	m.nivelR.Store(math.Float64bits(-90))
	m.ganhoDB.Store(math.Float64bits(cfg.GanhoDB))
	m.env.Registro = m.log
	m.env.AoRecusarSenha = func() { avisar(m.recusouSenha) }
	m.env.AoConectar = func() { // conexão nova = título vazio no servidor: o laço do título manda o atual (uma vez)
		time.Sleep(titulosAposConectar + 100*time.Millisecond)
		avisar(m.acordarTitulo)
	}
	return m
}

func (m *Motor) log(s string) {
	if m.Registro != nil {
		m.Registro(s)
	}
}

func avisar(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// Config devolve uma cópia da configuração atual.
func (m *Motor) Config() config.Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return *m.cfg
}

// Aplicar troca a configuração (ativação, entrada, arquivo do título), grava no disco e avisa as partes.
func (m *Motor) Aplicar(mudar func(c *config.Config)) error {
	m.mu.Lock()
	antes := *m.cfg
	mudar(m.cfg)
	depois := *m.cfg
	err := m.cfg.Salvar(m.caminho)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.ganhoDB.Store(math.Float64bits(depois.GanhoDB))
	if antes.Entrada != depois.Entrada {
		avisar(m.trocarEntrada)
	}
	if antes.ArquivoTitulo != depois.ArquivoTitulo {
		avisar(m.trocarArquivo)
	}
	if antes.SenhaProtegida != depois.SenhaProtegida || antes.TokenProtegido != depois.TokenProtegido {
		m.renovacao.Store("") // senha ou ativação nova: o aviso da renovação some
	}
	if antes.Host != depois.Host || antes.SenhaProtegida != depois.SenhaProtegida || antes.Porta != depois.Porta {
		m.aplicarDestino()
	}
	return nil
}

func (m *Motor) aplicarDestino() {
	m.mu.Lock()
	ativada := m.cfg.Ativada()
	d, err := m.cfg.Destino()
	m.mu.Unlock()
	if !ativada {
		m.env.TrocarDestino(envio.Destino{})
		return
	}
	if err != nil {
		m.log("config: não abri a senha guardada: " + err.Error())
		m.env.TrocarDestino(envio.Destino{})
		return
	}
	m.env.TrocarDestino(d)
}

// ReenviarTitulo força o envio do título atual (botão na tela).
func (m *Motor) ReenviarTitulo() { avisar(m.reenviarTitulo) }

// Rodar liga tudo e só volta quando ctx acabar.
func (m *Motor) Rodar(ctx context.Context) {
	m.aplicarDestino()
	var wg sync.WaitGroup
	wg.Add(5)
	go func() { defer wg.Done(); m.env.Rodar(ctx) }()
	go func() { defer wg.Done(); m.laçoRenovacao(ctx) }()
	go func() { defer wg.Done(); m.laçoAudio(ctx) }()
	go func() { defer wg.Done(); m.laçoTitulo(ctx) }()
	go func() { defer wg.Done(); m.laçoOuvintes(ctx) }()
	wg.Wait()
}

// ---------- áudio ----------

type fonte interface {
	Taxa() int
	Saudavel(time.Duration) bool
	Fechar()
	blocos() <-chan []float32
}

type fonteAparelho struct{ *audio.Captura }

func (f fonteAparelho) blocos() <-chan []float32 { return f.Blocos }

func (m *Motor) abrirFonte(ctx context.Context) (fonte, error) {
	if m.Tom {
		return novoTom(ctx), nil
	}
	m.mu.Lock()
	e := m.cfg.Entrada
	m.mu.Unlock()
	c, err := m.ctxA.Abrir(e)
	if err != nil {
		return nil, err
	}
	return fonteAparelho{c}, nil
}

func (m *Motor) laçoAudio(ctx context.Context) {
	var cod *mp3.Codificador
	defer func() {
		if cod != nil {
			cod.Fechar()
		}
	}()
	for ctx.Err() == nil {
		f, err := m.abrirFonte(ctx)
		if err != nil {
			m.mu.Lock()
			m.entradaOk, m.entradaErro = false, "não consegui abrir a entrada de áudio: "+err.Error()
			m.mu.Unlock()
			m.log("áudio: " + err.Error())
			m.zerarNivel()
			select {
			case <-ctx.Done():
				return
			case <-m.trocarEntrada:
			case <-time.After(3 * time.Second):
			}
			continue
		}
		taxa := f.Taxa()
		m.mu.Lock()
		m.entradaOk, m.entradaErro, m.taxaAparelho = true, "", taxa
		m.mu.Unlock()
		m.log("áudio: entrada aberta a " + itoa(taxa) + " Hz")
		if cod == nil || cod.TaxaEntrada != taxa {
			if cod != nil {
				cod.Fechar()
			}
			cfg := m.Config()
			cod, err = mp3.Novo(taxa, cfg.Taxa, cfg.Kbps)
			if err != nil {
				m.log("mp3: " + err.Error())
				f.Fechar()
				time.Sleep(3 * time.Second)
				continue
			}
		}
		motivo := m.consumir(ctx, f, cod, novoVolume(taxa))
		f.Fechar()
		m.zerarNivel()
		if motivo != "" {
			m.mu.Lock()
			m.entradaOk, m.entradaErro = false, motivo
			m.mu.Unlock()
			m.log("áudio: " + motivo + "; reabrindo")
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

// consumir lê os blocos até a entrada falhar, ser trocada ou ctx acabar. Devolve o motivo da falha ("" = troca/fim).
func (m *Motor) consumir(ctx context.Context, f fonte, cod *mp3.Codificador, vol *volume) string {
	vigia := time.NewTicker(time.Second)
	defer vigia.Stop()
	for {
		select {
		case <-ctx.Done():
			return ""
		case <-m.trocarEntrada:
			return ""
		case <-vigia.C:
			if !f.Saudavel(4 * time.Second) {
				return "a entrada de áudio parou de mandar som"
			}
		case b := <-f.blocos():
			vol.processar(b, math.Float64frombits(m.ganhoDB.Load()))
			m.limitadorDB.Store(math.Float64bits(vol.reducaoDB()))
			m.estourando.Store(vol.entradaEstourou())
			m.medir(b) // mede o que vai ao ar (depois do volume)
			out, err := cod.Codificar(b)
			if err != nil {
				return "erro no codificador: " + err.Error()
			}
			m.env.Enviar(out)
		}
	}
}

func (m *Motor) medir(b []float32) {
	var pl, pr float32
	for i := 0; i+1 < len(b); i += 2 {
		if a := abs32(b[i]); a > pl {
			pl = a
		}
		if a := abs32(b[i+1]); a > pr {
			pr = a
		}
	}
	m.nivelL.Store(math.Float64bits(suavizar(math.Float64frombits(m.nivelL.Load()), dbfs(pl))))
	m.nivelR.Store(math.Float64bits(suavizar(math.Float64frombits(m.nivelR.Load()), dbfs(pr))))
	silencio := pl < 0.001 && pr < 0.001 // abaixo de -60 dBFS
	m.mu.Lock()
	if silencio && m.semSinalDesde.IsZero() {
		m.semSinalDesde = time.Now()
	} else if !silencio {
		m.semSinalDesde = time.Time{}
	}
	m.mu.Unlock()
}

func (m *Motor) zerarNivel() {
	m.nivelL.Store(math.Float64bits(-90))
	m.nivelR.Store(math.Float64bits(-90))
	m.limitadorDB.Store(math.Float64bits(0))
	m.estourando.Store(false)
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

func dbfs(p float32) float64 {
	if p <= 0.00003 {
		return -90
	}
	return math.Max(-90, 20*math.Log10(float64(p)))
}

// suavizar: sobe na hora, desce devagar (como um medidor de pico de mesa de som).
func suavizar(antes, agora float64) float64 {
	if agora >= antes {
		return agora
	}
	return math.Max(agora, antes-1.2)
}

// ---------- título ----------

// titulosAposConectar: espera depois de entrar no ar antes de mandar o título (a montagem já existe, é só folga).
const titulosAposConectar = time.Second

func (m *Motor) laçoTitulo(ctx context.Context) {
	var leitor titulo.Leitor
	leitor.Trocar(m.Config().ArquivoTitulo)
	enviado := ""             // último título aceito pelo servidor
	var conexaoEnviada uint64 // em qual conexão ele foi aceito (conexão nova começa sem título)
	proximaTentativa := time.Time{}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		forcar := false
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.reenviarTitulo: // pedido manual na janela
			forcar = true
		case <-m.acordarTitulo:
		case <-m.trocarArquivo:
			leitor.Trocar(m.Config().ArquivoTitulo)
			enviado = ""
		}
		atual := m.atualizarTitulo(&leitor)
		if atual == "" {
			continue
		}
		situacao, desde, _ := m.env.Situacao()
		if situacao != envio.NoAr || time.Since(desde) < titulosAposConectar {
			continue // fora do ar não manda; recém-conectado espera a montagem firmar
		}
		conexao := m.env.Conexoes()
		if atual == enviado && conexao == conexaoEnviada && !forcar {
			continue
		}
		if !forcar && time.Now().Before(proximaTentativa) {
			continue
		}
		m.mu.Lock()
		d, err := m.cfg.Destino()
		m.mu.Unlock()
		if err == nil {
			cctx, cancelar := context.WithTimeout(ctx, 15*time.Second)
			err = envio.AtualizarTitulo(cctx, d, atual)
			cancelar()
		}
		m.mu.Lock()
		if err != nil {
			m.tituloOk, m.tituloErro = false, "título não foi aceito: "+err.Error()
			m.titulosFalha.Add(1)
			proximaTentativa = time.Now().Add(10 * time.Second)
			m.log("título: " + err.Error())
		} else {
			m.tituloOk, m.tituloErro = true, ""
			m.titulosOk.Add(1)
			enviado, conexaoEnviada = atual, conexao
			proximaTentativa = time.Time{}
			m.log("título: enviado")
		}
		m.mu.Unlock()
	}
}

// ---------- ouvintes (página pública de status da rádio) ----------

func (m *Motor) laçoOuvintes(ctx context.Context) {
	cli := &http.Client{Timeout: 10 * time.Second}
	t := time.NewTimer(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		t.Reset(20 * time.Second)
		cfg := m.Config()
		base := strings.TrimSuffix(strings.TrimSuffix(cfg.Ouvinte, "/stream"), "/")
		if base == "" {
			continue
		}
		n := contarOuvintes(ctx, cli, base+"/status-json.xsl")
		m.mu.Lock()
		m.ouvintes = n
		m.mu.Unlock()
	}
}

// contarOuvintes soma ao vivo (/stream) e reserva (/reserva): na queda os ouvintes ficam na reserva.
func contarOuvintes(ctx context.Context, cli *http.Client, u string) int {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", "LMA-Transmissor/"+envio.Versao)
	resp, err := cli.Do(req)
	if err != nil {
		return -1
	}
	defer resp.Body.Close()
	var dados struct {
		Icestats struct {
			Source json.RawMessage `json:"source"`
		} `json:"icestats"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&dados); err != nil {
		return -1
	}
	type fonte struct {
		Listeners int    `json:"listeners"`
		Listenurl string `json:"listenurl"`
	}
	var lista []fonte
	if err := json.Unmarshal(dados.Icestats.Source, &lista); err != nil {
		var uma fonte
		if json.Unmarshal(dados.Icestats.Source, &uma) == nil {
			lista = []fonte{uma}
		}
	}
	total := 0
	for _, f := range lista {
		if strings.HasSuffix(f.Listenurl, "/stream") || strings.HasSuffix(f.Listenurl, "/reserva") {
			total += f.Listeners
		}
	}
	return total
}

// atualizarTitulo lê o arquivo de "tocando agora" e guarda o título e o erro de leitura para a tela.
func (m *Motor) atualizarTitulo(leitor *titulo.Leitor) string {
	atual, _ := leitor.Ler()
	m.mu.Lock()
	m.titulo = atual
	m.arquivoErro = leitor.Erro
	m.mu.Unlock()
	return atual
}

// ---------- estado ----------

func (m *Motor) Estado() Estado {
	s, desde, erro := m.env.Situacao()
	m.mu.Lock()
	defer m.mu.Unlock()
	e := Estado{
		Versao: envio.Versao, Ativada: m.cfg.Ativada(), Radio: m.cfg.Radio, Ouvinte: m.cfg.Ouvinte,
		Situacao: s, SituacaoDesde: desde.Unix(), Erro: erro,
		Entrada: m.cfg.Entrada, EntradaNome: m.cfg.Entrada.Rotulo(), EntradaOk: m.entradaOk, EntradaErro: m.entradaErro,
		TaxaAparelho: m.taxaAparelho,
		NivelL:       math.Float64frombits(m.nivelL.Load()), NivelR: math.Float64frombits(m.nivelR.Load()),
		Titulo: m.titulo, TituloOk: m.tituloOk, TituloErro: primeiro(m.arquivoErro, m.tituloErro), ArquivoTitulo: m.cfg.ArquivoTitulo,
		Ouvintes: m.ouvintes, Kbps: m.cfg.Kbps, Bytes: m.env.Bytes(), Conexoes: m.env.Conexoes(),
		Descartes: m.env.Descartados(), TitulosOk: m.titulosOk.Load(), TitulosFalha: m.titulosFalha.Load(),
		SenhaAutomatica: m.cfg.TokenProtegido != "", Renovacao: m.renovacao.Load().(string),
		GanhoDB: m.cfg.GanhoDB, LimitadorDB: math.Float64frombits(m.limitadorDB.Load()), Estourando: m.estourando.Load(),
	}
	if !m.semSinalDesde.IsZero() {
		e.SemSinalDesde = m.semSinalDesde.Unix()
	}
	e.Saude = saudeRecente()
	return e
}

func primeiro(textos ...string) string {
	for _, t := range textos {
		if t != "" {
			return t
		}
	}
	return ""
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// saudeRecente: o quadro "Volta sozinho" lê o registro do Windows; a janela pergunta a cada segundo, então guarda 30 s.
var saudeGuardada struct {
	sync.Mutex
	em time.Time
	s  sistema.Saude
}

func saudeRecente() *sistema.Saude {
	saudeGuardada.Lock()
	defer saudeGuardada.Unlock()
	if time.Since(saudeGuardada.em) > 30*time.Second {
		saudeGuardada.s, saudeGuardada.em = sistema.SaudeAgora(), time.Now()
	}
	s := saudeGuardada.s
	return &s
}
