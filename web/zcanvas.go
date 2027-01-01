package web

// <canvas> and its 2D context (docs/canvas-design.md, phases 0 and 1):
// each canvas a script draws on has a bitmap (canvas2d), painted as an
// image under its canvas: URL. Drawing happens in place on the UI thread;
// painting uploads what changed (zeroPaint.Pixels).

import (
	"context"
	"encoding/base64"
	"image"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// canvasEl is a canvas's bitmap and context.
type canvasEl struct {
	n   *dom.Node
	bmp *canvas2d.Bitmap
	ctx *canvas2d.Context
	obj *js.Object    // its context's object (nil: none yet)
	img *zp.ImageData // what paint shows
	// copies: the page's on its own thread, so img is of copies of bmp.
	copies bool
	shown  frameCopies
	// tainted: a cross-origin image was drawn on it; its pixels can't be
	// read.
	tainted  bool
	opaque   bool // getContext's {alpha: false}
	willRead bool
	p3       bool // its colorSpace is display-p3
	desync   bool // it was asked to be desynchronized (only said)
	// bitmapMode: its context is a bitmap renderer (bitmaprenderer.go).
	bitmapMode bool
	asked      bool      // a frame's been asked for since it was last shown
	gl         *webglCtx // its WebGL context (nil: none)
}

var (
	ctxSym   = js.NewSlotKey("context2d")
	gradSym  = js.NewSlotKey("gradient")
	patSym   = js.NewSlotKey("pattern")
	path2Sym = js.NewSlotKey("path2d")
	imgDSym  = js.NewSlotKey("imagedata")
	tmSym    = js.NewSlotKey("textmetrics")
)

// canvas is n's state, made if it has none and make says so.
func (e *scriptEnv) canvas(n *dom.Node, make bool) *canvasEl {
	if ce := e.canvases[n]; ce != nil || !make {
		return ce
	}
	if e.canvases == nil {
		e.canvases, e.canvasURLs = map[*dom.Node]*canvasEl{}, map[string]*canvasEl{}
	}
	w, h := layout.CanvasSize(n)
	ce := &canvasEl{n: n, bmp: canvas2d.NewBitmap(w, h), copies: e.z != nil && e.z.top().th != nil}
	e.canvases[n] = ce
	e.canvasURLs[layout.CanvasURL(n)] = ce
	return ce
}

// canvasResized: its width or height was set (even to what it was): a
// new, clear bitmap and the context's state reset.
func (e *scriptEnv) canvasResized(n *dom.Node) {
	ce := e.canvas(n, false)
	if ce == nil {
		return
	}
	w, h := layout.CanvasSize(n)
	ce.bmp = canvas2d.NewBitmap(w, h)
	ce.fresh()
	if ce.ctx != nil {
		ce.ctx.B = ce.bmp
		ce.ctx.Reset()
	}
	if ce.gl != nil {
		ce.gl.resized()
	}
	e.canvasDrawn(ce)
}

// fresh makes a new bitmap as a context starts it: transparent, or
// opaque black for {alpha: false}.
func (ce *canvasEl) fresh() {
	if ce.opaque {
		for i := 3; i < len(ce.bmp.Pix); i += 4 {
			ce.bmp.Pix[i] = 255
		}
	}
	ce.bmp.Dirty = image.Rect(0, 0, ce.bmp.W, ce.bmp.H)
}

// renew gives it a clear bitmap of its own (the one it had has been handed
// on), its context's state kept.
func (ce *canvasEl) renew() {
	ce.bmp.Pix = make([]byte, len(ce.bmp.Pix))
	ce.tainted = false
	ce.fresh()
}

// canvasDrawn asks for a frame to show what was drawn (once until it's
// shown).
func (e *scriptEnv) canvasDrawn(ce *canvasEl) {
	if !ce.asked && !ce.bmp.Dirty.Empty() {
		ce.asked = true
		e.z.restyled()
	}
}

// frameRead: a WebGL context's frame read for painting is done (a
// task): it's shown, or the next is begun if more's been drawn.
func (e *scriptEnv) frameRead(g *webglCtx) {
	applied := g.applyFrame()
	if len(e.offscreen) > 0 {
		e.commitCanvases()
	}
	if applied {
		e.canvasDrawn(g.ce)
	} else if g.drawn {
		e.z.restyled()
	}
}

// pixels is what paint shows: the bitmap, with what's changed since
// last time uploaded.
func (ce *canvasEl) pixels() *zp.ImageData {
	ce.asked = false
	ce.gl.frameAsync()
	b := ce.bmp
	if b.W == 0 || b.H == 0 {
		return nil
	}
	all := image.Rect(0, 0, b.W, b.H)
	dirty := b.Dirty
	if ce.img == nil {
		ce.img, dirty = &zp.ImageData{}, all
	} else if w, h := ce.img.Size(); w != b.W || h != b.H {
		dirty = all
	}
	if dirty.Empty() {
		return ce.img
	}
	b.Dirty = image.Rectangle{}
	pix := b.Pix
	if ce.copies {
		pix = ce.shown.copy(b.Pix, b.W, b.H, dirty)
	}
	if dirty == all {
		ce.img.UpdateRGBA(b.W, b.H, pix, nil)
	} else {
		ce.img.UpdateRGBA(b.W, b.H, pix, []image.Rectangle{dirty})
	}
	return ce.img
}

// frameCopies are copies of a canvas's pixels for the window to draw
// while a script, on the page's thread, draws the next. Three take turns:
// the window may be drawing the last, or the one before if the page
// recorded another while it drew.
type frameCopies struct {
	w, h int
	next int
	bufs [3]struct {
		pix   []byte
		stale image.Rectangle // what's changed since it was last filled
	}
}

// copy is the next copy, made as pix is (w×h, RGBA), changed in dirty
// since the last call.
func (f *frameCopies) copy(pix []byte, w, h int, dirty image.Rectangle) []byte {
	all := image.Rect(0, 0, w, h)
	if f.w != w || f.h != h {
		*f = frameCopies{w: w, h: h}
	}
	for i := range f.bufs {
		f.bufs[i].stale = f.bufs[i].stale.Union(dirty)
	}
	b := &f.bufs[f.next]
	f.next = (f.next + 1) % len(f.bufs)
	if b.pix == nil {
		b.pix, b.stale = make([]byte, 4*w*h), all
	}
	if r := b.stale.Intersect(all); r == all {
		copy(b.pix, pix)
	} else {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			i, j := 4*(y*w+r.Min.X), 4*(y*w+r.Max.X)
			copy(b.pix[i:j], pix[i:j])
		}
	}
	b.stale = image.Rectangle{}
	return b.pix
}

