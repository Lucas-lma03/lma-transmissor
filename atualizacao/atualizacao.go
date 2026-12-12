// Pacote atualizacao: o transmissor se atualiza sozinho (desde a 0.2.0), para ninguém precisar ir ao PC da rádio.
//
// Como funciona:
//   - A cada hora o transmissor lê, do GitHub Releases do projeto, o manifesto da última versão
//     (atualizacao.json) e a assinatura dele (atualizacao.sig). Sem manifesto publicado, nada acontece.
//   - A assinatura é Ed25519, feita pela LMA no Mac com a chave do cofre (TRANSMISSOR_CHAVE_ATUALIZACAO). A chave
//     pública vai dentro do programa: manifesto alterado, de outra pessoa ou de versão mais velha é ignorado.
//   - O instalador baixado só vale se a soma SHA-256 e o tamanho baterem com o manifesto assinado.
//   - Desde a 0.2.1 (regra do Lucas, 11/12/2026): instala às 4h (hora do PC). Quem não conferiu às 4h (PC desligado
//     ou sem internet) instala assim que conectar: no boot, antes de o motor entrar no ar, ou na volta da internet.
//     Versão publicada de dia espera as 4h seguintes. "agora" no manifesto instala a qualquer hora; "radios" limita
//     a algumas rádios, para testar numa antes das outras.
//   - Quem instala é uma cópia do próprio programa (o "ajudante"), fora da pasta do programa: roda o instalador
//     em silêncio, confere se a versão nova ligou e, se não ligou, religa a que ficou (o Inno Setup desfaz
//     tudo quando falha). Desde a 0.2.1 o ajudante guarda a versão anterior e a devolve se a nova não responder ou
//     não entrar no ar em 2 min. Versão que falhou só é tentada de novo depois das próximas 4h.
package atualizacao

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ChavePublica: chave Ed25519 da LMA para as atualizações (a privada fica só no cofre do Mac da LMA).
const ChavePublica = "8jfvd2GiCx4o1Ie6wpUtMApvbVJUvJz+gxeG0qjlyxE="

// Repositório público de onde vêm as versões.
const (
	BaseReleases  = "https://github.com/Lucas-lma03/lma-transmissor/releases"
	EnderecoAtual = BaseReleases + "/latest/download/atualizacao.json"
)

// modoTeste: só nas compilações de teste da esteira (-ldflags "-X …/atualizacao.modoTeste=sim"). Nelas a chave e o
// endereço do manifesto vêm de LMA_ATUALIZACAO_CHAVE e LMA_ATUALIZACAO_URL (servidor local da esteira). Nas versões
// publicadas fica vazio e essas variáveis são ignoradas.
var modoTeste = ""

// Manifesto descreve a versão nova. É assinado byte a byte: nada aqui é confiado antes da assinatura.
type Manifesto struct {
	Versao     string   `json:"versao"`
	Sistema    string   `json:"sistema"`    // "windows"
	Instalador string   `json:"instalador"` // endereço do instalador desta versão no GitHub Releases
	Sha256     string   `json:"sha256"`
	Tamanho    int64    `json:"tamanho"`
	Quando     string   `json:"quando"`           // "madrugada" (padrão) ou "agora"
	Radios     []string `json:"radios,omitempty"` // vazio = todas
	Publicado  string   `json:"publicado"`
}

const tamanhoMax = 100 << 20

// Versão x.y.z → números. Qualquer outra coisa é recusada.
func partes(v string) ([3]int, bool) {
	var p [3]int
	s := strings.Split(v, ".")
	if len(s) != 3 {
		return p, false
	}
	for i, x := range s {
		if x == "" || len(x) > 4 {
			return p, false
		}
		n, err := strconv.Atoi(x)
		if err != nil || n < 0 {
			return p, false
		}
		p[i] = n
	}
	return p, true
}

