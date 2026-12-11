// Pacote envio: leva o MP3 ao LMA Digital Streaming e troca o título.
//
// Como o servidor espera (conferido em 06/12/2026, LEIAME do streaming-lma):
//   - endereço <rádio>.streaming.lmadigital.com.br, porta 443, TLS (a borda roteia pelo nome, SNI, até o Icecast 2.5.0);
//   - a borda só fala TLS 1.2 e ALPN http/1.1 no envio;
//   - PUT /stream sem tamanho, com "Expect: 100-continue" (igual ao BUTT 1.47), usuário "source";
//   - título por GET /admin/metadata?mode=updinfo..., e aqui a resposta é SEMPRE lida antes de fechar
//     (o BUTT fecha sem ler e por isso precisou do TLS 1.2 na borda).
package envio

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed raizes.pem
var raizesPEM []byte

// Versao entra no User-Agent (o painel mostra qual versão cada rádio usa).
var Versao = "0.2.0"

// Destino é para onde vai o áudio de uma rádio.
type Destino struct {
	Host      string // outra.streaming.lmadigital.com.br
	Porta     int    // 443
	Montagem  string // /stream
	Usuario   string // source
	Senha     string
	NomeRadio string
	Kbps      int
	Taxa      int
}

func (d Destino) valido() bool {
	return d.Host != "" && d.Porta > 0 && d.Senha != "" && d.Montagem != ""
}

// Situação da conexão (o texto para o cliente fica na tela).
const (
	Parado        = "parado"
	Conectando    = "conectando"
	NoAr          = "no_ar"
	SemConexao    = "sem_conexao"    // internet fora, DNS fora ou servidor inalcançável
	SenhaRecusada = "senha_recusada" // 401
	Ocupada       = "ocupada"        // 403: outra transmissão (ex.: o BUTT) já está ligada nesta rádio
	ErroServidor  = "erro_servidor"
	SemAudio      = "sem_audio" // a entrada não está mandando som: não conecta (os ouvintes ficam na reserva)
)

// Envio mantém a conexão de áudio. Sem conexão, o áudio novo é descartado (no ao vivo não se acumula atraso).
type Envio struct {
	mu             sync.Mutex
	dest           Destino
	trocou         chan struct{}
	fila           chan []byte
	situacao       atomic.Value // string
	desde          atomic.Int64
	ultimoErro     atomic.Value // string
	bytes          atomic.Uint64
	conexoes       atomic.Uint64
	descartados    atomic.Uint64
	ultimaOferta   atomic.Int64 // última vez que chegou áudio para enviar (conectado ou não)
	AoConectar     func()       // chamado a cada conexão nova (para reenviar o título)
	AoRecusarSenha func()       // chamado quando o servidor recusa a senha (401)
	Registro       func(string)
}

func Novo() *Envio {
	e := &Envio{trocou: make(chan struct{}, 1), fila: make(chan []byte, 600)}
	e.situacao.Store(Parado)
	e.ultimoErro.Store("")
	e.desde.Store(time.Now().UnixNano())
	return e
}

func (e *Envio) registrar(f string, a ...any) {
	if e.Registro != nil {
		e.Registro(fmt.Sprintf(f, a...))
	}
}

// TrocarDestino muda a rádio/senha; a conexão atual cai e reconecta no novo destino.
func (e *Envio) TrocarDestino(d Destino) {
	e.mu.Lock()
	e.dest = d
	e.mu.Unlock()
	select {
	case e.trocou <- struct{}{}:
	default:
	}
}

func (e *Envio) destino() Destino {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dest
}

// Enviar entrega bytes MP3 (copiados). Nunca bloqueia.
func (e *Envio) Enviar(b []byte) {
	if len(b) == 0 {
		return
	}
	e.ultimaOferta.Store(time.Now().UnixNano())
	if e.situacao.Load() != NoAr {
		return
	}
	c := append([]byte(nil), b...)
	select {
	case e.fila <- c:
	default:
		// fila cheia (rede lenta): joga fora o mais antigo para não acumular atraso
		select {
		case <-e.fila:
			e.descartados.Add(1)
		default:
		}
		select {
		case e.fila <- c:
		default:
		}
	}
}

// Situacao devolve a situação atual, desde quando e o último erro.
func (e *Envio) Situacao() (string, time.Time, string) {
	return e.situacao.Load().(string), time.Unix(0, e.desde.Load()), e.ultimoErro.Load().(string)
}

