package envio

import (
	"net"

	"golang.org/x/sys/unix"
)

// limitarRetransmissao: se o servidor passar este tempo sem confirmar o que mandamos (internet travada,
// modem reiniciando), o próprio Linux derruba a conexão (TCP_USER_TIMEOUT) e reconectamos na hora,
// em vez de o áudio ficar parado no buffer até a rede voltar.
func limitarRetransmissao(c *net.TCPConn) {
	if rc, err := c.SyscallConn(); err == nil {
		_ = rc.Control(func(fd uintptr) {
			_ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, int(semConfirmacao.Milliseconds()))
		})
	}
}
