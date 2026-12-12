package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"fyne.io/systray"
	"lmadigital.com.br/transmissor/atualizacao"
	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/envio"
	"lmadigital.com.br/transmissor/sistema"
)

// Atualização automática (desde a 0.2.0). O guardião confere a versão publicada (pacote atualizacao) e, quando é
// a hora, copia o próprio programa para a pasta de atualização e liga essa cópia, o "ajudante". O ajudante fica
// fora da pasta do programa: o instalador pode trocar o programa sem esbarrar nele.

func pastaAtualizacao() string { return filepath.Join(config.Pasta(), "atualizacao") }

// novaVigia: a vigia da atualização do guardião (só no Windows, onde há instalador).
func (g *guardiao) novaVigia() *atualizacao.Vigia {
	return &atualizacao.Vigia{
		Versao: envio.Versao,
		Pasta:  pastaAtualizacao(),
		Slug: func() string {
			if c, err := config.Carregar(g.caminho); err == nil && c != nil {
				return c.Slug
			}
			return ""
		},
		Lancar: func(inst string, m *atualizacao.Manifesto, exigirNoAr bool) error {
			return lancarAjudante(inst, m.Versao, exigirNoAr, g.registro)
		},
		Registro: g.registro,
	}
}

// ligarComAtualizacao: no boot, quem deve a conferência das 4h confere antes de o motor ligar (até 30 s, a rede pode
// demorar depois do login). Se o ajudante assumir, este programa sai na hora: o motor ainda não ligou, então o
// instalador não tem a quem pedir /api/sair, e o guardião aberto prenderia o lma-transmissor.exe (o instalador
// desistiria). O ajudante cuida do resto: deu certo, o instalador liga a versão nova; deu errado, ele devolve a
// anterior e religa a rádio.
func (g *guardiao) ligarComAtualizacao(abrirAgora bool) {
	v := g.novaVigia()
	if v.AntesDeLigar(context.Background(), 30*time.Second) {
		g.mu.Lock()
		g.saindo = true
		g.mu.Unlock()
		g.registro("guardião: o ajudante assumiu a atualização antes de ligar; saindo para o instalador trocar o programa")
		systray.Quit()
		return
	}
	go g.supervisionar(abrirAgora)
	v.Rodar(context.Background())
}

// lancarAjudante liga o ajudante solto deste programa.
func lancarAjudante(inst, versao string, exigirNoAr bool, registro func(string)) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	aj := filepath.Join(pastaAtualizacao(), "ajudante"+filepath.Ext(exe))
	if err := copiar(exe, aj); err != nil {
		return fmt.Errorf("copiar o ajudante: %w", err)
	}
	args := []string{"--aplicar-atualizacao", inst, "--para-versao", versao, "--app", exe}
	if exigirNoAr {
		args = append(args, "--exigir-no-ar")
	}
	c := exec.Command(aj, args...)
	c.Env = os.Environ()
	c.SysProcAttr = processoSolto()
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	registro(fmt.Sprintf("atualização: ajudante ligado para instalar a versão %s", versao))
	return nil
}

func copiar(de, para string) error {
	o, err := os.Open(de)
	if err != nil {
		return err
	}
	defer o.Close()
	if err := os.MkdirAll(filepath.Dir(para), 0o700); err != nil {
		return err
	}
	tmp := para + ".novo"
	d, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	_, err = io.Copy(d, o)
	if e := d.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	os.Remove(para)
	return os.Rename(tmp, para)
}

// aplicarAtualizacao: o ajudante. Guarda uma cópia do programa atual, roda o instalador em silêncio (ele fecha o
// transmissor de forma limpa, troca o programa e liga a versão nova) e confere a versão nova. Desde a 0.2.1, se a
// nova não responder, ou se a velha estava no ar e a nova não entrar no ar em 2 min, devolve a velha (regra do Lucas:
// a atualização não pode tirar a rádio do ar).
func aplicarAtualizacao(inst, versao, app string, exigirNoAr bool) int {
	registro := novoRegistro(false, "atualizacao")
	pasta := pastaAtualizacao()
	liberar, ok, err := sistema.Travar("ajudante", pasta)
	if err != nil || !ok {
		registro("ajudante: outro ajudante já está trabalhando")
		return 0
	}
	defer liberar()
	antes, _ := lerEstado()
	estavaNoAr := antes.Situacao == envio.NoAr
	cfg, _ := config.Carregar(config.Caminho())
	precisaNoAr := precisaFicarNoAr(estavaNoAr, exigirNoAr, cfg.Ativada())
	pastaApp := filepath.Dir(app)
	copia := filepath.Join(pasta, "anterior")
	if err := copiarPasta(pastaApp, copia); err != nil {
		registro("ajudante: não consegui guardar a versão atual; atualização adiada para depois das próximas 4h: " + err.Error())
		atualizacao.MarcarFalha(pasta, versao)
		return 1
	}
	registro(fmt.Sprintf("ajudante: instalando a versão %s (estava na %s, %s)", versao, envio.Versao, textoNoAr(estavaNoAr)))
	ctx, cancelar := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancelar()
	c := exec.CommandContext(ctx, inst, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/SP-",
		"/LOG="+filepath.Join(pasta, "instalador.log"))
	err = c.Run()
	codigo := -1
	if c.ProcessState != nil {
		codigo = c.ProcessState.ExitCode()
	}
	registro(fmt.Sprintf("ajudante: instalador terminou (código %d, %v)", codigo, err))
	respondeu, noAr := esperarVersaoNova(lerEstado, versao, precisaNoAr, 2*time.Minute, time.Second)
	if !deveVoltar(precisaNoAr, respondeu, noAr) {
		registro(fmt.Sprintf("ajudante: versão %s ligada (%s); atualização concluída", versao, textoNoAr(noAr)))
		os.Remove(inst)
		os.RemoveAll(copia)
		return 0
	}
	motivo := "não respondeu"
	if respondeu {
		motivo = "não entrou no ar"
	}
	atualizacao.MarcarFalha(pasta, versao)
	registro(fmt.Sprintf("ajudante: a versão %s %s em 2 min; voltando para a %s (nova tentativa depois das próximas 4h)", versao, motivo, envio.Versao))
	encerrarOutraCopia()
	if err := restaurarPasta(copia, pastaApp); err != nil {
		registro("ajudante: não consegui devolver a versão anterior: " + err.Error())
	} else {
		registro(fmt.Sprintf("ajudante: versão %s devolvida", envio.Versao))
	}
	religar(app, registro)
	return 1
}

