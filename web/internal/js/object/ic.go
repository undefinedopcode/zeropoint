package object

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// IC is an inline cache for one property access site: up to four
// shapes, each with where the property is. A site uses its cache for
// gets or for sets, not both. The zero IC is empty.
//
// A hit is a shape compare and a load or store: own properties need no
// more, since a shape fixes both an object's layout and its prototype.
// Hits on a prototype's property, on its absence from the whole chain,
// and cached additions (whose check that no prototype has a setter or a
// read-only property of that name depends on the chain), also check the
// realm's epoch. A dictionary shape is one object's, and changes in
// place: its entries also check its version. (Globals are a dictionary's,
// and three.js's x !== undefined reads a global every time.)
type IC struct {
	e    [4]icEntry
	n    uint8
	next uint8 // the entry to replace when full
	// own and ownSlot repeat the latest entry for a get of an own
	// property (own nil: none), for Get's inlined check.
	own     *Shape
	ownSlot int32
}

type icEntry struct {
	shape  *Shape
	holder *Object // the prototype the property is on (nil: own)
	slot   int32
	epoch  uint32
	added  *Shape // for a set that adds the property: the shape after
	data   bool   // a get's own data property: OwnHit's
	absent bool   // a get of a property on neither o nor its prototypes
	dict   bool   // shape is a dictionary's, at version dver
	dver   uint32
}

// Get is o.key, through the cache: the value, or an accessor's
// *Accessor (see AccessorOf) for the caller to call.
// OwnHit is o's property from the cache's latest own data property
// entry, if o's shape is that entry's: an inlinable first check before
// Get (a hit is never an accessor).
func (c *IC) OwnHit(o *Object) (value.Value, bool) {
	if c.own == o.shape { // (never nil)
		return o.slot(c.ownSlot), true
	}
	return value.Undefined, false
}

func (c *IC) Get(o *Object, key atom.Atom) (value.Value, bool) {
	s := o.shape
	for i := uint8(0); i < c.n; i++ {
		e := &c.e[i]
		if e.shape != s || e.dict && e.dver != s.dict.ver {
			continue
		}
		if e.absent {
			if e.epoch == s.realm.epoch {
				return value.Undefined, false
			}
			continue
		}
		if e.holder == nil {
			if e.slot < 0 { // an array's length
				return value.Number(float64(o.elems.length)), true
			}
			return o.slot(e.slot), true
		}
		if e.epoch == s.realm.epoch {
			return e.holder.slot(e.slot), true
		}
	}
	return c.getMiss(o, key)
}

func (c *IC) getMiss(o *Object, key atom.Atom) (value.Value, bool) {
	if o.shape.array && key == o.shape.realm.Length && o.flags&classed == 0 {
		c.put(icEntry{shape: o.shape, slot: -1})
		return value.Number(float64(o.elems.length)), true
	}
	if o.flags&classed != 0 && !o.ext.class.Last || o.shape.array && key == o.shape.realm.Length {
		return o.Get(key)
	}
	if _, idx := o.isIndex(key); idx {
		return o.Get(key)
	}
	var dver uint32
	isDict := o.shape.dict != nil
	if isDict {
		dver = o.shape.dict.ver
	}
	for h := o; h != nil; h = h.shape.proto {
		if h != o && h.flags&classed != 0 || h.shape.array && key == h.shape.realm.Length {
			return o.Get(key) // (an inherited array length isn't in a shape)
		}
		if _, ok := h.isIndex(key); ok {
			return o.Get(key)
		}
		p, ok := h.shape.lookup(key)
		if !ok {
			continue
		}
		e := icEntry{shape: o.shape, slot: p.slot, epoch: o.shape.realm.epoch, dict: isDict, dver: dver}
		if h != o {
			e.holder = h
		} else {
			e.data = p.flags&IsAccessor == 0 && !isDict // (OwnHit doesn't check versions)
		}
		c.put(e)
		return h.slot(p.slot), true
	}
	if o.flags&classed != 0 {
		return o.Get(key)
	}
	c.put(icEntry{shape: o.shape, absent: true, epoch: o.shape.realm.epoch, dict: isDict, dver: dver})
	return value.Undefined, false
}

