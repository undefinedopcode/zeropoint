package sobek

import (
	"math"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"
)

// Number expressions (zeropoint): a run of the compiler's instructions
// that is a whole arithmetic expression of variables, constants and
// objects' fields (d2 = dx * dx + dy * dy + dz * dz, h + (h << 1) +
// (h << 4)…) is done by its first instruction at once, in float64s,
// the answer boxed once: each step of it boxed its result (an
// allocation) for the next to unbox, and was a step of the interpreter.
//
// It's done so only when every operand is a number, and reading them
// can't do anything (no getters, no valueOf): it reads them first, and
// if one isn't it does the instructions as before, from the first,
// which are left in place after it.
//
// Doing it all in float64 is right: JS's numbers are doubles (the ints
// the interpreter keeps are only what doubles are, when they're
// integral), and the bitwise operators' ToInt32 is taken of each
// operand as they'd take it.

const (
	numExprMaxDepth = 16 // numbers on its stack at once
	numExprMaxObjs  = 4  // objects
)

// A numExpr's program, in postfix.
const (
	nLeaf    = iota // a number: leaves[leaf]
	nLeafObj        // an object (or anything): leaves[leaf]
	nProp           // the object's field prop, a number
	nPropObj        // …an object
	nElem           // the object's element (the number), a number
	nElemObj        // …an object
	nAdd
	nSub
	nMul
	nDiv
	nMod
	nSal
	nSar
	nShr
	nAnd
	nOr
	nXor
	nNeg
	nPlus
	nBnot
	nCallee // a method (a): call(1)'s, next
	nCall   // Math's function (a, an nCallee) of b
)

// numLeaf is an operand: a variable or constant (load), or the stack's
// top (top).
type numLeaf struct {
	load instruction
	top  bool
}

// numFn is a compiled expression's number (false: it can't, here), and
// objFn its object (or other operand; nil: it can't).
type (
	numFn func(vm *vm) (float64, bool)
	objFn func(vm *vm) Value
)

type numExpr struct {
	first instruction // the instruction it replaced: the way back
	fn    numFn
	val   objFn // (or this, an operand that needn't be a number: a[i])
	top   bool  // it starts by replacing the stack's top (an object's field)
	store int   // the variable it's stored in (storeStackP), if > 0
	// store1: …the args are in a stash (storeStack1P): stack[sb+store].
	store1 bool
	lex    bool // …a let's (storeStackLexP): not before it's set
	skip   int  // how many instructions it is
	// misses counts its operands that weren't numbers; past
	// numExprMaxMisses it gives up (off), and does the instructions.
	// (Programs can be run by more than one runtime, on other goroutines.)
	misses atomic.Int32
	off    atomic.Bool
	tree   *numTree // (its expression, for a numLoop: zeropoint_numloop.go)
}

// numTree is an expression's tree, kept for a numLoop to compile again.
type numTree struct {
	nodes  []numNode
	leaves []numLeaf
	roots  [3]int
}

const numExprMaxMisses = 64

func (x *numExpr) exec(vm *vm) {
	if x.off.Load() {
		x.first.exec(vm)
		return
	}
	var v Value
	if x.fn != nil {
		f, ok := x.fn(vm)
		if !ok {
			x.miss(vm)
			return
		}
		v = floatToValue(f)
	} else if v = x.val(vm); v == nil {
		x.miss(vm)
		return
	}
	switch {
	case x.store > 0:
		if x.store1 {
			vm.stack[vm.sb+x.store] = v
		} else if p := &vm.stack[vm.sb+vm.args+x.store]; x.lex && *p == nil {
			x.miss(vm) // (its store throws)
			return
		} else {
			*p = v
		}
		if x.top {
			vm.sp--
		}
	case x.top:
		vm.stack[vm.sp-1] = v
	default:
		vm.push(v)
	}
	vm.pc += x.skip
}

// miss does the instructions, as they were: an operand wasn't what it
// can do.
func (x *numExpr) miss(vm *vm) {
	if x.misses.Add(1) > numExprMaxMisses {
		x.off.Store(true)
	}
	x.first.exec(vm)
}

func toFloat(v Value) (float64, bool) {
	switch n := v.(type) {
	case valueInt:
		return float64(n), true
	case valueFloat:
		return float64(n), true
	}
	return 0, false
}

// peekElem is o's element i, if it's an array's (or a typed array's)
// own, there (or nil).
func peekElem(o Value, f float64) Value {
	obj, ok := o.(*Object)
	if !ok || !(f >= 0 && f < 1<<31) {
		return nil
	}
	i := int(f)
	if float64(i) != f {
		return nil
	}
	switch a := obj.self.(type) {
	case *arrayObject:
		if i < len(a.values) {
			switch v := a.values[i].(type) {
			case nil, *valueProperty:
				return nil // (a hole: the prototype's; a getter)
			default:
				return v
			}
		}
	case *typedArrayObject:
		if i < a.length && !a.viewedArrayBuf.detached && a.viewedArrayBuf.data != nil {
			return a.typedArray.get(i + a.offset)
		}
	}
	return nil
}

