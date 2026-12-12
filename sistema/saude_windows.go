//go:build windows

package sistema

import (
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const nomeInicio = "LMA Transmissor" // o mesmo nome do atalho e do valor Run do instalador

var procTick64 = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount64")

func SaudeAgora() Saude {
	s := Saude{HoraPC: time.Now().Format(time.RFC3339)}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`,
		registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		v, _, err := k.GetStringValue("AutoAdminLogon")
		s.LoginAutomatico = err == nil && v == "1"
		k.Close()
	}
	s.InicioComWindows = entradaRun() || atalhoInicializar()
	if r, _, _ := procTick64.Call(); r > 0 {
		s.WindowsLigadoHaS = int64(r / 1000)
	}
	return s
}

func entradaRun() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if _, _, err := k.GetStringValue(nomeInicio); err != nil {
		return false
	}
	return !desligadoNoWindows("Run", nomeInicio)
}

func atalhoInicializar() bool {
	p := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup`, nomeInicio+".lnk")
	if _, err := os.Stat(p); err != nil {
		return false
	}
	return !desligadoNoWindows("StartupFolder", nomeInicio+".lnk")
}

// desligadoNoWindows: em Configurações › Aplicativos › Inicialização o Windows guarda um byte por item; ímpar = desligado.
func desligadoNoWindows(grupo, nome string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\`+grupo, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	b, _, err := k.GetBinaryValue(nome)
	return err == nil && len(b) > 0 && b[0]%2 == 1
}
