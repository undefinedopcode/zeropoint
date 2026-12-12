//go:build linux && !sobek

package web

import (
	"math"
	"unsafe"

	gl "github.com/undefinedopcode/zeropoint/web/internal/angle"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Textures: uploads from views, pixel unpack buffers and TexImageSources
// (images, canvases, ImageBitmaps, ImageData), as WebGL unpacks them.

func webglTextures(m map[string]glImpl) {
	m["texParameterf"] = func(a *glArgs) js.Value {
		t, pn, v := a.enum(0), a.enum(1), a.float(2)
		a.g.do(func() { gl.TexParameterf(t, pn, v) })
		return js.Undefined
	}
	m["texParameteri"] = func(a *glArgs) js.Value {
		t, pn, v := a.enum(0), a.enum(1), a.int(2)
		a.g.do(func() { gl.TexParameteri(t, pn, v) })
		return js.Undefined
	}
	m["generateMipmap"] = func(a *glArgs) js.Value { t := a.enum(0); a.g.do(func() { gl.GenerateMipmap(t) }); return js.Undefined }
	m["copyTexImage2D"] = func(a *glArgs) js.Value {
		t, l, f, x, y, w, h, b := a.enum(0), a.int(1), a.enum(2), a.int(3), a.int(4), a.int(5), a.int(6), a.int(7)
		a.g.do(func() { gl.CopyTexImage2D(t, l, f, x, y, w, h, b) })
		return js.Undefined
	}
	m["copyTexSubImage2D"] = func(a *glArgs) js.Value {
		t, l, xo, yo, x, y, w, h := a.enum(0), a.int(1), a.int(2), a.int(3), a.int(4), a.int(5), a.int(6), a.int(7)
		a.g.do(func() { gl.CopyTexSubImage2D(t, l, xo, yo, x, y, w, h) })
		return js.Undefined
	}
	m["copyTexSubImage3D"] = func(a *glArgs) js.Value {
		var v [9]int32
		for i := 1; i < 9; i++ {
			v[i] = a.int(i)
		}
		t := a.enum(0)
		a.g.do(func() { gl.CopyTexSubImage3D(t, v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8]) })
		return js.Undefined
	}
	m["texStorage2D"] = func(a *glArgs) js.Value {
		t, l, f, w, h := a.enum(0), a.int(1), a.enum(2), a.int(3), a.int(4)
		a.g.do(func() { gl.TexStorage2D(t, l, f, w, h) })
		return js.Undefined
	}
	m["texStorage3D"] = func(a *glArgs) js.Value {
		t, l, f, w, h, d := a.enum(0), a.int(1), a.enum(2), a.int(3), a.int(4), a.int(5)
		a.g.do(func() { gl.TexStorage3D(t, l, f, w, h, d) })
		return js.Undefined
	}

	// texImage2D(target, level, internalformat, format, type, source), or
	// (target, level, internalformat, width, height, border, format, type,
	// pixels | pboOffset | source [, srcOffset]).
	m["texImage2D"] = func(a *glArgs) js.Value {
		t, l, inf := a.enum(0), a.int(1), a.int(2)
		if a.n() < 9 {
			f, ty := a.enum(3), a.enum(4)
			a.g.texFromSource(a, 5, f, ty, -1, -1, 1, func(w, h, _ int32, p unsafe.Pointer) {
				gl.TexImage2D(t, l, inf, w, h, 0, f, ty, p)
			})
			return js.Undefined
		}
		w, h, b, f, ty := a.int(3), a.int(4), a.int(5), a.enum(6), a.enum(7)
		a.g.texUpload(a, 8, f, ty, w, h, 1, false, func(n int32, p unsafe.Pointer) {
			gl.TexImage2DRobustANGLE(t, l, inf, w, h, b, f, ty, n, p)
		}, func(p unsafe.Pointer) { gl.TexImage2D(t, l, inf, w, h, b, f, ty, p) }, func(w, h, _ int32, p unsafe.Pointer) {
			gl.TexImage2D(t, l, inf, w, h, b, f, ty, p)
		})
		return js.Undefined
	}
	m["texSubImage2D"] = func(a *glArgs) js.Value {
		t, l, x, y := a.enum(0), a.int(1), a.int(2), a.int(3)
		if a.n() < 9 {
			f, ty := a.enum(4), a.enum(5)
			a.g.texFromSource(a, 6, f, ty, -1, -1, 1, func(w, h, _ int32, p unsafe.Pointer) {
				gl.TexSubImage2D(t, l, x, y, w, h, f, ty, p)
			})
			return js.Undefined
		}
		w, h, f, ty := a.int(4), a.int(5), a.enum(6), a.enum(7)
		a.g.texUpload(a, 8, f, ty, w, h, 1, true, func(n int32, p unsafe.Pointer) {
			gl.TexSubImage2DRobustANGLE(t, l, x, y, w, h, f, ty, n, p)
		}, func(p unsafe.Pointer) { gl.TexSubImage2D(t, l, x, y, w, h, f, ty, p) }, func(w, h, _ int32, p unsafe.Pointer) {
			gl.TexSubImage2D(t, l, x, y, w, h, f, ty, p)
		})
		return js.Undefined
	}
	m["texImage3D"] = func(a *glArgs) js.Value {
		t, l, inf, w, h, d, b, f, ty := a.enum(0), a.int(1), a.int(2), a.int(3), a.int(4), a.int(5), a.int(6), a.enum(7), a.enum(8)
		a.g.texUpload(a, 9, f, ty, w, h, d, false, func(n int32, p unsafe.Pointer) {
			gl.TexImage3DRobustANGLE(t, l, inf, w, h, d, b, f, ty, n, p)
		}, func(p unsafe.Pointer) { gl.TexImage3D(t, l, inf, w, h, d, b, f, ty, p) }, func(w, h, d int32, p unsafe.Pointer) {
			gl.TexImage3D(t, l, inf, w, h, d, b, f, ty, p)
		})
		return js.Undefined
	}
	m["texSubImage3D"] = func(a *glArgs) js.Value {
		t, l, x, y, z, w, h, d, f, ty := a.enum(0), a.int(1), a.int(2), a.int(3), a.int(4), a.int(5), a.int(6), a.int(7), a.enum(8), a.enum(9)
		a.g.texUpload(a, 10, f, ty, w, h, d, true, func(n int32, p unsafe.Pointer) {
			gl.TexSubImage3DRobustANGLE(t, l, x, y, z, w, h, d, f, ty, n, p)
		}, func(p unsafe.Pointer) { gl.TexSubImage3D(t, l, x, y, z, w, h, d, f, ty, p) }, func(w, h, d int32, p unsafe.Pointer) {
			gl.TexSubImage3D(t, l, x, y, z, w, h, d, f, ty, p)
		})
		return js.Undefined
	}

	// The compressed forms: a view (WebGL 2: with srcOffset and
	// srcLengthOverride), or WebGL 2's imageSize and pboOffset.
	compressed := func(a *glArgs, i int, f func(n int32, p unsafe.Pointer)) {
		if a.g.v == 2 {
			if a.arg(i).Object() == nil {
				size, off := a.int(i), a.i64(i+1)
				a.g.unpacked(true, false, func() { f(size, gl.Offset(off)) })
				return
			}
		}
		b, k := a.view(i, false)
		if a.g.v == 2 && a.n() > i+1 {
			if b = a.subView(b, viewElem(k), i+1); b == nil {
				return
			}
		}
		a.g.unpacked(false, false, func() { f(int32(len(b)), ptr(b)) })
	}
	m["compressedTexImage2D"] = func(a *glArgs) js.Value {
		t, l, f, w, h, b := a.enum(0), a.int(1), a.enum(2), a.int(3), a.int(4), a.int(5)
		compressed(a, 6, func(n int32, p unsafe.Pointer) { gl.CompressedTexImage2D(t, l, f, w, h, b, n, p) })
		return js.Undefined
	}
	m["compressedTexSubImage2D"] = func(a *glArgs) js.Value {
		t, l, x, y, w, h, f := a.enum(0), a.int(1), a.int(2), a.int(3), a.int(4), a.int(5), a.enum(6)
		compressed(a, 7, func(n int32, p unsafe.Pointer) { gl.CompressedTexSubImage2D(t, l, x, y, w, h, f, n, p) })
		return js.Undefined
	}
	m["compressedTexImage3D"] = func(a *glArgs) js.Value {
		t, l, f, w, h, d, b := a.enum(0), a.int(1), a.enum(2), a.int(3), a.int(4), a.int(5), a.int(6)
		compressed(a, 7, func(n int32, p unsafe.Pointer) { gl.CompressedTexImage3D(t, l, f, w, h, d, b, n, p) })
		return js.Undefined
	}
	m["compressedTexSubImage3D"] = func(a *glArgs) js.Value {
		t, l, x, y, z, w, h, d, f := a.enum(0), a.int(1), a.int(2), a.int(3), a.int(4), a.int(5), a.int(6), a.int(7), a.enum(8)
		compressed(a, 9, func(n int32, p unsafe.Pointer) { gl.CompressedTexSubImage3D(t, l, x, y, z, w, h, d, f, n, p) })
		return js.Undefined
	}
}

