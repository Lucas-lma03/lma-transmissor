package audio

// #include <stdlib.h>
import "C"
import "unsafe"

// liberarC devolve a memória C criada por malgo.DeviceID.Pointer (C.CBytes).
func liberarC(p unsafe.Pointer) { C.free(p) }
