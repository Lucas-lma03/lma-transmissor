package sistema

import (
	"runtime"

	"golang.org/x/sys/windows"
)

// ImpedirSuspensao: enquanto o transmissor roda, o Windows não entra em suspensão por inatividade
// (a tela pode apagar normalmente). SetThreadExecutionState vale para a thread que chamou, então uma
// goroutine fica presa a uma thread até o fim.
func ImpedirSuspensao(registro func(string)) (parar func()) {
	const esContinuous, esSystemRequired = 0x80000000, 0x00000001
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	fim := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if r, _, _ := proc.Call(uintptr(esContinuous | esSystemRequired)); r == 0 {
			registro("suspensão: o Windows não aceitou manter o PC acordado")
		}
		<-fim
		proc.Call(uintptr(esContinuous))
	}()
	return func() { close(fim) }
}