// MaisNova diz se a versão a é mais nova que b.
func MaisNova(a, b string) bool {
	pa, okA := partes(a)
	pb, okB := partes(b)
	if !okA || !okB {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func chaveEmUso() (ed25519.PublicKey, bool) {
	txt, teste := ChavePublica, false
	if modoTeste == "sim" {
		txt, teste = os.Getenv("LMA_ATUALIZACAO_CHAVE"), true
	}
	b, err := base64.StdEncoding.DecodeString(txt)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, teste
	}
	return ed25519.PublicKey(b), teste
}

// Conferir valida assinatura e conteúdo do manifesto. teste libera o instalador em http://127.0.0.1 (esteira).
func Conferir(dados, assinatura []byte, chave ed25519.PublicKey, teste bool) (*Manifesto, error) {
	if len(chave) != ed25519.PublicKeySize {
		return nil, errors.New("programa sem chave de atualização")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(assinatura)))
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(chave, dados, sig) {
		return nil, errors.New("assinatura do manifesto inválida")
	}
	var m Manifesto
	if err := json.Unmarshal(dados, &m); err != nil {
		return nil, errors.New("manifesto ilegível")
	}
	if _, ok := partes(m.Versao); !ok {
		return nil, fmt.Errorf("versão inválida no manifesto: %q", m.Versao)
	}
	if m.Sistema != runtime.GOOS {
		return nil, fmt.Errorf("manifesto de outro sistema (%s)", m.Sistema)
	}
	if !instaladorPermitido(m.Instalador, m.Versao, teste) {
		return nil, errors.New("instalador fora do repositório da LMA")
	}
	if len(m.Sha256) != 64 {
		return nil, errors.New("soma do instalador inválida")
	}
	if _, err := hex.DecodeString(m.Sha256); err != nil {
		return nil, errors.New("soma do instalador inválida")
	}
	if m.Tamanho <= 0 || m.Tamanho > tamanhoMax {
		return nil, errors.New("tamanho do instalador inválido")
	}
	if m.Quando == "" {
		m.Quando = "madrugada"
	}
	if m.Quando != "madrugada" && m.Quando != "agora" {
		return nil, fmt.Errorf("quando inválido: %q", m.Quando)
	}
	return &m, nil
}

// instaladorPermitido: só um arquivo .exe da própria versão no GitHub Releases do projeto (ou o servidor local da
// esteira, nas compilações de teste). Nada de "..", pergunta ou outra pasta no endereço.
func instaladorPermitido(u, versao string, teste bool) bool {
	prefixo := BaseReleases + "/download/v" + versao + "/"
	if teste && strings.HasPrefix(u, "http://127.0.0.1:") {
		prefixo = u[:strings.LastIndex(u, "/")+1]
	}
	if !strings.HasPrefix(u, prefixo) {
		return false
	}
	nome := strings.TrimPrefix(u, prefixo)
	return nome != "" && strings.HasSuffix(nome, ".exe") && !strings.ContainsAny(nome, "/\\?#%") && !strings.Contains(nome, "..")
}

// ValeParaRadio: manifesto sem lista vale para todas.
func (m *Manifesto) ValeParaRadio(slug string) bool {
	if len(m.Radios) == 0 {
		return true
	}
	for _, r := range m.Radios {
		if r == slug {
			return true
		}
	}
	return false
}

// Ultimas4h: as 4h mais recentes (hora do PC), a hora marcada da atualização.
func Ultimas4h(agora time.Time) time.Time {
	q := time.Date(agora.Year(), agora.Month(), agora.Day(), 4, 0, 0, 0, agora.Location())
	if agora.Before(q) {
		q = q.AddDate(0, 0, -1)
	}
	return q
}

// falhaDeRede: o manifesto não chegou (sem internet, servidor fora). Diferente de manifesto recusado pelo conteúdo.
type falhaDeRede struct{ err error }