// canvasImage is the canvas shown under u, if a script has drawn on it.
func (z *Zero) canvasImage(u string) *canvasEl {
	e := z.scriptsOn()
	if e == nil {
		return nil
	}
	return e.canvasURLs[u]
}

// --------------------------------------------------------------- setup

func (e *scriptEnv) setupCanvas() {
	vm := e.vm
	cp := e.protos["HTMLCanvasElement"]
	if cp == nil {
		return
	}
	fname := func(f js.Value, name string) js.Value {
		f.Object().Define("name", vm.ToValue(name), js.Configurable)
		return f
	}
	argErr := func(iface, what string, need, got int) {
		panic(vm.TypeError("Failed to execute '" + what + "' on '" + iface + "': " + strconv.Itoa(need) +
			" argument" + map[bool]string{true: "s"}[need > 1] + " required, but only " + strconv.Itoa(got) + " present."))
	}

	// The element.
	for _, k := range []string{"width", "height"} {
		k := k
		e.acc(cp, k, func(n *dom.Node) any {
			w, h := layout.CanvasSize(n)
			if k == "width" {
				return w
			}
			return h
		}, func(n *dom.Node, v js.Value) {
			n.SetAttr(k, strconv.FormatUint(uint64(uint32(v.ToInteger())), 10))
		})
	}
	e.method(cp, "getContext", func(n *dom.Node, c js.Call) any {
		if len(c.Args) < 1 {
			argErr("HTMLCanvasElement", "getContext", 1, 0)
		}
		if ce := e.canvas(n, false); ce != nil && ce.bitmapMode {
			return nil
		}
		switch c.Arg(0).String() {
		case "webgl", "experimental-webgl":
			return e.webglContext(e.canvas(n, true), 1, c.Arg(1))
		case "webgl2":
			return e.webglContext(e.canvas(n, true), 2, c.Arg(1))
		case "2d":
		default:
			return nil // (bitmaprenderer is zscript_webcodecs.js's; no WebGPU)
		}
		ce := e.canvas(n, true)
		if ce.gl != nil {
			return nil
		}
		if ce.obj == nil {
			if o := c.Arg(1).Object(); o != nil {
				if v := o.Get("alpha"); !v.IsUndefined() {
					ce.opaque = !v.Truthy()
				}
				ce.p3, _ = e.colorSpaceOf(c.Arg(1), "Failed to execute 'getContext' on 'HTMLCanvasElement'", "CanvasContextCreationAttributesModule")
				ce.desync = o.Get("desynchronized").Truthy()
				if v := o.Get("willReadFrequently"); !v.IsUndefined() {
					ce.willRead = v.Truthy()
				}
			}
			ce.ctx = canvas2d.New(ce.bmp)
			ce.fresh()
			ce.obj = vm.NewObjectWithProto(e.protos["CanvasRenderingContext2D"])
			ce.obj.SetSlot(ctxSym, ce)
			e.canvasDrawn(ce)
		}
		return ce.obj
	})
	e.method(cp, "toDataURL", func(n *dom.Node, c js.Call) any {
		ce := e.canvas(n, true)
		if ce.tainted {
			panic(e.domErr("SecurityError", "Failed to execute 'toDataURL' on 'HTMLCanvasElement': Tainted canvases may not be exported."))
		}
		ts, q := "", math.NaN()
		if a := c.Arg(0); !a.IsUndefined() {
			ts = a.String()
		}
		if a := c.Arg(1); !a.IsUndefined() {
			q = a.ToNumber()
		}
		ce.gl.frame()
		typ, data := encodeBitmap(ce.bmp, ts, q)
		if data == nil {
			return "data:,"
		}
		return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data)
	})
	e.method(cp, "toBlob", func(n *dom.Node, c js.Call) any {
		cb, ok := assertFunction(c.Arg(0))
		if !ok {
			panic(vm.TypeError("Failed to execute 'toBlob' on 'HTMLCanvasElement': parameter 1 is not of type 'BlobCallback'."))
		}
		ce := e.canvas(n, true)
		if ce.tainted {
			panic(e.domErr("SecurityError", "Failed to execute 'toBlob' on 'HTMLCanvasElement': Tainted canvases may not be exported."))
		}
		// A copy now; encoded off the UI thread; the callback a task.
		ce.gl.frame()
		snap := &canvas2d.Bitmap{W: ce.bmp.W, H: ce.bmp.H, Pix: append([]byte(nil), ce.bmp.Pix...)}
		t, q := c.Arg(1), c.Arg(2)
		ts, qs := "", math.NaN()
		if !t.IsUndefined() {
			ts = t.String()
		}
		if !q.IsUndefined() {
			qs = q.ToNumber()
		}
		e.encoding.Add(1)
		go func() {
			typ, data := encodeBitmap(snap, ts, qs)
			defer e.encoding.Add(-1)
			e.post(func() {
				blob := js.Value(js.Null)
				if data != nil {
					if b, err := e.blobOf(data, typ); err == nil {
						blob = b
					}
				}
				cb(js.Undefined, blob)
			})
		}()
		return js.Undefined
	})

	e.setupContext2D(fname, argErr)
	e.setupImageBitmap()
}

