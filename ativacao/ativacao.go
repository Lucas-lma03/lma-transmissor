// Pacote ativacao: troca o código de ativação (gerado na Central da LMA) pelos dados de envio da rádio.
//
// Contrato com a Central (aba Central · Painel LMA):
//
//	POST https://painel.lmadigital.com.br/api/transmissor/ativar      (POST: o firewall da zona barra PUT)
//	Content-Type: application/json
//	{"codigo":"LMA-7K3P-Q9XD","aparelho":"PC-ESTUDIO","versao":"0.1.0","sistema":"windows"}
//
//	200 {"radio":"Rádio Exemplo","slug":"exemplo","host":"exemplo.streaming.lmadigital.com.br","porta":443,
//	     "montagem":"/stream","usuario":"source","senha":"…","ouvinte":"https://exemplo.aovivo.lmadigital.com.br/stream",
//	     "kbps":96,"taxa":44100}
//	400/404 código inválido · 410 já usado ou vencido · 429 tentativas demais · {"erro":"mensagem"} opcional
//
// O código vale uma vez e vence; a Central limita tentativas por IP. A senha só existe na resposta (HTTPS).
package ativacao

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lmadigital.com.br/transmissor/sistema"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// BasePadrao é o painel oficial (Central da LMA).
const BasePadrao = "https://painel.lmadigital.com.br"

// basePainel: a equipe pode apontar para a prévia do painel nos testes (variável LMA_PAINEL), mas só para um
// painel da LMA em https; qualquer outra coisa volta ao oficial.
func basePainel(env string) string {
	if env == "" {
		return BasePadrao
	}
	u, err := url.Parse(env)
	if err != nil || u.Scheme != "https" || u.Port() != "" || (u.Path != "" && u.Path != "/") ||
		!strings.HasSuffix(u.Hostname(), ".lmadigital.com.br") {
		return BasePadrao
	}
	return "https://" + u.Hostname()
}

func Base() string { return basePainel(os.Getenv("LMA_PAINEL")) }

// EnderecoAtivar e EnderecoRenovar: rotas do transmissor na Central (contrato com a aba Central · Painel LMA).
func EnderecoAtivar() string  { return Base() + "/api/transmissor/ativar" }
func EnderecoRenovar() string { return Base() + "/api/transmissor/renovar" }

// ErrAparelhoRecusado: a Central não reconhece mais este PC (desativado no painel ou ativado em outro PC).
var ErrAparelhoRecusado = errors.New("a LMA desativou este transmissor: peça um código novo")

type Pedido struct {
	Codigo   string `json:"codigo"`
	Aparelho string `json:"aparelho"`
	Versao   string `json:"versao"`
	Sistema  string `json:"sistema"`
}

type Resposta struct {
	Radio    string `json:"radio"`
	Slug     string `json:"slug"`
	Host     string `json:"host"`
	Porta    int    `json:"porta"`
	Montagem string `json:"montagem"`
	Usuario  string `json:"usuario"`
	Senha    string `json:"senha"`
	Ouvinte  string `json:"ouvinte"`
	Kbps     int    `json:"kbps"`
	Taxa     int    `json:"taxa"`
	// AparelhoToken (desde a 0.2.0): credencial deste PC na Central. Com ela o transmissor pega sozinho a senha
	// nova depois de um "Trocar senha" no painel, sem código. Vem só na ativação.
	AparelhoToken string `json:"aparelho_token,omitempty"`
}

// PedidoRenovar: o transmissor pede a senha atual da rádio (depois de uma recusa 401) ou só avisa que está vivo.
type PedidoRenovar struct {
	Token    string         `json:"token"`
	Aparelho string         `json:"aparelho"`
	Versao   string         `json:"versao"`
	Sistema  string         `json:"sistema"`
	Saude    *sistema.Saude `json:"saude,omitempty"` // desde a 0.2.1: o PC volta sozinho depois de queda?
}

