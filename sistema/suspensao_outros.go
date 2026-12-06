//go:build !windows && !linux

package sistema

func ImpedirSuspensao(registro func(string)) (parar func()) { return func() {} }
