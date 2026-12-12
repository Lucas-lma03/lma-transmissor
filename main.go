// LMA Transmissor: leva o áudio do PC da rádio ao LMA Digital Streaming.
//
// Uso normal (cliente): abrir o programa. Ele fica na bandeja (perto do relógio), abre a janela na primeira vez
// e transmite sempre, reconectando sozinho. Dois processos do mesmo programa:
//
//	guardião (sem argumentos ou --inicio): ícone da bandeja; liga o motor e o religa se ele cair.
//	motor (--motor): áudio → MP3 → envio, título, ouvintes e a janela (servida só para 127.0.0.1).
//	ajudante (--aplicar-atualizacao): cópia do programa que instala a versão nova sozinha (ajudante.go).
//
// Modos de teste (equipe LMA):
//
//	lma-transmissor --listar                         lista as entradas de áudio
//	lma-transmissor --sem-janela --config arq.json --senha-env VAR [--tom] [--duracao 60s] [--titulo-arquivo agora.txt]
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"lmadigital.com.br/transmissor/audio"
	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/envio"
	"lmadigital.com.br/transmissor/motor"
	"lmadigital.com.br/transmissor/sistema"
)

func main() {
	var (
		listar     = flag.Bool("listar", false, "lista as entradas de áudio e sai")
		semJanela  = flag.Bool("sem-janela", false, "roda sem bandeja e sem janela (testes e servidores)")
		modoMotor  = flag.Bool("motor", false, "uso interno: processo do motor (o guardião liga este)")
		inicio     = flag.Bool("inicio", false, "aberto junto com o Windows: não abre a janela se já estiver ativado")
		arqConfig  = flag.String("config", "", "arquivo de configuração (padrão: pasta do usuário)")
		senhaEnv   = flag.String("senha-env", "", "teste: lê a senha desta variável de ambiente (só na memória)")
		tom        = flag.Bool("tom", false, "teste: transmite um tom no lugar da entrada de áudio")
		duracao    = flag.Duration("duracao", 0, "teste: para depois deste tempo e imprime o resumo")
		arqTitulo  = flag.String("titulo-arquivo", "", "teste: arquivo de 'tocando agora'")
		mostrarVer = flag.Bool("versao", false, "mostra a versão e sai")
		encerrar   = flag.Bool("encerrar", false, "fecha o transmissor que estiver rodando (instalador e desinstalador)")
		aplicar    = flag.String("aplicar-atualizacao", "", "uso interno: o ajudante instala esta versão nova")
		paraVersao = flag.String("para-versao", "", "uso interno: versão que o ajudante está instalando")
		exigirNoAr = flag.Bool("exigir-no-ar", false, "uso interno do ajudante: a versão nova tem de entrar no ar em 2 min")
		appAtual   = flag.String("app", "", "uso interno: programa instalado (o ajudante religa se a versão nova falhar)")
	)
	flag.Parse()
	if *mostrarVer || *listar || *semJanela {
		sistema.AnexarConsole() // o .exe é de janela; nos modos de teste escreve no console de quem chamou
	}
	if *mostrarVer {
		fmt.Println("LMA Transmissor", envio.Versao)
		return
	}
	caminho := *arqConfig
	if caminho == "" {
		caminho = config.Caminho()
	}
	switch {
	case *encerrar:
		os.Exit(encerrarOutraCopia())
	case *aplicar != "":
		os.Exit(aplicarAtualizacao(*aplicar, *paraVersao, *appAtual, *exigirNoAr))
	case *modoMotor:
		os.Exit(rodarMotor(caminho))
	case *listar || *semJanela:
		os.Exit(rodarTeste(caminho, *listar, *senhaEnv, *tom, *duracao, *arqTitulo))
	default:
		if versaoQuebrada == "sim" {
			os.Exit(3) // variante da esteira: versão "ruim" que nunca liga (prova a volta para a anterior)
		}
		os.Exit(rodarGuardiao(caminho, *inicio))
	}
}

// versaoQuebrada: só nas variantes de teste da esteira (-X main.versaoQuebrada=sim). Nunca nas versões publicadas:
// a esteira de publicação confere que o programa publicado liga.
var versaoQuebrada string

// rodarTeste: modos de linha de comando da equipe (sem bandeja e sem janela).
func rodarTeste(caminho string, listar bool, senhaEnv string, tom bool, duracao time.Duration, arqTitulo string) int {
	registro := novoRegistro(true, "")
	ctxA, err := audio.NovoContexto(func(s string) { registro("miniaudio: " + s) })
	if err != nil {
		registro("não abri o sistema de áudio: " + err.Error())
		return 1
	}
	defer ctxA.Fechar()

	if listar {
		lista, err := ctxA.Listar()
		if err != nil {
			fmt.Println("erro:", err)
			return 1
		}
		for _, e := range lista {
			p := " "
			if e.Padrao {
				p = "*"
			}
			fmt.Printf("%s %-8s %s  [%s]\n", p, e.Tipo, e.Rotulo(), e.ID)
		}
		return 0
	}

	cfg, err := config.Carregar(caminho)
	if err != nil {
		registro("config ilegível (" + err.Error() + "): começando do zero")
		cfg = &config.Config{}
	}
	if senhaEnv != "" {
		if err := cfg.DefinirSenha(os.Getenv(senhaEnv)); err != nil {
			registro("senha: " + err.Error())
			return 1
		}
	}
	if arqTitulo != "" {
		cfg.ArquivoTitulo, _ = filepath.Abs(arqTitulo)
	}
	m := motor.Novo(caminho, cfg, ctxA)
	m.Registro = registro
	m.Tom = tom

	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt)
	defer parar()
	if duracao > 0 {
		var cancelar context.CancelFunc
		ctx, cancelar = context.WithTimeout(ctx, duracao)
		defer cancelar()
	}
	go func() { // a cada 10 s, uma linha de situação
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				e := m.Estado()
				registro(fmt.Sprintf("situação: %s · entrada ok=%v %d Hz · nível %.0f/%.0f dB · %d KB · título %q ok=%v",
					e.Situacao, e.EntradaOk, e.TaxaAparelho, e.NivelL, e.NivelR, e.Bytes/1024, e.Titulo, e.TituloOk))
			}
		}
	}()
	m.Rodar(ctx)
	if duracao > 0 {
		b, _ := json.MarshalIndent(m.Estado(), "", "  ")
		fmt.Println(string(b))
	}
	return 0
}
