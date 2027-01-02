package object

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Plain objects gone over quickly (JSON, structured clones): objects of
// one shape have the same properties, worked out once.

// plainKeys are a shape's property names, if ok: if it has nothing but
// enumerable data properties with names, no symbols.
type plainKeys struct {
	keys []atom.Atom
	ok   bool
}

// PlainKeys are o's own property names, in order, if it's an object with
// no hooks, no elements, and only enumerable properties with values and
// names; the shape it is, which PlainValue goes by, is nil if it isn't.
// They must not be changed.
func (o *Object) PlainKeys() ([]atom.Atom, *Shape) {
	if o.flags&(classed|proxied) != 0 || o.elems.Len() != 0 {
		return nil, nil
	}
	return o.namesOf()
}

// PlainNames is PlainKeys of an array's own properties past its elements
// and length.
func (o *Object) PlainNames() ([]atom.Atom, *Shape) {
	if o.flags&(classed|proxied) != 0 {
		return nil, nil
	}
	return o.namesOf()
}

func (o *Object) namesOf() ([]atom.Atom, *Shape) {
	s := o.shape
	if s.dict != nil {
		return nil, nil
	}
	if s.plain == nil {
		p := &plainKeys{ok: true}
		for _, x := range s.props() {
			if x.flags&Enumerable == 0 || x.flags&IsAccessor != 0 || s.realm.Atoms.IsSymbol(x.key) {
				p.ok, p.keys = false, nil
				break
			}
			p.keys = append(p.keys, x.key)
		}
		s.plain = p
	}
	if !s.plain.ok {
		return nil, nil
	}
	return s.plain.keys, s
}

// PlainValue is the value of the i'th of the names PlainKeys gave with s;
// false if o has changed since.
func (o *Object) PlainValue(s *Shape, i int) (value.Value, bool) {
	if o.shape != s {
		return value.Undefined, false
	}
	return o.slot(int32(i)), true
}

// PackedElement is o's element i, if its elements are all there and all
// plain values, and it's one of them.
func (o *Object) PackedElement(i uint32) (value.Value, bool) {
	e := o.elems
	if o.flags&(classed|proxied) != 0 || e == nil || e.kind > PackedAny || i >= e.n {
		return value.Undefined, false
	}
	v, _, ok := e.get(i)
	return v, ok
}

// Lacks says that neither o nor its prototypes have key, when that's
// known without running anything; false says nothing.
func (o *Object) Lacks(key atom.Atom) bool {
	s := o.shape
	if s.dict != nil || o.flags&(classed|proxied) != 0 {
		return false
	}
	if s.lacks == key && s.lacksAt == s.realm.epoch {
		return true
	}
	for h := o; h != nil; h = h.shape.proto {
		if h.flags&(classed|proxied) != 0 {
			return false
		}
		if _, ok := h.shape.lookup(key); ok {
			return false
		}
	}
	s.lacks, s.lacksAt = key, s.realm.epoch
	return true
}

// Next is the name of the property objects of shape s were first given
// next (0: none, or a symbol).
func (s *Shape) Next() (atom.Atom, *atom.String) {
	if s.only == nil || s.only.key == 0 {
		return 0, nil
	}
	return s.only.key, s.realm.Atoms.Name(s.only.key)
}

// Grow is the shape of an object of shape s (a shared one, not an
// array's) given key, a plain property: nil if it has it already, if key's
// an array index, or if there are a good many.
func (s *Shape) Grow(key atom.Atom) *Shape {
	if c := s.only; c != nil && c.key == key && c.flags == Default {
		return c
	}
	if s.n >= 64 || s.nonExt || s.array || s.dict != nil {
		return nil
	}
	if _, ok := key.TaggedIndex(); ok {
		return nil
	}
	if _, ok := s.realm.Atoms.ArrayIndex(key); ok {
		return nil
	}
	if _, ok := s.lookup(key); ok {
		return nil
	}
	return s.child(key, Default)
}

// Elements is how many elements o has room for: as many as its length,
// if they're all there.
func (o *Object) Elements() uint32 {
	if o.elems == nil {
		return 0
	}
	return o.elems.Len()
}
