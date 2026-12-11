package jsspike

// Shape is an object's layout: its property names in slot order, and
// its prototype (each prototype has its own root shape, so a shape
// check also checks the prototype).
type Shape struct {
	proto  *Object
	parent *Shape
	keys   []string
	index  map[string]int // built once a shape has many keys
	trans  map[string]*Shape
	last   string // (one transition, before trans is needed)
	lastTo *Shape
}

func (s *Shape) lookup(k string) int {
	if s.index != nil {
		if i, ok := s.index[k]; ok {
			return i
		}
		return -1
	}
	for i := len(s.keys) - 1; i >= 0; i-- {
		if s.keys[i] == k {
			return i
		}
	}
	return -1
}

func (s *Shape) with(k string) *Shape {
	if s.lastTo != nil && s.last == k {
		return s.lastTo
	}
	if t := s.trans[k]; t != nil {
		return t
	}
	keys := make([]string, len(s.keys)+1)
	copy(keys, s.keys)
	keys[len(s.keys)] = k
	t := &Shape{proto: s.proto, parent: s, keys: keys}
	if len(keys) > 8 {
		t.index = make(map[string]int, len(keys))
		for i, k := range keys {
			t.index[k] = i
		}
	}
	if s.lastTo == nil {
		s.last, s.lastTo = k, t
	} else {
		if s.trans == nil {
			s.trans = map[string]*Shape{}
		}
		s.trans[k] = t
	}
	return t
}

type nativeFn func(rt *Runtime, this Value, args []Value) Value

// Object is every JS object: ordinary, array or function. The first
// four slots are inline, so a small object is one allocation.
type Object struct {
	kind   uint8
	array  bool
	isFn   bool
	proto  bool // (used as a prototype: adding to it bumps the epoch)
	shape  *Shape
	slots  []Value
	inline [4]Value
	elems  []Value
	fn     *Func    // a JS function's code
	ctx    *Context // its captured variables
	native nativeFn
	root   *Shape // (as a prototype: its objects' root shape)
}

func (rt *Runtime) newObject(s *Shape) *Object {
	o := &Object{kind: hObject, shape: s}
	o.slots = o.inline[:len(s.keys)]
	return o
}

func (o *Object) addSlot(v Value) {
	o.slots = append(o.slots, v)
}

// rootFor is the root shape of objects whose prototype is p.
func (rt *Runtime) rootFor(p *Object) *Shape {
	if p == nil {
		return rt.nullRoot
	}
	if p.root == nil {
		p.root = &Shape{proto: p}
		p.proto = true
	}
	return p.root
}

// get is o's property k, the slow way (the inline caches' miss).
func (rt *Runtime) get(o *Object, k string) Value {
	for p := o; p != nil; p = p.shape.proto {
		if i := p.shape.lookup(k); i >= 0 {
			return p.slots[i]
		}
		if p.isFn && k == "prototype" && p.fn != nil {
			return ObjectValue(rt.fnPrototype(p))
		}
	}
	return Undefined
}

// fnPrototype makes f's prototype object, the first time it's asked
// for (most functions never are).
func (rt *Runtime) fnPrototype(f *Object) *Object {
	if i := f.shape.lookup("prototype"); i >= 0 {
		return f.slots[i].Object()
	}
	p := rt.newObject(rt.objRoot)
	rt.set(p, "constructor", ObjectValue(f))
	rt.set(f, "prototype", ObjectValue(p))
	return p
}

func (rt *Runtime) set(o *Object, k string, v Value) {
	if i := o.shape.lookup(k); i >= 0 {
		o.slots[i] = v
		return
	}
	if o.isFn && k == "prototype" {
		// (as if it had been there: made now, then set)
		if o.shape.lookup(k) < 0 {
			o.shape = o.shape.with(k)
			o.addSlot(v)
			rt.epoch++
			return
		}
	}
	o.shape = o.shape.with(k)
	o.addSlot(v)
	if o.proto {
		rt.epoch++
	}
}

// propIC is a property site's inline cache: up to four shapes. An entry
// with a holder found the property on a prototype, valid while the
// epoch is unchanged.
type propIC struct {
	e [4]icEntry
	n uint8
}

type icEntry struct {
	shape  *Shape
	to     *Shape // (a set that adds the property: the shape after)
	idx    int32
	holder *Object
	epoch  uint32
}

func (c *propIC) add(e icEntry) {
	c.e[c.n&3] = e
	c.n++
}
