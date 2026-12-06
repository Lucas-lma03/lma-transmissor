//go:build !windows && !linux

package sistema

// Mac: só para a equipe testar.
func AbrirJanela(url, perfil string) error { return iniciar("open", url) }
func AbrirPasta(p string) error            { return iniciar("open", p) }
