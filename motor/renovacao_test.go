package motor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"lmadigital.com.br/transmissor/ativacao"
	"lmadigital.com.br/transmissor/config"
)

const tokenTeste = "dGVzdGUtdGVzdGUtdGVzdGUtdGVzdGUtdGVzdGUtdGVzdA"

func motorAtivado(t *testing.T, token string) *Motor {
	t.Helper()
	cfg := &config.Config{Radio: "Rádio Exemplo", Slug: "exemplo", Host: "exemplo.streaming.lmadigital.com.br", Porta: 443,
		Montagem: "/stream", Usuario: "source", Ouvinte: "https://exemplo.aovivo.lmadigital.com.br/stream", Kbps: 96, Taxa: 44100}
	if err := cfg.DefinirSenha("senha-velha"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.DefinirToken(token); err != nil {
		t.Fatal(err)
	}
	return Novo(filepath.Join(t.TempDir(), "config.json"), cfg, nil)
}

func centralFalsa(t *testing.T, mudar func(*ativacao.Resposta), status int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	n := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		var p ativacao.PedidoRenovar
		_ = json.NewDecoder(r.Body).Decode(&p)
		if p.Token != tokenTeste {
			w.WriteHeader(401)
			return
		}
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		res := ativacao.Resposta{Radio: "Rádio Exemplo", Slug: "exemplo", Host: "exemplo.streaming.lmadigital.com.br", Porta: 443,
			Montagem: "/stream", Usuario: "source", Senha: "senha-nova", Ouvinte: "https://exemplo.aovivo.lmadigital.com.br/stream",
			Kbps: 96, Taxa: 44100}
		if mudar != nil {
			mudar(&res)
		}
		json.NewEncoder(w).Encode(res)
	}))
	t.Cleanup(srv.Close)
	return srv, n
}

func senhaAtual(t *testing.T, m *Motor) string {
	c := m.Config()
	s, err := c.Senha()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Depois de um "Trocar senha" na Central o servidor recusa (401): o transmissor pega a senha nova sozinho.
func TestRenovaSenhaDepoisDaRecusa(t *testing.T) {
	srv, _ := centralFalsa(t, nil, 200)
	m := motorAtivado(t, tokenTeste)
	m.EnderecoRenovar = srv.URL
	m.renovar(context.Background(), true)
	if s := senhaAtual(t, m); s != "senha-nova" {
		t.Fatalf("senha depois da renovação = %q, esperado senha-nova", s)
	}
	if r := m.Estado().Renovacao; r != "" {
		t.Fatalf("situação da renovação ficou %q", r)
	}
}

// O "visto" a cada 6 h nunca troca uma senha que está funcionando, mesmo que a Central mande outra.
func TestVistoNaoTrocaSenhaQueFunciona(t *testing.T) {
	srv, n := centralFalsa(t, nil, 200)
	m := motorAtivado(t, tokenTeste)
	m.EnderecoRenovar = srv.URL
	m.renovar(context.Background(), false)
	if n.Load() != 1 {
		t.Fatalf("o visto não falou com a Central (%d pedidos)", n.Load())
	}
	if s := senhaAtual(t, m); s != "senha-velha" {
		t.Fatalf("o visto trocou a senha: %q", s)
	}
}

// Resposta de outra rádio não é aplicada.
func TestRenovacaoDeOutraRadioIgnorada(t *testing.T) {
	srv, _ := centralFalsa(t, func(r *ativacao.Resposta) { r.Slug, r.Host = "outra", "outra.streaming.lmadigital.com.br" }, 200)
	m := motorAtivado(t, tokenTeste)
	m.EnderecoRenovar = srv.URL
	m.renovar(context.Background(), true)
	if s := senhaAtual(t, m); s != "senha-velha" {
		t.Fatalf("aplicou senha de outra rádio: %q", s)
	}
}

// Aparelho desativado no painel: a janela avisa, e nada muda.
func TestAparelhoDesativado(t *testing.T) {
	srv, _ := centralFalsa(t, nil, 401)
	m := motorAtivado(t, tokenTeste)
	m.EnderecoRenovar = srv.URL
	m.renovar(context.Background(), true)
	if r := m.Estado().Renovacao; r != "recusado" {
		t.Fatalf("situação = %q, esperado recusado", r)
	}
	if s := senhaAtual(t, m); s != "senha-velha" {
		t.Fatalf("senha mudou: %q", s)
	}
}

// Ativado antes da 0.2.0 (sem credencial): não chama a Central.
func TestSemCredencialNaoChamaACentral(t *testing.T) {
	srv, n := centralFalsa(t, nil, 200)
	m := motorAtivado(t, "")
	m.EnderecoRenovar = srv.URL
	m.renovar(context.Background(), true)
	if n.Load() != 0 {
		t.Fatalf("chamou a Central sem credencial (%d pedidos)", n.Load())
	}
	if e := m.Estado(); e.SenhaAutomatica {
		t.Fatal("disse que a senha é automática sem credencial")
	}
}

// Desde a 0.2.1 o aviso leva o quadro "Volta sozinho" (contrato com a Central, 11/12/2026).
func TestVistoLevaASaude(t *testing.T) {
	var recebido ativacao.PedidoRenovar
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&recebido)
		w.WriteHeader(429)
	}))
	defer srv.Close()
	m := motorAtivado(t, tokenTeste)
	m.EnderecoRenovar = srv.URL
	m.renovar(context.Background(), false)
	if recebido.Saude == nil {
		t.Fatal("o aviso não levou a saúde do PC")
	}
	if _, err := time.Parse(time.RFC3339, recebido.Saude.HoraPC); err != nil {
		t.Fatalf("hora do PC fora do formato combinado: %q", recebido.Saude.HoraPC)
	}
}
