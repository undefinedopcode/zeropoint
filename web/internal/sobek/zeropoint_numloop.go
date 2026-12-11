package sobek

import (
	"sync/atomic"
)

// A number loop (zeropoint): a loop whose condition and every statement
// are number expressions of a function's own variables and constants,
// stored in its variables (a hash's or a generator's rounds:
//
//	for (var i = 0; i < n; i++) { x ^= x << 13; h = (h + (h << 1)) >>> 0 }
//
// is done in Go, its variables kept as doubles while it runs and boxed
// once, when it's done, not at each store (a number past the small
// ints' cache is an allocation). It's the loop's condition (a numCond)
// that's replaced, and the loop's left as it was after it: if a
// variable isn't a number when the loop starts, it's done as before.
//
// Nothing but those variables can see them while it runs: the statements
// are arithmetic of them, and call nothing. Each statement's done as
// numExpr does it, a double, and its variable boxed (floatToValue) as
// it'd have been; so they're the same Values when it stops. It stops for
// the interrupt (Runtime.Interrupt) as the interpreter does, between
// statements, the variables stored, to be done from there.

const numLoopMaxRegs = 16

type (
	// regFn is an expression of the loop's variables (regs).
	regFn func(r []float64) float64

	regStep struct {
		dst int     // the variable stored
		fn  regFn   // what's stored (nil: dst plus inc, incStack's)
		inc float64 // (incStack's d)
		pc  int     // its instruction, from the loop's condition
	}

	// regSlot is a variable of the function the loop reads: a var's
	// (sb+args+n, n > 0) or an argument's (sb+arg, loadStackLex(-arg)).
	regSlot struct {
		n     int
		arg   bool
		write bool
	}

	numLoop struct {
		first  *numCond
		l, r   regFn
		op     uint8
		steps  []regStep
		slots  []regSlot
		exit   int // the loop's end, from its condition
		misses atomic.Int32
		off    atomic.Bool
	}
)

// fuseNumLoops makes code's loops that are only number expressions
// numLoops: a numCond, numExprs (stored in variables) and incStacks to
// a jump back to it.
func fuseNumLoops(code []instruction) {
	for j, ins := range code {
		back, ok := ins.(jump)
		if !ok || back >= 0 {
			continue
		}
		h := j + int(back)
		c, ok := code[h].(*numCond)
		if !ok || c.tree == nil || h+c.f != j+1 {
			continue
		}
		if l := numLoopOf(code, h, j, c); l != nil {
			code[h] = l
		} else if l := fieldLoopOf(code, h, j, c); l != nil {
			code[h] = l
		}
	}
}

func numLoopOf(code []instruction, h, j int, c *numCond) *numLoop {
	l := &numLoop{first: c, op: c.op, exit: c.f}
	reg := func(sl regSlot) int {
		for k, s := range l.slots {
			if s.n == sl.n && s.arg == sl.arg {
				l.slots[k].write = l.slots[k].write || sl.write
				return k
			}
		}
		if len(l.slots) == numLoopMaxRegs {
			return -1
		}
		l.slots = append(l.slots, sl)
		return len(l.slots) - 1
	}
	var ok bool
	t := c.tree
	if l.l, ok = compileReg(t, t.roots[0], reg); !ok {
		return nil
	}
	if l.r, ok = compileReg(t, t.roots[1], reg); !ok {
		return nil
	}
	for pc := h + c.t; pc != j; {
		if pc > j {
			return nil
		}
		switch x := code[pc].(type) {
		case jump:
			if x != 1 {
				return nil
			}
			pc++
		case *numExpr:
			if x.tree == nil || x.fn == nil || x.top || x.store1 || x.store <= 0 {
				return nil
			}
			fn, ok := compileReg(x.tree, x.tree.roots[0], reg)
			if !ok {
				return nil
			}
			d := reg(regSlot{n: x.store, write: true})
			if d < 0 {
				return nil
			}
			l.steps = append(l.steps, regStep{dst: d, fn: fn, pc: pc - h})
			pc += x.skip
		case incStack:
			d := reg(regSlot{n: x.v, write: true})
			if d < 0 || x.v <= 0 {
				return nil
			}
			l.steps = append(l.steps, regStep{dst: d, inc: float64(x.d), pc: pc - h})
			pc += 3
		default:
			return nil
		}
	}
	if len(l.steps) == 0 {
		return nil
	}
	return l
}

