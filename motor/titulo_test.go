package motor

import (
	"os"
	"path/filepath"
	"testing"

	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/titulo"
)

// Rede caiu por um instante e voltou com a mesma música: o aviso de erro não pode ficar preso na tela.
func TestErroDoArquivoSomeQuandoALeituraVolta(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "agora.txt")
	os.WriteFile(f, []byte("Artista - Musica"), 0o644)
	m := Novo(filepath.Join(d, "config.json"), &config.Config{ArquivoTitulo: f}, nil)
	var l titulo.Leitor
	l.Trocar(f)
	if m.atualizarTitulo(&l); m.Estado().TituloErro != "" {
		t.Fatalf("erro sem motivo: %q", m.Estado().TituloErro)
	}
	os.Rename(f, f+".fora") // rede fora: arquivo some
	if m.atualizarTitulo(&l); m.Estado().TituloErro == "" {
		t.Fatal("arquivo sumiu e a tela não avisou")
	}
	os.Rename(f+".fora", f) // rede voltou, mesma música
	if tt := m.atualizarTitulo(&l); tt != "Artista - Musica" {
		t.Fatalf("título errado: %q", tt)
	}
	if e := m.Estado().TituloErro; e != "" {
		t.Fatalf("aviso ficou preso depois de a leitura voltar: %q", e)
	}
}
