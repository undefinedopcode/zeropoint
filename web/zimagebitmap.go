package web

// ImageBitmap and createImageBitmap: an image's pixels, decoded and
// cropped (and scaled, or flipped) ahead of drawing.

import (
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

type imageBitmap struct {
	img     canvas2d.Image // premultiplied
	foreign bool           // it would taint a canvas
	closed  bool
}

var bitmapSym = js.NewSlotKey("bitmap")

func bitmapOf(v js.Value) *imageBitmap {
	if o := v.Object(); o != nil {
		if x := o.Slot(bitmapSym); x != nil {
			if b, ok := x.(*imageBitmap); ok {
				return b
			}
		}
	}
	return nil
}

// bitmapCrop is how createImageBitmap was asked to cut and size its
// source.
type bitmapCrop struct {
	sx, sy, sw, sh float64 // the source rectangle (crop), if cropped
	cropped        bool
	rw, rh         int // resizeWidth and resizeHeight (0: not given)
	flip           bool
	smooth         bool // resizeQuality isn't pixelated
	asIs           bool // imageOrientation "none": a photo isn't turned as its EXIF says
}

// size is the bitmap's, from a source of w by h: ok, unless it's too
// large to make.
func (bc bitmapCrop) size(srcW, srcH int) (w, h int, ok bool) {
	sw, sh := float64(srcW), float64(srcH)
	if bc.cropped {
		sw, sh = bc.sw, bc.sh
	}
	// (floats till they're known to fit)
	fw, fh := math.Round(sw), math.Round(sh)
	switch {
	case bc.rw > 0 && bc.rh > 0:
		fw, fh = float64(bc.rw), float64(bc.rh)
	case bc.rw > 0:
		fw, fh = float64(bc.rw), math.Ceil(float64(bc.rw)*sh/sw)
	case bc.rh > 0:
		fw, fh = math.Ceil(float64(bc.rh)*sw/sh), float64(bc.rh)
	}
	fw, fh = max(1, fw), max(1, fh)
	if !(fw <= canvas2d.MaxSide && fh <= canvas2d.MaxSide && fw*fh <= canvas2d.MaxArea) {
		return 0, 0, false
	}
	return int(fw), int(fh), true
}

// apply makes the bitmap's pixels from a source's (of a size that's ok).
func (bc bitmapCrop) apply(src canvas2d.Image) canvas2d.Image {
	sx, sy, sw, sh := 0.0, 0.0, float64(src.W), float64(src.H)
	if bc.cropped {
		sx, sy, sw, sh = bc.sx, bc.sy, bc.sw, bc.sh
	}
	w, h, _ := bc.size(src.W, src.H)
	out := canvas2d.NewBitmap(w, h)
	if !bc.cropped && w == src.W && h == src.H {
		copy(out.Pix, src.Pix)
	} else {
		c := canvas2d.New(out)
		c.S.Smoothing = bc.smooth
		c.DrawImage(src, sx, sy, sw, sh, 0, 0, float64(w), float64(h))
	}
	if bc.flip {
		row := make([]byte, 4*w)
		for y := range h / 2 {
			a, b := out.Pix[4*w*y:4*w*(y+1)], out.Pix[4*w*(h-1-y):4*w*(h-y)]
			copy(row, a)
			copy(a, b)
			copy(b, row)
		}
	}
	return canvas2d.Image{W: w, H: h, Pix: out.Pix}
}

func (e *scriptEnv) newBitmap(b *imageBitmap) *js.Object {
	o := e.vm.NewObjectWithProto(e.protos["ImageBitmap"])
	o.SetSlot(bitmapSym, b)
	return o
}

func (e *scriptEnv) setupImageBitmap() {
	vm := e.vm
	p := vm.NewObject()
	e.protos["ImageBitmap"] = p
	f := ctorFunc(vm, func(c js.Call) *js.Object {
		panic(vm.TypeError("Failed to construct 'ImageBitmap': Illegal constructor"))
	}).Object()
	e.ifaceObject("ImageBitmap", f, p)
	get := func(c js.Call) *imageBitmap {
		if b := bitmapOf(c.This); b != nil {
			return b
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	getter := func(name string, v func(b *imageBitmap) int) {
		g := vm.ToValue(func(c js.Call) js.Value {
			b := get(c)
			if b.closed {
				return vm.ToValue(0)
			}
			return vm.ToValue(v(b))
		})
		p.DefineAccessor(name, g.Object(), nil, js.Enumerable|js.Configurable)
	}
	getter("width", func(b *imageBitmap) int { return b.img.W })
	getter("height", func(b *imageBitmap) int { return b.img.H })
	p.Define("close", vm.ToValue(func(c js.Call) js.Value {
		b := get(c)
		b.closed, b.img = true, canvas2d.Image{}
		return js.Undefined
	}), js.Default)

	const what = "createImageBitmap"
	vm.Global().Define(what, vm.ToValue(func(c js.Call) js.Value {
		pr, resolve, reject := vm.NewPromise()
		fail := func(err *js.Object) js.Value { reject(err.Value()); return vm.ToValue(pr) }
		if len(c.Args) < 1 {
			return fail(vm.NewError("TypeError", "Failed to execute 'createImageBitmap' on 'Window': 1 argument required, but only 0 present."))
		}
		var bc bitmapCrop
		bc.smooth = true
		opts := c.Arg(1)
		if len(c.Args) >= 3 && !(len(c.Args) == 3 && isObj(c.Arg(2))) {
			if len(c.Args) < 5 {
				return fail(vm.NewError("TypeError", "Failed to execute 'createImageBitmap' on 'Window': Overload resolution failed."))
			}
			bc.cropped = true
			bc.sx, bc.sy, bc.sw, bc.sh = c.Arg(1).ToNumber(), c.Arg(2).ToNumber(), c.Arg(3).ToNumber(), c.Arg(4).ToNumber()
			opts = c.Arg(5)
			if bc.sw == 0 || bc.sh == 0 || !canvas2d.Finite(bc.sw, bc.sh) {
				which := "width"
				if bc.sw != 0 {
					which = "height"
				}
				return fail(e.rangeErr("Failed to execute 'createImageBitmap' on 'Window': The crop rect " + which + " is 0."))
			}
			if bc.sw < 0 {
				bc.sx, bc.sw = bc.sx+bc.sw, -bc.sw
			}
			if bc.sh < 0 {
				bc.sy, bc.sh = bc.sy+bc.sh, -bc.sh
			}
		}
		if o := opts.Object(); o != nil {
			num := func(k string) (int, bool) {
				v := o.Get(k)
				if v.IsUndefined() {
					return 0, true
				}
				n := v.ToInteger()
				return int(n), n > 0 && n < 1<<15
			}
			var ok1, ok2 bool
			bc.rw, ok1 = num("resizeWidth")
			bc.rh, ok2 = num("resizeHeight")
			if !ok1 || !ok2 {
				return fail(e.domErr("InvalidStateError", "Failed to execute 'createImageBitmap' on 'Window': The resize width or height is 0."))
			}
			if v := o.Get("imageOrientation"); !v.IsUndefined() {
				s := v.String()
				bc.flip, bc.asIs = s == "flipY", s == "none"
			}
			if v := o.Get("resizeQuality"); !v.IsUndefined() && v.String() == "pixelated" {
				bc.smooth = false
			}
		}
		src := c.Arg(0)
		done := func(img canvas2d.Image, foreign bool) {
			if img.W == 0 || img.H == 0 {
				reject(e.domErr("InvalidStateError", "Failed to execute 'createImageBitmap' on 'Window': The source image width or height is 0.").Value())
				return
			}
			if _, _, ok := bc.size(img.W, img.H); !ok {
				reject(e.domErr("InvalidStateError", "Failed to execute 'createImageBitmap' on 'Window': The ImageBitmap could not be allocated.").Value())
				return
			}
			resolve(e.newBitmap(&imageBitmap{img: bc.apply(img), foreign: foreign}).Value())
		}
		// A Blob: decoded off the script's thread.
		if o := src.Object(); o != nil {
			if blob := vm.Global().Get("Blob").Object(); blob != nil && vm.InstanceOf(o.Value(), blob) && !e.blobBytesFn.IsUndefined() {
				data := bufferBytes(e.call(e.blobBytesFn, js.Undefined, o.Value()))
				go func() {
					decode := decodeImage
					if bc.asIs {
						decode = decodeUnturned
					}
					img, _, err := decode(data)
					var pix canvas2d.Image
					if err == nil {
						w, h, px := zp.NewImage(img).Pixels()
						pix = canvas2d.Image{W: w, H: h, Pix: px}
					}
					e.post(func() {
						if err != nil {
							reject(e.domErr("InvalidStateError", "The source image could not be decoded.").Value())
							return
						}
						done(pix, false)
					})
				}()
				return vm.ToValue(pr)
			}
			if d := imageDataOf(o); d != nil {
				pix := premulBytes(e.imageBytes(d))
				done(canvas2d.Image{W: d.w, H: d.h, Pix: pix}, false)
				return vm.ToValue(pr)
			}
		}
		var img canvas2d.Image
		var foreign, ok bool
		func() {
			defer func() {
				if r := recover(); r != nil {
					var ex js.Value
					switch x := r.(type) {
					case *js.Exception:
						ex = x.Value()
					case *js.Object:
						ex = x.Value()
					default:
						panic(r)
					}
					reject(ex)
					ok = false
					img.W = -1
				}
			}()
			img, foreign, ok = e.imageSource(src, what)
			if n := e.nodeOf(src); bc.asIs && ok && !foreign && n != nil && (n.Is(atom.Img) || n.Is(atom.Image)) {
				e.z.mu.Lock()
				orient := 0
				if im := e.z.images[e.z.resolve(strings.TrimSpace(n.Attr("src")))]; im != nil {
					orient = im.orient
				}
				e.z.mu.Unlock()
				if orient > 1 {
					img.W, img.H, img.Pix = unturn(img.W, img.H, img.Pix, orient)
				}
			}
		}()
		switch {
		case img.W < 0:
		case !ok:
			reject(e.domErr("InvalidStateError", "Failed to execute 'createImageBitmap' on 'Window': The image element contains no image data.").Value())
		default:
			// A copy: the source may be drawn on, or change, after.
			done(canvas2d.Image{W: img.W, H: img.H, Pix: append([]byte(nil), img.Pix...)}, foreign)
		}
		return vm.ToValue(pr)
	}), js.Default)
}

func isObj(v js.Value) bool { return v.Object() != nil }

// premulBytes is straight RGBA premultiplied (a new slice).
func premulBytes(b []byte) []byte {
	out := make([]byte, len(b))
	for i := 0; i+3 < len(b); i += 4 {
		a := uint32(b[i+3])
		for c := range 3 {
			out[i+c] = byte((uint32(b[i+c])*a + 127) / 255)
		}
		out[i+3] = b[i+3]
	}
	return out
}
