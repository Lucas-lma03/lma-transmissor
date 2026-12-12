package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"lmadigital.com.br/transmissor/envio"
)

// Regra da 0.2.1 (pedido do Lucas): a atualização não pode tirar a rádio do ar. Se a versão velha estava no ar e a
// nova não entra no ar em 2 min, volta para a velha. Se a nova nem responde, volta sempre. Se a velha já estava fora
// do ar (internet caída de madrugada), não volta só por não estar no ar.
func TestDeveVoltar(t *testing.T) {
	casos := []struct {
		nome                        string
		estavaNoAr, respondeu, noAr bool
		voltar                      bool
	}{
		{"nova no ar", true, true, true, false},
		{"velha no ar e nova fora do ar", true, true, false, true},
		{"nova não respondeu", true, false, false, true},
		{"nova não respondeu e velha fora do ar", false, false, false, true},
		{"velha fora do ar e nova também", false, true, false, false},
		{"velha fora do ar e nova no ar", false, true, true, false},
	}
	for _, c := range casos {
		if got := deveVoltar(c.estavaNoAr, c.respondeu, c.noAr); got != c.voltar {
			t.Errorf("%s: deveVoltar = %v, queria %v", c.nome, got, c.voltar)
		}
	}
}

func TestEsperarVersaoNova(t *testing.T) {
	seq := func(estados ...estadoAgora) func() (estadoAgora, bool) {
		i := 0
		return func() (estadoAgora, bool) {
			if i >= len(estados) {
				return estados[len(estados)-1], true
			}
			e := estados[i]
			i++
			return e, e.Versao != ""
		}
	}
	velha := estadoAgora{Versao: "0.2.0", Situacao: envio.NoAr}
	subindo := estadoAgora{Versao: "0.2.1", Situacao: "conectando"}
	noAr := estadoAgora{Versao: "0.2.1", Situacao: envio.NoAr}
	nada := estadoAgora{}

	// precisa do ar: só conta quando a nova chega a "no ar"
	r, a := esperarVersaoNova(seq(velha, nada, subindo, subindo, noAr), "0.2.1", true, time.Second, time.Millisecond)
	if !r || !a {
		t.Fatalf("nova chegou ao ar: respondeu=%v noAr=%v", r, a)
	}
	// respondeu, mas nunca entrou no ar
	r, a = esperarVersaoNova(seq(subindo), "0.2.1", true, 30*time.Millisecond, time.Millisecond)
	if !r || a {
		t.Fatalf("nova fora do ar: respondeu=%v noAr=%v", r, a)
	}
	// nunca respondeu (ficou a velha ou nada)
	r, a = esperarVersaoNova(seq(velha, nada), "0.2.1", true, 30*time.Millisecond, time.Millisecond)
	if r || a {
		t.Fatalf("nova não respondeu: respondeu=%v noAr=%v", r, a)
	}
	// sem precisar do ar: basta responder
	r, _ = esperarVersaoNova(seq(nada, subindo), "0.2.1", false, time.Second, time.Millisecond)
	if !r {
		t.Fatal("sem precisar do ar, bastava responder")
	}
}

func TestCopiarPastaGuardaERestaura(t *testing.T) {
	base := t.TempDir()
	app := filepath.Join(base, "app")
	copia := filepath.Join(base, "atualizacao", "anterior")
	escrever := func(p, s string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	escrever(filepath.Join(app, "lma-transmissor.exe"), "velha")
	escrever(filepath.Join(app, "sub", "unins000.dat"), "dados velhos")
	escrever(filepath.Join(copia, "lixo-de-antes"), "x")

	if err := copiarPasta(app, copia); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(copia, "lixo-de-antes")); !os.IsNotExist(err) {
		t.Fatal("a cópia tem de começar vazia (sobrou arquivo de uma cópia antiga)")
	}
	// o instalador troca o programa pela versão nova
	escrever(filepath.Join(app, "lma-transmissor.exe"), "nova")
	escrever(filepath.Join(app, "sub", "unins000.dat"), "dados novos")

	if err := restaurarPasta(copia, app); err != nil {
		t.Fatal(err)
	}
	for p, quer := range map[string]string{"lma-transmissor.exe": "velha", filepath.Join("sub", "unins000.dat"): "dados velhos"} {
		b, err := os.ReadFile(filepath.Join(app, p))
		if err != nil || string(b) != quer {
			t.Fatalf("%s depois de restaurar = %q (%v), queria %q", p, b, err, quer)
		}
	}
}

// A nova tem de entrar no ar em 2 min quando a velha estava no ar, ou quando a atualização veio no boot / na volta
// da internet (exigir). Rádio não ativada nunca entra no ar: aí basta a nova responder.
func TestPrecisaFicarNoAr(t *testing.T) {
	casos := []struct {
		nome                        string
		estavaNoAr, exigir, ativada bool
		quer                        bool
	}{
		{"velha no ar", true, false, true, true},
		{"boot ou volta da internet, ativada", false, true, true, true},
		{"boot, rádio não ativada", false, true, false, false},
		{"4h com a velha fora do ar", false, false, true, false},
	}
	for _, c := range casos {
		if got := precisaFicarNoAr(c.estavaNoAr, c.exigir, c.ativada); got != c.quer {
			t.Errorf("%s: %v, queria %v", c.nome, got, c.quer)
		}
	}
}
