//go:build linux && !sobek

package web

import (
	"strings"

	gl "github.com/undefinedopcode/zeropoint/web/internal/angle"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// A WebGL extension: the ANGLE (GL ES) extensions it turns on, the WebGL
// versions it's in, and its constants. (Those with methods of their own
// come later.)
type webglExt struct {
	name   string
	gles   []string
	v1, v2 bool
	consts []webglConst
}

var colorBufferConsts = []webglConst{{"FRAMEBUFFER_ATTACHMENT_COMPONENT_TYPE_EXT", 0x8211}, {"UNSIGNED_NORMALIZED_EXT", 0x8C17}}

var webglExts = []webglExt{
	{"EXT_blend_minmax", []string{"GL_EXT_blend_minmax"}, true, false, []webglConst{{"MIN_EXT", 0x8007}, {"MAX_EXT", 0x8008}}},
	{"EXT_color_buffer_float", []string{"GL_EXT_color_buffer_float"}, false, true, nil},
	{"EXT_color_buffer_half_float", []string{"GL_EXT_color_buffer_half_float"}, true, true,
		append([]webglConst{{"RGBA16F_EXT", 0x881A}, {"RGB16F_EXT", 0x881B}}, colorBufferConsts...)},
	{"EXT_float_blend", []string{"GL_EXT_float_blend"}, true, true, nil},
	{"EXT_frag_depth", []string{"GL_EXT_frag_depth"}, true, false, nil},
	{"EXT_shader_texture_lod", []string{"GL_EXT_shader_texture_lod"}, true, false, nil},
	{"EXT_sRGB", []string{"GL_EXT_sRGB"}, true, false, []webglConst{{"SRGB_EXT", 0x8C40}, {"SRGB_ALPHA_EXT", 0x8C42},
		{"SRGB8_ALPHA8_EXT", 0x8C43}, {"FRAMEBUFFER_ATTACHMENT_COLOR_ENCODING_EXT", 0x8210}}},
	{"EXT_texture_filter_anisotropic", []string{"GL_EXT_texture_filter_anisotropic"}, true, true,
		[]webglConst{{"TEXTURE_MAX_ANISOTROPY_EXT", 0x84FE}, {"MAX_TEXTURE_MAX_ANISOTROPY_EXT", 0x84FF}}},
	{"EXT_texture_norm16", []string{"GL_EXT_texture_norm16"}, false, true, []webglConst{{"R16_EXT", 0x822A},
		{"RG16_EXT", 0x822C}, {"RGB16_EXT", 0x8054}, {"RGBA16_EXT", 0x805B}, {"R16_SNORM_EXT", 0x8F98},
		{"RG16_SNORM_EXT", 0x8F99}, {"RGB16_SNORM_EXT", 0x8F9A}, {"RGBA16_SNORM_EXT", 0x8F9B}}},
	{"OES_element_index_uint", []string{"GL_OES_element_index_uint"}, true, false, nil},
	{"OES_standard_derivatives", []string{"GL_OES_standard_derivatives"}, true, false,
		[]webglConst{{"FRAGMENT_SHADER_DERIVATIVE_HINT_OES", 0x8B8B}}},
	{"OES_texture_float", []string{"GL_OES_texture_float"}, true, false, nil},
	{"OES_texture_float_linear", []string{"GL_OES_texture_float_linear"}, true, true, nil},
	{"OES_texture_half_float", []string{"GL_OES_texture_half_float"}, true, false, []webglConst{{"HALF_FLOAT_OES", 0x8D61}}},
	{"OES_texture_half_float_linear", []string{"GL_OES_texture_half_float_linear"}, true, false, nil},
	{"WEBGL_color_buffer_float", []string{"GL_CHROMIUM_color_buffer_float_rgba"}, true, false,
		append([]webglConst{{"RGBA32F_EXT", 0x8814}}, colorBufferConsts...)},
	{"WEBGL_compressed_texture_s3tc", []string{"GL_EXT_texture_compression_dxt1", "GL_ANGLE_texture_compression_dxt3",
		"GL_ANGLE_texture_compression_dxt5"}, true, true, []webglConst{{"COMPRESSED_RGB_S3TC_DXT1_EXT", 0x83F0},
		{"COMPRESSED_RGBA_S3TC_DXT1_EXT", 0x83F1}, {"COMPRESSED_RGBA_S3TC_DXT3_EXT", 0x83F2}, {"COMPRESSED_RGBA_S3TC_DXT5_EXT", 0x83F3}}},
	{"WEBGL_debug_renderer_info", nil, true, true, []webglConst{{"UNMASKED_VENDOR_WEBGL", glUnmaskedVendor},
		{"UNMASKED_RENDERER_WEBGL", glUnmaskedRenderer}}},
	{"WEBGL_depth_texture", []string{"GL_ANGLE_depth_texture"}, true, false, []webglConst{{"UNSIGNED_INT_24_8_WEBGL", 0x84FA}}},
	{"WEBGL_lose_context", nil, true, true, nil}, // (its methods: loseContextExt)
}

// loseExtSym is a WEBGL_lose_context's slot: its context.
var loseExtSym = js.NewSlotKey("loseContext")

// loseContextExt gives WEBGL_lose_context's prototype its methods:
// loseContext loses its context (a webglcontextlost event at its canvas
// soon after: one cancelled lets it be restored), restoreContext gives
// it back, fresh (webglcontextrestored).
func (e *scriptEnv) loseContextExt(p *js.Object) {
	vm := e.vm
	ctx := func(c js.Call, name string) *webglCtx {
		if o := c.This.Object(); o != nil {
			if g, ok := o.Slot(loseExtSym).(*webglCtx); ok {
				return g
			}
		}
		panic(vm.TypeError("Failed to execute '" + name + "' on 'WEBGL_lose_context': Illegal invocation"))
	}
	p.SetOperation("loseContext", 0, func(c js.Call) js.Value {
		g := ctx(c, "loseContext")
		if g.lost {
			g.synth(gl.INVALID_OPERATION)
			return js.Undefined
		}
		g.lost, g.restorable = true, false
		e.post(func() {
			g.restorable = !g.contextEvent("webglcontextlost", true)
		})
		return js.Undefined
	})
	p.SetOperation("restoreContext", 0, func(c js.Call) js.Value {
		g := ctx(c, "restoreContext")
		if !g.lost || !g.restorable {
			g.synth(gl.INVALID_OPERATION)
			return js.Undefined
		}
		g.restorable = false
		e.post(func() {
			if !g.lost {
				return
			}
			b := g.ce.bmp
			fresh, err := gl.New(gl.Options{Version: g.v, Alpha: g.attrs.alpha, Depth: g.attrs.depth, Stencil: g.attrs.stencil, Antialias: g.attrs.antialias}, b.W, b.H)
			if err != nil {
				return
			}
			g.gl.Close()
			g.gl, g.lost, g.supp, g.errs = fresh, false, nil, nil
			for k := range g.names {
				for _, ob := range g.names[k] {
					ob.deleted = true // (its GL objects went with the old context)
				}
				g.names[k] = map[uint32]*glObj{}
			}
			g.exts = map[string]*js.Object{"WEBGL_lose_context": g.exts["WEBGL_lose_context"]}
			g.changed()
			g.contextEvent("webglcontextrestored", false)
		})
		return js.Undefined
	})
}

// contextEvent fires a WebGLContextEvent at the context's canvas (an
// element, or an OffscreenCanvas), giving whether it wasn't cancelled.
func (g *webglCtx) contextEvent(typ string, cancelable bool) bool {
	vm := g.e.vm
	cv := g.o.Get("canvas")
	ctor := vm.Global().Get("WebGLContextEvent")
	if cv.Object() == nil || ctor.Object() == nil {
		return true
	}
	init := vm.NewObject()
	init.Set("cancelable", vm.ToValue(cancelable))
	ev, err := vm.Construct(ctor, vm.ToValue(typ), init.Value())
	if err != nil {
		return true
	}
	r, err := vm.Call(cv.Object().Get("dispatchEvent"), cv, ev.Value())
	return err != nil || r.Truthy()
}

// supported are the extensions this context can turn on, by name.
func (g *webglCtx) supported() []*webglExt {
	if g.supp != nil {
		return g.supp
	}
	have := map[string]bool{}
	g.sync(func() {
		for _, q := range []uint32{gl.EXTENSIONS, gl.REQUESTABLE_EXTENSIONS_ANGLE} {
			for _, x := range strings.Fields(gl.GoString(gl.GetString(q))) {
				have[x] = true
			}
		}
	})
	g.supp = []*webglExt{}
	for i := range webglExts {
		x := &webglExts[i]
		if (g.v == 1 && !x.v1) || (g.v == 2 && !x.v2) {
			continue
		}
		ok := true
		for _, n := range x.gles {
			ok = ok && have[n]
		}
		if ok {
			g.supp = append(g.supp, x)
		}
	}
	return g.supp
}

func webglExtensions(m map[string]glImpl) {
	m["getSupportedExtensions"] = func(a *glArgs) js.Value {
		if a.g.lost {
			return js.Null
		}
		var out []any
		for _, x := range a.g.supported() {
			out = append(out, x.name)
		}
		return a.g.e.vm.ToValue(out)
	}
	m["getExtension"] = func(a *glArgs) js.Value {
		g := a.g
		name := a.arg(0).String()
		if g.lost {
			return js.Null
		}
		for _, x := range g.supported() {
			if !strings.EqualFold(x.name, name) {
				continue
			}
			if o := g.exts[x.name]; o != nil {
				return o.Value()
			}
			gles := x.gles
			g.sync(func() {
				on := map[string]bool{}
				for _, n := range strings.Fields(gl.GoString(gl.GetString(gl.EXTENSIONS))) {
					on[n] = true
				}
				for _, n := range gles {
					if !on[n] {
						gl.RequestExtensionANGLE(gl.CString(n))
					}
				}
			})
			o := g.e.vm.NewObjectWithProto(g.e.webglExtProto(x))
			if x.name == "WEBGL_lose_context" {
				o.SetSlot(loseExtSym, g)
			}
			g.exts[x.name] = o
			return o.Value()
		}
		return js.Null
	}
}

// webglExtProto is an extension's interface object's prototype: its
// constants, and its name as its toStringTag.
func (e *scriptEnv) webglExtProto(x *webglExt) *js.Object {
	if p := e.protos[x.name]; p != nil {
		return p
	}
	p := e.vm.NewObject()
	for _, c := range x.consts {
		p.Define(c.name, e.vm.ToValue(c.v), js.Enumerable)
	}
	p.DefineKey(e.vm.WellKnownSymbol("toStringTag").Key(), e.vm.ToValue(x.name), js.Enumerable)
	if x.name == "WEBGL_lose_context" {
		e.loseContextExt(p)
	}
	e.protos[x.name] = p
	return p
}
