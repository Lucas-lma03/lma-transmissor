package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"fyne.io/systray"

	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/recursos"
	"lmadigital.com.br/transmissor/sistema"
)

// instancia: como achar a janela da cópia que já está rodando (arquivo 0600 na pasta do usuário).
type instancia struct {
	Porta int    `json:"porta"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

func arqInstancia() string { return filepath.Join(config.Pasta(), "instancia.json") }

// perfilJanela: perfil do Edge/Chrome só da janela do transmissor. Nome novo na 0.2.0 para valer o tamanho
// compacto (o perfil antigo guardava a janela alta da 0.1).
const perfilJanela = "janela-0.2"

type guardiao struct {
	caminho  string
	registro func(string)
	token    string

	mu       sync.Mutex
	porta    int
	filho    *exec.Cmd
	saindo   bool
	tomAtual string

	itemSituacao *systray.MenuItem
}

// rodarGuardiao: ícone da bandeja + supervisão do motor. Uma cópia só por usuário.
func rodarGuardiao(caminho string, inicio bool) int {
	registro := novoRegistro(false, "guardiao")
	liberar, ok, err := sistema.Travar("guardiao", config.Pasta())
	if err != nil {
		registro("guardião: trava: " + err.Error())
	}
	if !ok && err == nil {
		if inicio {
			return 0 // ligou com o Windows pelas duas entradas (atalho e registro Run): a segunda sai calada
		}
		abrirJanelaDaOutraCopia(registro) // clicou no atalho com o transmissor já rodando
		return 0
	}
	if liberar != nil {
		defer liberar()
	}
	anterior := sessaoAnterior()
	token := anterior.Token
	if !tokenDaSessaoValido(token) {
		token = senhaDaSessao()
	}
	g := &guardiao{caminho: caminho, registro: registro, token: token}
	if err := g.sortearPorta(anterior.Porta); err != nil {
		registro("guardião: sem porta livre para a janela: " + err.Error())
		return 1
	}
	registro(fmt.Sprintf("guardião: ligado (pid %d)", os.Getpid()))
	cfg, _ := config.Carregar(caminho)
	abrirAgora := !inicio || cfg == nil || !cfg.Ativada()

	systray.Run(func() { g.prontaBandeja(abrirAgora) }, func() {})
	os.Remove(arqInstancia())
	registro("guardião: encerrado")
	return 0
}

// sessaoAnterior: porta e senha da janela da última vez. Reusadas, a janela que estiver aberta continua funcionando
// depois de uma atualização ou de o transmissor ser religado (o arquivo fica na pasta do usuário, 0600, como a
// instancia.json; senha nova se o arquivo faltar ou estiver estranho).
func sessaoAnterior() instancia {
	var i instancia
	if b, err := os.ReadFile(arqSessao()); err == nil {
		_ = json.Unmarshal(b, &i)
	}
	return i
}

func arqSessao() string { return filepath.Join(config.Pasta(), "sessao.json") }

func tokenDaSessaoValido(t string) bool {
	if len(t) != 64 {
		return false
	}
	_, err := hex.DecodeString(t)
	return err == nil
}

func senhaDaSessao() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // sem aleatoriedade do sistema não há como proteger a janela
	}
	return hex.EncodeToString(b)
}

// sortearPorta: tenta a porta preferida (a da última vez); ocupada, sorteia outra.
func (g *guardiao) sortearPorta(preferida int) error {
	var ln net.Listener
	var err error
	if preferida >= 1024 && preferida <= 65535 {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferida))
	}
	if ln == nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return err
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	g.mu.Lock()
	g.porta = p
	g.mu.Unlock()
	b, _ := json.Marshal(instancia{Porta: p, Token: g.token, PID: os.Getpid()})
	_ = os.MkdirAll(config.Pasta(), 0o700)
	for _, arq := range []string{arqSessao(), arqInstancia()} {
		tmp := arq + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, arq); err != nil {
			return err
		}
	}
	return nil
}

func (g *guardiao) url(caminho string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return fmt.Sprintf("http://127.0.0.1:%d%s", g.porta, caminho)
}

func (g *guardiao) abrirJanela() {
	if err := sistema.AbrirJanela(g.url("/entrar?t="+g.token), filepath.Join(config.Pasta(), perfilJanela)); err != nil {
		g.registro("guardião: não abri a janela: " + err.Error())
	}
}

func abrirJanelaDaOutraCopia(registro func(string)) {
	b, err := os.ReadFile(arqInstancia())
	var i instancia
	if err == nil {
		err = json.Unmarshal(b, &i)
	}
	if err != nil || i.Porta == 0 {
		registro("guardião: já existe uma cópia rodando, mas não achei a janela dela")
		return
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/entrar?t=%s", i.Porta, i.Token)
	if err := sistema.AbrirJanela(url, filepath.Join(config.Pasta(), perfilJanela)); err != nil {
		registro("guardião: não abri a janela da outra cópia: " + err.Error())
	}
}

// ---------- bandeja ----------

func (g *guardiao) prontaBandeja(abrirAgora bool) {
	g.trocarIcone("alerta", "LMA Transmissor · ligando")
	abrir := systray.AddMenuItem("Abrir LMA Transmissor", "Mostra a janela do transmissor")
	g.itemSituacao = systray.AddMenuItem("Ligando…", "")
	g.itemSituacao.Disable()
	systray.AddSeparator()
	sair := systray.AddMenuItem("Sair (tira a rádio do ar)", "Encerra o transmissor")
	systray.SetOnTapped(g.abrirJanela) // clique no ícone abre a janela

	go func() {
		for {
			select {
			case <-abrir.ClickedCh:
				g.abrirJanela()
			case <-sair.ClickedCh:
				if sistema.Confirmar("LMA Transmissor", "Tirar a rádio do ar?\n\nOs ouvintes vão para a reserva até o transmissor ser aberto de novo.") {
					g.encerrar()
					return
				}
			}
		}
	}()
	if runtime.GOOS == "windows" {
		go g.ligarComAtualizacao(abrirAgora) // confere a atualização das 4h pendente antes de ligar o motor
	} else {
		go g.supervisionar(abrirAgora)
	}
	go g.acompanhar()
}

func (g *guardiao) trocarIcone(tom, dica string) {
	g.mu.Lock()
	mudou := tom != g.tomAtual
	g.tomAtual = tom
	g.mu.Unlock()
	if mudou {
		if runtime.GOOS == "windows" {
			// o systray grava o ícone no %TEMP% a cada troca; gravamos uma vez na pasta do programa
			if p := iconeNaPasta(tom); p != "" {
				_ = systray.SetIconFromFilePath(p)
			} else {
				systray.SetIcon(recursos.Bandeja(tom, "ico"))
			}
		} else {
			systray.SetIcon(recursos.Bandeja(tom, "png"))
		}
	}
	systray.SetTooltip(dica)
}

func iconeNaPasta(tom string) string {
	dados := recursos.Bandeja(tom, "ico")
	pasta := filepath.Join(config.Pasta(), "icones")
	p := filepath.Join(pasta, "bandeja-"+tom+".ico")
	if atual, err := os.ReadFile(p); err == nil && bytes.Equal(atual, dados) {
		return p
	}
	if os.MkdirAll(pasta, 0o700) != nil || os.WriteFile(p, dados, 0o600) != nil {
		return ""
	}
	return p
}

// acompanhar: lê a situação do motor a cada 2 s para o ícone e a dica da bandeja.
func (g *guardiao) acompanhar() {
	cliente := &http.Client{Timeout: 2 * time.Second}
	for {
		time.Sleep(2 * time.Second)
		req, _ := http.NewRequest(http.MethodGet, g.url("/api/estado"), nil)
		req.Header.Set("Authorization", "Bearer "+g.token)
		resp, err := cliente.Do(req)
		if err != nil {
			g.trocarIcone("alerta", "LMA Transmissor · ligando")
			g.itemSituacao.SetTitle("Ligando o transmissor…")
			continue
		}
		var e struct {
			Ativada  bool   `json:"ativada"`
			Radio    string `json:"radio"`
			Situacao string `json:"situacao"`
			Ouvintes int    `json:"ouvintes"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		resp.Body.Close()
		tom, texto := "erro", ""
		switch {
		case !e.Ativada:
			tom, texto = "alerta", "Falta ativar (abra a janela)"
		case e.Situacao == "no_ar":
			tom, texto = "ok", "No ar"
			if e.Ouvintes >= 0 {
				texto += fmt.Sprintf(" · %d ouvinte(s)", e.Ouvintes)
			}
		case e.Situacao == "conectando" || e.Situacao == "ocupada" || e.Situacao == "sem_audio":
			tom, texto = "alerta", map[string]string{"conectando": "Conectando…", "ocupada": "Rádio ocupada por outro transmissor", "sem_audio": "Sem som na entrada"}[e.Situacao]
		case e.Situacao == "senha_recusada":
			texto = "Senha recusada (abra a janela)"
		default:
			texto = "Sem conexão · tentando de novo"
		}
		nome := "LMA Transmissor"
		if e.Radio != "" {
			nome = e.Radio
		}
		g.trocarIcone(tom, nome+" · "+texto)
		g.itemSituacao.SetTitle(texto)
	}
}

// ---------- supervisão do motor ----------

func (g *guardiao) supervisionar(abrirAgora bool) {
	esperas := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second}
	falhas := 0
	primeira := true
	for {
		exe, err := os.Executable()
		if err != nil {
			g.registro("guardião: não achei o próprio programa: " + err.Error())
			time.Sleep(10 * time.Second)
			continue
		}
		c := exec.Command(exe, "--motor", "--config", g.caminho)
		g.mu.Lock()
		c.Env = append(os.Environ(), fmt.Sprintf("LMA_PORTA=%d", g.porta), "LMA_TOKEN="+g.token)
		g.mu.Unlock()
		inicio := time.Now()
		if err := c.Start(); err != nil {
			g.registro("guardião: não liguei o motor: " + err.Error())
			time.Sleep(5 * time.Second)
			continue
		}
		g.mu.Lock()
		g.filho = c
		g.mu.Unlock()
		if primeira && abrirAgora {
			go func() { esperarJanela(g); g.abrirJanela() }()
		}
		primeira = false

		err = c.Wait()
		codigo := c.ProcessState.ExitCode()
		g.mu.Lock()
		g.filho = nil
		saindo := g.saindo
		g.mu.Unlock()
		if saindo || codigo == saidaPedida {
			g.registro("guardião: motor encerrado a pedido")
			systray.Quit()
			return
		}
		if codigo == saidaPortaOcupa {
			g.registro("guardião: porta da janela ocupada; sorteando outra")
			_ = g.sortearPorta(0)
			continue
		}
		if time.Since(inicio) > time.Minute {
			falhas = 0
		}
		espera := esperas[min(falhas, len(esperas)-1)]
		falhas++
		g.registro(fmt.Sprintf("guardião: motor parou (código %d, %v); religando em %v", codigo, err, espera))
		time.Sleep(espera)
	}
}