// jsMod is a % b, as JS's (the dividend's sign; NaN for b 0 or a
// infinite; a for b infinite).
func jsMod(a, b float64) float64 {
	// Ints (most often): as ints.
	if a >= -maxInt && a <= maxInt && b >= -maxInt && b <= maxInt && b != 0 {
		if ia, ib := int64(a), int64(b); float64(ia) == a && float64(ib) == b && (ia != 0 || !math.Signbit(a)) {
			r := ia % ib
			if r == 0 && ia < 0 {
				return math.Copysign(0, -1)
			}
			return float64(r)
		}
	}
	if b == 0 || math.IsInf(a, 0) || a != a || b != b {
		return math.NaN()
	}
	if math.IsInf(b, 0) {
		return a
	}
	if a == 0 {
		return a // (-0 stays)
	}
	return math.Mod(a, b)
}

// read is the leaf's value (nil: it's not set, or it'd do something to
// read it).
func (l *numLeaf) read(vm *vm) Value {
	if l.top {
		return vm.stack[vm.sp-1]
	}
	switch ld := l.load.(type) {
	case loadVal:
		return ld.v
	case loadStack:
		return vm.stack[vm.sb+vm.args+int(ld)]
	case loadStack1:
		return vm.stack[vm.sb+int(ld)]
	case loadStackLex:
		if ld <= 0 {
			if int(-ld) > vm.args {
				return nil
			}
			return vm.stack[vm.sb+int(-ld)]
		}
		return vm.stack[vm.sb+vm.args+int(ld)]
	case loadStack1Lex:
		return vm.stack[vm.sb+int(ld)]
	case loadStash:
		return stashAt(vm, uint32(ld))
	case loadStashLex:
		return stashAt(vm, uint32(ld))
	case loadDynamic:
		return globalAt(vm, ld.name)
	case argsLen, *argsElem:
		return argsRead(vm, ld)
	}
	return nil
}

// stashAt is a loadStash's variable (nil, before it's set).
func stashAt(vm *vm, g uint32) Value {
	level := int(g >> 24)
	s := vm.stash
	for i := 0; i < level; i++ {
		s = s.outer
	}
	if s.obj != nil {
		return nil // (a with's object)
	}
	return s.values[g&0x00FFFFFF]
}

// peekField is v's property p, if its inline cache says where it is
// for v's shape (or its own shape does) and it's a value (or a getter
// that can't do anything: a typed array's length), or an array's
// length; or nil, false.
func peekField(r *Runtime, p *namedProp, v Value) (Value, bool) {
	x, this, ok := peekSlot(r, p, v)
	if !ok || this == nil {
		return x, ok
	}
	return propOf(x, this)
}

// peekNum is peekField's value as a number (false: not one, or can't),
// a getter's that can say it as a number (a typed array's length)
// without a Value.
func peekNum(r *Runtime, p *namedProp, v Value) (float64, bool) {
	x, this, ok := peekSlot(r, p, v)
	if !ok {
		return 0, false
	}
	if this != nil {
		if g, ok := x.(*valueProperty); ok && g.accessor && g.getterFunc != nil {
			if nf, ok := g.getterFunc.self.(*nativeFuncObject); ok && nf.num1 != nil {
				return nf.num1(this)
			}
		}
		if x, ok = propOf(x, this); !ok {
			return 0, false
		}
	}
	return toFloat(x)
}

// peekSlot is what peekField finds: a property's slot's value, and the
// object it's of (nil: x is the value itself).
func peekSlot(r *Runtime, p *namedProp, v Value) (x Value, this *Object, ok bool) {
	o, ok := v.(*Object)
	if !ok || !p.cacheable {
		return nil, nil, false
	}
	if p.name == "length" {
		if a, ok := o.self.(*arrayObject); ok {
			return intToValue(int64(a.length)), nil, true
		}
	}
	b, recv := icSelf(o.self, p.name)
	if b == nil || b.values.dict != nil {
		return nil, nil, false
	}
	e := p.c.find(b.values.shape, recv, b.prototype)
	if e == nil {
		// (Not one the cache has: an object of another shape, or the
		// getProp's never been done, only this. Its own found in the
		// shape, which is as harmless; and the cache told, for next
		// time.)
		p.c.fillGet(r, o, p.name)
		if s := b.values.shape; s != nil {
			if i := s.find(p.name); i >= 0 {
				return b.values.vals[i], o, true
			}
		}
		return nil, nil, false
	}
	switch e.kind {
	case icOwn:
		return b.values.vals[e.idx], o, true
	case icProto:
		if b.prototype != e.proto || r.protoEpoch != e.epoch {
			return nil, nil, false
		}
		if e.holder == nil {
			return _undefined, nil, true // (nowhere)
		}
		if hb := e.hb; hb != nil && hb.values.shape == e.hshape && hb.values.dict == nil {
			return hb.values.vals[e.hidx], o, true
		}
	}
	return nil, nil, false
}

