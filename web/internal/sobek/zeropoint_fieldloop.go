package sobek

import (
	"sync/atomic"
)

// A field loop (zeropoint): a number loop (zeropoint_numloop.go) whose
// statements read and store objects' fields and elements too, and store
// objects in variables (n-body's pairs of bodies, a typed array filled
// or summed):
//
//	for (j = i + 1; j < len; j++) { var c = bodies[j], dx = a.x - c.x … a.vx -= dx * c.m * mag }
//
// Its variables stored as numbers are kept as doubles (vm.zpRegs) while
// it runs; those it stores objects in, and the rest, stay where they are.
//
// Each statement is done in Go only if it can be without doing anything
// but reading what it reads and storing what it stores: a field that's
// data (its inline cache's), an array's or typed array's own element. A
// statement that can't (a getter, a setter, a field not seen yet) does
// nothing, and the loop stops there: its variables stored, the
// interpreter does the statement, and on, as it would have; it's back
// at the condition next time round. Nothing it runs could see the
// variables it holds: it calls nothing.

// loadReg is a numLoop's variable, regs[k], as an expression's leaf:
// never run.
type loadReg int

func (loadReg) exec(*vm) { panic("sobek: loadReg run") }

const (
	sReg   = iota // a number, stored in a register
	sVal          // a value, stored in a variable (its n)
	sInc          // a register plus inc
	sElem         // an element stored
	sField        // a field stored
)

type loopStep struct {
	kind  uint8
	dst   int // the register, or (sVal) the variable
	lex   bool
	fn    numFn
	val   objFn
	inc   float64
	elem  *elemStore
	field *fieldStore
	pc    int // its instruction, from the loop's condition
}

type fieldLoop struct {
	first  *numCond
	l, r   numFn
	op     uint8
	steps  []loopStep
	regs   []int // each register's variable (sb+args+n)
	exit   int
	misses atomic.Int32
	off    atomic.Bool
}

func fieldLoopOf(code []instruction, h, j int, c *numCond) *fieldLoop {
	// Which variables the loop stores numbers in (registers), and which
	// it stores other values in: none both.
	type stmt struct {
		ins instruction
		pc  int
	}
	var body []stmt
	nums, vals := map[int]bool{}, map[int]bool{}
	for pc := h + c.t; pc != j; {
		if pc > j {
			return nil
		}
		ins := code[pc]
		switch x := ins.(type) {
		case jump:
			if x != 1 {
				return nil
			}
			pc++
			continue
		case *numExpr:
			if x.tree == nil || x.top || x.store1 || x.store <= 0 {
				return nil
			}
			if x.fn != nil {
				nums[x.store] = true
			} else {
				vals[x.store] = true
			}
			pc += x.skip
		case incStack:
			if x.v <= 0 {
				return nil
			}
			nums[x.v] = true
			pc += 3
		case *elemStore:
			if x.tree == nil {
				return nil
			}
			pc += x.skip
		case *fieldStore:
			if x.tree == nil || !x.p.cacheable {
				return nil
			}
			pc += x.skip
		default:
			return nil
		}
		body = append(body, stmt{ins, pc})
	}
	if len(body) == 0 {
		return nil
	}
	l := &fieldLoop{first: c, op: c.op, exit: c.f}
	regOf := map[int]int{}
	for n := range nums {
		if vals[n] {
			return nil
		}
		regOf[n] = len(l.regs)
		l.regs = append(l.regs, n)
	}
	t := regTree(c.tree, regOf)
	l.l, l.r = compileNum(t.nodes, t.leaves, t.roots[0]), compileNum(t.nodes, t.leaves, t.roots[1])
	at := h + c.t
	for _, st := range body {
		for {
			if _, ok := code[at].(jump); ok {
				at++
				continue
			}
			break
		}
		s := loopStep{pc: at - h}
		switch x := st.ins.(type) {
		case *numExpr:
			t := regTree(x.tree, regOf)
			if x.fn != nil {
				s.kind, s.dst, s.fn = sReg, regOf[x.store], compileNum(t.nodes, t.leaves, t.roots[0])
			} else {
				s.kind, s.dst, s.lex, s.val = sVal, x.store, x.lex, compileObj(t.nodes, t.leaves, t.roots[0])
			}
		case incStack:
			s.kind, s.dst, s.inc = sInc, regOf[x.v], float64(x.d)
		case *elemStore:
			t := regTree(x.tree, regOf)
			e := &elemStore{obj: compileObj(t.nodes, t.leaves, t.roots[0]), idx: compileNum(t.nodes, t.leaves, t.roots[1])}
			if x.fn != nil {
				e.fn = compileNum(t.nodes, t.leaves, t.roots[2])
			} else {
				e.val = compileObj(t.nodes, t.leaves, t.roots[2])
			}
			s.kind, s.elem = sElem, e
		case *fieldStore:
			t := regTree(x.tree, regOf)
			f := &fieldStore{p: x.p, obj: compileObj(t.nodes, t.leaves, t.roots[0])}
			if x.fn != nil {
				f.fn = compileNum(t.nodes, t.leaves, t.roots[1])
			} else {
				f.val = compileObj(t.nodes, t.leaves, t.roots[1])
			}
			s.kind, s.field = sField, f
		}
		l.steps = append(l.steps, s)
		at = st.pc
	}
	return l
}

