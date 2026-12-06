package sistema

import (
	"os"

	"golang.org/x/sys/windows"
)

// Confirmar mostra uma pergunta Sim/Não do próprio Windows (padrão: Não).
func Confirmar(titulo, texto string) bool {
	t, _ := windows.UTF16PtrFromString(titulo)
	x, _ := windows.UTF16PtrFromString(texto)
	r, _ := windows.MessageBox(0, x, t, windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2|windows.MB_TOPMOST|windows.MB_SETFOREGROUND)
	return r == 6 // IDYES
}

// AnexarConsole: o programa é de janela (sem console); nos modos de teste, escreve no console de quem chamou.
func AnexarConsole() {
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 && h != windows.InvalidHandle {
		return // saída já redirecionada (arquivo ou pipe, ex.: testes automáticos): escreve nela
	}
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := proc.Call(uintptr(^uint32(0))); r == 0 { // ATTACH_PARENT_PROCESS
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
}