// blobOf is a Blob of data.
func (e *scriptEnv) blobOf(data []byte, typ string) (js.Value, error) {
	vm := e.vm
	arr, err := vm.Construct(vm.Global().Get("Uint8Array"), vm.ToValue(vm.NewArrayBuffer(data)))
	if err != nil {
		return js.Undefined, err
	}
	opts := vm.NewObject()
	opts.Set("type", js.Str(typ))
	b, err := vm.Construct(vm.Global().Get("Blob"), vm.NewArray(arr.Value()).Value(), opts.Value())
	return b.Value(), err
}

// ------------------------------------------------------------ sources

// imageSource is an image a context draws from (drawImage,
// createPattern): its pixels, and whether it's from another origin.
// ok false: draw nothing; err: throw it.
func (e *scriptEnv) imageSource(v js.Value, what string) (img canvas2d.Image, foreign, ok bool) {
	n := e.nodeOf(v)
	if r := frameOf(v); n == nil && r != nil {
		if r.f == nil {
			panic(e.domErr("InvalidStateError", "Failed to execute '"+what+"': The VideoFrame has been closed."))
		}
		return r.image(), r.f.foreign, true
	}
	if b := bitmapOf(v); n == nil && b != nil {
		if b.closed {
			panic(e.domErr("InvalidStateError", "Failed to execute '"+what+"' on 'CanvasRenderingContext2D': The image source is detached."))
		}
		return b.img, b.foreign, true
	}
	if n == nil {
		if o := v.Object(); o != nil {
			if id := imageDataOf(o); id != nil {
				panic(e.vm.TypeError("Failed to execute '" + what + "' on 'CanvasRenderingContext2D': The provided value is not of type '(CSSImageValue or HTMLCanvasElement or HTMLImageElement or HTMLVideoElement or ImageBitmap or OffscreenCanvas or SVGImageElement or VideoFrame)'."))
			}
		}
		panic(e.vm.TypeError("Failed to execute '" + what + "' on 'CanvasRenderingContext2D': The provided value is not of type '(CSSImageValue or HTMLCanvasElement or HTMLImageElement or HTMLVideoElement or ImageBitmap or OffscreenCanvas or SVGImageElement or VideoFrame)'."))
	}
	switch {
	case n.Is(atom.Canvas):
		ce := e.canvas(n, true)
		ce.gl.frame()
		if ce.bmp.W == 0 || ce.bmp.H == 0 {
			panic(e.domErr("InvalidStateError", "Failed to execute '"+what+"' on 'CanvasRenderingContext2D': The image argument is a canvas element with a width or height of 0."))
		}
		return canvas2d.Image{W: ce.bmp.W, H: ce.bmp.H, Pix: ce.bmp.Pix}, ce.tainted, true
	case n.Is(atom.Img) || n.Is(atom.Image):
		src := strings.TrimSpace(n.Attr("src"))
		if src == "" {
			return img, false, false
		}
		if _, loading := e.imgLoads[n]; loading {
			return img, false, false
		}
		u := e.z.resolve(src)
		if n.Is(atom.Img) {
			u, _ = e.imgNow(n)
		}
		z := e.z
		z.mu.Lock()
		im := z.images[u]
		var w, h int
		var from *url.URL
		swType := ""
		done := im != nil && im.done
		if im != nil {
			w, h, from, swType = im.w, im.h, im.from, im.swType
		}
		opaque := swType == "opaque"
		z.mu.Unlock()
		if !done {
			return img, false, false
		}
		if w <= 0 || h <= 0 {
			panic(e.domErr("InvalidStateError", "Failed to execute '"+what+"' on 'CanvasRenderingContext2D': The HTMLImageElement provided is in the 'broken' state."))
		}
		d := z.painted(u, w, h)
		if d == nil {
			return img, false, false
		}
		pw, ph, pix := d.Pixels()
		foreign := e.foreign(u)
		switch {
		case swType == "cors":
			foreign = false // (a service worker's answer that passed CORS)
		case from != nil && from.Scheme != "data" && from.Scheme != "blob":
			foreign = e.foreign(from.String()) // (where it came from: a service worker's answer's URL)
		}
		if cred, asks := imgCORS(n); foreign && asks && !opaque {
			if c := e.corsImgs[corsKey(u, cred)]; c != nil && c.done && c.ok {
				foreign = false
			}
		}
		return canvas2d.Image{W: pw, H: ph, Pix: pix}, foreign || opaque, true
	}
	if n.Is(atom.Video) {
		return e.videoImage(n) // (the picture showing, once there is one)
	}
	panic(e.vm.TypeError("Failed to execute '" + what + "' on 'CanvasRenderingContext2D': The provided value is not of type '(CSSImageValue or HTMLCanvasElement or HTMLImageElement or HTMLVideoElement or ImageBitmap or OffscreenCanvas or SVGImageElement or VideoFrame)'."))
}

