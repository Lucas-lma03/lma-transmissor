package envio

import (
	"net"

	"golang.org/x/sys/windows"
)

// limitarRetransmissao: no Windows, TCP_MAXRT (segundos, desde o Vista) é o tempo máximo de retransmissão;
// passou disso sem confirmação do servidor, o Windows derruba a conexão e reconectamos na hora.
func limitarRetransmissao(c *net.TCPConn) {
	if rc, err := c.SyscallConn(); err == nil {
		_ = rc.Control(func(fd uintptr) {
			_ = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_TCP, windows.TCP_MAXRT, int(semConfirmacao.Seconds()))
		})
	}
}