func tokenValido(t string) bool {
	if len(t) < 40 || len(t) > 64 {
		return false
	}
	for _, r := range t {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// NormalizarCodigo: maiúsculas, sem espaços; só letras, números e hífen.
func NormalizarCodigo(s string) (string, error) {
	s = strings.ToUpper(strings.Join(strings.Fields(s), ""))
	if len(s) < 6 || len(s) > 40 {
		return "", errors.New("o código tem entre 6 e 40 letras e números")
	}
	for _, r := range s {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return "", errors.New("o código só tem letras, números e hífen")
		}
	}
	return s, nil
}

// SlugValido: nome curto da rádio no endereço (ex.: exemplo).
func SlugValido(s string) bool {
	if len(s) < 2 || len(s) > 40 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// Validar confere a resposta antes de gravar: o transmissor só manda áudio para o domínio da LMA.
func (r *Resposta) Validar() error {
	r.Radio = strings.TrimSpace(r.Radio)
	switch {
	case r.Radio == "" || utf8.RuneCountInString(r.Radio) > 80:
		return errors.New("nome da rádio inválido")
	case !SlugValido(r.Slug):
		return errors.New("identificação da rádio inválida")
	case r.Host != r.Slug+".streaming.lmadigital.com.br":
		return errors.New("endereço de envio fora da LMA Digital")
	case r.Porta < 1 || r.Porta > 65535:
		return errors.New("porta de envio inválida")
	case !strings.HasPrefix(r.Montagem, "/") || len(r.Montagem) > 64 || strings.ContainsAny(r.Montagem, " ?#\r\n"):
		return errors.New("montagem inválida")
	case r.Usuario == "" || len(r.Usuario) > 64 || strings.ContainsAny(r.Usuario, ":\r\n"):
		return errors.New("usuário de envio inválido")
	case r.Senha == "" || len(r.Senha) > 256 || strings.ContainsAny(r.Senha, "\r\n"):
		return errors.New("senha de envio inválida")
	case r.Kbps != 64 && r.Kbps != 96 && r.Kbps != 128:
		return errors.New("qualidade (kbps) inválida")
	case r.Taxa != 44100 && r.Taxa != 48000:
		return errors.New("taxa de amostragem inválida")
	}
	if r.AparelhoToken != "" && !tokenValido(r.AparelhoToken) {
		return errors.New("credencial do aparelho inválida")
	}
	u, err := url.Parse(r.Ouvinte)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".lmadigital.com.br") {
		return errors.New("endereço de ouvinte fora da LMA Digital")
	}
	return nil
}

// Ativar manda o código à Central e devolve os dados de envio já conferidos.
func Ativar(ctx context.Context, cliente *http.Client, endereco string, p Pedido) (*Resposta, error) {
	codigo, err := NormalizarCodigo(p.Codigo)
	if err != nil {
		return nil, err
	}
	p.Codigo = codigo
	corpo, _ := json.Marshal(p)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endereco, bytes.NewReader(corpo))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "LMA-Transmissor/"+p.Versao)
	if cliente == nil {
		cliente = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := cliente.Do(req)
	if err != nil {
		return nil, errors.New("sem internet, ou o painel da LMA não respondeu. Tente de novo em instantes")
	}
	defer resp.Body.Close()
	dados, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return nil, erroDaCentral(resp.StatusCode, dados)
	}
	var r Resposta
	if err := json.Unmarshal(dados, &r); err != nil {
		return nil, errors.New("o painel respondeu num formato inesperado. Avise a LMA")
	}
	if err := r.Validar(); err != nil {
		return nil, fmt.Errorf("o painel mandou dados que não passaram na conferência (%v). Avise a LMA", err)
	}
	return &r, nil
}

func erroDaCentral(status int, dados []byte) error {
	var e struct {
		Erro string `json:"erro"`
	}
	_ = json.Unmarshal(dados, &e)
	msg := strings.TrimSpace(e.Erro)
	if utf8.RuneCountInString(msg) > 200 || strings.ContainsAny(msg, "<>") {
		msg = ""
	}
	if msg != "" {
		return errors.New(msg)
	}
	switch {
	case status == 400 || status == 404:
		return errors.New("código não encontrado. Confira as letras e os números")
	case status == 410:
		return errors.New("este código já foi usado ou venceu. Peça um código novo à LMA Digital")
	case status == 429:
		return errors.New("muitas tentativas seguidas. Espere alguns minutos e tente de novo")
	case status >= 500:
		return errors.New("o painel da LMA está com problema agora. Tente de novo em instantes")
	default:
		return fmt.Errorf("o painel respondeu %d. Avise a LMA", status)
	}
}

// Renovar pede à Central a senha atual da rádio com a credencial deste PC. 401/403 = ErrAparelhoRecusado.
func Renovar(ctx context.Context, cliente *http.Client, endereco string, p PedidoRenovar) (*Resposta, error) {
	if !tokenValido(p.Token) {
		return nil, ErrAparelhoRecusado
	}
	corpo, _ := json.Marshal(p)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endereco, bytes.NewReader(corpo))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "LMA-Transmissor/"+p.Versao)
	if cliente == nil {
		cliente = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := cliente.Do(req)
	if err != nil {
		return nil, errors.New("o painel da LMA não respondeu")
	}
	defer resp.Body.Close()
	dados, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, ErrAparelhoRecusado
	case resp.StatusCode != http.StatusOK:
		return nil, erroDaCentral(resp.StatusCode, dados)
	}
	var r Resposta
	if err := json.Unmarshal(dados, &r); err != nil {
		return nil, errors.New("o painel respondeu num formato inesperado")
	}
	r.AparelhoToken = "" // a renovação nunca troca a credencial
	if err := r.Validar(); err != nil {
		return nil, fmt.Errorf("o painel mandou dados que não passaram na conferência (%v)", err)
	}
	return &r, nil
}