func (f *falhaDeRede) Error() string { return f.err.Error() }
func (f *falhaDeRede) Unwrap() error { return f.err }

func lerLimitado(ctx context.Context, cli *http.Client, url string, max int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "LMA-Transmissor")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("resposta %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if int64(len(b)) > max {
		return nil, resp.StatusCode, errors.New("arquivo grande demais")
	}
	return b, resp.StatusCode, nil
}

// Buscar lê e confere o manifesto publicado. (nil, nil) = nenhuma versão com manifesto publicada.
func Buscar(ctx context.Context, cli *http.Client, endereco string, chave ed25519.PublicKey, teste bool) (*Manifesto, error) {
	dados, st, err := lerLimitado(ctx, cli, endereco, 64<<10)
	if st == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, &falhaDeRede{fmt.Errorf("manifesto: %w", err)}
	}
	sig, st, err := lerLimitado(ctx, cli, strings.TrimSuffix(endereco, ".json")+".sig", 4<<10)
	if st == http.StatusNotFound {
		return nil, errors.New("manifesto sem assinatura")
	}
	if err != nil {
		return nil, &falhaDeRede{fmt.Errorf("assinatura: %w", err)}
	}
	return Conferir(dados, sig, chave, teste)
}

// Baixar grava o instalador em pasta e confere tamanho e soma; arquivo errado é apagado.
func Baixar(ctx context.Context, cli *http.Client, m *Manifesto, pasta string) (string, error) {
	if err := os.MkdirAll(pasta, 0o700); err != nil {
		return "", err
	}
	destino := filepath.Join(pasta, "LMA-Transmissor-Instalador-"+m.Versao+".exe")
	if ok, _ := somaConfere(destino, m); ok {
		return destino, nil // já baixado numa volta anterior
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.Instalador, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "LMA-Transmissor")
	resp, err := cli.Do(req)
	if err != nil {
		return "", &falhaDeRede{err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", &falhaDeRede{fmt.Errorf("instalador: resposta %d", resp.StatusCode)}
	}
	tmp := destino + ".baixando"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, m.Tamanho+1))
	f.Close()
	if err != nil {
		err = &falhaDeRede{fmt.Errorf("instalador: %w", err)} // conexão caiu no meio: tenta de novo
	}
	if err == nil && n != m.Tamanho {
		err = fmt.Errorf("instalador com tamanho errado (%d, esperado %d)", n, m.Tamanho)
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != strings.ToLower(m.Sha256) {
		err = errors.New("instalador com soma errada: descartado")
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, destino); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return destino, nil
}

func somaConfere(p string, m *Manifesto) (bool, error) {
	f, err := os.Open(p)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, tamanhoMax+1))
	if err != nil {
		return false, err
	}
	return n == m.Tamanho && hex.EncodeToString(h.Sum(nil)) == strings.ToLower(m.Sha256), nil
}

// ---------- memória das tentativas ----------

type memoria struct {
	Falhas            map[string]time.Time `json:"falhas"`                       // versão → quando falhou
	UltimaConferencia time.Time            `json:"ultima_conferencia,omitempty"` // último manifesto lido (0.2.1)
}

func arqMemoria(pasta string) string { return filepath.Join(pasta, "estado.json") }

func lerMemoria(pasta string) memoria {
	var m memoria
	if b, err := os.ReadFile(arqMemoria(pasta)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	if m.Falhas == nil {
		m.Falhas = map[string]time.Time{}
	}
	return m
}

func gravarMemoria(pasta string, m memoria) {
	b, _ := json.Marshal(m)
	_ = os.MkdirAll(pasta, 0o700)
	tmp := arqMemoria(pasta) + ".novo"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, arqMemoria(pasta))
	}
}

// MarcarFalha: a versão não ligou; só tenta de novo depois das próximas 4h.
func MarcarFalha(pasta, versao string) { marcarFalhaEm(pasta, versao, time.Now()) }

