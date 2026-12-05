//go:build linux

package angle

/*
#include <stdlib.h>
#include <stdint.h>
static void *zp_offset(intptr_t o) { return (void *)o; }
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

// Offset is a byte offset into a bound buffer, as GL takes it (a
// pointer's value).
func Offset(n int64) unsafe.Pointer { return C.zp_offset(C.intptr_t(n)) }

// GoString is a NUL-terminated C string GL gave.
func GoString(p unsafe.Pointer) string {
	if p == nil {
		return ""
	}
	return C.GoString((*C.char)(p))
}

// cstrings is ss as a C array of C strings, and a function freeing it.
func cstrings(ss []string) (unsafe.Pointer, func()) {
	n := max(1, len(ss))
	arr := (*[1 << 20]*C.char)(C.malloc(C.size_t(n) * C.size_t(unsafe.Sizeof(uintptr(0)))))[:n:n]
	for i, s := range ss {
		arr[i] = C.CString(s)
	}
	return unsafe.Pointer(&arr[0]), func() {
		for i := range ss {
			C.free(unsafe.Pointer(arr[i]))
		}
		C.free(unsafe.Pointer(&arr[0]))
	}
}

// UniformIndices gives the indices of a program's uniforms named so.
func UniformIndices(program uint32, names []string) []uint32 {
	out := make([]uint32, max(1, len(names)))
	p, free := cstrings(names)
	defer free()
	GetUniformIndices(program, int32(len(names)), p, unsafe.Pointer(&out[0]))
	return out[:len(names)]
}

// TransformFeedbackVaryingsStrings sets a program's transform feedback
// varyings.
func TransformFeedbackVaryingsStrings(program uint32, names []string, mode uint32) {
	p, free := cstrings(names)
	defer free()
	TransformFeedbackVaryings(program, int32(len(names)), p, mode)
}
