//go:build linux && !jsnew

package web

import (
	"math"
	"unsafe"

	gl "github.com/undefinedopcode/zeropoint/web/internal/angle"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// What getParameter gives, by what's asked.
type glParam uint8

const (
	pInt glParam = iota + 1
	pEnum
	pFloat
	pBool
	pInt64
	pFloats2
	pFloats4
	pInts2
	pInts4
	pBools4
	pString
	pFormats // Uint32Array of COMPRESSED_TEXTURE_FORMATS
	pBuffer
	pFramebuffer
	pRenderbuffer
	pTexture
	pProgram
	pVertexArray
	pSampler
	pTransformFeedback
)

// webglParams are WebGL 1's parameters; webgl2Params WebGL 2's more.
var webglParams = map[uint32]glParam{
	gl.ACTIVE_TEXTURE: pEnum, gl.ALIASED_LINE_WIDTH_RANGE: pFloats2, gl.ALIASED_POINT_SIZE_RANGE: pFloats2,
	gl.ALPHA_BITS: pInt, gl.ARRAY_BUFFER_BINDING: pBuffer, gl.BLEND: pBool, gl.BLEND_COLOR: pFloats4,
	gl.BLEND_DST_ALPHA: pEnum, gl.BLEND_DST_RGB: pEnum, gl.BLEND_EQUATION_ALPHA: pEnum, gl.BLEND_EQUATION_RGB: pEnum,
	gl.BLEND_SRC_ALPHA: pEnum, gl.BLEND_SRC_RGB: pEnum, gl.BLUE_BITS: pInt, gl.COLOR_CLEAR_VALUE: pFloats4,
	gl.COLOR_WRITEMASK: pBools4, gl.COMPRESSED_TEXTURE_FORMATS: pFormats, gl.CULL_FACE: pBool, gl.CULL_FACE_MODE: pEnum,
	gl.CURRENT_PROGRAM: pProgram, gl.DEPTH_BITS: pInt, gl.DEPTH_CLEAR_VALUE: pFloat, gl.DEPTH_FUNC: pEnum,
	gl.DEPTH_RANGE: pFloats2, gl.DEPTH_TEST: pBool, gl.DEPTH_WRITEMASK: pBool, gl.DITHER: pBool,
	gl.ELEMENT_ARRAY_BUFFER_BINDING: pBuffer, gl.FRAMEBUFFER_BINDING: pFramebuffer, gl.FRONT_FACE: pEnum,
	gl.GENERATE_MIPMAP_HINT: pEnum, gl.GREEN_BITS: pInt, gl.IMPLEMENTATION_COLOR_READ_FORMAT: pEnum,
	gl.IMPLEMENTATION_COLOR_READ_TYPE: pEnum, gl.LINE_WIDTH: pFloat, gl.MAX_COMBINED_TEXTURE_IMAGE_UNITS: pInt,
	gl.MAX_CUBE_MAP_TEXTURE_SIZE: pInt, gl.MAX_FRAGMENT_UNIFORM_VECTORS: pInt, gl.MAX_RENDERBUFFER_SIZE: pInt,
	gl.MAX_TEXTURE_IMAGE_UNITS: pInt, gl.MAX_TEXTURE_SIZE: pInt, gl.MAX_VARYING_VECTORS: pInt,
	gl.MAX_VERTEX_ATTRIBS: pInt, gl.MAX_VERTEX_TEXTURE_IMAGE_UNITS: pInt, gl.MAX_VERTEX_UNIFORM_VECTORS: pInt,
	gl.MAX_VIEWPORT_DIMS: pInts2, gl.PACK_ALIGNMENT: pInt, gl.POLYGON_OFFSET_FACTOR: pFloat,
	gl.POLYGON_OFFSET_FILL: pBool, gl.POLYGON_OFFSET_UNITS: pFloat, gl.RED_BITS: pInt,
	gl.RENDERBUFFER_BINDING: pRenderbuffer, gl.RENDERER: pString, gl.SAMPLE_ALPHA_TO_COVERAGE: pBool,
	gl.SAMPLE_BUFFERS: pInt, gl.SAMPLE_COVERAGE: pBool, gl.SAMPLE_COVERAGE_INVERT: pBool,
	gl.SAMPLE_COVERAGE_VALUE: pFloat, gl.SAMPLES: pInt, gl.SCISSOR_BOX: pInts4, gl.SCISSOR_TEST: pBool,
	gl.SHADING_LANGUAGE_VERSION: pString, gl.STENCIL_BACK_FAIL: pEnum, gl.STENCIL_BACK_FUNC: pEnum,
	gl.STENCIL_BACK_PASS_DEPTH_FAIL: pEnum, gl.STENCIL_BACK_PASS_DEPTH_PASS: pEnum, gl.STENCIL_BACK_REF: pInt,
	gl.STENCIL_BACK_VALUE_MASK: pEnum, gl.STENCIL_BACK_WRITEMASK: pEnum, gl.STENCIL_BITS: pInt,
	gl.STENCIL_CLEAR_VALUE: pInt, gl.STENCIL_FAIL: pEnum, gl.STENCIL_FUNC: pEnum, gl.STENCIL_PASS_DEPTH_FAIL: pEnum,
	gl.STENCIL_PASS_DEPTH_PASS: pEnum, gl.STENCIL_REF: pInt, gl.STENCIL_TEST: pBool, gl.STENCIL_VALUE_MASK: pEnum,
	gl.STENCIL_WRITEMASK: pEnum, gl.SUBPIXEL_BITS: pInt, gl.TEXTURE_BINDING_2D: pTexture,
	gl.TEXTURE_BINDING_CUBE_MAP: pTexture, gl.UNPACK_ALIGNMENT: pInt, gl.VENDOR: pString, gl.VERSION: pString,
	gl.VIEWPORT: pInts4,
}

var webgl2Params = map[uint32]glParam{
	gl.COPY_READ_BUFFER_BINDING: pBuffer, gl.COPY_WRITE_BUFFER_BINDING: pBuffer, gl.DRAW_FRAMEBUFFER_BINDING: pFramebuffer,
	gl.FRAGMENT_SHADER_DERIVATIVE_HINT: pEnum, gl.MAX_3D_TEXTURE_SIZE: pInt, gl.MAX_ARRAY_TEXTURE_LAYERS: pInt,
	gl.MAX_COLOR_ATTACHMENTS:                    pInt,
	gl.MAX_COMBINED_FRAGMENT_UNIFORM_COMPONENTS: pInt64, gl.MAX_COMBINED_UNIFORM_BLOCKS: pInt,
	gl.MAX_COMBINED_VERTEX_UNIFORM_COMPONENTS: pInt64, gl.MAX_DRAW_BUFFERS: pInt, gl.MAX_ELEMENT_INDEX: pInt64,
	gl.MAX_ELEMENTS_INDICES: pInt, gl.MAX_ELEMENTS_VERTICES: pInt, gl.MAX_FRAGMENT_INPUT_COMPONENTS: pInt,
	gl.MAX_FRAGMENT_UNIFORM_BLOCKS: pInt, gl.MAX_FRAGMENT_UNIFORM_COMPONENTS: pInt, gl.MAX_PROGRAM_TEXEL_OFFSET: pInt,
	gl.MAX_SAMPLES: pInt, gl.MAX_SERVER_WAIT_TIMEOUT: pInt64, gl.MAX_TEXTURE_LOD_BIAS: pFloat,
	gl.MAX_TRANSFORM_FEEDBACK_INTERLEAVED_COMPONENTS: pInt, gl.MAX_TRANSFORM_FEEDBACK_SEPARATE_ATTRIBS: pInt,
	gl.MAX_TRANSFORM_FEEDBACK_SEPARATE_COMPONENTS: pInt, gl.MAX_UNIFORM_BLOCK_SIZE: pInt64,
	gl.MAX_UNIFORM_BUFFER_BINDINGS: pInt, gl.MAX_VARYING_COMPONENTS: pInt, gl.MAX_VERTEX_OUTPUT_COMPONENTS: pInt,
	gl.MAX_VERTEX_UNIFORM_BLOCKS: pInt, gl.MAX_VERTEX_UNIFORM_COMPONENTS: pInt, gl.MIN_PROGRAM_TEXEL_OFFSET: pInt,
	gl.PACK_ROW_LENGTH: pInt, gl.PACK_SKIP_PIXELS: pInt, gl.PACK_SKIP_ROWS: pInt, gl.PIXEL_PACK_BUFFER_BINDING: pBuffer,
	gl.PIXEL_UNPACK_BUFFER_BINDING: pBuffer, gl.RASTERIZER_DISCARD: pBool, gl.READ_BUFFER: pEnum,
	gl.READ_FRAMEBUFFER_BINDING: pFramebuffer,
	gl.SAMPLER_BINDING:          pSampler, gl.TEXTURE_BINDING_2D_ARRAY: pTexture, gl.TEXTURE_BINDING_3D: pTexture,
	gl.TRANSFORM_FEEDBACK_ACTIVE: pBool, gl.TRANSFORM_FEEDBACK_BINDING: pTransformFeedback,
	gl.TRANSFORM_FEEDBACK_BUFFER_BINDING: pBuffer, gl.TRANSFORM_FEEDBACK_PAUSED: pBool,
	gl.UNIFORM_BUFFER_BINDING: pBuffer, gl.UNIFORM_BUFFER_OFFSET_ALIGNMENT: pInt, gl.UNPACK_IMAGE_HEIGHT: pInt,
	gl.UNPACK_ROW_LENGTH: pInt, gl.UNPACK_SKIP_IMAGES: pInt, gl.UNPACK_SKIP_PIXELS: pInt, gl.UNPACK_SKIP_ROWS: pInt,
	gl.VERTEX_ARRAY_BINDING: pVertexArray, gl.DRAW_BUFFER0: pEnum, gl.DRAW_BUFFER1: pEnum, gl.DRAW_BUFFER2: pEnum,
	gl.DRAW_BUFFER3: pEnum, gl.DRAW_BUFFER4: pEnum, gl.DRAW_BUFFER5: pEnum, gl.DRAW_BUFFER6: pEnum,
	gl.DRAW_BUFFER7: pEnum,
}

// glExtParams are extensions' parameters: asked for without the
// extension turned on, they're INVALID_ENUM.
var glExtParams = map[uint32]struct {
	ext string
	k   glParam
}{
	0x84FF:             {"EXT_texture_filter_anisotropic", pFloat}, // MAX_TEXTURE_MAX_ANISOTROPY_EXT
	0x8B8B:             {"OES_standard_derivatives", pEnum},        // FRAGMENT_SHADER_DERIVATIVE_HINT_OES (WebGL 1)
	0x85B5:             {"OES_vertex_array_object", pVertexArray},  // VERTEX_ARRAY_BINDING_OES
	0x8824:             {"WEBGL_draw_buffers", pInt},               // MAX_DRAW_BUFFERS_WEBGL
	0x8CDF:             {"WEBGL_draw_buffers", pInt},               // MAX_COLOR_ATTACHMENTS_WEBGL
	glUnmaskedVendor:   {"WEBGL_debug_renderer_info", pString},
	glUnmaskedRenderer: {"WEBGL_debug_renderer_info", pString},
}

// getParameter is WebGL's getParameter(pname).
func (g *webglCtx) getParameter(pn uint32) sobek.Value {
	vm := g.e.vm
	switch pn {
	case glUnpackFlipY:
		return vm.ToValue(g.flipY)
	case glUnpackPremultiply:
		return vm.ToValue(g.premul)
	case glUnpackColorspace:
		return vm.ToValue(g.colorspace)
	case gl.VERSION:
		if g.v == 2 {
			return vm.ToValue("WebGL 2.0 (OpenGL ES 3.0 Chromium)")
		}
		return vm.ToValue("WebGL 1.0 (OpenGL ES 2.0 Chromium)")
	case gl.SHADING_LANGUAGE_VERSION:
		if g.v == 2 {
			return vm.ToValue("WebGL GLSL ES 3.00 (OpenGL ES GLSL ES 3.0 Chromium)")
		}
		return vm.ToValue("WebGL GLSL ES 1.0 (OpenGL ES GLSL ES 1.0 Chromium)")
	case gl.VENDOR, gl.RENDERER:
		return vm.ToValue("WebKit" + map[bool]string{true: " WebGL"}[pn == gl.RENDERER])
	case glMaxClientWaitTimeout:
		if g.v == 2 {
			return vm.ToValue(0)
		}
	}
	k, ok := webglParams[pn]
	if !ok && g.v == 2 {
		k, ok = webgl2Params[pn]
	}
	if !ok {
		if x, isExt := glExtParams[pn]; isExt && g.exts[x.ext] != nil {
			k, ok = x.k, true
		}
	}
	if !ok {
		g.synth(gl.INVALID_ENUM)
		return sobek.Null()
	}
	switch k {
	case pString:
		// (The real ones, under WEBGL_debug_renderer_info.)
		var s string
		which := uint32(gl.RENDERER)
		if pn == glUnmaskedVendor {
			which = gl.VENDOR
		}
		g.sync(func() { s = gl.GoString(gl.GetString(which)) })
		return vm.ToValue(s)
	case pFloat, pFloats2, pFloats4:
		var f [4]float32
		g.sync(func() { gl.GetFloatv(pn, unsafe.Pointer(&f[0])) })
		switch k {
		case pFloats2:
			return g.typed("Float32Array", float32Bytes(f[:2]))
		case pFloats4:
			return g.typed("Float32Array", float32Bytes(f[:4]))
		}
		return vm.ToValue(f[0])
	case pBool, pBools4:
		var b [4]uint8
		g.sync(func() { gl.GetBooleanv(pn, unsafe.Pointer(&b[0])) })
		if k == pBools4 {
			return vm.NewArray(b[0] != 0, b[1] != 0, b[2] != 0, b[3] != 0)
		}
		return vm.ToValue(b[0] != 0)
	case pInt64:
		var v int64
		g.sync(func() { gl.GetInteger64v(pn, unsafe.Pointer(&v)) })
		return vm.ToValue(v)
	case pFormats:
		var vals []int32
		g.sync(func() {
			var n int32
			gl.GetIntegerv(gl.NUM_COMPRESSED_TEXTURE_FORMATS, unsafe.Pointer(&n))
			vals = make([]int32, max(1, n))
			if n > 0 {
				gl.GetIntegerv(gl.COMPRESSED_TEXTURE_FORMATS, unsafe.Pointer(&vals[0]))
			}
			vals = vals[:n]
		})
		return g.typed("Uint32Array", int32Bytes(vals))
	}
	var v [4]int32
	g.sync(func() { gl.GetIntegerv(pn, unsafe.Pointer(&v[0])) })
	switch k {
	case pInts2:
		return g.typed("Int32Array", int32Bytes(v[:2]))
	case pInts4:
		return g.typed("Int32Array", int32Bytes(v[:4]))
	case pEnum:
		return vm.ToValue(uint32(v[0]))
	case pBuffer:
		return g.byName(kBuffer, uint32(v[0]))
	case pFramebuffer:
		return g.byName(kFramebuffer, uint32(v[0]))
	case pRenderbuffer:
		return g.byName(kRenderbuffer, uint32(v[0]))
	case pTexture:
		return g.byName(kTexture, uint32(v[0]))
	case pProgram:
		return g.byName(kProgram, uint32(v[0]))
	case pVertexArray:
		return g.byName(kVertexArray, uint32(v[0]))
	case pSampler:
		return g.byName(kSampler, uint32(v[0]))
	case pTransformFeedback:
		return g.byName(kTransformFeedback, uint32(v[0]))
	}
	return vm.ToValue(v[0])
}

func float32Bytes(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		u := math.Float32bits(x)
		b[4*i], b[4*i+1], b[4*i+2], b[4*i+3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
	}
	return b
}

// webglGetters adds the get*Parameter methods.
func webglGetters(m map[string]glImpl) {
	m["getParameter"] = func(a *glArgs) sobek.Value { return a.g.getParameter(a.enum(0)) }
	m["getTexParameter"] = func(a *glArgs) sobek.Value {
		t, pn := a.enum(0), a.enum(1)
		vm := a.g.e.vm
		switch pn {
		case gl.TEXTURE_MAG_FILTER, gl.TEXTURE_MIN_FILTER, gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T:
		case 0x84FE: // TEXTURE_MAX_ANISOTROPY_EXT
			if a.g.exts["EXT_texture_filter_anisotropic"] == nil {
				a.g.synth(gl.INVALID_ENUM)
				return sobek.Null()
			}
			var f float32
			a.g.sync(func() { gl.GetTexParameterfv(t, pn, unsafe.Pointer(&f)) })
			return vm.ToValue(f)
		case gl.TEXTURE_BASE_LEVEL, gl.TEXTURE_COMPARE_FUNC, gl.TEXTURE_COMPARE_MODE, gl.TEXTURE_IMMUTABLE_LEVELS,
			gl.TEXTURE_MAX_LEVEL, gl.TEXTURE_WRAP_R, gl.TEXTURE_IMMUTABLE_FORMAT, gl.TEXTURE_MAX_LOD, gl.TEXTURE_MIN_LOD:
			if a.g.v == 1 {
				a.g.synth(gl.INVALID_ENUM)
				return sobek.Null()
			}
			if pn == gl.TEXTURE_MAX_LOD || pn == gl.TEXTURE_MIN_LOD {
				var f float32
				a.g.sync(func() { gl.GetTexParameterfv(t, pn, unsafe.Pointer(&f)) })
				return vm.ToValue(f)
			}
		default:
			a.g.synth(gl.INVALID_ENUM)
			return sobek.Null()
		}
		var r int32
		a.g.sync(func() { gl.GetTexParameteriv(t, pn, unsafe.Pointer(&r)) })
		if pn == gl.TEXTURE_IMMUTABLE_FORMAT {
			return vm.ToValue(r != 0)
		}
		if pn == gl.TEXTURE_BASE_LEVEL || pn == gl.TEXTURE_MAX_LEVEL || pn == gl.TEXTURE_IMMUTABLE_LEVELS {
			return vm.ToValue(r)
		}
		return vm.ToValue(uint32(r))
	}
	m["getRenderbufferParameter"] = func(a *glArgs) sobek.Value {
		t, pn := a.enum(0), a.enum(1)
		var r int32
		a.g.sync(func() { gl.GetRenderbufferParameteriv(t, pn, unsafe.Pointer(&r)) })
		if pn == gl.RENDERBUFFER_INTERNAL_FORMAT {
			return a.g.e.vm.ToValue(uint32(r))
		}
		return a.g.e.vm.ToValue(r)
	}
	m["getFramebufferAttachmentParameter"] = func(a *glArgs) sobek.Value {
		t, at, pn := a.enum(0), a.enum(1), a.enum(2)
		var r, typ int32
		a.g.sync(func() {
			gl.GetFramebufferAttachmentParameteriv(t, at, gl.FRAMEBUFFER_ATTACHMENT_OBJECT_TYPE, unsafe.Pointer(&typ))
			gl.GetFramebufferAttachmentParameteriv(t, at, pn, unsafe.Pointer(&r))
		})
		vm := a.g.e.vm
		switch pn {
		case gl.FRAMEBUFFER_ATTACHMENT_OBJECT_NAME:
			if typ == gl.TEXTURE {
				return a.g.byName(kTexture, uint32(r))
			}
			if typ == gl.RENDERBUFFER {
				return a.g.byName(kRenderbuffer, uint32(r))
			}
			return sobek.Null()
		case gl.FRAMEBUFFER_ATTACHMENT_OBJECT_TYPE, gl.FRAMEBUFFER_ATTACHMENT_TEXTURE_CUBE_MAP_FACE,
			gl.FRAMEBUFFER_ATTACHMENT_COMPONENT_TYPE, gl.FRAMEBUFFER_ATTACHMENT_COLOR_ENCODING:
			return vm.ToValue(uint32(r))
		}
		return vm.ToValue(r)
	}
	m["getVertexAttrib"] = func(a *glArgs) sobek.Value {
		i, pn := a.enum(0), a.enum(1)
		vm := a.g.e.vm
		switch pn {
		case gl.CURRENT_VERTEX_ATTRIB:
			var f [4]float32
			a.g.sync(func() { gl.GetVertexAttribfv(i, pn, unsafe.Pointer(&f[0])) })
			return a.g.typed("Float32Array", float32Bytes(f[:]))
		case gl.VERTEX_ATTRIB_ARRAY_BUFFER_BINDING:
			var r int32
			a.g.sync(func() { gl.GetVertexAttribiv(i, pn, unsafe.Pointer(&r)) })
			return a.g.byName(kBuffer, uint32(r))
		}
		var r int32
		a.g.sync(func() { gl.GetVertexAttribiv(i, pn, unsafe.Pointer(&r)) })
		switch pn {
		case gl.VERTEX_ATTRIB_ARRAY_ENABLED, gl.VERTEX_ATTRIB_ARRAY_NORMALIZED, gl.VERTEX_ATTRIB_ARRAY_INTEGER:
			return vm.ToValue(r != 0)
		case gl.VERTEX_ATTRIB_ARRAY_TYPE:
			return vm.ToValue(uint32(r))
		}
		return vm.ToValue(r)
	}
	m["getVertexAttribOffset"] = func(a *glArgs) sobek.Value {
		i, pn := a.enum(0), a.enum(1)
		var p unsafe.Pointer
		a.g.sync(func() { gl.GetVertexAttribPointerv(i, pn, unsafe.Pointer(&p)) })
		return a.g.e.vm.ToValue(int64(uintptr(p)))
	}
	m["getUniform"] = func(a *glArgs) sobek.Value {
		p := a.obj(0, kProgram, false)
		if !a.usable(p, gl.INVALID_VALUE) {
			return sobek.Null()
		}
		v := a.arg(1)
		o, _ := v.(*sobek.Object)
		var l *glLoc
		if o != nil {
			if x := o.GetSymbol(glLocSym); x != nil {
				l, _ = x.Export().(*glLoc)
			}
		}
		if l == nil {
			a.typeErr(1, "WebGLUniformLocation")
		}
		if l.p != p || l.links != p.links {
			a.g.synth(gl.INVALID_OPERATION)
			return sobek.Null()
		}
		return a.g.uniformValue(p.name, l.loc)
	}
}

// uniformValue reads a uniform as getUniform gives it: by its type, a
// number, boolean, or typed array or array of them.
func (g *webglCtx) uniformValue(prog uint32, loc int32) sobek.Value {
	vm := g.e.vm
	// Its type: the active uniform at that location.
	var typ uint32
	g.sync(func() {
		var n int32
		gl.GetProgramiv(prog, gl.ACTIVE_UNIFORMS, unsafe.Pointer(&n))
		buf := make([]byte, 256)
		for i := range uint32(n) {
			var ln, size int32
			var t uint32
			gl.GetActiveUniform(prog, i, int32(len(buf)), unsafe.Pointer(&ln), unsafe.Pointer(&size), unsafe.Pointer(&t), unsafe.Pointer(&buf[0]))
			name := string(buf[:ln])
			base := name
			if len(base) > 3 && base[len(base)-3:] == "[0]" {
				base = base[:len(base)-3]
			}
			for j := range size {
				nm := base
				if size > 1 || name != base {
					nm = base + "[" + itoa(int(j)) + "]"
				}
				if gl.GetUniformLocation(prog, gl.CString(nm)) == loc {
					typ = t
					return
				}
			}
		}
	})
	count, kind := uniformShape(typ)
	if count == 0 {
		g.synth(gl.INVALID_OPERATION)
		return sobek.Null()
	}
	switch kind {
	case 'f':
		f := make([]float32, 16)
		g.sync(func() { gl.GetUniformfv(prog, loc, unsafe.Pointer(&f[0])) })
		if count == 1 {
			return vm.ToValue(f[0])
		}
		return g.typed("Float32Array", float32Bytes(f[:count]))
	case 'u':
		u := make([]int32, 4)
		g.sync(func() { gl.GetUniformuiv(prog, loc, unsafe.Pointer(&u[0])) })
		if count == 1 {
			return vm.ToValue(uint32(u[0]))
		}
		return g.typed("Uint32Array", int32Bytes(u[:count]))
	}
	iv := make([]int32, 4)
	g.sync(func() { gl.GetUniformiv(prog, loc, unsafe.Pointer(&iv[0])) })
	if kind == 'b' {
		if count == 1 {
			return vm.ToValue(iv[0] != 0)
		}
		out := make([]any, count)
		for i := range count {
			out[i] = iv[i] != 0
		}
		return vm.NewArray(out...)
	}
	if count == 1 {
		return vm.ToValue(iv[0])
	}
	return g.typed("Int32Array", int32Bytes(iv[:count]))
}

// uniformShape is a uniform type's element count and kind: f(loat),
// i(nt, samplers too), u(nsigned) or b(ool).
func uniformShape(t uint32) (int, byte) {
	switch t {
	case gl.FLOAT:
		return 1, 'f'
	case gl.FLOAT_VEC2:
		return 2, 'f'
	case gl.FLOAT_VEC3:
		return 3, 'f'
	case gl.FLOAT_VEC4, gl.FLOAT_MAT2:
		return 4, 'f'
	case gl.FLOAT_MAT3:
		return 9, 'f'
	case gl.FLOAT_MAT4:
		return 16, 'f'
	case gl.FLOAT_MAT2x3, gl.FLOAT_MAT3x2:
		return 6, 'f'
	case gl.FLOAT_MAT2x4, gl.FLOAT_MAT4x2:
		return 8, 'f'
	case gl.FLOAT_MAT3x4, gl.FLOAT_MAT4x3:
		return 12, 'f'
	case gl.INT, gl.SAMPLER_2D, gl.SAMPLER_CUBE, gl.SAMPLER_3D, gl.SAMPLER_2D_ARRAY, gl.SAMPLER_2D_SHADOW,
		gl.SAMPLER_CUBE_SHADOW, gl.SAMPLER_2D_ARRAY_SHADOW, gl.INT_SAMPLER_2D, gl.INT_SAMPLER_3D, gl.INT_SAMPLER_CUBE,
		gl.INT_SAMPLER_2D_ARRAY, gl.UNSIGNED_INT_SAMPLER_2D, gl.UNSIGNED_INT_SAMPLER_3D, gl.UNSIGNED_INT_SAMPLER_CUBE,
		gl.UNSIGNED_INT_SAMPLER_2D_ARRAY:
		return 1, 'i'
	case gl.INT_VEC2:
		return 2, 'i'
	case gl.INT_VEC3:
		return 3, 'i'
	case gl.INT_VEC4:
		return 4, 'i'
	case gl.UNSIGNED_INT:
		return 1, 'u'
	case gl.UNSIGNED_INT_VEC2:
		return 2, 'u'
	case gl.UNSIGNED_INT_VEC3:
		return 3, 'u'
	case gl.UNSIGNED_INT_VEC4:
		return 4, 'u'
	case gl.BOOL:
		return 1, 'b'
	case gl.BOOL_VEC2:
		return 2, 'b'
	case gl.BOOL_VEC3:
		return 3, 'b'
	case gl.BOOL_VEC4:
		return 4, 'b'
	}
	return 0, 0
}
