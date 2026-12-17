package interp

import (
	"cmp"

	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// tailCall is OpTailCall: callee(args) with this, from fr in tail
// position. A function with code replaces fr (its frame goes where fr's
// was, its result to fr's caller), so tail calls don't grow the frames.
// Otherwise it's an ordinary call, into fr's register dst (the OpRet
// next returns it): a native, a class constructor's TypeError, a function
// of another realm, or fr a [[Construct]] (whose result is checked when
// it returns) or a web API binding's call.
func (rt *Runtime) tailCall(fr *frame, dst int32, calleeV, this value.Value, args []value.Value) (value.Value, int32, *Throw) {
	none := value.Hole
	callee := fnOfValue(calleeV)
	if callee == nil {
		return none, -1, rt.typeError("%s is not a function", cmp.Or(rt.calleeText(fr.f, int(fr.pc)-compiler.OpTailCall.Len()), rt.typeName(calleeV)))
	}
	if callee.code == nil || callee.code.Class != 0 || callee.code.Realm != rt.realmID {
		res, th := rt.callFn(callee, this, args)
		return res, -1, th
	}
	if fr.flags&frConstruct != 0 || fr.fn != nil && fr.fn.alt != nil && fr.fn.alt.idl != nil {
		// (a binding's frame stays: errors made below it say its name)
		return none, -1, rt.enter(callee, this, args, int(fr.base)+fr.f.NRegs, dst, 0)
	}
	// (this and the arguments are in fr's registers, which the callee's
	// frame overwrites)
	buf := append(rt.tailBuf[:0], this)
	buf = append(buf, args...)
	rt.tailBuf = buf
	ret, start := fr.ret, int(fr.base)-int(fr.nargs)
	rt.frames = rt.frames[:len(rt.frames)-1]
	th := rt.enter(callee, buf[0], buf[1:], start, ret, 0)
	if th == nil {
		rt.frames[len(rt.frames)-1].flags |= frTail
	}
	clear(buf) // (nothing kept alive by it)
	return none, -1, th
}