// precisaFicarNoAr: a nova tem de entrar no ar em 2 min se a velha estava no ar, ou se a atualização veio no boot
// ou na volta da internet (exigir). Rádio não ativada nunca entra no ar: aí basta responder.
func precisaFicarNoAr(estavaNoAr, exigir, ativada bool) bool {
	return estavaNoAr || (exigir && ativada)
}

func textoNoAr(b bool) string {
	if b {
		return "no ar"
	}
	return "fora do ar"
}

// deveVoltar: volta sempre que a nova não respondeu; e, se a velha estava no ar, também quando a nova não entrou no
// ar. Se a velha já estava fora (internet caída), não volta só por isso.
func deveVoltar(estavaNoAr, respondeu, noAr bool) bool {
	return !respondeu || (estavaNoAr && !noAr)
}

// estadoAgora: o que o transmissor que está rodando responde em /api/estado.
type estadoAgora struct {
	Versao   string `json:"versao"`
	Situacao string `json:"situacao"`
}

// lerEstado: pergunta ao transmissor que está rodando (instancia.json traz a porta e a senha da janela).
func lerEstado() (estadoAgora, bool) {
	var e estadoAgora
	b, err := os.ReadFile(arqInstancia())
	var i instancia
	if err != nil || json.Unmarshal(b, &i) != nil || i.Porta == 0 {
		return e, false
	}
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/estado", i.Porta), nil)
	req.Header.Set("Authorization", "Bearer "+i.Token)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return e, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&e) != nil {
		return estadoAgora{}, false
	}
	return e, true
}

// esperarVersaoNova: até o limite, espera a versão nova responder; com precisaNoAr, espera também ela entrar no ar.
func esperarVersaoNova(ler func() (estadoAgora, bool), versao string, precisaNoAr bool, limite, passo time.Duration) (respondeu, noAr bool) {
	fim := time.Now().Add(limite)
	for time.Now().Before(fim) {
		time.Sleep(passo)
		e, ok := ler()
		if !ok || e.Versao != versao {
			continue
		}
		respondeu = true
		if e.Situacao == envio.NoAr {
			return true, true
		}
		if !precisaNoAr {
			return true, false
		}
	}
	return respondeu, false
}

// copiarPasta: cópia nova e completa de uma pasta (a de destino começa vazia).
func copiarPasta(de, para string) error {
	if err := os.RemoveAll(para); err != nil {
		return err
	}
	return filepath.WalkDir(de, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(de, p)
		if err != nil {
			return err
		}
		alvo := filepath.Join(para, rel)
		if d.IsDir() {
			return os.MkdirAll(alvo, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copiar(p, alvo)
	})
}

// restaurarPasta: devolve por cima do programa os arquivos guardados (o que a versão nova acrescentou fica, sem uso).
func restaurarPasta(copia, pastaApp string) error {
	var ultimo error
	for k := 0; k < 10; k++ { // o Windows pode demorar a soltar o arquivo do programa que acabou de fechar
		ultimo = filepath.WalkDir(copia, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(copia, p)
			if err != nil {
				return err
			}
			alvo := filepath.Join(pastaApp, rel)
			if d.IsDir() {
				return os.MkdirAll(alvo, 0o700)
			}
			return copiar(p, alvo)
		})
		if ultimo == nil {
			return nil
		}
		time.Sleep(time.Second)
	}
	return ultimo
}

// religar: liga o transmissor que estiver instalado, se nenhum estiver rodando (nunca abre janela à toa).
func religar(app string, registro func(string)) {
	liberar, ok, err := sistema.Travar("guardiao", config.Pasta())
	if err != nil || !ok {
		registro("ajudante: o transmissor já está rodando")
		return
	}
	liberar()
	c := exec.Command(app, "--inicio")
	c.SysProcAttr = processoSolto()
	if err := c.Start(); err != nil {
		registro("ajudante: não religuei o transmissor: " + err.Error())
		return
	}
	go c.Wait()
	registro("ajudante: transmissor religado")
}
