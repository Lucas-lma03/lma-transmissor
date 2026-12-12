package atualizacao

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func chaves(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func assinar(priv ed25519.PrivateKey, dados []byte) []byte {
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, dados)))
}

func manifestoBom(versao string, instalador []byte, url string) Manifesto {
	s := sha256.Sum256(instalador)
	return Manifesto{Versao: versao, Sistema: runtime.GOOS, Instalador: url, Sha256: hex.EncodeToString(s[:]),
		Tamanho: int64(len(instalador)), Quando: "madrugada", Publicado: "2026-12-11T12:00:00Z"}
}

func TestConferirAssinatura(t *testing.T) {
	pub, priv := chaves(t)
	outraPub, outraPriv := chaves(t)
	_ = outraPub
	m := manifestoBom("0.2.1", []byte("instalador"), BaseReleases+"/download/v0.2.1/LMA-Transmissor-Instalador.exe")
	dados, _ := json.Marshal(m)
	if _, err := Conferir(dados, assinar(priv, dados), pub, false); err != nil {
		t.Fatalf("manifesto bom recusado: %v", err)
	}
	alterado := []byte(strings.Replace(string(dados), "0.2.1", "0.2.9", 1))
	if _, err := Conferir(alterado, assinar(priv, dados), pub, false); err == nil {
		t.Fatal("aceitou manifesto alterado depois de assinado")
	}
	if _, err := Conferir(dados, assinar(outraPriv, dados), pub, false); err == nil {
		t.Fatal("aceitou assinatura de outra chave")
	}
	if _, err := Conferir(dados, []byte(""), pub, false); err == nil {
		t.Fatal("aceitou manifesto sem assinatura")
	}
	if _, err := Conferir(dados, assinar(priv, dados), nil, false); err == nil {
		t.Fatal("aceitou sem chave no programa")
	}
}

func TestConferirConteudo(t *testing.T) {
	pub, priv := chaves(t)
	casos := []struct {
		nome  string
		mudar func(*Manifesto)
		teste bool
		ok    bool
	}{
		{"bom", func(*Manifesto) {}, false, true},
		{"instalador de outro site", func(m *Manifesto) { m.Instalador = "https://exemplo.com/v0.2.1/x.exe" }, false, false},
		{"instalador de outra versão", func(m *Manifesto) { m.Instalador = BaseReleases + "/download/v0.1.0/LMA-Transmissor-Instalador.exe" }, false, false},
		{"truque de caminho", func(m *Manifesto) { m.Instalador = BaseReleases + "/download/v0.2.1/../../../outro/x.exe" }, false, false},
		{"pergunta na url", func(m *Manifesto) { m.Instalador = BaseReleases + "/download/v0.2.1/x.exe?y=1" }, false, false},
		{"servidor local fora do teste", func(m *Manifesto) { m.Instalador = "http://127.0.0.1:9999/x.exe" }, false, false},
		{"servidor local no teste", func(m *Manifesto) { m.Instalador = "http://127.0.0.1:9999/x.exe" }, true, true},
		{"versão torta", func(m *Manifesto) { m.Versao = "0.2" }, false, false},
		{"outro sistema", func(m *Manifesto) { m.Sistema = "plan9" }, false, false},
		{"soma curta", func(m *Manifesto) { m.Sha256 = "abc" }, false, false},
		{"tamanho zero", func(m *Manifesto) { m.Tamanho = 0 }, false, false},
		{"quando inválido", func(m *Manifesto) { m.Quando = "já" }, false, false},
	}
	for _, c := range casos {
		m := manifestoBom("0.2.1", []byte("instalador"), BaseReleases+"/download/v0.2.1/LMA-Transmissor-Instalador.exe")
		c.mudar(&m)
		dados, _ := json.Marshal(m)
		_, err := Conferir(dados, assinar(priv, dados), pub, c.teste)
		if (err == nil) != c.ok {
			t.Errorf("%s: esperava ok=%v, veio %v", c.nome, c.ok, err)
		}
	}
}

