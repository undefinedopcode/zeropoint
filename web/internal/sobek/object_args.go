package sobek

import "github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"

type argumentsObject struct {
	baseObject
	length int
	// lazyIter: its @@iterator (Array.prototype.values) is to be put
	// there when any of its symbol-keyed properties is asked for
	// (zeropoint: most never are, and an object's symbols are a map).
	lazyIter bool
}

// syms puts a's @@iterator there, if it's still to be.
func (a *argumentsObject) syms() {
	if a.lazyIter {
		a.lazyIter = false
		a.baseObject._putSym(SymIterator, valueProp(a.val.runtime.getArrayValues(), true, false, true))
	}
}

func (a *argumentsObject) getSym(s *Symbol, receiver Value) Value {
	a.syms()
	return a.baseObject.getSym(s, receiver)
}

func (a *argumentsObject) getOwnPropSym(s *Symbol) Value {
	a.syms()
	return a.baseObject.getOwnPropSym(s)
}

func (a *argumentsObject) setOwnSym(s *Symbol, v Value, throw bool) bool {
	a.syms()
	return a.baseObject.setOwnSym(s, v, throw)
}

func (a *argumentsObject) setForeignSym(s *Symbol, v, receiver Value, throw bool) (bool, bool) {
	a.syms()
	return a.baseObject.setForeignSym(s, v, receiver, throw)
}

func (a *argumentsObject) hasPropertySym(s *Symbol) bool {
	a.syms()
	return a.baseObject.hasPropertySym(s)
}

func (a *argumentsObject) hasOwnPropertySym(s *Symbol) bool {
	a.syms()
	return a.baseObject.hasOwnPropertySym(s)
}

func (a *argumentsObject) defineOwnPropertySym(s *Symbol, desc PropertyDescriptor, throw bool) bool {
	a.syms()
	return a.baseObject.defineOwnPropertySym(s, desc, throw)
}

func (a *argumentsObject) deleteSym(s *Symbol, throw bool) bool {
	a.syms()
	return a.baseObject.deleteSym(s, throw)
}

func (a *argumentsObject) iterateSymbols() iterNextFunc {
	a.syms()
	return a.baseObject.iterateSymbols()
}

func (a *argumentsObject) symbols(all bool, accum []Value) []Value {
	a.syms()
	return a.baseObject.symbols(all, accum)
}

func (a *argumentsObject) iterateKeys() iterNextFunc {
	a.syms()
	return a.baseObject.iterateKeys()
}

func (a *argumentsObject) keys(all bool, accum []Value) []Value {
	a.syms()
	return a.baseObject.keys(all, accum)
}

func (a *argumentsObject) _putSym(s *Symbol, prop Value) {
	a.syms()
	a.baseObject._putSym(s, prop)
}

type mappedProperty struct {
	valueProperty
	v *Value
}

// Mapped argument properties are stored in the values map as *mappedProperty which is neither a
// plain value nor a *valueProperty, so baseObject.hasAndGetStr would wrongly return the property
// object itself.
func (a *argumentsObject) hasAndGetStr(name unistring.String, receiver Value) (Value, bool) {
	if mapped, ok := a.values.get(name).(*mappedProperty); ok {
		if mapped.writable && mapped.enumerable && mapped.configurable {
			return *mapped.v, true
		}
		return &valueProperty{
			value:        *mapped.v,
			writable:     mapped.writable,
			configurable: mapped.configurable,
			enumerable:   mapped.enumerable,
		}, true
	}
	return a.baseObject.hasAndGetStr(name, receiver)
}

func (a *argumentsObject) getStr(name unistring.String, receiver Value) Value {
	return a.getStrWithOwnProp(a.getOwnPropStr(name), name, receiver)
}

func (a *argumentsObject) getOwnPropStr(name unistring.String) Value {
	if mapped, ok := a.values.get(name).(*mappedProperty); ok {
		if mapped.writable && mapped.enumerable && mapped.configurable {
			return *mapped.v
		}
		return &valueProperty{
			value:        *mapped.v,
			writable:     mapped.writable,
			configurable: mapped.configurable,
			enumerable:   mapped.enumerable,
		}
	}

	return a.baseObject.getOwnPropStr(name)
}

func (a *argumentsObject) init() {
	a.baseObject.init()
	a._putProp("length", intToValue(int64(a.length)), true, false, true)
}

func (a *argumentsObject) setOwnStr(name unistring.String, val Value, throw bool) bool {
	if prop, ok := a.values.get(name).(*mappedProperty); ok {
		if !prop.writable {
			a.val.runtime.typeErrorResult(throw, "Property is not writable: %s", name)
			return false
		}
		*prop.v = val
		return true
	}
	return a.baseObject.setOwnStr(name, val, throw)
}

func (a *argumentsObject) setForeignStr(name unistring.String, val, receiver Value, throw bool) (bool, bool) {
	return a._setForeignStr(name, a.getOwnPropStr(name), val, receiver, throw)
}

func (a *argumentsObject) deleteStr(name unistring.String, throw bool) bool {
	if prop, ok := a.values.get(name).(*mappedProperty); ok {
		if !a.checkDeleteProp(name, &prop.valueProperty, throw) {
			return false
		}
		a._delete(name)
		return true
	}

	return a.baseObject.deleteStr(name, throw)
}

type argumentsPropIter struct {
	wrapped iterNextFunc
}

func (i *argumentsPropIter) next() (propIterItem, iterNextFunc) {
	var item propIterItem
	item, i.wrapped = i.wrapped()
	if i.wrapped == nil {
		return propIterItem{}, nil
	}
	if prop, ok := item.value.(*mappedProperty); ok {
		item.value = *prop.v
	}
	return item, i.next
}

func (a *argumentsObject) iterateStringKeys() iterNextFunc {
	return (&argumentsPropIter{
		wrapped: a.baseObject.iterateStringKeys(),
	}).next
}

func (a *argumentsObject) defineOwnPropertyStr(name unistring.String, descr PropertyDescriptor, throw bool) bool {
	if mapped, ok := a.values.get(name).(*mappedProperty); ok {
		existing := &valueProperty{
			configurable: mapped.configurable,
			writable:     true,
			enumerable:   mapped.enumerable,
			value:        *mapped.v,
		}

		val, ok := a.baseObject._defineOwnProperty(name, nil, existing, descr, throw)
		if !ok {
			return false
		}

		if prop, ok := val.(*valueProperty); ok {
			if !prop.accessor {
				*mapped.v = prop.value
			}
			if prop.accessor || !prop.writable {
				a._put(name, prop)
				return true
			}
			mapped.configurable = prop.configurable
			mapped.enumerable = prop.enumerable
		} else {
			*mapped.v = val
			mapped.configurable = true
			mapped.enumerable = true
		}

		return true
	}

	return a.baseObject.defineOwnPropertyStr(name, descr, throw)
}

func (a *argumentsObject) export(ctx *objectExportCtx) interface{} {
	if v, exists := ctx.get(a.val); exists {
		return v
	}
	arr := make([]interface{}, a.length)
	ctx.put(a.val, arr)
	for i := range arr {
		v := a.getIdx(valueInt(int64(i)), nil)
		if v != nil {
			arr[i] = exportValue(v, ctx)
		}
	}
	return arr
}
