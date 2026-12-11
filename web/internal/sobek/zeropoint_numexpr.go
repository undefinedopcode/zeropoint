package sobek

import (
	"math"
	"sync/atomic"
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

const numExprMaxDepth = 16

// A numExpr's program, in postfix.
const (
	nLeaf = iota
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
)

type numStep struct {
	k    uint8
	leaf int32 // nLeaf: x.leaves'
}

// numLeaf is an operand: a variable or constant (load), or the stack's
// top (top), and then its fields (props), if any.
type numLeaf struct {
	load  instruction
	top   bool
	props []*getProp
}

type numExpr struct {
	first  instruction // the instruction it replaced: the way back
	prog   []numStep
	leaves []numLeaf
	top    bool // it starts by replacing the stack's top (an object's field)
	skip   int  // how many instructions it is
	// misses counts its operands that weren't numbers; past
	// numExprMaxMisses it gives up (off), and does the instructions.
	// (Programs can be run by more than one runtime, on other goroutines.)
	misses atomic.Int32
	off    atomic.Bool
}

const numExprMaxMisses = 64

func (x *numExpr) exec(vm *vm) {
	if x.off.Load() {
		x.first.exec(vm)
		return
	}
	var st [numExprMaxDepth]float64
	sp := 0
	for _, op := range x.prog {
		switch op.k {
		case nLeaf:
			f, ok := x.leaves[op.leaf].read(vm)
			if !ok {
				if x.misses.Add(1) > numExprMaxMisses {
					x.off.Store(true)
				}
				x.first.exec(vm)
				return
			}
			st[sp] = f
			sp++
		case nNeg:
			st[sp-1] = -st[sp-1]
		case nPlus:
		case nBnot:
			st[sp-1] = float64(^int32(floatToUint32(st[sp-1])))
		default:
			sp--
			a, b := st[sp-1], st[sp]
			var r float64
			switch op.k {
			case nAdd:
				r = a + b
			case nSub:
				r = a - b
			case nMul:
				r = a * b
			case nDiv:
				r = a / b
			case nMod:
				r = jsMod(a, b)
			case nSal:
				r = float64(int32(floatToUint32(a)) << (floatToUint32(b) & 31))
			case nSar:
				r = float64(int32(floatToUint32(a)) >> (floatToUint32(b) & 31))
			case nShr:
				r = float64(floatToUint32(a) >> (floatToUint32(b) & 31))
			case nAnd:
				r = float64(int32(floatToUint32(a)) & int32(floatToUint32(b)))
			case nOr:
				r = float64(int32(floatToUint32(a)) | int32(floatToUint32(b)))
			case nXor:
				r = float64(int32(floatToUint32(a)) ^ int32(floatToUint32(b)))
			}
			st[sp-1] = r
		}
	}
	v := floatToValue(st[0])
	if x.top {
		vm.stack[vm.sp-1] = v
	} else {
		vm.push(v)
	}
	vm.pc += x.skip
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

// read is the leaf's value, if it's a number and reading it can't do
// anything.
func (l *numLeaf) read(vm *vm) (float64, bool) {
	var v Value
	if l.top {
		v = vm.stack[vm.sp-1]
	} else {
		switch ld := l.load.(type) {
		case loadVal:
			v = ld.v
		case loadStack:
			v = vm.stack[vm.sb+vm.args+int(ld)]
		case loadStack1:
			v = vm.stack[vm.sb+int(ld)]
		case loadStackLex:
			if ld <= 0 {
				if int(-ld) > vm.args {
					return 0, false
				}
				v = vm.stack[vm.sb+int(-ld)]
			} else {
				v = vm.stack[vm.sb+vm.args+int(ld)]
			}
		case loadStack1Lex:
			v = vm.stack[vm.sb+int(ld)]
		case loadStash:
			v = stashAt(vm, uint32(ld))
		case loadStashLex:
			v = stashAt(vm, uint32(ld))
		default:
			return 0, false
		}
	}
	for _, p := range l.props {
		var ok bool
		if v, ok = peekField(vm.r, &p.namedProp, v); !ok {
			return 0, false
		}
	}
	switch n := v.(type) {
	case valueInt:
		return float64(n), true
	case valueFloat:
		return float64(n), true
	}
	return 0, false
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

// peekField is o's own data property p, by p's inline cache, if it has
// one there for o's shape (or nil, false: it'd take a lookup, or a getter).
func peekField(r *Runtime, p *namedProp, v Value) (Value, bool) {
	o, ok := v.(*Object)
	if !ok || !p.cacheable {
		return nil, false
	}
	b, recv := icSelf(o.self, p.name)
	if b == nil || b.values.dict != nil {
		return nil, false
	}
	var i int
	if e := p.c.find(b.values.shape, recv, b.prototype); e != nil && e.kind == icOwn {
		i = int(e.idx)
	} else if s := b.values.shape; s != nil {
		// (Not one the cache has: an object of another shape, or the
		// getProp's never been done, only this. Found in the shape, which
		// is as harmless, and the cache told, for next time.)
		if i = s.find(p.name); i < 0 {
			return nil, false
		}
		p.c.fillGet(r, o, p.name)
	} else {
		return nil, false
	}
	switch x := b.values.vals[i].(type) {
	case nil, *valueProperty, *mappedProperty:
		return nil, false
	default:
		return x, true
	}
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
	case loadStackLex, loadStack1Lex, loadStash, loadStashLex:
		return true
	}
	return false
}

// numExprAt is the longest number expression starting at code[i], or
// nil.
func numExprAt(code []instruction, i int) *numExpr {
	x := &numExpr{}
	d, j := 0, i
	props := func(l *numLeaf) {
		for j < len(code) {
			g, ok := code[j].(*getProp)
			if !ok {
				return
			}
			l.props = append(l.props, g)
			j++
		}
	}
	if _, ok := code[i].(*getProp); ok {
		l := numLeaf{top: true}
		props(&l)
		x.top = true
		x.leaves = append(x.leaves, l)
		x.prog = append(x.prog, numStep{k: nLeaf})
		d = 1
	}
	var best *numExpr
	ops, fields := 0, x.top
	for {
		// (One operator is worth it only with a field to read: x + 1 is
		// better done by fuse's binConst.)
		if d == 1 && (ops > 1 || ops == 1 && fields) {
			best = &numExpr{first: code[i], prog: x.prog[:len(x.prog):len(x.prog)], leaves: x.leaves[:len(x.leaves):len(x.leaves)], top: x.top, skip: j - i}
		}
		if j >= len(code) {
			break
		}
		ins := code[j]
		if numLoad(ins) {
			if d >= numExprMaxDepth {
				break
			}
			l := numLeaf{load: ins}
			j++
			props(&l)
			fields = fields || len(l.props) > 0
			x.prog = append(x.prog, numStep{k: nLeaf, leaf: int32(len(x.leaves))})
			x.leaves = append(x.leaves, l)
			d++
		} else if k := numBinOp(ins); k != 0 && d >= 2 {
			x.prog = append(x.prog, numStep{k: k})
			d--
			ops++
			j++
		} else if k := numUnOp(ins); k != 0 && d >= 1 {
			x.prog = append(x.prog, numStep{k: k})
			ops++
			j++
		} else {
			break
		}
	}
	if best == nil || best.skip < 3 {
		return nil
	}
	return best
}

// fuseNumExprs puts number expressions in code.
func fuseNumExprs(code []instruction) {
	for i := 0; i < len(code); {
		if x := numExprAt(code, i); x != nil {
			code[i] = x
			i += x.skip
			continue
		}
		i++
	}
}