// ownNum is v's field p, if it's a plain object's own number where the
// cache's first entry says (n-body's a.x): peekField's commonest, sooner.
func ownNum(p *namedProp, v Value) (float64, bool) {
	o, ok := v.(*Object)
	if !ok {
		return 0, false
	}
	b, ok := o.self.(*baseObject)
	if !ok || b.values.dict != nil || !p.cacheable {
		return 0, false
	}
	es := p.c.e.Load()
	if es == nil || es.n == 0 {
		return 0, false
	}
	e := &es.e[0]
	if e.shape != b.values.shape || e.shape == nil || e.kind != icOwn || e.recv != icRecvPlain {
		return 0, false
	}
	switch x := b.values.vals[e.idx].(type) {
	case valueInt:
		return float64(x), true
	case valueFloat:
		return float64(x), true
	}
	return 0, false
}

// propOf is a property's value, for this: a data property's, or a getter's
// that can't do anything.
func propOf(v Value, this *Object) (Value, bool) {
	if x, ok := v.(*valueProperty); ok && x.accessor {
		if g := x.getterFunc; g != nil {
			if nf, ok := g.self.(*nativeFuncObject); ok && nf.get1 != nil {
				if v := nf.get1(this); v != nil {
					return v, true
				}
			}
		}
		return nil, false
	}
	return dataOf(v)
}

// dataOf is a property's value, if it's a data property's (not a getter's).
func dataOf(v Value) (Value, bool) {
	switch x := v.(type) {
	case nil, *mappedProperty:
		return nil, false
	case *valueProperty:
		if x.accessor {
			return nil, false
		}
		return x.value, x.value != nil
	default:
		return x, true
	}
}

// globalAt is loadDynamic's variable, if it's a variable's or the global
// object's data property, there (nil: not, or it'd take a lookup that
// could do something: a with's object's, a getter).
func globalAt(vm *vm, name unistring.String) Value {
	for s := vm.stash; s != nil; s = s.outer {
		if s.obj != nil {
			return nil
		}
		if idx, ok := s.names[name]; ok {
			if idx&maskIndirect != 0 {
				return nil
			}
			return s.values[idx&^maskTyp] // (nil: not yet set)
		}
	}
	b, _ := icSelf(vm.r.globalObject.self, name)
	if b == nil {
		return nil
	}
	v, _ := dataOf(b.values.get(name))
	return v
}

// numBinOp is ins's numExpr op, for a binary operator.
func numBinOp(ins instruction) uint8 {
	switch ins.(type) {
	case _add:
		return nAdd
	case _sub:
		return nSub
	case _mul:
		return nMul
	case _div:
		return nDiv
	case _mod:
		return nMod
	case _sal:
		return nSal
	case _sar:
		return nSar
	case _shr:
		return nShr
	case _and:
		return nAnd
	case _or:
		return nOr
	case _xor:
		return nXor
	}
	return 0
}

func numUnOp(ins instruction) uint8 {
	switch ins.(type) {
	case _neg:
		return nNeg
	case _plus:
		return nPlus
	case _bnot:
		return nBnot
	}
	return 0
}

// numLoad says whether ins loads an operand a numExpr can read.
func numLoad(ins instruction) bool {
	switch ld := ins.(type) {
	case loadVal:
		return isNumber(ld.v)
	case loadStack:
		return ld > 0
	case loadStack1:
		return ld > 0
	case loadStackLex, loadStack1Lex, loadStash, loadStashLex, loadDynamic, argsLen, *argsElem:
		return true
	}
	return false
}

// numLoadLen is how many instructions a load numLoad takes is.
func numLoadLen(ins instruction) int {
	switch ins.(type) {
	case argsLen:
		return 2
	case *argsElem:
		return 3
	}
	return 1
}

// A numExpr's expression, as it's found: a tree.
type numNode struct {
	k    uint8 // nLeaf, nProp, nElem, or an operator
	a, b int   // operands (nodes): a's the object, for nProp and nElem
	leaf int32
	prop *getProp
}

func numArith(k uint8) bool { return k >= nAdd && k != nCallee }

// numOperand says whether node k can be an operand (of an operator, or
// an object): not a callee, only call's.
func numOperand(k uint8) bool { return k != nCallee }

