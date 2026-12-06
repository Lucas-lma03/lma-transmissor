//go:build !windows

package config

// Linux e Mac: o arquivo é gravado com permissão 0600 (só o usuário lê); a senha fica só em base64.
func proteger(b []byte) ([]byte, error)    { return append([]byte(nil), b...), nil }
func desproteger(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }
