package motor

import (
	"context"
	"math"
	"sync/atomic"
	"time"
)

// tom é a fonte de teste (--tom): 440 Hz na esquerda e 660 Hz na direita, a -12 dBFS, a 48 kHz,
// no ritmo do relógio (conta as amostras pelo tempo passado, então não atrasa nem adianta).
type tom struct {
	ch     chan []float32
	taxa   int
	cancel context.CancelFunc
	ultimo atomic.Int64
}

func novoTom(ctx context.Context) *tom {
	c, cancel := context.WithCancel(ctx)
	t := &tom{ch: make(chan []float32, 64), taxa: 48000, cancel: cancel}
	t.ultimo.Store(time.Now().UnixNano())
	go t.rodar(c)
	return t
}

func (t *tom) rodar(ctx context.Context) {
	inicio := time.Now()
	feitos := 0
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case agora := <-tick.C:
			alvo := int(agora.Sub(inicio).Seconds() * float64(t.taxa))
			n := alvo - feitos
			if n <= 0 {
				continue
			}
			b := make([]float32, n*2)
			for i := 0; i < n; i++ {
				s := float64(feitos+i) / float64(t.taxa)
				b[2*i] = float32(0.25 * math.Sin(2*math.Pi*440*s))
				b[2*i+1] = float32(0.25 * math.Sin(2*math.Pi*660*s))
			}
			feitos = alvo
			t.ultimo.Store(time.Now().UnixNano())
			select {
			case t.ch <- b:
			default:
			}
		}
	}
}

func (t *tom) Taxa() int { return t.taxa }
func (t *tom) Saudavel(lim time.Duration) bool {
	return time.Since(time.Unix(0, t.ultimo.Load())) < lim
}
func (t *tom) Fechar()                  { t.cancel() }
func (t *tom) blocos() <-chan []float32 { return t.ch }