// numExprAt is the longest expression starting at code[i] that's
// worth doing at once, and how many instructions it is, or nil.
func numExprAt(code []instruction, i int) (instruction, int) {
	var nodes []numNode
	var leaves []numLeaf
	var stack []int
	add := func(n numNode) {
		nodes = append(nodes, n)
		stack = append(stack, len(nodes)-1)
	}
	top := false
	if _, ok := code[i].(*getProp); ok {
		leaves = append(leaves, numLeaf{top: true})
		add(numNode{k: nLeaf})
		top = true
	}
	var best instruction
	var bestN int
	ops, fields := 0, 0
	for j := i; ; j++ {
		var next instruction
		if j < len(code) {
			next = code[j]
		}
		if len(stack) == 1 && numOperand(nodes[stack[0]].k) {
			root := stack[0]
			num := numArith(nodes[root].k)
			// Stored in a variable: there, at once.
			if st, st1, lex := numStoreOf(next); st > 0 && (ops > 0 || fields > 0) {
				x := &numExpr{first: code[i], top: top, store: st, store1: st1, lex: lex, skip: j + 1 - i,
					tree: &numTree{nodes: nodes, leaves: leaves, roots: [3]int{root}}}
				if num {
					x.fn = compileNum(nodes, leaves, root)
				} else {
					x.val = compileObj(nodes, leaves, root)
				}
				return x, x.skip
			}
			// A condition, true or false (if (flags[i]), while (n & 1)).
			if !top && (ops > 0 || fields > 0) && j+1 < len(code) {
				not := false
				k := j
				if _, ok := code[k].(_not); ok {
					not, k = true, k+1
				}
				if k < len(code) {
					jf, ok := code[k].(jneP) // (jumps if false)
					jt, ok2 := code[k].(jeqP)
					if ok || ok2 {
						c := &truthCond{first: code[i], t: k + 1 - i}
						if num {
							c.fn = compileNum(nodes, leaves, root)
						} else {
							c.val = compileObj(nodes, leaves, root)
						}
						// The jump's taken when it's false (jneP), or true.
						c.jumpIf = ok2 != not
						if ok {
							c.f = k - i + int(jf)
						} else {
							c.f = k - i + int(jt)
						}
						return c, k + 1 - i
					}
				}
			}
			// (One operator is worth it only with a field or element to
			// read: x + 1 is better done by fuse's binConst.)
			if (ops > 1 || ops >= 1 && fields > 0 || ops == 0 && fields > 0 && !num) && j-i >= 3 {
				x := &numExpr{first: code[i], top: top, skip: j - i}
				if num || ops > 0 {
					x.fn = compileNum(nodes, leaves, root)
				} else {
					x.val = compileObj(nodes, leaves, root)
				}
				best, bestN = x, x.skip
			}
		}
		if next == nil || len(stack) > numExprMaxDepth {
			break
		}
		ins := next
		// A comparison, and its jump: a condition.
		if len(stack) == 2 && !top && j+1 < len(code) && numOperand(nodes[stack[0]].k) && numOperand(nodes[stack[1]].k) {
			if jn, ok := code[j+1].(jneP); ok {
				if op, ok := numCmpOp(ins); ok {
					c := &numCond{first: code[i], op: op,
						l: compileNum(nodes, leaves, stack[0]), r: compileNum(nodes, leaves, stack[1]),
						t: j + 2 - i, f: j + 1 - i + int(jn),
						tree: &numTree{nodes: nodes, leaves: leaves, roots: [3]int{stack[0], stack[1]}}}
					return c, j + 2 - i
				}
			}
		}
		// A field stored: o.f = v (o.f -= v…).
		if len(stack) == 2 && !top && j-i >= 3 && numOperand(nodes[stack[0]].k) && numOperand(nodes[stack[1]].k) && !numArith(nodes[stack[0]].k) {
			var p *namedProp
			strict := false
			switch ins := ins.(type) {
			case *setPropP:
				p = &ins.namedProp
			case *setPropStrictP:
				p, strict = &ins.namedProp, true
			}
			if p != nil {
				x := &fieldStore{first: code[i], skip: j + 1 - i, p: p, strict: strict,
					obj:  compileObj(nodes, leaves, stack[0]),
					tree: &numTree{nodes: nodes, leaves: leaves, roots: [3]int{stack[0], stack[1]}}}
				if numArith(nodes[stack[1]].k) {
					x.fn = compileNum(nodes, leaves, stack[1])
				} else {
					x.val = compileObj(nodes, leaves, stack[1])
				}
				return x, x.skip
			}
		}
		// An element stored: a[i] = v (a statement: _setElemP, or
		// _setElem and _pop).
		if len(stack) == 3 && !top && j-i >= 3 && numOperand(nodes[stack[0]].k) && numOperand(nodes[stack[1]].k) && numOperand(nodes[stack[2]].k) {
			n := 1
			switch ins.(type) {
			case _setElem, _setElemStrict:
				if j+1 < len(code) && code[j+1] == pop {
					n = 2
				} else {
					n = 0
				}
			}
			switch ins.(type) {
			case _setElemP, _setElemStrictP, _setElem, _setElemStrict:
				if !numArith(nodes[stack[0]].k) && n > 0 {
					x := &elemStore{first: code[i], skip: j + n - i,
						obj: compileObj(nodes, leaves, stack[0]), idx: compileNum(nodes, leaves, stack[1]),
						tree: &numTree{nodes: nodes, leaves: leaves, roots: [3]int{stack[0], stack[1], stack[2]}}}
					if numArith(nodes[stack[2]].k) {
						x.fn = compileNum(nodes, leaves, stack[2])
					} else {
						x.val = compileObj(nodes, leaves, stack[2])
					}
					return x, x.skip
				}
			}
		}
		if numLoad(ins) {
			leaves = append(leaves, numLeaf{load: ins})
			add(numNode{k: nLeaf, leaf: int32(len(leaves) - 1)})
			j += numLoadLen(ins) - 1
			continue
		}
		d := len(stack)
		switch ins := ins.(type) {
		case _dup:
			if d < 1 || !numOperand(nodes[stack[d-1]].k) {
				break
			}
			stack = append(stack, stack[d-1])
			continue
		case dupLast:
			if ins != 2 || d < 2 || !numOperand(nodes[stack[d-1]].k) || !numOperand(nodes[stack[d-2]].k) {
				break
			}
			stack = append(stack, stack[d-2], stack[d-1])
			continue
		case *getProp:
			if d < 1 || numArith(nodes[stack[d-1]].k) || !numOperand(nodes[stack[d-1]].k) {
				break
			}
			a := stack[d-1]
			stack = stack[:d-1]
			fields++
			add(numNode{k: nProp, a: a, prop: ins})
			continue
		case *getPropCallee:
			if d < 1 || numArith(nodes[stack[d-1]].k) || !numOperand(nodes[stack[d-1]].k) {
				break
			}
			a := stack[d-1]
			stack = stack[:d-1]
			add(numNode{k: nCallee, a: a, prop: (*getProp)(ins)})
			continue
		case call:
			if ins != 1 || d < 2 || nodes[stack[d-2]].k != nCallee || !numOperand(nodes[stack[d-1]].k) {
				break
			}
			a, b := stack[d-2], stack[d-1]
			stack = stack[:d-2]
			ops++
			add(numNode{k: nCall, a: a, b: b})
			continue
		case _getElem:
			if d < 2 || numArith(nodes[stack[d-2]].k) || !numOperand(nodes[stack[d-2]].k) || !numOperand(nodes[stack[d-1]].k) {
				break
			}
			a, b := stack[d-2], stack[d-1]
			stack = stack[:d-2]
			fields++
			add(numNode{k: nElem, a: a, b: b})
			continue
		}
		if k := numBinOp(ins); k != 0 && d >= 2 && numOperand(nodes[stack[d-2]].k) && numOperand(nodes[stack[d-1]].k) {
			a, b := stack[d-2], stack[d-1]
			stack = stack[:d-2]
			ops++
			add(numNode{k: k, a: a, b: b})
			continue
		}
		if k := numUnOp(ins); k != 0 && d >= 1 && numOperand(nodes[stack[d-1]].k) {
			a := stack[d-1]
			stack = stack[:d-1]
			ops++
			add(numNode{k: k, a: a})
			continue
		}
		break
	}
	return best, bestN
}

