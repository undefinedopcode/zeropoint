//go:build linux && !jsnew

package web

import (
	"strings"
	"unsafe"

	gl "github.com/undefinedopcode/zeropoint/web/internal/angle"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// webglImpls are the methods of both contexts (zwebgl2.go adds WebGL 2's).
func webglImpls() map[string]glImpl {
	m := map[string]glImpl{}
	webglState(m)
	webglObjects(m)
	webglPrograms(m)
	webglBuffers(m)
	webglUniforms(m)
	webglDraw(m)
	webglGetters(m)
	webglTextures(m)
	webglExtensions(m)
	webgl2(m)
	return m
}

// ----------------------------------------------------------------- state

func webglState(m map[string]glImpl) {
	m["activeTexture"] = func(a *glArgs) sobek.Value { t := a.enum(0); a.g.do(func() { gl.ActiveTexture(t) }); return nil }
	m["blendColor"] = func(a *glArgs) sobek.Value {
		r, g, b, al := a.float(0), a.float(1), a.float(2), a.float(3)
		a.g.do(func() { gl.BlendColor(r, g, b, al) })
		return nil
	}
	m["blendEquation"] = func(a *glArgs) sobek.Value { e := a.enum(0); a.g.do(func() { gl.BlendEquation(e) }); return nil }
	m["blendEquationSeparate"] = func(a *glArgs) sobek.Value {
		c, al := a.enum(0), a.enum(1)
		a.g.do(func() { gl.BlendEquationSeparate(c, al) })
		return nil
	}
	m["blendFunc"] = func(a *glArgs) sobek.Value {
		s, d := a.enum(0), a.enum(1)
		a.g.do(func() { gl.BlendFunc(s, d) })
		return nil
	}
	m["blendFuncSeparate"] = func(a *glArgs) sobek.Value {
		s, d, sa, da := a.enum(0), a.enum(1), a.enum(2), a.enum(3)
		a.g.do(func() { gl.BlendFuncSeparate(s, d, sa, da) })
		return nil
	}
	m["clearColor"] = func(a *glArgs) sobek.Value {
		r, g, b, al := a.float(0), a.float(1), a.float(2), a.float(3)
		a.g.do(func() { gl.ClearColor(r, g, b, al) })
		return nil
	}
	m["clearDepth"] = func(a *glArgs) sobek.Value { d := a.float(0); a.g.do(func() { gl.ClearDepthf(d) }); return nil }
	m["clearStencil"] = func(a *glArgs) sobek.Value { s := a.int(0); a.g.do(func() { gl.ClearStencil(s) }); return nil }
	m["colorMask"] = func(a *glArgs) sobek.Value {
		r, g, b, al := a.bool(0), a.bool(1), a.bool(2), a.bool(3)
		a.g.do(func() { gl.ColorMask(r, g, b, al) })
		return nil
	}
	m["cullFace"] = func(a *glArgs) sobek.Value { e := a.enum(0); a.g.do(func() { gl.CullFace(e) }); return nil }
	m["depthFunc"] = func(a *glArgs) sobek.Value { e := a.enum(0); a.g.do(func() { gl.DepthFunc(e) }); return nil }
	m["depthMask"] = func(a *glArgs) sobek.Value { b := a.bool(0); a.g.do(func() { gl.DepthMask(b) }); return nil }
	m["depthRange"] = func(a *glArgs) sobek.Value {
		n, f := a.float(0), a.float(1)
		a.g.do(func() { gl.DepthRangef(n, f) })
		return nil
	}
	m["disable"] = func(a *glArgs) sobek.Value { e := a.enum(0); a.g.do(func() { gl.Disable(e) }); return nil }
	m["enable"] = func(a *glArgs) sobek.Value { e := a.enum(0); a.g.do(func() { gl.Enable(e) }); return nil }
	m["frontFace"] = func(a *glArgs) sobek.Value { e := a.enum(0); a.g.do(func() { gl.FrontFace(e) }); return nil }
	m["hint"] = func(a *glArgs) sobek.Value {
		t, md := a.enum(0), a.enum(1)
		a.g.do(func() { gl.Hint(t, md) })
		return nil
	}
	m["lineWidth"] = func(a *glArgs) sobek.Value { w := a.float(0); a.g.do(func() { gl.LineWidth(w) }); return nil }
	m["polygonOffset"] = func(a *glArgs) sobek.Value {
		f, u := a.float(0), a.float(1)
		a.g.do(func() { gl.PolygonOffset(f, u) })
		return nil
	}
	m["sampleCoverage"] = func(a *glArgs) sobek.Value {
		v, i := a.float(0), a.bool(1)
		a.g.do(func() { gl.SampleCoverage(v, i) })
		return nil
	}
	m["scissor"] = func(a *glArgs) sobek.Value {
		x, y, w, h := a.int(0), a.int(1), a.int(2), a.int(3)
		a.g.do(func() { gl.Scissor(x, y, w, h) })
		return nil
	}
	m["viewport"] = func(a *glArgs) sobek.Value {
		x, y, w, h := a.int(0), a.int(1), a.int(2), a.int(3)
		a.g.do(func() { gl.Viewport(x, y, w, h) })
		return nil
	}
	m["stencilFunc"] = func(a *glArgs) sobek.Value {
		f, r, mk := a.enum(0), a.int(1), a.enum(2)
		a.g.do(func() { gl.StencilFunc(f, r, mk) })
		return nil
	}
	m["stencilFuncSeparate"] = func(a *glArgs) sobek.Value {
		fc, f, r, mk := a.enum(0), a.enum(1), a.int(2), a.enum(3)
		a.g.do(func() { gl.StencilFuncSeparate(fc, f, r, mk) })
		return nil
	}
	m["stencilMask"] = func(a *glArgs) sobek.Value { mk := a.enum(0); a.g.do(func() { gl.StencilMask(mk) }); return nil }
	m["stencilMaskSeparate"] = func(a *glArgs) sobek.Value {
		f, mk := a.enum(0), a.enum(1)
		a.g.do(func() { gl.StencilMaskSeparate(f, mk) })
		return nil
	}
	m["stencilOp"] = func(a *glArgs) sobek.Value {
		f, zf, zp := a.enum(0), a.enum(1), a.enum(2)
		a.g.do(func() { gl.StencilOp(f, zf, zp) })
		return nil
	}
	m["stencilOpSeparate"] = func(a *glArgs) sobek.Value {
		fc, f, zf, zp := a.enum(0), a.enum(1), a.enum(2), a.enum(3)
		a.g.do(func() { gl.StencilOpSeparate(fc, f, zf, zp) })
		return nil
	}
	m["isEnabled"] = func(a *glArgs) sobek.Value {
		e := a.enum(0)
		var r bool
		a.g.sync(func() { r = gl.IsEnabled(e) })
		return a.g.e.vm.ToValue(r)
	}
	m["pixelStorei"] = func(a *glArgs) sobek.Value {
		p, v := a.enum(0), a.int(1)
		switch p {
		case glUnpackFlipY:
			a.g.flipY = v != 0
		case glUnpackPremultiply:
			a.g.premul = v != 0
		case glUnpackColorspace:
			if v != gl.NONE && v != glBrowserDefault {
				a.g.synth(gl.INVALID_VALUE)
				return nil
			}
			a.g.colorspace = uint32(v)
		default:
			a.g.do(func() { gl.PixelStorei(p, v) })
		}
		return nil
	}
	m["finish"] = func(a *glArgs) sobek.Value { a.g.sync(func() { gl.Finish() }); return nil }
	m["flush"] = func(a *glArgs) sobek.Value { a.g.do(func() { gl.Flush() }); a.g.gl.Flush(); return nil }
	m["getError"] = func(a *glArgs) sobek.Value {
		g := a.g
		if len(g.errs) > 0 {
			e := g.errs[0]
			g.errs = g.errs[1:]
			return g.e.vm.ToValue(e)
		}
		if g.lost {
			return g.e.vm.ToValue(gl.NO_ERROR)
		}
		var e uint32
		g.sync(func() { e = gl.GetError() })
		return g.e.vm.ToValue(e)
	}
	m["isContextLost"] = func(a *glArgs) sobek.Value { return a.g.e.vm.ToValue(a.g.lost) }
	m["getContextAttributes"] = func(a *glArgs) sobek.Value {
		g := a.g
		if g.lost {
			return sobek.Null()
		}
		o := g.e.vm.NewObject()
		at := g.attrs
		for _, kv := range []struct {
			k string
			v any
		}{{"alpha", at.alpha}, {"antialias", at.antialias}, {"depth", at.depth}, {"desynchronized", at.desynchronized},
			{"failIfMajorPerformanceCaveat", at.failIfMajorPerformanceCaveat}, {"powerPreference", at.powerPreference},
			{"premultipliedAlpha", at.premultipliedAlpha}, {"preserveDrawingBuffer", at.preserveDrawingBuffer},
			{"stencil", at.stencil}, {"xrCompatible", at.xrCompatible}} {
			o.Set(kv.k, kv.v)
		}
		return o
	}
	m["drawingBufferStorage"] = func(a *glArgs) sobek.Value {
		// Only the buffer as it is (RGBA8, the canvas's size).
		f, w, h := a.enum(0), a.int(1), a.int(2)
		cw, ch := a.g.gl.Size()
		if f != gl.RGBA8 || int(w) != cw || int(h) != ch {
			a.g.synth(gl.INVALID_ENUM)
		}
		return nil
	}
	m["vertexAttribPointer"] = func(a *glArgs) sobek.Value {
		i, sz, t, n, st, off := a.enum(0), a.int(1), a.enum(2), a.bool(3), a.int(4), a.i64(5)
		a.g.do(func() { gl.VertexAttribPointer(i, sz, t, n, st, gl.Offset(off)) })
		return nil
	}
	m["enableVertexAttribArray"] = func(a *glArgs) sobek.Value {
		i := a.enum(0)
		a.g.do(func() { gl.EnableVertexAttribArray(i) })
		return nil
	}
	m["disableVertexAttribArray"] = func(a *glArgs) sobek.Value {
		i := a.enum(0)
		a.g.do(func() { gl.DisableVertexAttribArray(i) })
		return nil
	}
	m["vertexAttrib1f"] = func(a *glArgs) sobek.Value {
		i, x := a.enum(0), a.float(1)
		a.g.do(func() { gl.VertexAttrib1f(i, x) })
		return nil
	}
	m["vertexAttrib2f"] = func(a *glArgs) sobek.Value {
		i, x, y := a.enum(0), a.float(1), a.float(2)
		a.g.do(func() { gl.VertexAttrib2f(i, x, y) })
		return nil
	}
	m["vertexAttrib3f"] = func(a *glArgs) sobek.Value {
		i, x, y, z := a.enum(0), a.float(1), a.float(2), a.float(3)
		a.g.do(func() { gl.VertexAttrib3f(i, x, y, z) })
		return nil
	}
	m["vertexAttrib4f"] = func(a *glArgs) sobek.Value {
		i, x, y, z, w := a.enum(0), a.float(1), a.float(2), a.float(3), a.float(4)
		a.g.do(func() { gl.VertexAttrib4f(i, x, y, z, w) })
		return nil
	}
	for n, f := range map[string]func(uint32, unsafe.Pointer){"vertexAttrib1fv": gl.VertexAttrib1fv,
		"vertexAttrib2fv": gl.VertexAttrib2fv, "vertexAttrib3fv": gl.VertexAttrib3fv, "vertexAttrib4fv": gl.VertexAttrib4fv} {
		k, f := int(n[len("vertexAttrib")]-'0'), f
		m[n] = func(a *glArgs) sobek.Value {
			i, v := a.enum(0), a.floats(1)
			if len(v) < 4*k {
				a.g.synth(gl.INVALID_VALUE)
				return nil
			}
			a.g.do(func() { f(i, ptr(v)) })
			return nil
		}
	}
}

// --------------------------------------------------------------- objects

func webglObjects(m map[string]glImpl) {
	type kindFns struct {
		k      glKind
		create string
		gen    func() uint32
		del    func(uint32)
		is     func(uint32) bool
	}
	one := func(f func(int32, unsafe.Pointer)) func() uint32 {
		return func() uint32 { var n uint32; f(1, unsafe.Pointer(&n)); return n }
	}
	delOne := func(f func(int32, unsafe.Pointer)) func(uint32) {
		return func(n uint32) { f(1, unsafe.Pointer(&n)) }
	}
	for _, k := range []kindFns{
		{kBuffer, "Buffer", one(gl.GenBuffers), delOne(gl.DeleteBuffers), gl.IsBuffer},
		{kFramebuffer, "Framebuffer", one(gl.GenFramebuffers), delOne(gl.DeleteFramebuffers), gl.IsFramebuffer},
		{kRenderbuffer, "Renderbuffer", one(gl.GenRenderbuffers), delOne(gl.DeleteRenderbuffers), gl.IsRenderbuffer},
		{kTexture, "Texture", one(gl.GenTextures), delOne(gl.DeleteTextures), gl.IsTexture},
		{kProgram, "Program", gl.CreateProgram, gl.DeleteProgram, gl.IsProgram},
		{kQuery, "Query", one(gl.GenQueries), delOne(gl.DeleteQueries), gl.IsQuery},
		{kSampler, "Sampler", one(gl.GenSamplers), delOne(gl.DeleteSamplers), gl.IsSampler},
		{kTransformFeedback, "TransformFeedback", one(gl.GenTransformFeedbacks), delOne(gl.DeleteTransformFeedbacks), gl.IsTransformFeedback},
		{kVertexArray, "VertexArray", one(gl.GenVertexArrays), delOne(gl.DeleteVertexArrays), gl.IsVertexArray},
	} {
		k := k
		m["create"+k.create] = func(a *glArgs) sobek.Value {
			var n uint32
			a.g.sync(func() { n = k.gen() })
			if o := a.g.object(k.k, n); o != nil {
				return o
			}
			return sobek.Null()
		}
		m["delete"+k.create] = func(a *glArgs) sobek.Value {
			ob := a.obj(0, k.k, true)
			if ob == nil || ob.deleted {
				return nil
			}
			if ob.g != a.g {
				a.g.synth(gl.INVALID_OPERATION)
				return nil
			}
			ob.deleted = true
			delete(a.g.names[k.k], ob.name)
			n := ob.name
			a.g.do(func() { k.del(n) })
			return nil
		}
		m["is"+k.create] = func(a *glArgs) sobek.Value {
			ob := a.obj(0, k.k, true)
			if ob == nil || ob.deleted || ob.g != a.g {
				return sobek.FalseValue()
			}
			var r bool
			n := ob.name
			a.g.sync(func() { r = k.is(n) })
			return a.g.e.vm.ToValue(r)
		}
	}
	m["createShader"] = func(a *glArgs) sobek.Value {
		t := a.enum(0)
		if t != gl.VERTEX_SHADER && t != gl.FRAGMENT_SHADER {
			a.g.synth(gl.INVALID_ENUM)
			return sobek.Null()
		}
		var n uint32
		a.g.sync(func() { n = gl.CreateShader(t) })
		if o := a.g.object(kShader, n); o != nil {
			return o
		}
		return sobek.Null()
	}
	m["deleteShader"] = func(a *glArgs) sobek.Value {
		ob := a.obj(0, kShader, true)
		if ob == nil || ob.deleted {
			return nil
		}
		if ob.g != a.g {
			a.g.synth(gl.INVALID_OPERATION)
			return nil
		}
		ob.deleted = true
		delete(a.g.names[kShader], ob.name)
		n := ob.name
		a.g.do(func() { gl.DeleteShader(n) })
		return nil
	}
	m["isShader"] = func(a *glArgs) sobek.Value {
		ob := a.obj(0, kShader, true)
		return a.g.e.vm.ToValue(ob != nil && !ob.deleted && ob.g == a.g)
	}
	bind := func(name string, k glKind, f func(uint32, uint32)) {
		m[name] = func(a *glArgs) sobek.Value {
			t := a.enum(0)
			n, ok := a.objName(1, k, gl.INVALID_OPERATION)
			if !ok {
				return nil
			}
			a.g.do(func() { f(t, n) })
			return nil
		}
	}
	bind("bindBuffer", kBuffer, gl.BindBuffer)
	bind("bindFramebuffer", kFramebuffer, gl.BindFramebuffer)
	bind("bindRenderbuffer", kRenderbuffer, gl.BindRenderbuffer)
	bind("bindTexture", kTexture, gl.BindTexture)
	bind("bindSampler", kSampler, gl.BindSampler)
	bind("bindTransformFeedback", kTransformFeedback, gl.BindTransformFeedback)
	m["bindVertexArray"] = func(a *glArgs) sobek.Value {
		n, ok := a.objName(0, kVertexArray, gl.INVALID_OPERATION)
		if !ok {
			return nil
		}
		a.g.do(func() { gl.BindVertexArray(n) })
		return nil
	}

	m["framebufferRenderbuffer"] = func(a *glArgs) sobek.Value {
		t, at, rt := a.enum(0), a.enum(1), a.enum(2)
		n, ok := a.objName(3, kRenderbuffer, gl.INVALID_OPERATION)
		if !ok {
			return nil
		}
		a.g.do(func() { gl.FramebufferRenderbuffer(t, at, rt, n) })
		return nil
	}
	m["framebufferTexture2D"] = func(a *glArgs) sobek.Value {
		t, at, tt := a.enum(0), a.enum(1), a.enum(2)
		n, ok := a.objName(3, kTexture, gl.INVALID_OPERATION)
		lv := a.int(4)
		if !ok {
			return nil
		}
		a.g.do(func() { gl.FramebufferTexture2D(t, at, tt, n, lv) })
		return nil
	}
	m["checkFramebufferStatus"] = func(a *glArgs) sobek.Value {
		t := a.enum(0)
		var r uint32
		a.g.sync(func() { r = gl.CheckFramebufferStatus(t) })
		return a.g.e.vm.ToValue(r)
	}
	m["renderbufferStorage"] = func(a *glArgs) sobek.Value {
		t, f, w, h := a.enum(0), a.enum(1), a.int(2), a.int(3)
		a.g.do(func() { gl.RenderbufferStorage(t, f, w, h) })
		return nil
	}
}

// ------------------------------------------------------ shaders, programs

// glslOK says whether a shader's source, its comments left out, has only
// GLSL ES's characters (WebGL 1 refuses others with INVALID_VALUE).
func glslOK(src string) bool {
	in := 0 // 1: a line comment, 2: a block comment
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch in {
		case 1:
			if c == '\n' || c == '\r' {
				in = 0
			}
			continue
		case 2:
			if c == '*' && i+1 < len(src) && src[i+1] == '/' {
				in = 0
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				in = 1
				i++
				continue
			}
			if src[i+1] == '*' {
				in = 2
				i++
				continue
			}
		}
		if c >= 32 && c <= 126 && c != '"' && c != '$' && c != '\'' && c != '@' && c != '\\' && c != '`' {
			continue
		}
		switch c {
		case '\t', '\n', '\v', '\f', '\r':
			continue
		case '\\': // a line continuation
			continue
		}
		return false
	}
	return true
}

