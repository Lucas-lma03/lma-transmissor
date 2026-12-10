package tela

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func listarPasta(t *testing.T, caminho string) (int, map[string]any) {
	t.Helper()
	s := &Servidor{}
	w := httptest.NewRecorder()
	s.pastas(w, httptest.NewRequest("GET", "/api/pastas?caminho="+url.QueryEscape(caminho), nil))
	var d map[string]any
	json.Unmarshal(w.Body.Bytes(), &d)
	return w.Code, d
}

// Quem digita o caminho do arquivo (e não da pasta) cai na pasta dele, com o arquivo à vista.
func TestPastasComCaminhoDeArquivoAbreAPastaDele(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "RDS.txt")
	os.WriteFile(f, []byte("Musica"), 0o644)
	codigo, r := listarPasta(t, f)
	if codigo != 200 {
		t.Fatalf("código %d: %v", codigo, r)
	}
	if r["caminho"] != d {
		t.Fatalf("abriu %v, esperava a pasta %s", r["caminho"], d)
	}
	// "Copiar como caminho" do Windows vem entre aspas
	if codigo, r = listarPasta(t, ` "`+f+`" `); codigo != 200 || r["caminho"] != d {
		t.Fatalf("caminho entre aspas: código %d, abriu %v", codigo, r["caminho"])
	}
}

// Pasta de outro computador fora do ar ou sem permissão: a mensagem diz o que conferir.
func TestPastasDeRedeDaDica(t *testing.T) {
	codigo, r := listarPasta(t, `\\PC-QUE-NAO-EXISTE-LMA\RDS`)
	if codigo != 400 {
		t.Fatalf("código %d: %v", codigo, r)
	}
	erro, _ := r["erro"].(string)
	if !strings.Contains(erro, "outro computador") || !strings.Contains(erro, "Lembrar minhas credenciais") {
		t.Fatalf("mensagem sem dica de rede: %q", erro)
	}
}