// foreign says whether an image at u would taint a canvas: from another
// origin, unless the server let the page have it (imageSource checks).
func (e *scriptEnv) foreign(u string) bool { return e.crossOrigin(u) }

// crossOrigin says whether u is another origin's (data: and blob: URLs
// are the page's own).
func (e *scriptEnv) crossOrigin(u string) bool {
	x, err := url.Parse(u)
	if err != nil {
		return true
	}
	if x.Scheme == "data" || x.Scheme == "blob" {
		return false
	}
	pu := e.z.pageURL()
	return pu == nil || origin(x) != origin(pu)
}

// imgCORS is an <img>'s crossorigin: whether it asks for CORS, and with
// credentials (use-credentials; anything else is anonymous).
func imgCORS(n *dom.Node) (cred, asks bool) {
	if !n.HasAttr("crossorigin") {
		return false, false
	}
	return dom.LowerASCII(n.Attr("crossorigin")) == "use-credentials", true
}

// corsImage is a CORS check of an image: a request in cors mode, as
// Chrome makes for <img crossorigin>.
type corsImage struct {
	done, ok bool
	waiters  []func(bool)
}

func corsKey(u string, cred bool) string {
	if cred {
		return "c " + u
	}
	return "a " + u
}

// corsImage calls then (on the script's goroutine) with whether the
// server at u lets the page read the image there.
func (e *scriptEnv) corsImage(u string, cred bool, then func(bool)) {
	if e.corsImgs == nil {
		e.corsImgs = map[string]*corsImage{}
	}
	k := corsKey(u, cred)
	c := e.corsImgs[k]
	if c != nil {
		if c.done {
			ok := c.ok
			e.post(func() { then(ok) })
		} else {
			c.waiters = append(c.waiters, then)
		}
		return
	}
	c = &corsImage{waiters: []func(bool){then}}
	e.corsImgs[k] = c
	pu := e.z.pageURL()
	go func() {
		ok := false
		if x, err := url.Parse(u); err == nil && pu != nil {
			page := origin(pu)
			ctx, cancel := context.WithTimeout(e.ctx, loadLimit)
			defer cancel()
			h := http.Header{"Origin": {page}}
			q := &Request{URL: x, Header: h, Referrer: pu, Anonymous: !cred, Dest: "image", Mode: "cors"}
			if cred {
				q.creds = "include"
			}
			r, err := fetchVia(ctx, e.z.fetch, q)
			if err == nil {
				io.Copy(io.Discard, io.LimitReader(r.Body, MaxBody))
				r.Body.Close()
				ok = r.Status >= 200 && r.Status < 300 && corsOK(r.Header, page)
				if r.swType != "" {
					ok = r.Status < 400 && r.swType != "opaque" // (a service worker's answer: the page's to have)
				} else if ok && cred {
					ok = strings.TrimSpace(r.Header.Get("Access-Control-Allow-Origin")) == page &&
						strings.TrimSpace(r.Header.Get("Access-Control-Allow-Credentials")) == "true"
				}
			}
		}
		e.post(func() {
			c.done, c.ok = true, ok
			if ok {
				e.z.corsLet(u, cred)
			}
			ws := c.waiters
			c.waiters = nil
			for _, f := range ws {
				f(ok)
			}
		})
	}()
}

