package interp

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Structured clone (HTML's StructuredSerialize and StructuredDeserialize),
// in two halves so that a copy can cross threads: a worker's runtime runs
// on its own goroutine, so the sender serializes a value into a
// Serialized that belongs to no runtime, and the receiver makes it in its
// own. A clone in one runtime is both halves.

// cloneProtos are a realm's intrinsics deserializing needs that the
// realm doesn't otherwise keep.
type cloneProtos struct{ m, set, dataView *object.Object }

func (rt *Runtime) cloneProtosOf() *cloneProtos {
	if rt.cloned == nil {
		rt.cloned = &cloneProtos{}
	}
	return rt.cloned
}

// A Serialized is a value copied out of a runtime, to be made again in
// any runtime (once or more), on that runtime's goroutine.
type Serialized struct {
	root   sval
	moving []*snode // buffers whose bytes are still where they were
}

// CloneError is a DataCloneError: what couldn't be cloned.
// (why: the rest of the sentence, "could not be cloned." if "").
type CloneError struct{ What, Why string }

func (e *CloneError) Error() string {
	if e.Why != "" {
		return e.What + " " + e.Why
	}
	return e.What + " could not be cloned."
}

type skind uint8

const (
	sPrim skind = iota
	sBoxed
	sDate
	sRegExp
	sBuffer
	sTyped
	sView
	sMap
	sSet
	sError
	sArray
	sObject
	sHost
)

// sval is a value in a Serialized: a primitive (strings, numbers and
// BigInts belong to no runtime), or a node.
type sval struct {
	prim value.Value
	node *snode
}

// snode is one object of a Serialized: shared references (and cycles) are
// the same node.
type snode struct {
	kind  skind
	again bool        // it's there more than once (or in itself)
	prim  value.Value // sBoxed: the primitive
	t     float64     // sDate's time value
	src   *atom.String
	flags string       // sRegExp's
	data  []byte       // sBuffer
	max   int          // sBuffer: a resizable one's maxByteLength, else -1
	from  *arrayBuffer // sBuffer: one that's moved, till Take
	moved bool         // sBuffer: data is for the first to make it
	ta    taKind       // sTyped
	buf   *snode       // sTyped, sView
	off   int
	n     int // sTyped's length (-1: tracks the buffer); sView's byte length; sArray's length
	// keys are sArray's and sObject's (objects alike share them), vals
	// their values; sMap's keys then values, sSet's members. elems are an
	// sArray's first elements, without keys.
	keys  []*atom.String
	vals  []sval
	elems []sval
	name  string // sError
	msg   *atom.String
	stack value.Value
	cause *sval
	host  any // sHost
}

// Serialize copies v out of rt. host, when set, is asked about every
// platform object (any object structured clone doesn't know): it
// returns what stands for it (given to Deserialize's host), or ok false
// to copy it as a plain object, or an error. Getters run (their throws
// are returned). The ArrayBuffers moving aren't copied, wherever they are
// in v: Take takes their bytes.
func (rt *Runtime) Serialize(v value.Value, host func(o *object.Object) (x any, ok bool, err error), moving ...*object.Object) (*Serialized, error) {
	c := &serializer{rt: rt, memo: map[*object.Object]*snode{}, host: host}
	for _, o := range moving {
		if b, ok := o.Host().(*arrayBuffer); ok {
			c.memo[o] = &snode{kind: sBuffer, from: b, max: b.max}
			c.moving = append(c.moving, c.memo[o])
		}
	}
	root, err := c.ser(v)
	if err != nil {
		return nil, err
	}
	return &Serialized{root, c.moving}, nil
}

// Take moves the bytes of the buffers Serialize was told are moving into
// s, and detaches them. (That they can be is for the caller to see to
// first: BufferState.)
func (s *Serialized) Take() {
	for _, n := range s.moving {
		b := n.from
		n.from, n.data, n.max, n.moved = nil, b.data, b.max, true
		b.detach()
	}
	s.moving = nil
}

// What BufferState says of an ArrayBuffer.
const (
	NoBuffer = iota // it isn't one
	BufferOK
	BufferDetached
	BufferHeld // it can't be detached (a WebAssembly.Memory's)
)

// BufferState says whether o is an ArrayBuffer that can be detached.
func BufferState(o *object.Object) int {
	b, ok := o.Host().(*arrayBuffer)
	switch {
	case !ok || b.shared:
		return NoBuffer
	case b.detached:
		return BufferDetached
	case b.held:
		return BufferHeld
	}
	return BufferOK
}

// InterfaceOf is the name of the platform's interface o is an object of:
// the nearest of its prototypes that has a name of its own and a
// constructor no script of the page's made ("": a plain object, or of a
// class of the page's).
func (rt *Runtime) InterfaceOf(o *object.Object) string {
	for p, n := o.Proto(), 0; p != nil && n < 1000; p, n = p.Proto(), n+1 {
		if p.Proto() == nil || proxyOf(p) != nil {
			break // (Object.prototype)
		}
		c, ok := p.OrdinaryGetOwnProperty(rt.atoms.constructor)
		if !ok || c.IsAccessor() {
			continue
		}
		f := fnOf(object.Of(c.Value))
		if f == nil || f.code != nil && (f.code.File == nil || !rt.builtinFiles[f.code.File.Name()]) {
			continue
		}
		if t, ok := p.OrdinaryGetOwnProperty(rt.sym.toStringTag.Atom()); ok && !t.IsAccessor() {
			if s := atom.StringOf(t.Value); s != nil {
				return s.String()
			}
		}
	}
	return ""
}

// ownUncloned are the language's own that can't be.
var ownUncloned = map[string]bool{"WeakMap": true, "WeakSet": true, "WeakRef": true, "Promise": true, "FinalizationRegistry": true,
	"DisposableStack": true, "AsyncDisposableStack": true, "SharedArrayBuffer": true}

// uncloned is the error for o, of the interface name (InterfaceOf).
func (rt *Runtime) uncloned(o *object.Object, name string) error {
	switch name {
	case "":
		return &CloneError{What: rt.shown(o.Value())}
	case "Window", "HTMLAllCollection":
		return &CloneError{What: "#<" + name + ">"}
	case "ReadableStream", "WritableStream", "TransformStream", "MessagePort":
		return &CloneError{"A " + name, "could not be cloned because it was not transferred."}
	case "OffscreenCanvas":
		return &CloneError{"An " + name, "could not be cloned because it was not transferred."}
	}
	if ownUncloned[name] || strings.Contains(name, ".") { // (the language's own, or WebAssembly's)
		return &CloneError{What: rt.shown(o.Value())}
	}
	return &CloneError{What: name + " object"}
}

type serializer struct {
	rt     *Runtime
	memo   map[*object.Object]*snode
	host   func(o *object.Object) (any, bool, error)
	moving []*snode
	names  map[*object.Shape][]*atom.String // plain objects' keys
	lastOf *object.Shape                    // (the last asked for, and its)
	last   []*atom.String
}

func (c *serializer) keep(o *object.Object, n *snode) *snode {
	c.memo[o] = n
	return n
}

func (c *serializer) ser(v value.Value) (sval, error) {
	o := object.Of(v)
	if o == nil {
		if s := atom.StringOf(v); s != nil {
			s.Flatten() // (it may be read on another goroutine)
		} else if atom.SymbolOf(v) != nil {
			return sval{}, &CloneError{What: c.rt.shown(v)}
		}
		return sval{prim: v}, nil
	}
	if m, ok := c.memo[o]; ok {
		m.again = true
		return sval{node: m}, nil
	}
	n, err := c.object(o, v)
	return sval{node: n}, err
}

// object is ser of object o, v, not come by before.
func (c *serializer) object(o *object.Object, v value.Value) (*snode, error) {
	rt := c.rt
	if o.IsProxy() {
		for o.IsProxy() && ProxyTarget(o) != nil {
			o = ProxyTarget(o)
		}
		if o.IsArray() {
			return nil, &CloneError{What: "[object Object]"} // (V8's word for it)
		}
		return nil, rt.uncloned(o, rt.InterfaceOf(o))
	}
	switch h := o.Host().(type) {
	case *primitiveBox:
		if atom.SymbolOf(h.v) != nil {
			return nil, &CloneError{What: "Symbol object"}
		}
		return c.keep(o, &snode{kind: sBoxed, prim: h.v}), nil
	case *dateData:
		return c.keep(o, &snode{kind: sDate, t: h.t}), nil
	case *regexpData:
		return c.keep(o, &snode{kind: sRegExp, src: h.source, flags: h.flags}), nil
	case *arrayBuffer:
		if h.detached {
			return nil, &CloneError{"An ArrayBuffer", "is detached and could not be cloned."}
		}
		if h.shared && rt.Storing {
			return nil, &CloneError{"A SharedArrayBuffer", "can not be serialized for storage."}
		}
		return c.keep(o, &snode{kind: sBuffer, data: append([]byte(nil), h.data...), max: h.max}), nil
	case *typedArray:
		if _, out := h.length(); out && !h.buf.detached {
			return nil, &CloneError{What: rt.shown(v)}
		}
		n := c.keep(o, &snode{kind: sTyped, ta: h.kind, off: h.offset, n: h.fixed})
		b, err := c.ser(h.bufObj.Value())
		n.buf = b.node
		return n, err
	case *dataView:
		if _, out := h.length(); out && !h.buf.detached {
			return nil, &CloneError{What: rt.shown(v)}
		}
		n := c.keep(o, &snode{kind: sView, off: h.offset, n: h.fixed})
		b, err := c.ser(h.bufObj.Value())
		n.buf = b.node
		return n, err
	case *mapData:
		n := c.keep(o, &snode{kind: sMap})
		if h.set {
			n.kind = sSet
		}
		var ks, vs []value.Value
		for _, e := range h.entries {
			if e.k != value.Hole {
				ks, vs = append(ks, e.k), append(vs, e.v)
			}
		}
		for _, k := range ks {
			kn, err := c.ser(k)
			if err != nil {
				return nil, err
			}
			n.vals = append(n.vals, kn)
		}
		if !h.set {
			for _, x := range vs {
				vn, err := c.ser(x)
				if err != nil {
					return nil, err
				}
				n.vals = append(n.vals, vn)
			}
		}
		return n, nil
	case *errorTag:
		name, th := rt.Get(v, rt.atoms.name)
		if th != nil {
			return nil, rt.errorOf(th)
		}
		ns, _ := rt.ToString(name)
		n := c.keep(o, &snode{kind: sError, name: "Error"})
		switch s := ns.String(); s {
		case "EvalError", "RangeError", "ReferenceError", "SyntaxError", "TypeError", "URIError":
			n.name = s
		}
		if p, ok := o.GetOwnProperty(rt.atoms.message); ok && !p.IsAccessor() {
			s, th := rt.ToString(p.Value)
			if th != nil {
				return nil, rt.errorOf(th)
			}
			n.msg = s
		}
		if s := rt.Stack(v); s != "" {
			n.stack = atom.New(s).Value()
		}
		if p, ok := o.GetOwnProperty(rt.key("cause")); ok && !p.IsAccessor() {
			cn, err := c.ser(p.Value)
			if err != nil {
				return nil, err
			}
			n.cause = &cn
		}
		return n, nil
	}
	if o.IsArray() {
		n := c.keep(o, &snode{kind: sArray, n: int(o.Length())})
		return n, c.props(o, n)
	}
	name := rt.InterfaceOf(o)
	if c.host != nil && (name != "" || o.HasSlots()) {
		x, ok, err := c.host(o)
		if err != nil {
			return nil, err
		}
		if ok {
			return c.keep(o, &snode{kind: sHost, host: x}), nil
		}
	}
	if o.IsCallable() {
		return nil, &CloneError{What: rt.shown(v)} // (as V8 shows it: its source)
	}
	if name != "" || o.IsArguments() {
		return nil, rt.uncloned(o, name)
	}
	switch o.Host().(type) {
	case nil:
		n := c.keep(o, &snode{kind: sObject})
		return n, c.props(o, n)
	}
	if t, ok := TemporalInfoOf(v); ok {
		return nil, &CloneError{What: "[object Temporal." + t.Kind + "]"}
	}
	return nil, &CloneError{What: rt.shown(v)}
}

// props copies o's own enumerable string-keyed properties into n.
func (c *serializer) props(o *object.Object, n *snode) error {
	rt := c.rt
	keys, sh := o.PlainKeys()
	if n.kind == sArray {
		if keys, sh = o.PlainNames(); sh != nil {
			if _, ok := o.PackedElement(0); uint32(n.n) != o.Elements() || n.n > 0 && !ok {
				sh = nil // (with holes, or more than values)
			}
		}
		for i := range uint32(n.n) {
			if sh == nil {
				break
			}
			if n.elems == nil {
				n.elems = make([]sval, 0, n.n)
			}
			v, ok := o.PackedElement(i)
			if !ok { // (it's changed meanwhile: the rest are as any properties)
				rest := make([]atom.Atom, 0, n.n-int(i)+len(keys))
				for ; i < uint32(n.n); i++ {
					rest = append(rest, rt.Atoms.IndexAtom(i))
				}
				return c.each(o, n, append(rest, keys...))
			}
			vn, err := c.ser(v)
			if err != nil {
				return err
			}
			n.elems = append(n.elems, vn)
		}
	}
	if sh != nil {
		if len(keys) == 0 {
			return nil
		}
		n.keys = c.namesOf(sh, keys)
		n.vals = make([]sval, 0, len(keys))
		for i := range keys {
			v, ok := o.PlainValue(sh, i)
			if !ok {
				n.keys = slices.Clone(n.keys[:i])
				return c.each(o, n, keys[i:])
			}
			vn, err := c.ser(v)
			if err != nil {
				return err
			}
			n.vals = append(n.vals, vn)
		}
		return nil
	}
	keys, th := rt.ownKeys(o)
	if th != nil {
		return rt.errorOf(th)
	}
	return c.each(o, n, keys)
}

// namesOf are keys, those of objects of shape sh, as strings.
func (c *serializer) namesOf(sh *object.Shape, keys []atom.Atom) []*atom.String {
	if sh == c.lastOf {
		return c.last
	}
	s, ok := c.names[sh]
	if !ok {
		s = make([]*atom.String, len(keys))
		for i, k := range keys {
			s[i] = c.rt.Atoms.Name(k)
		}
		if c.names == nil {
			c.names = map[*object.Shape][]*atom.String{}
		}
		c.names[sh] = s
	}
	c.lastOf, c.last = sh, s
	return s
}

// each copies those of o's properties keys that it has, and are
// enumerable, into n.
func (c *serializer) each(o *object.Object, n *snode, keys []atom.Atom) error {
	rt := c.rt
	for _, k := range keys {
		if rt.Atoms.IsSymbol(k) {
			continue
		}
		p, ok, th := rt.getOwnProperty(o, k)
		if th != nil {
			return rt.errorOf(th)
		}
		if !ok || p.Flags&object.Enumerable == 0 {
			continue
		}
		v, th := rt.Get(o.Value(), k)
		if th != nil {
			return rt.errorOf(th)
		}
		vn, err := c.ser(v)
		if err != nil {
			return err
		}
		n.keys = append(n.keys, rt.Atoms.Name(k))
		n.vals = append(n.vals, vn)
	}
	return nil
}

// Deserialize makes s in rt (the runtime running). host makes, in rt,
// what Serialize's host gave for a platform object.
func (rt *Runtime) Deserialize(s *Serialized, host func(x any) (value.Value, error)) (value.Value, error) {
	if s == nil {
		return value.Undefined, nil
	}
	d := &deserializer{rt: rt, memo: map[*snode]value.Value{}, host: host}
	return d.make(s.root)
}

type deserializer struct {
	rt   *Runtime
	memo map[*snode]value.Value
	host func(x any) (value.Value, error)

	vals []value.Value // those of the objects being made
	// shapes are plain objects' by their keys (the first's place: objects
	// alike share them), nil if they can't be made at once; last is that
	// of lastOf.
	shapes map[**atom.String]*object.Shape
	lastOf **atom.String
	last   *object.Shape
}

// keep remembers what n was made as, if it's asked for again.
func (d *deserializer) keep(n *snode, v value.Value) {
	if n.again {
		d.memo[n] = v
	}
}

func (d *deserializer) make(s sval) (value.Value, error) {
	n := s.node
	if n == nil {
		return s.prim, nil
	}
	if n.again {
		if v, ok := d.memo[n]; ok {
			return v, nil
		}
	}
	rt := d.rt
	cp := rt.cloneProtosOf()
	var out *object.Object
	switch n.kind {
	case sBoxed:
		o, th := rt.ToObject(n.prim)
		if th != nil {
			return value.Undefined, rt.errorOf(th)
		}
		out = o
	case sDate:
		out = object.New(rt.Realm, rt.DateProto)
		out.SetHost(&dateData{t: n.t})
	case sRegExp:
		v, th := rt.regexpCreate(n.src.Value(), atom.New(n.flags).Value())
		if th != nil {
			return value.Undefined, rt.errorOf(th)
		}
		out = object.Of(v)
	case sBuffer:
		data := n.data
		switch {
		case n.moved:
			n.data = nil // (it's here now, and goes nowhere else)
			out = rt.NewArrayBuffer(data)
		case n.max >= 0:
			out = rt.NewArrayBuffer(append(make([]byte, 0, len(data)), data...))
		default:
			out = rt.NewArrayBuffer(append([]byte(nil), data...))
		}
		out.Host().(*arrayBuffer).max = n.max
	case sTyped:
		bv, err := d.make(sval{node: n.buf})
		if err != nil {
			return value.Undefined, err
		}
		bo := object.Of(bv)
		out = object.NewWithClass(rt.Realm, rt.taProtos[n.ta], rt.taClass)
		out.SetHost(&typedArray{kind: n.ta, buf: bo.Host().(*arrayBuffer), bufObj: bo, offset: n.off, fixed: n.n})
	case sView:
		bv, err := d.make(sval{node: n.buf})
		if err != nil {
			return value.Undefined, err
		}
		bo := object.Of(bv)
		out = object.New(rt.Realm, cp.dataView)
		out.SetHost(&dataView{buf: bo.Host().(*arrayBuffer), bufObj: bo, offset: n.off, fixed: n.n})
	case sMap, sSet:
		m := &mapData{set: n.kind == sSet}
		proto := cp.m
		if m.set {
			proto = cp.set
		}
		out = object.New(rt.Realm, proto)
		out.SetHost(m)
		d.keep(n, out.Value())
		if m.set {
			for _, k := range n.vals {
				kv, err := d.make(k)
				if err != nil {
					return value.Undefined, err
				}
				m.put(kv, value.Undefined)
			}
		} else {
			half := len(n.vals) / 2
			for i := 0; i < half; i++ {
				kv, err := d.make(n.vals[i])
				if err != nil {
					return value.Undefined, err
				}
				vv, err := d.make(n.vals[half+i])
				if err != nil {
					return value.Undefined, err
				}
				m.put(kv, vv)
			}
		}
		return out.Value(), nil
	case sError:
		out = object.New(rt.Realm, rt.errorProtos[n.name])
		out.SetHost(&errorTag{text: n.stack, made: true})
		d.keep(n, out.Value())
		out.DefineOwnProperty(rt.atoms.stack, object.Property{Getter: rt.stackGet.Value(), Setter: rt.stackSet.Value(), Flags: object.IsAccessor | object.Configurable})
		if n.msg != nil {
			out.DefineOwnProperty(rt.atoms.message, object.Property{Value: n.msg.Value(), Flags: object.Writable | object.Configurable})
		}
		if n.cause != nil {
			cv, err := d.make(*n.cause)
			if err != nil {
				return value.Undefined, err
			}
			out.DefineOwnProperty(rt.key("cause"), object.Property{Value: cv, Flags: object.Writable | object.Configurable})
		}
		return out.Value(), nil
	case sArray:
		if !n.again && len(n.elems) == n.n {
			vals := make([]value.Value, n.n)
			for i, e := range n.elems {
				v, err := d.make(e)
				if err != nil {
					return value.Undefined, err
				}
				vals[i] = v
			}
			out = object.NewArrayOf(rt.Realm, rt.ArrayProto, vals)
			return out.Value(), d.props(n, out)
		}
		out = rt.NewArray(nil)
		out.DefineOwnProperty(rt.atoms.length, object.Property{Value: value.Number(float64(n.n)), Flags: object.Writable})
		d.keep(n, out.Value())
		for i, e := range n.elems {
			v, err := d.make(e)
			if err != nil {
				return value.Undefined, err
			}
			out.DefineOwnProperty(rt.Atoms.IndexAtom(uint32(i)), object.Property{Value: v, Flags: object.Default})
		}
		return out.Value(), d.props(n, out)
	case sObject:
		if sh := d.shapeOf(n); sh != nil {
			base := len(d.vals)
			for _, e := range n.vals {
				v, err := d.make(e)
				if err != nil {
					return value.Undefined, err
				}
				d.vals = append(d.vals, v)
			}
			out = object.NewWithShape(sh, d.vals[base:])
			d.vals = d.vals[:base]
			return out.Value(), nil
		}
		out = rt.NewObject()
		d.keep(n, out.Value())
		return out.Value(), d.props(n, out)
	case sHost:
		if d.host == nil {
			return value.Undefined, &CloneError{What: "A platform object"}
		}
		v, err := d.host(n.host)
		if err != nil {
			return value.Undefined, err
		}
		d.keep(n, v)
		return v, nil
	}
	d.keep(n, out.Value())
	return out.Value(), nil
}

func (d *deserializer) props(n *snode, to *object.Object) error {
	for i, k := range n.keys {
		v, err := d.make(n.vals[i])
		if err != nil {
			return err
		}
		to.DefineOwnProperty(d.rt.Atoms.Intern(k), object.Property{Value: v, Flags: object.Writable | object.Enumerable | object.Configurable})
	}
	return nil
}

// shapeOf is the shape plain object n is made with at once, its values
// made first: nil if it's in itself, or can't be.
func (d *deserializer) shapeOf(n *snode) *object.Shape {
	if n.again || len(n.keys) == 0 {
		return nil
	}
	at := &n.keys[0]
	if at == d.lastOf {
		return d.last
	}
	sh, ok := d.shapes[at]
	if !ok {
		sh = d.rt.Realm.RootShape(d.rt.ObjectProto)
		for _, k := range n.keys {
			if sh = sh.Grow(d.rt.Atoms.Intern(k)); sh == nil {
				break
			}
		}
		if d.shapes == nil {
			d.shapes = map[**atom.String]*object.Shape{}
		}
		d.shapes[at] = sh
	}
	d.lastOf, d.last = at, sh
	return sh
}

// Clone is structured clone in rt: host, when set, gives a platform
// object's copy (ok false: copy it as a plain object).
func (rt *Runtime) Clone(v value.Value, host func(o *object.Object) (copy value.Value, ok bool, err error)) (value.Value, error) {
	var sh func(o *object.Object) (any, bool, error)
	if host != nil {
		sh = func(o *object.Object) (any, bool, error) {
			c, ok, err := host(o)
			return c, ok, err
		}
	}
	s, err := rt.Serialize(v, sh)
	if err != nil {
		return value.Undefined, err
	}
	return rt.Deserialize(s, func(x any) (value.Value, error) { return x.(value.Value), nil })
}

var _ = math.NaN

// Size is about how many bytes s holds (its strings as UTF-16, numbers
// as 8, buffers' bytes, and property names): what storage counts it as.
func (s *Serialized) Size() int {
	if s == nil {
		return 0
	}
	seen := map[*snode]bool{}
	var size func(n *snode) int
	str := func(v value.Value) int {
		if v.IsHeap() && v.HeapKind() == value.KindString {
			return 2 * (*atom.String)(v.Pointer()).Len()
		}
		return 8
	}
	of := func(v *sval) int {
		switch {
		case v == nil:
			return 0
		case v.node == nil:
			return 8 + str(v.prim)
		}
		return size(v.node)
	}
	size = func(n *snode) int {
		if n == nil || seen[n] {
			return 0
		}
		seen[n] = true
		t := 8 + len(n.data) + len(n.flags) + len(n.name) + size(n.buf) + of(n.cause)
		if n.kind == sBoxed {
			t += str(n.prim)
		}
		if n.src != nil {
			t += 2 * n.src.Len()
		}
		if n.msg != nil {
			t += 2 * n.msg.Len()
		}
		for _, k := range n.keys {
			t += 2 * k.Len()
		}
		for _, v := range n.vals {
			t += of(&v)
		}
		for i, v := range n.elems {
			t += 2*len(strconv.Itoa(i)) + of(&v)
		}
		return t
	}
	return of(&s.root)
}
