package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"lmadigital.com.br/transmissor/config"
)

// novoRegistro: sem janela escreve na tela; com janela, em <pasta>/registros/<nome>.log,
// trocando de arquivo a cada 2 MB e guardando os 3 últimos (para o suporte ver o que aconteceu).
// Guardião e motor usam arquivos separados (no Windows, um não renomeia o arquivo aberto pelo outro).
func novoRegistro(naTela bool, nome string) func(string) {
	var mu sync.Mutex
	if naTela {
		return func(s string) {
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().Format("15:04:05"), s)
		}
	}
	pasta := filepath.Join(config.Pasta(), "registros")
	_ = os.MkdirAll(pasta, 0o700)
	arq := filepath.Join(pasta, nome+".log")
	var f *os.File
	var tam int64
	abrir := func() {
		if f != nil {
			f.Close()
		}
		f, _ = os.OpenFile(arq, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if f != nil {
			if st, err := f.Stat(); err == nil {
				tam = st.Size()
			}
		}
	}
	abrir()
	return func(s string) {
		mu.Lock()
		defer mu.Unlock()
		if f == nil {
			return
		}
		if tam > 2<<20 {
			f.Close()
			f = nil
			os.Remove(arq + ".3")
			os.Rename(arq+".2", arq+".3")
			os.Rename(arq+".1", arq+".2")
			os.Rename(arq, arq+".1")
			abrir()
			if f == nil {
				return
			}
		}
		n, _ := fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), s)
		tam += int64(n)
	}
}
