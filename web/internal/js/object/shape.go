// Package object is the new engine's objects: shapes, dictionary mode,
// indexed elements with kinds, class hooks for exotic objects, and
// inline caches.
//
// An object's prototype is held by its shape: each prototype has a root
// shape for the objects that inherit from it, and adding a property
// moves an object along a shared transition tree from that root. So one
// pointer compare of shapes checks both an object's own layout and its
// prototype, and an inline cache needs nothing more for own properties.
// Caches of properties found on a prototype also check the realm's
// epoch, which every structural change to a prototype object bumps.
//
// An object whose properties are deleted (other than the last added),
// or that gets too many, moves to a dictionary shape of its own, which
// caches never hold.
//
// Nothing here is safe for concurrent use: a realm and its objects
// belong to one goroutine at a time.
package object

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
)

// Flags are a property's attributes.
type Flags uint8

const (
	Writable Flags = 1 << iota
	Enumerable
	Configurable
	IsAccessor // the slot holds an *Accessor; Writable is meaningless

	// Default is a property made by assignment.
	Default = Writable | Enumerable | Configurable
)

// maxFastProps is the most properties a shared shape holds; an object
// given more moves to a dictionary shape.
const maxFastProps = 128

// Realm is the context a runtime's objects share: its atom table, the
// root shape of objects with no prototype, and the prototype epoch.
type Realm struct {
	Atoms  *atom.Table
	Length atom.Atom // "length", which arrays answer themselves
	// Owner is the embedding's own record of the runtime the realm is
	// (web/internal/js's Runtime).
	Owner any

	epoch uint32
	// indexedProtos is set once some prototype has elements or is a
	// Proxy: adding an element then has to look along the chain.
	indexedProtos bool
	nullRoot      *Shape
	nullArrayRoot *Shape
}

// NewRealm makes a realm whose keys are interned in t.
func NewRealm(t *atom.Table) *Realm {
	r := &Realm{Atoms: t, Length: t.InternString("length")}
	r.nullRoot = &Shape{realm: r}
	r.nullArrayRoot = &Shape{realm: r, array: true}
	return r
}

// Epoch is the prototype epoch: it changes whenever an object used as a
// prototype changes its properties' layout or its own prototype.
func (r *Realm) Epoch() uint32 { return r.epoch }

// Shape is the layout of an object's named properties and its
// prototype.
type Shape struct {
	realm  *Realm
	proto  *Object
	parent *Shape
	key    atom.Atom // the property this shape added (0 for a root or the non-extensible marker)
	flags  Flags     // its flags
	n      int32     // the properties (slots) in the shape
	nonExt bool      // objects of this shape are not extensible
	array  bool      // objects of this shape are arrays

	// The shapes after adding a property: only is the first (most have no
	// other), trans the rest.
	only  *Shape
	trans map[transKey]*Shape
	table *propTable // the properties, had when first looked up
	dict  *dict      // non-nil: a dictionary shape, one object's own
	forIn *forInKeys // a for-in's keys for objects of this shape (ForInKeys)
	plain *plainKeys // (PlainKeys)
	// lacks is a key objects of this shape, and their prototypes, didn't
	// have when the realm's epoch was lacksAt (Lacks).
	lacks   atom.Atom
	lacksAt uint32
	// root is the root shape this one grew from (nil: it's a root, or
	// a dictionary's); a root's want is the most slots its objects have
	// grown to, which new ones are made with room for (in the same
	// allocation: see alloc).
	root *Shape
	want int32
}

// rootShape is the root s grew from (nil: a dictionary's).
func (s *Shape) rootShape() *Shape {
	if s.root != nil {
		return s.root
	}
	if s.dict != nil {
		return nil
	}
	return s
}

type transKey struct {
	key   atom.Atom
	flags Flags
}

type prop struct {
	key   atom.Atom // 0: deleted (in a dictionary)
	flags Flags
	slot  int32
}

// propTable is the properties of a shape and of those it grew from, and
// into, down one path: each shape's are its first n, in the order they
// were added. It's only ever added to.
type propTable struct {
	props []prop
	index map[atom.Atom]int32 // made past a few properties
}

// dict is a dictionary shape's properties, in insertion order.
type dict struct {
	props []prop
	index map[atom.Atom]int32 // key → position in props
	free  []int32             // slots freed by deletes
	dead  int                 // deleted entries in props
	// ver counts changes to which keys it has, where, and its
	// prototype: what a cache of the dictionary's object checks.
	ver uint32
}