// numStoreOf is the variable ins stores the stack's top in, and pops
// (0: none), whether the args are in a stash (stack[sb+n]), and whether
// it's a let's (it throws if it's not set).
func numStoreOf(ins instruction) (int, bool, bool) {
	switch st := ins.(type) {
	case storeStackP:
		return int(st), false, false
	case initStackP:
		return int(st), false, false
	case storeStack1P:
		return int(st), true, false
	case initStack1P:
		return int(st), true, false
	case storeStackLexP:
		return int(st), false, true
	}
	return 0, false, false
}

// toU32 is ToUint32(f).
func toU32(f float64) uint32 {
	if f > -1<<62 && f < 1<<62 {
		return uint32(int64(f)) // (truncated, then mod 2^32)
	}
	return toU32Big(f)
}

// toU32Big is toU32 of the rest (NaN, infinities, huge): out of line,
// for toU32 to be inlined.
//
//go:noinline
func toU32Big(f float64) uint32 { return floatToUint32(f) }

func compileNum(nodes []numNode, leaves []numLeaf, n int) numFn {
	nd := &nodes[n]
	switch nd.k {
	case nLeaf:
		return numLeafFn(&leaves[nd.leaf])
	case nProp:
		o, p := compileObj(nodes, leaves, nd.a), &nd.prop.namedProp
		return func(vm *vm) (float64, bool) {
			v := o(vm)
			if v == nil {
				return 0, false
			}
			if f, ok := ownNum(p, v); ok {
				return f, true
			}
			return peekNum(vm.r, p, v)
		}
	case nElem:
		o, i := compileObj(nodes, leaves, nd.a), compileNum(nodes, leaves, nd.b)
		return func(vm *vm) (float64, bool) {
			v := o(vm)
			if v == nil {
				return 0, false
			}
			f, ok := i(vm)
			if !ok {
				return 0, false
			}
			if n, ok := typedAt(v, f); ok {
				return n, true
			}
			if v := peekElem(v, f); v != nil {
				return toFloat(v)
			}
			return 0, false
		}
	case nCall:
		c := &nodes[nd.a]
		o, p, arg := compileObj(nodes, leaves, c.a), &c.prop.namedProp, compileNum(nodes, leaves, nd.b)
		return func(vm *vm) (float64, bool) {
			v := o(vm)
			if v == nil {
				return 0, false
			}
			fn, ok := peekField(vm.r, p, v)
			if !ok {
				return 0, false
			}
			f, ok := fn.(*Object)
			if !ok {
				return 0, false
			}
			nf, ok := f.self.(*nativeFuncObject)
			if !ok || nf.math1 == nil {
				return 0, false
			}
			x, ok := arg(vm)
			return nf.math1(x), ok
		}
	case nNeg, nPlus, nBnot:
		a := compileNum(nodes, leaves, nd.a)
		switch nd.k {
		case nNeg:
			return func(vm *vm) (float64, bool) { f, ok := a(vm); return -f, ok }
		case nBnot:
			return func(vm *vm) (float64, bool) { f, ok := a(vm); return float64(^int32(toU32(f))), ok }
		}
		return a
	}
	l := compileNum(nodes, leaves, nd.a)
	if c, ok := numConst(nodes, leaves, nd.b); ok {
		return binConstFn(nd.k, l, c)
	}
	return binFn(nd.k, l, compileNum(nodes, leaves, nd.b))
}

