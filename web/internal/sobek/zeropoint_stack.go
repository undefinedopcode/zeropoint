package sobek

// maxKeptStack is the most stack (in values) kept between runs: more is
// a deep recursion's, not worth holding on to.
const maxKeptStack = 1 << 16

// release empties the stack when control leaves the runtime, keeping its
// array for the next run (each callback a page's events and timers make
// is one): upstream drops it, and every run grew it again from nothing,
// which on a busy page was most of what it allocated. What was used is
// cleared, so the values in it aren't kept alive; what's past it already
// is.
func (s *valueStack) release() {
	if cap(*s) > maxKeptStack {
		*s = nil
		return
	}
	clear(*s)
	*s = (*s)[:0]
}

// SetCallDepthLimit limits how deep JS calls go, as browsers do: past
// it, a call throws a RangeError that scripts can catch (where
// SetMaxCallStackSize's StackOverflowError can't be). Some scripts rely
// on that, ending a recursion of their getters by catching it.
func (r *Runtime) SetCallDepthLimit(n int) {
	r.vm.maxCallStackSize = n
	r.vm.depthRangeError = true
}

func (vm *vm) callDepthExceeded() {
	if vm.depthRangeError {
		panic(vm.r.newError(vm.r.getRangeError(), "Maximum call stack size exceeded"))
	}
}
