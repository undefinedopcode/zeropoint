package sobek

import "github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"

// A function made by a function expression (zeropoint): its Object, its
// properties' slots and names, and its name's property are the
// function's own fields, so making it (a closure, in a loop) is one
// allocation rather than six.
type funcInline struct {
	obj   Object
	vals  [3]Value // length, name, prototype
	names [3]unistring.String
	name  valueProperty
}

// initInline is initBaseJsFunction and init, in in.
func (r *Runtime) initInline(f *baseJsFuncObject, in *funcInline, self objectImpl, strict bool, name Value, length int) {
	v := &in.obj
	v.runtime = r
	v.self = self
	f.class = classFunction
	f.val = v
	f.extensible = true
	f.strict = strict
	f.prototype = r.getFunctionPrototype()
	f.values = propMap{vals: in.vals[:0]}
	f.propNames = in.names[:0]
	f.lenProp.configurable = true
	f.lenProp.value = intToValue(int64(length))
	f.putFresh("length", &f.lenProp)
	in.name = valueProperty{value: name, configurable: true}
	f.putFresh("name", &in.name)
}

// nameValue is the function's name, as a value (made once, by fuse).
func (n *newFunc) nameValue() Value {
	if n.nameV != nil {
		return n.nameV
	}
	return stringValueFromRaw(n.name)
}

func (r *Runtime) newFuncInline(n *newFunc) *funcObject {
	f := &funcObject{}
	r.initInline(&f.baseJsFuncObject, &f.zp, f, n.strict, n.nameValue(), n.length)
	return f
}

func (r *Runtime) newArrowFuncInline(n *newFunc) *arrowFuncObject {
	f := &arrowFuncObject{}
	r.initInline(&f.baseJsFuncObject, &f.zp, f, n.strict, n.nameValue(), n.length)
	f.newTarget = r.vm.newTarget
	return f
}
