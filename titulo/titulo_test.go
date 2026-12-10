package titulo

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNormalizar(t *testing.T) {
	casos := []struct {
		nome string
		in   []byte
		quer string
	}{
		{"utf8 simples", []byte("Zezé Di Camargo - É o Amor\r\n"), "Zezé Di Camargo - É o Amor"},
		{"utf8 com BOM", append([]byte{0xEF, 0xBB, 0xBF}, []byte("Canção – Goiás")...), "Canção – Goiás"},
		{"windows-1252 (ANSI)", []byte{'C', 'a', 'n', 0xE7, 0xE3, 'o', ' ', 0x96, ' ', 'G', 'o', 'i', 0xE1, 's'}, "Canção – Goiás"},
		{"utf16 LE com BOM", []byte{0xFF, 0xFE, 'S', 0, 0xE3, 0, 'o', 0, ' ', 0, 'J', 0, 'o', 0, 0xE3, 0, 'o', 0}, "São João"},
		{"utf16 BE com BOM", []byte{0xFE, 0xFF, 0, 'O', 0, 'k'}, "Ok"},
		{"duas linhas", []byte("Henrique e Juliano\nNamorando ou Não\n"), "Henrique e Juliano - Namorando ou Não"},
		{"espaços e controles", []byte("  Música\t\t  boa \x00\x07 "), "Música boa"},
		{"vazio", []byte("\r\n \n"), ""},
	}
	for _, c := range casos {
		if got := Normalizar(c.in); got != c.quer {
			t.Errorf("%s: %q, esperado %q", c.nome, got, c.quer)
		}
	}
	longo := make([]byte, 400)
	for i := range longo {
		longo[i] = 'a'
	}
	if got := Normalizar(longo); len([]rune(got)) != maxRunas {
		t.Errorf("título longo não foi cortado: %d", len([]rune(got)))
	}
}

func TestLeitorSoAvisaQuandoMuda(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "agora.txt")
	os.WriteFile(f, []byte("Música 1"), 0o644)
	var l Leitor
	l.Trocar(f)
	if tt, mudou := l.Ler(); !mudou || tt != "Música 1" {
		t.Fatalf("primeira leitura: %q %v", tt, mudou)
	}
	if _, mudou := l.Ler(); mudou {
		t.Fatal("avisou mudança sem o arquivo mudar")
	}
	time.Sleep(20 * time.Millisecond)
	os.WriteFile(f, []byte("Música 2 nova"), 0o644)
	if tt, mudou := l.Ler(); !mudou || tt != "Música 2 nova" {
		t.Fatalf("depois de mudar: %q %v", tt, mudou)
	}
	os.Remove(f) // programa regravando: some por um instante
	if tt, mudou := l.Ler(); mudou || tt != "Música 2 nova" {
		t.Fatalf("arquivo sumido apagou o título: %q %v", tt, mudou)
	}
	os.WriteFile(f, []byte(""), 0o644) // vazio por um instante
	if tt, mudou := l.Ler(); mudou || tt != "Música 2 nova" {
		t.Fatalf("arquivo vazio apagou o título: %q %v", tt, mudou)
	}
}

// Pasta da rede caiu por um instante e voltou com o mesmo arquivo: o aviso de erro tem de sumir,
// mesmo sem música nova (o arquivo não mudou, então nem é relido).
func TestLeitorLimpaOErroQuandoOArquivoVolta(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "agora.txt")
	os.WriteFile(f, []byte("Artista - Musica"), 0o644)
	var l Leitor
	l.Trocar(f)
	l.Ler()
	os.Rename(f, f+".fora") // rede fora
	if l.Ler(); l.Erro == "" {
		t.Fatal("arquivo sumiu e não avisou")
	}
	os.Rename(f+".fora", f) // rede de volta, mesmo arquivo
	if tt, mudou := l.Ler(); mudou || tt != "Artista - Musica" {
		t.Fatalf("título mudou sem motivo: %q %v", tt, mudou)
	}
	if l.Erro != "" {
		t.Fatalf("aviso ficou preso: %q", l.Erro)
	}
}