// regOp is an operand of a loop's expression: a variable (r[k]), a
// constant (c) or an expression (fn), read without a call for the first
// two.
type regOp struct {
	fn regFn
	k  int
	c  float64
}

func (o *regOp) get(r []float64) float64 {
	if o.fn != nil {
		return o.fn(r)
	}
	if o.k >= 0 {
		return r[o.k]
	}
	return o.c
}

// fn is o as a regFn.
func (o regOp) regFn() regFn {
	if o.fn != nil {
		return o.fn
	}
	if k := o.k; k >= 0 {
		return func(r []float64) float64 { return r[k] }
	}
	c := o.c
	return func([]float64) float64 { return c }
}

// compileReg is tree's node n as a regFn, its variables registers (reg
// gives each's), or false if it's anything but arithmetic of variables
// and constants.
func compileReg(t *numTree, n int, reg func(regSlot) int) (regFn, bool) {
	o, ok := compileRegOp(t, n, reg)
	return o.regFn(), ok
}

func compileRegOp(t *numTree, n int, reg func(regSlot) int) (regOp, bool) {
	nd := &t.nodes[n]
	switch nd.k {
	case nLeaf:
		lf := &t.leaves[nd.leaf]
		if lf.top {
			return regOp{}, false
		}
		var sl regSlot
		switch ld := lf.load.(type) {
		case loadVal:
			f, ok := toFloat(ld.v)
			return regOp{k: -1, c: f}, ok
		case loadStack:
			if ld <= 0 {
				return regOp{}, false
			}
			sl = regSlot{n: int(ld)}
		case loadStackLex:
			if ld == 0 {
				return regOp{}, false
			}
			if ld < 0 {
				sl = regSlot{n: int(-ld), arg: true}
			} else {
				sl = regSlot{n: int(ld)}
			}
		default:
			return regOp{}, false
		}
		k := reg(sl)
		return regOp{k: k}, k >= 0
	case nNeg, nPlus, nBnot:
		a, ok := compileRegOp(t, nd.a, reg)
		if !ok {
			return regOp{}, false
		}
		switch nd.k {
		case nNeg:
			return regOp{fn: func(r []float64) float64 { return -a.get(r) }}, true
		case nBnot:
			return regOp{fn: func(r []float64) float64 { return float64(^int32(toU32(a.get(r)))) }}, true
		}
		return a, true
	}
	if !numArith(nd.k) || nd.k == nCall {
		return regOp{}, false
	}
	a, ok := compileRegOp(t, nd.a, reg)
	if !ok {
		return regOp{}, false
	}
	b, ok := compileRegOp(t, nd.b, reg)
	if !ok {
		return regOp{}, false
	}
	if b.fn == nil && b.k < 0 {
		return regOp{fn: regConstFn(nd.k, a, b.c)}, true
	}
	return regOp{fn: regBinFn(nd.k, a, b)}, true
}

func regBinFn(k uint8, a, b regOp) regFn {
	switch k {
	case nAdd:
		return func(r []float64) float64 { return a.get(r) + b.get(r) }
	case nSub:
		return func(r []float64) float64 { return a.get(r) - b.get(r) }
	case nMul:
		return func(r []float64) float64 { return a.get(r) * b.get(r) }
	case nDiv:
		return func(r []float64) float64 { return a.get(r) / b.get(r) }
	case nMod:
		return func(r []float64) float64 { return jsMod(a.get(r), b.get(r)) }
	case nSal:
		return func(r []float64) float64 { x := a.get(r); return float64(int32(toU32(x)) << (toU32(b.get(r)) & 31)) }
	case nSar:
		return func(r []float64) float64 { x := a.get(r); return float64(int32(toU32(x)) >> (toU32(b.get(r)) & 31)) }
	case nShr:
		return func(r []float64) float64 { x := a.get(r); return float64(toU32(x) >> (toU32(b.get(r)) & 31)) }
	case nAnd:
		return func(r []float64) float64 { return float64(int32(toU32(a.get(r)) & toU32(b.get(r)))) }
	case nOr:
		return func(r []float64) float64 { return float64(int32(toU32(a.get(r)) | toU32(b.get(r)))) }
	case nXor:
		return func(r []float64) float64 { return float64(int32(toU32(a.get(r)) ^ toU32(b.get(r)))) }
	}
	panic("numLoop: not an operator")
}

