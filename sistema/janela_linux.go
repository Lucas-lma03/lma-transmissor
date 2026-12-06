package sistema

import "os/exec"

// AbrirJanela abre a tela no Edge/Chrome/Chromium em modo aplicativo; sem nenhum deles, no navegador padrão.
func AbrirJanela(url, perfil string) error {
	for _, n := range []string{"microsoft-edge", "microsoft-edge-stable", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(n); err == nil {
			if err := iniciar(p, argsJanela(url, perfil)...); err == nil {
				return nil
			}
		}
	}
	return iniciar("xdg-open", url)
}

// AbrirPasta abre a pasta no gerenciador de arquivos.
func AbrirPasta(p string) error { return iniciar("xdg-open", p) }
