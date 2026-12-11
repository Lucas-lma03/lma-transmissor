package motor

import (
	"math"
	"testing"
)

func seno(n int, amp float32, taxa int) []float32 {
	b := make([]float32, n*2)
	for i := 0; i < n; i++ {
		v := amp * float32(math.Sin(2*math.Pi*440*float64(i)/float64(taxa)))
		b[2*i], b[2*i+1] = v, v
	}
	return b
}

func pico(b []float32) float32 {
	var p float32
	for _, v := range b {
		if a := abs32(v); a > p {
			p = a
		}
	}
	return p
}

// Ganho 0 dB e som abaixo do teto: o processador não toca em nada (transparente).
func TestVolumeTransparente(t *testing.T) {
	v := novoVolume(44100)
	b := seno(4410, 0.5, 44100)
	orig := append([]float32(nil), b...)
	v.processar(b, 0)
	for i := range b {
		if b[i] != orig[i] {
			t.Fatalf("amostra %d mudou: %v → %v", i, orig[i], b[i])
		}
	}
}

// +6 dB dobra a amplitude (rádio com som baixo).
func TestVolumeGanho(t *testing.T) {
	v := novoVolume(44100)
	b := seno(44100, 0.1, 44100)
	v.processar(b, 6.0206)
	if p := pico(b[len(b)/2:]); math.Abs(float64(p)-0.2) > 0.002 {
		t.Fatalf("pico com +6 dB = %.4f, esperado 0,2", p)
	}
}

// Som estourado ou ganho alto: a saída nunca passa do teto (-1 dBFS), sem estalo.
func TestVolumeLimitador(t *testing.T) {
	v := novoVolume(44100)
	for _, g := range []float64{0, 6, 12} {
		b := seno(44100, 1.0, 44100)
		v.processar(b, g)
		if p := pico(b); p > tetoLimitador+1e-6 {
			t.Fatalf("ganho %v dB: pico %.4f passou do teto %.4f", g, p, tetoLimitador)
		}
	}
}

// Depois de um trecho alto, o limitador solta devagar e volta a ser transparente.
func TestVolumeSolta(t *testing.T) {
	v := novoVolume(44100)
	alto := seno(4410, 1.0, 44100)
	v.processar(alto, 0)
	baixo := seno(44100, 0.3, 44100) // 1 s
	v.processar(baixo, 0)
	if p := pico(baixo[len(baixo)-4410:]); math.Abs(float64(p)-0.3) > 0.003 {
		t.Fatalf("1 s depois do trecho alto o pico ainda está %.4f (esperado 0,3)", p)
	}
	if r := v.reducaoDB(); r < -0.05 {
		t.Fatalf("redução ainda em %.2f dB depois de 1 s", r)
	}
}

// Troca de ganho sem degrau: a primeira amostra do bloco ainda sai com o ganho anterior.
func TestVolumeSemDegrau(t *testing.T) {
	v := novoVolume(44100)
	b := make([]float32, 2000)
	for i := range b {
		b[i] = 0.1
	}
	v.processar(b, 0)
	c := make([]float32, 2000)
	for i := range c {
		c[i] = 0.1
	}
	v.processar(c, 12)
	if c[0] > 0.1001 {
		t.Fatalf("degrau na troca de ganho: primeira amostra %.4f", c[0])
	}
	if f := c[len(c)-1]; math.Abs(float64(f)-0.1*math.Pow(10, 12.0/20)) > 0.002 {
		t.Fatalf("fim do bloco %.4f, esperado %.4f", f, 0.1*math.Pow(10, 12.0/20))
	}
}

// Entrada estourando (a mesa manda acima do máximo): o aviso acende, mesmo com o ganho baixo.
func TestEntradaEstourando(t *testing.T) {
	v := novoVolume(44100)
	b := seno(4410, 1.2, 44100) // amostras cortadas em 1,0 pela placa
	for i := range b {
		if b[i] > 1 {
			b[i] = 1
		} else if b[i] < -1 {
			b[i] = -1
		}
	}
	v.processar(b, -6)
	if !v.entradaEstourou() {
		t.Fatal("não percebeu a entrada estourando")
	}
	v2 := novoVolume(44100)
	v2.processar(seno(4410, 0.5, 44100), 0)
	if v2.entradaEstourou() {
		t.Fatal("acusou estouro num som limpo")
	}
}
