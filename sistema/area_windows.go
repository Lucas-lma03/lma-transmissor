package sistema

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	procParametros   = user32.NewProc("SystemParametersInfoW")
	procDpiDoSistema = user32.NewProc("GetDpiForSystem")
)

// areaLivre: área de trabalho da tela principal (sem a barra de tarefas), convertida para pontos lógicos.
func areaLivre() (esq, topo, dir, baixo int, ok bool) {
	const spiGetWorkArea = 0x0030
	var r struct{ L, T, R, B int32 }
	if ret, _, _ := procParametros.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0); ret == 0 {
		return 0, 0, 0, 0, false
	}
	dpi := 96.0
	if procDpiDoSistema.Find() == nil {
		if d, _, _ := procDpiDoSistema.Call(); d >= 96 {
			dpi = float64(d)
		}
	}
	e := dpi / 96
	esq, topo, dir, baixo = int(float64(r.L)/e), int(float64(r.T)/e), int(float64(r.R)/e), int(float64(r.B)/e)
	return esq, topo, dir, baixo, dir-esq >= 640 && baixo-topo >= 400
}