// numConst is node n's value, if it's a constant.
func numConst(nodes []numNode, leaves []numLeaf, n int) (float64, bool) {
	if nd := &nodes[n]; nd.k == nLeaf {
		if ld, ok := leaves[nd.leaf].load.(loadVal); ok {
			return toFloat(ld.v)
		}
	}
	return 0, false
}

func compileObj(nodes []numNode, leaves []numLeaf, n int) objFn {
	nd := &nodes[n]
	switch nd.k {
	case nLeaf:
		return objLeafFn(&leaves[nd.leaf])
	case nProp:
		o, p := compileObj(nodes, leaves, nd.a), &nd.prop.namedProp
		return func(vm *vm) Value {
			if v := o(vm); v != nil {
				if v, ok := peekField(vm.r, p, v); ok {
					return v
				}
			}
			return nil
		}
	case nElem:
		o, i := compileObj(nodes, leaves, nd.a), compileNum(nodes, leaves, nd.b)
		return func(vm *vm) Value {
			if v := o(vm); v != nil {
				if f, ok := i(vm); ok {
					return peekElem(v, f)
				}
			}
			return nil
		}
	}
	panic("numExpr: an operator's result as an object")
}

func numLeafFn(l *numLeaf) numFn {
	if k, ok := l.load.(loadReg); ok {
		return func(vm *vm) (float64, bool) { return vm.zpRegs[k], true }
	}
	if ld, ok := l.load.(loadVal); ok && !l.top {
		f, _ := toFloat(ld.v)
		return func(*vm) (float64, bool) { return f, true }
	}
	if !l.top {
		switch ld := l.load.(type) {
		case loadStack:
			n := int(ld)
			return func(vm *vm) (float64, bool) { return toFloat(vm.stack[vm.sb+vm.args+n]) }
		case loadStack1:
			n := int(ld)
			return func(vm *vm) (float64, bool) { return toFloat(vm.stack[vm.sb+n]) }
		case loadStackLex:
			if n := int(ld); n > 0 {
				return func(vm *vm) (float64, bool) { return toFloat(vm.stack[vm.sb+vm.args+n]) }
			}
		}
	}
	o := objLeafFn(l)
	return func(vm *vm) (float64, bool) { return toFloat(o(vm)) }
}

