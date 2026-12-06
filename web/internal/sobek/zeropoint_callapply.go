package sobek

import "github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"

// f.call(this, ...args) and f.apply(this, args), called from the
// interpreter (zeropoint): the stack made as for f(...args) with its
// this, and f called as the call instruction would call it, not from a
// native function by a run of the interpreter of its own (a frame, a try,
// a context saved) as Function.prototype.call and apply do.

const (
	isCall = 1 + iota
	isApply
)

// callApplyProp is call or apply's property, marked as which.
func (r *Runtime) callApplyProp(f func(FunctionCall) Value, name unistring.String, nArgs int, which uint8) Value {
	fn := r.newNativeFunc(f, name, nArgs)
	if nf, ok := fn.self.(*nativeFuncObject); ok {
		nf.callApply = which
	}
	return valueProp(fn, true, false, true)
}

// callApply does call or apply (which), on the stack of a call with n
// arguments, if its this is a function: false, and nothing done, if not
// (it throws, as it would).
func (vm *vm) callApply(which uint8, n int) bool {
	target, ok := vm.stack[vm.sp-n-2].(*Object)
	if !ok {
		return false
	}
	if _, ok := target.self.assertCallable(); !ok {
		return false
	}
	base := vm.sp - n // the arguments
	thisArg := Value(_undefined)
	if n > 0 {
		thisArg = vm.stack[base]
	}
	if which == isCall {
		// [f, call, this, a...] to [this, f, a...]
		if n > 0 {
			copy(vm.stack[base:], vm.stack[base+1:vm.sp])
			vm.sp--
			vm.stack[vm.sp] = nil
			n--
		}
		vm.stack[base-2], vm.stack[base-1] = thisArg, target
		target.self.vmCall(vm, n)
		return true
	}
	var list []Value
	if n > 1 {
		if a := vm.stack[base+1]; !IsUndefined(a) && !IsNull(a) {
			list = vm.r.createListFromArrayLike(a) // (can run the page's getters)
		}
	}
	// [f, apply, this, args...] to [this, f, list...]
	vm.sp = base
	vm.stack[base-2], vm.stack[base-1] = thisArg, target
	vm.stack.expand(vm.sp + len(list))
	for _, v := range list {
		vm.stack[vm.sp] = nilSafe(v)
		vm.sp++
	}
	target.self.vmCall(vm, len(list))
	return true
}
