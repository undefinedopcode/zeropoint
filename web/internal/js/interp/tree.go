package interp

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// An expression tree (compiler.Tree) runs as a program: its nodes in
// order (children first), each pushing a number (or an object, on a
// stack of its own) made from what its children pushed, in float64
// (JS's numbers), all in one loop. It gives up (false) when an operand
// isn't a number or a read isn't a plain one. Nothing is written until
// the root's value is: a tree that gives up has done nothing, and the
// ordinary code runs instead.

// numv is v's number, if it's one.
func numv(v value.Value) (float64, bool) {
	if v.IsInt() {
		return float64(v.AsInt()), true
	}
	if v.IsFloat() {
		return v.AsFloat(), true
	}
	return 0, false
}

// ti32 is ToInt32.
func ti32(f float64) int32 {
	if i := int32(f); float64(i) == f {
		return i
	}
	return value.ToInt32(f)
}

// jsMod is a % b on numbers.
func jsMod(a, b float64) float64 {
	if a > 0 && a < 1<<31 && b > 0 && b < 1<<31 {
		if x, y := int32(a), int32(b); float64(x) == a && float64(y) == b {
			return float64(x % y)
		}
	}
	return math.Mod(a, b)
}

// runTree runs f's tree i (making its program the first time).
func (rt *Runtime) runTree(f *compiler.Func, i int, regs []value.Value, this value.Value) (value.Value, bool) {
	if f.TreeRuns == nil {
		f.TreeRuns = make([]compiler.TreeRun, len(f.Trees))
	}
	r := &f.TreeRuns[i]
	if r.Dead {
		return value.Undefined, false
	}
	if r.Fn == nil {
		r.Fn = makeTree(f, &f.Trees[i])
	}
	if v, ok := r.Fn(regs, this); ok {
		r.Runs++
		return v, true
	}
	// one that mostly gives up (strings added, say) isn't tried again
	if r.Fails++; r.Fails >= 16 && r.Fails > r.Runs/8 {
		r.Dead = true
	}
	return value.Undefined, false
}

// A tree's stacks' sizes.
const tstack, tostack = 16, 8

// tinst is an instruction of a tree's program.
type tinst struct {
	op   uint8
	r, q int32 // registers
	k    float64
	ic   *object.IC
	key  atom.Atom
}

const (
	tiReg         = iota // push regs[r]
	tiConst              // push k
	tiThis               // push this
	tiMulRR              // push regs[r] * regs[q]
	tiPropThis           // push this.key
	tiPropReg            // push regs[r].key
	tiProp               // push (popped object).key
	tiElem               // push (popped object)[popped number]
	tiObjReg             // push the object regs[r]
	tiObjThis            // push the object this
	tiObjProp            // push the object (popped object).key
	tiObjPropThis        // push the object this.key
	tiObjPropReg         // push the object regs[r].key
	tiObjElem            // push the object (popped object)[popped number]
	tiNeg                // negate the top
	tiAdd                // and the binary ops: pop two, push one
	tiSub
	tiMul
	tiDiv
	tiMod
	tiBitAnd
	tiBitOr
	tiBitXor
	tiShl
	tiSar
	tiShr
)

var tiBin = map[compiler.Op]uint8{
	compiler.OpAdd: tiAdd, compiler.OpSub: tiSub, compiler.OpMul: tiMul, compiler.OpDiv: tiDiv,
	compiler.OpMod: tiMod, compiler.OpBitAnd: tiBitAnd, compiler.OpBitOr: tiBitOr, compiler.OpBitXor: tiBitXor,
	compiler.OpShl: tiShl, compiler.OpSar: tiSar, compiler.OpShr: tiShr,
}

