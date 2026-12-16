//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

var frameSym = sobek.NewSymbol("videoframe")

// frameOf is a VideoFrame object's frameRef (nil: it isn't one).
func frameOf(v sobek.Value) *frameRef {
	if o, ok := v.(*sobek.Object); ok {
		if x := o.GetSymbol(frameSym); x != nil {
			if r, ok := x.Export().(*frameRef); ok {
				return r
			}
		}
	}
	return nil
}

// setupWebCodecs runs WebCodecs' script (windows and workers): see the other
// engine's.
func (e *scriptEnv) setupWebCodecs() {
	vm := e.vm
	host := e.hostObj
	host.Set("webcodec", func(c sobek.FunctionCall) sobek.Value {
		args := make(audioArgs, 0, len(c.Arguments))
		for i := 1; i < len(c.Arguments); i++ {
			v := c.Arguments[i]
			if r := frameOf(v); r != nil {
				args = append(args, r)
				continue
			}
			x := v.Export()
			if b, ok := x.(sobek.ArrayBuffer); ok {
				x = b.Bytes()
			}
			args = append(args, x)
		}
		r := e.codecOp(c.Argument(0).String(), args)
		if err, ok := r.(*audioErr); ok {
			if err.name == "TypeError" {
				panic(vm.NewTypeError(err.msg))
			}
			panic(e.domErr(err.name, err.msg))
		}
		return e.audioValue(r)
	})
	host.Set("frameImage", func(c sobek.FunctionCall) sobek.Value {
		img, foreign, ok := e.imageSource(c.Argument(0), "VideoFrame")
		if !ok || img.W == 0 || img.H == 0 {
			panic(e.domErr("InvalidStateError", "Failed to construct 'VideoFrame': The image has no data."))
		}
		if foreign {
			panic(e.domErr("SecurityError", "Failed to construct 'VideoFrame': The image is from another origin."))
		}
		id := e.newFrame(frameFromImage(img, foreign))
		return e.audioValue([]any{float64(id), float64(img.W), float64(img.H)})
	})
	host.Set("frameBind", func(c sobek.FunctionCall) sobek.Value {
		o, _ := c.Argument(0).(*sobek.Object)
		f := e.takeFrame(int(c.Argument(1).ToInteger()))
		if o == nil || f == nil {
			panic(vm.NewTypeError("No such frame."))
		}
		n := func(i int) int { return int(c.Argument(i).ToInteger()) }
		r := &frameRef{f: f, vx: n(2), vy: n(3), vw: n(4), vh: n(5), dw: n(6), dh: n(7), rotation: n(8), flip: c.Argument(9).ToBoolean()}
		o.DefineDataPropertySymbol(frameSym, vm.ToValue(r), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return sobek.Undefined()
	})
	host.Set("codecHook", func(c sobek.FunctionCall) sobek.Value {
		e.codecHookFn = c.Argument(0)
		return sobek.Undefined()
	})
	vm.GlobalObject().Set("__host", host)
	// canvasBitmap(canvas): an ImageBitmap of its pixels (an
	// OffscreenCanvas's transferToImageBitmap)
	host.Set("canvasBitmap", func(c sobek.FunctionCall) sobek.Value {
		img, foreign, ok := e.imageSource(c.Argument(0), "OffscreenCanvas")
		if !ok {
			panic(e.domErr("InvalidStateError", "Failed to execute 'transferToImageBitmap' on 'OffscreenCanvas': The canvas has no pixels."))
		}
		return e.newBitmap(&imageBitmap{img: img, foreign: foreign})
	})
	// bitmapRenderer, bitmapTransfer: ImageBitmapRenderingContext's (see
	// zscriptwebcodecs.go)
	host.Set("bitmapRenderer", func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return vm.ToValue(e.bitmapRendererStart(n, c.Argument(1).ToBoolean()))
	})
	host.Set("bitmapTransfer", func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		var b *imageBitmap
		if v := c.Argument(1); !sobek.IsNull(v) && !sobek.IsUndefined(v) {
			if b = bitmapOf(v); b == nil {
				panic(vm.NewTypeError("Failed to execute 'transferFromImageBitmap' on 'ImageBitmapRenderingContext': parameter 1 is not of type 'ImageBitmap'."))
			}
		}
		if msg := e.bitmapRendererSet(n, b); msg != "" {
			panic(e.domErr("InvalidStateError", "Failed to execute 'transferFromImageBitmap' on 'ImageBitmapRenderingContext': "+msg+"."))
		}
		return sobek.Undefined()
	})
	vm.MarkBuiltin("webcodecs")
	e.builtin("webcodecs", scriptWebCodecs)
}

// codecNotify tells the scripts (from any goroutine) what a decoder's
// done.
func (e *scriptEnv) codecNotify(kind string, id int, data any) {
	e.post(func() {
		if e.codecHookFn == nil || sobek.IsUndefined(e.codecHookFn) {
			return
		}
		e.call(e.codecHookFn, sobek.Undefined(), e.vm.ToValue(kind), e.vm.ToValue(id), e.audioValue(data))
	})
}