func marcarFalhaEm(pasta, versao string, quando time.Time) {
	m := lerMemoria(pasta)
	m.Falhas[versao] = quando
	gravarMemoria(pasta, m)
}

func falhouRecente(pasta, versao string, agora time.Time) bool {
	t, ok := lerMemoria(pasta).Falhas[versao]
	return ok && (!t.Before(Ultimas4h(agora)) || agora.Sub(t) < time.Hour)
}

func marcarConferencia(pasta string, quando time.Time) {
	m := lerMemoria(pasta)
	m.UltimaConferencia = quando
	gravarMemoria(pasta, m)
}

// Devendo: não leu o manifesto desde as últimas 4h (PC desligado ou sem internet na hora marcada). Conferência
// guardada "no futuro" (relógio do PC corrigido para trás) também conta como devendo, para não travar.
func Devendo(pasta string, agora time.Time) bool {
	u := lerMemoria(pasta).UltimaConferencia
	return u.IsZero() || u.After(agora) || u.Before(Ultimas4h(agora))
}

// ---------- vigia ----------

// Vigia confere o manifesto de tempos em tempos e, quando é a hora, baixa e entrega ao ajudante.
type Vigia struct {
	Versao   string                                                       // versão que está rodando
	Pasta    string                                                       // onde guarda instalador e memória
	Slug     func() string                                                // rádio ativada neste PC
	Lancar   func(instalador string, m *Manifesto, exigirNoAr bool) error // liga o ajudante (que fecha este programa)
	Registro func(string)
	Cliente  *http.Client
	Agora    func() time.Time

	ultimoErro string
}

func (v *Vigia) log(s string) {
	if v.Registro != nil {
		v.Registro("atualização: " + s)
	}
}

// logErro não repete a mesma falha a cada tentativa (sem internet, a conferência insiste de 30 em 30 s).
func (v *Vigia) logErro(err error) {
	if s := err.Error(); s != v.ultimoErro {
		v.ultimoErro = s
		v.log(s)
	}
}

func (v *Vigia) agora() time.Time {
	if v.Agora != nil {
		return v.Agora()
	}
	return time.Now()
}

func (v *Vigia) endereco(teste bool) string {
	if teste {
		if u := os.Getenv("LMA_ATUALIZACAO_URL"); u != "" {
			return u
		}
	}
	return EnderecoAtual
}

// UmaVez faz uma conferência. Devolve true se entregou uma versão ao ajudante.
func (v *Vigia) UmaVez(ctx context.Context) bool {
	lancou, _ := v.umaVez(ctx, false)
	return lancou
}

