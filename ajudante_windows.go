package main

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// processoSolto: o ajudante e o transmissor religado não dependem de quem os ligou (o guardião vai fechar).
func processoSolto() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
}