// Set is o.key = v, through the cache (see Object.Set).
func (c *IC) Set(o *Object, key atom.Atom, v value.Value) (SetResult, *Accessor) {
	s := o.shape
	for i := uint8(0); i < c.n; i++ {
		e := &c.e[i]
		if e.shape != s || e.dict && e.dver != s.dict.ver {
			continue
		}
		if e.added == nil {
			o.setSlot(e.slot, v)
			return SetDone, nil
		}
		if e.epoch == s.realm.epoch {
			o.shape = e.added
			o.putSlot(e.slot, v)
			o.changed()
			return SetDone, nil
		}
	}
	return c.setMiss(o, key, v)
}

// SetHit is o.key = v if the cache has o's shape for a property o has
// (not one a set would add): false, having done nothing, if not.
func (c *IC) SetHit(o *Object, v value.Value) bool {
	s := o.shape
	for i := uint8(0); i < c.n; i++ {
		e := &c.e[i]
		if e.shape == s && e.added == nil && (!e.dict || e.dver == s.dict.ver) {
			o.setSlot(e.slot, v)
			return true
		}
	}
	return false
}

func (c *IC) setMiss(o *Object, key atom.Atom, v value.Value) (SetResult, *Accessor) {
	if d := o.shape.dict; d != nil && o.flags&classed == 0 && !(o.shape.array && key == o.shape.realm.Length) {
		// A dictionary's own data property (the global object's vars):
		// cached against its version.
		if _, idx := o.isIndex(key); !idx {
			if p, ok := o.shape.lookup(key); ok {
				ver := d.ver
				r, a := o.setFound(p, v)
				if r == SetDone && p.flags&IsAccessor == 0 && o.shape.dict == d && d.ver == ver {
					c.put(icEntry{shape: o.shape, slot: p.slot, dict: true, dver: ver})
				}
				return r, a
			}
		}
	}
	if !cacheable(o, key) {
		return o.Set(key, v)
	}
	before := o.shape
	if p, ok := before.lookup(key); ok {
		r, a := o.setFound(p, v)
		if r == SetDone {
			c.put(icEntry{shape: before, slot: p.slot})
		}
		return r, a
	}
	// Adding: cacheable only when no prototype has the key or a hook.
	for h := before.proto; h != nil; h = h.shape.proto {
		if h.flags&classed != 0 || h.shape.array && key == h.shape.realm.Length {
			return o.Set(key, v)
		}
		if _, ok := h.shape.lookup(key); ok {
			return o.Set(key, v)
		}
	}
	epoch := before.realm.epoch
	r, a := o.Set(key, v)
	if r == SetDone && o.shape.dict == nil && o.shape.parent == before && o.shape.key == key {
		if o.flags&isProto != 0 {
			epoch = before.realm.epoch // (adding to a prototype bumped it)
		}
		c.put(icEntry{shape: before, slot: o.shape.n - 1, epoch: epoch, added: o.shape})
	}
	return r, a
}

func cacheable(o *Object, key atom.Atom) bool {
	if o.flags&classed != 0 || o.shape.dict != nil || o.shape.array && key == o.shape.realm.Length {
		return false
	}
	_, idx := o.isIndex(key)
	return !idx
}

func (c *IC) put(e icEntry) {
	if e.data {
		c.own, c.ownSlot = e.shape, e.slot
	} else if c.n == uint8(len(c.e)) && c.e[c.next].shape == c.own {
		c.own = nil // (its entry is being replaced)
	}
	if c.n < uint8(len(c.e)) {
		c.e[c.n] = e
		c.n++
		return
	}
	c.e[c.next] = e
	c.next = (c.next + 1) % uint8(len(c.e))
}
