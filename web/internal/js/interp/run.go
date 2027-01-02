package interp

import (
	"cmp"
	"math"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// runPad does nothing: it's here, just before run, to move run 32 bytes
// (a function's alignment), so its loop's at 32 mod 64. At 0 mod 64 the
// same code runs ~10% slower on Zen 4, from layout alone; the benchmark
// (bench) reports where run is. As other code changes, this may need
// taking out or putting back.
//
//go:noinline
func runPad() {}

// run runs the top frame till the frame at entry returns or throws.
//
// The loop keeps the top frame's state in locals. Anything that can run
// JS (a getter, valueOf, a call) can grow the stack or the frames, so
// after one the loop stores the result through rt.stack and reloads
// ("store"), never through regs or fr.
func (rt *Runtime) run(entry int) (value.Value, *Throw) {
	var (
		th  *Throw
		res value.Value
		dst int32
	)
	edges := 1024 // back edges until the next interrupt check
outer:
	for {
		fr := &rt.frames[len(rt.frames)-1]
		f := fr.f
		code := f.Code
		consts := f.Consts
		base := int(fr.base)
		regs := rt.stack[base : base+f.NRegs : base+f.NRegs]
		ctx := fr.ctx
		pc := int(fr.pc)
		ld := func(x uint32) value.Value {
			if i := int32(x); i >= 0 {
				return regs[i]
			}
			return consts[-1-int32(x)]
		}
		for {
			w := code[pc]
			a := int32(w) >> 8
			switch compiler.Op(w) {
			case compiler.OpMov:
				regs[a] = ld(code[pc+1])
				pc += 2
			case compiler.OpAdd:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() {
					if r := int64(x.AsInt()) + int64(y.AsInt()); r == int64(int32(r)) {
						regs[a] = value.Int(int32(r))
						continue
					}
				}
				if x.IsFloat() && y.IsFloat() {
					regs[a] = value.Float(x.AsFloat() + y.AsFloat())
					continue
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Add(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.Add(x, y)
				dst = a
				goto store
			case compiler.OpSub:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() {
					if r := int64(x.AsInt()) - int64(y.AsInt()); r == int64(int32(r)) {
						regs[a] = value.Int(int32(r))
						continue
					}
				}
				if x.IsFloat() && y.IsFloat() {
					regs[a] = value.Float(x.AsFloat() - y.AsFloat())
					continue
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Sub(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpSub, x, y)
				dst = a
				goto store
			case compiler.OpMul:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() {
					if r := int64(x.AsInt()) * int64(y.AsInt()); r == int64(int32(r)) && (r != 0 || x.AsInt()|y.AsInt() >= 0) {
						regs[a] = value.Int(int32(r))
						continue
					}
				}
				if x.IsFloat() && y.IsFloat() {
					regs[a] = value.Float(x.AsFloat() * y.AsFloat())
					continue
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Mul(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpMul, x, y)
				dst = a
				goto store
			case compiler.OpDiv:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Div(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpDiv, x, y)
				dst = a
				goto store
			case compiler.OpMod:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() && x.AsInt() >= 0 && y.AsInt() > 0 {
					regs[a] = value.Int(x.AsInt() % y.AsInt())
					continue
				}
				if y.IsInt() && y.AsInt() > 0 && x.IsFloat() {
					// (a whole, non-negative float: an integer product
					// that overflowed int32)
					if xf := x.AsFloat(); xf > 0 && xf < 1<<53 && float64(int64(xf)) == xf {
						regs[a] = value.Int(int32(int64(xf) % int64(y.AsInt())))
						continue
					}
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Mod(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpMod, x, y)
				dst = a
				goto store
			case compiler.OpExp:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Exp(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpExp, x, y)
				dst = a
				goto store
			case compiler.OpBitAnd:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() {
					regs[a] = value.Int(x.AsInt() & y.AsInt())
					continue
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.And(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpBitAnd, x, y)
				dst = a
				goto store
			case compiler.OpBitOr:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() {
					regs[a] = value.Int(x.AsInt() | y.AsInt())
					continue
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Or(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpBitOr, x, y)
				dst = a
				goto store
			case compiler.OpBitXor:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() {
					regs[a] = value.Int(x.AsInt() ^ y.AsInt())
					continue
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Xor(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpBitXor, x, y)
				dst = a
				goto store
			case compiler.OpShl:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() {
					regs[a] = value.Int(x.AsInt() << (uint32(y.AsInt()) & 31))
					continue
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Shl(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpShl, x, y)
				dst = a
				goto store
			case compiler.OpSar:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsInt() && y.IsInt() {
					regs[a] = value.Int(x.AsInt() >> (uint32(y.AsInt()) & 31))
					continue
				}
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Shr(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpSar, x, y)
				dst = a
				goto store
			case compiler.OpShr:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.UShr(x, y)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.arithSlow(compiler.OpShr, x, y)
				dst = a
				goto store
			case compiler.OpLt, compiler.OpLe, compiler.OpGt, compiler.OpGe:
				op := compiler.Op(w)
				x, y := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if x.IsNumber() && y.IsNumber() {
					regs[a] = value.Bool(numCompare(op, x, y))
					continue
				}
				fr.pc = int32(pc)
				var r bool
				r, th = rt.compare(op, x, y)
				res, dst = value.Bool(r), a
				goto store
			case compiler.OpSeq:
				regs[a] = value.Bool(atom.StrictEquals(ld(code[pc+1]), ld(code[pc+2])))
				pc += 3
			case compiler.OpSne:
				regs[a] = value.Bool(!atom.StrictEquals(ld(code[pc+1]), ld(code[pc+2])))
				pc += 3
			case compiler.OpEq, compiler.OpNe:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				ne := compiler.Op(w) == compiler.OpNe
				pc += 3
				fr.pc = int32(pc)
				var r bool
				r, th = rt.LooseEquals(x, y)
				res, dst = value.Bool(r != ne), a
				goto store
			case compiler.OpNot:
				regs[a] = value.Bool(!truthy(ld(code[pc+1])))
				pc += 2
			case compiler.OpInc:
				x := ld(code[pc+1])
				pc += 2
				if x.IsInt() && x.AsInt() != math.MaxInt32 {
					regs[a] = value.Int(x.AsInt() + 1)
					continue
				}
				if x.IsNumber() {
					regs[a] = unary(compiler.OpInc, x)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.unarySlow(compiler.OpInc, x)
				dst = a
				goto store
			case compiler.OpDec:
				x := ld(code[pc+1])
				pc += 2
				if x.IsInt() && x.AsInt() != math.MinInt32 {
					regs[a] = value.Int(x.AsInt() - 1)
					continue
				}
				if x.IsNumber() {
					regs[a] = unary(compiler.OpDec, x)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.unarySlow(compiler.OpDec, x)
				dst = a
				goto store
			case compiler.OpNeg, compiler.OpPlus, compiler.OpBitNot:
				op := compiler.Op(w)
				x := ld(code[pc+1])
				pc += 2
				if x.IsNumber() {
					regs[a] = unary(op, x)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.unarySlow(op, x)
				dst = a
				goto store
			case compiler.OpJmp:
				pc = int(a)
			case compiler.OpLoop:
				pc = int(a)
				if edges--; edges == 0 && rt.checkInterrupt(&edges) {
					fr.pc = int32(pc) + 1
					th = rt.interruptThrow()
					goto throw
				}
			case compiler.OpJf:
				if !truthy(ld(code[pc+1])) {
					pc = int(a)
					continue
				}
				pc += 2
			case compiler.OpJt:
				if truthy(ld(code[pc+1])) {
					pc = int(a)
					continue
				}
				pc += 2
			case compiler.OpJnlt, compiler.OpJnle, compiler.OpJngt, compiler.OpJnge:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				var t bool
				if x.IsInt() && y.IsInt() {
					i, j := x.AsInt(), y.AsInt()
					switch compiler.Op(w) {
					case compiler.OpJnlt:
						t = i < j
					case compiler.OpJnle:
						t = i <= j
					case compiler.OpJngt:
						t = i > j
					default:
						t = i >= j
					}
				} else if x.IsNumber() && y.IsNumber() {
					t = numCompare(compiler.Op(w)-compiler.OpJnlt+compiler.OpLt, x, y)
				} else {
					fr.pc = int32(pc + 3)
					t, th = rt.compare(compiler.Op(w)-compiler.OpJnlt+compiler.OpLt, x, y)
					if th != nil {
						goto throw
					}
					if !t {
						rt.frames[len(rt.frames)-1].pc = a
					} else {
						rt.frames[len(rt.frames)-1].pc = int32(pc + 3)
					}
					continue outer
				}
				if !t {
					pc = int(a)
					continue
				}
				pc += 3
			case compiler.OpLoopLt, compiler.OpLoopLe, compiler.OpLoopGt, compiler.OpLoopGe:
				x, y := ld(code[pc+1]), ld(code[pc+2])
				var t bool
				if x.IsInt() && y.IsInt() {
					i, j := x.AsInt(), y.AsInt()
					switch compiler.Op(w) {
					case compiler.OpLoopLt:
						t = i < j
					case compiler.OpLoopLe:
						t = i <= j
					case compiler.OpLoopGt:
						t = i > j
					default:
						t = i >= j
					}
				} else if x.IsNumber() && y.IsNumber() {
					t = numCompare(compiler.Op(w)-compiler.OpLoopLt+compiler.OpLt, x, y)
				} else {
					fr.pc = int32(pc + 3)
					t, th = rt.compare(compiler.Op(w)-compiler.OpLoopLt+compiler.OpLt, x, y)
					if th != nil {
						goto throw
					}
					if t {
						rt.frames[len(rt.frames)-1].pc = a
					}
					continue outer
				}
				if !t {
					pc += 3
					continue
				}
				pc = int(a)
				if edges--; edges == 0 && rt.checkInterrupt(&edges) {
					fr.pc = int32(pc) + 1
					th = rt.interruptThrow()
					goto throw
				}
			case compiler.OpJnseq:
				if !atom.StrictEquals(ld(code[pc+1]), ld(code[pc+2])) {
					pc = int(a)
					continue
				}
				pc += 3
			case compiler.OpJseq:
				if atom.StrictEquals(ld(code[pc+1]), ld(code[pc+2])) {
					pc = int(a)
					continue
				}
				pc += 3
			case compiler.OpJnullish:
				if ld(code[pc+1]).IsNullish() {
					pc = int(a)
					continue
				}
				pc += 2
			case compiler.OpJnotNullish:
				if !ld(code[pc+1]).IsNullish() {
					pc = int(a)
					continue
				}
				pc += 2
			case compiler.OpGetCtx:
				c := ctx
				for d := code[pc+2]; d > 0; d-- {
					c = c.parent
				}
				regs[a] = c.vals[code[pc+1]]
				pc += 3
			case compiler.OpSetCtx:
				c := ctx
				for d := code[pc+2]; d > 0; d-- {
					c = c.parent
				}
				c.vals[code[pc+1]] = ld(uint32(a))
				pc += 3
			case compiler.OpCheck:
				if regs[a].IsHole() {
					pc += 2
					fr.pc = int32(pc)
					th = rt.referenceError("Cannot access '%s' before initialization", rt.Atoms.Name(f.Names[code[pc-1]]))
					goto throw
				}
				pc += 2
			case compiler.OpGetG:
				ic := &f.ICs[code[pc+2]]
				if v, ok := ic.OwnHit(rt.Global); ok {
					regs[a] = v
					pc += 3
					continue
				}
				if v, ok := ic.Get(rt.Global, f.Names[code[pc+1]]); ok && v.HeapKind() != value.KindAccessor {
					regs[a] = v
					pc += 3
					continue
				}
				pc += 3
				fr.pc = int32(pc)
				res, th = rt.getGlobal(f.Names[code[pc-2]])
				dst = a
				goto store
			case compiler.OpSetG:
				pc += 3
				fr.pc = int32(pc)
				th = rt.setGlobal(f.Names[code[pc-2]], ld(uint32(a)), &f.ICs[code[pc-1]], f.Strict)
				if th != nil {
					goto throw
				}
				continue outer
			case compiler.OpGetGL:
				v := rt.glex[code[pc+1]]
				pc += 3
				if v.IsHole() {
					fr.pc = int32(pc)
					th = rt.referenceError("Cannot access '%s' before initialization", rt.Atoms.Name(f.Names[code[pc-1]]))
					goto throw
				}
				regs[a] = v
			case compiler.OpSetGL:
				cell := code[pc+1]
				pc += 3
				if rt.glex[cell].IsHole() {
					fr.pc = int32(pc)
					th = rt.referenceError("Cannot access '%s' before initialization", rt.Atoms.Name(f.Names[code[pc-1]]))
					goto throw
				}
				if rt.glexConst[cell] {
					fr.pc = int32(pc)
					th = rt.typeError("Assignment to constant variable.")
					goto throw
				}
				rt.glex[cell] = ld(uint32(a))
			case compiler.OpGetP:
				ov := ld(code[pc+1])
				key := f.Names[code[pc+2]]
				ic := &f.ICs[code[pc+3]]
				pc += 4
				if o := object.Of(ov); o != nil {
					if v, ok := ic.OwnHit(o); ok {
						regs[a] = v
						continue
					}
					v, ok := ic.Get(o, key)
					if !ok || v.HeapKind() != value.KindAccessor {
						if v.IsHole() { // (never stored; but be safe)
							v = value.Undefined
						}
						regs[a] = v
						continue
					}
					fr.pc = int32(pc)
					// A getter that's a JS function runs in this loop, as
					// a call does: its result comes back to regs[a].
					if acc := object.AccessorOf(v); acc.Proxy == nil {
						if g := fnOfValue(acc.Get); g != nil && g.code != nil {
							if th = rt.enter(g, ov, nil, base+f.NRegs, a, 0); th != nil {
								goto throw
							}
							continue outer
						}
					}
					res, th = rt.callGetter(v, ov, key)
					dst = a
					goto store
				}
				fr.pc = int32(pc)
				res, th = rt.getPrimitive(ov, key)
				dst = a
				goto store
			case compiler.OpSetP:
				v := ld(uint32(a))
				ov := ld(code[pc+1])
				key := f.Names[code[pc+2]]
				ic := &f.ICs[code[pc+3]]
				pc += 4
				if o := object.Of(ov); o != nil {
					r, acc := ic.Set(o, key, v)
					if r == object.SetDone {
						continue
					}
					fr.pc = int32(pc)
					// So does a setter (its result dropped).
					if r == object.SetCallSetter && acc.Proxy == nil {
						if sf := fnOfValue(acc.Set); sf != nil && sf.code != nil {
							rt.arg1[0] = v // (enter copies it)
							th = rt.enter(sf, ov, rt.arg1[:], base+f.NRegs, -1, 0)
							rt.arg1[0] = value.Undefined
							if th != nil {
								goto throw
							}
							continue outer
						}
					}
					th = rt.setFailed(o, ov, key, v, r, acc, f.Strict)
					if th != nil {
						goto throw
					}
					continue outer
				}
				fr.pc = int32(pc)
				th = rt.setPrimitive(ov, key, v, f.Strict)
				if th != nil {
					goto throw
				}
				continue outer
			case compiler.OpGetE:
				ov, k := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if o := object.Of(ov); o != nil && k.IsInt() && k.AsInt() >= 0 {
					if o.Classed() {
						if v, ok := taGetAt(o, int(k.AsInt())); ok {
							regs[a] = v
							continue
						}
					}
					if v, ok := o.GetIndex(uint32(k.AsInt())); ok && v.HeapKind() != value.KindAccessor {
						regs[a] = v
						continue
					}
				}
				fr.pc = int32(pc)
				res, th = rt.GetElem(ov, k)
				dst = a
				goto store
			case compiler.OpSetE:
				v := ld(uint32(a))
				ov, k := ld(code[pc+1]), ld(code[pc+2])
				pc += 3
				if o := object.Of(ov); o != nil && k.IsInt() && k.AsInt() >= 0 {
					if o.Classed() {
						if taPutAt(o, int(k.AsInt()), v) {
							continue
						}
					} else if o.PutIndex(uint32(k.AsInt()), v) {
						continue
					}
				}
				fr.pc = int32(pc)
				th = rt.SetElem(ov, k, v, f.Strict)
				if th != nil {
					goto throw
				}
				continue outer
			case compiler.OpCall, compiler.OpNew:
				calleeV := regs[code[pc+1]]
				argBase, argc := code[pc+2], code[pc+3]
				isNew := compiler.Op(w) == compiler.OpNew
				pc += 4
				fr.pc = int32(pc)
				callee := fnOfValue(calleeV)
				if callee == nil {
					name := cmp.Or(rt.calleeText(f, pc-4), rt.typeName(calleeV))
					if isNew {
						th = rt.typeError("%s is not a constructor", name)
					} else {
						th = rt.typeError("%s is not a function", name)
					}
					goto throw
				}
				args := regs[argBase : argBase+argc]
				if callee.code != nil && !isNew {
					if th = rt.enter(callee, regs[argBase-1], args, base+f.NRegs, a, 0); th != nil {
						goto throw
					}
					continue outer
				}
				if callee.alt != nil && callee.alt.native != nil && !isNew && rt.nativeDepth < maxFrames && callee.alt.realm == rt.realmID {
					// A native: when it ran no JS that moved the stack or the
					// frames, its result goes straight in and this loop goes on.
					stack0, frames0 := &rt.stack[0], &rt.frames[0]
					rt.nativeDepth++
					// (the frame's marked as in the native it calls, for
					// errors' stacks: its call instruction says which)
					fi := len(rt.frames) - 1
					fr.flags |= frInNative
					res, th = callee.alt.native(rt, regs[argBase-1], args)
					rt.frames[fi].flags &^= frInNative
					rt.nativeDepth--
					if th == nil && atomic.LoadUint32(&rt.interrupted)&1 != 0 {
						// Stopped while in the native (a long layout, say):
						// here, not at a loop the script may never reach.
						th = rt.interruptThrow()
						goto throw
					}
					if th == nil && &rt.stack[0] == stack0 && &rt.frames[0] == frames0 {
						regs[a] = res
						continue
					}
					dst = a
					goto store
				}
				if isNew {
					if !callee.IsConstructor() {
						th = rt.typeError("%s is not a constructor", cmp.Or(rt.calleeText(f, pc-4), rt.typeName(calleeV)))
						goto throw
					}
					if callee.code != nil {
						var this value.Value
						if this, th = rt.newThis(callee); th != nil {
							goto throw
						}
						// (the getter of prototype may have grown the stack)
						args := rt.stack[base+int(argBase) : base+int(argBase+argc)]
						if th = rt.enter(callee, this, args, base+f.NRegs, a, frConstruct); th != nil {
							goto throw
						}
						continue outer
					}
					res, th = rt.construct(callee, args, &callee.Object)
				} else {
					res, th = rt.callFn(callee, regs[argBase-1], args)
				}
				dst = a
				goto store
			case compiler.OpRet:
				v := ld(uint32(a))
				if fr.flags&frConstruct != 0 && !isObject(v) { // (a derived class's constructor's checked already)
					v = fr.this
				}
				ret := fr.ret
				rt.frames = rt.frames[:len(rt.frames)-1]
				if len(rt.frames) == entry {
					return v, nil
				}
				if ret >= 0 {
					c := &rt.frames[len(rt.frames)-1]
					rt.stack[int(c.base)+int(ret)] = v
				}
				continue outer
			case compiler.OpClosure:
				regs[a] = rt.newClosure(rt.inner(f, int(code[pc+1])), ctx).Value()
				pc += 2
			case compiler.OpObjLit:
				site := &f.ObjSites[code[pc+1]]
				vbase := code[pc+2]
				regs[a] = rt.objLit(site, regs[vbase:int(vbase)+len(site.Keys)]).Value()
				pc += 3
			case compiler.OpArrLit:
				ab, n := code[pc+1], code[pc+2]
				regs[a] = rt.arrayLit(regs[ab : ab+n]).Value()
				pc += 3
			case compiler.OpToPiece:
				v := ld(code[pc+1])
				pc += 2
				if v.IsNumber() || v.HeapKind() == value.KindString {
					regs[a] = v
					continue
				}
				fr.pc = int32(pc)
				var s *atom.String
				if s, th = rt.ToString(v); th != nil {
					goto throw
				}
				res, dst = s.Value(), a
				goto store
			case compiler.OpJoin:
				ab, n := code[pc+1], code[pc+2]
				pc += 3
				s := atom.Join(regs[ab : ab+n])
				if s == nil {
					fr.pc = int32(pc)
					th = rt.rangeError("Invalid string length")
					goto throw
				}
				regs[a] = s.Value()
			case compiler.OpThis:
				regs[a] = fr.this
				pc++
			case compiler.OpMulAdd, compiler.OpAddMul:
				// A = B*C + D (D + B*C): numbers here; else in order
				x, y, z := ld(code[pc+1]), ld(code[pc+2]), ld(code[pc+3])
				pc += 4
				if x.IsFloat() && y.IsFloat() && z.IsFloat() {
					// (float64(): rounded before the add, never an FMA)
					regs[a] = value.Float(float64(x.AsFloat()*y.AsFloat()) + z.AsFloat())
					continue
				}
				if x.IsNumber() && y.IsNumber() && z.IsNumber() {
					regs[a] = addNum(mulNum(x, y), z)
					continue
				}
				fr.pc = int32(pc)
				res, th = rt.mulAdd(x, y, z, compiler.Op(w) == compiler.OpAddMul)
				dst = a
				goto store
			case compiler.OpThisP:
				ov := fr.this
				key := f.Names[code[pc+1]]
				ic := &f.ICs[code[pc+2]]
				pc += 3
				if o := object.Of(ov); o != nil {
					if v, ok := ic.OwnHit(o); ok {
						regs[a] = v
						continue
					}
					v, ok := ic.Get(o, key)
					if !ok || v.HeapKind() != value.KindAccessor {
						if v.IsHole() {
							v = value.Undefined
						}
						regs[a] = v
						continue
					}
					fr.pc = int32(pc)
					if acc := object.AccessorOf(v); acc.Proxy == nil {
						if g := fnOfValue(acc.Get); g != nil && g.code != nil {
							if th = rt.enter(g, ov, nil, base+f.NRegs, a, 0); th != nil {
								goto throw
							}
							continue outer
						}
					}
					res, th = rt.callGetter(v, ov, key)
					dst = a
					goto store
				}
				fr.pc = int32(pc)
				res, th = rt.getPrimitive(ov, key)
				dst = a
				goto store
			case compiler.OpGetCtxC:
				c := ctx
				for d := code[pc+2]; d > 0; d-- {
					c = c.parent
				}
				v := c.vals[code[pc+1]]
				pc += 4
				if v.IsHole() {
					fr.pc = int32(pc)
					th = rt.referenceError("Cannot access '%s' before initialization", rt.Atoms.Name(f.Names[code[pc-1]]))
					goto throw
				}
				regs[a] = v
			case compiler.OpIncLoopLt, compiler.OpIncLoopLe:
				// B++; if B < C (<=) goto A, a back edge
				r := code[pc+1]
				if x := regs[r]; x.IsInt() && x.AsInt() != math.MaxInt32 {
					i := x.AsInt() + 1
					regs[r] = value.Int(i)
					if y := ld(code[pc+2]); y.IsInt() {
						if t := i < y.AsInt() || i == y.AsInt() && compiler.Op(w) == compiler.OpIncLoopLe; !t {
							pc += 3
							continue
						}
						pc = int(a)
						if edges--; edges == 0 && rt.checkInterrupt(&edges) {
							fr.pc = int32(pc) + 1
							th = rt.interruptThrow()
							goto throw
						}
						continue
					}
				} else {
					// (the increment's own way)
					fr.pc = int32(pc + 3)
					var nx value.Value
					if x.IsNumber() {
						nx = unary(compiler.OpInc, x)
					} else if nx, th = rt.unarySlow(compiler.OpInc, x); th != nil {
						goto throw
					}
					rt.stack[int(rt.frames[len(rt.frames)-1].base)+int(r)] = nx
				}
				// the increment done; the compare's own way (the stack
				// may have moved)
				{
					fr := &rt.frames[len(rt.frames)-1]
					fr.pc = int32(pc + 3)
					b := int(fr.base)
					x, y := rt.stack[b+int(r)], value.Value{}
					if i := int32(code[pc+2]); i >= 0 {
						y = rt.stack[b+int(i)]
					} else {
						y = consts[-1-i]
					}
					op := compiler.OpLt
					if compiler.Op(w) == compiler.OpIncLoopLe {
						op = compiler.OpLe
					}
					var t bool
					if x.IsNumber() && y.IsNumber() {
						t = numCompare(op, x, y)
					} else if t, th = rt.compare(op, x, y); th != nil {
						goto throw
					}
					if t {
						rt.frames[len(rt.frames)-1].pc = a
					}
				}
				continue outer
			case compiler.OpThrow:
				pc++
				fr.pc = int32(pc)
				th = &Throw{Value: ld(uint32(a))}
				goto throw
			default:
				// the rare ones: outside this function, to keep it lean
				fr.pc = int32(pc + compiler.Op(w).Len())
				var jump int32
				res, jump, th = rt.rareOp(fr, compiler.Op(w), a, code[pc+1:pc+compiler.Op(w).Len()], regs)
				if th != nil {
					goto throw
				}
				if jump >= 0 {
					rt.frames[len(rt.frames)-1].pc = jump
				}
				if res.IsHole() { // (no result)
					continue outer
				}
				dst = a
				goto store
			}
		}
	store:
		// res (or th) from something that may have run JS: into dst, by
		// the stack, and the frame's state reloaded.
		if th != nil {
			goto throw
		}
		{
			c := &rt.frames[len(rt.frames)-1]
			rt.stack[int(c.base)+int(dst)] = res
		}
		continue outer
	throw:
		// th thrown in the top frame, at its pc-1: to its handler, or out
		// of run.
		if !rt.unwind(th, entry) {
			return value.Undefined, th
		}
		th = nil
	}
}

// truthy is ToBoolean.
func truthy(v value.Value) bool {
	switch v.HeapKind() {
	case value.KindString:
		return atom.StringOf(v).Len() > 0
	case value.KindObject:
		return !object.IsHTMLDDA(v)
	case value.KindSymbol:
		return true
	case value.KindBigInt:
		return value.BigIntOf(v).Sign() != 0
	}
	return v.ToBoolean()
}

// arith is a binary operator on two numbers.
func arith(op compiler.Op, x, y value.Value) value.Value {
	switch op {
	case compiler.OpAdd:
		return value.Add(x, y)
	case compiler.OpSub:
		return value.Sub(x, y)
	case compiler.OpMul:
		return value.Mul(x, y)
	case compiler.OpDiv:
		return value.Div(x, y)
	case compiler.OpMod:
		return value.Mod(x, y)
	case compiler.OpExp:
		return value.Exp(x, y)
	case compiler.OpBitAnd:
		return value.And(x, y)
	case compiler.OpBitOr:
		return value.Or(x, y)
	case compiler.OpBitXor:
		return value.Xor(x, y)
	case compiler.OpShl:
		return value.Shl(x, y)
	case compiler.OpSar:
		return value.Shr(x, y)
	case compiler.OpShr:
		return value.UShr(x, y)
	}
	panic("interp: arith of " + op.String())
}

func unary(op compiler.Op, x value.Value) value.Value {
	switch op {
	case compiler.OpNeg:
		return value.Neg(x)
	case compiler.OpPlus:
		return x
	case compiler.OpBitNot:
		return value.Not(x)
	case compiler.OpInc:
		return value.Inc(x)
	case compiler.OpDec:
		return value.Dec(x)
	}
	panic("interp: unary " + op.String())
}

func numCompare(op compiler.Op, x, y value.Value) bool {
	if x.IsInt() && y.IsInt() {
		i, j := x.AsInt(), y.AsInt()
		switch op {
		case compiler.OpLt:
			return i < j
		case compiler.OpLe:
			return i <= j
		case compiler.OpGt:
			return i > j
		}
		return i >= j
	}
	c, ok := value.Cmp(x, y)
	if !ok {
		return false
	}
	switch op {
	case compiler.OpLt:
		return c < 0
	case compiler.OpLe:
		return c <= 0
	case compiler.OpGt:
		return c > 0
	}
	return c >= 0
}

// checkInterrupt is the run loop's periodic check: whether Interrupt
// was called, resetting the back-edge count.
func (rt *Runtime) checkInterrupt(edges *int) bool {
	*edges = 1024
	return atomic.LoadUint32(&rt.interrupted) != 0 && rt.interruptNow()
}

// interruptNow is, when the interrupt flags are set, whether the script
// is to stop: a yield's asked for, it runs the embedder's yield function
// first.
func (rt *Runtime) interruptNow() bool {
	if atomic.LoadUint32(&rt.interrupted)&profBit != 0 {
		atomic.AndUint32(&rt.interrupted, ^uint32(profBit))
		rt.sample()
	}
	if atomic.LoadUint32(&rt.interrupted)&yieldBit != 0 {
		atomic.AndUint32(&rt.interrupted, ^uint32(yieldBit))
		if rt.yieldFn != nil {
			rt.yieldFn()
		}
	}
	return atomic.LoadUint32(&rt.interrupted)&^uint32(yieldBit|profBit) != 0
}

// mulNum is x*y on numbers, as OpMul has it.
func mulNum(x, y value.Value) value.Value {
	if x.IsInt() && y.IsInt() {
		if r := int64(x.AsInt()) * int64(y.AsInt()); r == int64(int32(r)) && (r != 0 || x.AsInt()|y.AsInt() >= 0) {
			return value.Int(int32(r))
		}
	}
	if x.IsFloat() && y.IsFloat() {
		return value.Float(x.AsFloat() * y.AsFloat())
	}
	return value.Mul(x, y)
}

// addNum is x+y on numbers, as OpAdd has it.
func addNum(x, y value.Value) value.Value {
	if x.IsInt() && y.IsInt() {
		if r := int64(x.AsInt()) + int64(y.AsInt()); r == int64(int32(r)) {
			return value.Int(int32(r))
		}
	}
	if x.IsFloat() && y.IsFloat() {
		return value.Float(x.AsFloat() + y.AsFloat())
	}
	return value.Add(x, y)
}

// mulAdd is OpMulAdd's x*y + z (OpAddMul's z + x*y, zFirst) when they
// aren't all numbers: the product, then the sum, each its own way.
func (rt *Runtime) mulAdd(x, y, z value.Value, zFirst bool) (value.Value, *Throw) {
	var p value.Value
	if x.IsNumber() && y.IsNumber() {
		p = mulNum(x, y)
	} else {
		var th *Throw
		if p, th = rt.arithSlow(compiler.OpMul, x, y); th != nil {
			return value.Undefined, th
		}
	}
	if zFirst {
		x, y = z, p
	} else {
		x, y = p, z
	}
	if x.IsNumber() && y.IsNumber() {
		return addNum(x, y), nil
	}
	return rt.Add(x, y)
}
