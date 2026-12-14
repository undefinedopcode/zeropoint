package web

import (
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// disconnectedPosition is compareDocumentPosition's answer for nodes in
// different trees: disconnected and implementation-specific, with
// preceding or following as the trees' roots' addresses order them (as
// browsers do: the same answer each time, and the other way round when
// asked the other way).
func disconnectedPosition(n, o *dom.Node) int {
	a, b := uintptr(unsafe.Pointer(n.RootOf())), uintptr(unsafe.Pointer(o.RootOf()))
	if a == b { // (one tree, other documents': by the nodes)
		a, b = uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(o))
	}
	if b < a {
		return 1 | 32 | 2 // other precedes
	}
	return 1 | 32 | 4 // other follows
}
