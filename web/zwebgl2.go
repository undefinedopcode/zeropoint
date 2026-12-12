//go:build linux && !sobek

package web

import (
	"strconv"
	"unsafe"

	gl "github.com/undefinedopcode/zeropoint/web/internal/angle"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// webgl2 adds WebGL 2's methods (those not shared with WebGL 1's).
func webgl2(m map[string]glImpl) {
	vm := func(a *glArgs) *js.Runtime { return a.g.e.vm }

	// Buffers.
	m["copyBufferSubData"] = func(a *glArgs) js.Value {
		r, w, ro, wo, sz := a.enum(0), a.enum(1), a.i64(2), a.i64(3), a.i64(4)
		a.g.do(func() { gl.CopyBufferSubData(r, w, int(ro), int(wo), int(sz)) })
		return js.Undefined
	}
	m["getBufferSubData"] = func(a *glArgs) js.Value {
		t, src := a.enum(0), a.i64(1)
		b, k := a.view(2, false)
		if a.n() > 3 {
			if b = a.subView(b, viewElem(k), 3); b == nil {
				return js.Undefined
			}
		}
		if src < 0 {
			a.g.synth(gl.INVALID_VALUE)
			return js.Undefined
		}
		if len(b) == 0 {
			return js.Undefined
		}
		var failed bool
		a.g.sync(func() {
			p := gl.MapBufferRange(t, int(src), len(b), gl.MAP_READ_BIT)
			if p == nil {
				failed = true
				return
			}
			copy(b, unsafe.Slice((*byte)(p), len(b)))
			gl.UnmapBuffer(t)
		})
		_ = failed // (GL made the error)
		return js.Undefined
	}
	m["bindBufferBase"] = func(a *glArgs) js.Value {
		t, i := a.enum(0), a.enum(1)
		n, ok := a.objName(2, kBuffer, gl.INVALID_OPERATION)
		if ok {
			a.g.do(func() { gl.BindBufferBase(t, i, n) })
		}
		return js.Undefined
	}
	m["bindBufferRange"] = func(a *glArgs) js.Value {
		t, i := a.enum(0), a.enum(1)
		n, ok := a.objName(2, kBuffer, gl.INVALID_OPERATION)
		off, sz := a.i64(3), a.i64(4)
		if ok {
			a.g.do(func() { gl.BindBufferRange(t, i, n, int(off), int(sz)) })
		}
		return js.Undefined
	}

	// Framebuffers.
	m["blitFramebuffer"] = func(a *glArgs) js.Value {
		var v [8]int32
		for i := range v {
			v[i] = a.int(i)
		}
		mk, f := a.enum(8), a.enum(9)
		a.g.do(func() { gl.BlitFramebuffer(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], mk, f) })
		a.g.changed()
		return js.Undefined
	}
	m["framebufferTextureLayer"] = func(a *glArgs) js.Value {
		t, at := a.enum(0), a.enum(1)
		n, ok := a.objName(2, kTexture, gl.INVALID_OPERATION)
		lv, ly := a.int(3), a.int(4)
		if ok {
			a.g.do(func() { gl.FramebufferTextureLayer(t, at, n, lv, ly) })
		}
		return js.Undefined
	}
	m["invalidateFramebuffer"] = func(a *glArgs) js.Value {
		t, l := a.enum(0), a.uints(1)
		a.g.do(func() { gl.InvalidateFramebuffer(t, int32(len(l)/4), ptr(l)) })
		return js.Undefined
	}
	m["invalidateSubFramebuffer"] = func(a *glArgs) js.Value {
		t, l := a.enum(0), a.uints(1)
		x, y, w, h := a.int(2), a.int(3), a.int(4), a.int(5)
		a.g.do(func() { gl.InvalidateSubFramebuffer(t, int32(len(l)/4), ptr(l), x, y, w, h) })
		return js.Undefined
	}
	m["readBuffer"] = func(a *glArgs) js.Value { s := a.enum(0); a.g.do(func() { gl.ReadBuffer(s) }); return js.Undefined }
	m["drawBuffers"] = func(a *glArgs) js.Value {
		l := a.uints(0)
		a.g.do(func() { gl.DrawBuffers(int32(len(l)/4), ptr(l)) })
		return js.Undefined
	}
	m["renderbufferStorageMultisample"] = func(a *glArgs) js.Value {
		t, s, f, w, h := a.enum(0), a.int(1), a.enum(2), a.int(3), a.int(4)
		a.g.do(func() { gl.RenderbufferStorageMultisample(t, s, f, w, h) })
		return js.Undefined
	}
	m["getInternalformatParameter"] = func(a *glArgs) js.Value {
		t, f, pn := a.enum(0), a.enum(1), a.enum(2)
		if pn != gl.SAMPLES {
			a.g.synth(gl.INVALID_ENUM)
			return js.Null
		}
		var vals []int32
		a.g.sync(func() {
			var n int32
			gl.GetInternalformativ(t, f, gl.NUM_SAMPLE_COUNTS, 1, unsafe.Pointer(&n))
			vals = make([]int32, max(1, n))
			if n > 0 {
				gl.GetInternalformativ(t, f, gl.SAMPLES, n, unsafe.Pointer(&vals[0]))
			}
			vals = vals[:n]
		})
		return a.g.typed("Int32Array", int32Bytes(vals))
	}
	m["clearBufferfv"] = func(a *glArgs) js.Value {
		b, d := a.enum(0), a.int(1)
		v := a.subList(a.floats(2), 3)
		if v == nil {
			return js.Undefined
		}
		a.g.do(func() { gl.ClearBufferfv(b, d, ptr(v)) })
		a.g.changed()
		return js.Undefined
	}
	m["clearBufferiv"] = func(a *glArgs) js.Value {
		b, d := a.enum(0), a.int(1)
		v := a.subList(a.ints(2), 3)
		if v == nil {
			return js.Undefined
		}
		a.g.do(func() { gl.ClearBufferiv(b, d, ptr(v)) })
		a.g.changed()
		return js.Undefined
	}
	m["clearBufferuiv"] = func(a *glArgs) js.Value {
		b, d := a.enum(0), a.int(1)
		v := a.subList(a.uints(2), 3)
		if v == nil {
			return js.Undefined
		}
		a.g.do(func() { gl.ClearBufferuiv(b, d, ptr(v)) })
		a.g.changed()
		return js.Undefined
	}
	m["clearBufferfi"] = func(a *glArgs) js.Value {
		b, d, dp, s := a.enum(0), a.int(1), a.float(2), a.int(3)
		a.g.do(func() { gl.ClearBufferfi(b, d, dp, s) })
		a.g.changed()
		return js.Undefined
	}

	// Programs.
	m["getFragDataLocation"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		name := a.arg(1).String()
		if !a.usable(p, gl.INVALID_VALUE) {
			return vm(a).ToValue(-1)
		}
		var r int32
		n := p.name
		a.g.sync(func() { r = gl.GetFragDataLocation(n, gl.CString(name)) })
		return vm(a).ToValue(r)
	}
	m["transformFeedbackVaryings"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		names := a.strings(1)
		mode := a.enum(2)
		if !a.usable(p, gl.INVALID_VALUE) {
			return js.Undefined
		}
		n := p.name
		a.g.do(func() { gl.TransformFeedbackVaryingsStrings(n, names, mode) })
		return js.Undefined
	}
	m["getTransformFeedbackVarying"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		i := a.enum(1)
		if !a.usable(p, gl.INVALID_VALUE) {
			return js.Null
		}
		var count, ln, size int32
		var typ uint32
		buf := make([]byte, 1024)
		n := p.name
		a.g.sync(func() {
			gl.GetProgramiv(n, gl.TRANSFORM_FEEDBACK_VARYINGS, unsafe.Pointer(&count))
			if i < uint32(count) {
				gl.GetTransformFeedbackVarying(n, i, int32(len(buf)), unsafe.Pointer(&ln), unsafe.Pointer(&size), unsafe.Pointer(&typ), unsafe.Pointer(&buf[0]))
			}
		})
		if i >= uint32(count) {
			a.g.synth(gl.INVALID_VALUE)
			return js.Null
		}
		return a.g.activeInfo(int(size), typ, string(buf[:ln]))
	}
	m["getUniformIndices"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		names := a.strings(1)
		if !a.usable(p, gl.INVALID_VALUE) {
			return js.Null
		}
		var r []uint32
		n := p.name
		a.g.sync(func() { r = gl.UniformIndices(n, names) })
		out := make([]any, len(r))
		for i, x := range r {
			out[i] = x
		}
		return vm(a).ToValue(out)
	}
	m["getActiveUniforms"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		idx := a.uints(1)
		pn := a.enum(2)
		if !a.usable(p, gl.INVALID_VALUE) {
			return js.Null
		}
		switch pn {
		case gl.UNIFORM_TYPE, gl.UNIFORM_SIZE, gl.UNIFORM_BLOCK_INDEX, gl.UNIFORM_OFFSET, gl.UNIFORM_ARRAY_STRIDE,
			gl.UNIFORM_MATRIX_STRIDE, gl.UNIFORM_IS_ROW_MAJOR:
		default:
			a.g.synth(gl.INVALID_ENUM)
			return js.Null
		}
		k := len(idx) / 4
		vals := make([]int32, max(1, k))
		n := p.name
		a.g.sync(func() {
			if k > 0 {
				gl.GetActiveUniformsiv(n, int32(k), ptr(idx), pn, unsafe.Pointer(&vals[0]))
			}
		})
		out := make([]any, k)
		for i := range k {
			switch pn {
			case gl.UNIFORM_IS_ROW_MAJOR:
				out[i] = vals[i] != 0
			case gl.UNIFORM_TYPE:
				out[i] = uint32(vals[i])
			default:
				out[i] = vals[i]
			}
		}
		return vm(a).ToValue(out)
	}
	m["getUniformBlockIndex"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		name := a.arg(1).String()
		if !a.usable(p, gl.INVALID_VALUE) {
			return vm(a).ToValue(gl.INVALID_INDEX)
		}
		var r uint32
		n := p.name
		a.g.sync(func() { r = gl.GetUniformBlockIndex(n, gl.CString(name)) })
		return vm(a).ToValue(r)
	}
	m["getActiveUniformBlockParameter"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		bi, pn := a.enum(1), a.enum(2)
		if !a.usable(p, gl.INVALID_VALUE) {
			return js.Null
		}
		n := p.name
		switch pn {
		case gl.UNIFORM_BLOCK_BINDING, gl.UNIFORM_BLOCK_DATA_SIZE, gl.UNIFORM_BLOCK_ACTIVE_UNIFORMS:
			var r int32
			a.g.sync(func() { gl.GetActiveUniformBlockiv(n, bi, pn, unsafe.Pointer(&r)) })
			return vm(a).ToValue(r)
		case gl.UNIFORM_BLOCK_REFERENCED_BY_VERTEX_SHADER, gl.UNIFORM_BLOCK_REFERENCED_BY_FRAGMENT_SHADER:
			var r int32
			a.g.sync(func() { gl.GetActiveUniformBlockiv(n, bi, pn, unsafe.Pointer(&r)) })
			return vm(a).ToValue(r != 0)
		case gl.UNIFORM_BLOCK_ACTIVE_UNIFORM_INDICES:
			var vals []int32
			a.g.sync(func() {
				var c int32
				gl.GetActiveUniformBlockiv(n, bi, gl.UNIFORM_BLOCK_ACTIVE_UNIFORMS, unsafe.Pointer(&c))
				vals = make([]int32, max(1, c))
				gl.GetActiveUniformBlockiv(n, bi, pn, unsafe.Pointer(&vals[0]))
				vals = vals[:c]
			})
			return a.g.typed("Uint32Array", int32Bytes(vals))
		}
		a.g.synth(gl.INVALID_ENUM)
		return js.Null
	}
	m["getActiveUniformBlockName"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		bi := a.enum(1)
		if !a.usable(p, gl.INVALID_VALUE) {
			return js.Null
		}
		buf := make([]byte, 1024)
		var ln, count int32
		n := p.name
		a.g.sync(func() {
			gl.GetProgramiv(n, gl.ACTIVE_UNIFORM_BLOCKS, unsafe.Pointer(&count))
			if bi < uint32(count) {
				gl.GetActiveUniformBlockName(n, bi, int32(len(buf)), unsafe.Pointer(&ln), unsafe.Pointer(&buf[0]))
			}
		})
		if bi >= uint32(count) {
			a.g.synth(gl.INVALID_VALUE)
			return js.Null
		}
		return vm(a).ToValue(string(buf[:ln]))
	}
	m["uniformBlockBinding"] = func(a *glArgs) js.Value {
		p := a.obj(0, kProgram, false)
		bi, b := a.enum(1), a.enum(2)
		if a.usable(p, gl.INVALID_VALUE) {
			n := p.name
			a.g.do(func() { gl.UniformBlockBinding(n, bi, b) })
		}
		return js.Undefined
	}

	// Vertex attributes and drawing.
	m["vertexAttribI4i"] = func(a *glArgs) js.Value {
		i, x, y, z, w := a.enum(0), a.int(1), a.int(2), a.int(3), a.int(4)
		a.g.do(func() { gl.VertexAttribI4i(i, x, y, z, w) })
		return js.Undefined
	}
	m["vertexAttribI4ui"] = func(a *glArgs) js.Value {
		i, x, y, z, w := a.enum(0), a.enum(1), a.enum(2), a.enum(3), a.enum(4)
		a.g.do(func() { gl.VertexAttribI4ui(i, x, y, z, w) })
		return js.Undefined
	}
	m["vertexAttribI4iv"] = func(a *glArgs) js.Value {
		i, v := a.enum(0), a.ints(1)
		if len(v) < 16 {
			a.g.synth(gl.INVALID_VALUE)
			return js.Undefined
		}
		a.g.do(func() { gl.VertexAttribI4iv(i, ptr(v)) })
		return js.Undefined
	}
	m["vertexAttribI4uiv"] = func(a *glArgs) js.Value {
		i, v := a.enum(0), a.uints(1)
		if len(v) < 16 {
			a.g.synth(gl.INVALID_VALUE)
			return js.Undefined
		}
		a.g.do(func() { gl.VertexAttribI4uiv(i, ptr(v)) })
		return js.Undefined
	}
	m["vertexAttribIPointer"] = func(a *glArgs) js.Value {
		i, sz, t, st, off := a.enum(0), a.int(1), a.enum(2), a.int(3), a.i64(4)
		a.g.do(func() { gl.VertexAttribIPointer(i, sz, t, st, gl.Offset(off)) })
		return js.Undefined
	}
	m["vertexAttribDivisor"] = func(a *glArgs) js.Value {
		i, d := a.enum(0), a.enum(1)
		a.g.do(func() { gl.VertexAttribDivisor(i, d) })
		return js.Undefined
	}
	m["drawArraysInstanced"] = func(a *glArgs) js.Value {
		md, f, c, n := a.enum(0), a.int(1), a.int(2), a.int(3)
		a.g.do(func() { gl.DrawArraysInstanced(md, f, c, n) })
		a.g.changed()
		return js.Undefined
	}
	m["drawElementsInstanced"] = func(a *glArgs) js.Value {
		md, c, t, off, n := a.enum(0), a.int(1), a.enum(2), a.i64(3), a.int(4)
		a.g.do(func() { gl.DrawElementsInstanced(md, c, t, gl.Offset(off), n) })
		a.g.changed()
		return js.Undefined
	}
	m["drawRangeElements"] = func(a *glArgs) js.Value {
		md, s, e, c, t, off := a.enum(0), a.enum(1), a.enum(2), a.int(3), a.enum(4), a.i64(5)
		a.g.do(func() { gl.DrawRangeElements(md, s, e, c, t, gl.Offset(off)) })
		a.g.changed()
		return js.Undefined
	}

	// Queries.
	m["beginQuery"] = func(a *glArgs) js.Value {
		t := a.enum(0)
		q := a.obj(1, kQuery, false)
		if a.usable(q, gl.INVALID_OPERATION) {
			n := q.name
			a.g.do(func() { gl.BeginQuery(t, n) })
		}
		return js.Undefined
	}
	m["endQuery"] = func(a *glArgs) js.Value { t := a.enum(0); a.g.do(func() { gl.EndQuery(t) }); return js.Undefined }
	m["getQuery"] = func(a *glArgs) js.Value {
		t, pn := a.enum(0), a.enum(1)
		if pn != gl.CURRENT_QUERY {
			a.g.synth(gl.INVALID_ENUM)
			return js.Null
		}
		var r int32
		a.g.sync(func() { gl.GetQueryiv(t, pn, unsafe.Pointer(&r)) })
		return a.g.byName(kQuery, uint32(r))
	}
	m["getQueryParameter"] = func(a *glArgs) js.Value {
		q := a.obj(0, kQuery, false)
		pn := a.enum(1)
		if !a.usable(q, gl.INVALID_OPERATION) {
			return js.Null
		}
		var r uint32
		n := q.name
		a.g.sync(func() { gl.GetQueryObjectuiv(n, pn, unsafe.Pointer(&r)) })
		if pn == gl.QUERY_RESULT_AVAILABLE {
			return vm(a).ToValue(r != 0)
		}
		return vm(a).ToValue(r)
	}

	// Samplers.
	m["samplerParameteri"] = func(a *glArgs) js.Value {
		s := a.obj(0, kSampler, false)
		pn, v := a.enum(1), a.int(2)
		if a.usable(s, gl.INVALID_OPERATION) {
			n := s.name
			a.g.do(func() { gl.SamplerParameteri(n, pn, v) })
		}
		return js.Undefined
	}
	m["samplerParameterf"] = func(a *glArgs) js.Value {
		s := a.obj(0, kSampler, false)
		pn, v := a.enum(1), a.float(2)
		if a.usable(s, gl.INVALID_OPERATION) {
			n := s.name
			a.g.do(func() { gl.SamplerParameterf(n, pn, v) })
		}
		return js.Undefined
	}
	m["getSamplerParameter"] = func(a *glArgs) js.Value {
		s := a.obj(0, kSampler, false)
		pn := a.enum(1)
		if !a.usable(s, gl.INVALID_OPERATION) {
			return js.Null
		}
		n := s.name
		if pn == gl.TEXTURE_MIN_LOD || pn == gl.TEXTURE_MAX_LOD || pn == 0x84FE { // …, TEXTURE_MAX_ANISOTROPY_EXT
			var f float32
			a.g.sync(func() { gl.GetSamplerParameterfv(n, pn, unsafe.Pointer(&f)) })
			return vm(a).ToValue(f)
		}
		var r int32
		a.g.sync(func() { gl.GetSamplerParameteriv(n, pn, unsafe.Pointer(&r)) })
		return vm(a).ToValue(r)
	}

	// Syncs.
	m["fenceSync"] = func(a *glArgs) js.Value {
		c, f := a.enum(0), a.enum(1)
		var s unsafe.Pointer
		a.g.sync(func() { s = gl.FenceSync(c, f) })
		if s == nil {
			return js.Null
		}
		o := a.g.object(kSync, 1)
		glObjOf(o.Value()).sync = s
		return o.Value()
	}
	syncArg := func(a *glArgs, i int) *glObj {
		s := a.obj(i, kSync, false)
		if !a.usable(s, gl.INVALID_OPERATION) {
			return nil
		}
		return s
	}
	m["isSync"] = func(a *glArgs) js.Value {
		s := a.obj(0, kSync, true)
		return vm(a).ToValue(s != nil && !s.deleted && s.g == a.g)
	}
	m["deleteSync"] = func(a *glArgs) js.Value {
		s := a.obj(0, kSync, true)
		if s == nil || s.deleted {
			return js.Undefined
		}
		if s.g != a.g {
			a.g.synth(gl.INVALID_OPERATION)
			return js.Undefined
		}
		s.deleted = true
		p := s.sync
		a.g.do(func() { gl.DeleteSync(p) })
		return js.Undefined
	}
	m["clientWaitSync"] = func(a *glArgs) js.Value {
		s := syncArg(a, 0)
		f, t := a.enum(1), uint64(a.i64(2))
		if s == nil {
			return vm(a).ToValue(gl.WAIT_FAILED)
		}
		if t > 0 { // WebGL's MAX_CLIENT_WAIT_TIMEOUT_WEBGL is 0
			a.g.synth(gl.INVALID_OPERATION)
			return vm(a).ToValue(gl.WAIT_FAILED)
		}
		var r uint32
		p := s.sync
		a.g.sync(func() { r = gl.ClientWaitSync(p, f, 0) })
		return vm(a).ToValue(r)
	}
	m["waitSync"] = func(a *glArgs) js.Value {
		s := syncArg(a, 0)
		f := a.enum(1)
		if s != nil {
			p := s.sync
			a.g.do(func() { gl.WaitSync(p, f, ^uint64(0) /* TIMEOUT_IGNORED */) })
		}
		return js.Undefined
	}
	m["getSyncParameter"] = func(a *glArgs) js.Value {
		s := syncArg(a, 0)
		pn := a.enum(1)
		if s == nil {
			return js.Null
		}
		var r int32
		p := s.sync
		a.g.sync(func() { gl.GetSynciv(p, pn, 1, nil, unsafe.Pointer(&r)) })
		return vm(a).ToValue(r)
	}

	// Transform feedback.
	m["beginTransformFeedback"] = func(a *glArgs) js.Value {
		md := a.enum(0)
		a.g.do(func() { gl.BeginTransformFeedback(md) })
		return js.Undefined
	}
	m["endTransformFeedback"] = func(a *glArgs) js.Value { a.g.do(func() { gl.EndTransformFeedback() }); return js.Undefined }
	m["pauseTransformFeedback"] = func(a *glArgs) js.Value { a.g.do(func() { gl.PauseTransformFeedback() }); return js.Undefined }
	m["resumeTransformFeedback"] = func(a *glArgs) js.Value { a.g.do(func() { gl.ResumeTransformFeedback() }); return js.Undefined }

	m["getIndexedParameter"] = func(a *glArgs) js.Value {
		t, i := a.enum(0), a.enum(1)
		switch t {
		case gl.TRANSFORM_FEEDBACK_BUFFER_BINDING, gl.UNIFORM_BUFFER_BINDING:
			var r int32
			a.g.sync(func() { gl.GetIntegeri_v(t, i, unsafe.Pointer(&r)) })
			return a.g.byName(kBuffer, uint32(r))
		case gl.TRANSFORM_FEEDBACK_BUFFER_SIZE, gl.TRANSFORM_FEEDBACK_BUFFER_START, gl.UNIFORM_BUFFER_SIZE, gl.UNIFORM_BUFFER_START:
			var r int64
			a.g.sync(func() { gl.GetInteger64i_v(t, i, unsafe.Pointer(&r)) })
			return vm(a).ToValue(r)
		}
		a.g.synth(gl.INVALID_ENUM)
		return js.Null
	}
}

// strings is argument i, a sequence of strings.
func (a *glArgs) strings(i int) []string {
	o := a.arg(i).Object()
	ok := o != nil
	if !ok {
		a.typeErr(i, "sequence<DOMString>")
	}
	if !o.IsArray() {
		from, _ := assertFunction(a.g.e.vm.Global().Get("Array").Object().Get("from"))
		r, err := from(js.Undefined, o.Value())
		if err != nil {
			a.typeErr(i, "sequence<DOMString>")
		}
		o = r.Object()
	}
	n := int(toInt64(o.Get("length")))
	out := make([]string, n)
	for j := range n {
		out[j] = o.Get(strconv.Itoa(j)).String()
	}
	return out
}

// typed is a new typed array of the named kind over b.
func (g *webglCtx) typed(kind string, b []byte) js.Value {
	vm := g.e.vm
	r, err := vm.Construct(vm.Global().Get(kind), vm.ToValue(vm.NewArrayBuffer(b)))
	if err != nil {
		panic(err)
	}
	return r.Value()
}

func int32Bytes(v []int32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		u := uint32(x)
		b[4*i], b[4*i+1], b[4*i+2], b[4*i+3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
	}
	return b
}