// objLeafFn is l.read, for its kind of load.
func objLeafFn(l *numLeaf) objFn {
	if k, ok := l.load.(loadReg); ok {
		return func(vm *vm) Value { return floatToValue(vm.zpRegs[k]) }
	}
	if l.top {
		return func(vm *vm) Value { return vm.stack[vm.sp-1] }
	}
	switch ld := l.load.(type) {
	case loadVal:
		v := ld.v
		return func(*vm) Value { return v }
	case loadStack:
		n := int(ld)
		return func(vm *vm) Value { return vm.stack[vm.sb+vm.args+n] }
	case loadStack1:
		n := int(ld)
		return func(vm *vm) Value { return vm.stack[vm.sb+n] }
	case loadStack1Lex:
		n := int(ld)
		return func(vm *vm) Value { return vm.stack[vm.sb+n] }
	case loadStackLex:
		n := int(ld)
		if n > 0 {
			return func(vm *vm) Value { return vm.stack[vm.sb+vm.args+n] }
		}
		return func(vm *vm) Value {
			if -n > vm.args {
				return nil
			}
			return vm.stack[vm.sb-n]
		}
	case loadStash:
		return stashFn(uint32(ld))
	case loadStashLex:
		return stashFn(uint32(ld))
	}
	return l.read
}

// stashFn is stashAt(g), for its level.
func stashFn(g uint32) objFn {
	idx := g & 0x00FFFFFF
	switch g >> 24 {
	case 0:
		return func(vm *vm) Value {
			if s := vm.stash; s.obj == nil {
				return s.values[idx]
			}
			return nil
		}
	case 1:
		return func(vm *vm) Value {
			if s := vm.stash.outer; s.obj == nil {
				return s.values[idx]
			}
			return nil
		}
	}
	return func(vm *vm) Value { return stashAt(vm, g) }
}

func binFn(k uint8, l, r numFn) numFn {
	switch k {
	case nAdd:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return a + b, ok && ok2
		}
	case nSub:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return a - b, ok && ok2
		}
	case nMul:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return a * b, ok && ok2
		}
	case nDiv:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return a / b, ok && ok2
		}
	case nMod:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return jsMod(a, b), ok && ok2
		}
	case nSal:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return float64(int32(toU32(a)) << (toU32(b) & 31)), ok && ok2
		}
	case nSar:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return float64(int32(toU32(a)) >> (toU32(b) & 31)), ok && ok2
		}
	case nShr:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return float64(toU32(a) >> (toU32(b) & 31)), ok && ok2
		}
	case nAnd:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return float64(int32(toU32(a) & toU32(b))), ok && ok2
		}
	case nOr:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return float64(int32(toU32(a) | toU32(b))), ok && ok2
		}
	case nXor:
		return func(vm *vm) (float64, bool) {
			a, ok := l(vm)
			b, ok2 := r(vm)
			return float64(int32(toU32(a) ^ toU32(b))), ok && ok2
		}
	}
	panic("numExpr: not an operator")
}

// binConstFn is l k c.
func binConstFn(k uint8, l numFn, c float64) numFn {
	u := toU32(c)
	switch k {
	case nAdd:
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return a + c, ok }
	case nSub:
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return a - c, ok }
	case nMul:
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return a * c, ok }
	case nDiv:
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return a / c, ok }
	case nSal:
		u &= 31
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return float64(int32(toU32(a)) << u), ok }
	case nSar:
		u &= 31
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return float64(int32(toU32(a)) >> u), ok }
	case nShr:
		u &= 31
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return float64(toU32(a) >> u), ok }
	case nAnd:
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return float64(int32(toU32(a) & u)), ok }
	case nOr:
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return float64(int32(toU32(a) | u)), ok }
	case nXor:
		return func(vm *vm) (float64, bool) { a, ok := l(vm); return float64(int32(toU32(a) ^ u)), ok }
	}
	r := func(*vm) (float64, bool) { return c, true }
	return binFn(k, l, r)
}

// fuseNumExprs puts number expressions in code.
func fuseNumExprs(code []instruction) {
	for i := 0; i < len(code); {
		if x, n := numExprAt(code, i); x != nil {
			code[i] = x
			i += n
			continue
		}
		i++
	}
}

// numCond is a comparison of two number expressions and the jump after
// it (jneP): on (t) if it's true, else to the jump's (f).
type numCond struct {
	first  instruction
	l, r   numFn
	op     uint8
	t, f   int
	misses atomic.Int32
	off    atomic.Bool
	tree   *numTree
}

const (
	cLt = iota
	cLte
	cGt
	cGte
	cEq
	cNe
)

func numCmpOp(ins instruction) (uint8, bool) {
	switch ins.(type) {
	case _op_lt:
		return cLt, true
	case _op_lte:
		return cLte, true
	case _op_gt:
		return cGt, true
	case _op_gte:
		return cGte, true
	case _op_eq, _op_strict_eq:
		return cEq, true
	case _op_neq, _op_strict_neq:
		return cNe, true
	}
	return 0, false
}

