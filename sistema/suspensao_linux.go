package sistema

import (
	"os"

	"github.com/godbus/dbus/v5"
)

// ImpedirSuspensao: pede ao systemd-logind para não suspender o PC enquanto o transmissor roda
// (o pedido vale enquanto o descritor devolvido ficar aberto). Sem logind, só registra.
func ImpedirSuspensao(registro func(string)) (parar func()) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		registro("suspensão: sem acesso ao logind (" + err.Error() + ")")
		return func() {}
	}
	var fd dbus.UnixFD
	err = conn.Object("org.freedesktop.login1", "/org/freedesktop/login1").
		Call("org.freedesktop.login1.Manager.Inhibit", 0, "sleep:idle", "LMA Transmissor", "Transmitindo a rádio ao vivo", "block").Store(&fd)
	if err != nil {
		registro("suspensão: o logind não aceitou (" + err.Error() + ")")
		conn.Close()
		return func() {}
	}
	f := os.NewFile(uintptr(fd), "inibir-suspensao")
	return func() { f.Close(); conn.Close() }
}
