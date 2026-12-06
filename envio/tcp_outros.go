//go:build !linux && !windows

package envio

import "net"

// limitarRetransmissao: fora do Linux e do Windows (Mac, só para testes da equipe) fica o buffer pequeno
// com o prazo de escrita.
func limitarRetransmissao(c *net.TCPConn) {}
