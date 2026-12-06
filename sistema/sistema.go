// Pacote sistema: o que muda entre Windows e Linux (abrir a janela, não deixar o PC dormir, instância única,
// confirmação de saída). Tudo com recursos do próprio sistema: nada a instalar e nada que antivírus estranhe
// (sem PowerShell, sem rundll32, sem registro de inicialização, sem código carregado na memória).
package sistema

import (
	"os"
	"os/exec"
)

// argsJanela: janela de aplicativo do Edge/Chrome, com perfil próprio (não mistura com o navegador da rádio).
func argsJanela(url, perfil string) []string {
	return []string{
		"--app=" + url,
		"--user-data-dir=" + perfil,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-features=Translate,msEdgeSidebarV2,msHubApps",
		"--window-size=500,860",
	}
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