func (e *Envio) Bytes() uint64       { return e.bytes.Load() }
func (e *Envio) Conexoes() uint64    { return e.conexoes.Load() }
func (e *Envio) Descartados() uint64 { return e.descartados.Load() }

func (e *Envio) mudar(s, erro string) {
	if e.situacao.Load() != s {
		e.situacao.Store(s)
		e.desde.Store(time.Now().UnixNano())
	}
	e.ultimoErro.Store(erro)
}

// Rodar mantém a conexão até ctx acabar: reconecta sempre, sem limite de tentativas.
func (e *Envio) Rodar(ctx context.Context) {
	tentativa := 0
	var ocupadaDesde time.Time // primeira recusa 409/403 seguida (zera quando conecta ou muda o erro)
	for ctx.Err() == nil {
		d := e.destino()
		if !d.valido() {
			e.mudar(Parado, "")
			select {
			case <-ctx.Done():
				return
			case <-e.trocou:
			}
			continue
		}
		if time.Since(time.Unix(0, e.ultimaOferta.Load())) > 3*time.Second {
			// sem áudio chegando: conectar só faria os ouvintes saírem da reserva para um ar mudo
			e.mudar(SemAudio, "")
			select {
			case <-ctx.Done():
				return
			case <-e.trocou:
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		if e.situacao.Load() != Ocupada { // não pisca "Conectando" entre uma tentativa e outra
			e.mudar(Conectando, "")
		}
		espera, err := e.umaConexao(ctx, d)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			e.registrar("envio: %v", err)
		}
		if errors.Is(err, errOcupada) {
			if ocupadaDesde.IsZero() {
				ocupadaDesde = time.Now()
			}
			var mostrar bool
			espera, mostrar = esperaOcupada(time.Since(ocupadaDesde))
			if mostrar {
				e.mudar(Ocupada, "outra transmissão já está ligada nesta rádio")
			} else {
				e.mudar(Conectando, "")
			}
		} else if espera == 0 { // caiu depois de estar no ar: volta logo
			tentativa = 0
			espera = time.Second
			ocupadaDesde = time.Time{}
		} else {
			ocupadaDesde = time.Time{}
			tentativa++
			if espera < 0 { // falha de rede: 1, 2, 3, 5, 5, 5... segundos
				espera = []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 5 * time.Second}[min(tentativa-1, 3)]
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-e.trocou:
			tentativa = 0
		case <-time.After(espera):
		}
	}
	e.mudar(Parado, "")
}

// ConfigTLS: TLS 1.2+ (a borda escolhe 1.2), ALPN http/1.1, nome conferido; aceita as raízes do sistema e,
// se o PC estiver com a lista de raízes desatualizada, as raízes do Let's Encrypt embutidas (ISRG X1 e X2).
func ConfigTLS(host string) *tls.Config {
	return &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		NextProtos:         []string{"http/1.1"},
		InsecureSkipVerify: true, // a verificação completa é feita em VerifyConnection, logo abaixo
		VerifyConnection:   verificarCertificado(host),
	}
}

// configTLS: os testes trocam por um certificado de teste.
var configTLS = ConfigTLS

var (
	raizesUma sync.Once
	raizes    *x509.CertPool
)

func verificarCertificado(host string) func(tls.ConnectionState) error {
	return func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("o servidor não mandou certificado")
		}
		inter := x509.NewCertPool()
		for _, c := range cs.PeerCertificates[1:] {
			inter.AddCert(c)
		}
		op := x509.VerifyOptions{DNSName: host, Intermediates: inter}
		_, errSistema := cs.PeerCertificates[0].Verify(op)
		if errSistema == nil {
			return nil
		}
		raizesUma.Do(func() {
			raizes = x509.NewCertPool()
			raizes.AppendCertsFromPEM(raizesPEM)
		})
		op.Roots = raizes
		if _, err := cs.PeerCertificates[0].Verify(op); err != nil {
			return fmt.Errorf("certificado do servidor recusado: %v", errSistema)
		}
		return nil
	}
}

func basic(d Destino) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(d.Usuario+":"+d.Senha))
}

func hostPorta(d Destino) string { return net.JoinHostPort(d.Host, strconv.Itoa(d.Porta)) }

// errOcupada: o servidor ainda tem uma transmissão nesta rádio (409 no Icecast 2.5, 403 nos antigos).
var errOcupada = errors.New("rádio ocupada no servidor")

