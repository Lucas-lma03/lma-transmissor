// Pacote mp3: codificador MP3 (LAME 3.100, LGPL, compilado de terceiros/lame-3.100.tar.gz).
// Recebe áudio float32 intercalado (estéreo, -1..1) na taxa do aparelho e entrega quadros MP3 CBR
// na taxa de saída (44,1 kHz); o próprio LAME faz a troca de taxa quando o aparelho usa outra (ex.: 48 kHz).
package mp3

/*
#cgo windows CFLAGS: -I${SRCDIR}/../terceiros/lame-windows/include
#cgo linux CFLAGS: -I${SRCDIR}/../terceiros/lame-linux/include
#cgo darwin CFLAGS: -I${SRCDIR}/../terceiros/lame-darwin/include
#cgo windows LDFLAGS: ${SRCDIR}/../terceiros/lame-windows/lib/libmp3lame.a
#cgo linux LDFLAGS: ${SRCDIR}/../terceiros/lame-linux/lib/libmp3lame.a -lm
#cgo darwin LDFLAGS: ${SRCDIR}/../terceiros/lame-darwin/lib/libmp3lame.a
#include <stdlib.h>
#include <lame/lame.h>

static lame_global_flags* lma_lame_abrir(int taxaEntrada, int taxaSaida, int kbps, int qualidade) {
	lame_global_flags* gf = lame_init();
	if (!gf) return NULL;
	lame_set_in_samplerate(gf, taxaEntrada);
	lame_set_num_channels(gf, 2);
	lame_set_out_samplerate(gf, taxaSaida);
	lame_set_VBR(gf, vbr_off);
	lame_set_brate(gf, kbps);
	lame_set_mode(gf, JOINT_STEREO);
	lame_set_quality(gf, qualidade);
	lame_set_bWriteVbrTag(gf, 0);
	lame_set_write_id3tag_automatic(gf, 0);
	if (lame_init_params(gf) < 0) { lame_close(gf); return NULL; }
	return gf;
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// Codificador guarda o estado do LAME. Não é seguro para uso em várias goroutines ao mesmo tempo.
type Codificador struct {
	gf          *C.lame_global_flags
	saida       []byte
	TaxaEntrada int
	TaxaSaida   int
	Kbps        int
}

// Novo abre o LAME. qualidade 2 = alta (padrão da casa); 0 = a melhor e mais lenta.
func Novo(taxaEntrada, taxaSaida, kbps int) (*Codificador, error) {
	if taxaEntrada < 8000 || taxaEntrada > 192000 {
		return nil, errors.New("taxa de entrada fora do esperado")
	}
	gf := C.lma_lame_abrir(C.int(taxaEntrada), C.int(taxaSaida), C.int(kbps), 2)
	if gf == nil {
		return nil, errors.New("o LAME recusou a configuração")
	}
	return &Codificador{gf: gf, TaxaEntrada: taxaEntrada, TaxaSaida: taxaSaida, Kbps: kbps}, nil
}

// Codificar recebe quadros estéreo intercalados (L, R, L, R...) e devolve os bytes MP3 prontos (pode ser vazio).
// O slice devolvido é reaproveitado na próxima chamada: copie se for guardar.
func (c *Codificador) Codificar(pcm []float32) ([]byte, error) {
	n := len(pcm) / 2
	if n == 0 {
		return nil, nil
	}
	precisa := n*5/4 + 7200
	if cap(c.saida) < precisa {
		c.saida = make([]byte, precisa)
	}
	c.saida = c.saida[:precisa]
	r := C.lame_encode_buffer_interleaved_ieee_float(c.gf, (*C.float)(unsafe.Pointer(&pcm[0])), C.int(n),
		(*C.uchar)(unsafe.Pointer(&c.saida[0])), C.int(precisa))
	if r < 0 {
		return nil, errors.New("erro do LAME ao codificar")
	}
	return c.saida[:int(r)], nil
}

// Fechar libera o LAME (o resto que estiver no buffer interno é descartado: no ao vivo não faz falta).
func (c *Codificador) Fechar() {
	if c.gf != nil {
		C.lame_close(c.gf)
		c.gf = nil
	}
}

// Versao devolve a versão do LAME embutido (aparece na tela "Sobre" e nas licenças).
func Versao() string { return C.GoString(C.get_lame_version()) }
