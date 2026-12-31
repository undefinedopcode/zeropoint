package object

import (
	"slices"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Object is a JS object.
type Object struct {
	value.Header
	flags  objFlags
	co     uint8 // slots past the inline ones in this allocation, after it (see alloc)
	shape  *Shape
	inline [4]value.Value // the first slots, in the object itself
	slots  []value.Value  // slots past the inline ones
	elems  *Elements      // indexed properties (nil: none yet)
	ext    *objExt        // what few objects have (nil: none of it)
}

// objExt is the part of an Object most don't need.
type objExt struct {
	class          *Class
	host           any    // the engine's value for an exotic or built-in object (a promise's state, ...)
	embed          any    // the embedder's value (a DOM node, ...)
	childRoot      *Shape // the root shape of objects with this prototype
	childArrayRoot *Shape // and of arrays
	private        []PrivateElement
	slots          []Slot
}

// Slot is an embedder's hidden value on an object, by its key.
type Slot struct {
	Key   any
	Value any
}

// SlotValue is o's value for key k (nil: none).
func (o *Object) SlotValue(k any) any {
	if o.ext == nil {
		return nil
	}
	for _, s := range o.ext.slots {
		if s.Key == k {
			return s.Value
		}
	}
	return nil
}

// HasSlots says whether a host keeps something with o.
func (o *Object) HasSlots() bool { return o.ext != nil && len(o.ext.slots) > 0 }

// SetSlot sets o's value for key k.
func (o *Object) SetSlot(k, v any) {
	x := o.extra()
	for i := range x.slots {
		if x.slots[i].Key == k {
			x.slots[i].Value = v
			return
		}
	}
	x.slots = append(x.slots, Slot{k, v})
}

// A PrivateElement is a class's private field, method or accessor on an
// object, found by its private name.
type PrivateElement struct {
	Name     *atom.Symbol
	Kind     uint8 // PrivateField, PrivateMethod or PrivateAccessor
	Value    value.Value
	Get, Set value.Value // (an accessor's; undefined: none)
}

const (
	PrivateField uint8 = iota
	PrivateMethod
	PrivateAccessor
)

// Private is o's private element named n (nil: none).
func (o *Object) Private(n *atom.Symbol) *PrivateElement {
	if o.ext == nil {
		return nil
	}
	for i := range o.ext.private {
		if o.ext.private[i].Name == n {
			return &o.ext.private[i]
		}
	}
	return nil
}

// AddPrivate adds a private element to o (whose name it hasn't).
func (o *Object) AddPrivate(e PrivateElement) {
	x := o.extra()
	x.private = append(x.private, e)
}

// extra is o's objExt, made if it has none.
func (o *Object) extra() *objExt {
	if o.ext == nil {
		o.ext = &objExt{}
	}
	return o.ext
}

type objFlags uint16

const (
	isProto    objFlags = 1 << iota // some shape's prototype: changes bump the epoch
	callable                        // the runtime's function object, embedding this one
	classed                         // ext.class is set
	proxied                         // a Proxy: (classed too) Get and Set stop at it
	noCtor                          // a function that isn't a constructor, though its code would be
	htmlDDA                         // [[IsHTMLDDA]] (document.all): typeof "undefined", falsy, == null
	platform                        // a web API interface's prototype
	hostProxy                       // a Proxy the embedder made (an exotic platform object: a form, by its controls' names)
	arguments                       // an arguments object
	branded                         // a function only for objects of such interfaces (an attribute's getter)
	window                          // a window, or another's proxy
	fixedProto                      // an immutable prototype exotic object
)

// SetHTMLDDA gives o the [[IsHTMLDDA]] internal slot (document.all's).
func (o *Object) SetHTMLDDA() { o.flags |= htmlDDA }

// IsHTMLDDA reports whether o has [[IsHTMLDDA]].
func (o *Object) IsHTMLDDA() bool { return o.flags&htmlDDA != 0 }

// IsHTMLDDA reports whether v is an object with [[IsHTMLDDA]].
func IsHTMLDDA(v value.Value) bool {
	o := Of(v)
	return o != nil && o.flags&htmlDDA != 0
}

// SetNoConstruct marks o (a function) not a constructor.
func (o *Object) SetNoConstruct() { o.flags |= noCtor }

// SetWindow marks o a window (a global object, or a proxy of one).
func (o *Object) SetWindow() { o.flags |= window }

// IsWindow reports whether v is an object SetWindow marked.
func IsWindow(v value.Value) bool {
	o := Of(v)
	return o != nil && o.flags&window != 0
}

// FixProto has o keep the prototype it has.
func (o *Object) FixProto() { o.flags |= fixedProto }

// ProtoFixed reports whether FixProto has been called on o.
func (o *Object) ProtoFixed() bool { return o.flags&fixedProto != 0 }

// SetPlatform marks o a web API interface's prototype.
func (o *Object) SetPlatform() { o.flags |= platform }

// twinSlot is the slot of an object's twin number.
type twinSlot struct{}

// SetTwin makes o one of the objects numbered n, which are all === each
// other.
func (o *Object) SetTwin(n uint64) {
	o.SetSlot(twinSlot{}, n)
	o.Twin = true
}

func init() {
	value.TwinOf = func(v value.Value) uint64 {
		n, _ := Of(v).SlotValue(twinSlot{}).(uint64)
		return n
	}
}

// SetHostProxy marks o, a Proxy, the embedder's: a platform object.
func (o *Object) SetHostProxy() { o.flags |= hostProxy }

// SetBranded marks o (a function) one that takes only platform objects
// as its receiver.
func (o *Object) SetBranded() { o.flags |= branded }

// Branded reports whether SetBranded marked o.
func (o *Object) Branded() bool { return o.flags&branded != 0 }

// IsPlatform reports whether v is an object of a web API's interface: it
// inherits from an interface's prototype, and isn't one itself.
func IsPlatform(v value.Value) bool {
	o := Of(v)
	if o == nil || o.flags&platform != 0 {
		return false
	}
	if o.flags&hostProxy != 0 {
		return true
	}
	for p := o.Proto(); p != nil; p = p.Proto() {
		if p.flags&platform != 0 {
			return true
		}
	}
	return false
}

// NoConstruct reports whether SetNoConstruct marked o.
func (o *Object) NoConstruct() bool { return o.flags&noCtor != 0 }

// SetProxy marks o (which has class hooks) as a Proxy: a Get or Set
// that reaches it, on it or as a prototype, gives the caller a proxy
// marker (see Accessor) to run its traps with.
func (o *Object) SetProxy() { o.flags |= proxied }

// IsProxy reports whether SetProxy marked o.
func (o *Object) IsProxy() bool { return o.flags&proxied != 0 }

// Accessor is a getter/setter pair, held in an accessor property's slot.
type Accessor struct {
	value.Header
	Get, Set value.Value // undefined when absent
	// Proxy (not nil) makes this a proxy marker: Get or Set reached a
	// Proxy, which the caller asks for Key (with its own receiver).
	Proxy *Object
	Key   atom.Atom
}

func proxyMarker(p *Object, key atom.Atom) *Accessor {
	return &Accessor{Header: value.Header{Kind: value.KindAccessor}, Get: value.Undefined, Set: value.Undefined, Proxy: p, Key: key}
}

// AccessorOf is v's accessor, or nil.
func AccessorOf(v value.Value) *Accessor {
	if v.HeapKind() == value.KindAccessor {
		return (*Accessor)(v.Pointer())
	}
	return nil
}

func newAccessor(get, set value.Value) value.Value {
	return value.FromHeap(unsafe.Pointer(&Accessor{Header: value.Header{Kind: value.KindAccessor}, Get: get, Set: set}))
}

// Property is a property's value and attributes, as a descriptor.
type Property struct {
	Value          value.Value // a data property's value
	Getter, Setter value.Value // an accessor property's functions (undefined: none)
	Flags          Flags
}

// IsAccessor reports whether p is an accessor property.
func (p Property) IsAccessor() bool { return p.Flags&IsAccessor != 0 }

// New makes an ordinary object with prototype proto (nil: none).
func New(r *Realm, proto *Object) *Object {
	return &Object{Header: value.Header{Kind: value.KindObject}, shape: r.rootFor(proto)}
}

// NewSized is New for an object a constructor makes: with room, in the
// same allocation, for the slots the objects made with its prototype
// before it grew to (as a constructor's objects mostly have the same
// properties). (Not for objects whose prototype is shared by unrelated
// ones, as Object.prototype is: one big one would make them all big.)
func NewSized(r *Realm, proto *Object) *Object {
	s := r.rootFor(proto)
	o := alloc(s.want)
	o.Header, o.shape = value.Header{Kind: value.KindObject}, s
	return o
}

// Objects with room for more slots than the inline ones, in the same
// allocation: what they read is together (not behind a pointer to
// another allocation, somewhere else in memory).
type (
	obj4 struct {
		Object
		x [4]value.Value
	}
	obj8 struct {
		Object
		x [8]value.Value
	}
	obj16 struct {
		Object
		x [16]value.Value
	}
	obj32 struct {
		Object
		x [32]value.Value
	}
	obj64 struct {
		Object
		x [64]value.Value
	}
)

// alloc is a new zero Object with room for n slots.
func alloc(n int32) *Object {
	switch extra := n - int32(len(Object{}.inline)); {
	case extra <= 0:
		return &Object{}
	case extra <= 4:
		p := &obj4{}
		p.slots, p.co = p.x[:0:len(p.x)], uint8(len(p.x))
		return &p.Object
	case extra <= 8:
		p := &obj8{}
		p.slots, p.co = p.x[:0:len(p.x)], uint8(len(p.x))
		return &p.Object
	case extra <= 16:
		p := &obj16{}
		p.slots, p.co = p.x[:0:len(p.x)], uint8(len(p.x))
		return &p.Object
	case extra <= 32:
		p := &obj32{}
		p.slots, p.co = p.x[:0:len(p.x)], uint8(len(p.x))
		return &p.Object
	case extra <= 64:
		p := &obj64{}
		p.slots, p.co = p.x[:0:len(p.x)], uint8(len(p.x))
		return &p.Object
	default:
		return &Object{} // (too big to be sure of)
	}
}

// Init makes *o an empty ordinary object with prototype proto, for an
// Object embedded in another type (as the first field, so the runtime
// can get from one to the other).
func (o *Object) Init(r *Realm, proto *Object) {
	*o = Object{Header: value.Header{Kind: value.KindObject}, shape: r.rootFor(proto)}
}

// SetCallable marks o as the runtime's function object.
func (o *Object) SetCallable() { o.flags |= callable }

// IsCallable reports whether SetCallable marked o.
func (o *Object) IsCallable() bool { return o.flags&callable != 0 }

// SetClass gives o class hooks (nil: none).
func (o *Object) SetClass(c *Class) {
	o.extra().class = c
	if c != nil {
		o.flags |= classed
	} else {
		o.flags &^= classed
	}
}

// NewWithClass makes an object whose class hooks make it exotic.
func NewWithClass(r *Realm, proto *Object, c *Class) *Object {
	o := New(r, proto)
	o.SetClass(c)
	return o
}

// Value is o as a value.
func (o *Object) Value() value.Value { return value.FromHeap(unsafe.Pointer(o)) }

// Of is v's object, or nil when v isn't one.
func Of(v value.Value) *Object {
	if v.HeapKind() == value.KindObject {
		return (*Object)(v.Pointer())
	}
	return nil
}

// Realm is o's realm.
func (o *Object) Realm() *Realm { return o.shape.realm }

// Shape is o's current shape.
func (o *Object) Shape() *Shape { return o.shape }

// Classed says whether o has a class (Class isn't nil).
func (o *Object) Classed() bool { return o.flags&classed != 0 }

// Class is o's class (nil: ordinary).
func (o *Object) Class() *Class {
	if o.flags&classed == 0 {
		return nil
	}
	return o.ext.class
}

// Proto is o's prototype.
func (o *Object) Proto() *Object { return o.shape.proto }

// Host is the engine's value set with SetHost.
func (o *Object) Host() any {
	if o.ext == nil {
		return nil
	}
	return o.ext.host
}

// SetHost attaches the engine's value to o.
func (o *Object) SetHost(v any) { o.extra().host = v }

// Embedded is the embedder's value set with Embed.
func (o *Object) Embedded() any {
	if o.ext == nil {
		return nil
	}
	return o.ext.embed
}

// Embed attaches an embedder's value to o (a DOM node to its wrapper):
// the engine never looks at it.
func (o *Object) Embed(v any) { o.extra().embed = v }

// Extensible reports whether properties can be added to o.
func (o *Object) Extensible() bool { return !o.shape.nonExt }

func (o *Object) slot(i int32) value.Value {
	if i < int32(len(o.inline)) {
		return o.inline[i]
	}
	if j := i - int32(len(o.inline)); j < int32(o.co) {
		return *o.after(j) // (not through slots: its header's elsewhere)
	}
	return o.slots[i-int32(len(o.inline))]
}

// after is the slot past the inline ones, j, in o's own allocation
// (j < o.co).
func (o *Object) after(j int32) *value.Value {
	return (*value.Value)(unsafe.Add(unsafe.Pointer(o), unsafe.Sizeof(Object{})+uintptr(j)*unsafe.Sizeof(value.Value{})))
}

func init() {
	if unsafe.Offsetof(obj4{}.x) != unsafe.Sizeof(Object{}) || unsafe.Offsetof(obj64{}.x) != unsafe.Sizeof(Object{}) {
		panic("object: slots not right after the object")
	}
}

func (o *Object) setSlot(i int32, v value.Value) {
	if i < int32(len(o.inline)) {
		o.inline[i] = v
		return
	}
	if j := i - int32(len(o.inline)); j < int32(o.co) {
		*o.after(j) = v
		return
	}
	o.slots[i-int32(len(o.inline))] = v
}

// putSlot stores into slot i, growing the slots if it is the next one.
func (o *Object) putSlot(i int32, v value.Value) {
	if i < int32(len(o.inline)) {
		o.inline[i] = v
		return
	}
	j := int(i) - len(o.inline)
	if j == len(o.slots) {
		if j == cap(o.slots) {
			o.co = 0 // (moving: the room after it isn't its slots now)
		}
		o.slots = append(o.slots, v)
		if r := o.shape.rootShape(); r != nil && i >= r.want {
			r.want = i + 1 // (the next of its kind is made with room)
		}
		return
	}
	o.slots[j] = v
}

// changed notes a structural change to o, which matters to caches when
// o is a prototype.
func (o *Object) changed() {
	if o.flags&isProto != 0 {
		o.shape.realm.epoch++
	}
}

func (o *Object) isIndex(key atom.Atom) (uint32, bool) {
	if i, ok := key.TaggedIndex(); ok {
		return i, true
	}
	return o.shape.realm.Atoms.ArrayIndex(key)
}

// GetOwnProperty is o's own property key.
func (o *Object) GetOwnProperty(key atom.Atom) (Property, bool) {
	if o.flags&classed != 0 && o.ext.class.GetOwnProperty != nil {
		return o.ext.class.GetOwnProperty(o, key)
	}
	return o.OrdinaryGetOwnProperty(key)
}

// OrdinaryGetOwnProperty is GetOwnProperty without class hooks.
func (o *Object) OrdinaryGetOwnProperty(key atom.Atom) (Property, bool) {
	if o.shape.array && key == o.shape.realm.Length {
		return o.lengthProperty(), true
	}
	if i, ok := o.isIndex(key); ok {
		v, f, ok := o.elems.get(i)
		if !ok {
			return Property{}, false
		}
		return toProperty(v, f), true
	}
	p, ok := o.shape.lookup(key)
	if !ok {
		return Property{}, false
	}
	return toProperty(o.slot(p.slot), p.flags), true
}

func toProperty(v value.Value, f Flags) Property {
	if f&IsAccessor != 0 {
		a := AccessorOf(v)
		return Property{Getter: a.Get, Setter: a.Set, Flags: f}
	}
	return Property{Value: v, Flags: f}
}

// getOwn is o's own property key's value, or its *Accessor's value.
// (A Proxy answers with a proxy marker, an accessor, for every key.)
func (o *Object) getOwn(key atom.Atom) (value.Value, bool) {
	if o.flags&classed != 0 && o.ext.class.GetOwnProperty != nil {
		if o.flags&proxied != 0 {
			return value.FromHeap(unsafe.Pointer(proxyMarker(o, key))), true
		}
		c := o.ext.class // (which a lazy object loses)
		p, ok := c.GetOwnProperty(o, key)
		if !ok {
			return value.Undefined, c.OwnsKey != nil && c.OwnsKey(o, key)
		}
		if p.IsAccessor() {
			return newAccessor(p.Getter, p.Setter), true
		}
		return p.Value, true
	}
	if o.shape.array && key == o.shape.realm.Length {
		return value.Number(float64(o.elems.length)), true
	}
	if i, ok := o.isIndex(key); ok {
		v, _, ok := o.elems.get(i)
		return v, ok
	}
	p, ok := o.shape.lookup(key)
	if !ok {
		return value.Undefined, false
	}
	return o.slot(p.slot), true
}

// Get looks key up on o and its prototype chain. The value found is an
// accessor's *Accessor (see AccessorOf) when the property is an
// accessor, for the caller to call its getter.
func (o *Object) Get(key atom.Atom) (value.Value, bool) {
	for p := o; p != nil; p = p.shape.proto {
		if v, ok := p.getOwn(key); ok {
			return v, true
		}
	}
	return value.Undefined, false
}

// SetResult is the outcome of Set.
type SetResult uint8

const (
	SetDone       SetResult = iota // stored
	SetFailed                      // read-only, or not extensible
	SetCallSetter                  // an accessor: the caller calls its setter
)

// Set is o.key = v by the ordinary [[Set]], with o as the receiver.
// When an accessor is found it returns SetCallSetter and the accessor.
func (o *Object) Set(key atom.Atom, v value.Value) (SetResult, *Accessor) {
	if o.shape.array && key == o.shape.realm.Length && o.flags&classed == 0 {
		if !o.setLengthValue(v) {
			return SetFailed, nil
		}
		return SetDone, nil
	}
	if i, ok := o.isIndex(key); ok {
		return o.setIndexKey(i, v)
	}
	if o.flags&classed == 0 && o.shape.dict == nil {
		if p, ok := o.shape.lookup(key); ok {
			return o.setFound(p, v)
		}
	}
	return o.setSlow(key, v)
}

func (o *Object) setFound(p prop, v value.Value) (SetResult, *Accessor) {
	switch {
	case p.flags&IsAccessor != 0:
		return SetCallSetter, AccessorOf(o.slot(p.slot))
	case p.flags&Writable == 0:
		return SetFailed, nil
	}
	o.setSlot(p.slot, v)
	return SetDone, nil
}

// setSlow finds where key is (own, inherited or nowhere) and sets it.
func (o *Object) setSlow(key atom.Atom, v value.Value) (SetResult, *Accessor) {
	for h := o; h != nil; h = h.shape.proto {
		if h.flags&proxied != 0 || h.flags&classed != 0 && h.ext.class.OwnsKey != nil && h.ext.class.OwnsKey(h, key) {
			return SetCallSetter, proxyMarker(h, key)
		}
		p, ok := h.GetOwnProperty(key)
		if !ok {
			continue
		}
		if p.IsAccessor() {
			return SetCallSetter, &Accessor{Header: value.Header{Kind: value.KindAccessor}, Get: p.Getter, Set: p.Setter}
		}
		if p.Flags&Writable == 0 {
			return SetFailed, nil
		}
		if h == o {
			p.Value = v
			if !o.DefineOwnProperty(key, p) {
				return SetFailed, nil
			}
			return SetDone, nil
		}
		break
	}
	if !o.DefineOwnProperty(key, Property{Value: v, Flags: Default}) {
		return SetFailed, nil
	}
	return SetDone, nil
}

func (o *Object) setIndexKey(i uint32, v value.Value) (SetResult, *Accessor) {
	if o.flags&classed == 0 {
		if _, f, ok := o.elems.get(i); ok {
			if f&IsAccessor != 0 {
				v, _, _ := o.elems.get(i)
				return SetCallSetter, AccessorOf(v)
			}
			if f&Writable == 0 {
				return SetFailed, nil
			}
			o.elems.set(i, v)
			return SetDone, nil
		}
	}
	return o.setSlow(o.shape.realm.Atoms.IndexAtom(i), v)
}

// DefineOwnProperty makes or replaces o's own property key with p's
// value and attributes, as a whole. It does not check the descriptor
// against the property it replaces (that is the runtime's
// ValidateAndApplyPropertyDescriptor); it fails only when adding to a
// non-extensible object, or for a class hook's reasons.
func (o *Object) DefineOwnProperty(key atom.Atom, p Property) bool {
	if o.flags&classed != 0 && o.ext.class.DefineOwnProperty != nil {
		return o.ext.class.DefineOwnProperty(o, key, p)
	}
	return o.OrdinaryDefineOwnProperty(key, p)
}

// OrdinaryDefineOwnProperty is DefineOwnProperty without class hooks.
func (o *Object) OrdinaryDefineOwnProperty(key atom.Atom, p Property) bool {
	v := p.Value
	if p.IsAccessor() {
		v = newAccessor(p.Getter, p.Setter)
		p.Flags &^= Writable
	}
	if o.shape.array && key == o.shape.realm.Length {
		return o.defineLength(p)
	}
	if i, ok := o.isIndex(key); ok {
		return o.defineIndex(i, v, p.Flags)
	}
	s := o.shape
	old, exists := s.lookup(key)
	switch {
	case exists && old.flags == p.Flags:
		o.setSlot(old.slot, v)
		return true
	case exists && s.dict != nil:
		s.dict.props[s.dict.index[key]].flags = p.Flags
		s.dict.ver++
		o.setSlot(old.slot, v)
	case exists:
		o.shape = s.rebuild(s.proto, func(q prop) prop {
			if q.key == key {
				q.flags = p.Flags
			}
			return q
		})
		o.setSlot(old.slot, v)
	case s.nonExt:
		return false
	case s.dict != nil:
		o.putSlot(s.dict.add(s, key, p.Flags), v)
	case s.n >= maxFastProps:
		o.shape = s.toDict()
		o.putSlot(o.shape.dict.add(o.shape, key, p.Flags), v)
	default:
		o.shape = s.child(key, p.Flags)
		o.putSlot(o.shape.n-1, v)
	}
	o.changed()
	return true
}

// Delete removes o's own property key, failing when it isn't
// configurable.
func (o *Object) Delete(key atom.Atom) bool {
	if o.flags&classed != 0 && o.ext.class.Delete != nil {
		return o.ext.class.Delete(o, key)
	}
	return o.OrdinaryDelete(key)
}

// OrdinaryDelete is Delete without class hooks.
func (o *Object) OrdinaryDelete(key atom.Atom) bool {
	if o.shape.array && key == o.shape.realm.Length {
		return false
	}
	if i, ok := o.isIndex(key); ok {
		return o.elems.delete(i)
	}
	s := o.shape
	p, ok := s.lookup(key)
	if !ok {
		return true
	}
	if p.flags&Configurable == 0 {
		return false
	}
	switch {
	case s.dict != nil:
		o.setSlot(s.dict.remove(key), value.Undefined)
	case s.key == key: // the last added: back to the shape before it
		o.shape = s.parent
		o.setSlot(p.slot, value.Undefined)
		if p.slot >= int32(len(o.inline)) {
			o.slots = o.slots[:len(o.slots)-1]
		}
	default:
		o.shape = s.toDict()
		o.setSlot(o.shape.dict.remove(key), value.Undefined)
	}
	o.changed()
	return true
}

// SetProto sets o's prototype, failing when o isn't extensible (and p
// is a change) or p would make a cycle.
func (o *Object) SetProto(p *Object) bool {
	s := o.shape
	if s.proto == p {
		return true
	}
	if s.nonExt {
		return false
	}
	for q := p; q != nil && q.flags&proxied == 0; q = q.shape.proto {
		if q == o {
			return false
		}
	}
	if s.dict != nil {
		s.proto = p
		s.dict.ver++
		o.shape.realm.rootFor(p) // (marks p as a prototype)
	} else {
		o.shape = s.rebuild(p, nil)
	}
	o.changed()
	return true
}

// PreventExtensions makes o non-extensible.
func (o *Object) PreventExtensions() {
	if c := o.Class(); c != nil && c.Fill != nil {
		c.Fill(o)
	}
	if o.shape.nonExt {
		return
	}
	if o.shape.dict != nil {
		o.shape.nonExt = true
	} else {
		o.shape = o.shape.nonExtensible()
	}
	o.changed()
}

// OwnKeys is o's own keys in the spec's order: array indexes ascending,
// then strings and then symbols, each in the order they were added.
func (o *Object) OwnKeys() []atom.Atom {
	if o.flags&classed != 0 && o.ext.class.OwnKeys != nil {
		return o.ext.class.OwnKeys(o)
	}
	return o.OrdinaryOwnKeys()
}

// OrdinaryOwnKeys is OwnKeys without class hooks.
func (o *Object) OrdinaryOwnKeys() []atom.Atom {
	t := o.shape.realm.Atoms
	var keys []atom.Atom
	for _, i := range o.elems.indexes() {
		keys = append(keys, t.IndexAtom(i))
	}
	if o.shape.array {
		keys = append(keys, o.shape.realm.Length)
	}
	var ps []prop
	if d := o.shape.dict; d != nil {
		ps = d.props
	} else {
		ps = o.shape.props()
	}
	var syms []atom.Atom
	for _, p := range ps {
		switch {
		case p.key == 0:
		case t.IsSymbol(p.key):
			if !t.Symbol(p.key).Private {
				syms = append(syms, p.key)
			}
		default:
			keys = append(keys, p.key)
		}
	}
	return append(keys, syms...)
}

// sortedIndexes sorts a dictionary's indexes.
func sortedIndexes(m map[uint32]elemProp) []uint32 {
	is := make([]uint32, 0, len(m))
	for i := range m {
		is = append(is, i)
	}
	slices.Sort(is)
	return is
}