// esperaOcupada: depois de uma queda, o servidor só solta a conexão velha quando passa o prazo dele (10 s sem
// áudio). Nos primeiros 30 s tenta de novo a cada 1 s, sem alarmar ninguém (a janela mostra "Conectando"):
// entra no ar no primeiro segundo livre. Passou disso, é outra transmissão de verdade (ex.: um BUTT esquecido
// ligado): mostra "Rádio ocupada" e tenta a cada 5 s.
func esperaOcupada(passou time.Duration) (espera time.Duration, mostrar bool) {
	if passou < 30*time.Second {
		return time.Second, false
	}
	return 5 * time.Second, true
}

// umaConexao conecta, transmite até cair e devolve quanto esperar antes da próxima tentativa:
// 0 = estava no ar e caiu; <0 = falha de rede (espera crescente); >0 = espera fixa (senha, rádio ocupada).
func (e *Envio) umaConexao(ctx context.Context, d Destino) (time.Duration, error) {
	cctx, cancelar := context.WithCancel(ctx)
	defer cancelar()
	go func() { // troca de destino derruba a conexão atual
		select {
		case <-cctx.Done():
		case <-e.trocou:
			select { // devolve o aviso para o laço de Rodar ver a troca
			case e.trocou <- struct{}{}:
			default:
			}
			cancelar()
		}
	}()

	dialer := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
	bruta, err := dialer.DialContext(cctx, "tcp", hostPorta(d))
	if err != nil {
		e.mudar(SemConexao, resumirErroRede(err))
		return -1, err
	}
	if tcp, ok := bruta.(*net.TCPConn); ok {
		// buffer de envio pequeno (≈3–5 s de áudio): com a internet travada a escrita bloqueia logo e o prazo
		// de escrita percebe a queda em segundos, em vez de o sistema guardar o áudio e só avisar quando a rede volta
		_ = tcp.SetWriteBuffer(bufferEnvio)
		limitarRetransmissao(tcp)
	}
	conn := tls.Client(bruta, configTLS(d.Host))
	defer conn.Close()
	go func() { <-cctx.Done(); conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if err := conn.HandshakeContext(cctx); err != nil {
		if strings.Contains(err.Error(), "certificado") {
			e.mudar(ErroServidor, err.Error())
			return 30 * time.Second, err
		}
		e.mudar(SemConexao, resumirErroRede(err))
		return -1, err
	}

	pedido := "PUT " + d.Montagem + " HTTP/1.1\r\n" +
		"Host: " + d.Host + portaNoHost(d.Porta) + "\r\n" +
		"Authorization: " + basic(d) + "\r\n" +
		"User-Agent: LMA-Transmissor/" + Versao + "\r\n" +
		"Content-Type: audio/mpeg\r\n" +
		"Ice-Public: 0\r\n" +
		"Ice-Name: " + limparCabecalho(d.NomeRadio) + "\r\n" +
		fmt.Sprintf("Ice-Audio-Info: ice-samplerate=%d;ice-bitrate=%d;ice-channels=2\r\n", d.Taxa, d.Kbps) +
		"Expect: 100-continue\r\n\r\n"
	if _, err := io.WriteString(conn, pedido); err != nil {
		e.mudar(SemConexao, resumirErroRede(err))
		return -1, err
	}
	leitor := bufio.NewReader(conn)
	codigo, err := lerResposta(leitor)
	if err != nil {
		e.mudar(SemConexao, resumirErroRede(err))
		return -1, err
	}
	switch {
	case codigo == 100 || codigo == 200:
	case codigo == 401:
		e.mudar(SenhaRecusada, "o servidor recusou a senha desta rádio")
		if e.AoRecusarSenha != nil {
			go e.AoRecusarSenha() // senha trocada na Central: o motor busca a nova (sem código)
		}
		return 30 * time.Second, errors.New("senha recusada (401)")
	case codigo == 409 || codigo == 403:
		// montagem em uso: quase sempre a nossa própria conexão anterior, que a rede travou e o servidor ainda
		// segura até o prazo dele (10 s sem áudio). Rodar decide a espera e o que mostrar.
		return 0, fmt.Errorf("%w (%d)", errOcupada, codigo)
	default:
		e.mudar(ErroServidor, fmt.Sprintf("o servidor respondeu %d", codigo))
		return 10 * time.Second, fmt.Errorf("resposta %d", codigo)
	}
	_ = conn.SetDeadline(time.Time{})

	// joga fora o que acumulou enquanto conectava: começa ao vivo, sem atraso
	for len(e.fila) > 0 {
		<-e.fila
	}
	e.conexoes.Add(1)
	e.mudar(NoAr, "")
	e.registrar("envio: no ar em %s (conexão %d)", d.Host, e.conexoes.Load())
	if e.AoConectar != nil {
		go e.AoConectar()
	}

	fechou := make(chan error, 1)
	go func() { // o Icecast não manda nada depois do 100; se a leitura terminar, a conexão caiu
		_, err := io.Copy(io.Discard, leitor)
		fechou <- err
	}()
	semAudio := time.NewTimer(8 * time.Second)
	defer semAudio.Stop()
	for {
		select {
		case <-cctx.Done():
			e.mudar(Conectando, "")
			return 0, nil
		case err := <-fechou:
			e.mudar(Conectando, "o servidor encerrou a conexão")
			return 0, fmt.Errorf("servidor encerrou: %v", err)
		case <-semAudio.C:
			// sem áudio do aparelho por 8 s: o Icecast derrubaria em 10 s; cai antes e reconecta quando o som voltar
			e.mudar(SemAudio, "")
			return time.Second, errors.New("8 s sem áudio da entrada")
		case b := <-e.fila:
			_ = conn.SetWriteDeadline(time.Now().Add(prazoEscrita))
			if _, err := conn.Write(b); err != nil {
				e.mudar(SemConexao, resumirErroRede(err))
				return 0, err
			}
			e.bytes.Add(uint64(len(b)))
			semAudio.Reset(8 * time.Second)
		}
	}
}

// bufferEnvio e prazoEscrita: 96 kbps = 12 KB/s. O Linux dobra o valor pedido (64 KB ≈ 5 s); o Windows usa o
// valor exato (32 KB ≈ 2,7 s). Somados ao prazo de 6 s, a queda aparece em ≈ 8–11 s, antes ou junto com os 10 s
// em que o Icecast desiste da fonte (e os ouvintes já estão na reserva).
// semConfirmacao: tempo máximo sem o servidor confirmar o recebimento (Linux e Windows) antes de reconectar.
const (
	bufferEnvio    = 32 << 10
	prazoEscrita   = 6 * time.Second
	semConfirmacao = 8 * time.Second
)

func portaNoHost(p int) string {
	if p == 443 {
		return ""
	}
	return ":" + strconv.Itoa(p)
}

// lerResposta lê a linha de situação e os cabeçalhos; devolve o código (100, 200, 401...).
func lerResposta(r *bufio.Reader) (int, error) {
	linha, err := r.ReadString('\n')
	if err != nil {
		return 0, err
	}
	partes := strings.Fields(linha)
	if len(partes) < 2 || !strings.HasPrefix(partes[0], "HTTP/") {
		return 0, fmt.Errorf("resposta estranha: %q", strings.TrimSpace(linha))
	}
	codigo, err := strconv.Atoi(partes[1])
	if err != nil {
		return 0, fmt.Errorf("código estranho: %q", partes[1])
	}
	for i := 0; i < 100; i++ { // cabeçalhos até a linha vazia
		l, err := r.ReadString('\n')
		if err != nil {
			return codigo, nil // alguns servidores fecham logo depois do erro
		}
		if strings.TrimSpace(l) == "" {
			break
		}
	}
	return codigo, nil
}

func limparCabecalho(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

func resumirErroRede(err error) string {
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns):
		return "não achou o endereço do servidor (internet ou DNS fora)"
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(err.Error(), "timeout"):
		return "o servidor não respondeu a tempo"
	case strings.Contains(err.Error(), "refused"):
		return "o servidor recusou a conexão"
	}
	return err.Error()
}

// AtualizarTitulo manda o título para a rádio e confere a resposta do Icecast.
func AtualizarTitulo(ctx context.Context, d Destino, titulo string) error {
	if !d.valido() {
		return errors.New("rádio não configurada")
	}
	u := "https://" + d.Host + portaNoHost(d.Porta) + "/admin/metadata?mode=updinfo&mount=" +
		url.QueryEscape(d.Montagem) + "&charset=UTF-8&song=" + url.QueryEscape(titulo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", basic(d))
	req.Header.Set("User-Agent", "LMA-Transmissor/"+Versao)
	cli := &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{
		TLSClientConfig: ConfigTLS(d.Host), ForceAttemptHTTP2: false, DisableKeepAlives: true,
		Proxy: nil, TLSHandshakeTimeout: 10 * time.Second,
	}}
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	corpo, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != 200 {
		return fmt.Errorf("título recusado: %d", resp.StatusCode)
	}
	if !strings.Contains(string(corpo), "<return>1</return>") {
		return errors.New("o servidor não confirmou o título")
	}
	return nil
}
