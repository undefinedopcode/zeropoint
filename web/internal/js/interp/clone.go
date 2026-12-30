package interp

import (
	"math"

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
type Serialized struct{ root *snode }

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

// snode is one value of a Serialized: shared references (and cycles) are
// the same node.
type snode struct {
	kind  skind
	prim  value.Value // sPrim, sBoxed: the primitive (strings, numbers and BigInts belong to no runtime)
	t     float64     // sDate's time value
	src   *atom.String
	flags string // sRegExp's
	data  []byte // sBuffer
	ta    taKind // sTyped
	buf   *snode // sTyped, sView
	off   int
	n     int // sTyped's length (-1: tracks the buffer); sView's byte length; sArray's length
	keys  []*atom.String
	vals  []*snode // sArray, sObject: the values of keys; sMap: keys then values; sSet: members
	name  string   // sError
	msg   *atom.String
	stack value.Value
	cause *snode
	host  any // sHost
}

// Serialize copies v out of rt. host, when set, is asked about every
// platform object (any object structured clone doesn't know): it
// returns what stands for it (given to Deserialize's host), or ok false
// to copy it as a plain object, or an error. Getters run (their throws
// are returned).
func (rt *Runtime) Serialize(v value.Value, host func(o *object.Object) (x any, ok bool, err error)) (*Serialized, error) {
	c := &serializer{rt: rt, memo: map[*object.Object]*snode{}, host: host}
	root, err := c.ser(v)
	if err != nil {
		return nil, err
	}
	return &Serialized{root}, nil
}

type serializer struct {
	rt   *Runtime
	memo map[*object.Object]*snode
	host func(o *object.Object) (any, bool, error)
}

func (c *serializer) keep(o *object.Object, n *snode) *snode {
	c.memo[o] = n
	return n
}

func (c *serializer) ser(v value.Value) (*snode, error) {
	rt := c.rt
	o := object.Of(v)
	if o == nil {
		if sym := atom.SymbolOf(v); sym != nil {
			return nil, &CloneError{What: rt.shown(v)}
		}
		return &snode{kind: sPrim, prim: v}, nil
	}
	if m, ok := c.memo[o]; ok {
		return m, nil
	}
	if o.IsProxy() {
		return nil, &CloneError{What: "#<Object>"}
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
			return nil, &CloneError{What: "A detached ArrayBuffer"}
		}
		if h.shared && rt.Storing {
			return nil, &CloneError{"A SharedArrayBuffer", "can not be serialized for storage."}
		}
		return c.keep(o, &snode{kind: sBuffer, data: append([]byte(nil), h.data...)}), nil
	case *typedArray:
		n := c.keep(o, &snode{kind: sTyped, ta: h.kind, off: h.offset, n: h.fixed})
		var err error
		n.buf, err = c.ser(h.bufObj.Value())
		return n, err
	case *dataView:
		n := c.keep(o, &snode{kind: sView, off: h.offset, n: h.fixed})
		var err error
		n.buf, err = c.ser(h.bufObj.Value())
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
			n.cause = cn
		}
		return n, nil
	}
	if o.IsArray() {
		n := c.keep(o, &snode{kind: sArray, n: int(o.Length())})
		return n, c.props(o, n)
	}
	if c.host != nil {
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
	switch o.Host().(type) {
	case nil, *mappedArgs:
		n := c.keep(o, &snode{kind: sObject})
		return n, c.props(o, n)
	}
	if t, ok := TemporalInfoOf(v); ok {
		return nil, &CloneError{What: "[object Temporal." + t.Kind + "]"}
	}
	return nil, &CloneError{What: "#<" + rt.classOf(v) + ">"}
}

// props copies o's own enumerable string-keyed properties into n.
func (c *serializer) props(o *object.Object, n *snode) error {
	rt := c.rt
	keys, th := rt.ownKeys(o)
	if th != nil {
		return rt.errorOf(th)
	}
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
	if s == nil || s.root == nil {
		return value.Undefined, nil
	}
	d := &deserializer{rt: rt, memo: map[*snode]value.Value{}, host: host}
	return d.make(s.root)
}

type deserializer struct {
	rt   *Runtime
	memo map[*snode]value.Value
	host func(x any) (value.Value, error)
}

func (d *deserializer) make(n *snode) (value.Value, error) {
	if n.kind == sPrim {
		return n.prim, nil
	}
	if v, ok := d.memo[n]; ok {
		return v, nil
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
		out = rt.NewArrayBuffer(append([]byte(nil), n.data...))
	case sTyped:
		bv, err := d.make(n.buf)
		if err != nil {
			return value.Undefined, err
		}
		bo := object.Of(bv)
		out = object.NewWithClass(rt.Realm, rt.taProtos[n.ta], rt.taClass)
		out.SetHost(&typedArray{kind: n.ta, buf: bo.Host().(*arrayBuffer), bufObj: bo, offset: n.off, fixed: n.n})
	case sView:
		bv, err := d.make(n.buf)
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
		d.memo[n] = out.Value()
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
		d.memo[n] = out.Value()
		out.DefineOwnProperty(rt.atoms.stack, object.Property{Getter: rt.stackGet.Value(), Setter: rt.stackSet.Value(), Flags: object.IsAccessor | object.Configurable})
		if n.msg != nil {
			out.DefineOwnProperty(rt.atoms.message, object.Property{Value: n.msg.Value(), Flags: object.Writable | object.Configurable})
		}
		if n.cause != nil {
			cv, err := d.make(n.cause)
			if err != nil {
				return value.Undefined, err
			}
			out.DefineOwnProperty(rt.key("cause"), object.Property{Value: cv, Flags: object.Writable | object.Configurable})
		}
		return out.Value(), nil
	case sArray:
		out = rt.NewArray(nil)
		out.DefineOwnProperty(rt.atoms.length, object.Property{Value: value.Number(float64(n.n)), Flags: object.Writable})
		d.memo[n] = out.Value()
		return out.Value(), d.props(n, out)
	case sObject:
		out = rt.NewObject()
		d.memo[n] = out.Value()
		return out.Value(), d.props(n, out)
	case sHost:
		if d.host == nil {
			return value.Undefined, &CloneError{What: "A platform object"}
		}
		v, err := d.host(n.host)
		if err != nil {
			return value.Undefined, err
		}
		d.memo[n] = v
		return v, nil
	}
	d.memo[n] = out.Value()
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
	size = func(n *snode) int {
		if n == nil || seen[n] {
			return 0
		}
		seen[n] = true
		t := 8 + len(n.data) + len(n.flags) + len(n.name) + size(n.buf) + size(n.cause)
		if n.kind == sPrim || n.kind == sBoxed {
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
			t += size(v)
		}
		return t
	}
	return size(s.root)
}
