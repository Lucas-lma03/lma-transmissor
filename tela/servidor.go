// Pacote tela: a janela do LMA Transmissor, servida só para o próprio PC (127.0.0.1) e aberta no Edge em
// modo aplicativo. Sem WebView, sem DLL extra, sem porta aberta para a rede (o firewall do Windows nem pergunta).
//
// Segurança: só aceita Host 127.0.0.1:<porta>; exige a senha da sessão (cookie HttpOnly SameSite=Strict, ou
// "Authorization: Bearer" para o guardião); toda ação é POST com o cabeçalho X-LMA (outro site não consegue
// mandar sem permissão do navegador) e Origin conferida; CSP fechada; corpo limitado.
package tela

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"lmadigital.com.br/transmissor/ativacao"
	"lmadigital.com.br/transmissor/audio"
	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/envio"
	"lmadigital.com.br/transmissor/motor"
	"lmadigital.com.br/transmissor/sistema"
)

//go:embed web
var web embed.FS

const cookieNome = "lma_sessao"

type Servidor struct {
	Motor            *motor.Motor
	Audio            *audio.Contexto
	Token            string
	Porta            int
	Registro         func(string)
	Sair             func() // encerra o transmissor (pedido do usuário, já confirmado na tela)
	EnderecoAtivacao string // padrão: ativacao.EnderecoAtivar()
	PastaRegistros   string
}

// Rodar serve a tela até ctx acabar.
func (s *Servidor) Rodar(ctx context.Context) error {
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(s.Porta))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: s.rotas(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		c, f := context.WithTimeout(context.Background(), 2*time.Second)
		defer f()
		srv.Shutdown(c)
	}()
	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Servidor) rotas() http.Handler {
	estaticos, _ := fs.Sub(web, "web")
	arquivos := http.FileServer(http.FS(estaticos))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /entrar", s.entrar)
	mux.Handle("GET /recursos/", arquivos)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := web.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
	mux.HandleFunc("GET /api/estado", s.estado)
	mux.HandleFunc("GET /api/entradas", s.entradas)
	mux.HandleFunc("GET /api/pastas", s.pastas)
	mux.HandleFunc("POST /api/entrada", s.trocarEntrada)
	mux.HandleFunc("POST /api/titulo", s.trocarArquivo)
	mux.HandleFunc("POST /api/titulo/reenviar", func(w http.ResponseWriter, r *http.Request) { s.Motor.ReenviarTitulo(); ok(w) })
	mux.HandleFunc("POST /api/volume", s.trocarVolume)
	mux.HandleFunc("POST /api/ativar", s.ativar)
	mux.HandleFunc("POST /api/manual", s.manual)
	mux.HandleFunc("POST /api/registros", func(w http.ResponseWriter, r *http.Request) {
		if err := sistema.AbrirPasta(s.PastaRegistros); err != nil {
			falha(w, 500, "não consegui abrir a pasta: "+err.Error())
			return
		}
		ok(w)
	})
	mux.HandleFunc("POST /api/sair", func(w http.ResponseWriter, r *http.Request) {
		ok(w)
		go func() { time.Sleep(300 * time.Millisecond); s.Sair() }()
	})
	return s.protecao(mux)
}

// protecao: Host, sessão, X-LMA/Origin nas ações e cabeçalhos de segurança.
func (s *Servidor) protecao(prox http.Handler) http.Handler {
	hostCerto := "127.0.0.1:" + strconv.Itoa(s.Porta)
	origemCerta := "http://" + hostCerto
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cache-Control", "no-store")
		if r.Host != hostCerto {
			http.Error(w, "endereço não aceito", http.StatusMisdirectedRequest)
			return
		}
		if r.URL.Path != "/entrar" && !s.autenticado(r) {
			pagina(w, http.StatusForbidden, "Abra pelo ícone do LMA Transmissor, perto do relógio do Windows.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("X-LMA") != "1" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != origemCerta) {
				falha(w, http.StatusForbidden, "pedido recusado")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		}
		prox.ServeHTTP(w, r)
	})
}

func (s *Servidor) autenticado(r *http.Request) bool {
	if c, err := r.Cookie(cookieNome); err == nil && igual(c.Value, s.Token) {
		return true
	}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") && igual(strings.TrimPrefix(a, "Bearer "), s.Token) {
		return true
	}
	return false
}

