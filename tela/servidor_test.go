package tela

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const tokenTeste = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func protegido() (http.Handler, *bool) {
	chegou := false
	s := &Servidor{Token: tokenTeste, Porta: 47001}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /entrar", s.entrar)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { chegou = true; ok(w) })
	return s.protecao(mux), &chegou
}

func pedir(h http.Handler, metodo, alvo string, mexer func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(metodo, alvo, strings.NewReader("{}"))
	r.Host = "127.0.0.1:47001"
	if mexer != nil {
		mexer(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func comSessao(r *http.Request) { r.AddCookie(&http.Cookie{Name: cookieNome, Value: tokenTeste}) }

func TestProtecaoDaJanela(t *testing.T) {
	h, chegou := protegido()
	casos := []struct {
		nome   string
		metodo string
		alvo   string
		mexer  func(*http.Request)
		status int
	}{
		{"sem sessão", "GET", "/api/estado", nil, 403},
		{"sessão errada", "GET", "/api/estado", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: cookieNome, Value: "x"}) }, 403},
		{"outro Host (DNS rebinding)", "GET", "/api/estado", func(r *http.Request) { comSessao(r); r.Host = "evil.com:47001" }, 421},
		{"localhost no lugar do IP", "GET", "/api/estado", func(r *http.Request) { comSessao(r); r.Host = "localhost:47001" }, 421},
		{"ação sem X-LMA", "POST", "/api/sair", func(r *http.Request) { comSessao(r) }, 403},
		{"ação de outro site", "POST", "/api/sair", func(r *http.Request) {
			comSessao(r)
			r.Header.Set("X-LMA", "1")
			r.Header.Set("Origin", "https://evil.com")
		}, 403},
		{"entrar com senha errada", "GET", "/entrar?t=errada", nil, 403},
	}
	for _, c := range casos {
		*chegou = false
		w := pedir(h, c.metodo, c.alvo, c.mexer)
		if w.Code != c.status || *chegou {
			t.Errorf("%s: status %d (queria %d), chegou ao handler=%v", c.nome, w.Code, c.status, *chegou)
		}
	}

	// caminhos certos
	if w := pedir(h, "GET", "/api/estado", comSessao); w.Code != 200 || !*chegou {
		t.Errorf("leitura com sessão: %d", w.Code)
	}
	*chegou = false
	if w := pedir(h, "POST", "/api/sair", func(r *http.Request) {
		comSessao(r)
		r.Header.Set("X-LMA", "1")
		r.Header.Set("Origin", "http://127.0.0.1:47001")
	}); w.Code != 200 || !*chegou {
		t.Errorf("ação certa: %d", w.Code)
	}
	if w := pedir(h, "GET", "/api/estado", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tokenTeste) }); w.Code != 200 {
		t.Errorf("guardião (Bearer): %d", w.Code)
	}
	w := pedir(h, "GET", "/entrar?t="+tokenTeste, nil)
	c := w.Result().Cookies()
	if w.Code != 303 || len(c) != 1 || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode || c[0].Value != tokenTeste {
		t.Errorf("entrar: %d %+v", w.Code, c)
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP fraca: %q", csp)
	}
}

func TestTokenVazioNuncaValida(t *testing.T) {
	if igual("", "") {
		t.Fatal("token vazio não pode abrir a janela")
	}
}