// makeTree is t's program, as its closure.
func makeTree(f *compiler.Func, t *compiler.Tree) compiler.TreeFn {
	ns := t.Nodes
	var prog []tinst
	var num, obj func(i int32)
	// prop is the read of node i (a property's), its object pushed
	// first unless the read names it (this, a register)
	prop := func(i int32, op, opThis, opReg uint8) {
		n := ns[i]
		in := tinst{op: op, ic: &f.ICs[n.Z], key: f.Names[n.Y]}
		switch x := ns[n.X]; x.Op {
		case compiler.OpThis:
			in.op = opThis
		case compiler.OpMov:
			in.op, in.r = opReg, x.X
		default:
			obj(n.X)
		}
		prog = append(prog, in)
	}
	obj = func(i int32) {
		n := ns[i]
		switch n.Op {
		case compiler.OpThis:
			prog = append(prog, tinst{op: tiObjThis})
		case compiler.OpMov:
			prog = append(prog, tinst{op: tiObjReg, r: n.X})
		case compiler.OpGetP:
			prop(i, tiObjProp, tiObjPropThis, tiObjPropReg)
		case compiler.OpGetE:
			obj(n.X)
			num(n.Y)
			prog = append(prog, tinst{op: tiObjElem})
		}
	}
	num = func(i int32) {
		n := ns[i]
		switch n.Op {
		case compiler.OpMov:
			if n.X >= 0 {
				prog = append(prog, tinst{op: tiReg, r: n.X})
			} else {
				k, _ := numv(f.Consts[-1-n.X])
				prog = append(prog, tinst{op: tiConst, k: k})
			}
		case compiler.OpThis:
			prog = append(prog, tinst{op: tiThis})
		case compiler.OpGetP:
			prop(i, tiProp, tiPropThis, tiPropReg)
		case compiler.OpGetE:
			obj(n.X)
			num(n.Y)
			prog = append(prog, tinst{op: tiElem})
		case compiler.OpPlus:
			num(n.X)
		case compiler.OpNeg:
			num(n.X)
			prog = append(prog, tinst{op: tiNeg})
		default:
			x, y := ns[n.X], ns[n.Y]
			if n.Op == compiler.OpMul && x.Op == compiler.OpMov && x.X >= 0 && y.Op == compiler.OpMov && y.X >= 0 {
				prog = append(prog, tinst{op: tiMulRR, r: x.X, q: y.X})
				return
			}
			num(n.X)
			num(n.Y)
			prog = append(prog, tinst{op: tiBin[n.Op]})
		}
	}
	num(int32(len(ns) - 1))
	// (deeper than its stacks: it never runs)
	n, m := 0, 0
	for _, in := range prog {
		switch in.op {
		case tiReg, tiConst, tiThis, tiMulRR, tiPropThis, tiPropReg:
			n++
		case tiObjReg, tiObjThis, tiObjPropThis, tiObjPropReg:
			m++
		case tiProp:
			m--
			n++
		case tiElem:
			m--
		case tiObjElem:
			n--
		case tiObjProp, tiNeg:
		default:
			n--
		}
		if n > tstack || m > tostack {
			return func(regs []value.Value, this value.Value) (value.Value, bool) { return value.Undefined, false }
		}
	}
	return func(regs []value.Value, this value.Value) (value.Value, bool) {
		if f, ok := evalTree(prog, regs, this); ok {
			return value.Number(f), true
		}
		return value.Undefined, false
	}
}