// unpacked runs an upload on the GL thread, if a pixel unpack buffer is
// bound when pbo says the upload reads one (and isn't when it reads
// client memory): INVALID_OPERATION otherwise. tight sets the unpack
// state to tightly packed rows for the upload (for pixels made here).
func (g *webglCtx) unpacked(pbo, tight bool, f func()) {
	ok := true
	g.sync(func() {
		var b int32
		if g.v == 2 {
			gl.GetIntegerv(gl.PIXEL_UNPACK_BUFFER_BINDING, unsafe.Pointer(&b))
		}
		if (b != 0) != pbo {
			ok = false
			return
		}
		if !tight {
			f()
			return
		}
		pn := []uint32{gl.UNPACK_ALIGNMENT}
		if g.v == 2 {
			pn = append(pn, gl.UNPACK_ROW_LENGTH, gl.UNPACK_IMAGE_HEIGHT, gl.UNPACK_SKIP_PIXELS, gl.UNPACK_SKIP_ROWS, gl.UNPACK_SKIP_IMAGES)
		}
		saved := make([]int32, len(pn))
		for i, p := range pn {
			gl.GetIntegerv(p, unsafe.Pointer(&saved[i]))
			gl.PixelStorei(p, map[bool]int32{true: 1}[p == gl.UNPACK_ALIGNMENT])
		}
		f()
		for i, p := range pn {
			gl.PixelStorei(p, saved[i])
		}
	})
	if !ok {
		g.synth(gl.INVALID_OPERATION)
	}
}

