package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// rareOp runs an instruction kept out of run's main switch: op with
// operand a and the rest in ops. Its result is res, for register a
// (value.Hole: none); jump, if not -1, is where the frame goes on.
//
// Ops that may run JS must not use fr or regs after doing so.
func (rt *Runtime) rareOp(fr *frame, op compiler.Op, a int32, ops []uint32, regs []value.Value) (res value.Value, jump int32, th *Throw) {
	f := fr.f
	ld := func(x uint32) value.Value {
		if i := int32(x); i >= 0 {
			return regs[i]
		}
		return f.Consts[-1-int32(x)]
	}
	none := value.Hole
	switch op {
	case compiler.OpTypeof:
		return rt.Typeof(ld(ops[0])).Value(), -1, nil
	case compiler.OpTypeofG:
		key := f.Names[ops[0]]
		if !hasProperty(rt.Global, key) {
			return strUndefined.Value(), -1, nil
		}
		v, th := rt.getGlobal(key)
		if th != nil {
			return none, -1, th
		}
		return rt.Typeof(v).Value(), -1, nil
	case compiler.OpInstanceOf:
		r, th := rt.InstanceOf(ld(ops[0]), ld(ops[1]))
		return value.Bool(r), -1, th
	case compiler.OpIn:
		r, th := rt.In(ld(ops[0]), ld(ops[1]))
		return value.Bool(r), -1, th
	case compiler.OpDelP:
		r, th := rt.Delete(ld(ops[0]), f.Names[ops[1]], f.Strict)
		return value.Bool(r), -1, th
	case compiler.OpDelE:
		v := ld(ops[0])
		if v.IsNullish() {
			return none, -1, rt.typeError("Cannot convert undefined or null to object")
		}
		key, th := rt.ToPropertyKey(ld(ops[1]))
		if th != nil {
			return none, -1, th
		}
		r, th := rt.Delete(v, key, f.Strict)
		return value.Bool(r), -1, th
	case compiler.OpDelG:
		return value.Bool(rt.Global.Delete(f.Names[ops[0]])), -1, nil
	case compiler.OpPushCtx:
		fr.ctx = newContext(fr.ctx, int(a))
		fr.depth++
		return none, -1, nil
	case compiler.OpPopCtx:
		fr.ctx = fr.ctx.parent
		fr.depth--
		return none, -1, nil
	case compiler.OpCopyCtx:
		c := newContext(fr.ctx.parent, len(fr.ctx.vals))
		copy(c.vals, fr.ctx.vals)
		fr.ctx = c
		return none, -1, nil
	case compiler.OpArgs:
		return rt.newArguments(fr).Value(), -1, nil
	case compiler.OpForIn:
		return rt.newForIn(ld(ops[0])), -1, nil
	case compiler.OpForInNext:
		it := object.Of(ld(ops[0])).Host().(*forIn)
		k, ok := it.next(rt)
		if !ok {
			return none, int32(ops[1]), nil
		}
		return k, -1, nil
	case compiler.OpThrowConst:
		return none, -1, rt.typeError("Assignment to constant variable.")
	case compiler.OpThrowRef:
		return none, -1, rt.referenceError("Invalid left-hand side in assignment")
	case compiler.OpDefine:
		o := object.Of(ld(ops[0]))
		o.DefineOwnProperty(f.Names[ops[1]], object.Property{Value: ld(uint32(a)), Flags: object.Default})
		return none, -1, nil
	case compiler.OpDefineE:
		o := object.Of(ld(ops[0]))
		key, th := rt.ToPropertyKey(ld(ops[1]))
		if th != nil {
			return none, -1, th
		}
		o.DefineOwnProperty(key, object.Property{Value: ld(uint32(a)), Flags: object.Default})
		return none, -1, nil
	case compiler.OpAccessor, compiler.OpAccessorE:
		o := object.Of(ld(ops[0]))
		key := atom.Atom(0)
		if op == compiler.OpAccessor {
			key = f.Names[ops[1]]
		} else {
			k, th := rt.ToPropertyKey(ld(ops[1]))
			if th != nil {
				return none, -1, th
			}
			key = k
		}
		defineAccessorHalf(o, key, ld(uint32(a)), ops[2] == 1)
		return none, -1, nil
	case compiler.OpToKey:
		v := ld(ops[0])
		if v.IsInt() && v.AsInt() >= 0 || v.HeapKind() == value.KindString || v.HeapKind() == value.KindSymbol {
			return v, -1, nil
		}
		k, th := rt.ToPropertyKey(v)
		if th != nil {
			return none, -1, th
		}
		return rt.keyValue(k), -1, nil
	case compiler.OpToNumeric:
		return rtNum(rt.ToNumeric(ld(ops[0])))
	case compiler.OpToObject:
		o, th := rt.ToObject(ld(ops[0]))
		if th != nil {
			return none, -1, th
		}
		return o.Value(), -1, nil
	case compiler.OpToString:
		s, th := rt.ToString(ld(ops[0]))
		if th != nil {
			return none, -1, th
		}
		return s.Value(), -1, nil
	case compiler.OpConcat:
		return atom.Concat(atom.StringOf(ld(ops[0])), atom.StringOf(ld(ops[1]))).Value(), -1, nil
	case compiler.OpDebugger:
		return none, -1, nil
	case compiler.OpCallee:
		return fr.fn.Value(), -1, nil
	case compiler.OpInitGL:
		rt.glex[ops[0]] = ld(uint32(a))
		return none, -1, nil
	case compiler.OpDeclareG:
		return none, -1, rt.declareGlobal(f.Names[ops[1]], ld(uint32(a)), ops[0] == 1)
	case compiler.OpSetProto:
		o := object.Of(ld(ops[0]))
		v := ld(uint32(a))
		if p := object.Of(v); p != nil {
			o.SetProto(p)
		} else if v.IsNull() {
			o.SetProto(nil)
		}
		return none, -1, nil
	}
	panic("interp: unknown opcode " + op.String())
}

