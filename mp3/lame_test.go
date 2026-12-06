package mp3

import (
	"math"
	"os"
	"testing"
)

// tom gera segundos de um tom estéreo (L e R com frequências diferentes, para conferir que os canais não trocam).
func tom(taxa int, segundos float64, fL, fR float64) []float32 {
	n := int(float64(taxa) * segundos)
	pcm := make([]float32, n*2)
	for i := 0; i < n; i++ {
		t := float64(i) / float64(taxa)
		pcm[2*i] = float32(0.5 * math.Sin(2*math.Pi*fL*t))
		pcm[2*i+1] = float32(0.5 * math.Sin(2*math.Pi*fR*t))
	}
	return pcm
}

// cabecalho lê o primeiro quadro MP3: taxa de amostragem e taxa de bits (MPEG-1 Layer III).
func cabecalho(t *testing.T, b []byte) (taxa, kbps int) {
	t.Helper()
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		t.Fatalf("não começa com sincronismo de quadro MP3: % x", b[:min(4, len(b))])
	}
	if (b[1]>>3)&3 != 3 || (b[1]>>1)&3 != 1 {
		t.Fatalf("não é MPEG-1 Layer III: % x", b[:4])
	}
	kbpsTab := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	taxaTab := []int{44100, 48000, 32000}
	return taxaTab[(b[2]>>2)&3], kbpsTab[b[2]>>4]
}

func TestCodificaComTrocaDeTaxa(t *testing.T) {
	for _, entrada := range []int{48000, 44100} {
		c, err := Novo(entrada, 44100, 96)
		if err != nil {
			t.Fatal(err)
		}
		pcm := tom(entrada, 4, 440, 1000)
		var saida []byte
		// em pedaços de 10 ms, como chega do aparelho
		passo := entrada / 100 * 2
		for i := 0; i < len(pcm); i += passo {
			fim := min(i+passo, len(pcm))
			b, err := c.Codificar(pcm[i:fim])
			if err != nil {
				t.Fatal(err)
			}
			saida = append(saida, b...)
		}
		c.Fechar()
		taxa, kbps := cabecalho(t, saida)
		if taxa != 44100 || kbps != 96 {
			t.Fatalf("entrada %d: saiu %d Hz %d kbps, esperado 44100 Hz 96 kbps", entrada, taxa, kbps)
		}
		// 4 s a 96 kbps = 48000 bytes; o LAME segura ~1 quadro e meio no buffer.
		if len(saida) < 45000 || len(saida) > 49000 {
			t.Fatalf("entrada %d: %d bytes para 4 s a 96 kbps", entrada, len(saida))
		}
		if os.Getenv("MP3_SAIDA") != "" {
			os.WriteFile(os.Getenv("MP3_SAIDA")+"-"+itoa(entrada)+".mp3", saida, 0o644)
		}
	}
}

func TestRecusaTaxaAbsurda(t *testing.T) {
	if _, err := Novo(100, 44100, 96); err == nil {
		t.Fatal("aceitou taxa de entrada de 100 Hz")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
