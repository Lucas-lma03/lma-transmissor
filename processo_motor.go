package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"lmadigital.com.br/transmissor/audio"
	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/motor"
	"lmadigital.com.br/transmissor/sistema"
	"lmadigital.com.br/transmissor/tela"
)

// Códigos de saída do motor (o guardião decide o que fazer com cada um).
const (
	saidaPedida     = 0 // o usuário saiu: o guardião também sai
	saidaErro       = 1 // falha: o guardião religa
	saidaPortaOcupa = 4 // a porta da janela estava ocupada: o guardião sorteia outra e religa na hora
)

// rodarMotor: processo filho ligado pelo guardião (LMA_PORTA e LMA_TOKEN no ambiente).
func rodarMotor(caminho string) int {
	registro := novoRegistro(false, "transmissor")
	porta, _ := strconv.Atoi(os.Getenv("LMA_PORTA"))
	token := os.Getenv("LMA_TOKEN")
	if porta <= 0 || len(token) < 32 {
		registro("motor: aberto sem o guardião; abra o LMA Transmissor pelo atalho")
		return saidaPedida
	}

	// nunca dois motores transmitindo a mesma rádio (ex.: guardião fechado à força e aberto de novo)
	var liberar func()
	for {
		l, ok, err := sistema.Travar("motor", config.Pasta())
		if err != nil {
			registro("motor: trava: " + err.Error())
			return saidaErro
		}
		if ok {
			liberar = l
			break
		}
		registro("motor: outro motor ainda está rodando; esperando ele terminar")
		time.Sleep(3 * time.Second)
	}
	defer liberar()

	ctxA, err := audio.NovoContexto(func(s string) { registro("miniaudio: " + s) })
	if err != nil {
		registro("motor: não abri o sistema de áudio: " + err.Error())
		return saidaErro
	}
	defer ctxA.Fechar()

	cfg, err := config.Carregar(caminho)
	if err != nil {
		registro("motor: config ilegível (" + err.Error() + "): guardando cópia e começando do zero")
		_ = os.Rename(caminho, caminho+".ilegivel-"+time.Now().Format("20060102-150405"))
		cfg = &config.Config{}
	}
	m := motor.Novo(caminho, cfg, ctxA)
	m.Registro = registro
	m.Tom = os.Getenv("LMA_TESTE_TOM") == "1" // equipe LMA: testar a janela sem placa de som

	ctx, encerrar := signal.NotifyContext(context.Background(), os.Interrupt)
	defer encerrar()
	var pedida atomic.Bool
	srv := &tela.Servidor{Motor: m, Audio: ctxA, Token: token, Porta: porta, Registro: registro,
		PastaRegistros: filepath.Join(config.Pasta(), "registros"),
		Sair:           func() { pedida.Store(true); registro("motor: saída pedida na janela"); encerrar() }}

	erroTela := make(chan error, 1)
	go func() { erroTela <- srv.Rodar(ctx) }()
	select {
	case err := <-erroTela: // não abriu a porta
		registro(fmt.Sprintf("motor: janela não abriu na porta %d: %v", porta, err))
		return saidaPortaOcupa
	case <-time.After(300 * time.Millisecond):
	}

	pararSuspensao := sistema.ImpedirSuspensao(registro)
	defer pararSuspensao()
	registro(fmt.Sprintf("motor: ligado (janela em 127.0.0.1:%d)", porta))
	m.Rodar(ctx)
	if pedida.Load() {
		return saidaPedida
	}
	return saidaErro
}
