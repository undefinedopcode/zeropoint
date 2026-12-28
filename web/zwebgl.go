//go:build linux

package web

// WebGL 1 and 2 (docs/canvas-design.md, phase 4): the bindings over
// ANGLE in WebGL compatibility mode (internal/angle), which checks what
// GL calls may do. What it leaves to browsers is here: objects belong to
// their context and stay deleted, uniform locations to the program they
// came from, the UNPACK_*_WEBGL pixel-store settings, getParameter's
// typed answers, and texture uploads from images. Constants and the
// methods each interface has come from Khronos's IDL (zwebgl_gen.go);
// the methods are zwebgl_methods.go's.

//go:generate go run ./internal/webgl/gen

import (
	"image"
	"math"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/angle"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

var (
	webglSym = js.NewSlotKey("webgl")
	glObjSym = js.NewSlotKey("globject")
	glLocSym = js.NewSlotKey("gluniform")
)

// glKind is what a WebGL object is.
type glKind uint8

const (
	kBuffer glKind = iota
	kFramebuffer
	kProgram
	kRenderbuffer
	kShader
	kTexture
	kQuery
	kSampler
	kSync
	kTransformFeedback
	kVertexArray
	nKinds
)

var glKindIface = [nKinds]string{"WebGLBuffer", "WebGLFramebuffer", "WebGLProgram", "WebGLRenderbuffer",
	"WebGLShader", "WebGLTexture", "WebGLQuery", "WebGLSampler", "WebGLSync", "WebGLTransformFeedback",
	"WebGLVertexArrayObject"}

// glObj is a WebGL object: a GL name (a pointer, for a sync) in its
// context.
type glObj struct {
	g       *webglCtx
	kind    glKind
	name    uint32
	sync    unsafe.Pointer
	o       *js.Object
	deleted bool
	links   int    // a program's links: uniform locations from before are stale
	src     string // a shader's source, as given
}

// glLoc is a WebGLUniformLocation.
type glLoc struct {
	p     *glObj
	loc   int32
	links int
}

type webglAttrs struct {
	alpha, depth, stencil, antialias, premultipliedAlpha, preserveDrawingBuffer bool
	desynchronized, failIfMajorPerformanceCaveat, xrCompatible                  bool
	powerPreference                                                             string
}

// webglCtx is a canvas's WebGL context.
type webglCtx struct {
	e     *scriptEnv
	ce    *canvasEl
	gl    *angle.Context
	v     int    // 1 or 2
	iface string // WebGLRenderingContext or WebGL2RenderingContext
	o     *js.Object
	attrs webglAttrs
	// errs are WebGL's own errors (not GL's), given by getError first.
	errs []uint32
	// drawn: the drawing buffer may have changed since it was last shown.
	drawn bool
	// The UNPACK_*_WEBGL pixel-store settings, which uploads apply here.
	flipY, premul bool
	colorspace    uint32
	program       *glObj // useProgram's
	names         [nKinds]map[uint32]*glObj
	exts          map[string]*js.Object
	supp          []*webglExt // the extensions it can have (nil: not asked yet)
	lost          bool
	restorable    bool // lost, and its webglcontextlost event cancelled
	async         asyncFrames
}

// asyncFrames are the drawing buffer's reads for painting, which the GL
// thread does without the page waiting (it shows the last one done).
// Each read has a number: one done is shown only if it's newer than what
// the bitmap has (a synchronous read, toDataURL's, can overtake it).
type asyncFrames struct {
	mu       sync.Mutex
	ready    []byte // the latest read done, not yet shown (nil: none)
	readyW   int
	readyH   int
	readySeq uint64
	spare    [][]byte
	inflight bool   // a read's under way
	issued   uint64 // (page's thread, as are those below)
	shown    uint64 // the read the bitmap has
}

// WebGL's own enums.
const (
	glUnpackFlipY          = 0x9240
	glUnpackPremultiply    = 0x9241
	glContextLostWebGL     = 0x9242
	glUnpackColorspace     = 0x9243
	glBrowserDefault       = 0x9244
	glUnmaskedVendor       = 0x9245
	glUnmaskedRenderer     = 0x9246
	glMaxClientWaitTimeout = 0x9247
)

// webglContext is canvas ce's context of WebGL version v, made the first
// time; nil if it has another context, or WebGL can't be had.
func (e *scriptEnv) webglContext(ce *canvasEl, v int, opts js.Value) js.Value {
	if ce.gl != nil {
		if ce.gl.v == v {
			return ce.gl.o.Value()
		}
		return js.Null
	}
	if ce.obj != nil || !angle.Available() {
		return js.Null
	}
	a := webglAttrs{alpha: true, depth: true, antialias: true, premultipliedAlpha: true, powerPreference: "default"}
	if o := opts.Object(); o != nil {
		b := func(k string, p *bool) {
			if x := o.Get(k); !x.IsUndefined() {
				*p = x.Truthy()
			}
		}
		b("alpha", &a.alpha)
		b("depth", &a.depth)
		b("stencil", &a.stencil)
		b("antialias", &a.antialias)
		b("premultipliedAlpha", &a.premultipliedAlpha)
		b("preserveDrawingBuffer", &a.preserveDrawingBuffer)
		b("desynchronized", &a.desynchronized)
		b("failIfMajorPerformanceCaveat", &a.failIfMajorPerformanceCaveat)
		b("xrCompatible", &a.xrCompatible)
		if x := o.Get("powerPreference"); !x.IsUndefined() {
			if s := x.String(); s == "low-power" || s == "high-performance" {
				a.powerPreference = s
			}
		}
	}
	w, h := ce.bmp.W, ce.bmp.H
	gl, err := angle.New(angle.Options{Version: v, Alpha: a.alpha, Depth: a.depth, Stencil: a.stencil, Antialias: a.antialias}, w, h)
	if err != nil {
		return js.Null
	}
	g := &webglCtx{e: e, ce: ce, gl: gl, v: v, attrs: a, colorspace: glBrowserDefault, exts: map[string]*js.Object{}}
	g.iface = "WebGLRenderingContext"
	if v == 2 {
		g.iface = "WebGL2RenderingContext"
	}
	for k := range g.names {
		g.names[k] = map[uint32]*glObj{}
	}
	g.o = e.vm.NewObjectWithProto(e.protos[g.iface])
	g.o.SetSlot(webglSym, g)
	ce.gl = g
	ce.opaque = !a.alpha
	g.changed()
	return g.o.Value()
}

// changed: what's drawn may differ; a frame should show it.
func (g *webglCtx) changed() {
	g.drawn = true
	if !g.ce.asked {
		g.ce.asked = true
		g.e.z.restyled()
	}
}

// frame copies the drawing buffer into the canvas's bitmap, if it may
// have changed: for painting, drawImage and toDataURL.
func (g *webglCtx) frame() {
	if g == nil || g.lost {
		return
	}
	g.async.mu.Lock()
	inflight := g.async.inflight
	g.async.mu.Unlock()
	if !g.drawn && !inflight {
		g.applyFrame()
		return
	}
	g.drawn = false
	b := g.ce.bmp
	if w, h := g.gl.Size(); w != b.W || h != b.H {
		return
	}
	g.async.issued++
	g.gl.Frame(b.Pix, g.attrs.premultipliedAlpha)
	g.async.shown = g.async.issued // (what's still being read is older)
	b.Dirty = image.Rect(0, 0, b.W, b.H)
}

// frameAsync is frame for painting: the bitmap gets the last read done,
// and a read of what's been drawn since is begun without waiting; when
// it's done, a task shows it.
func (g *webglCtx) frameAsync() {
	if g == nil || g.lost {
		return
	}
	g.applyFrame()
	if !g.drawn {
		return
	}
	b := g.ce.bmp
	w, h := g.gl.Size()
	if w != b.W || h != b.H {
		g.drawn = false
		return
	}
	a := &g.async
	a.mu.Lock()
	if a.inflight { // (one at a time: the next when it's done)
		a.mu.Unlock()
		return
	}
	var buf []byte
	if n := len(a.spare); n > 0 {
		buf, a.spare = a.spare[n-1], a.spare[:n-1]
	}
	a.inflight = true
	a.mu.Unlock()
	if cap(buf) < 4*w*h {
		buf = make([]byte, 4*w*h)
	}
	buf = buf[:4*w*h]
	g.drawn = false
	a.issued++
	seq, e := a.issued, g.e
	e.glReads.Add(1)
	ok := g.gl.FrameAsync(buf, g.attrs.premultipliedAlpha, func() {
		a.mu.Lock()
		if seq > a.readySeq {
			if a.ready != nil {
				a.spare = append(a.spare, a.ready)
			}
			a.ready, a.readyW, a.readyH, a.readySeq = buf, w, h, seq
		} else {
			a.spare = append(a.spare, buf)
		}
		a.inflight = false
		a.mu.Unlock()
		e.post(func() { e.frameRead(g) })
		e.glReads.Add(-1)
	})
	if !ok {
		e.glReads.Add(-1)
		a.mu.Lock()
		a.inflight = false
		a.mu.Unlock()
	}
}

// applyFrame puts the last read done in the bitmap, if it's newer than
// what's there; true if it did.
func (g *webglCtx) applyFrame() bool {
	a := &g.async
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ready == nil {
		return false
	}
	buf := a.ready
	a.ready = nil
	a.spare = append(a.spare, buf)
	b := g.ce.bmp
	if a.readySeq <= a.shown || a.readyW != b.W || a.readyH != b.H {
		return false
	}
	a.shown = a.readySeq
	copy(b.Pix, buf)
	b.Dirty = image.Rect(0, 0, b.W, b.H)
	return true
}

// resized: the canvas's size was set; a new, clear drawing buffer.
func (g *webglCtx) resized() {
	g.gl.Resize(g.ce.bmp.W, g.ce.bmp.H)
	g.changed()
}

// synth records a WebGL error (one of each, as GL keeps them).
func (g *webglCtx) synth(code uint32) {
	for _, c := range g.errs {
		if c == code {
			return
		}
	}
	g.errs = append(g.errs, code)
}

// do queues GL calls.
func (g *webglCtx) do(f func()) { g.gl.Do(f) }

// sync runs GL calls that answer, after what's queued.
func (g *webglCtx) sync(f func()) { g.gl.Sync(f) }

// object wraps a new GL name of kind k.
func (g *webglCtx) object(k glKind, name uint32) *js.Object {
	if name == 0 {
		return nil
	}
	ob := &glObj{g: g, kind: k, name: name}
	ob.o = g.e.vm.NewObjectWithProto(g.e.protos[glKindIface[k]])
	ob.o.SetSlot(glObjSym, ob)
	if k != kSync {
		g.names[k][name] = ob
	}
	return ob.o
}

// byName is the object of kind k named n (nil: none, or 0).
func (g *webglCtx) byName(k glKind, n uint32) js.Value {
	if ob := g.names[k][n]; ob != nil && !ob.deleted {
		return ob.o.Value()
	}
	return js.Null
}

func glObjOf(v js.Value) *glObj {
	if o := v.Object(); o != nil {
		if x := o.Slot(glObjSym); x != nil {
			if ob, ok := x.(*glObj); ok {
				return ob
			}
		}
	}
	return nil
}

// ------------------------------------------------------------- arguments

// glArgs are a call's arguments, converted as WebIDL does.
type glArgs struct {
	g    *webglCtx
	c    js.Call
	name string
}

func (a *glArgs) n() int { return len(a.c.Args) }

// has says whether argument i was given (and isn't undefined).
func (a *glArgs) has(i int) bool {
	return i < len(a.c.Args) && !(a.c.Args[i]).IsUndefined()
}

func (a *glArgs) arg(i int) js.Value { return a.c.Arg(i) }

func toInt64(v js.Value) int64 {
	f := v.ToNumber()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int64(math.Trunc(math.Mod(f, 1<<64)))
}

func (a *glArgs) enum(i int) uint32 { return uint32(toInt64(a.arg(i))) }
func (a *glArgs) int(i int) int32   { return int32(toInt64(a.arg(i))) }
func (a *glArgs) i64(i int) int64   { return toInt64(a.arg(i)) }
func (a *glArgs) float(i int) float32 {
	return float32(a.arg(i).ToNumber())
}
func (a *glArgs) bool(i int) bool { return a.arg(i).Truthy() }

// intOr is argument i, or d if it wasn't given.
func (a *glArgs) intOr(i int, d int64) int64 {
	if !a.has(i) {
		return d
	}
	return a.i64(i)
}

func (a *glArgs) typeErr(i int, what string) {
	panic(a.g.e.vm.TypeError("Failed to execute '" + a.name + "' on '" + a.g.iface + "': parameter " +
		strconv.Itoa(i+1) + " is not of type '" + what + "'."))
}

// obj is argument i, an object of kind k or (nullable) null: a TypeError
// otherwise.
func (a *glArgs) obj(i int, k glKind, nullable bool) *glObj {
	v := a.arg(i)
	if v.IsNull() || v.IsUndefined() {
		if !nullable {
			a.typeErr(i, glKindIface[k])
		}
		return nil
	}
	ob := glObjOf(v)
	if ob == nil || ob.kind != k {
		a.typeErr(i, glKindIface[k])
	}
	return ob
}

// usable says whether ob (non-nil) may be used here: it's this
// context's, and not deleted; if not, WebGL's error is made (deleted
// gives err: INVALID_OPERATION for binding, INVALID_VALUE otherwise).
func (a *glArgs) usable(ob *glObj, err uint32) bool {
	if ob.g != a.g {
		a.g.synth(angle.INVALID_OPERATION)
		return false
	}
	if ob.deleted {
		a.g.synth(err)
		return false
	}
	return true
}

// name is an optional object's GL name (0 for null), or ok false (an
// error made) if it can't be used.
func (a *glArgs) objName(i int, k glKind, err uint32) (uint32, bool) {
	ob := a.obj(i, k, true)
	if ob == nil {
		return 0, true
	}
	if !a.usable(ob, err) {
		return 0, false
	}
	return ob.name, true
}

// loc is argument i, a WebGLUniformLocation or null; ok false (with
// WebGL's error) if it's not of the program in use.
func (a *glArgs) loc(i int) (int32, bool) {
	v := a.arg(i)
	if v.IsNull() || v.IsUndefined() {
		return -1, false // null: nothing set, no error
	}
	o := v.Object()
	isObj := o != nil
	var l *glLoc
	if isObj {
		if x := o.Slot(glLocSym); x != nil {
			l, _ = x.(*glLoc)
		}
	}
	if l == nil {
		a.typeErr(i, "WebGLUniformLocation")
	}
	if l.p.g != a.g || a.g.program != l.p || l.links != l.p.links {
		a.g.synth(angle.INVALID_OPERATION)
		return -1, false
	}
	return l.loc, true
}

// view is argument i's bytes, an ArrayBufferView (a TypeError if it's
// something else; nil for null when nullable).
func (a *glArgs) view(i int, nullable bool) ([]byte, viewKind) {
	v := a.arg(i)
	if nullable && (v.IsNull() || v.IsUndefined()) {
		return nil, notView
	}
	b, k := viewBytes(v)
	if k == notView {
		a.typeErr(i, "ArrayBufferView")
	}
	return b, k
}

// bufferSource is argument i's bytes: an ArrayBuffer or a view.
func (a *glArgs) bufferSource(i int) ([]byte, bool) {
	if o := a.arg(i).Object(); o != nil {
		return o.BufferSource()
	}
	return nil, false
}

// viewElem is a view kind's element size (1 for a DataView).
func viewElem(k viewKind) int {
	switch k {
	case viewInt16, viewUint16, viewFloat16:
		return 2
	case viewInt32, viewUint32, viewFloat32:
		return 4
	case viewFloat64, viewBigInt64, viewBigUint64:
		return 8
	}
	return 1
}

// list is argument i as a sequence of numbers: a typed array of kind k
// (its bytes, as is) or any iterable (each converted by conv into 4
// bytes). nil, false with a TypeError for anything else.
func (a *glArgs) list(i int, k viewKind, what string, conv func(js.Value) uint32) []byte {
	v := a.arg(i)
	if b, vk := viewBytes(v); vk == k {
		return append([]byte(nil), b...)
	}
	o := v.Object()
	ok := o != nil
	if !ok {
		a.typeErr(i, what)
	}
	if !o.IsArray() { // another iterable: as a sequence<> takes it
		from, _ := assertFunction(a.g.e.vm.Global().Get("Array").Object().Get("from"))
		r, err := from(js.Undefined, o.Value())
		if err != nil {
			a.typeErr(i, what)
		}
		o = r.Object()
	}
	n := int(toInt64(o.Get("length")))
	out := make([]byte, 4*n)
	for j := range n {
		u := conv(o.Get(strconv.Itoa(j)))
		out[4*j], out[4*j+1], out[4*j+2], out[4*j+3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
	}
	return out
}

func (a *glArgs) floats(i int) []byte {
	return a.list(i, viewFloat32, "(Float32Array or sequence<unrestricted float>)",
		func(v js.Value) uint32 { return math.Float32bits(float32(v.ToNumber())) })
}

func (a *glArgs) ints(i int) []byte {
	return a.list(i, viewInt32, "(Int32Array or sequence<long>)",
		func(v js.Value) uint32 { return uint32(int32(toInt64(v))) })
}

func (a *glArgs) uints(i int) []byte {
	return a.list(i, viewUint32, "(Uint32Array or sequence<unsigned long>)",
		func(v js.Value) uint32 { return uint32(toInt64(v)) })
}

// subList narrows a list of 4-byte elements by WebGL 2's srcOffset and
// srcLength (arguments i and i+1); nil with INVALID_VALUE if they reach
// past it.
func (a *glArgs) subList(b []byte, i int) []byte {
	n := int64(len(b) / 4)
	off, ln := a.intOr(i, 0), a.intOr(i+1, 0)
	if off < 0 || off > n || ln < 0 || off+ln > n {
		a.g.synth(angle.INVALID_VALUE)
		return nil
	}
	if ln == 0 {
		ln = n - off
	}
	return b[4*off : 4*(off+ln)]
}

// ptr is the address of b's first byte (nil if it's empty).
func ptr(b []byte) unsafe.Pointer {
	if len(b) == 0 {
		return nil
	}
	return unsafe.Pointer(&b[0])
}

// ------------------------------------------------------------------ setup

// glImpl is a method's implementation: it gives undefined for nil.
type glImpl func(a *glArgs) js.Value

func (e *scriptEnv) setupWebGL() {
	vm := e.vm
	this := func(c js.Call) *webglCtx {
		if o := c.This.Object(); o != nil {
			if v := o.Slot(webglSym); v != nil {
				if g, ok := v.(*webglCtx); ok {
					return g
				}
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	illegal := func(name string) *js.Object {
		f := ctorFunc(vm, func(c js.Call) *js.Object {
			panic(vm.TypeError("Failed to construct '" + name + "': Illegal constructor"))
		}).Object()
		f.Define("name", vm.ToValue(name), js.Configurable)
		return f
	}
	iface := func(name string, parent *js.Object) *js.Object {
		p := vm.NewObject()
		if parent != nil {
			p = vm.NewObjectWithProto(parent)
		}
		e.protos[name] = p
		e.ifaceObject(name, illegal(name), p)
		return p
	}
	// The objects.
	base := iface("WebGLObject", nil)
	for _, n := range glKindIface {
		iface(n, base)
	}
	iface("WebGLUniformLocation", nil)
	for _, n := range []string{"WebGLActiveInfo", "WebGLShaderPrecisionFormat"} {
		p := iface(n, nil)
		var keys []string
		if n == "WebGLActiveInfo" {
			keys = []string{"size", "type", "name"}
		} else {
			keys = []string{"rangeMin", "rangeMax", "precision"}
		}
		for _, k := range keys {
			k := k
			p.DefineAccessor(k, vm.ToValue(func(c js.Call) js.Value {
				if o := c.This.Object(); o != nil {
					if v := o.Slot(glObjSym); v != nil {
						if m, ok := v.(map[string]any); ok {
							return vm.ToValue(m[k])
						}
					}
				}
				panic(vm.TypeError("Illegal invocation"))
			}).Object(), nil, js.Enumerable|js.Configurable)
		}
	}

	impls := webglImpls()
	for _, ctx := range []struct {
		name   string
		mixins []string
	}{
		{"WebGLRenderingContext", []string{"WebGLRenderingContextBase", "WebGLRenderingContextOverloads"}},
		{"WebGL2RenderingContext", []string{"WebGLRenderingContextBase", "WebGL2RenderingContextBase", "WebGL2RenderingContextOverloads"}},
	} {
		p := vm.NewObject()
		e.protos[ctx.name] = p
		f := illegal(ctx.name)
		e.ifaceObject(ctx.name, f, p)
		for _, mx := range ctx.mixins {
			for _, c := range webglConsts[mx] {
				p.Define(c.name, vm.ToValue(c.v), js.Enumerable)
				f.Define(c.name, vm.ToValue(c.v), js.Enumerable)
			}
			for _, m := range webglMethods[mx] {
				impl := impls[m.name]
				if impl == nil {
					continue // (TestWebGLMethodsAllThere says which)
				}
				name, length := m.name, m.length
				fn := vm.ToValue(func(c js.Call) js.Value {
					g := this(c)
					a := &glArgs{g: g, c: c, name: name}
					if len(c.Args) < length {
						panic(vm.TypeError("Failed to execute '" + name + "' on '" + g.iface + "': " + strconv.Itoa(length) +
							" argument" + map[bool]string{true: "s"}[length > 1] + " required, but only " + strconv.Itoa(len(c.Args)) + " present."))
					}
					if g.lost && name != "isContextLost" && name != "getError" && name != "getContextAttributes" && name != "getExtension" && name != "getSupportedExtensions" {
						return lostValue(name)
					}
					if r := impl(a); !r.IsUndefined() {
						return r
					}
					return js.Undefined
				}).Object()
				fn.Define("name", vm.ToValue(name), js.Configurable)
				fn.Define("length", vm.ToValue(length), js.Configurable)
				p.Define(name, fn.Value(), js.Default)
			}
		}
		get := func(k string, f func(g *webglCtx) js.Value) {
			p.DefineAccessor(k, vm.ToValue(func(c js.Call) js.Value { return f(this(c)) }).Object(), nil, js.Enumerable|js.Configurable)
		}
		get("canvas", func(g *webglCtx) js.Value { return e.wrap(g.ce.n) })
		get("drawingBufferWidth", func(g *webglCtx) js.Value { w, _ := g.gl.Size(); return vm.ToValue(w) })
		get("drawingBufferHeight", func(g *webglCtx) js.Value { _, h := g.gl.Size(); return vm.ToValue(h) })
		get("drawingBufferFormat", func(g *webglCtx) js.Value { return vm.ToValue(angle.RGBA8) })
		for _, k := range []string{"drawingBufferColorSpace", "unpackColorSpace"} {
			p.DefineAccessor(k, vm.ToValue(func(c js.Call) js.Value { this(c); return vm.ToValue("srgb") }).Object(), vm.ToValue(func(c js.Call) js.Value { this(c); return js.Undefined }).Object(), js.Enumerable|js.Configurable)
		}
	}
	// WebGLContextEvent: webglcontextlost, restored and creationerror.
	if vm.Global().Get("Event").Object() != nil {
		e.runBuiltin("webgl", scriptWebGLEvent)
	}
}

// scriptWebGLEvent makes WebGLContextEvent.
const scriptWebGLEvent = `(function () {
			class WebGLContextEvent extends Event {
				#sm;
				constructor(type, init) { super(type, init); this.#sm = init && init.statusMessage !== undefined ? String(init.statusMessage) : ""; }
				get statusMessage() { return this.#sm; }
			}
			Object.defineProperty(globalThis, "WebGLContextEvent", {value: WebGLContextEvent, writable: true, configurable: true});
		})()`

// lostValue is what a method gives on a lost context: null for those
// giving objects or values, false for is*, nothing else.
func lostValue(name string) js.Value {
	switch {
	case strings.HasPrefix(name, "is"):
		return js.False
	case strings.HasPrefix(name, "get"), strings.HasPrefix(name, "create"), name == "checkFramebufferStatus":
		return js.Null
	}
	return js.Undefined
}
