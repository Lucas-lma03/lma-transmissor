// Pacote audio: captura do som do PC pela miniaudio (malgo, domínio público).
// Windows: WASAPI (entradas de gravação e "o que toca no PC", o loopback de cada saída).
// Linux: PulseAudio/PipeWire ou ALSA (os "Monitor of ..." já aparecem como entradas).
// O áudio sai sempre em float32 estéreo intercalado, na taxa nativa do aparelho.
package audio

import (
	"errors"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/gen2brain/malgo"
)

// Entrada é uma fonte de som que o cliente pode escolher.
type Entrada struct {
	Tipo   string `json:"tipo"` // "captura" (entrada de linha, microfone, mesa) ou "loopback" (o que toca numa saída do PC)
	ID     string `json:"id"`   // vazio = a entrada padrão do sistema
	Nome   string `json:"nome"`
	Padrao bool   `json:"padrao"`
}

// Rotulo é o nome que aparece na tela.
func (e Entrada) Rotulo() string {
	n := e.Nome
	if n == "" {
		n = "Entrada padrão do sistema"
	}
	if e.Tipo == "loopback" {
		return "O que toca no PC: " + n
	}
	return n
}

// Contexto abre a miniaudio uma vez para o programa todo.
type Contexto struct{ c *malgo.AllocatedContext }

func NovoContexto(registro func(string)) (*Contexto, error) {
	c, err := malgo.InitContext(nil, malgo.ContextConfig{}, func(msg string) {
		if registro != nil {
			registro(strings.TrimSpace(msg))
		}
	})
	if err != nil {
		return nil, err
	}
	return &Contexto{c: c}, nil
}

func (x *Contexto) Fechar() {
	if x != nil && x.c != nil {
		_ = x.c.Uninit()
		x.c.Free()
		x.c = nil
	}
}

// Listar devolve as entradas de gravação e, no Windows, o loopback de cada saída.
func (x *Contexto) Listar() ([]Entrada, error) {
	var lista []Entrada
	caps, err := x.c.Devices(malgo.Capture)
	if err != nil {
		return nil, err
	}
	for _, d := range caps {
		lista = append(lista, Entrada{Tipo: "captura", ID: d.ID.String(), Nome: d.Name(), Padrao: d.IsDefault != 0})
	}
	if runtime.GOOS == "windows" {
		if saidas, err := x.c.Devices(malgo.Playback); err == nil {
			for _, d := range saidas {
				lista = append(lista, Entrada{Tipo: "loopback", ID: d.ID.String(), Nome: d.Name(), Padrao: d.IsDefault != 0})
			}
		}
	}
	sort.SliceStable(lista, func(i, j int) bool {
		if lista[i].Tipo != lista[j].Tipo {
			return lista[i].Tipo == "captura"
		}
		return lista[i].Padrao && !lista[j].Padrao
	})
	return lista, nil
}

// Captura é um aparelho aberto. Os blocos chegam em Blocos (canal com folga; se o consumidor atrasar,
// o bloco é descartado para nunca travar a thread de áudio).
type Captura struct {
	dev        *malgo.Device
	idC        unsafe.Pointer
	Blocos     chan []float32
	taxa       uint32
	ultimoDado atomic.Int64
	parou      atomic.Bool
	descartes  atomic.Uint64
	mu         sync.Mutex
}

// Abrir liga o aparelho escolhido. Entrada com ID vazio = padrão do sistema (a miniaudio acompanha
// sozinha a troca de aparelho padrão no Windows).
func (x *Contexto) Abrir(e Entrada) (*Captura, error) {
	tipo := malgo.Capture
	if e.Tipo == "loopback" {
		if runtime.GOOS != "windows" {
			return nil, errors.New("loopback só existe no Windows")
		}
		tipo = malgo.Loopback
	}
	cfg := malgo.DefaultDeviceConfig(tipo)
	cfg.Capture.Format = malgo.FormatF32
	cfg.Capture.Channels = 2 // mono vira estéreo (os dois lados iguais)
	cfg.SampleRate = 0       // taxa nativa: quem troca a taxa é o LAME
	cfg.PeriodSizeInMilliseconds = 20
	c := &Captura{Blocos: make(chan []float32, 256)}
	if e.ID != "" {
		id, err := malgo.ParseDeviceID(e.ID)
		if err != nil {
			return nil, err
		}
		c.idC = id.Pointer() // memória C: liberada em Fechar
		cfg.Capture.DeviceID = c.idC
	}
	cb := malgo.DeviceCallbacks{
		Data: func(_, entrada []byte, quadros uint32) {
			n := int(quadros) * 2
			if len(entrada) < n*4 || n == 0 {
				return
			}
			bloco := make([]float32, n)
			copy(bloco, unsafe.Slice((*float32)(unsafe.Pointer(&entrada[0])), n))
			c.ultimoDado.Store(time.Now().UnixNano())
			select {
			case c.Blocos <- bloco:
			default:
				c.descartes.Add(1)
			}
		},
		Stop: func() { c.parou.Store(true) },
	}
	dev, err := malgo.InitDevice(x.c.Context, cfg, cb)
	if err != nil {
		c.liberarID()
		return nil, err
	}
	c.dev = dev
	c.taxa = dev.SampleRate()
	c.ultimoDado.Store(time.Now().UnixNano())
	if err := dev.Start(); err != nil {
		dev.Uninit()
		c.liberarID()
		return nil, err
	}
	return c, nil
}

// Taxa é a taxa de amostragem real do aparelho (ex.: 48000).
func (c *Captura) Taxa() int { return int(c.taxa) }

// Saudavel diz se o aparelho continua mandando som (falso se parou ou se ficou mudo de dados por mais de limite).
func (c *Captura) Saudavel(limite time.Duration) bool {
	if c.parou.Load() {
		return false
	}
	return time.Since(time.Unix(0, c.ultimoDado.Load())) < limite
}

// Descartes conta os blocos perdidos porque o consumidor atrasou (deve ficar em zero).
func (c *Captura) Descartes() uint64 { return c.descartes.Load() }

func (c *Captura) Fechar() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dev != nil {
		_ = c.dev.Stop()
		c.dev.Uninit()
		c.dev = nil
	}
	c.liberarID()
}

func (c *Captura) liberarID() {
	if c.idC != nil {
		liberarC(c.idC)
		c.idC = nil
	}
}
