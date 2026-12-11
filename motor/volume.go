package motor

import (
	"math"
	"time"
)

// tetoLimitador: -1 dBFS. Nada passa disso a caminho do MP3 (o codificador ainda cria picos entre amostras).
const tetoLimitador = float32(0.8913)

// Limites do ajuste de volume na janela.
const (
	GanhoMinDB = -20.0
	GanhoMaxDB = 20.0
)

// volume: ajuste de volume (ganho) e limitador de pico, antes do codificador.
//   - Ganho 0 dB e som abaixo do teto: não toca em nada.
//   - Ganho trocado na janela: muda suave ao longo do bloco (sem estalo).
//   - Limitador com ataque instantâneo (a saída nunca passa do teto) e soltura de ~80 ms.
//   - Estouro na entrada (a placa já recebe o som cortado, 3 amostras seguidas no máximo): só a mesa ou o
//     volume da entrada no Windows resolvem; a janela avisa.
type volume struct {
	ganho         float32 // linear, o último aplicado
	reducao       float32 // fator do limitador (1 = solto)
	soltura       float32
	ultimoEstouro time.Time
	seguidasL     int
	seguidasR     int
}

func novoVolume(taxa int) *volume {
	if taxa <= 0 {
		taxa = 44100
	}
	return &volume{ganho: 1, reducao: 1, soltura: float32(1 - math.Exp(-1/(float64(taxa)*0.08)))}
}

func linear(db float64) float32 {
	db = math.Max(GanhoMinDB, math.Min(GanhoMaxDB, db))
	return float32(math.Pow(10, db/20))
}

// processar aplica o ganho (em dB) e o limitador no bloco estéreo intercalado (no próprio bloco).
func (v *volume) processar(b []float32, ganhoDB float64) {
	quadros := len(b) / 2
	if quadros == 0 {
		return
	}
	g0, g1 := v.ganho, linear(ganhoDB)
	passo := (g1 - g0) / float32(quadros)
	estourou := false
	for i := 0; i < quadros; i++ {
		l, r := b[2*i], b[2*i+1]
		if abs32(l) >= 0.999 {
			v.seguidasL++
		} else {
			v.seguidasL = 0
		}
		if abs32(r) >= 0.999 {
			v.seguidasR++
		} else {
			v.seguidasR = 0
		}
		if v.seguidasL >= 3 || v.seguidasR >= 3 {
			estourou = true
		}
		g := g0
		if passo != 0 {
			g = g0 + passo*float32(i)
		}
		l, r = l*g, r*g
		p := abs32(l)
		if a := abs32(r); a > p {
			p = a
		}
		alvo := float32(1)
		if p > tetoLimitador {
			alvo = tetoLimitador / p
		}
		if alvo < v.reducao {
			v.reducao = alvo
		} else if v.reducao < 1 {
			v.reducao += (alvo - v.reducao) * v.soltura
			if v.reducao > 0.99999 && alvo == 1 {
				v.reducao = 1
			}
		}
		if v.reducao != 1 {
			l, r = l*v.reducao, r*v.reducao
		}
		b[2*i], b[2*i+1] = l, r
	}
	v.ganho = g1
	if estourou {
		v.ultimoEstouro = time.Now()
	}
}

// reducaoDB: quanto o limitador está baixando agora (0 = nada; -3 = 3 dB).
func (v *volume) reducaoDB() float64 {
	if v.reducao >= 1 {
		return 0
	}
	return 20 * math.Log10(float64(v.reducao))
}

// entradaEstourou: a entrada chegou cortada nos últimos 3 s.
func (v *volume) entradaEstourou() bool {
	return !v.ultimoEstouro.IsZero() && time.Since(v.ultimoEstouro) < 3*time.Second
}