// regTree is t with its leaves that load a register's variable loading
// the register.
func regTree(t *numTree, regOf map[int]int) *numTree {
	leaves := make([]numLeaf, len(t.leaves))
	copy(leaves, t.leaves)
	for i, lf := range leaves {
		var n int
		switch ld := lf.load.(type) {
		case loadStack:
			n = int(ld)
		case loadStackLex:
			n = int(ld)
		case *argsElem:
			// (arguments[i]: its i, a register's.)
			if j, ok := regOfLoad(ld.idx, regOf); ok {
				a := *ld
				a.idx = loadReg(j)
				leaves[i].load = &a
			}
			continue
		default:
			continue
		}
		if k, ok := regOf[n]; ok && n > 0 && !lf.top {
			leaves[i].load = loadReg(k)
		}
	}
	return &numTree{nodes: t.nodes, leaves: leaves, roots: t.roots}
}

// regOfLoad is the register a load of a variable loads, if it's one's.
func regOfLoad(ins instruction, regOf map[int]int) (int, bool) {
	var n int
	switch ld := ins.(type) {
	case loadStack:
		n = int(ld)
	case loadStackLex:
		n = int(ld)
	default:
		return 0, false
	}
	k, ok := regOf[n]
	return k, ok && n > 0
}

func cmpTrue(op uint8, a, b float64) bool {
	switch op {
	case cLt:
		return a < b
	case cLte:
		return a <= b
	case cGt:
		return a > b
	case cGte:
		return a >= b
	case cEq:
		return a == b
	}
	return a != b
}

func (l *fieldLoop) exec(vm *vm) {
	if l.off.Load() {
		l.first.exec(vm)
		return
	}
	regs := vm.takeRegs(len(l.regs))
	base := vm.sb + vm.args
	for k, n := range l.regs {
		switch v := vm.stack[base+n].(type) {
		case valueInt:
			if v > maxSafeInt || v < -maxSafeInt {
				vm.zpTop -= len(regs)
				l.miss(vm)
				return
			}
			regs[k] = float64(v)
		case valueFloat:
			regs[k] = float64(v)
		case nil: // (a let of its body's, not set till it's been round)
			vm.zpTop -= len(regs)
			l.first.exec(vm)
			return
		default:
			vm.zpTop -= len(regs)
			l.miss(vm)
			return
		}
	}
	saved := vm.zpRegs
	vm.zpRegs = regs
	pc := 0 // where it stops, from the condition: 0, the numCond's to do
	stopped := false
	for n := 0; ; n++ {
		if n&1023 == 1023 && atomic.LoadUint32(&vm.interrupted) != 0 {
			break
		}
		a, ok := l.l(vm)
		b, ok2 := l.r(vm)
		if !ok || !ok2 {
			stopped = true
			break
		}
		if !cmpTrue(l.op, a, b) {
			pc = l.exit
			break
		}
		for i := range l.steps {
			if !l.step(vm, &l.steps[i], regs) {
				pc, stopped = l.steps[i].pc, true
				goto done
			}
		}
	}
done:
	vm.zpRegs = saved
	vm.zpTop -= len(regs)
	base = vm.sb + vm.args
	for k, n := range l.regs {
		vm.stack[base+n] = floatToValue(regs[k])
	}
	if stopped && l.misses.Add(1) > numExprMaxMisses {
		l.off.Store(true)
	}
	if stopped && pc == 0 {
		l.first.exec(vm)
		return
	}
	vm.pc += pc
}

// step does s, if it can without doing anything else (false: it's done
// nothing).
func (l *fieldLoop) step(vm *vm, s *loopStep, regs []float64) bool {
	switch s.kind {
	case sReg:
		f, ok := s.fn(vm)
		if !ok {
			return false
		}
		regs[s.dst] = f
	case sVal:
		v := s.val(vm)
		if v == nil {
			return false
		}
		p := &vm.stack[vm.sb+vm.args+s.dst]
		if s.lex && *p == nil {
			return false
		}
		*p = v
	case sInc:
		x := regs[s.dst] + s.inc
		if x > maxSafeInt || x < -maxSafeInt {
			return false
		}
		regs[s.dst] = x
	case sElem:
		return s.elem.try(vm)
	case sField:
		f := s.field
		o, ok := f.obj(vm).(*Object)
		if !ok {
			return false
		}
		var v Value
		if f.fn != nil {
			n, ok := f.fn(vm)
			if !ok {
				return false
			}
			v = floatToValue(n)
		} else if v = f.val(vm); v == nil {
			return false
		}
		return f.p.c.set(vm.r, o, f.p.name, v)
	}
	return true
}

func (l *fieldLoop) miss(vm *vm) {
	if l.misses.Add(1) > numExprMaxMisses {
		l.off.Store(true)
	}
	l.first.exec(vm)
}

// takeRegs is n registers for a loop, from the vm's (zpTop's the next
// free; a loop gives them back as it ends).
func (vm *vm) takeRegs(n int) []float64 {
	if vm.zpTop+n > len(vm.zpPool) {
		// (A new array: those taken keep the old one, and zpTop's
		// counted as before, for them to give back.)
		vm.zpPool = make([]float64, max(64, 2*(vm.zpTop+n)))
	}
	r := vm.zpPool[vm.zpTop : vm.zpTop+n : vm.zpTop+n]
	vm.zpTop += n
	return r
}