// texUpload is texImage's long forms, their argument i being: a view (or
// null), with WebGL 2's srcOffset; a pboOffset (WebGL 2); or a
// TexImageSource. view uploads it from client memory (with its size),
// pbo from the unpack buffer, src from pixels made here.
func (g *webglCtx) texUpload(a *glArgs, i int, f, ty uint32, w, h, d int32, sub bool,
	view func(int32, unsafe.Pointer), pbo func(unsafe.Pointer), src func(w, h, d int32, p unsafe.Pointer)) {
	v := a.arg(i)
	o := v.Object()
	isObj := o != nil
	switch {
	case !isObj && g.v == 2 && !v.IsNull() && !v.IsUndefined():
		off := a.i64(i)
		if off < 0 {
			g.synth(gl.INVALID_VALUE)
			return
		}
		g.unpacked(true, false, func() { pbo(gl.Offset(off)) })
		return
	case !isObj:
		if !v.IsNull() {
			a.typeErr(i, "ArrayBufferView")
		}
		if sub {
			g.synth(gl.INVALID_VALUE)
			return
		}
		g.unpacked(false, false, func() { view(0, nil) })
		return
	}
	b, k := viewBytes(o.Value())
	if k == notView {
		if g.v == 1 {
			a.typeErr(i, "ArrayBufferView")
		}
		g.texFromSource(a, i, f, ty, w, h, d, src)
		return
	}
	if g.v == 2 && a.n() > i+1 {
		off := a.i64(i+1) * int64(viewElem(k))
		if off < 0 || off > int64(len(b)) {
			g.synth(gl.INVALID_VALUE)
			return
		}
		b = b[off:]
	}
	if !viewTypeOK(ty, k) {
		g.synth(gl.INVALID_OPERATION)
		return
	}
	if (g.flipY || g.premul) && i >= 9 { // 3D uploads from views can't be flipped or premultiplied
		g.synth(gl.INVALID_OPERATION)
		return
	}
	if g.flipY || (g.premul && f == gl.RGBA && ty == gl.UNSIGNED_BYTE) {
		b = g.unpackView(b, f, ty, int(w), int(h))
	}
	g.unpacked(false, false, func() { view(int32(len(b)), ptr(b)) })
}

