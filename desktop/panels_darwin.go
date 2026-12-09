package desktop

// #cgo LDFLAGS: -framework AppKit
// #include <stdlib.h>
// #include "panels_darwin.h"
import "C"

import (
	"runtime/cgo"
	"sync"
	"unsafe"

	zp "github.com/undefinedopcode/zeropoint"
)

// panelReq is a panel shown: what to call as the user picks.
type panelReq struct {
	color func(zp.Color)
	font  func(Font)
}

func showPanel(r *panelReq, show func(C.uintptr_t)) func() {
	h := cgo.NewHandle(r)
	show(C.uintptr_t(h))
	var once sync.Once
	return func() {
		once.Do(func() {
			C.zp_mac_panel_stop(C.uintptr_t(h))
			// (the handle's kept: a pick already on its way still finds it)
		})
	}
}

func nativeColorPanel(c zp.Color, alpha bool, changed func(zp.Color)) (func(), bool) {
	return showPanel(&panelReq{color: changed}, func(id C.uintptr_t) {
		C.zp_mac_color_panel(id, C.double(c.R), C.double(c.G), C.double(c.B), C.double(c.A), cbool(alpha))
	}), true
}

func nativeFontPanel(f Font, changed func(Font)) (func(), bool) {
	return showPanel(&panelReq{font: changed}, func(id C.uintptr_t) {
		fam := C.CString(f.Family)
		defer C.free(unsafe.Pointer(fam))
		C.zp_mac_font_panel(id, fam, C.double(f.Points), cbool(f.Weight >= 600))
	}), true
}

//export zpMacColorPicked
func zpMacColorPicked(id C.uintptr_t, r, g, b, a C.double) {
	if p := cgo.Handle(id).Value().(*panelReq); p.color != nil {
		p.color(zp.Color{R: float32(r), G: float32(g), B: float32(b), A: float32(a)})
	}
}

//export zpMacFontPicked
func zpMacFontPicked(id C.uintptr_t, family *C.char, points C.double, bold C.int) {
	if p := cgo.Handle(id).Value().(*panelReq); p.font != nil {
		f := Font{Family: C.GoString(family), Points: float32(points), Weight: 400}
		if bold != 0 {
			f.Weight = 700
		}
		p.font(f)
	}
}