func rtNum(v value.Value, th *Throw) (value.Value, int32, *Throw) { return v, -1, th }

// defineAccessorHalf makes fn o.key's getter (or setter), keeping the
// other half if it's an accessor already.
func defineAccessorHalf(o *object.Object, key atom.Atom, fn value.Value, getter bool) {
	p := object.Property{Flags: object.Enumerable | object.Configurable | object.IsAccessor, Getter: value.Undefined, Setter: value.Undefined}
	if old, ok := o.GetOwnProperty(key); ok && old.IsAccessor() {
		p.Getter, p.Setter = old.Getter, old.Setter
	}
	if getter {
		p.Getter = fn
	} else {
		p.Setter = fn
	}
	o.DefineOwnProperty(key, p)
}

// declareGlobal makes a script's var (or, isFunc, function) binding on
// the global object.
func (rt *Runtime) declareGlobal(key atom.Atom, v value.Value, isFunc bool) *Throw {
	g := rt.Global
	old, exists := g.GetOwnProperty(key)
	if !isFunc {
		if !exists && g.Extensible() {
			g.DefineOwnProperty(key, object.Property{Value: value.Undefined, Flags: object.Writable | object.Enumerable})
		}
		return nil
	}
	switch {
	case !exists || old.Flags&object.Configurable != 0:
		if !exists && !g.Extensible() {
			return rt.typeError("Cannot define global function %s", rt.Atoms.Name(key))
		}
		g.DefineOwnProperty(key, object.Property{Value: v, Flags: object.Writable | object.Enumerable})
	case old.IsAccessor() || old.Flags&(object.Writable|object.Enumerable) != object.Writable|object.Enumerable:
		return rt.typeError("Cannot redefine global function %s", rt.Atoms.Name(key))
	default:
		g.DefineOwnProperty(key, object.Property{Value: v, Flags: old.Flags})
	}
	return nil
}

// newArguments is the arguments object of fr's call (unmapped: its
// elements aren't the parameters).
func (rt *Runtime) newArguments(fr *frame) *object.Object {
	args := rt.stack[fr.base-fr.nargs : fr.base]
	o := object.New(rt.Realm, rt.ObjectProto)
	for i, v := range args {
		o.SetIndex(uint32(i), v)
	}
	o.DefineOwnProperty(rt.atoms.length, object.Property{Value: value.Int(int32(len(args))), Flags: object.Writable | object.Configurable})
	if fr.f.Strict {
		o.DefineOwnProperty(rt.atoms.callee, object.Property{Getter: rt.thrower.Value(), Setter: rt.thrower.Value(), Flags: object.IsAccessor})
	} else {
		o.DefineOwnProperty(rt.atoms.callee, object.Property{Value: fr.fn.Value(), Flags: object.Writable | object.Configurable})
	}
	o.SetHost(argumentsTag{})
	return o
}

// argumentsTag marks an arguments object (for its class name).
type argumentsTag struct{}

// forIn is a for-in loop's iterator: the enumerable string keys of an
// object and its prototypes, each once, skipping those deleted before
// they're reached.
type forIn struct {
	o    *object.Object
	keys []atom.Atom
	i    int
}

func (rt *Runtime) newForIn(v value.Value) value.Value {
	it := &forIn{}
	holder := object.New(rt.Realm, nil)
	holder.SetHost(it)
	if v.IsNullish() {
		return holder.Value()
	}
	o, _ := rt.ToObject(v)
	it.o = o
	seen := map[atom.Atom]bool{}
	for p := o; p != nil; p = p.Proto() {
		for _, k := range p.OwnKeys() {
			if rt.Atoms.IsSymbol(k) || seen[k] {
				continue
			}
			seen[k] = true
			if d, ok := p.GetOwnProperty(k); ok && d.Flags&object.Enumerable != 0 {
				it.keys = append(it.keys, k)
			}
		}
	}
	return holder.Value()
}

func (it *forIn) next(rt *Runtime) (value.Value, bool) {
	for it.i < len(it.keys) {
		k := it.keys[it.i]
		it.i++
		if hasProperty(it.o, k) {
			return rt.keyValue(k), true
		}
	}
	return value.Undefined, false
}
