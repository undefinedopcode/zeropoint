package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

var frameSym = js.NewSlotKey("videoframe")

// frameOf is a VideoFrame object's frameRef (nil: it isn't one).
func frameOf(v js.Value) *frameRef {
	if o := v.Object(); o != nil {
		if x := o.Slot(frameSym); x != nil {
			if r, ok := x.(*frameRef); ok {
				return r
			}
		}
	}
	return nil
}

// setupWebCodecs runs WebCodecs' script (windows and workers), with webcodec(op,
// ...args) (codecOp), frameImage(source) (an image's pixels as a frame
// kept for a VideoFrame), frameBind(object, id, ...) (an object takes
// a frame kept) and codecHook(f): f(kind, decoder, data) hears from
// the decoders.
func (e *scriptEnv) setupWebCodecs() {
	vm := e.vm
	host := e.hostObj
	e.setupOffscreen(host)
	host.SetOperation("webcodec", 1, func(c js.Call) js.Value {
		args := make(audioArgs, 0, c.Len())
		for i := 1; i < c.Len(); i++ {
			v := c.Arg(i)
			if r := frameOf(v); r != nil {
				args = append(args, r)
				continue
			}
			args = append(args, v.Export())
		}
		r := e.codecOp(c.Arg(0).String(), args)
		if err, ok := r.(*audioErr); ok {
			if err.name == "TypeError" {
				panic(vm.TypeError(err.msg))
			}
			panic(e.domErr(err.name, err.msg))
		}
		return e.audioValue(r)
	})
	host.SetOperation("frameImage", 1, func(c js.Call) js.Value {
		img, foreign, ok := e.imageSource(c.Arg(0), "VideoFrame")
		if !ok || img.W == 0 || img.H == 0 {
			panic(e.domErr("InvalidStateError", "Failed to construct 'VideoFrame': The image has no data."))
		}
		if foreign {
			panic(e.domErr("SecurityError", "Failed to construct 'VideoFrame': The image is from another origin."))
		}
		id := e.newFrame(frameFromImage(img, foreign))
		return e.audioValue([]any{float64(id), float64(img.W), float64(img.H)})
	})
	host.SetOperation("frameBind", 1, func(c js.Call) js.Value {
		o := c.Arg(0).Object()
		f := e.takeFrame(int(c.Arg(1).ToInteger()))
		if o == nil || f == nil {
			panic(vm.TypeError("No such frame."))
		}
		n := func(i int) int { return int(c.Arg(i).ToInteger()) }
		o.SetSlot(frameSym, &frameRef{f: f, vx: n(2), vy: n(3), vw: n(4), vh: n(5), dw: n(6), dh: n(7), rotation: n(8), flip: c.Arg(9).Truthy()})
		return js.Undefined
	})
	// frameOut(frame): its pixels, to go elsewhere; frameIn(them): their
	// number here.
	host.SetOperation("frameOut", 1, func(c js.Call) js.Value {
		if r := frameOf(c.Arg(0)); r != nil && r.f != nil {
			return vm.ToValue(r.f)
		}
		return js.Null
	})
	host.SetOperation("frameIn", 1, func(c js.Call) js.Value {
		f, ok := c.Arg(0).Export().(*vframe)
		if !ok {
			panic(vm.TypeError("No such frame."))
		}
		return js.Int(e.newFrame(f))
	})
	host.SetOperation("codecHook", 1, func(c js.Call) js.Value {
		e.codecHookFn = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	// canvasBitmap(canvas): an ImageBitmap of its pixels (an
	// OffscreenCanvas's transferToImageBitmap)
	host.SetOperation("canvasBitmap", 1, func(c js.Call) js.Value {
		img, foreign, ok := e.imageSource(c.Arg(0), "OffscreenCanvas")
		if !ok {
			panic(e.domErr("InvalidStateError", "Failed to execute 'transferToImageBitmap' on 'OffscreenCanvas': The canvas has no pixels."))
		}
		b := e.newBitmap(&imageBitmap{img: img, foreign: foreign}).Value()
		if n := e.nodeOf(c.Arg(0)); n != nil && c.Arg(1).Truthy() { // (it goes on with a clear one)
			e.canvas(n, true).renew()
		}
		return b
	})
	// bitmapRenderer(canvas, alpha), bitmapTransfer(canvas, bitmap or
	// null): ImageBitmapRenderingContext's (bitmaprenderer.go)
	host.SetOperation("bitmapRenderer", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		return js.Bool(e.bitmapRendererStart(n, c.Arg(1).Truthy()))
	})
	host.SetOperation("bitmapTransfer", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		var b *imageBitmap
		if v := c.Arg(1); !v.IsNull() && !v.IsUndefined() {
			if b = bitmapOf(v); b == nil {
				panic(vm.TypeError("Failed to execute 'transferFromImageBitmap' on 'ImageBitmapRenderingContext': parameter 1 is not of type 'ImageBitmap'."))
			}
		}
		if msg := e.bitmapRendererSet(n, b); msg != "" {
			panic(e.domErr("InvalidStateError", "Failed to execute 'transferFromImageBitmap' on 'ImageBitmapRenderingContext': "+msg+"."))
		}
		return js.Undefined
	})
	vm.MarkBuiltin("webcodecs")
	e.builtin("webcodecs", scriptWebCodecs)
}

// codecNotify tells the scripts (from any goroutine) what a decoder's
// done.
func (e *scriptEnv) codecNotify(kind string, id int, data any) {
	e.post(func() {
		if e.codecHookFn.IsUndefined() {
			return
		}
		e.call(e.codecHookFn, js.Undefined, js.Str(kind), e.vm.ToValue(id), e.audioValue(data))
	})
}
