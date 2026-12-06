package sistema

import "golang.org/x/sys/windows"

// Travar garante uma cópia só por usuário (mutex nomeado do Windows). ok=false: já existe outra rodando.
func Travar(nome, _ string) (liberar func(), ok bool, err error) {
	n, err := windows.UTF16PtrFromString(`Local\LMATransmissor-` + nome)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateMutex(nil, false, n)
	if err == windows.ERROR_ALREADY_EXISTS {
		windows.CloseHandle(h)
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return func() { windows.CloseHandle(h) }, true, nil
}