func esperarJanela(g *guardiao) {
	for i := 0; i < 40; i++ {
		if c, err := net.DialTimeout("tcp", g.url("")[len("http://"):], 300*time.Millisecond); err == nil {
			c.Close()
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// encerrar: pede ao motor para sair (tira do ar de forma limpa); se não sair em 5 s, encerra à força.
func (g *guardiao) encerrar() {
	g.mu.Lock()
	g.saindo = true
	filho := g.filho
	g.mu.Unlock()
	g.registro("guardião: saída pedida na bandeja")
	if filho == nil {
		systray.Quit()
		return
	}
	ctx, cancelar := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelar()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, g.url("/api/sair"), bytes.NewReader([]byte("{}")))
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("X-LMA", "1")
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
	}
	go func() {
		time.Sleep(5 * time.Second)
		g.mu.Lock()
		f := g.filho
		g.mu.Unlock()
		if f != nil && f.Process != nil {
			g.registro("guardião: motor não saiu em 5 s; encerrando à força")
			if err := f.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				g.registro("guardião: " + err.Error())
			}
		}
	}()
}

// encerrarOutraCopia: o instalador chama antes de trocar o programa (atualização) e o desinstalador antes de
// remover. Pede saída limpa à cópia que estiver rodando e espera ela soltar a trava (até 15 s).
func encerrarOutraCopia() int {
	b, err := os.ReadFile(arqInstancia())
	var i instancia
	if err == nil {
		err = json.Unmarshal(b, &i)
	}
	if err == nil && i.Porta > 0 {
		req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/sair", i.Porta), bytes.NewReader([]byte("{}")))
		req.Header.Set("Authorization", "Bearer "+i.Token)
		req.Header.Set("X-LMA", "1")
		req.Header.Set("Content-Type", "application/json")
		if resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req); err == nil {
			resp.Body.Close()
		}
	}
	for k := 0; k < 60; k++ {
		liberar, ok, err := sistema.Travar("guardiao", config.Pasta())
		if err == nil && ok {
			liberar()
			return 0
		}
		time.Sleep(250 * time.Millisecond)
	}
	return 1
}
