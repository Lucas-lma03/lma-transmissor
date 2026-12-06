//go:build !windows

package sistema

import "os/exec"

// Confirmar: no Linux usa o zenity ou o kdialog, se houver; sem eles, segue (o menu já avisa que tira do ar).
func Confirmar(titulo, texto string) bool {
	if p, err := exec.LookPath("zenity"); err == nil {
		return exec.Command(p, "--question", "--title="+titulo, "--text="+texto, "--ok-label=Sim", "--cancel-label=Não").Run() == nil
	}
	if p, err := exec.LookPath("kdialog"); err == nil {
		return exec.Command(p, "--title", titulo, "--yesno", texto).Run() == nil
	}
	return true
}

func AnexarConsole() {}
