package web

import (
	"bytes"
	"image/png"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// setupClipboard runs zscript_clipboard.js, with its operation
// (clipboard.go's): clipAllowed() → whether the page may write;
// clipWrite(pairs, png) → whether it was written: [type, string] each, and
// a picture (an ArrayBuffer, or undefined). pngOK(buffer) → whether it's a
// picture.
func (e *scriptEnv) setupClipboard() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	e.setupClipChange(host)
	buffer := func(v js.Value) ([]byte, bool) {
		if o := v.Object(); o != nil {
			return o.ArrayBufferData()
		}
		return nil, false
	}
	host.SetOperation("clipAllowed", 0, func(c js.Call) js.Value { return js.Bool(e.clipAllowed()) })
	host.SetOperation("clipWrite", 1, func(c js.Call) js.Value {
		var more []zp.ClipData
		if b, ok := buffer(c.Arg(1)); ok {
			more = append(more, zp.ClipData{MIME: "image/png", Data: bytes.Clone(b)})
		}
		return js.Bool(e.clipWrite(pairs(c.Arg(0)), more...))
	})
	// clipRead(textOnly, done): done(strings by type, a picture), or done()
	// if it may not.
	host.SetOperation("clipRead", 2, func(c js.Call) js.Value {
		done := c.Arg(1)
		e.clipRead(c.Arg(0).Truthy(), func(w *pasting, ok bool) {
			if !ok {
				e.call(done, js.Undefined)
				return
			}
			var strs []js.Value
			for _, s := range w.strs {
				if s[0] == "text/html" {
					s[1] = e.cleanHTML(s[1])
				}
				strs = append(strs, vm.NewArray(vm.ToValue(s[0]), vm.ToValue(s[1])).Value())
			}
			picture := js.Undefined
			if w.picture != nil {
				picture = vm.NewArrayBuffer(bytes.Clone(w.picture)).Value()
			}
			e.call(done, js.Undefined, vm.NewArray(strs...).Value(), picture)
		})
		return js.Undefined
	})
	host.SetOperation("clipReadState", 0, func(c js.Call) js.Value { return js.Str(e.clipReadState()) })
	host.SetOperation("pngOK", 1, func(c js.Call) js.Value {
		b, ok := buffer(c.Arg(0))
		if ok {
			_, err := png.Decode(bytes.NewReader(b))
			ok = err == nil
		}
		return js.Bool(ok)
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("clipboard")
	e.builtin("clipboard", scriptClipboard)
}
