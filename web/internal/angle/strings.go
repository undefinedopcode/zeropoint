//go:build linux

package angle

/*
#include <stdlib.h>
*/
import "C"

import "unsafe"

// ShaderSourceString sets a shader's source (glShaderSource takes an
// array of C strings, which Go memory can't be).
func ShaderSourceString(shader uint32, src string) {
	cs := C.CString(src)
	defer C.free(unsafe.Pointer(cs))
	p := (*unsafe.Pointer)(C.malloc(C.size_t(unsafe.Sizeof(uintptr(0)))))
	defer C.free(unsafe.Pointer(p))
	*p = unsafe.Pointer(cs)
	ShaderSource(shader, 1, unsafe.Pointer(p), nil)
}

// CString is s NUL-terminated, for names passed to GL (Go memory with
// no pointers in it may be passed).
func CString(s string) unsafe.Pointer {
	b := append([]byte(s), 0)
	return unsafe.Pointer(&b[0])
}
