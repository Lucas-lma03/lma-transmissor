package envio

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// servidorFalso imita o Icecast atrás da borda: responde 409 nas primeiras `recusas` conexões (a conexão velha
// ainda presa no servidor) e depois aceita o envio com 100 Continue.
func servidorFalso(t *testing.T, recusas int32) (host string, porta int, pedidos *atomic.Int32) {
	t.Helper()
	ts := httptest.NewUnstartedServer(nil)
	ts.StartTLS() // só para ganhar um certificado de teste
	cert := ts.TLS.Certificates[0]
	ts.Close()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	raiz := x509.NewCertPool()
	folha, _ := x509.ParseCertificate(cert.Certificate[0])
	raiz.AddCert(folha)
	antes := configTLS
	configTLS = func(h string) *tls.Config {
		return &tls.Config{RootCAs: raiz, ServerName: h, MinVersion: tls.VersionTLS12}
	}
	t.Cleanup(func() { configTLS = antes })

	pedidos = &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if strings.TrimSpace(l) == "" {
						break
					}
				}
				n := pedidos.Add(1)
				if n <= recusas {
					c.Write([]byte("HTTP/1.1 409 Conflict\r\nContent-Length: 0\r\n\r\n"))
					return
				}
				c.Write([]byte("HTTP/1.1 100 Continue\r\n\r\n"))
				buf := make([]byte, 4096)
				for {
					if _, err := r.Read(buf); err != nil {
						return
					}
				}
			}(c)
		}
	}()
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	porta, _ = strconv.Atoi(p)
	return h, porta, pedidos
}

// A rede da rádio trava, o transmissor reconecta e o servidor ainda segura a conexão velha por alguns segundos
// (409). Antes da 0.2.0 cada 409 custava 10 s de espera; agora tenta de novo a cada 1 s e entra no ar logo que
// o servidor solta a conexão velha.
func TestOcupadaVoltaRapido(t *testing.T) {
	host, porta, pedidos := servidorFalso(t, 3)
	e := Novo()
	e.TrocarDestino(Destino{Host: host, Porta: porta, Montagem: "/stream", Usuario: "source", Senha: "x", Kbps: 96, Taxa: 44100})
	ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelar()
	go func() { // áudio chegando o tempo todo
		for ctx.Err() == nil {
			e.Enviar([]byte{0xFF, 0xFB, 0x90, 0x00})
			time.Sleep(50 * time.Millisecond)
		}
	}()
	inicio := time.Now()
	go e.Rodar(ctx)
	for ctx.Err() == nil {
		s, _, _ := e.Situacao()
		if s == NoAr {
			break
		}
		if s == Ocupada || s == ErroServidor {
			t.Fatalf("mostrou %q ao cliente numa recusa passageira (409)", s)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s, _, _ := e.Situacao(); s != NoAr {
		t.Fatalf("não entrou no ar: %s", s)
	}
	if d := time.Since(inicio); d > 6*time.Second {
		t.Fatalf("demorou %v para voltar depois de 3 recusas 409 (esperado ~3 s)", d)
	}
	if n := pedidos.Load(); n != 4 {
		t.Fatalf("pedidos ao servidor = %d, esperado 4 (3 recusas + 1 aceito)", n)
	}
}

func TestEsperaOcupada(t *testing.T) {
	casos := []struct {
		passou  time.Duration
		espera  time.Duration
		mostrar bool
	}{
		{0, time.Second, false},
		{12 * time.Second, time.Second, false},
		{29 * time.Second, time.Second, false},
		{31 * time.Second, 5 * time.Second, true},
		{10 * time.Minute, 5 * time.Second, true},
	}
	for _, c := range casos {
		e, m := esperaOcupada(c.passou)
		if e != c.espera || m != c.mostrar {
			t.Errorf("esperaOcupada(%v) = %v, %v; esperado %v, %v", c.passou, e, m, c.espera, c.mostrar)
		}
	}
}