func igual(a, b string) bool { return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// entrar: o guardião abre /entrar?t=<senha da sessão>; vira cookie e a senha sai da barra de endereço.
func (s *Servidor) entrar(w http.ResponseWriter, r *http.Request) {
	if !igual(r.URL.Query().Get("t"), s.Token) {
		pagina(w, http.StatusForbidden, "Abra pelo ícone do LMA Transmissor, perto do relógio do Windows.")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieNome, Value: s.Token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

type estadoTela struct {
	motor.Estado
	Sistema   string `json:"sistema"`
	Usuario   string `json:"usuario_envio"`
	Endereco  string `json:"endereco_envio"`
	AtivadoEm string `json:"ativado_em"`
	TaxaEnvio int    `json:"taxa_envio"`
	Agora     int64  `json:"agora"`
}

func (s *Servidor) estado(w http.ResponseWriter, r *http.Request) {
	c := s.Motor.Config()
	resp := estadoTela{Estado: s.Motor.Estado(), Sistema: runtime.GOOS, Usuario: c.Usuario, Endereco: c.Host,
		AtivadoEm: c.AtivadoEm, TaxaEnvio: c.Taxa, Agora: time.Now().Unix()}
	responder(w, resp)
}

func (s *Servidor) entradas(w http.ResponseWriter, r *http.Request) {
	lista, err := s.Audio.Listar()
	if err != nil {
		falha(w, 500, "não consegui listar as entradas de áudio: "+err.Error())
		return
	}
	type item struct {
		audio.Entrada
		Rotulo string `json:"rotulo"`
	}
	out := make([]item, 0, len(lista))
	for _, e := range lista {
		out = append(out, item{e, e.Rotulo()})
	}
	responder(w, map[string]any{"entradas": out, "atual": s.Motor.Config().Entrada})
}

func (s *Servidor) trocarEntrada(w http.ResponseWriter, r *http.Request) {
	var p audio.Entrada
	if !ler(w, r, &p) {
		return
	}
	escolhida := audio.Entrada{} // vazio = entrada padrão do sistema
	if p.ID != "" {
		lista, err := s.Audio.Listar()
		if err != nil {
			falha(w, 500, "não consegui listar as entradas de áudio")
			return
		}
		achou := false
		for _, e := range lista {
			if e.ID == p.ID && e.Tipo == p.Tipo {
				escolhida, achou = e, true
				break
			}
		}
		if !achou {
			falha(w, 400, "essa entrada de áudio não está mais ligada no PC")
			return
		}
		escolhida.Padrao = false
	}
	if err := s.Motor.Aplicar(func(c *config.Config) { c.Entrada = escolhida }); err != nil {
		falha(w, 500, "não consegui salvar: "+err.Error())
		return
	}
	s.log("tela: entrada trocada para " + escolhida.Rotulo())
	ok(w)
}

func (s *Servidor) trocarArquivo(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Arquivo string `json:"arquivo"`
	}
	if !ler(w, r, &p) {
		return
	}
	caminho := strings.TrimSpace(p.Arquivo)
	if caminho != "" {
		abs, err := filepath.Abs(caminho)
		if err != nil {
			falha(w, 400, "caminho inválido")
			return
		}
		st, err := os.Stat(abs)
		if err != nil || !st.Mode().IsRegular() {
			falha(w, 400, "arquivo não encontrado")
			return
		}
		if st.Size() > 1<<20 {
			falha(w, 400, "esse arquivo é grande demais para ser o de \"tocando agora\"")
			return
		}
		caminho = abs
	}
	if err := s.Motor.Aplicar(func(c *config.Config) { c.ArquivoTitulo = caminho }); err != nil {
		falha(w, 500, "não consegui salvar: "+err.Error())
		return
	}
	s.log("tela: arquivo do título = " + caminho)
	ok(w)
}

// trocarVolume: ajuste de volume na janela, de -20 a +20 dB em passos de 0,5 dB.
func (s *Servidor) trocarVolume(w http.ResponseWriter, r *http.Request) {
	var p struct {
		GanhoDB *float64 `json:"ganho_db"`
	}
	if !ler(w, r, &p) {
		return
	}
	if p.GanhoDB == nil || math.IsNaN(*p.GanhoDB) || *p.GanhoDB < motor.GanhoMinDB || *p.GanhoDB > motor.GanhoMaxDB {
		falha(w, 400, "volume fora da faixa (de -20 a +20 dB)")
		return
	}
	g := math.Round(*p.GanhoDB*2) / 2
	if err := s.Motor.Aplicar(func(c *config.Config) { c.GanhoDB = g }); err != nil {
		falha(w, 500, "não consegui salvar: "+err.Error())
		return
	}
	s.log(fmt.Sprintf("tela: volume em %+.1f dB", g))
	ok(w)
}

type itemPasta struct {
	Nome    string `json:"nome"`
	Caminho string `json:"caminho"`
	Pasta   bool   `json:"pasta"`
}

// pastas: navegador de arquivos dentro da tela (para escolher o arquivo de "tocando agora").
func (s *Servidor) pastas(w http.ResponseWriter, r *http.Request) {
	// "Copiar como caminho" do Windows põe aspas em volta: tiramos.
	digitado := strings.Trim(strings.TrimSpace(r.URL.Query().Get("caminho")), `"`)
	dir := digitado
	if dir == "" {
		if a := s.Motor.Config().ArquivoTitulo; a != "" {
			dir = filepath.Dir(a)
		} else if h, err := os.UserHomeDir(); err == nil {
			dir = h
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		falha(w, 400, "caminho inválido")
		return
	}
	// Stat antes: computador da rede desligado faz esperar o tempo da rede uma vez só (não duas).
	st, err := os.Stat(dir)
	if err == nil && st.Mode().IsRegular() {
		dir = filepath.Dir(dir) // digitou o caminho do arquivo: abre a pasta dele
	}
	var entradas []os.DirEntry
	if err == nil {
		entradas, err = os.ReadDir(dir)
	}
	if err != nil {
		if caminhoDeRede(digitado) {
			falha(w, 400, `Não consegui abrir essa pasta do outro computador. Confira se ele está ligado e na mesma rede, `+
				`se a pasta está compartilhada e se o caminho tem o nome do computador e o da pasta (ex.: \\PC-DO-AR\RDS). `+
				`Se o Windows pedir senha, abra esse caminho uma vez no Explorador de Arquivos e marque "Lembrar minhas credenciais".`)
			return
		}
		falha(w, 400, "não consegui abrir essa pasta")
		return
	}
	var itens []itemPasta
	for _, e := range entradas {
		n := e.Name()
		if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "$") {
			continue
		}
		pasta := e.IsDir()
		if !pasta && !e.Type().IsRegular() {
			if st, err := os.Stat(filepath.Join(dir, n)); err == nil && st.IsDir() {
				pasta = true // atalho de pasta
			} else if err != nil || !st.Mode().IsRegular() {
				continue
			}
		}
		itens = append(itens, itemPasta{Nome: n, Caminho: filepath.Join(dir, n), Pasta: pasta})
		if len(itens) >= 800 {
			break
		}
	}
	sort.SliceStable(itens, func(i, j int) bool {
		if itens[i].Pasta != itens[j].Pasta {
			return itens[i].Pasta
		}
		return strings.ToLower(itens[i].Nome) < strings.ToLower(itens[j].Nome)
	})
	pai := filepath.Dir(dir)
	if pai == dir {
		pai = ""
	}
	if itens == nil {
		itens = []itemPasta{}
	}
	responder(w, map[string]any{"caminho": dir, "pai": pai, "raizes": raizes(), "itens": itens})
}

// caminhoDeRede: pasta de outro computador escrita direto (\\PC\pasta), sem letra de disco.
func caminhoDeRede(p string) bool {
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
}

func raizes() []itemPasta {
	var r []itemPasta
	if h, err := os.UserHomeDir(); err == nil {
		r = append(r, itemPasta{Nome: "Pasta do usuário", Caminho: h, Pasta: true})
		for _, n := range []string{"Desktop", "Área de Trabalho", "Documents", "Documentos"} {
			if st, err := os.Stat(filepath.Join(h, n)); err == nil && st.IsDir() {
				r = append(r, itemPasta{Nome: n, Caminho: filepath.Join(h, n), Pasta: true})
			}
		}
	}
	if runtime.GOOS == "windows" {
		for l := 'C'; l <= 'Z'; l++ {
			p := string(l) + `:\`
			if _, err := os.Stat(p); err == nil {
				r = append(r, itemPasta{Nome: "Disco " + string(l) + ":", Caminho: p, Pasta: true})
			}
		}
	} else {
		r = append(r, itemPasta{Nome: "Raiz /", Caminho: "/", Pasta: true})
	}
	return r
}

func (s *Servidor) ativar(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Codigo string `json:"codigo"`
	}
	if !ler(w, r, &p) {
		return
	}
	end := s.EnderecoAtivacao
	if end == "" {
		end = ativacao.EnderecoAtivar()
	}
	aparelho, _ := os.Hostname()
	ctx, cancelar := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancelar()
	resp, err := ativacao.Ativar(ctx, nil, end, ativacao.Pedido{Codigo: p.Codigo, Aparelho: aparelho, Versao: envio.Versao, Sistema: runtime.GOOS})
	if err != nil {
		s.log("tela: ativação recusada: " + err.Error())
		falha(w, 400, err.Error())
		return
	}
	if err := s.gravarDestino(resp); err != nil {
		falha(w, 500, err.Error())
		return
	}
	s.log("tela: ativado para " + resp.Radio + " (" + resp.Host + ")")
	ok(w)
}

// manual: equipe LMA configura sem código (antes da Central ter a ativação, ou se ela estiver fora).
func (s *Servidor) manual(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Radio string `json:"radio"`
		Slug  string `json:"slug"`
		Senha string `json:"senha"`
	}
	if !ler(w, r, &p) {
		return
	}
	slug := strings.ToLower(strings.TrimSpace(p.Slug))
	resp := &ativacao.Resposta{Radio: p.Radio, Slug: slug, Host: slug + ".streaming.lmadigital.com.br", Porta: 443,
		Montagem: "/stream", Usuario: "source", Senha: p.Senha, Ouvinte: "https://" + slug + ".aovivo.lmadigital.com.br/stream",
		Kbps: 96, Taxa: 44100}
	if err := resp.Validar(); err != nil {
		falha(w, 400, "confira os campos: "+err.Error())
		return
	}
	if err := s.gravarDestino(resp); err != nil {
		falha(w, 500, err.Error())
		return
	}
	s.log("tela: configuração manual para " + resp.Radio + " (" + resp.Host + ")")
	ok(w)
}

func (s *Servidor) gravarDestino(d *ativacao.Resposta) error {
	var errSenha error
	err := s.Motor.Aplicar(func(c *config.Config) {
		c.Radio, c.Slug, c.Host, c.Porta, c.Montagem, c.Usuario = d.Radio, d.Slug, d.Host, d.Porta, d.Montagem, d.Usuario
		c.Ouvinte, c.Kbps, c.Taxa = d.Ouvinte, d.Kbps, d.Taxa
		c.AtivadoEm = time.Now().Format(time.RFC3339)
		errSenha = c.DefinirSenha(d.Senha)
		if errSenha == nil {
			// credencial do aparelho (ativação 0.2.0+); configuração manual não tem e apaga a anterior
			errSenha = c.DefinirToken(d.AparelhoToken)
		}
	})
	if errSenha != nil {
		return errors.New("não consegui guardar a senha neste PC: " + errSenha.Error())
	}
	if err != nil {
		return errors.New("não consegui salvar a configuração: " + err.Error())
	}
	return nil
}

func (s *Servidor) log(m string) {
	if s.Registro != nil {
		s.Registro(m)
	}
}

func ler(w http.ResponseWriter, r *http.Request, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		falha(w, http.StatusUnsupportedMediaType, "pedido inválido")
		return false
	}
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		falha(w, 400, "pedido inválido")
		return false
	}
	return true
}

func responder(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter) { responder(w, map[string]bool{"ok": true}) }

func falha(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"erro": msg})
}

func pagina(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	w.Write([]byte("LMA Transmissor\n\n" + msg + "\n"))
}
