// Pacote titulo: lê o arquivo de "tocando agora" que o programa da rádio grava (ex.: agora.txt)
// e devolve o título limpo, em UTF-8.
//
// Programas de rádio gravam de jeitos diferentes: UTF-8 (com ou sem BOM), Windows-1252 ("ANSI" do Windows
// em português) ou UTF-16. Linhas separadas (artista numa, música na outra) viram "Artista - Música".
package titulo

import (
	"bytes"
	"os"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const maxBytes = 8 << 10 // arquivo de título nunca é grande; acima disso só lê o começo
const maxRunas = 250

// Normalizar transforma o conteúdo bruto do arquivo no título enviado.
func Normalizar(b []byte) string {
	if len(b) > maxBytes {
		b = b[:maxBytes]
	}
	var texto string
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		texto = string(b[3:])
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}):
		texto = deUTF16(b[2:], false)
	case bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		texto = deUTF16(b[2:], true)
	case utf8.Valid(b):
		texto = string(b)
	default:
		texto = deWindows1252(b)
	}
	var linhas []string
	for _, l := range strings.FieldsFunc(texto, func(r rune) bool { return r == '\n' || r == '\r' }) {
		l = strings.Join(strings.FieldsFunc(l, func(r rune) bool { return r == ' ' || r == '\t' || r < 32 || r == 0x7F || r == 0xA0 || r == 0xFEFF }), " ")
		if l != "" {
			linhas = append(linhas, l)
		}
	}
	t := strings.Join(linhas, " - ")
	if utf8.RuneCountInString(t) > maxRunas {
		r := []rune(t)
		t = strings.TrimSpace(string(r[:maxRunas]))
	}
	return t
}

func deUTF16(b []byte, bigEndian bool) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if bigEndian {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		} else {
			u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
		}
	}
	return string(utf16.Decode(u))
}

// tabela da Windows-1252 para 0x80–0x9F (o resto coincide com o Latin-1)
var cp1252 = [32]rune{
	0x20AC, 0xFFFD, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0xFFFD, 0x017D, 0xFFFD,
	0xFFFD, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0xFFFD, 0x017E, 0x0178,
}

func deWindows1252(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b) * 2)
	for _, c := range b {
		switch {
		case c < 0x80:
			sb.WriteByte(c)
		case c < 0xA0:
			if r := cp1252[c-0x80]; r != 0xFFFD {
				sb.WriteRune(r)
			}
		default:
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

// Leitor confere o arquivo de tempos em tempos e só relê quando ele muda (data ou tamanho).
// Só abrir quando muda é de propósito: muito programa de rádio grava esse arquivo sem compartilhar,
// e abrir a cada volta aumentaria a chance de esbarrar na gravação dele (o erro seria no PC do ar).
// Numa pasta da rede, o Windows guarda data e tamanho em cache por até 10 s: o nome novo pode
// aparecer até uns 10 s depois, sem perder a música.
type Leitor struct {
	Caminho  string
	mod      time.Time
	tamanho  int64
	atual    string
	lido     bool
	UltimoOk time.Time
	Erro     string
}

// Ler devolve o título atual e se ele mudou desde a última leitura.
// Arquivo sumido ou vazio por um instante (o programa da rádio regravando) não apaga o título anterior.
func (l *Leitor) Ler() (string, bool) {
	if l.Caminho == "" {
		return "", false
	}
	info, err := os.Stat(l.Caminho)
	if err != nil {
		l.Erro = "arquivo do título não encontrado"
		return l.atual, false
	}
	if l.lido && info.ModTime().Equal(l.mod) && info.Size() == l.tamanho {
		l.Erro = "" // voltou a enxergar o arquivo (rede de volta) e ele não mudou
		return l.atual, false
	}
	b, err := lerCompartilhado(l.Caminho)
	if err != nil {
		l.Erro = "não consegui ler o arquivo do título"
		return l.atual, false
	}
	l.mod, l.tamanho, l.lido = info.ModTime(), info.Size(), true
	l.Erro = ""
	l.UltimoOk = time.Now()
	t := Normalizar(b)
	if t == "" || t == l.atual {
		return l.atual, false
	}
	l.atual = t
	return t, true
}

// Trocar muda o arquivo vigiado e zera o estado.
func (l *Leitor) Trocar(caminho string) {
	*l = Leitor{Caminho: caminho}
}

func lerCompartilhado(caminho string) ([]byte, error) {
	f, err := abrirCompartilhado(caminho)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, maxBytes)
	n, err := f.Read(buf)
	if n == 0 && err != nil {
		return nil, err
	}
	return buf[:n], nil
}

// abrirCompartilhado: o Go abre no Windows com leitura e escrita compartilhadas, então o programa da rádio
// continua podendo regravar o arquivo enquanto lemos (e só seguramos o arquivo por um instante).
func abrirCompartilhado(caminho string) (*os.File, error) { return os.Open(caminho) }