func TestMaisNova(t *testing.T) {
	casos := []struct {
		a, b string
		sim  bool
	}{
		{"0.2.1", "0.2.0", true}, {"0.10.0", "0.9.9", true}, {"1.0.0", "0.99.99", true},
		{"0.2.0", "0.2.0", false}, {"0.1.9", "0.2.0", false}, {"0.2", "0.1.0", false}, {"x.y.z", "0.1.0", false},
		{"0.2.1-teste", "0.2.0", false}, {"9.9.9", "0.2.0", true},
	}
	for _, c := range casos {
		if MaisNova(c.a, c.b) != c.sim {
			t.Errorf("MaisNova(%q, %q) deveria ser %v", c.a, c.b, c.sim)
		}
	}
}

func dia(d, h, min int) time.Time { return time.Date(2026, 12, d, h, min, 0, 0, time.Local) }

func TestUltimas4h(t *testing.T) {
	casos := []struct{ agora, esperado time.Time }{
		{dia(12, 3, 59), dia(11, 4, 0)},
		{dia(12, 4, 0), dia(12, 4, 0)},
		{dia(12, 14, 0), dia(12, 4, 0)},
		{dia(1, 0, 30), time.Date(2026, 11, 30, 4, 0, 0, 0, time.Local)},
	}
	for _, c := range casos {
		if got := Ultimas4h(c.agora); !got.Equal(c.esperado) {
			t.Errorf("Ultimas4h(%v) = %v, esperado %v", c.agora, got, c.esperado)
		}
	}
}

// Quem ficou sem conferir desde as últimas 4h deve a conferência (PC desligado ou sem internet às 4h).
func TestDevendo(t *testing.T) {
	pasta := t.TempDir()
	if !Devendo(pasta, dia(12, 9, 0)) {
		t.Error("sem nenhuma conferência guardada, deve a das 4h")
	}
	marcarConferencia(pasta, dia(12, 4, 1))
	if Devendo(pasta, dia(12, 14, 0)) {
		t.Error("conferiu às 4h01: não deve nada até as 4h de amanhã")
	}
	if !Devendo(pasta, dia(13, 4, 0)) {
		t.Error("chegou a hora das 4h do dia seguinte: deve de novo")
	}
	marcarConferencia(pasta, dia(14, 9, 0)) // relógio do PC estava adiantado e voltou
	if !Devendo(pasta, dia(13, 9, 0)) {
		t.Error("conferência 'no futuro' (relógio corrigido) não pode travar a atualização")
	}
}

// Versão que falhou só volta a ser tentada depois das próximas 4h (e nunca antes de 1 h).
func TestFalhaSoVoltaDepoisDas4h(t *testing.T) {
	pasta := t.TempDir()
	marcarFalhaEm(pasta, "0.2.1", dia(12, 4, 2))
	if !falhouRecente(pasta, "0.2.1", dia(12, 23, 0)) {
		t.Error("tentou de novo no mesmo dia")
	}
	if falhouRecente(pasta, "0.2.1", dia(13, 4, 0)) {
		t.Error("não tentou de novo nas 4h do dia seguinte")
	}
	marcarFalhaEm(pasta, "0.2.2", dia(13, 3, 59))
	if !falhouRecente(pasta, "0.2.2", dia(13, 4, 0)) {
		t.Error("tentou de novo 1 min depois de falhar")
	}
}

func TestProximaConferencia(t *testing.T) {
	casos := []struct {
		nome      string
		agora     time.Time
		intervalo time.Duration
		insistir  bool
		esperado  time.Duration
	}{
		{"de dia, de hora em hora", dia(12, 14, 0), time.Hour, false, time.Hour},
		{"perto das 4h: cai em cima das 4h", dia(12, 3, 30), time.Hour, false, 30*time.Minute + 2*time.Second},
		{"devendo e sem internet: de 30 em 30 s", dia(12, 14, 0), time.Hour, true, 30 * time.Second},
		{"esteira: 15 s", dia(12, 14, 0), 15 * time.Second, true, 15 * time.Second},
	}
	for _, c := range casos {
		if got := proximaConferencia(c.agora, c.intervalo, c.insistir); got != c.esperado {
			t.Errorf("%s: %v, esperado %v", c.nome, got, c.esperado)
		}
	}
}

