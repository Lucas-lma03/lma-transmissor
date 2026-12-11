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

	"lmadigital.com.br/transmissor/atualizacao"
	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/envio"
	"lmadigital.com.br/transmissor/sistema"
)

// Atualização automática (desde a 0.2.0). O guardião confere a versão publicada (pacote atualizacao) e, quando é
// a hora, copia o próprio programa para a pasta de atualização e liga essa cópia, o "ajudante". O ajudante fica
// fora da pasta do programa: o instalador pode trocar o programa sem esbarrar nele.

func pastaAtualizacao() string { return filepath.Join(config.Pasta(), "atualizacao") }

// vigiarAtualizacao: roda no guardião (só no Windows, onde há instalador).
func (g *guardiao) vigiarAtualizacao() {
	v := &atualizacao.Vigia{
		Versao: envio.Versao,
		Pasta:  pastaAtualizacao(),
		Slug: func() string {
			if c, err := config.Carregar(g.caminho); err == nil && c != nil {
				return c.Slug
			}
			return ""
		},
		Lancar:   func(inst string, m *atualizacao.Manifesto) error { return lancarAjudante(inst, m.Versao, g.registro) },
		Registro: g.registro,
	}
	v.Rodar(context.Background())
}

func lancarAjudante(inst, versao string, registro func(string)) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	aj := filepath.Join(pastaAtualizacao(), "ajudante"+filepath.Ext(exe))
	if err := copiar(exe, aj); err != nil {
		return fmt.Errorf("copiar o ajudante: %w", err)
	}
	c := exec.Command(aj, "--aplicar-atualizacao", inst, "--para-versao", versao, "--app", exe)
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

// aplicarAtualizacao: o ajudante. Roda o instalador em silêncio (ele fecha o transmissor de forma limpa, troca o
// programa e liga a versão nova), confere que a versão nova respondeu e, se não respondeu, religa a que ficou.
func aplicarAtualizacao(inst, versao, app string) int {
	registro := novoRegistro(false, "atualizacao")
	pasta := pastaAtualizacao()
	liberar, ok, err := sistema.Travar("ajudante", pasta)
	if err != nil || !ok {
		registro("ajudante: outro ajudante já está trabalhando")
		return 0
	}
	defer liberar()
	registro(fmt.Sprintf("ajudante: instalando a versão %s (estava na %s)", versao, envio.Versao))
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
	if versaoNoAr(versao, 2*time.Minute) {
		registro(fmt.Sprintf("ajudante: versão %s ligada; atualização concluída", versao))
		os.Remove(inst)
		return 0
	}
	registro(fmt.Sprintf("ajudante: a versão %s não respondeu; religando o transmissor (nova tentativa só em 24 h)", versao))
	atualizacao.MarcarFalha(pasta, versao)
	religar(app, registro)
	return 1
}

// versaoNoAr: espera o guardião novo gravar instancia.json e o motor responder com a versão certa.
func versaoNoAr(versao string, limite time.Duration) bool {
	cli := &http.Client{Timeout: 2 * time.Second}
	fim := time.Now().Add(limite)
	for time.Now().Before(fim) {
		time.Sleep(time.Second)
		b, err := os.ReadFile(arqInstancia())
		var i instancia
		if err != nil || json.Unmarshal(b, &i) != nil || i.Porta == 0 {
			continue
		}
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/estado", i.Porta), nil)
		req.Header.Set("Authorization", "Bearer "+i.Token)
		resp, err := cli.Do(req)
		if err != nil {
			continue
		}
		var e struct {
			Versao string `json:"versao"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		resp.Body.Close()
		if e.Versao == versao {
			return true
		}
	}
	return false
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