func (c *numCond) exec(vm *vm) {
	if c.off.Load() {
		c.first.exec(vm)
		return
	}
	a, ok := c.l(vm)
	b, ok2 := c.r(vm)
	if !ok || !ok2 {
		if c.misses.Add(1) > numExprMaxMisses {
			c.off.Store(true)
		}
		c.first.exec(vm)
		return
	}
	var t bool // (NaN: false, but for !=)
	switch c.op {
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
	if t {
		vm.pc += c.t
	} else {
		vm.pc += c.f
	}
}

// truthCond is a value's truth and the jump after it (jneP, jumping if
// it's false, or jeqP; after a _not, the other way): on (t), or to the
// jump's (f) if it's jumpIf.
type truthCond struct {
	first  instruction
	fn     numFn
	val    objFn
	jumpIf bool
	t, f   int
	misses atomic.Int32
	off    atomic.Bool
}

func (c *truthCond) exec(vm *vm) {
	if c.off.Load() {
		c.first.exec(vm)
		return
	}
	var t bool
	if c.fn != nil {
		f, ok := c.fn(vm)
		if !ok {
			c.miss(vm)
			return
		}
		t = f != 0 && f == f
	} else {
		v := c.val(vm)
		if v == nil {
			c.miss(vm)
			return
		}
		t = v.ToBoolean()
	}
	if t == c.jumpIf {
		vm.pc += c.f
	} else {
		vm.pc += c.t
	}
}

func (c *truthCond) miss(vm *vm) {
	if c.misses.Add(1) > numExprMaxMisses {
		c.off.Store(true)
	}
	c.first.exec(vm)
}

// elemStore is a[i] = v as a statement (_setElemP): an array's element
// that's there (and not a getter's or read-only), or a typed array's.
type elemStore struct {
	first  instruction
	obj    objFn
	idx    numFn
	fn     numFn
	val    objFn
	skip   int
	misses atomic.Int32
	off    atomic.Bool
	tree   *numTree
}

func (x *elemStore) exec(vm *vm) {
	if !x.off.Load() && x.try(vm) {
		vm.pc += x.skip
		return
	}
	if !x.off.Load() && x.misses.Add(1) > numExprMaxMisses {
		x.off.Store(true)
	}
	x.first.exec(vm)
}

func (x *elemStore) try(vm *vm) bool {
	o, _ := x.obj(vm).(*Object)
	if o == nil {
		return false
	}
	f, ok := x.idx(vm)
	if !ok || !(f >= 0 && f < 1<<31) {
		return false
	}
	i := int(f)
	if float64(i) != f {
		return false
	}
	var v Value
	if x.fn != nil {
		n, ok := x.fn(vm)
		if !ok {
			return false
		}
		if a, ok := o.self.(*typedArrayObject); ok && setTypedNum(a, i, n) {
			return true
		}
		v = floatToValue(n)
	} else if v = x.val(vm); v == nil {
		return false
	}
	switch a := o.self.(type) {
	case *arrayObject:
		if i < len(a.values) {
			switch a.values[i].(type) {
			case nil, *valueProperty:
				return false
			}
			a.values[i] = v
			return true
		}
	case *typedArrayObject:
		switch a.typedArray.(type) {
		case *bigInt64Array, *bigUint64Array:
			return false
		}
		if !isNumber(v) {
			return false
		}
		if i < a.length && !a.viewedArrayBuf.detached && a.viewedArrayBuf.data != nil {
			a.typedArray.set(i+a.offset, v)
			return true
		}
	}
	return false
}

// fieldStore is o.f = v as a statement (setPropP, or setPropStrictP):
// v worked out, then set as they'd set it.
type fieldStore struct {
	first  instruction
	obj    objFn
	fn     numFn
	val    objFn
	p      *namedProp
	strict bool
	skip   int
	misses atomic.Int32
	off    atomic.Bool
	tree   *numTree
}

func (x *fieldStore) exec(vm *vm) {
	if !x.off.Load() {
		if o, ok := x.obj(vm).(*Object); ok {
			var v Value
			if x.fn != nil {
				if f, ok := x.fn(vm); ok {
					v = floatToValue(f)
				}
			} else {
				v = x.val(vm)
			}
			if v != nil {
				// (At the set's instruction: what it throws, and a
				// setter's caller, are where they were.)
				vm.pc += x.skip - 1
				x.p.setOn(vm, o, v, x.strict)
				vm.pc++
				return
			}
		}
		if x.misses.Add(1) > numExprMaxMisses {
			x.off.Store(true)
		}
	}
	x.first.exec(vm)
}
