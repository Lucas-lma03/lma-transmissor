// Pacote sistema: o que muda entre Windows e Linux (abrir a janela, não deixar o PC dormir, instância única,
// confirmação de saída). Tudo com recursos do próprio sistema: nada a instalar e nada que antivírus estranhe
// (sem PowerShell, sem rundll32, sem registro de inicialização, sem código carregado na memória).
package sistema

import (
	"fmt"
	"os"
	"os/exec"
)

// Janela compacta (0.2.0): painel estreito no canto de baixo à direita, perto do relógio e do ícone da bandeja,
// sem cobrir o programa de automação da rádio. Em pontos lógicos (o Windows aplica a escala da tela).
const (
	larguraJanela = 420
	alturaMax     = 760
	alturaMin     = 520
	margemJanela  = 12
)

// Geometria calcula tamanho e posição a partir da área livre da tela (sem a barra de tarefas), em pontos lógicos.
func Geometria(esq, topo, dir, baixo int) (larg, alt, x, y int) {
	larg = larguraJanela
	alt = min(alturaMax, baixo-topo-2*margemJanela)
	alt = max(alt, alturaMin)
	x = max(esq, dir-larg-margemJanela)
	y = max(topo, baixo-alt-margemJanela)
	return
}

// argsJanela: janela de aplicativo do Edge/Chrome, com perfil próprio (não mistura com o navegador da rádio).
func argsJanela(url, perfil string) []string {
	a := []string{
		"--app=" + url,
		"--user-data-dir=" + perfil,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-features=Translate,msEdgeSidebarV2,msHubApps",
	}
	if esq, topo, dir, baixo, ok := areaLivre(); ok {
		larg, alt, x, y := Geometria(esq, topo, dir, baixo)
		a = append(a, fmt.Sprintf("--window-size=%d,%d", larg, alt), fmt.Sprintf("--window-position=%d,%d", x, y))
	} else {
		a = append(a, fmt.Sprintf("--window-size=%d,%d", larguraJanela, 720))
	}
	return a
}

func iniciar(prog string, args ...string) error {
	c := exec.Command(prog, args...)
	c.Stdin, c.Stdout, c.Stderr = nil, nil, nil
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait() // não deixa processo zumbi
	return nil
}

func existe(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