func TestBaixarConfereSoma(t *testing.T) {
	corpo := []byte(strings.Repeat("instalador de verdade ", 500))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(corpo) }))
	defer srv.Close()
	pasta := t.TempDir()

	m := manifestoBom("0.2.1", corpo, srv.URL+"/x.exe")
	p, err := Baixar(context.Background(), srv.Client(), &m, pasta)
	if err != nil {
		t.Fatalf("download bom recusado: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != string(corpo) {
		t.Fatal("arquivo gravado diferente do baixado")
	}

	ruim := manifestoBom("0.2.2", []byte("outro conteúdo"), srv.URL+"/x.exe")
	ruim.Tamanho = int64(len(corpo)) // mesmo tamanho, soma diferente
	if _, err := Baixar(context.Background(), srv.Client(), &ruim, pasta); err == nil {
		t.Fatal("aceitou instalador com soma errada")
	}
	curto := manifestoBom("0.2.3", corpo, srv.URL+"/x.exe")
	curto.Tamanho = 10
	if _, err := Baixar(context.Background(), srv.Client(), &curto, pasta); err == nil {
		t.Fatal("aceitou instalador com tamanho errado")
	}
	sobras, _ := filepath.Glob(filepath.Join(pasta, "*0.2.[23]*"))
	if len(sobras) != 0 {
		t.Fatalf("ficou arquivo ruim na pasta: %v", sobras)
	}
}

// servidor de versões falso: manifesto + assinatura + instalador
type publicacao struct {
	srv       *httptest.Server
	manifesto []byte
	sig       []byte
	corpo     []byte
	pedidos   atomic.Int32
}

func publicar(t *testing.T, priv ed25519.PrivateKey, versao string, mudar func(*Manifesto)) *publicacao {
	p := &publicacao{corpo: []byte("instalador " + versao)}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.pedidos.Add(1)
		switch r.URL.Path {
		case "/atualizacao.json":
			if p.manifesto == nil {
				http.NotFound(w, r)
				return
			}
			w.Write(p.manifesto)
		case "/atualizacao.sig":
			w.Write(p.sig)
		case "/instalador.exe":
			w.Write(p.corpo)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(p.srv.Close)
	if versao != "" {
		m := manifestoBom(versao, p.corpo, p.srv.URL+"/instalador.exe")
		if mudar != nil {
			mudar(&m)
		}
		p.manifesto, _ = json.Marshal(m)
		p.sig = assinar(priv, p.manifesto)
	}
	return p
}

func vigiaDeTeste(t *testing.T, pub ed25519.PublicKey, p *publicacao, hora int, slug string) (*Vigia, *[]string) {
	t.Helper()
	velho := modoTeste
	modoTeste = "sim"
	t.Cleanup(func() { modoTeste = velho })
	t.Setenv("LMA_ATUALIZACAO_CHAVE", base64.StdEncoding.EncodeToString(pub))
	t.Setenv("LMA_ATUALIZACAO_URL", p.srv.URL+"/atualizacao.json")
	lancados := &[]string{}
	v := &Vigia{
		Versao: "0.2.0", Pasta: t.TempDir(), Slug: func() string { return slug },
		Lancar: func(inst string, m *Manifesto, exigirNoAr bool) error {
			b, _ := os.ReadFile(inst)
			if string(b) != string(p.corpo) {
				t.Errorf("ajudante recebeu instalador diferente")
			}
			*lancados = append(*lancados, m.Versao)
			if exigirNoAr {
				*lancados = append(*lancados, "exigir-no-ar")
			}
			return nil
		},
		Cliente: p.srv.Client(),
		Agora:   func() time.Time { return dia(12, hora, 15) },
	}
	return v, lancados
}

func TestVigiaNaoInstala(t *testing.T) {
	pub, priv := chaves(t)
	outraPub, _ := chaves(t)
	casos := []struct {
		nome   string
		versao string
		mudar  func(*Manifesto)
		hora   int
		chave  ed25519.PublicKey
		antes  func(v *Vigia)
	}{
		{"sem manifesto publicado", "", nil, 3, pub, nil},
		{"mesma versão", "0.2.0", nil, 3, pub, nil},
		{"versão mais velha", "0.1.2", nil, 3, pub, nil},
		{"de dia, já conferiu às 4h", "0.2.1", nil, 15, pub, func(v *Vigia) { marcarConferencia(v.Pasta, dia(12, 4, 0)) }},
		{"assinado por outra chave", "0.2.1", nil, 3, outraPub, nil},
		{"só para outra rádio", "0.2.1", func(m *Manifesto) { m.Radios = []string{"outra"} }, 3, pub, nil},
		{"falhou há pouco", "0.2.1", nil, 3, pub, func(v *Vigia) { MarcarFalha(v.Pasta, "0.2.1") }},
		{"instalador adulterado", "0.2.1", func(m *Manifesto) { m.Sha256 = strings.Repeat("0", 64) }, 3, pub, nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			p := publicar(t, priv, c.versao, c.mudar)
			v, lancados := vigiaDeTeste(t, c.chave, p, c.hora, "exemplo")
			if c.antes != nil {
				c.antes(v)
			}
			lancou, insistir := v.umaVez(context.Background(), false)
			if lancou || len(*lancados) != 0 {
				t.Fatalf("instalou quando não devia: %v", *lancados)
			}
			if insistir {
				t.Fatal("manifesto lido (ou recusado pelo conteúdo) não pode deixar a rádio devendo a conferência")
			}
		})
	}
}

