//go:build linux && !jsnew

package web

import (
	"strings"

	gl "github.com/undefinedopcode/zeropoint/web/internal/angle"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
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
	m["getSupportedExtensions"] = func(a *glArgs) sobek.Value {
		if a.g.lost {
			return sobek.Null()
		}
		var out []any
		for _, x := range a.g.supported() {
			out = append(out, x.name)
		}
		return a.g.e.vm.NewArray(out...)
	}
	m["getExtension"] = func(a *glArgs) sobek.Value {
		g := a.g
		name := a.arg(0).String()
		if g.lost {
			return sobek.Null()
		}
		for _, x := range g.supported() {
			if !strings.EqualFold(x.name, name) {
				continue
			}
			if o := g.exts[x.name]; o != nil {
				return o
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
			o := g.e.vm.CreateObject(g.e.webglExtProto(x))
			g.exts[x.name] = o
			return o
		}
		return sobek.Null()
	}
}

// webglExtProto is an extension's interface object's prototype: its
// constants, and its name as its toStringTag.
func (e *scriptEnv) webglExtProto(x *webglExt) *sobek.Object {
	if p := e.protos[x.name]; p != nil {
		return p
	}
	p := e.vm.NewObject()
	for _, c := range x.consts {
		p.DefineDataProperty(c.name, e.vm.ToValue(c.v), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
	}
	p.DefineDataPropertySymbol(sobek.SymToStringTag, e.vm.ToValue(x.name), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
	e.protos[x.name] = p
	return p
}