// ---------------------------------------------------------------- ImageData

type imageData struct {
	w, h int
	data *js.Object // a Uint8ClampedArray
	p3   bool       // display-p3
}

func imageDataOf(o *js.Object) *imageData {
	if v := o.Slot(imgDSym); v != nil {
		if d, ok := v.(*imageData); ok {
			return d
		}
	}
	return nil
}

// newImageData is an ImageData of w×h straight pixels (zeroed if pix is
// nil).
func (e *scriptEnv) newImageData(w, h int, pix []byte, p3 bool) *js.Object {
	vm := e.vm
	if pix == nil {
		pix = make([]byte, 4*w*h)
	}
	arr, err := vm.Construct(vm.Global().Get("Uint8ClampedArray"), vm.ToValue(vm.NewArrayBuffer(pix)))
	if err != nil {
		panic(err)
	}
	o := vm.NewObjectWithProto(e.protos["ImageData"])
	o.SetSlot(imgDSym, &imageData{w, h, arr, p3})
	return o
}

// bytes is an ImageData's pixels (the array's own memory).
func (e *scriptEnv) imageBytes(d *imageData) []byte {
	var b []byte
	if err := e.vm.ExportTo(d.data.Value(), &b); err != nil {
		return nil
	}
	return b
}

// ----------------------------------------------------------------- colours

// canvasColor parses a CSS colour for a canvas (currentcolor is black,
// as for a canvas with no style).
func canvasColor(s string) (style.Color, bool) {
	if strings.EqualFold(strings.TrimSpace(s), "currentcolor") {
		return style.Color{A: 1}, true
	}
	return style.ParseColor(s)
}

func premul(c style.Color) canvas2d.Color { return canvas2d.Straight(c.R, c.G, c.B, c.A) }

// matrixOf is a DOMMatrix2DInit's transform (a..f, or m11..m42).
func (e *scriptEnv) matrixOf(o *js.Object, what string) icon.Affine {
	get := func(a, b string, def float64) float64 {
		v, w := o.Get(a), o.Get(b)
		switch {
		case v.IsUndefined() && w.IsUndefined():
			return def
		case v.IsUndefined():
			return w.ToNumber()
		case w.IsUndefined():
			return v.ToNumber()
		}
		x, y := v.ToNumber(), w.ToNumber()
		if x != y && !(math.IsNaN(x) && math.IsNaN(y)) {
			panic(e.vm.TypeError("Failed to execute '%s': Property mismatch on matrix initialization.", what))
		}
		return x
	}
	return icon.Affine{get("a", "m11", 1), get("b", "m12", 0), get("c", "m21", 0), get("d", "m22", 1), get("e", "m41", 0), get("f", "m42", 0)}
}