// Proto is the prototype of objects of this shape.
func (s *Shape) Proto() *Object { return s.proto }

// IsDictionary reports whether s is a dictionary shape.
func (s *Shape) IsDictionary() bool { return s.dict != nil }

// Count is the number of named properties in s.
func (s *Shape) Count() int {
	if s.dict != nil {
		return len(s.dict.props) - s.dict.dead
	}
	return len(s.props())
}

// rootFor is the root shape of objects whose prototype is p.
func (r *Realm) rootFor(p *Object) *Shape {
	if p == nil {
		return r.nullRoot
	}
	if p.ext != nil && p.ext.childRoot != nil {
		return p.ext.childRoot
	}
	p.extra().childRoot = &Shape{realm: r, proto: p}
	r.markProto(p)
	return p.ext.childRoot
}

// arrayRootFor is the root shape of arrays whose prototype is p (arrays
// never share a shape with other objects: a cache of an array's length
// is good only for arrays).
func (r *Realm) arrayRootFor(p *Object) *Shape {
	if p == nil {
		return r.nullArrayRoot
	}
	if p.ext != nil && p.ext.childArrayRoot != nil {
		return p.ext.childArrayRoot
	}
	p.extra().childArrayRoot = &Shape{realm: r, proto: p, array: true}
	r.markProto(p)
	return p.ext.childArrayRoot
}

// markProto marks p as a prototype.
func (r *Realm) markProto(p *Object) {
	p.flags |= isProto
	if p.flags&proxied != 0 || p.flags&classed != 0 && p.ext.class.OwnsKey != nil || p.elems != nil && p.elems.Len() > 0 {
		r.indexedProtos = true
	}
}

func (r *Realm) rootOf(p *Object, array bool) *Shape {
	if array {
		return r.arrayRootFor(p)
	}
	return r.rootFor(p)
}

// child is the shape after adding key with flags.
func (s *Shape) child(key atom.Atom, f Flags) *Shape {
	if c := s.after(key, f); c != nil {
		return c
	}
	return s.grown(&Shape{realm: s.realm, proto: s.proto, parent: s, key: key, flags: f, n: s.n + 1, nonExt: s.nonExt, array: s.array, root: s.rootShape()})
}

// after is the shape after adding key with flags (key 0: made not
// extensible), nil if none's been made.
func (s *Shape) after(key atom.Atom, f Flags) *Shape {
	if c := s.only; c == nil || c.key == key && c.flags == f {
		return c
	}
	return s.trans[transKey{key, f}]
}

// grown keeps c, a new shape after s, for next time.
func (s *Shape) grown(c *Shape) *Shape {
	if s.only == nil {
		s.only = c
		return c
	}
	if s.trans == nil {
		s.trans = map[transKey]*Shape{}
	}
	s.trans[transKey{c.key, c.flags}] = c
	return c
}

// nonExtensible is the shape after preventExtensions.
func (s *Shape) nonExtensible() *Shape {
	if s.nonExt {
		return s
	}
	if c := s.after(0, 0); c != nil {
		return c
	}
	return s.grown(&Shape{realm: s.realm, proto: s.proto, parent: s, n: s.n, nonExt: true, array: s.array, root: s.rootShape()})
}

// props is a shared shape's properties in the order they were added.
func (s *Shape) props() []prop {
	if s.table == nil {
		s.makeTable()
	}
	return s.table.props[:s.n:s.n]
}

// makeTable gives s its table: that of the nearest shape it grew from
// that has one, with what's been added since, unless that's grown another
// way already (then a copy of it).
func (s *Shape) makeTable() {
	x := s.parent
	for x != nil && x.table == nil {
		x = x.parent
	}
	var t *propTable
	from := int32(0)
	if x != nil {
		t, from = x.table, x.n
	}
	if t == nil || int(from) != len(t.props) {
		var had []prop
		if t != nil {
			had = t.props[:from]
		}
		t = &propTable{props: append(make([]prop, 0, s.n), had...)}
	}
	t.props = append(t.props, make([]prop, s.n-from)...)
	for y := s; y != x; y = y.parent {
		if y.key != 0 {
			t.props[y.n-1] = prop{key: y.key, flags: y.flags, slot: y.n - 1}
		}
	}
	if len(t.props) > 8 {
		add := from
		if t.index == nil {
			t.index, add = make(map[atom.Atom]int32, len(t.props)), 0
		}
		for i, p := range t.props[add:] {
			t.index[p.key] = add + int32(i)
		}
	}
	s.table = t
}

