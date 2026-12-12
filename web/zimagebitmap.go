//go:build !jsnew

package web

// ImageBitmap and createImageBitmap: an image's pixels, decoded and
// cropped (and scaled, or flipped) ahead of drawing.

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

type imageBitmap struct {
	img     canvas2d.Image // premultiplied
	foreign bool           // it would taint a canvas
	closed  bool
}

var bitmapSym = sobek.NewSymbol("bitmap")

func bitmapOf(v sobek.Value) *imageBitmap {
	if o, ok := v.(*sobek.Object); ok {
		if x := o.GetSymbol(bitmapSym); x != nil {
			if b, ok := x.Export().(*imageBitmap); ok {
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
}

// apply makes the bitmap's pixels from a source's.
func (bc bitmapCrop) apply(src canvas2d.Image) canvas2d.Image {
	sx, sy, sw, sh := 0.0, 0.0, float64(src.W), float64(src.H)
	if bc.cropped {
		sx, sy, sw, sh = bc.sx, bc.sy, bc.sw, bc.sh
	}
	w, h := int(math.Round(sw)), int(math.Round(sh))
	switch {
	case bc.rw > 0 && bc.rh > 0:
		w, h = bc.rw, bc.rh
	case bc.rw > 0:
		w, h = bc.rw, int(math.Ceil(float64(bc.rw)*sh/sw))
	case bc.rh > 0:
		w, h = int(math.Ceil(float64(bc.rh)*sw/sh)), bc.rh
	}
	w, h = max(1, w), max(1, h)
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

func (e *scriptEnv) newBitmap(b *imageBitmap) *sobek.Object {
	o := e.vm.CreateObject(e.protos["ImageBitmap"])
	o.DefineDataPropertySymbol(bitmapSym, e.vm.ToValue(b), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	return o
}

func (e *scriptEnv) setupImageBitmap() {
	vm := e.vm
	p := vm.NewObject()
	e.protos["ImageBitmap"] = p
	f := vm.ToValue(func(c sobek.ConstructorCall) *sobek.Object {
		panic(vm.NewTypeError("Failed to construct 'ImageBitmap': Illegal constructor"))
	}).(*sobek.Object)
	e.ifaceObject("ImageBitmap", f, p)
	get := func(c sobek.FunctionCall) *imageBitmap {
		if b := bitmapOf(c.This); b != nil {
			return b
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	getter := func(name string, v func(b *imageBitmap) int) {
		g := vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			b := get(c)
			if b.closed {
				return vm.ToValue(0)
			}
			return vm.ToValue(v(b))
		})
		p.DefineAccessorProperty(name, g, nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	getter("width", func(b *imageBitmap) int { return b.img.W })
	getter("height", func(b *imageBitmap) int { return b.img.H })
	p.DefineDataProperty("close", vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		b := get(c)
		b.closed, b.img = true, canvas2d.Image{}
		return sobek.Undefined()
	}), sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)

	const what = "createImageBitmap"
	vm.GlobalObject().DefineDataProperty(what, vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		pr, resolve, reject := vm.NewPromise()
		fail := func(err *sobek.Object) sobek.Value { reject(err); return vm.ToValue(pr) }
		if len(c.Arguments) < 1 {
			return fail(vm.NewTypeError("Failed to execute 'createImageBitmap' on 'Window': 1 argument required, but only 0 present."))
		}
		var bc bitmapCrop
		bc.smooth = true
		opts := c.Argument(1)
		if len(c.Arguments) >= 3 && !(len(c.Arguments) == 3 && isObj(c.Argument(2))) {
			if len(c.Arguments) < 5 {
				return fail(vm.NewTypeError("Failed to execute 'createImageBitmap' on 'Window': Overload resolution failed."))
			}
			bc.cropped = true
			bc.sx, bc.sy, bc.sw, bc.sh = c.Argument(1).ToFloat(), c.Argument(2).ToFloat(), c.Argument(3).ToFloat(), c.Argument(4).ToFloat()
			opts = c.Argument(5)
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
		if o, ok := opts.(*sobek.Object); ok {
			num := func(k string) (int, bool) {
				v := o.Get(k)
				if v == nil || sobek.IsUndefined(v) {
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
			if v := o.Get("imageOrientation"); v != nil && v.String() == "flipY" {
				bc.flip = true
			}
			if v := o.Get("resizeQuality"); v != nil && v.String() == "pixelated" {
				bc.smooth = false
			}
		}
		src := c.Argument(0)
		done := func(img canvas2d.Image, foreign bool) {
			if img.W == 0 || img.H == 0 {
				reject(e.domErr("InvalidStateError", "Failed to execute 'createImageBitmap' on 'Window': The source image width or height is 0."))
				return
			}
			resolve(e.newBitmap(&imageBitmap{img: bc.apply(img), foreign: foreign}))
		}
		// A Blob: decoded off the script's thread.
		if o, ok := src.(*sobek.Object); ok {
			if blob, _ := vm.Get("Blob").(*sobek.Object); blob != nil && vm.InstanceOf(o, blob) && e.blobBytesFn != nil {
				data := bufferBytes(e.call(e.blobBytesFn, sobek.Undefined(), o))
				go func() {
					img, _, err := image.Decode(bytes.NewReader(data))
					var pix canvas2d.Image
					if err == nil {
						w, h, px := zp.NewImage(img).Pixels()
						pix = canvas2d.Image{W: w, H: h, Pix: px}
					}
					e.post(func() {
						if err != nil {
							reject(e.domErr("InvalidStateError", "The source image could not be decoded."))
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
					if ex, isObj := r.(*sobek.Object); isObj {
						reject(ex)
						ok = false
						img.W = -1
						return
					}
					panic(r)
				}
			}()
			img, foreign, ok = e.imageSource(src, what)
		}()
		switch {
		case img.W < 0:
		case !ok:
			reject(e.domErr("InvalidStateError", "Failed to execute 'createImageBitmap' on 'Window': The image element contains no image data."))
		default:
			// A copy: the source may be drawn on, or change, after.
			done(canvas2d.Image{W: img.W, H: img.H, Pix: append([]byte(nil), img.Pix...)}, foreign)
		}
		return vm.ToValue(pr)
	}), sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
}

func isObj(v sobek.Value) bool { _, ok := v.(*sobek.Object); return ok }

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
