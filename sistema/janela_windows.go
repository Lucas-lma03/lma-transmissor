package sistema

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// AbrirJanela abre a tela no Edge (vem no Windows 11) em modo aplicativo; sem Edge, tenta o Chrome; por último,
// o navegador padrão.
func AbrirJanela(url, perfil string) error {
	for _, p := range candidatos() {
		if existe(p) {
			if err := iniciar(p, argsJanela(url, perfil)...); err == nil {
				return nil
			}
		}
	}
	return shell(url)
}

func candidatos() []string {
	var c []string
	for _, exe := range []string{"msedge.exe", "chrome.exe"} {
		for _, raiz := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			if k, err := registry.OpenKey(raiz, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.QUERY_VALUE); err == nil {
				if v, _, err := k.GetStringValue(""); err == nil && v != "" {
					c = append(c, v)
				}
				k.Close()
			}
		}
		pasta := map[string]string{"msedge.exe": `Microsoft\Edge\Application`, "chrome.exe": `Google\Chrome\Application`}[exe]
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if r := os.Getenv(env); r != "" {
				c = append(c, filepath.Join(r, pasta, exe))
			}
		}
	}
	return c
}

// AbrirPasta abre a pasta no Explorador de Arquivos.
func AbrirPasta(p string) error { return shell(p) }

func shell(alvo string) error {
	verbo, _ := windows.UTF16PtrFromString("open")
	a, err := windows.UTF16PtrFromString(alvo)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verbo, a, nil, nil, windows.SW_SHOWNORMAL)
}
