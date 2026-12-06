//go:build !windows

package sistema

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Travar garante uma cópia só por usuário (trava de arquivo na pasta do programa). ok=false: já existe outra.
func Travar(nome, pasta string) (liberar func(), ok bool, err error) {
	_ = os.MkdirAll(pasta, 0o700)
	f, err := os.OpenFile(filepath.Join(pasta, nome+".trava"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if err == unix.EWOULDBLOCK {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() { unix.Flock(int(f.Fd()), unix.LOCK_UN); f.Close() }, true, nil
}