// viewTypeOK says whether a view of kind k may hold pixels of type t.
func viewTypeOK(t uint32, k viewKind) bool {
	switch t {
	case gl.UNSIGNED_INT_24_8, gl.UNSIGNED_INT_2_10_10_10_REV, gl.UNSIGNED_INT_10F_11F_11F_REV, gl.UNSIGNED_INT_5_9_9_9_REV:
		return k == viewUint32
	case gl.FLOAT_32_UNSIGNED_INT_24_8_REV:
		return k == notView // only null
	case gl.HALF_FLOAT, 0x8D61:
		return k == viewUint16
	}
	return readTypeOK(t, k)
}

// unpackView is a view's pixels as UNPACK_FLIP_Y_WEBGL and (for RGBA8)
// UNPACK_PREMULTIPLY_ALPHA_WEBGL say: a copy, rows flipped and alpha
// premultiplied.
func (g *webglCtx) unpackView(b []byte, f, ty uint32, w, h int) []byte {
	var align, rowLen int32 = 4, 0
	g.sync(func() {
		gl.GetIntegerv(gl.UNPACK_ALIGNMENT, unsafe.Pointer(&align))
		if g.v == 2 {
			gl.GetIntegerv(gl.UNPACK_ROW_LENGTH, unsafe.Pointer(&rowLen))
		}
	})
	bpp := pixelBytes(f, ty)
	if bpp == 0 || w <= 0 || h <= 0 {
		return b
	}
	cols := w
	if rowLen > 0 {
		cols = int(rowLen)
	}
	stride := (cols*bpp + int(align) - 1) / int(align) * int(align)
	need := stride*(h-1) + w*bpp
	if len(b) < need {
		return b // GL refuses it, for its size
	}
	out := append([]byte(nil), b...)
	if g.premul && f == gl.RGBA && ty == gl.UNSIGNED_BYTE {
		for y := range h {
			r := out[y*stride : y*stride+4*w]
			for x := 0; x < len(r); x += 4 {
				al := uint32(r[x+3])
				r[x], r[x+1], r[x+2] = byte((uint32(r[x])*al+127)/255), byte((uint32(r[x+1])*al+127)/255), byte((uint32(r[x+2])*al+127)/255)
			}
		}
	}
	if g.flipY {
		row := w * bpp
		for y := range h / 2 {
			top, bot := out[y*stride:y*stride+row], out[(h-1-y)*stride:(h-1-y)*stride+row]
			for x := range row {
				top[x], bot[x] = bot[x], top[x]
			}
		}
	}
	return out
}