func regConstFn(k uint8, a regOp, c float64) regFn {
	u := toU32(c)
	switch k {
	case nAdd:
		return func(r []float64) float64 { return a.get(r) + c }
	case nSub:
		return func(r []float64) float64 { return a.get(r) - c }
	case nMul:
		return func(r []float64) float64 { return a.get(r) * c }
	case nDiv:
		return func(r []float64) float64 { return a.get(r) / c }
	case nSal:
		u &= 31
		return func(r []float64) float64 { return float64(int32(toU32(a.get(r))) << u) }
	case nSar:
		u &= 31
		return func(r []float64) float64 { return float64(int32(toU32(a.get(r))) >> u) }
	case nShr:
		u &= 31
		return func(r []float64) float64 { return float64(toU32(a.get(r)) >> u) }
	case nAnd:
		return func(r []float64) float64 { return float64(int32(toU32(a.get(r)) & u)) }
	case nOr:
		return func(r []float64) float64 { return float64(int32(toU32(a.get(r)) | u)) }
	case nXor:
		return func(r []float64) float64 { return float64(int32(toU32(a.get(r)) ^ u)) }
	}
	return regBinFn(k, a, regOp{k: -1, c: c})
}

// maxSafeInt is 2^53: ints past it aren't all doubles, and the
// interpreter's int arithmetic (incStack's) isn't a double's.
const maxSafeInt = 1 << 53

func (l *numLoop) exec(vm *vm) {
	if l.off.Load() {
		l.first.exec(vm)
		return
	}
	var buf [numLoopMaxRegs]float64
	regs := buf[:len(l.slots)]
	ptrs := make([]*Value, len(l.slots)) // (one allocation, for the loop)
	for k, s := range l.slots {
		var p *Value
		if s.arg {
			if s.n > vm.args {
				l.miss(vm)
				return
			}
			p = &vm.stack[vm.sb+s.n]
		} else {
			p = &vm.stack[vm.sb+vm.args+s.n]
		}
		switch v := (*p).(type) {
		case valueInt:
			if v > maxSafeInt || v < -maxSafeInt {
				l.miss(vm)
				return
			}
			regs[k] = float64(v)
		case valueFloat:
			regs[k] = float64(v)
		case nil: // (a let of its body's, not set till it's been round)
			l.first.exec(vm)
			return
		default:
			l.miss(vm)
			return
		}
		ptrs[k] = p
	}
	pc := 0 // where it stops, from the condition
	for n := 0; ; n++ {
		if n&1023 == 1023 && atomic.LoadUint32(&vm.interrupted) != 0 {
			break // (pc 0: the condition, the interrupt's taken before it)
		}
		a, b := l.l(regs), l.r(regs)
		var t bool
		switch l.op {
		case cLt:
			t = a < b
		case cLte:
			t = a <= b
		case cGt:
			t = a > b
		case cGte:
			t = a >= b
		case cEq:
			t = a == b
		default:
			t = a != b
		}
		if !t {
			pc = l.exit
			break
		}
		for i := range l.steps {
			s := &l.steps[i]
			if s.fn != nil {
				regs[s.dst] = s.fn(regs)
				continue
			}
			x := regs[s.dst] + s.inc
			if x > maxSafeInt || x < -maxSafeInt {
				pc = s.pc // (the interpreter's to do it, as its int)
				goto done
			}
			regs[s.dst] = x
		}
	}
done:
	for k, s := range l.slots {
		if s.write {
			*ptrs[k] = floatToValue(regs[k])
		}
	}
	vm.pc += pc
}

func (l *numLoop) miss(vm *vm) {
	if l.misses.Add(1) > numExprMaxMisses {
		l.off.Store(true)
	}
	l.first.exec(vm)
}