// evalTree runs a tree's program.
func evalTree(prog []tinst, regs []value.Value, this value.Value) (float64, bool) {
	var st [tstack]float64
	var os [tostack]*object.Object
	n, m := 0, 0 // st's and os's depths
	for i := range prog {
		in := &prog[i]
		var v value.Value
		var o *object.Object
		switch in.op {
		case tiReg:
			x := regs[in.r]
			if x.IsInt() {
				st[n] = float64(x.AsInt())
			} else if x.IsFloat() {
				st[n] = x.AsFloat()
			} else {
				return 0, false
			}
			n++
			continue
		case tiConst:
			st[n] = in.k
			n++
			continue
		case tiMulRR:
			a, ok := numv(regs[in.r])
			if !ok {
				return 0, false
			}
			b, ok := numv(regs[in.q])
			if !ok {
				return 0, false
			}
			st[n] = a * b
			n++
			continue
		case tiNeg:
			st[n-1] = -st[n-1]
			continue
		case tiObjReg:
			if os[m] = object.Of(regs[in.r]); os[m] == nil {
				return 0, false
			}
			m++
			continue
		case tiObjThis:
			if os[m] = object.Of(this); os[m] == nil {
				return 0, false
			}
			m++
			continue
		case tiThis:
			v = this
		case tiPropThis, tiObjPropThis:
			o = object.Of(this)
		case tiPropReg, tiObjPropReg:
			o = object.Of(regs[in.r])
		case tiProp, tiObjProp:
			m--
			o = os[m]
		case tiElem, tiObjElem:
			m--
			n--
			var ok bool
			if v, ok = treeElem(os[m], st[n]); !ok {
				return 0, false
			}
		default:
			n--
			a, b := st[n-1], st[n]
			var r float64
			switch in.op {
			case tiAdd:
				r = a + b
			case tiSub:
				r = a - b
			case tiMul:
				r = a * b
			case tiDiv:
				r = a / b
			case tiMod:
				r = jsMod(a, b)
			case tiBitAnd:
				r = float64(ti32(a) & ti32(b))
			case tiBitOr:
				r = float64(ti32(a) | ti32(b))
			case tiBitXor:
				r = float64(ti32(a) ^ ti32(b))
			case tiShl:
				r = float64(ti32(a) << (uint32(ti32(b)) & 31))
			case tiSar:
				r = float64(ti32(a) >> (uint32(ti32(b)) & 31))
			case tiShr:
				r = float64(uint32(ti32(a)) >> (uint32(ti32(b)) & 31))
			}
			st[n-1] = r
			continue
		}
		// a property's read (o's); this's or an element's value is v
		switch in.op {
		case tiPropThis, tiPropReg, tiProp, tiObjPropThis, tiObjPropReg, tiObjProp:
			if o == nil {
				return 0, false
			}
			var ok bool
			if v, ok = in.ic.OwnHit(o); !ok {
				if v, ok = treeGet(in.ic, o, in.key); !ok {
					return 0, false
				}
			}
		}
		switch in.op {
		case tiObjPropThis, tiObjPropReg, tiObjProp, tiObjElem:
			if os[m] = object.Of(v); os[m] == nil {
				return 0, false
			}
			m++
		default:
			if v.IsInt() {
				st[n] = float64(v.AsInt())
			} else if v.IsFloat() {
				st[n] = v.AsFloat()
			} else {
				return 0, false
			}
			n++
		}
	}
	return st[0], true
}

// treeGet is o.key if it's a data property (own or inherited).
func treeGet(ic *object.IC, o *object.Object, key atom.Atom) (value.Value, bool) {
	v, ok := ic.Get(o, key)
	if !ok || v.IsHole() || v.HeapKind() == value.KindAccessor {
		return value.Undefined, false
	}
	return v, true
}

// treeElem is o[k] if it's an element that's there (an array's, a
// typed array's in bounds).
func treeElem(o *object.Object, k float64) (value.Value, bool) {
	i := uint32(k)
	if float64(i) != k || i == math.MaxUint32 {
		return value.Undefined, false
	}
	if t, ok := o.Host().(*typedArray); ok {
		if t.kind.big() {
			return value.Undefined, false
		}
		if j, ok := t.index(k); ok {
			return value.Number(t.load(j)), true
		}
		return value.Undefined, false
	}
	v, ok := o.GetIndex(i)
	if !ok || v.IsHole() || v.HeapKind() == value.KindAccessor {
		return value.Undefined, false
	}
	return v, true
}