// pixelBytes is a pixel's size in format f and type t (0: unknown).
func pixelBytes(f, t uint32) int {
	switch t {
	case gl.UNSIGNED_SHORT_5_6_5, gl.UNSIGNED_SHORT_4_4_4_4, gl.UNSIGNED_SHORT_5_5_5_1:
		return 2
	case gl.UNSIGNED_INT_2_10_10_10_REV, gl.UNSIGNED_INT_10F_11F_11F_REV, gl.UNSIGNED_INT_5_9_9_9_REV, gl.UNSIGNED_INT_24_8:
		return 4
	case gl.FLOAT_32_UNSIGNED_INT_24_8_REV:
		return 8
	}
	n := channels(f)
	switch t {
	case gl.UNSIGNED_BYTE, gl.BYTE:
		return n
	case gl.UNSIGNED_SHORT, gl.SHORT, gl.HALF_FLOAT, 0x8D61:
		return 2 * n
	case gl.UNSIGNED_INT, gl.INT, gl.FLOAT:
		return 4 * n
	}
	return 0
}

// channels is how many components format f has.
func channels(f uint32) int {
	switch f {
	case gl.RGBA, gl.RGBA_INTEGER, 0x8C42: // SRGB_ALPHA_EXT
		return 4
	case gl.RGB, gl.RGB_INTEGER, 0x8C40: // SRGB_EXT
		return 3
	case gl.RG, gl.RG_INTEGER, gl.LUMINANCE_ALPHA:
		return 2
	case gl.RED, gl.RED_INTEGER, gl.ALPHA, gl.LUMINANCE, gl.DEPTH_COMPONENT:
		return 1
	case gl.DEPTH_STENCIL:
		return 1
	}
	return 0
}

// texFromSource uploads a TexImageSource (argument i), converted to
// format f and type ty, rows flipped and alpha (un)premultiplied as the
// unpack settings say. w, h and d are WebGL 2's size for it (-1: the
// source's own); a 3D upload takes its layers from the source's rows,
// h at a time.
func (g *webglCtx) texFromSource(a *glArgs, i int, f, ty uint32, w, h, d int32, up func(w, h, d int32, p unsafe.Pointer)) {
	sw, sh, pix, premul := g.texSource(a, i)
	if pix == nil {
		return
	}
	if w < 0 {
		w, h = int32(sw), int32(sh)
	}
	if w < 0 || h < 0 || d < 0 {
		g.synth(gl.INVALID_VALUE)
		return
	}
	// Straight or premultiplied, as asked.
	px := make([]byte, len(pix))
	copy(px, pix)
	switch {
	case premul && !g.premul:
		for j := 0; j < len(px); j += 4 {
			if al := px[j+3]; al != 0 && al != 255 {
				for c := range 3 {
					px[j+c] = byte(min(255, (uint32(px[j+c])*255+uint32(al)/2)/uint32(al)))
				}
			}
		}
	case !premul && g.premul:
		for j := 0; j < len(px); j += 4 {
			al := uint32(px[j+3])
			for c := range 3 {
				px[j+c] = byte((uint32(px[j+c])*al + 127) / 255)
			}
		}
	}
	if g.flipY {
		row := 4 * sw
		for y := range sh / 2 {
			top, bot := px[y*row:(y+1)*row], px[(sh-1-y)*row:(sh-y)*row]
			for x := range row {
				top[x], bot[x] = bot[x], top[x]
			}
		}
	}
	// w×(h·d) of it: cropped, or past its edges transparent.
	W, H := int(w), int(h)*int(d)
	if W != sw || H != sh {
		out := make([]byte, 4*W*H)
		for y := range min(H, sh) {
			copy(out[4*W*y:4*W*y+4*min(W, sw)], px[4*sw*y:])
		}
		px = out
	}
	b, ok := packPixels(px, f, ty)
	if !ok {
		g.synth(gl.INVALID_OPERATION)
		return
	}
	g.unpacked(false, true, func() { up(w, h, d, ptr(b)) })
}

