package interp

import (
	"cmp"
	"errors"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/parser"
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
		has, th := rt.globalHas(key)
		if th != nil {
			return none, -1, th
		}
		if !has {
			if _, ok := rt.glexNames[key]; !ok {
				return strUndefined.Value(), -1, nil
			}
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
		v, th := rt.newForIn(ld(ops[0]))
		return v, -1, th
	case compiler.OpForInNext:
		it := object.Of(ld(ops[0])).Host().(*forIn)
		k, ok, th := it.next(rt)
		if th != nil {
			return none, -1, th
		}
		if !ok {
			return none, int32(ops[1]), nil
		}
		return k, -1, nil
	case compiler.OpThrowConst:
		if ops[0] == 1 {
			return none, -1, rt.typeError("Assignment to using variable.")
		}
		return none, -1, rt.typeError("Assignment to constant variable.")
	case compiler.OpThrowRef:
		switch n := rt.Atoms.Name(f.Names[a]).String(); n {
		case "assignment target":
			return none, -1, rt.referenceError("Invalid left-hand side in assignment")
		case "super":
			return none, -1, rt.referenceError("Unsupported reference to 'super'")
		default:
			return none, -1, rt.referenceError("%s is not defined", n)
		}
	case compiler.OpDefine:
		o := object.Of(ld(ops[0]))
		v := ld(uint32(a))
		setHome(v, o)
		o.DefineOwnProperty(f.Names[ops[1]], object.Property{Value: v, Flags: object.Default})
		return none, -1, nil
	case compiler.OpSetName:
		key, th := rt.ToPropertyKey(ld(ops[0]))
		if th != nil {
			return none, -1, th
		}
		rt.setFnName(fnOfValue(ld(uint32(a))), key, ops[1])
		return none, -1, nil
	case compiler.OpDefineE:
		o := object.Of(ld(ops[0]))
		key, th := rt.ToPropertyKey(ld(ops[1]))
		if th != nil {
			return none, -1, th
		}
		v := ld(uint32(a))
		setHome(v, o)
		o.DefineOwnProperty(key, object.Property{Value: v, Flags: object.Default})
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
		setHome(ld(uint32(a)), o)
		defineAccessorHalf(o, key, ld(uint32(a)), ops[2] == 1)
		return none, -1, nil
	case compiler.OpTailCall:
		return rt.tailCall(fr, a, regs[ops[0]], regs[ops[1]-1], regs[ops[1]:ops[1]+ops[2]])
	case compiler.OpCheckG:
		key := f.Names[ops[0]]
		_, lex := rt.glexNames[key]
		return value.Bool(lex || hasProperty(rt.Global, key)), -1, nil
	case compiler.OpImport:
		return rt.dynamicImport(f, ld(ops[0]), ld(ops[1])), -1, nil
	case compiler.OpGetImport:
		return rt.getImport(f.Mod, int(ops[0]))
	case compiler.OpImportMeta:
		return rt.importMeta(f.Mod), -1, nil
	case compiler.OpToKeyOf:
		// (GetValue's ToObject of the base comes before the key's
		// conversion)
		if b := ld(ops[1]); b.IsNullish() {
			return none, -1, rt.typeError("Cannot read properties of %s", rt.describe(b))
		}
		fallthrough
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
		v := ld(ops[0])
		if v.IsNullish() {
			if th := rt.destructureError(v, f, int(fr.pc)-op.Len()); th != nil {
				return none, -1, th
			}
		}
		o, th := rt.ToObject(v)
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
		if ops[0]&4 != 0 {
			return none, -1, rt.canDeclareGlobal(f.Names[ops[1]], ops[0]&1 != 0, ops[0]&2 != 0)
		}
		return none, -1, rt.declareGlobal(f.Names[ops[1]], ld(uint32(a)), ops[0]&1 != 0, ops[0]&2 != 0)
	case compiler.OpPushWith:
		fr.ctx = newContext(fr.ctx, 1)
		fr.ctx.vals[0] = ld(uint32(a))
		fr.depth++
		return none, -1, nil
	case compiler.OpDynHas:
		c := fr.ctx
		for d := uint32(0); d < ops[1]; d++ {
			c = c.parent
		}
		key := f.Names[ops[0]]
		o := object.Of(c.vals[ops[2]])
		has := false
		if o != nil {
			var th *Throw
			if has, th = rt.hasProperty(o, key); th != nil {
				return none, -1, th
			}
		}
		if has {
			if _, ok := o.Host().(varEnvTag); !ok {
				// (a with's object: not names its Symbol.unscopables blocks)
				u, th := rt.Get(o.Value(), rt.sym.unscopables.Atom())
				if th != nil {
					return none, -1, th
				}
				if isObject(u) {
					b, th := rt.Get(u, key)
					if th != nil {
						return none, -1, th
					}
					if truthy(b) {
						return value.Undefined, -1, nil
					}
				}
			}
			return o.Value(), -1, nil
		}
		return value.Undefined, -1, nil
	case compiler.OpWithBase:
		if o := object.Of(ld(uint32(a))); o != nil {
			if _, ok := o.Host().(varEnvTag); ok {
				return value.Undefined, -1, nil
			}
		}
		return none, -1, nil
	case compiler.OpEval:
		if fnOfValue(ld(ops[0])) != rt.evalFn {
			return none, -1, nil // (a call: the next instruction)
		}
		var src value.Value = value.Undefined
		if ops[2] == ^uint32(0) {
			// (eval(...args): the array's first element)
			if v, ok := object.Of(regs[ops[1]]).GetIndex(0); ok {
				src = v
			}
		} else if ops[2] > 0 {
			src = regs[ops[1]]
		}
		res, th := rt.eval(src, f.EvalSites[ops[4]], fr.ctx, ld(ops[3]))
		return res, int32(ops[5]), th
	case compiler.OpDeclareDyn:
		c := fr.ctx
		for d := uint32(0); d < ops[1]; d++ {
			c = c.parent
		}
		o := object.Of(c.vals[ops[3]])
		if o == nil {
			o = object.New(rt.Realm, nil)
			o.SetHost(varEnvTag{})
			c.vals[ops[3]] = o.Value()
		}
		key := f.Names[ops[0]]
		if _, has := o.GetOwnProperty(key); ops[2] == 1 || !has {
			o.DefineOwnProperty(key, object.Property{Value: ld(uint32(a)), Flags: object.Default})
		}
		return none, -1, nil
	case compiler.OpGetIter:
		it, next, th := rt.getIteratorAs(ld(ops[0]), f, int(fr.pc)-op.Len())
		if th != nil {
			return none, -1, th
		}
		// (JS may have run: the frame afresh, not fr or regs)
		c := &rt.frames[len(rt.frames)-1]
		rt.stack[int(c.base)+int(a)+1] = next
		return it, -1, nil
	case compiler.OpIterNext:
		return rt.iterNextOp(regs[ops[0]], regs[ops[0]+1], ops[0], int32(ops[1]))
	case compiler.OpIterClose:
		if it := ld(uint32(a)); !it.IsUndefined() {
			return none, -1, rt.iterClose(it, ops[0] == 1)
		}
		return none, -1, nil
	case compiler.OpIterRest:
		return rt.iterRest(regs[ops[0]], regs[ops[0]+1], ops[0])
	case compiler.OpObjRest:
		return rt.objRest(ld(ops[0]), regs[ops[1]:ops[1]+ops[2]])
	case compiler.OpRestArgs:
		args := rt.stack[fr.base-fr.nargs : fr.base]
		var vals []value.Value
		if int(ops[0]) < len(args) {
			vals = append(vals, args[ops[0]:]...)
		}
		return rt.NewArray(vals).Value(), -1, nil
	case compiler.OpArrAppend:
		return none, -1, rt.arrAppend(object.Of(regs[a]), ld(ops[0]), ops[1], f, int(fr.pc)-op.Len())
	case compiler.OpCallArr:
		if c := ld(ops[0]); fnOfValue(c) == nil {
			what := "function"
			if ops[2] == 1 {
				what = "constructor"
			}
			return none, -1, rt.typeError("%s is not a %s", cmp.Or(rt.calleeText(f, int(fr.pc)-op.Len()), rt.shownAt(c)), what)
		}
		return rt.callArr(ld(ops[0]), ld(ops[0]+1), object.Of(ld(ops[1])), ops[2] == 1)
	case compiler.OpSuperCallA:
		return rt.superCall(fr, rt.denseValues(object.Of(ld(ops[0]))))
	case compiler.OpCopyData:
		return none, -1, rt.copyData(object.Of(regs[a]), ld(ops[0]), nil)
	case compiler.OpClass:
		return rt.makeClass(fr, a, ops, ld)
	case compiler.OpMethod, compiler.OpMethodE:
		o := object.Of(ld(ops[0]))
		var key atom.Atom
		if op == compiler.OpMethod {
			key = f.Names[ops[1]]
		} else {
			k, th := rt.ToPropertyKey(ld(ops[1]))
			if th != nil {
				return none, -1, th
			}
			key = k
		}
		m := ld(uint32(a))
		fn := fnOfValue(m)
		if fn.alt == nil {
			fn.alt = &fnAlt{}
		}
		fn.alt.home = o
		if ops[2]&8 != 0 {
			return none, -1, nil
		}
		kind := ops[2] & 3
		if ops[2]&4 != 0 {
			rt.setFnName(fn, key, kind)
		}
		if old, ok := o.GetOwnProperty(key); ok && old.Flags&object.Configurable == 0 {
			return none, -1, rt.typeError("Cannot redefine property: %s", rt.keyString(key))
		}
		if kind == 0 {
			o.DefineOwnProperty(key, object.Property{Value: m, Flags: object.Writable | object.Configurable})
		} else {
			defineAccessorHalfFlags(o, key, m, kind == 1, object.Configurable)
		}
		return none, -1, nil
	case compiler.OpSuperCall:
		return rt.superCall(fr, regs[ops[0]:ops[0]+ops[1]])
	case compiler.OpSuperGetA:
		v, k, th := rt.superGetKey(fr, ld(ops[0]), ld(ops[1]))
		if th == nil && int32(ops[0]) >= 0 {
			// (converted once: a compound assignment's set uses it too)
			rt.setReg(ops[0], rt.keyValue(k))
		}
		return v, -1, th
	case compiler.OpInheritHome:
		if h := rt.homeOf(fr); h != nil {
			fn := fnOfValue(regs[a])
			if fn.alt == nil {
				fn.alt = &fnAlt{}
			}
			fn.alt.home = h
		}
		return none, -1, nil
	case compiler.OpPrivName:
		s := rt.Atoms.NewSymbol(atom.StringOf(ld(ops[0])))
		s.Owner = atom.StringOf(ld(ops[1])).String()
		return s.Value(), -1, nil
	case compiler.OpPrivGet:
		v, th := rt.privGet(ld(ops[0]), ld(ops[1]))
		return v, -1, th
	case compiler.OpPrivSet:
		return none, -1, rt.privSet(ld(ops[0]), ld(ops[1]), ld(uint32(a)))
	case compiler.OpPrivIn:
		v, th := rt.privIn(ld(ops[0]), ld(ops[1]))
		return v, -1, th
	case compiler.OpPrivAdd:
		e := object.PrivateElement{Name: atom.SymbolOf(ld(ops[0])), Kind: uint8(ops[3]), Value: ld(ops[1])}
		if e.Kind == object.PrivateAccessor {
			e.Value, e.Get, e.Set = value.Undefined, ld(ops[1]), ld(ops[2])
		}
		return none, -1, rt.privAdd(ld(uint32(a)), e)
	case compiler.OpDefField:
		return none, -1, rt.defineField(ld(uint32(a)), ld(ops[0]), ld(ops[1]))
	case compiler.OpClassInit:
		return none, -1, rt.classInit(ld(uint32(a)), ld(ops[0]), ld(ops[1]), ops[2])
	case compiler.OpInitFields:
		return none, -1, rt.initFields(fr.fn, fr.this)
	case compiler.OpGetAsyncIter:
		it, next, th := rt.getAsyncIterator(ld(ops[0]))
		if th != nil {
			return none, -1, th
		}
		rt.setReg(uint32(a)+1, next)
		return it, -1, nil
	case compiler.OpAsyncNext:
		v, th := rt.Call(regs[ops[0]+1], regs[ops[0]], nil)
		return v, -1, th
	case compiler.OpIterResult:
		return rt.iterResultOp(ld(uint32(a)), ops[0], int32(ops[1]), ops[2] == 1)
	case compiler.OpUsing:
		return none, -1, rt.usingOp(ld(uint32(a)), regs[ops[0]], ops[0], ops[1] == 1)
	case compiler.OpDispose:
		b := ops[0]
		v, pending, th := rt.disposeOp(b, regs[b], regs[b+1], regs[b+2])
		if !pending {
			return none, int32(ops[1]), th
		}
		return v, -1, th
	case compiler.OpDisposeErr:
		b := ops[0]
		rt.disposeErrOp(b, ld(uint32(a)), regs[b+1], regs[b+2])
		return none, -1, nil
	case compiler.OpAsyncClose:
		return rt.asyncCloseOp(ld(ops[0]), ops[1] == 1, int32(ops[2]))
	case compiler.OpCheckObj:
		if v := ld(uint32(a)); !isObject(v) {
			return none, -1, rt.typeError("Iterator result %s is not an object", rt.describe(v))
		}
		return none, -1, nil
	case compiler.OpDelegateA:
		return rt.delegateAsync(regs[ops[0]], regs[ops[0]+1], regs[ops[1]].AsInt(), ld(ops[2]), int32(ops[3]), int32(ops[4]))
	case compiler.OpTypeError:
		if ops[0] == 1 {
			return none, -1, rt.syntaxError("%s", atom.StringOf(ld(uint32(a))).String())
		}
		return none, -1, rt.typeError("%s", atom.StringOf(ld(uint32(a))).String())
	case compiler.OpSuperCallArrow:
		return rt.superCallArrow(fnOfValue(ld(ops[1])), object.Of(ld(ops[2])), rt.denseValues(object.Of(ld(ops[0]))))
	case compiler.OpSuperSet:
		home := rt.homeOf(fr)
		if home == nil {
			return none, -1, rt.typeError("'super' keyword unexpected here")
		}
		// (PutValue: ToObject of the base, then the key)
		proto := home.Proto()
		if proto == nil {
			return none, -1, rt.typeError("Cannot set properties of null")
		}
		k, th := rt.ToPropertyKey(ld(ops[0]))
		if th != nil {
			return none, -1, th
		}
		return none, -1, rt.setWithReceiver(proto, k, ld(uint32(a)), ld(ops[1]), f.Strict)
	case compiler.OpRegExp:
		return rt.newRegExpLiteral(f.RegExps[ops[0]]), -1, nil
	case compiler.OpTemplate:
		return rt.templateObject(f.Templates[ops[0]]), -1, nil
	case compiler.OpAsyncInit:
		return rt.asyncInit(fr, a), -1, nil
	case compiler.OpGenInit:
		return rt.genInit(fr, a), -1, nil
	case compiler.OpYield:
		rt.genSuspend(fr, regs[ops[1]], uint8(ops[0]))
		return none, -1, nil
	case compiler.OpResume:
		g := genOf(regs[ops[1]])
		rt.setReg(ops[0], value.Int(g.mode))
		return g.sent, -1, nil
	case compiler.OpDelegate:
		return rt.delegate(regs[ops[0]], regs[ops[0]+1], regs[ops[1]].AsInt(), ld(ops[2]), int32(ops[3]))
	case compiler.OpDerivedRet:
		return rt.derivedRet(fr, ld(ops[0]))
	case compiler.OpThisD:
		if fr.flags&frThisBound == 0 {
			return none, -1, rt.referenceError("Must call super constructor in derived class before accessing 'this' or returning from derived constructor")
		}
		return fr.this, -1, nil
	case compiler.OpSuperGet, compiler.OpSuperGetE:
		if op == compiler.OpSuperGet {
			return rt.superGet(fr, f.Names[ops[0]])
		}
		if fr.flags&frDerived != 0 && fr.flags&frThisBound == 0 {
			return rt.superGet(fr, 0) // (its ReferenceError)
		}
		v, _, th := rt.superGetKey(fr, ld(ops[0]), fr.this)
		return v, -1, th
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
	defineAccessorHalfFlags(o, key, fn, getter, object.Enumerable|object.Configurable)
}

func defineAccessorHalfFlags(o *object.Object, key atom.Atom, fn value.Value, getter bool, flags object.Flags) {
	p := object.Property{Flags: flags | object.IsAccessor, Getter: value.Undefined, Setter: value.Undefined}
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
// canDeclareGlobal is declareGlobal's checks alone: CanDeclareGlobalVar
// or CanDeclareGlobalFunction, and (an eval's) no global let.
func (rt *Runtime) canDeclareGlobal(key atom.Atom, isFunc, deletable bool) *Throw {
	g := rt.Global
	if deletable {
		if _, ok := rt.glexNames[key]; ok {
			return rt.syntaxError("Identifier '%s' has already been declared", rt.Atoms.Name(key))
		}
	}
	old, exists := g.GetOwnProperty(key)
	switch {
	case !exists && !g.Extensible():
		if isFunc {
			return rt.typeError("Cannot define global function %s", rt.Atoms.Name(key))
		}
		return rt.typeError("Cannot declare global variable %s", rt.Atoms.Name(key))
	case isFunc && exists && old.Flags&object.Configurable == 0 &&
		(old.IsAccessor() || old.Flags&(object.Writable|object.Enumerable) != object.Writable|object.Enumerable):
		return rt.typeError("Cannot redefine global function %s", rt.Atoms.Name(key))
	}
	return nil
}

func (rt *Runtime) declareGlobal(key atom.Atom, v value.Value, isFunc, deletable bool) *Throw {
	g := rt.Global
	old, exists := g.GetOwnProperty(key)
	flags := object.Writable | object.Enumerable
	if deletable {
		flags |= object.Configurable
	}
	if deletable {
		if _, ok := rt.glexNames[key]; ok {
			// (an eval's var or function and a global let)
			return rt.syntaxError("Identifier '%s' has already been declared", rt.Atoms.Name(key))
		}
	}
	if !isFunc {
		if !exists {
			if !g.Extensible() {
				return rt.typeError("Cannot declare global variable %s", rt.Atoms.Name(key))
			}
			g.DefineOwnProperty(key, object.Property{Value: value.Undefined, Flags: flags})
		}
		return nil
	}
	switch {
	case !exists || old.Flags&object.Configurable != 0:
		if !exists && !g.Extensible() {
			return rt.typeError("Cannot define global function %s", rt.Atoms.Name(key))
		}
		g.DefineOwnProperty(key, object.Property{Value: v, Flags: flags})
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
	if fr.f.Strict || fr.f.ArgMap == nil {
		return object.NewArguments(rt.argShape(true), [3]value.Value{value.Int(int32(len(args))), rt.throwerSlot, rt.arrayValues.Value()}, args)
	}
	if n := min(len(args), len(fr.f.ArgMap)); n > 0 {
		return object.NewClassedArguments(rt.argShape(false), [3]value.Value{value.Int(int32(len(args))), fr.fn.Value(), rt.arrayValues.Value()}, args,
			mappedArgsClass, &mappedArgs{ctx: fr.ctx, slots: fr.f.ArgMap[:n]})
	}
	return rt.sloppyArguments(fr, args)
}

// sloppyArguments is an arguments object with a callee, not mapped (yet).
func (rt *Runtime) sloppyArguments(fr *frame, args []value.Value) *object.Object {
	return object.NewArguments(rt.argShape(false), [3]value.Value{value.Int(int32(len(args))), fr.fn.Value(), rt.arrayValues.Value()}, args)
}

// argShape is the shape of arguments objects: strict ones' callee throws.
func (rt *Runtime) argShape(strict bool) *object.Shape {
	i := 0
	if strict {
		i = 1
	}
	if s := rt.argShapes[i]; s != nil {
		return s
	}
	callee := object.Writable | object.Configurable
	if strict {
		callee = object.IsAccessor
		rt.throwerSlot = object.NewAccessor(rt.thrower.Value(), rt.thrower.Value())
	}
	s := rt.Realm.RootShape(rt.ObjectProto).WithProperty(rt.atoms.length, object.Writable|object.Configurable).
		WithProperty(rt.atoms.callee, callee).WithProperty(rt.sym.iterator.Atom(), object.Writable|object.Configurable)
	rt.argShapes[i] = s
	return s
}

// mappedArgs is a sloppy function's arguments object's link to its
// parameters: element i is the context slot slots[i] while that's not
// -1 (deleting it, or making it an accessor or read-only, ends that).
type mappedArgs struct {
	ctx   *Context
	slots []int32 // (the function's, till one's unmapped)
	own   bool
}

func (m *mappedArgs) slot(o *object.Object, key atom.Atom) int32 {
	if i, ok := o.Realm().Atoms.ArrayIndex(key); ok && int(i) < len(m.slots) {
		return m.slots[i]
	}
	return -1
}

func (m *mappedArgs) unmap(o *object.Object, key atom.Atom) {
	if i, ok := o.Realm().Atoms.ArrayIndex(key); ok && int(i) < len(m.slots) {
		if !m.own {
			m.slots, m.own = append([]int32(nil), m.slots...), true
		}
		m.slots[i] = -1
	}
}

var mappedArgsClass = &object.Class{
	Name: "Arguments",
	GetOwnProperty: func(o *object.Object, key atom.Atom) (object.Property, bool) {
		p, ok := o.OrdinaryGetOwnProperty(key)
		m := o.Host().(*mappedArgs)
		if s := m.slot(o, key); ok && s >= 0 {
			p.Value = m.ctx.vals[s]
		}
		return p, ok
	},
	GetIndex: func(o *object.Object, i uint32) (value.Value, bool) {
		if m := o.Host().(*mappedArgs); int(i) < len(m.slots) && m.slots[i] >= 0 {
			return m.ctx.vals[m.slots[i]], true
		}
		return o.OwnElement(i)
	},
	DefineOwnProperty: func(o *object.Object, key atom.Atom, p object.Property) bool {
		if !o.OrdinaryDefineOwnProperty(key, p) {
			return false
		}
		m := o.Host().(*mappedArgs)
		if s := m.slot(o, key); s >= 0 {
			if p.IsAccessor() {
				m.unmap(o, key)
			} else {
				m.ctx.vals[s] = p.Value
				if p.Flags&object.Writable == 0 {
					m.unmap(o, key)
				}
			}
		}
		return true
	},
	Delete: func(o *object.Object, key atom.Atom) bool {
		if !o.OrdinaryDelete(key) {
			return false
		}
		o.Host().(*mappedArgs).unmap(o, key)
		return true
	},
}

// forIn is a for-in loop's iterator: the enumerable string keys of an
// object and its prototypes, each once, skipping those deleted before
// they're reached.
type forIn struct {
	o    *object.Object
	keys []atom.Atom // (shared with o's shape's cache: not to be changed)
	i    int
	// shape and epoch are o's at the start, when its chain is plain:
	// while they're the same, no key's been deleted.
	shape *object.Shape
	epoch uint32
}

func (rt *Runtime) newForIn(v value.Value) (value.Value, *Throw) {
	it := &forIn{}
	holder := object.New(rt.Realm, nil)
	holder.SetHost(it)
	if v.IsNullish() {
		return holder.Value(), nil
	}
	o, _ := rt.ToObject(v)
	it.o = o
	epoch := o.Realm().Epoch()
	if keys, ok := o.ForInKeys(); ok {
		it.keys, it.shape, it.epoch = keys, o.Shape(), epoch
		return holder.Value(), nil
	}
	seen := map[atom.Atom]bool{}
	for p := o; p != nil; {
		keys, th := rt.ownKeys(p)
		if th != nil {
			return value.Undefined, th
		}
		for _, k := range keys {
			if rt.Atoms.IsSymbol(k) || seen[k] {
				continue
			}
			seen[k] = true
			d, ok, th := rt.getOwnProperty(p, k)
			if th != nil {
				return value.Undefined, th
			}
			if ok && d.Flags&object.Enumerable != 0 {
				it.keys = append(it.keys, k)
			}
		}
		if p, th = rt.getPrototypeOf(p); th != nil {
			return value.Undefined, th
		}
	}
	o.SetForInKeys(it.keys, epoch)
	if _, ok := o.ForInKeys(); ok {
		it.shape, it.epoch = o.Shape(), epoch
	}
	return holder.Value(), nil
}

func (it *forIn) next(rt *Runtime) (value.Value, bool, *Throw) {
	for it.i < len(it.keys) {
		k := it.keys[it.i]
		it.i++
		if it.shape != nil && it.o.ForInUnchanged(it.shape, it.epoch) {
			return rt.keyValue(k), true, nil
		}
		has, th := rt.hasProperty(it.o, k)
		if th != nil {
			return value.Undefined, false, th
		}
		if has {
			return rt.keyValue(k), true, nil
		}
	}
	return value.Undefined, false, nil
}

// varEnvTag marks a function's object for the vars a sloppy eval in it
// declares.
type varEnvTag struct{}

// eval runs eval code: src if it's a string (else it's the result),
// for a direct eval at site with the caller's context ctx and this, or
// (site nil) an indirect one.
func (rt *Runtime) eval(src value.Value, site *compiler.EvalSite, ctx *Context, this value.Value) (value.Value, *Throw) {
	s, trusted := atom.StringOf(src), false
	if s == nil && rt.codeOf != nil && isObject(src) {
		if t, ok := rt.codeOf(object.Of(src)); ok {
			s, trusted = atom.New(t), true
		}
	}
	if s == nil {
		return src, nil
	}
	if th := rt.canCompile(s.String(), false, trusted); th != nil {
		return value.Undefined, th
	}
	f, err := compiler.CompileEval(rt.Atoms, rt, s.String(), site)
	if err == nil {
		rt.tagRealm(f)
		compiler.SetModule(f, site)
		if f.File != nil {
			f.File.SetOrigin(rt.evalOrigin())
			f.File.Host = rt.ActiveHost()
		}
	}
	if err != nil {
		return value.Undefined, rt.compileError(err)
	}
	fn := rt.newClosure(f, ctx)
	if f.SuperHome && len(rt.frames) > 0 {
		if h := rt.homeOf(&rt.frames[len(rt.frames)-1]); h != nil {
			fn.alt = &fnAlt{home: h}
		}
	}
	return rt.callFn(fn, this, nil)
}

// SetCompileGuard sets HostEnsureCanCompileStrings: f says whether eval
// and the Function constructors may compile code from strings (its
// error, an EvalError's message, when not); function: src is a Function
// constructor's; trusted: it's all from objects SetCodeOf knows.
func (rt *Runtime) SetCompileGuard(f func(src string, function, trusted bool) error) {
	rt.compileGuard = f
}

// SetCodeOf sets HostGetCodeForEval: f gives the code an object eval is
// given stands for (a TrustedScript), if it does.
func (rt *Runtime) SetCodeOf(f func(o *object.Object) (string, bool)) { rt.codeOf = f }

// canCompile is the guard's say on compiling src: an EvalError if not.
func (rt *Runtime) canCompile(src string, function, trusted bool) *Throw {
	if rt.compileGuard == nil {
		return nil
	}
	if err := rt.compileGuard(src, function, trusted); err != nil {
		return rt.throwError("EvalError", "%s", err.Error())
	}
	return nil
}

// compileError is a SyntaxError for code that didn't compile: its
// message the parser's or compiler's alone, as V8's is (no place, no
// count of the errors after the first).
func (rt *Runtime) compileError(err error) *Throw {
	var se *compiler.SyntaxError
	var pl parser.ErrorList
	var pe *parser.Error
	switch {
	case errors.As(err, &se):
		return rt.syntaxError("%s", se.Msg)
	case errors.As(err, &pl) && len(pl) > 0:
		return rt.syntaxError("%s", pl[0].Message)
	case errors.As(err, &pe):
		return rt.syntaxError("%s", pe.Message)
	}
	return rt.syntaxError("%s", strings.TrimPrefix(err.Error(), "SyntaxError: "))
}

// setHome makes o the home object of v if it's a method (for super).
func setHome(v value.Value, o *object.Object) {
	fn := fnOfValue(v)
	if fn == nil || fn.code == nil || !fn.code.Method || fn.code.Arrow {
		return
	}
	if fn.alt == nil {
		fn.alt = &fnAlt{}
	}
	fn.alt.home = o
}

// setFnName is SetFunctionName: fn's name from a property key (kind 1:
// a getter's, 2: a setter's).
func (rt *Runtime) setFnName(fn *Function, key atom.Atom, kind uint32) {
	if fn == nil {
		return
	}
	name := rt.keyString(key)
	if s := rt.Atoms.Symbol(key); s != nil {
		name = atom.Empty
		if s.Description != nil {
			name = atom.Concat(atom.Concat(atom.New("["), s.Description), atom.New("]"))
		}
	}
	switch kind {
	case 1:
		name = atom.Concat(atom.New("get "), name)
	case 2:
		name = atom.Concat(atom.New("set "), name)
	}
	fn.DefineOwnProperty(rt.atoms.name, object.Property{Value: name.Value(), Flags: object.Configurable})
}
