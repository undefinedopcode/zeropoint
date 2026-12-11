package sobek

import (
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"
)

// An indexed object (zeropoint): an ordinary object whose own indexed
// properties 0…n-1 are read-only items that the host makes when they're
// first read, as a DOM NodeList's or HTMLCollection's are. Making a list
// of a thousand nodes then costs nothing for the nodes nobody looks at.
// Its other properties (named ones, symbols) are ordinary.

type indexedObject struct {
	baseObject
	items []Value // made so far (nil: not yet)
	item  func(int) Value
}

// NewIndexed makes an object of prototype proto (class "Object") with n
// read-only, enumerable, configurable indexed properties, item(i) made
// once, when the i'th is first needed.
func (r *Runtime) NewIndexed(proto *Object, n int, item func(i int) Value) *Object {
	v := &Object{runtime: r}
	o := &indexedObject{items: make([]Value, n), item: item}
	o.class = classObject
	o.val = v
	o.extensible = true
	o.prototype = proto
	v.self = o
	o.init()
	return v
}

// IndexedLen is the number of items of an object NewIndexed made, and
// whether it's one.
func IndexedLen(o *Object) (int, bool) {
	if x, ok := o.self.(*indexedObject); ok {
		return len(x.items), true
	}
	return 0, false
}

func (o *indexedObject) at(i int) Value {
	v := o.items[i]
	if v == nil {
		v = o.item(i)
		if v == nil {
			v = _undefined
		}
		o.items[i] = v
	}
	return v
}

func (o *indexedObject) has(i int64) bool { return i >= 0 && i < int64(len(o.items)) }

func (o *indexedObject) prop(i int) Value {
	return &valueProperty{value: o.at(i), enumerable: true, configurable: true}
}

func (o *indexedObject) hasAndGetStr(name unistring.String, receiver Value) (Value, bool) {
	return o.hasAndGetOwnStr(name, o.getOwnPropStr(name), receiver)
}

func (o *indexedObject) getStr(name unistring.String, receiver Value) Value {
	if i := strToGoIdx(name); o.has(int64(i)) {
		return o.at(i)
	}
	return o.baseObject.getStr(name, receiver)
}

func (o *indexedObject) getIdx(idx valueInt, receiver Value) Value {
	if o.has(int64(idx)) {
		return o.at(int(idx))
	}
	return o.baseObject.getStr(idx.string(), receiver)
}

func (o *indexedObject) getOwnPropStr(name unistring.String) Value {
	if i := strToGoIdx(name); o.has(int64(i)) {
		return o.prop(i)
	}
	return o.baseObject.getOwnPropStr(name)
}

func (o *indexedObject) getOwnPropIdx(idx valueInt) Value {
	if o.has(int64(idx)) {
		return o.prop(int(idx))
	}
	return o.baseObject.getOwnPropStr(idx.string())
}

func (o *indexedObject) setOwnStr(name unistring.String, val Value, throw bool) bool {
	if i := strToGoIdx(name); o.has(int64(i)) {
		o.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%d'", i)
		return false
	}
	return o.baseObject.setOwnStr(name, val, throw)
}

func (o *indexedObject) setOwnIdx(idx valueInt, val Value, throw bool) bool {
	if o.has(int64(idx)) {
		o.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%d'", int64(idx))
		return false
	}
	return o.baseObject.setOwnStr(idx.string(), val, throw)
}

func (o *indexedObject) setForeignStr(name unistring.String, val, receiver Value, throw bool) (bool, bool) {
	return o._setForeignStr(name, o.getOwnPropStr(name), val, receiver, throw)
}

func (o *indexedObject) setForeignIdx(idx valueInt, val, receiver Value, throw bool) (bool, bool) {
	return o._setForeignIdx(idx, o.getOwnPropIdx(idx), val, receiver, throw)
}

func (o *indexedObject) defineOwnPropertyStr(name unistring.String, descr PropertyDescriptor, throw bool) bool {
	if i := strToGoIdx(name); o.has(int64(i)) {
		o.val.runtime.typeErrorResult(throw, "Cannot redefine property: %d", i)
		return false
	}
	return o.baseObject.defineOwnPropertyStr(name, descr, throw)
}

func (o *indexedObject) defineOwnPropertyIdx(idx valueInt, descr PropertyDescriptor, throw bool) bool {
	if o.has(int64(idx)) {
		o.val.runtime.typeErrorResult(throw, "Cannot redefine property: %d", int64(idx))
		return false
	}
	return o.baseObject.defineOwnPropertyStr(idx.string(), descr, throw)
}

func (o *indexedObject) deleteStr(name unistring.String, throw bool) bool {
	if i := strToGoIdx(name); o.has(int64(i)) {
		o.val.runtime.typeErrorResult(throw, "Cannot delete property '%d'", i)
		return false
	}
	return o.baseObject.deleteStr(name, throw)
}

func (o *indexedObject) deleteIdx(idx valueInt, throw bool) bool {
	if o.has(int64(idx)) {
		o.val.runtime.typeErrorResult(throw, "Cannot delete property '%d'", int64(idx))
		return false
	}
	return o.baseObject.deleteStr(idx.string(), throw)
}

func (o *indexedObject) hasOwnPropertyStr(name unistring.String) bool {
	if i := strToGoIdx(name); o.has(int64(i)) {
		return true
	}
	return o.baseObject.hasOwnPropertyStr(name)
}

func (o *indexedObject) hasOwnPropertyIdx(idx valueInt) bool {
	if o.has(int64(idx)) {
		return true
	}
	return o.baseObject.hasOwnPropertyStr(idx.string())
}

type indexedPropIter struct {
	obj    *indexedObject
	idx, n int
}

func (i *indexedPropIter) next() (propIterItem, iterNextFunc) {
	if i.idx < i.n {
		name := strconv.Itoa(i.idx)
		i.idx++
		return propIterItem{name: asciiString(name), enumerable: _ENUM_TRUE}, i.next
	}
	return i.obj.baseObject.iterateStringKeys()()
}

func (o *indexedObject) iterateStringKeys() iterNextFunc {
	return (&indexedPropIter{obj: o, n: len(o.items)}).next
}

func (o *indexedObject) stringKeys(all bool, accum []Value) []Value {
	for i := range o.items {
		accum = append(accum, asciiString(strconv.Itoa(i)))
	}
	return o.baseObject.stringKeys(all, accum)
}