// umaVez: lancou = entregou ao ajudante; insistir = deve a conferência das 4h e ela não fechou (sem internet ou
// download interrompido): tentar de novo logo. antesDeLigar = boot, com o motor ainda desligado.
func (v *Vigia) umaVez(ctx context.Context, antesDeLigar bool) (lancou, insistir bool) {
	chave, teste := chaveEmUso()
	if chave == nil {
		return false, false
	}
	agora := v.agora()
	devendo := Devendo(v.Pasta, agora)
	cli := v.Cliente
	if cli == nil {
		cli = &http.Client{Timeout: 2 * time.Minute}
	}
	cb, cancelar := context.WithTimeout(ctx, 15*time.Second)
	m, err := Buscar(cb, cli, v.endereco(teste), chave, teste)
	cancelar()
	if err != nil {
		v.logErro(err)
		var rede *falhaDeRede
		if errors.As(err, &rede) {
			return false, devendo // sem internet: continua devendo e insiste
		}
		marcarConferencia(v.Pasta, agora) // manifesto recusado pelo conteúdo: nada a instalar
		return false, false
	}
	v.ultimoErro = ""
	slug := ""
	if v.Slug != nil {
		slug = v.Slug()
	}
	if m == nil || !MaisNova(m.Versao, v.Versao) || !m.ValeParaRadio(slug) || falhouRecente(v.Pasta, m.Versao, agora) {
		marcarConferencia(v.Pasta, agora)
		return false, false
	}
	exigirNoAr := antesDeLigar
	switch {
	case m.Quando == "agora":
		v.log("versão " + m.Versao + " publicada para instalar agora")
	case devendo && agora.Hour() == 4 && !antesDeLigar:
		v.log("são 4h: instalando a versão " + m.Versao)
	case devendo:
		v.log("a rádio não atualizou às 4h (PC desligado ou sem internet): instalando a versão " + m.Versao + " agora")
		exigirNoAr = true // a nova tem de entrar no ar em 2 min, senão o ajudante devolve a anterior
	default:
		v.log("versão " + m.Versao + " disponível; instala às 4h")
		marcarConferencia(v.Pasta, agora)
		return false, false
	}
	v.log("baixando a versão " + m.Versao)
	inst, err := Baixar(ctx, cli, m, v.Pasta)
	if err != nil {
		v.log(err.Error())
		var rede *falhaDeRede
		if errors.As(err, &rede) {
			return false, devendo // a conexão caiu no download: continua devendo e insiste
		}
		MarcarFalha(v.Pasta, m.Versao) // arquivo publicado errado: não baixa de novo até as próximas 4h
		marcarConferencia(v.Pasta, agora)
		return false, false
	}
	marcarConferencia(v.Pasta, agora)
	v.log("versão " + m.Versao + " conferida (assinatura e soma); instalando")
	if err := v.Lancar(inst, m, exigirNoAr); err != nil {
		v.log("não consegui ligar o ajudante: " + err.Error())
		MarcarFalha(v.Pasta, m.Versao)
		return false, false
	}
	return true, false
}

// AntesDeLigar: no boot, quem deve a conferência das 4h confere antes de o motor ligar, por até limite (a rede
// pode demorar uns segundos depois do login). true = o ajudante assumiu; o motor não deve ligar.
func (v *Vigia) AntesDeLigar(ctx context.Context, limite time.Duration) bool {
	if k, _ := chaveEmUso(); k == nil || !Devendo(v.Pasta, v.agora()) {
		return false
	}
	v.log("a conferência das 4h ficou pendente; conferindo antes de entrar no ar")
	fim := time.Now().Add(limite)
	for {
		lancou, insistir := v.umaVez(ctx, true)
		if lancou || !insistir {
			return lancou
		}
		resta := time.Until(fim)
		if resta <= 0 {
			v.log("sem internet para conferir; ligando a rádio e conferindo de novo quando a internet voltar")
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(min(3*time.Second, resta)):
		}
	}
}

// proximaConferencia: de hora em hora, caindo em cima das 4h; devendo e sem internet, de 30 em 30 s.
func proximaConferencia(agora time.Time, intervalo time.Duration, insistir bool) time.Duration {
	if insistir && intervalo > 30*time.Second {
		return 30 * time.Second
	}
	if ate := Ultimas4h(agora).AddDate(0, 0, 1).Sub(agora) + 2*time.Second; ate < intervalo {
		return ate
	}
	return intervalo
}

// Rodar confere 20 s depois de ligar (5 s na esteira com LMA_ATUALIZACAO_AGORA=1) e depois de hora em hora, com
// uma conferência marcada para as 4h.
func (v *Vigia) Rodar(ctx context.Context) {
	_, teste := chaveEmUso()
	primeira, intervalo := 20*time.Second, time.Hour
	if teste && os.Getenv("LMA_ATUALIZACAO_AGORA") == "1" {
		primeira, intervalo = 5*time.Second, 15*time.Second
	}
	t := time.NewTimer(primeira)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		lancou, insistir := v.umaVez(ctx, false)
		if lancou {
			return // o ajudante vai fechar este programa
		}
		t.Reset(proximaConferencia(time.Now(), intervalo, insistir))
	}
}
