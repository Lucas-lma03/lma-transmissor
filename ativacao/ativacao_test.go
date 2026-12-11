package ativacao

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func respostaBoa() Resposta {
	return Resposta{Radio: "Rádio Exemplo", Slug: "exemplo", Host: "exemplo.streaming.lmadigital.com.br", Porta: 443,
		Montagem: "/stream", Usuario: "source", Senha: "s3nh@", Ouvinte: "https://exemplo.aovivo.lmadigital.com.br/stream",
		Kbps: 96, Taxa: 44100}
}

func TestNormalizarCodigo(t *testing.T) {
	casos := map[string]string{"lma-7k3p-q9xd": "LMA-7K3P-Q9XD", " LMA 7K3P Q9XD ": "LMA7K3PQ9XD"}
	for ent, quer := range casos {
		if got, err := NormalizarCodigo(ent); err != nil || got != quer {
			t.Errorf("%q: %q %v", ent, got, err)
		}
	}
	for _, ruim := range []string{"", "abc", "LMA_7K3P", "LMA-7K3P-Q9XD<script>", strings.Repeat("A", 41)} {
		if _, err := NormalizarCodigo(ruim); err == nil {
			t.Errorf("%q deveria ser recusado", ruim)
		}
	}
}

func TestValidarSoAceitaDominioDaLMA(t *testing.T) {
	r := respostaBoa()
	if err := r.Validar(); err != nil {
		t.Fatalf("resposta boa recusada: %v", err)
	}
	ruins := map[string]func(*Resposta){
		"host de fora":        func(r *Resposta) { r.Host = "exemplo.streaming.evil.com" },
		"host de outra rádio": func(r *Resposta) { r.Host = "outra.streaming.lmadigital.com.br" },
		"ouvinte http":        func(r *Resposta) { r.Ouvinte = "http://exemplo.aovivo.lmadigital.com.br/stream" },
		"ouvinte de fora":     func(r *Resposta) { r.Ouvinte = "https://lmadigital.com.br.evil.com/stream" },
		"montagem sem barra":  func(r *Resposta) { r.Montagem = "stream" },
		"senha com quebra":    func(r *Resposta) { r.Senha = "a\r\nX-Inject: 1" },
		"kbps estranho":       func(r *Resposta) { r.Kbps = 320 },
		"slug com ponto":      func(r *Resposta) { r.Slug = "nova.fm"; r.Host = "nova.fm.streaming.lmadigital.com.br" },
		"sem nome":            func(r *Resposta) { r.Radio = "  " },
	}
	for nome, estragar := range ruins {
		r := respostaBoa()
		estragar(&r)
		if err := r.Validar(); err == nil {
			t.Errorf("%s: deveria ser recusado", nome)
		}
	}
}

func TestAtivarConversaComACentral(t *testing.T) {
	var recebido Pedido
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(405)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &recebido)
		switch recebido.Codigo {
		case "LMA-BOM-0001":
			json.NewEncoder(w).Encode(respostaBoa())
		case "LMA-USADO-01":
			w.WriteHeader(410)
		case "LMA-MSG-0001":
			w.WriteHeader(404)
			w.Write([]byte(`{"erro":"Código de outra rádio."}`))
		case "LMA-RUIM-001":
			r := respostaBoa()
			r.Host = "exemplo.evil.com"
			json.NewEncoder(w).Encode(r)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	p := Pedido{Codigo: "lma-bom-0001", Aparelho: "PC-ESTUDIO", Versao: "0.1.0", Sistema: "windows"}
	r, err := Ativar(ctx, srv.Client(), srv.URL, p)
	if err != nil || r.Host != "exemplo.streaming.lmadigital.com.br" || recebido.Codigo != "LMA-BOM-0001" || recebido.Aparelho != "PC-ESTUDIO" {
		t.Fatalf("ativação boa falhou: %+v %v (pedido %+v)", r, err, recebido)
	}
	for codigo, trecho := range map[string]string{"LMA-USADO-01": "já foi usado", "LMA-MSG-0001": "outra rádio", "LMA-NADA-001": "não encontrado", "LMA-RUIM-001": "conferência"} {
		p.Codigo = codigo
		if _, err := Ativar(ctx, srv.Client(), srv.URL, p); err == nil || !strings.Contains(err.Error(), trecho) {
			t.Errorf("%s: esperava erro com %q, veio %v", codigo, trecho, err)
		}
	}
}

const tokenBom = "Zm9vYmFyYmF6cXV4MTIzNDU2Nzg5MGFiY2RlZmdoaWpr" // 43 caracteres base64url

func TestValidarCredencialDoAparelho(t *testing.T) {
	r := respostaBoa()
	r.AparelhoToken = tokenBom
	if err := r.Validar(); err != nil {
		t.Fatalf("credencial boa recusada: %v", err)
	}
	for _, ruim := range []string{"curto", tokenBom + "\r\n", strings.Repeat("A", 200), "abc def ghi jkl mno pqr stu vwx yz0 123 456"} {
		r := respostaBoa()
		r.AparelhoToken = ruim
		if err := r.Validar(); err == nil {
			t.Errorf("credencial %q deveria ser recusada", ruim)
		}
	}
}

func TestRenovarConversaComACentral(t *testing.T) {
	var recebido PedidoRenovar
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/transmissor/renovar" {
			w.WriteHeader(405)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &recebido)
		switch recebido.Token {
		case tokenBom:
			res := respostaBoa()
			res.Senha = "senha-nova"
			json.NewEncoder(w).Encode(res)
		case "revogado-revogado-revogado-revogado-revog":
			w.WriteHeader(401)
			w.Write([]byte(`{"erro":"Aparelho desativado."}`))
		default:
			w.WriteHeader(429)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	p := PedidoRenovar{Token: tokenBom, Aparelho: "PC-ESTUDIO", Versao: "0.2.0", Sistema: "windows"}
	r, err := Renovar(ctx, srv.Client(), srv.URL+"/api/transmissor/renovar", p)
	if err != nil || r.Senha != "senha-nova" || recebido.Token != tokenBom || recebido.Versao != "0.2.0" {
		t.Fatalf("renovação boa falhou: %+v %v (pedido %+v)", r, err, recebido)
	}
	p.Token = "revogado-revogado-revogado-revogado-revog"
	if _, err := Renovar(ctx, srv.Client(), srv.URL+"/api/transmissor/renovar", p); !errors.Is(err, ErrAparelhoRecusado) {
		t.Fatalf("401 da Central deveria virar ErrAparelhoRecusado, veio %v", err)
	}
	p.Token = "outro-outro-outro-outro-outro-outro-outro"
	if _, err := Renovar(ctx, srv.Client(), srv.URL+"/api/transmissor/renovar", p); err == nil || errors.Is(err, ErrAparelhoRecusado) {
		t.Fatalf("429 deveria ser erro passageiro, veio %v", err)
	}
}

// O endereço do painel só muda para outro painel da LMA em https (prévia, nos testes da equipe).
func TestBasePainel(t *testing.T) {
	casos := map[string]string{
		"": BasePadrao,
		"https://painel-previa.lmadigital.com.br": "https://painel-previa.lmadigital.com.br",
		"http://painel-previa.lmadigital.com.br":  BasePadrao,
		"https://painel.evil.com":                 BasePadrao,
		"https://lmadigital.com.br.evil.com":      BasePadrao,
	}
	for env, quer := range casos {
		if got := basePainel(env); got != quer {
			t.Errorf("basePainel(%q) = %q, esperado %q", env, got, quer)
		}
	}
}
