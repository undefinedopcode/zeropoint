package sobek

import (
	"math"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"
)

// Inline caches (zeropoint): an instruction getting or setting a named
// property (o.name, o.name(), o.name = v) remembers where it found it, for
// objects of the shape it found it in, so that next time it's a pointer
// compare and a slice index.
//
//   - own: the object's own, at a slot.
//   - proto: not the object's own: on its prototype chain, in holder (looked up
//     there each time), or nowhere. The chain's objects are watched: a property
//     added to one or taken away, or its prototype changed, makes a new epoch
//     (the runtime's), and the entry no good.
//   - add: setting it adds it, a step to the shape next: none of the chain has
//     it as anything but a plain writable value (no setter, not read-only).
//
// Programs could be run by more than one runtime (on other goroutines):
// an entry's taken and replaced whole (atomically). Shapes are a
// runtime's own, so another's objects miss.

const (
	icOwn = iota
	icProto
	icAdd
)

// icMaxMisses: a cache that's had to forget a shape this often is given
// up on (objects of too many shapes reach it). It keeps entries for up
// to icWays shapes, the latest first.
const (
	icMaxMisses = 32
	icWays      = 4
)

type propIC struct {
	shape  *shape  // the object's
	proto  *Object // its prototype (proto, add)
	holder *Object // proto: the object with the property; nil: none
	next   *shape  // add: the shape it steps to
	epoch  uint64  // proto, add: the runtime's when made
	idx    int32   // own: the slot
	// proto: the holder's propMap, and its shape and the slot there when
	// the entry was made (hb nil: look it up each time).
	hb     *baseObject
	hshape *shape
	hidx   int32
	kind   uint8
	recv   uint8 // icRecv*: the kind of object
}

// What kind of object an entry is for.
const (
	icRecvPlain = iota
	icRecvArray
	icRecvTemplated // own entries only
	icRecvArguments
	icRecvTyped
	icRecvIndexed // NewIndexed's: named properties only (icName)
)

type propCache struct {
	e      atomic.Pointer[icEntries]
	misses atomic.Int32
}

// icEntries are a cache's entries; replaced, not changed.
type icEntries struct {
	n int
	e [icWays]propIC
}

// store adds e to c's entries, in place of one for the same shape, kind
// of object and (but for an own entry) prototype (or the oldest).
func (c *propCache) store(e *propIC) {
	old := c.e.Load()
	es := &icEntries{n: 1}
	es.e[0] = *e
	if old != nil {
		for i := 0; i < old.n; i++ {
			if o := &old.e[i]; !o.matches(e.shape, e.recv, e.proto) {
				if es.n == icWays {
					c.misses.Add(1) // forgotten
					break
				}
				es.e[es.n] = *o
				es.n++
			}
		}
	}
	c.e.Store(es)
}

// matches says whether e is for objects of shape s, kind recv and (but
// for an own entry) prototype proto: objects of a shape can have
// different prototypes (a class's and its subclasses', given the same
// fields).
func (e *propIC) matches(s *shape, recv uint8, proto *Object) bool {
	return e.shape == s && e.recv == recv && (e.kind == icOwn || e.proto == proto)
}

// find is c's entry for objects of shape s, kind recv and prototype
// proto, or nil.
func (c *propCache) find(s *shape, recv uint8, proto *Object) *propIC {
	es := c.e.Load()
	if es == nil {
		return nil
	}
	for i := 0; i < es.n; i++ {
		if e := &es.e[i]; e.matches(s, recv, proto) {
			return e
		}
	}
	return nil
}

// icCacheable says whether name can be cached: not an index, or a name a
// typed array takes for one (a canonical numeric string), which aren't
// in an array's propMap.
func icCacheable(name unistring.String) bool {
	if len(name) == 0 || strToArrayIdx(name) != math.MaxUint32 {
		return false
	}
	c := name[0]
	return (c < '0' || c > '9') && c != '-' && name != "Infinity" && name != "NaN"
}

// icSelf is o's propMap's object, and o's kind, or nil: for name, its
// own properties not those of the propMap (an array's length).
func icSelf(o objectImpl, name unistring.String) (*baseObject, uint8) {
	switch s := o.(type) {
	case *baseObject:
		return s, icRecvPlain
	case *arrayObject:
		if name == "length" {
			return nil, 0
		}
		return &s.baseObject, icRecvArray
	case *templatedObject:
		return &s.baseObject, icRecvTemplated
	case *templatedFuncObject:
		return &s.baseObject, icRecvTemplated
	case *argumentsObject:
		return &s.baseObject, icRecvArguments
	case *typedArrayObject:
		return &s.baseObject, icRecvTyped
	case *indexedObject:
		return &s.baseObject, icRecvIndexed
	}
	return nil, 0
}

// icChain is o's propMap's object, and its template, if it's a kind whose
// own named properties are only those (for a prototype chain).
func icChain(o objectImpl) (*baseObject, *objectTemplate) {
	switch s := o.(type) {
	case *baseObject:
		return s, nil
	case *templatedObject:
		return &s.baseObject, s.tmpl
	case *templatedFuncObject:
		return &s.baseObject, s.tmpl
	case *templatedArrayObject:
		return &s.baseObject, s.tmpl
	}
	return nil, nil
}

