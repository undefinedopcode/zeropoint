//go:build sobek

package web

// <canvas> and its 2D context (docs/canvas-design.md, phases 0 and 1):
// each canvas a script draws on has a bitmap (canvas2d), painted as an
// image under its canvas: URL. Drawing happens in place on the UI thread;
// painting uploads what changed (zeroPaint.Pixels).

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// canvasEl is a canvas's bitmap and context.
type canvasEl struct {
	n   *dom.Node
	bmp *canvas2d.Bitmap
	ctx *canvas2d.Context
	obj *sobek.Object // its context's object (nil: none yet)
	img *zp.ImageData // what paint shows
	// tainted: a cross-origin image was drawn on it; its pixels can't be
	// read.
	tainted  bool
	opaque   bool // getContext's {alpha: false}
	willRead bool
	// bitmapMode: its context is a bitmap renderer (bitmaprenderer.go).
	bitmapMode bool
	asked      bool      // a frame's been asked for since it was last shown
	gl         *webglCtx // its WebGL context (nil: none)
}

var (
	ctxSym   = sobek.NewPrivateSymbol("context2d")
	gradSym  = sobek.NewPrivateSymbol("gradient")
	patSym   = sobek.NewPrivateSymbol("pattern")
	path2Sym = sobek.NewPrivateSymbol("path2d")
	imgDSym  = sobek.NewPrivateSymbol("imagedata")
	tmSym    = sobek.NewPrivateSymbol("textmetrics")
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
	ce := &canvasEl{n: n, bmp: canvas2d.NewBitmap(w, h)}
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

// canvasDrawn asks for a frame to show what was drawn (once until it's
// shown).
func (e *scriptEnv) canvasDrawn(ce *canvasEl) {
	if !ce.asked && !ce.bmp.Dirty.Empty() {
		ce.asked = true
		e.z.restyled()
	}
}

// pixels is what paint shows: the bitmap, with what's changed since
// last time uploaded.
func (ce *canvasEl) pixels() *zp.ImageData {
	ce.asked = false
	ce.gl.frame()
	b := ce.bmp
	if b.W == 0 || b.H == 0 {
		return nil
	}
	if ce.img == nil {
		ce.img = &zp.ImageData{}
		ce.img.UpdateRGBA(b.W, b.H, b.Pix, nil)
		b.Dirty = image.Rectangle{}
		return ce.img
	}
	if w, h := ce.img.Size(); w != b.W || h != b.H {
		ce.img.UpdateRGBA(b.W, b.H, b.Pix, nil)
		b.Dirty = image.Rectangle{}
	} else if !b.Dirty.Empty() {
		ce.img.UpdateRGBA(b.W, b.H, b.Pix, []image.Rectangle{b.Dirty})
		b.Dirty = image.Rectangle{}
	}
	return ce.img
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
	fname := func(f sobek.Value, name string) sobek.Value {
		f.(*sobek.Object).DefineDataProperty("name", vm.ToValue(name), sobek.FLAG_FALSE, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
		return f
	}
	argErr := func(iface, what string, need, got int) {
		panic(vm.NewTypeError("Failed to execute '" + what + "' on '" + iface + "': " + strconv.Itoa(need) +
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
		}, func(n *dom.Node, v sobek.Value) {
			n.SetAttr(k, strconv.FormatUint(uint64(uint32(v.ToInteger())), 10))
		})
	}
	e.method(cp, "getContext", func(n *dom.Node, c sobek.FunctionCall) any {
		if len(c.Arguments) < 1 {
			argErr("HTMLCanvasElement", "getContext", 1, 0)
		}
		if ce := e.canvas(n, false); ce != nil && ce.bitmapMode {
			return nil
		}
		switch c.Argument(0).String() {
		case "webgl", "experimental-webgl":
			return e.webglContext(e.canvas(n, true), 1, c.Argument(1))
		case "webgl2":
			return e.webglContext(e.canvas(n, true), 2, c.Argument(1))
		case "2d":
		default:
			return nil // (bitmaprenderer is zscript_webcodecs.js's; no WebGPU)
		}
		ce := e.canvas(n, true)
		if ce.gl != nil {
			return nil
		}
		if ce.obj == nil {
			if o, ok := c.Argument(1).(*sobek.Object); ok {
				if v := o.Get("alpha"); v != nil && !sobek.IsUndefined(v) {
					ce.opaque = !v.ToBoolean()
				}
				if v := o.Get("willReadFrequently"); v != nil {
					ce.willRead = v.ToBoolean()
				}
			}
			ce.ctx = canvas2d.New(ce.bmp)
			ce.fresh()
			ce.obj = vm.CreateObject(e.protos["CanvasRenderingContext2D"])
			ce.obj.DefineDataPropertySymbol(ctxSym, vm.ToValue(ce), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
			e.canvasDrawn(ce)
		}
		return ce.obj
	})
	e.method(cp, "toDataURL", func(n *dom.Node, c sobek.FunctionCall) any {
		ce := e.canvas(n, true)
		if ce.tainted {
			panic(e.domErr("SecurityError", "Failed to execute 'toDataURL' on 'HTMLCanvasElement': Tainted canvases may not be exported."))
		}
		ts, q := "", math.NaN()
		if a := c.Argument(0); !sobek.IsUndefined(a) {
			ts = a.String()
		}
		if a := c.Argument(1); !sobek.IsUndefined(a) {
			q = a.ToFloat()
		}
		ce.gl.frame()
		typ, data := encodeBitmap(ce.bmp, ts, q)
		if data == nil {
			return "data:,"
		}
		return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data)
	})
	e.method(cp, "toBlob", func(n *dom.Node, c sobek.FunctionCall) any {
		cb, ok := sobek.AssertFunction(c.Argument(0))
		if !ok {
			panic(vm.NewTypeError("Failed to execute 'toBlob' on 'HTMLCanvasElement': parameter 1 is not of type 'BlobCallback'."))
		}
		ce := e.canvas(n, true)
		if ce.tainted {
			panic(e.domErr("SecurityError", "Failed to execute 'toBlob' on 'HTMLCanvasElement': Tainted canvases may not be exported."))
		}
		// A copy now; encoded off the UI thread; the callback a task.
		ce.gl.frame()
		snap := &canvas2d.Bitmap{W: ce.bmp.W, H: ce.bmp.H, Pix: append([]byte(nil), ce.bmp.Pix...)}
		t, q := c.Argument(1), c.Argument(2)
		ts, qs := "", math.NaN()
		if !sobek.IsUndefined(t) {
			ts = t.String()
		}
		if !sobek.IsUndefined(q) {
			qs = q.ToFloat()
		}
		e.encoding.Add(1)
		go func() {
			typ, data := encodeBitmap(snap, ts, qs)
			defer e.encoding.Add(-1)
			e.post(func() {
				blob := sobek.Value(sobek.Null())
				if data != nil {
					if b, err := e.blobOf(data, typ); err == nil {
						blob = b
					}
				}
				cb(sobek.Undefined(), blob)
			})
		}()
		return sobek.Undefined()
	})

	e.setupContext2D(fname, argErr)
	e.setupImageBitmap()
}

// blobOf is a Blob of data.
func (e *scriptEnv) blobOf(data []byte, typ string) (sobek.Value, error) {
	vm := e.vm
	arr, err := vm.New(vm.Get("Uint8Array"), vm.ToValue(vm.NewArrayBuffer(data)))
	if err != nil {
		return nil, err
	}
	opts := vm.NewObject()
	opts.Set("type", typ)
	return vm.New(vm.Get("Blob"), vm.NewArray(arr), opts)
}

// encodeBitmap encodes b as an image of the type asked for: PNG, or
// JPEG at quality (0..1; else the default) (WebP and the rest fall back
// to PNG, as the spec allows); nil for an empty canvas. Any goroutine.
func encodeBitmap(b *canvas2d.Bitmap, typ string, quality float64) (string, []byte) {
	if b.W == 0 || b.H == 0 {
		return "", nil
	}
	img := &image.NRGBA{Pix: b.Get(0, 0, b.W, b.H), Stride: 4 * b.W, Rect: image.Rect(0, 0, b.W, b.H)}
	var buf bytes.Buffer
	if strings.ToLower(typ) == "image/jpeg" {
		q := 0.92
		if quality >= 0 && quality <= 1 {
			q = quality
		}
		// Transparent pixels are black in a JPEG, as in browsers.
		rgb := image.NewRGBA(img.Rect)
		copy(rgb.Pix, b.Pix)
		for i := 3; i < len(rgb.Pix); i += 4 {
			rgb.Pix[i] = 255
		}
		if jpeg.Encode(&buf, rgb, &jpeg.Options{Quality: max(1, int(q*100+0.5))}) == nil {
			return "image/jpeg", buf.Bytes()
		}
		buf.Reset()
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if enc.Encode(&buf, img) != nil {
		return "", nil
	}
	return "image/png", buf.Bytes()
}

// ------------------------------------------------------------ sources

// imageSource is an image a context draws from (drawImage,
// createPattern): its pixels, and whether it's from another origin.
// ok false: draw nothing; err: throw it.
func (e *scriptEnv) imageSource(v sobek.Value, what string) (img canvas2d.Image, foreign, ok bool) {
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
		if o, isObj := v.(*sobek.Object); isObj {
			if id := imageDataOf(o); id != nil {
				panic(e.vm.NewTypeError("Failed to execute '" + what + "' on 'CanvasRenderingContext2D': The provided value is not of type '(CSSImageValue or HTMLCanvasElement or HTMLImageElement or HTMLVideoElement or ImageBitmap or OffscreenCanvas or SVGImageElement or VideoFrame)'."))
			}
		}
		panic(e.vm.NewTypeError("Failed to execute '" + what + "' on 'CanvasRenderingContext2D': The provided value is not of type '(CSSImageValue or HTMLCanvasElement or HTMLImageElement or HTMLVideoElement or ImageBitmap or OffscreenCanvas or SVGImageElement or VideoFrame)'."))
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
		z := e.z
		z.mu.Lock()
		im := z.images[u]
		var w, h int
		done := im != nil && im.done
		if im != nil {
			w, h = im.w, im.h
		}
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
		if cred, asks := imgCORS(n); foreign && asks {
			if c := e.corsImgs[corsKey(u, cred)]; c != nil && c.done && c.ok {
				foreign = false
			}
		}
		return canvas2d.Image{W: pw, H: ph, Pix: pix}, foreign, true
	}
	if n.Is(atom.Video) {
		return e.videoImage(n) // (the picture showing, once there is one)
	}
	panic(e.vm.NewTypeError("Failed to execute '" + what + "' on 'CanvasRenderingContext2D': The provided value is not of type '(CSSImageValue or HTMLCanvasElement or HTMLImageElement or HTMLVideoElement or ImageBitmap or OffscreenCanvas or SVGImageElement or VideoFrame)'."))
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
	return strings.EqualFold(strings.TrimSpace(n.Attr("crossorigin")), "use-credentials"), true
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
			ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
			defer cancel()
			h := http.Header{"Origin": {page}}
			r, err := fetchVia(ctx, e.z.fetch, &Request{URL: x, Header: h, Referrer: pu, Anonymous: !cred, Dest: "image", Mode: "cors"})
			if err == nil {
				io.Copy(io.Discard, io.LimitReader(r.Body, MaxBody))
				r.Body.Close()
				ok = r.Status >= 200 && r.Status < 300 && corsOK(r.Header, page)
				if ok && cred {
					ok = strings.TrimSpace(r.Header.Get("Access-Control-Allow-Origin")) == page &&
						strings.TrimSpace(r.Header.Get("Access-Control-Allow-Credentials")) == "true"
				}
			}
		}
		e.post(func() {
			c.done, c.ok = true, ok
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
	data *sobek.Object // a Uint8ClampedArray
}

func imageDataOf(o *sobek.Object) *imageData {
	if v := o.GetSymbol(imgDSym); v != nil {
		if d, ok := v.Export().(*imageData); ok {
			return d
		}
	}
	return nil
}

// newImageData is an ImageData of w×h straight pixels (zeroed if pix is
// nil).
func (e *scriptEnv) newImageData(w, h int, pix []byte) *sobek.Object {
	vm := e.vm
	if pix == nil {
		pix = make([]byte, 4*w*h)
	}
	arr, err := vm.New(vm.Get("Uint8ClampedArray"), vm.ToValue(vm.NewArrayBuffer(pix)))
	if err != nil {
		panic(err)
	}
	o := vm.CreateObject(e.protos["ImageData"])
	o.DefineDataPropertySymbol(imgDSym, vm.ToValue(&imageData{w, h, arr}), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	return o
}

// bytes is an ImageData's pixels (the array's own memory).
func (e *scriptEnv) imageBytes(d *imageData) []byte {
	var b []byte
	if err := e.vm.ExportTo(d.data, &b); err != nil {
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

// colorText is a colour as a canvas serialises it: #rrggbb when opaque,
// else rgba().
func colorText(c style.Color) string {
	b := func(f float32) int { return int(math.Round(float64(max(0, min(1, f))) * 255)) }
	if c.A >= 1 {
		const hex = "0123456789abcdef"
		out := []byte{'#'}
		for _, v := range []int{b(c.R), b(c.G), b(c.B)} {
			out = append(out, hex[v>>4], hex[v&15])
		}
		return string(out)
	}
	a := strconv.FormatFloat(math.Round(float64(c.A)*1e6)/1e6, 'f', -1, 64)
	if c.A <= 0 {
		a = "0"
	}
	return "rgba(" + strconv.Itoa(b(c.R)) + ", " + strconv.Itoa(b(c.G)) + ", " + strconv.Itoa(b(c.B)) + ", " + a + ")"
}

func premul(c style.Color) canvas2d.Color { return canvas2d.Straight(c.R, c.G, c.B, c.A) }

// matrixOf is a DOMMatrix2DInit's transform (a..f, or m11..m42).
func matrixOf(o *sobek.Object) icon.Affine {
	get := func(a, b string, def float64) float64 {
		for _, k := range []string{a, b} {
			if v := o.Get(k); v != nil && !sobek.IsUndefined(v) {
				return v.ToFloat()
			}
		}
		return def
	}
	return icon.Affine{get("a", "m11", 1), get("b", "m12", 0), get("c", "m21", 0), get("d", "m22", 1), get("e", "m41", 0), get("f", "m42", 0)}
}
