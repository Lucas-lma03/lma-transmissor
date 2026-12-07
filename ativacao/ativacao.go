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
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Endereco é o endereço oficial da ativação na Central.
const Endereco = "https://painel.lmadigital.com.br/api/transmissor/ativar"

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