func TestVigiaAgoraERadioCerta(t *testing.T) {
	pub, priv := chaves(t)
	p := publicar(t, priv, "0.2.1", func(m *Manifesto) { m.Quando = "agora"; m.Radios = []string{"exemplo"} })
	v, lancados := vigiaDeTeste(t, pub, p, 15, "exemplo")
	marcarConferencia(v.Pasta, dia(12, 4, 0))
	if !v.UmaVez(context.Background()) || len(*lancados) != 1 {
		t.Fatalf("'agora' para esta rádio não instalou: %v", *lancados)
	}
}

func TestSemChaveDeTesteIgnoraEnderecoLocal(t *testing.T) {
	// nas versões publicadas (sem chaveTeste) o endereço do manifesto não pode ser trocado por variável de ambiente
	t.Setenv("LMA_ATUALIZACAO_URL", "http://127.0.0.1:1/atualizacao.json")
	t.Setenv("LMA_ATUALIZACAO_CHAVE", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	velho := modoTeste
	modoTeste = ""
	defer func() { modoTeste = velho }()
	_, teste := chaveEmUso()
	if e := (&Vigia{}).endereco(teste); teste || e != EnderecoAtual {
		t.Fatalf("endereço ou chave trocados fora do teste: %s (teste=%v)", e, teste)
	}
}

func TestChavePublicaDoProgramaValida(t *testing.T) {
	b, err := base64.StdEncoding.DecodeString(ChavePublica)
	if err != nil || len(b) != ed25519.PublicKeySize {
		t.Fatalf("ChavePublica precisa ser a chave Ed25519 da LMA em base64 (%d bytes)", len(b))
	}
}

// Regra do Lucas (11/12/2026): "Atualiza todas às 4 da manhã... e quem não atualizar por causa de conexão, assim
// que conectar faz atualização de imediato."
func TestVigiaInstalaAs4h(t *testing.T) {
	pub, priv := chaves(t)
	p := publicar(t, priv, "0.2.1", nil)
	v, lancados := vigiaDeTeste(t, pub, p, 4, "exemplo")
	marcarConferencia(v.Pasta, dia(12, 3, 20)) // a conferência de hora em hora antes das 4h
	if !v.UmaVez(context.Background()) || len(*lancados) != 1 || (*lancados)[0] != "0.2.1" {
		t.Fatalf("às 4h não instalou (ou exigiu o ar à toa): %v", *lancados)
	}
}

func TestVigiaDeDiaEsperaAs4h(t *testing.T) {
	pub, priv := chaves(t)
	p := publicar(t, priv, "0.2.1", nil)
	v, lancados := vigiaDeTeste(t, pub, p, 14, "exemplo")
	marcarConferencia(v.Pasta, dia(12, 4, 1))
	if v.UmaVez(context.Background()) || len(*lancados) != 0 {
		t.Fatalf("versão publicada de dia instalou com a rádio no ar: %v", *lancados)
	}
}

func TestVigiaPerdeuAs4hInstalaAoConectar(t *testing.T) {
	pub, priv := chaves(t)
	p := publicar(t, priv, "0.2.1", nil)
	v, lancados := vigiaDeTeste(t, pub, p, 9, "exemplo")
	marcarConferencia(v.Pasta, dia(11, 22, 0)) // PC desligado às 4h de hoje
	if !v.UmaVez(context.Background()) || len(*lancados) != 2 || (*lancados)[1] != "exigir-no-ar" {
		t.Fatalf("perdeu as 4h e não instalou ao conectar (com a nova obrigada a entrar no ar): %v", *lancados)
	}
}

func TestVigiaSemInternetContinuaDevendo(t *testing.T) {
	pub, priv := chaves(t)
	p := publicar(t, priv, "0.2.1", nil)
	v, lancados := vigiaDeTeste(t, pub, p, 4, "exemplo")
	marcarConferencia(v.Pasta, dia(11, 23, 0))
	t.Setenv("LMA_ATUALIZACAO_URL", "http://127.0.0.1:1/atualizacao.json") // sem internet às 4h
	lancou, insistir := v.umaVez(context.Background(), false)
	if lancou || !insistir {
		t.Fatalf("sem internet: lancou=%v insistir=%v (tinha de continuar devendo e insistir)", lancou, insistir)
	}
	t.Setenv("LMA_ATUALIZACAO_URL", p.srv.URL+"/atualizacao.json") // a internet voltou às 10h
	v.Agora = func() time.Time { return dia(12, 10, 0) }
	if !v.UmaVez(context.Background()) || len(*lancados) != 2 || (*lancados)[1] != "exigir-no-ar" {
		t.Fatalf("a internet voltou e não instalou na hora: %v", *lancados)
	}
}

func TestVigiaPagaAs4hSemVersaoNova(t *testing.T) {
	pub, priv := chaves(t)
	p := publicar(t, priv, "0.2.0", nil) // nada novo quando a internet volta às 9h
	v, lancados := vigiaDeTeste(t, pub, p, 9, "exemplo")
	marcarConferencia(v.Pasta, dia(11, 22, 0))
	if v.UmaVez(context.Background()) {
		t.Fatal("instalou a mesma versão")
	}
	m := manifestoBom("0.2.1", p.corpo, p.srv.URL+"/instalador.exe") // publicada às 10h
	p.manifesto, _ = json.Marshal(m)
	p.sig = assinar(priv, p.manifesto)
	v.Agora = func() time.Time { return dia(12, 11, 0) }
	if v.UmaVez(context.Background()) || len(*lancados) != 0 {
		t.Fatalf("já tinha conferido depois das 4h e instalou de dia: %v", *lancados)
	}
}

// No boot, quem deve a conferência das 4h confere ANTES de o motor ligar: a atualização entra sem derrubar a rádio.
func TestAntesDeLigar(t *testing.T) {
	pub, priv := chaves(t)
	p := publicar(t, priv, "0.2.1", nil)
	v, lancados := vigiaDeTeste(t, pub, p, 7, "exemplo")
	marcarConferencia(v.Pasta, dia(11, 21, 0))
	if !v.AntesDeLigar(context.Background(), 5*time.Second) || len(*lancados) != 2 || (*lancados)[1] != "exigir-no-ar" {
		t.Fatalf("boot com atualização pendente não instalou antes de ligar: %v", *lancados)
	}

	v, lancados = vigiaDeTeste(t, pub, p, 14, "exemplo")
	marcarConferencia(v.Pasta, dia(12, 4, 0))
	antes := p.pedidos.Load()
	if v.AntesDeLigar(context.Background(), 5*time.Second) || len(*lancados) != 0 || p.pedidos.Load() != antes {
		t.Fatalf("sem dívida das 4h, o boot não pode atrasar a rádio nem baixar nada: %v", *lancados)
	}

	v, _ = vigiaDeTeste(t, pub, p, 7, "exemplo")
	t.Setenv("LMA_ATUALIZACAO_URL", "http://127.0.0.1:1/atualizacao.json") // boot sem internet
	inicio := time.Now()
	if v.AntesDeLigar(context.Background(), time.Second) {
		t.Fatal("sem internet não tinha o que instalar")
	}
	if d := time.Since(inicio); d > 5*time.Second {
		t.Fatalf("sem internet o boot ficou preso %v (limite 1 s)", d)
	}
}