// texSource is a TexImageSource's pixels (RGBA8, rows top first) and
// whether they're premultiplied; nil when it has none yet (an image
// still loading: nothing is uploaded).
func (g *webglCtx) texSource(a *glArgs, i int) (w, h int, pix []byte, premul bool) {
	v := a.arg(i)
	if o := v.Object(); o != nil {
		if id := imageDataOf(o); id != nil {
			b, _ := viewBytes(id.data.Value())
			return id.w, id.h, b, false
		}
	}
	img, foreign, ok := g.e.imageSource(v, a.name)
	if !ok {
		return 0, 0, nil, false
	}
	if foreign {
		panic(g.e.domErr("SecurityError", "Failed to execute '"+a.name+"' on '"+g.iface+"': The image element contains cross-origin data, and may not be loaded."))
	}
	return img.W, img.H, img.Pix, true
}

// packPixels converts straight or premultiplied RGBA8 to format f and
// type t, tightly packed; false for a pair it can't (integer formats
// aren't uploaded from sources).
func packPixels(px []byte, f, t uint32) ([]byte, bool) {
	n := len(px) / 4
	// The components each pixel gives, as indices into RGBA.
	var comps []int
	switch f {
	case gl.RGBA, 0x8C42:
		comps = []int{0, 1, 2, 3}
	case gl.RGB, 0x8C40:
		comps = []int{0, 1, 2}
	case gl.RG:
		comps = []int{0, 1}
	case gl.RED, gl.LUMINANCE:
		comps = []int{0}
	case gl.ALPHA:
		comps = []int{3}
	case gl.LUMINANCE_ALPHA:
		comps = []int{0, 3}
	default:
		return nil, false
	}
	if f == gl.RGBA && t == gl.UNSIGNED_BYTE {
		return px, true
	}
	switch t {
	case gl.UNSIGNED_BYTE:
		out := make([]byte, n*len(comps))
		for p := range n {
			for c, k := range comps {
				out[p*len(comps)+c] = px[4*p+k]
			}
		}
		return out, true
	case gl.FLOAT, gl.HALF_FLOAT, 0x8D61:
		size := 4
		if t != gl.FLOAT {
			size = 2
		}
		out := make([]byte, n*len(comps)*size)
		for p := range n {
			for c, k := range comps {
				v := float32(px[4*p+k]) / 255
				o := out[(p*len(comps)+c)*size:]
				if size == 4 {
					u := math.Float32bits(v)
					o[0], o[1], o[2], o[3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
				} else {
					u := half(v)
					o[0], o[1] = byte(u), byte(u>>8)
				}
			}
		}
		return out, true
	case gl.UNSIGNED_SHORT_5_6_5, gl.UNSIGNED_SHORT_4_4_4_4, gl.UNSIGNED_SHORT_5_5_5_1:
		if (t == gl.UNSIGNED_SHORT_5_6_5) != (f == gl.RGB) || (t != gl.UNSIGNED_SHORT_5_6_5 && f != gl.RGBA) {
			return nil, false
		}
		out := make([]byte, 2*n)
		for p := range n {
			r, g, b, a := uint16(px[4*p]), uint16(px[4*p+1]), uint16(px[4*p+2]), uint16(px[4*p+3])
			var u uint16
			switch t {
			case gl.UNSIGNED_SHORT_5_6_5:
				u = (r>>3)<<11 | (g>>2)<<5 | b>>3
			case gl.UNSIGNED_SHORT_4_4_4_4:
				u = (r>>4)<<12 | (g>>4)<<8 | (b>>4)<<4 | a>>4
			default:
				u = (r>>3)<<11 | (g>>3)<<6 | (b>>3)<<1 | a>>7
			}
			out[2*p], out[2*p+1] = byte(u), byte(u>>8)
		}
		return out, true
	}
	return nil, false
}

// half is v as an IEEE half float (v in [0, 1]).
func half(v float32) uint16 {
	if v <= 0 {
		return 0
	}
	b := math.Float32bits(v)
	e := int((b>>23)&0xff) - 127 + 15
	mant := b & 0x7fffff
	if e <= 0 {
		// Subnormal.
		mant |= 0x800000
		s := uint(14 - e)
		return uint16((mant + (1 << (s - 1))) >> s)
	}
	h := uint32(e)<<10 | mant>>13
	if mant&0x1000 != 0 { // round to nearest
		h++
	}
	return uint16(h)
}