// get is obj's property name by the cache (receiver the getter's this),
// and whether the cache had it. The value's nil if no object of the chain
// has it.
func (c *propCache) get(r *Runtime, obj *Object, name unistring.String, receiver Value) (Value, bool) {
	b, recv := icSelf(obj.self, name)
	if b == nil || b.values.dict != nil {
		return nil, false
	}
	e := c.find(b.values.shape, recv, b.prototype)
	if e == nil {
		return nil, false
	}
	switch e.kind {
	case icOwn:
		switch v := b.values.vals[e.idx].(type) {
		case nil, *mappedProperty:
			return nil, false
		case *valueProperty:
			return v.get(receiver), true
		default:
			return v, true
		}
	case icProto:
		if b.prototype != e.proto || r.protoEpoch != e.epoch {
			return nil, false
		}
		if e.holder == nil {
			return nil, true
		}
		var p Value
		if hb := e.hb; hb != nil && hb.values.shape == e.hshape && hb.values.dict == nil {
			p = hb.values.vals[e.hidx]
		} else {
			p = e.holder.self.getOwnPropStr(name)
		}
		switch v := p.(type) {
		case nil:
			return nil, false
		case *valueProperty:
			return v.get(receiver), true
		default:
			return v, true
		}
	}
	return nil, false
}

// fillGet makes the entry for getting obj's name, if it can.
func (c *propCache) fillGet(r *Runtime, obj *Object, name unistring.String) {
	if c.misses.Load() > icMaxMisses {
		return
	}
	b, recv := icSelf(obj.self, name)
	if b == nil || b.values.dict != nil {
		return
	}
	if s := b.values.shape; s != nil {
		if i := s.find(name); i >= 0 {
			if _, mapped := b.values.vals[i].(*mappedProperty); b.values.vals[i] != nil && !mapped {
				c.store(&propIC{shape: s, idx: int32(i), kind: icOwn, recv: recv})
			}
			return
		}
	}
	if recv == icRecvTemplated {
		return // (its template's, maybe)
	}
	holder := c.chain(b, name, false)
	if holder == nil {
		return
	}
	e := &propIC{shape: b.values.shape, proto: b.prototype, kind: icProto, recv: recv, epoch: r.protoEpoch}
	if holder != b.val {
		e.holder = holder
		if hb, _ := icChain(holder.self); hb != nil && hb.values.dict == nil && hb.values.shape != nil {
			if i := hb.values.shape.find(name); i >= 0 {
				if _, mapped := hb.values.vals[i].(*mappedProperty); hb.values.vals[i] != nil && !mapped {
					e.hb, e.hshape, e.hidx = hb, hb.values.shape, int32(i)
				}
			}
		}
	}
	c.store(e)
}

// chain walks b's prototype chain for name, watching each object: the
// first that has it, b.val if none does, or nil if one of them is a kind
// that can't be cached. For set, one that has it as anything but a plain
// value is nil too.
func (c *propCache) chain(b *baseObject, name unistring.String, set bool) *Object {
	for p := b.prototype; p != nil; {
		pb, tmpl := icChain(p.self)
		if pb == nil {
			return nil
		}
		pb.values.watched = true
		v, has := pb.values.lookup(name)
		if !has && tmpl != nil && tmpl.props[name] != nil {
			if set {
				return nil
			}
			return p
		}
		if v != nil {
			if _, ok := v.(*valueProperty); ok && set {
				return nil
			}
			return p
		}
		p = p.self.proto()
	}
	return b.val
}

// set sets obj's property name to v by the cache, if it has it.
func (c *propCache) set(r *Runtime, obj *Object, name unistring.String, v Value) bool {
	b, ok := obj.self.(*baseObject)
	if !ok || b.values.dict != nil {
		return false
	}
	e := c.find(b.values.shape, icRecvPlain, b.prototype)
	if e == nil {
		return false
	}
	switch e.kind {
	case icOwn:
		switch b.values.vals[e.idx].(type) {
		case nil, *valueProperty:
			return false
		}
		b.values.vals[e.idx] = v
		return true
	case icAdd:
		if !b.extensible || b.values.watched || b.prototype != e.proto || r.protoEpoch != e.epoch {
			return false
		}
		b.values.add(e.next, v)
		names := copyNamesIfNeeded(b.propNames, 1)
		b.propNames = append(names, name)
		return true
	}
	return false
}

// fillSet makes the entry for setting obj's name, if it can (before it's
// set).
func (c *propCache) fillSet(r *Runtime, obj *Object, name unistring.String) {
	if c.misses.Load() > icMaxMisses {
		return
	}
	b, ok := obj.self.(*baseObject)
	if !ok || b.values.dict != nil {
		return
	}
	s := b.values.shape
	if s != nil {
		if i := s.find(name); i >= 0 {
			if _, ok := b.values.vals[i].(*valueProperty); !ok && b.values.vals[i] != nil {
				c.store(&propIC{shape: s, idx: int32(i), kind: icOwn})
			}
			return
		}
	}
	if !b.extensible || b.values.watched {
		return
	}
	if h := c.chain(b, name, true); h == nil {
		return
	}
	from := s
	if from == nil {
		from = r.shapes.empty()
	}
	next := from.step(&r.shapes, name)
	if next == nil {
		return
	}
	c.store(&propIC{shape: s, proto: b.prototype, next: next, kind: icAdd, epoch: r.protoEpoch})
}