// lookup finds key's property in s.
func (s *Shape) lookup(key atom.Atom) (prop, bool) {
	if d := s.dict; d != nil {
		if i, ok := d.index[key]; ok {
			return d.props[i], true
		}
		return prop{}, false
	}
	if s.n == 0 {
		return prop{}, false
	}
	if s.key == key { // (the last added: a common case)
		return prop{key: key, flags: s.flags, slot: s.n - 1}, true
	}
	ps := s.props()
	if s.table.index != nil {
		if i, ok := s.table.index[key]; ok && i < s.n {
			return ps[i], true
		}
		return prop{}, false
	}
	for _, p := range ps {
		if p.key == key {
			return p, true
		}
	}
	return prop{}, false
}

// rebuild is the shared shape with s's properties (as changed by edit)
// on proto's root; slots stay where they are.
func (s *Shape) rebuild(proto *Object, edit func(p prop) prop) *Shape {
	n := s.realm.rootOf(proto, s.array)
	for _, p := range s.props() {
		if edit != nil {
			p = edit(p)
		}
		n = n.child(p.key, p.flags)
	}
	if s.nonExt {
		n = n.nonExtensible()
	}
	return n
}

// toDict is a new dictionary shape holding s's properties.
func (s *Shape) toDict() *Shape {
	ps := s.props()
	d := &dict{props: make([]prop, len(ps), len(ps)+4), index: make(map[atom.Atom]int32, len(ps)+4)}
	copy(d.props, ps)
	for i, p := range ps {
		d.index[p.key] = int32(i)
	}
	return &Shape{realm: s.realm, proto: s.proto, n: s.n, nonExt: s.nonExt, array: s.array, dict: d}
}

// add puts a property in a dictionary shape, returning its slot.
func (d *dict) add(s *Shape, key atom.Atom, f Flags) int32 {
	d.ver++
	var slot int32
	if n := len(d.free); n > 0 {
		slot = d.free[n-1]
		d.free = d.free[:n-1]
	} else {
		slot = s.n
		s.n++
	}
	d.index[key] = int32(len(d.props))
	d.props = append(d.props, prop{key: key, flags: f, slot: slot})
	return slot
}

// remove takes key out of a dictionary shape, returning its freed slot.
func (d *dict) remove(key atom.Atom) int32 {
	d.ver++
	i := d.index[key]
	slot := d.props[i].slot
	delete(d.index, key)
	d.props[i] = prop{}
	d.dead++
	d.free = append(d.free, slot)
	if d.dead > 16 && d.dead > len(d.props)/2 {
		d.compact()
	}
	return slot
}

func (d *dict) compact() {
	ps := d.props[:0]
	for _, p := range d.props {
		if p.key != 0 {
			d.index[p.key] = int32(len(ps))
			ps = append(ps, p)
		}
	}
	clear(d.props[len(ps):])
	d.props = ps
	d.dead = 0
}

// forInKeys are the keys a for-in over an object of a shape visits,
// while its realm's epoch is what it was (no prototype changed).
type forInKeys struct {
	keys  []atom.Atom
	epoch uint32
}

// forInPlain says whether a for-in over o can use (or make) its shape's
// cache of keys: o and its prototypes are ordinary objects (no class
// hooks, no proxies), without elements (they don't change shapes), o
// not a dictionary.
func forInPlain(o *Object) bool {
	if o.shape.dict != nil {
		return false
	}
	for h := o; h != nil; h = h.shape.proto {
		if h.flags&(classed|proxied) != 0 || h.elems.Len() != 0 {
			return false
		}
	}
	return true
}

// ForInKeys are the keys a for-in over o visits, from its shape's cache
// (false: none, or not current).
func (o *Object) ForInKeys() ([]atom.Atom, bool) {
	c := o.shape.forIn
	if c == nil || c.epoch != o.shape.realm.epoch || !forInPlain(o) {
		return nil, false
	}
	return c.keys, true
}

// SetForInKeys caches the keys a for-in over o visits (found when the
// realm's epoch was epoch) for objects of its shape, if it can.
func (o *Object) SetForInKeys(keys []atom.Atom, epoch uint32) {
	if epoch == o.shape.realm.epoch && forInPlain(o) {
		o.shape.forIn = &forInKeys{keys: keys, epoch: epoch}
	}
}

// ForInUnchanged says whether o's own keys, and its prototypes', are
// still those of shape s at epoch (a for-in's keys need no rechecking).
func (o *Object) ForInUnchanged(s *Shape, epoch uint32) bool {
	return o.shape == s && s.dict == nil && s.realm.epoch == epoch
}