func webglPrograms(m map[string]glImpl) {
	vm := func(a *glArgs) *sobek.Runtime { return a.g.e.vm }
	// prog and shader are arguments that must be objects (not null).
	use := func(a *glArgs, i int, k glKind) (*glObj, bool) {
		ob := a.obj(i, k, false)
		return ob, a.usable(ob, gl.INVALID_VALUE)
	}
	m["shaderSource"] = func(a *glArgs) sobek.Value {
		s, ok := use(a, 0, kShader)
		src := a.arg(1).String()
		if !ok {
			return nil
		}
		if !glslOK(src) && a.g.v == 1 {
			a.g.synth(gl.INVALID_VALUE)
			return nil
		}
		s.src = src
		n := s.name
		a.g.do(func() { gl.ShaderSourceString(n, src) })
		return nil
	}
	m["getShaderSource"] = func(a *glArgs) sobek.Value {
		s, ok := use(a, 0, kShader)
		if !ok {
			return sobek.Null()
		}
		return vm(a).ToValue(s.src)
	}
	m["compileShader"] = func(a *glArgs) sobek.Value {
		if s, ok := use(a, 0, kShader); ok {
			n := s.name
			a.g.do(func() { gl.CompileShader(n) })
		}
		return nil
	}
	pair := func(name string, f func(uint32, uint32)) {
		m[name] = func(a *glArgs) sobek.Value {
			p, ok := use(a, 0, kProgram)
			s, ok2 := use(a, 1, kShader)
			if ok && ok2 {
				pn, sn := p.name, s.name
				a.g.do(func() { f(pn, sn) })
			}
			return nil
		}
	}
	pair("attachShader", gl.AttachShader)
	pair("detachShader", gl.DetachShader)
	m["linkProgram"] = func(a *glArgs) sobek.Value {
		if p, ok := use(a, 0, kProgram); ok {
			p.links++
			n := p.name
			a.g.do(func() { gl.LinkProgram(n) })
		}
		return nil
	}
	m["validateProgram"] = func(a *glArgs) sobek.Value {
		if p, ok := use(a, 0, kProgram); ok {
			n := p.name
			a.g.do(func() { gl.ValidateProgram(n) })
		}
		return nil
	}
	m["useProgram"] = func(a *glArgs) sobek.Value {
		p := a.obj(0, kProgram, true)
		if p != nil && !a.usable(p, gl.INVALID_OPERATION) {
			return nil
		}
		var n uint32
		if p != nil {
			n = p.name
		}
		// (Taken as in use without waiting to see: one that isn't linked is
		// refused by GL, and getError says so.)
		a.g.program = p
		a.g.do(func() { gl.UseProgram(n) })
		return nil
	}
	m["bindAttribLocation"] = func(a *glArgs) sobek.Value {
		p, ok := use(a, 0, kProgram)
		i, name := a.enum(1), a.arg(2).String()
		if !ok {
			return nil
		}
		if strings.HasPrefix(name, "webgl_") || strings.HasPrefix(name, "_webgl_") {
			a.g.synth(gl.INVALID_OPERATION)
			return nil
		}
		pn := p.name
		a.g.do(func() { gl.BindAttribLocation(pn, i, gl.CString(name)) })
		return nil
	}
	m["getAttribLocation"] = func(a *glArgs) sobek.Value {
		p, ok := use(a, 0, kProgram)
		name := a.arg(1).String()
		if !ok {
			return vm(a).ToValue(-1)
		}
		var r int32
		pn := p.name
		a.g.sync(func() { r = gl.GetAttribLocation(pn, gl.CString(name)) })
		return vm(a).ToValue(r)
	}
	m["getUniformLocation"] = func(a *glArgs) sobek.Value {
		p, ok := use(a, 0, kProgram)
		name := a.arg(1).String()
		if !ok {
			return sobek.Null()
		}
		var r int32
		pn := p.name
		a.g.sync(func() { r = gl.GetUniformLocation(pn, gl.CString(name)) })
		if r < 0 {
			return sobek.Null()
		}
		l := &glLoc{p: p, loc: r, links: p.links}
		o := vm(a).CreateObject(a.g.e.protos["WebGLUniformLocation"])
		o.DefineDataPropertySymbol(glLocSym, vm(a).ToValue(l), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return o
	}
	active := func(name string, count uint32, get func(uint32, uint32, int32, unsafe.Pointer, unsafe.Pointer, unsafe.Pointer, unsafe.Pointer)) {
		m[name] = func(a *glArgs) sobek.Value {
			p, ok := use(a, 0, kProgram)
			i := a.enum(1)
			if !ok {
				return sobek.Null()
			}
			var n int32
			var size int32
			var typ uint32
			buf := make([]byte, 1024)
			var ln int32
			pn := p.name
			a.g.sync(func() {
				gl.GetProgramiv(pn, count, unsafe.Pointer(&n))
				if i < uint32(n) {
					get(pn, i, int32(len(buf)), unsafe.Pointer(&ln), unsafe.Pointer(&size), unsafe.Pointer(&typ), unsafe.Pointer(&buf[0]))
				}
			})
			if i >= uint32(n) {
				a.g.synth(gl.INVALID_VALUE)
				return sobek.Null()
			}
			return a.g.activeInfo(int(size), typ, string(buf[:ln]))
		}
	}
	active("getActiveAttrib", gl.ACTIVE_ATTRIBUTES, gl.GetActiveAttrib)
	active("getActiveUniform", gl.ACTIVE_UNIFORMS, gl.GetActiveUniform)
	m["getAttachedShaders"] = func(a *glArgs) sobek.Value {
		p, ok := use(a, 0, kProgram)
		if !ok {
			return sobek.Null()
		}
		var names [8]uint32
		var n int32
		pn := p.name
		a.g.sync(func() { gl.GetAttachedShaders(pn, 8, unsafe.Pointer(&n), unsafe.Pointer(&names[0])) })
		out := []any{}
		for _, x := range names[:n] {
			if ob := a.g.names[kShader][x]; ob != nil {
				out = append(out, ob.o)
			}
		}
		return vm(a).NewArray(out...)
	}
	m["getProgramParameter"] = func(a *glArgs) sobek.Value {
		p, ok := use(a, 0, kProgram)
		pn := a.enum(1)
		if !ok {
			return sobek.Null()
		}
		switch pn {
		case gl.DELETE_STATUS:
			return vm(a).ToValue(p.deleted)
		case gl.LINK_STATUS, gl.VALIDATE_STATUS:
		case gl.ATTACHED_SHADERS, gl.ACTIVE_ATTRIBUTES, gl.ACTIVE_UNIFORMS:
		case gl.TRANSFORM_FEEDBACK_BUFFER_MODE, gl.TRANSFORM_FEEDBACK_VARYINGS, gl.ACTIVE_UNIFORM_BLOCKS:
			if a.g.v == 1 {
				a.g.synth(gl.INVALID_ENUM)
				return sobek.Null()
			}
		case 0x91B1: // COMPLETION_STATUS_KHR: compiling isn't in parallel here
			return sobek.TrueValue()
		default:
			a.g.synth(gl.INVALID_ENUM)
			return sobek.Null()
		}
		var r int32
		n := p.name
		a.g.sync(func() { gl.GetProgramiv(n, pn, unsafe.Pointer(&r)) })
		if pn == gl.LINK_STATUS || pn == gl.VALIDATE_STATUS {
			return vm(a).ToValue(r != 0)
		}
		return vm(a).ToValue(r)
	}
	m["getShaderParameter"] = func(a *glArgs) sobek.Value {
		s, ok := use(a, 0, kShader)
		pn := a.enum(1)
		if !ok {
			return sobek.Null()
		}
		switch pn {
		case gl.DELETE_STATUS:
			return vm(a).ToValue(s.deleted)
		case gl.SHADER_TYPE, gl.COMPILE_STATUS:
		case 0x91B1:
			return sobek.TrueValue()
		default:
			a.g.synth(gl.INVALID_ENUM)
			return sobek.Null()
		}
		var r int32
		n := s.name
		a.g.sync(func() { gl.GetShaderiv(n, pn, unsafe.Pointer(&r)) })
		if pn == gl.COMPILE_STATUS {
			return vm(a).ToValue(r != 0)
		}
		return vm(a).ToValue(r)
	}
	logOf := func(name string, k glKind, iv func(uint32, uint32, unsafe.Pointer), get func(uint32, int32, unsafe.Pointer, unsafe.Pointer)) {
		m[name] = func(a *glArgs) sobek.Value {
			ob, ok := use(a, 0, k)
			if !ok {
				return sobek.Null()
			}
			var s string
			n := ob.name
			a.g.sync(func() {
				var ln int32
				iv(n, gl.INFO_LOG_LENGTH, unsafe.Pointer(&ln))
				if ln <= 1 {
					return
				}
				b := make([]byte, ln)
				var got int32
				get(n, ln, unsafe.Pointer(&got), unsafe.Pointer(&b[0]))
				s = string(b[:got])
			})
			return vm(a).ToValue(s)
		}
	}
	logOf("getProgramInfoLog", kProgram, gl.GetProgramiv, gl.GetProgramInfoLog)
	logOf("getShaderInfoLog", kShader, gl.GetShaderiv, gl.GetShaderInfoLog)
	m["getShaderPrecisionFormat"] = func(a *glArgs) sobek.Value {
		st, pt := a.enum(0), a.enum(1)
		var rng [2]int32
		var prec int32
		switch st {
		case gl.VERTEX_SHADER, gl.FRAGMENT_SHADER:
		default:
			a.g.synth(gl.INVALID_ENUM)
			return sobek.Null()
		}
		switch pt {
		case gl.LOW_FLOAT, gl.MEDIUM_FLOAT, gl.HIGH_FLOAT, gl.LOW_INT, gl.MEDIUM_INT, gl.HIGH_INT:
		default:
			a.g.synth(gl.INVALID_ENUM)
			return sobek.Null()
		}
		a.g.sync(func() { gl.GetShaderPrecisionFormat(st, pt, unsafe.Pointer(&rng[0]), unsafe.Pointer(&prec)) })
		return a.g.record("WebGLShaderPrecisionFormat", map[string]any{"rangeMin": rng[0], "rangeMax": rng[1], "precision": prec})
	}
}

// activeInfo is a WebGLActiveInfo.
func (g *webglCtx) activeInfo(size int, typ uint32, name string) sobek.Value {
	return g.record("WebGLActiveInfo", map[string]any{"size": size, "type": typ, "name": name})
}

// record is an object of an interface whose attributes are fields.
func (g *webglCtx) record(iface string, fields map[string]any) sobek.Value {
	o := g.e.vm.CreateObject(g.e.protos[iface])
	o.DefineDataPropertySymbol(glObjSym, g.e.vm.ToValue(fields), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	return o
}

// --------------------------------------------------------------- buffers

func webglBuffers(m map[string]glImpl) {
	m["bufferData"] = func(a *glArgs) sobek.Value {
		t, usage := a.enum(0), a.enum(2)
		v := a.arg(1)
		if _, isObj := v.(*sobek.Object); !isObj {
			if sobek.IsNull(v) {
				a.g.synth(gl.INVALID_VALUE)
				return nil
			}
			size := a.i64(1)
			if size < 0 {
				a.g.synth(gl.INVALID_VALUE)
				return nil
			}
			a.g.do(func() { gl.BufferData(t, int(size), nil, usage) })
			return nil
		}
		data, ok := a.bufferSource(1)
		if !ok {
			a.typeErr(1, "ArrayBuffer")
		}
		if a.g.v == 2 && a.n() > 3 {
			_, k := sobek.ViewBytes(v)
			if k == sobek.NotView {
				a.typeErr(1, "ArrayBufferView")
			}
			if data = a.subView(data, viewElem(k), 3); data == nil {
				return nil
			}
		}
		cp := append([]byte(nil), data...)
		a.g.do(func() { gl.BufferData(t, len(cp), ptr(cp), usage) })
		return nil
	}
	m["bufferSubData"] = func(a *glArgs) sobek.Value {
		t, off := a.enum(0), a.i64(1)
		data, ok := a.bufferSource(2)
		if !ok {
			a.typeErr(2, "ArrayBuffer")
		}
		if a.g.v == 2 && a.n() > 3 {
			_, k := sobek.ViewBytes(a.arg(2))
			if data = a.subView(data, viewElem(k), 3); data == nil {
				return nil
			}
		}
		if off < 0 {
			a.g.synth(gl.INVALID_VALUE)
			return nil
		}
		cp := append([]byte(nil), data...)
		a.g.do(func() { gl.BufferSubData(t, int(off), len(cp), ptr(cp)) })
		return nil
	}
	m["getBufferParameter"] = func(a *glArgs) sobek.Value {
		t, pn := a.enum(0), a.enum(1)
		if pn != gl.BUFFER_SIZE && pn != gl.BUFFER_USAGE {
			a.g.synth(gl.INVALID_ENUM)
			return sobek.Null()
		}
		var r int32
		a.g.sync(func() { gl.GetBufferParameteriv(t, pn, unsafe.Pointer(&r)) })
		return a.g.e.vm.ToValue(r)
	}
}

// subView narrows a view's bytes by WebGL 2's srcOffset and length
// (arguments i and i+1, in elements of size el); nil, with INVALID_VALUE,
// past its end.
func (a *glArgs) subView(b []byte, el, i int) []byte {
	n := int64(len(b) / el)
	off, ln := a.intOr(i, 0), a.intOr(i+1, 0)
	if off < 0 || off > n || ln < 0 || off+ln > n {
		a.g.synth(gl.INVALID_VALUE)
		return nil
	}
	if ln == 0 {
		ln = n - off
	}
	return b[int64(el)*off : int64(el)*(off+ln)]
}

// -------------------------------------------------------------- uniforms

func webglUniforms(m map[string]glImpl) {
	m["uniform1f"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x := a.float(1)
		if ok {
			a.g.do(func() { gl.Uniform1f(l, x) })
		}
		return nil
	}
	m["uniform2f"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y := a.float(1), a.float(2)
		if ok {
			a.g.do(func() { gl.Uniform2f(l, x, y) })
		}
		return nil
	}
	m["uniform3f"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y, z := a.float(1), a.float(2), a.float(3)
		if ok {
			a.g.do(func() { gl.Uniform3f(l, x, y, z) })
		}
		return nil
	}
	m["uniform4f"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y, z, w := a.float(1), a.float(2), a.float(3), a.float(4)
		if ok {
			a.g.do(func() { gl.Uniform4f(l, x, y, z, w) })
		}
		return nil
	}
	m["uniform1i"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x := a.int(1)
		if ok {
			a.g.do(func() { gl.Uniform1i(l, x) })
		}
		return nil
	}
	m["uniform2i"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y := a.int(1), a.int(2)
		if ok {
			a.g.do(func() { gl.Uniform2i(l, x, y) })
		}
		return nil
	}
	m["uniform3i"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y, z := a.int(1), a.int(2), a.int(3)
		if ok {
			a.g.do(func() { gl.Uniform3i(l, x, y, z) })
		}
		return nil
	}
	m["uniform4i"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y, z, w := a.int(1), a.int(2), a.int(3), a.int(4)
		if ok {
			a.g.do(func() { gl.Uniform4i(l, x, y, z, w) })
		}
		return nil
	}
	// The vector forms: a list of n-element values (WebGL 2: with
	// srcOffset and srcLength).
	vec := func(name string, n int, list func(*glArgs, int) []byte, f func(int32, int32, unsafe.Pointer)) {
		m[name] = func(a *glArgs) sobek.Value {
			l, ok := a.loc(0)
			v := list(a, 1)
			if a.g.v == 2 {
				if v = a.subList(v, 2); v == nil {
					return nil
				}
			}
			if len(v) == 0 || len(v)/4%n != 0 {
				a.g.synth(gl.INVALID_VALUE)
				return nil
			}
			if ok {
				a.g.do(func() { f(l, int32(len(v)/4/n), ptr(v)) })
			}
			return nil
		}
	}
	floats := func(a *glArgs, i int) []byte { return a.floats(i) }
	ints := func(a *glArgs, i int) []byte { return a.ints(i) }
	uints := func(a *glArgs, i int) []byte { return a.uints(i) }
	vec("uniform1fv", 1, floats, gl.Uniform1fv)
	vec("uniform2fv", 2, floats, gl.Uniform2fv)
	vec("uniform3fv", 3, floats, gl.Uniform3fv)
	vec("uniform4fv", 4, floats, gl.Uniform4fv)
	vec("uniform1iv", 1, ints, gl.Uniform1iv)
	vec("uniform2iv", 2, ints, gl.Uniform2iv)
	vec("uniform3iv", 3, ints, gl.Uniform3iv)
	vec("uniform4iv", 4, ints, gl.Uniform4iv)
	vec("uniform1uiv", 1, uints, gl.Uniform1uiv)
	vec("uniform2uiv", 2, uints, gl.Uniform2uiv)
	vec("uniform3uiv", 3, uints, gl.Uniform3uiv)
	vec("uniform4uiv", 4, uints, gl.Uniform4uiv)
	mat := func(name string, n int, f func(int32, int32, bool, unsafe.Pointer)) {
		m[name] = func(a *glArgs) sobek.Value {
			l, ok := a.loc(0)
			tr := a.bool(1)
			v := a.floats(2)
			if a.g.v == 2 {
				if v = a.subList(v, 3); v == nil {
					return nil
				}
			}
			if len(v) == 0 || len(v)/4%n != 0 || (tr && a.g.v == 1) {
				a.g.synth(gl.INVALID_VALUE)
				return nil
			}
			if ok {
				a.g.do(func() { f(l, int32(len(v)/4/n), tr, ptr(v)) })
			}
			return nil
		}
	}
	mat("uniformMatrix2fv", 4, gl.UniformMatrix2fv)
	mat("uniformMatrix3fv", 9, gl.UniformMatrix3fv)
	mat("uniformMatrix4fv", 16, gl.UniformMatrix4fv)
	mat("uniformMatrix2x3fv", 6, gl.UniformMatrix2x3fv)
	mat("uniformMatrix3x2fv", 6, gl.UniformMatrix3x2fv)
	mat("uniformMatrix2x4fv", 8, gl.UniformMatrix2x4fv)
	mat("uniformMatrix4x2fv", 8, gl.UniformMatrix4x2fv)
	mat("uniformMatrix3x4fv", 12, gl.UniformMatrix3x4fv)
	mat("uniformMatrix4x3fv", 12, gl.UniformMatrix4x3fv)
	m["uniform1ui"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x := a.enum(1)
		if ok {
			a.g.do(func() { gl.Uniform1ui(l, x) })
		}
		return nil
	}
	m["uniform2ui"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y := a.enum(1), a.enum(2)
		if ok {
			a.g.do(func() { gl.Uniform2ui(l, x, y) })
		}
		return nil
	}
	m["uniform3ui"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y, z := a.enum(1), a.enum(2), a.enum(3)
		if ok {
			a.g.do(func() { gl.Uniform3ui(l, x, y, z) })
		}
		return nil
	}
	m["uniform4ui"] = func(a *glArgs) sobek.Value {
		l, ok := a.loc(0)
		x, y, z, w := a.enum(1), a.enum(2), a.enum(3), a.enum(4)
		if ok {
			a.g.do(func() { gl.Uniform4ui(l, x, y, z, w) })
		}
		return nil
	}
}

// ---------------------------------------------------------------- drawing

func webglDraw(m map[string]glImpl) {
	m["clear"] = func(a *glArgs) sobek.Value {
		b := a.enum(0)
		a.g.do(func() { gl.Clear(b) })
		a.g.changed()
		return nil
	}
	m["drawArrays"] = func(a *glArgs) sobek.Value {
		md, f, c := a.enum(0), a.int(1), a.int(2)
		a.g.do(func() { gl.DrawArrays(md, f, c) })
		a.g.changed()
		return nil
	}
	m["drawElements"] = func(a *glArgs) sobek.Value {
		md, c, t, off := a.enum(0), a.int(1), a.enum(2), a.i64(3)
		a.g.do(func() { gl.DrawElements(md, c, t, gl.Offset(off)) })
		a.g.changed()
		return nil
	}
	m["readPixels"] = func(a *glArgs) sobek.Value {
		x, y, w, h, f, t := a.int(0), a.int(1), a.int(2), a.int(3), a.enum(4), a.enum(5)
		v := a.arg(6)
		if _, isObj := v.(*sobek.Object); !isObj && a.g.v == 2 && !sobek.IsNull(v) {
			// Into the bound pixel pack buffer, at an offset.
			off := a.i64(6)
			if off < 0 {
				a.g.synth(gl.INVALID_VALUE)
				return nil
			}
			a.g.packed(true, func() { gl.ReadPixels(x, y, w, h, f, t, gl.Offset(off)) })
			return nil
		}
		if sobek.IsNull(v) || sobek.IsUndefined(v) {
			a.g.synth(gl.INVALID_VALUE)
			return nil
		}
		b, k := a.view(6, false)
		if !readTypeOK(t, k) {
			a.g.synth(gl.INVALID_OPERATION)
			return nil
		}
		if a.g.v == 2 && a.has(7) {
			off := a.i64(7) * int64(viewElem(k))
			if off < 0 || off > int64(len(b)) {
				a.g.synth(gl.INVALID_VALUE)
				return nil
			}
			b = b[off:]
		}
		a.g.packed(false, func() {
			var n, cols, rows int32
			gl.ReadPixelsRobustANGLE(x, y, w, h, f, t, int32(len(b)), unsafe.Pointer(&n), unsafe.Pointer(&cols), unsafe.Pointer(&rows), ptr(b))
		})
		return nil
	}
}

// readTypeOK says whether readPixels may write type t into a view of
// kind k.
func readTypeOK(t uint32, k sobek.ViewKind) bool {
	switch t {
	case gl.UNSIGNED_BYTE:
		return k == sobek.ViewUint8 || k == sobek.ViewUint8Clamped
	case gl.BYTE:
		return k == sobek.ViewInt8
	case gl.UNSIGNED_SHORT_5_6_5, gl.UNSIGNED_SHORT_4_4_4_4, gl.UNSIGNED_SHORT_5_5_5_1, gl.UNSIGNED_SHORT, gl.HALF_FLOAT, 0x8D61:
		return k == sobek.ViewUint16
	case gl.SHORT:
		return k == sobek.ViewInt16
	case gl.UNSIGNED_INT, gl.UNSIGNED_INT_2_10_10_10_REV, gl.UNSIGNED_INT_10F_11F_11F_REV, gl.UNSIGNED_INT_5_9_9_9_REV:
		return k == sobek.ViewUint32
	case gl.INT:
		return k == sobek.ViewInt32
	case gl.FLOAT:
		return k == sobek.ViewFloat32
	}
	return true // ANGLE refuses the type itself
}

// packed runs a readPixels on the GL thread if a pixel pack buffer is
// bound just when pbo says it reads into one: INVALID_OPERATION
// otherwise.
func (g *webglCtx) packed(pbo bool, f func()) {
	ok := true
	g.sync(func() {
		var b int32
		if g.v == 2 {
			gl.GetIntegerv(gl.PIXEL_PACK_BUFFER_BINDING, unsafe.Pointer(&b))
		}
		if ok = (b != 0) == pbo; ok {
			f()
		}
	})
	if !ok {
		g.synth(gl.INVALID_OPERATION)
	}
}
