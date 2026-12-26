package interp

import (
	"math"
	"reflect"
	"unsafe"
	"weak"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// A runtime's realms share its stack, job queue, symbols and shapes; each
// has its own global object and intrinsics. Code runs in its function's
// realm: calling a function of another realm makes that realm current
// till it returns (copying realmState in and out, so the realm the code
// runs in is always plain fields).

func (rt *Runtime) initRealmState() {
	rt.glexNames = map[atom.Atom]int{}
	rt.errorProtos = map[string]*object.Object{}
}

// realmSlot is a realm in the table: held while its window lives
// (strong), and after it's retired only while something of it does
// (its functions and modules hold its state).
type realmSlot struct {
	strong *realmState
	weak   weak.Pointer[realmState]
}

// realmAt is realm id's state (nil: retired, and gone).
func (rt *Runtime) realmAt(id uint16) *realmState {
	if int(id) >= len(rt.realms) {
		return nil
	}
	if s := &rt.realms[id]; s.strong != nil {
		return s.strong
	}
	return rt.realms[id].weak.Value()
}

// switchRealm makes realm id current, returning the realm that was.
func (rt *Runtime) switchRealm(id uint16) uint16 {
	prev := rt.realmID
	if id != prev {
		next := rt.realmAt(id)
		if next == nil {
			panic("js: entering a realm that's gone")
		}
		*rt.cur = rt.realmState
		rt.realmState, rt.cur, rt.realmID = *next, next, id
	}
	return prev
}

// NewRealm makes a realm with its own global object and built-ins, and
// returns its id. The current realm stays current.
func (rt *Runtime) NewRealm() int {
	st := new(realmState)
	id := rt.freeRealm()
	if id < 0 {
		id = len(rt.realms)
		if id >= anyRealm {
			panic("js: too many realms")
		}
		rt.realms = append(rt.realms, realmSlot{})
	}
	rt.realms[id] = realmSlot{strong: st, weak: weak.Make(st)}
	prev := rt.realmID
	*rt.cur = rt.realmState
	rt.realmState, rt.cur, rt.realmID = realmState{}, st, uint16(id)
	rt.initRealmState()
	rt.setup()
	rt.switchRealm(prev)
	return id
}

// RetireRealm lets realm id go once nothing of it is left: its window's
// gone. Its functions still work while anything has them. It refuses
// (false) the first realm, the current one, and while code runs.
func (rt *Runtime) RetireRealm(id int) bool {
	if id <= 0 || id >= len(rt.realms) || id == int(rt.realmID) || rt.Running() {
		return false
	}
	rt.realms[id].strong = nil
	// No code runs: what the stack and frames held is stale, and would
	// keep the realm's objects.
	clear(rt.stack)
	clear(rt.frames[:cap(rt.frames)])
	rt.tailBuf = nil
	return true
}

// freeRealm is a retired realm's id that nothing of it is left to use
// (so it can be reused), or -1.
func (rt *Runtime) freeRealm() int {
	for id := 1; id < len(rt.realms); id++ {
		if s := &rt.realms[id]; s.strong == nil && s.weak.Value() == nil {
			return id
		}
	}
	return -1
}

// RealmRef is something that keeps realm id's state, so its id isn't
// reused, while it's held (an embedder's per-realm view holds it).
func (rt *Runtime) RealmRef(id int) any {
	if id < 0 || id >= len(rt.realms) {
		return nil
	}
	return rt.realmAt(uint16(id))
}

// RealmCount is the size of the realm table (retired realms too, until
// their ids are reused).
func (rt *Runtime) RealmCount() int { return len(rt.realms) }

// SwitchRealm makes realm id current and returns the realm that was
// (for an embedder's realm-bound API: it switches back after).
func (rt *Runtime) SwitchRealm(id int) int { return int(rt.switchRealm(uint16(id))) }

// RealmID is the current realm's id (0: the runtime's first).
func (rt *Runtime) RealmID() int { return int(rt.realmID) }

// WithRealm calls f with realm id current: Compile, Run, Global and the
// rest then work in it.
func (rt *Runtime) WithRealm(id int, f func()) {
	defer rt.switchRealm(rt.switchRealm(uint16(id)))
	f()
}

// tagRealm marks f and the functions in it as the current realm's.
func (rt *Runtime) tagRealm(f *compiler.Func) {
	if rt.realmID == 0 {
		return // (the zero value)
	}
	f.Realm, f.RealmRef = rt.realmID, rt.cur
	for _, g := range f.Inner {
		rt.tagRealm(g)
	}
}

// enterRealm is enter for a function of another realm: it runs fn there
// to completion, leaving its result in the caller's register ret.
func (rt *Runtime) enterRealm(fn *Function, this value.Value, args []value.Value, base int, ret int32, flags uint8) *Throw {
	prev := rt.switchRealm(fn.code.Realm)
	entry := len(rt.frames)
	th := rt.enter(fn, this, args, base, -1, flags)
	var res value.Value
	if th == nil {
		res, th = rt.run(entry)
	}
	rt.switchRealm(prev)
	if th != nil {
		return th
	}
	if ret >= 0 {
		rt.stack[int(rt.frames[len(rt.frames)-1].base)+int(ret)] = res
	}
	return nil
}

// EvalScript runs src as a script in the current realm, from code that's
// running (a native): a syntax error is thrown as the realm's
// SyntaxError, and the job queue is left to drain later.
func (rt *Runtime) EvalScript(name, src string) (value.Value, *Throw) {
	f, err := rt.Compile(name, src)
	if err != nil {
		return value.Undefined, rt.compileError(err)
	}
	return rt.callFn(rt.newClosure(f, nil), rt.Global.Value(), nil)
}

// anyRealm is the realm of a native that runs in its caller's (a
// callable proxy's [[Call]]).
const anyRealm = math.MaxUint16

// functionRealm is GetFunctionRealm(o).
func (rt *Runtime) functionRealm(o *object.Object) (uint16, *Throw) {
	for o != nil {
		if o.IsProxy() {
			pd := proxyOf(o)
			if pd == nil || pd.handler == nil {
				return 0, rt.typeError("Cannot perform 'construct' on a proxy that has been revoked")
			}
			o = pd.target
			continue
		}
		fn := fnOfValue(o.Value())
		switch {
		case fn == nil:
		case fn.code != nil:
			return fn.code.Realm, nil
		case fn.alt != nil && fn.alt.bound != nil:
			o = &fn.alt.bound.target.Object
			continue
		case fn.alt != nil && fn.alt.realm != anyRealm:
			return fn.alt.realm, nil
		}
		break
	}
	return rt.realmID, nil
}

// intrinsicIn is the intrinsic of realm id that def (one of the current
// realm's) is.
func (rt *Runtime) intrinsicIn(def *object.Object, id uint16) *object.Object {
	if id == rt.realmID || def == nil {
		return def
	}
	ost := rt.realmAt(id)
	if ost == nil {
		return def
	}
	cur, other := reflect.ValueOf(&rt.realmState).Elem(), reflect.ValueOf(ost).Elem()
	objType := reflect.TypeFor[*object.Object]()
	for i := range cur.NumField() {
		f := cur.Field(i)
		switch {
		case f.Type() == objType:
			if f.Pointer() == uintptr(unsafe.Pointer(def)) {
				return (*object.Object)(unsafe.Pointer(other.Field(i).Pointer()))
			}
		case f.Kind() == reflect.Struct && f.Type() == reflect.TypeFor[temporalProtos]():
			for j := range f.NumField() {
				if p := f.Field(j); p.Type() == objType && p.Pointer() == uintptr(unsafe.Pointer(def)) {
					rt.WithRealm(int(id), func() { rt.temporal() })
					return (*object.Object)(unsafe.Pointer(other.Field(i).Field(j).Pointer()))
				}
			}
		case f.Kind() == reflect.Array && f.Type().Elem() == objType:
			for j := range f.Len() {
				if f.Index(j).Pointer() == uintptr(unsafe.Pointer(def)) {
					return (*object.Object)(unsafe.Pointer(other.Field(i).Index(j).Pointer()))
				}
			}
		}
	}
	for i, p := range rt.ctorProtos {
		if p == def && i < len(ost.ctorProtos) {
			return ost.ctorProtos[i]
		}
	}
	for name, p := range rt.errorProtos {
		if p == def {
			return ost.errorProtos[name]
		}
	}
	if k, ok := rt.hostKeys[def]; ok {
		if p := ost.hostProtos[k]; p != nil {
			return p
		}
	}
	return def
}

// RegisterHostProto records p as the current realm's prototype of the
// embedder's interface name: a constructor's fallback prototype in
// another realm is that realm's (GetPrototypeFromConstructor, as Web
// IDL has it for interfaces).
func (rt *Runtime) RegisterHostProto(name string, p *object.Object) {
	if rt.hostProtos == nil {
		rt.hostProtos, rt.hostKeys = map[string]*object.Object{}, map[*object.Object]string{}
	}
	if old := rt.hostProtos[name]; old != nil {
		delete(rt.hostKeys, old)
	}
	rt.hostProtos[name], rt.hostKeys[p] = p, name
}

// callIn and constructIn are callFn and construct for a function of
// realm id, made current for the call (out of line: a defer in callFn
// costs every call).
func (rt *Runtime) callIn(id uint16, fn *Function, this value.Value, args []value.Value) (value.Value, *Throw) {
	prev := rt.switchRealm(id)
	v, th := rt.callFn(fn, this, args)
	rt.switchRealm(prev)
	return v, th
}

func (rt *Runtime) constructIn(id uint16, fn *Function, args []value.Value, newTarget *object.Object) (value.Value, *Throw) {
	prev := rt.switchRealm(id)
	v, th := rt.construct(fn, args, newTarget)
	rt.switchRealm(prev)
	return v, th
}

// ObjectRealm is the realm o was made in, as far as can be told: a
// function's own, or the realm of the first of its realm's intrinsic
// prototypes on o's prototype chain, a proxy on it standing for its
// target (false for an object with no realm's prototype on its chain,
// as a null-prototype object).
func (rt *Runtime) ObjectRealm(o *object.Object) (int, bool) {
	if o == nil {
		return 0, false
	}
	if fnOfValue(o.Value()) != nil {
		if id, th := rt.functionRealm(o); th == nil && id != anyRealm {
			return int(id), true
		}
	}
	for x, n := o, 0; x != nil && n < 256; x, n = x.Proto(), n+1 {
		for x != nil && x.IsProxy() && n < 256 {
			x, n = proxyOf(x).target, n+1 // (a proxy's realm is its target's; no trap runs)
		}
		if x == nil {
			return 0, false // (revoked)
		}
		for id := range rt.realms {
			st := rt.realmAt(uint16(id))
			if id == int(rt.realmID) {
				st = &rt.realmState // (the current realm's own is stale)
			}
			if st != nil && (x == st.ObjectProto || x == st.FunctionProto || x == st.promiseProto || x == st.ArrayProto) {
				return id, true
			}
		}
	}
	return 0, false
}

// EntryRealm is the realm of the outermost script frame running that
// isn't a built-in's: of the script or callback the host began with (the
// entry realm's stand-in). False when none is.
func (rt *Runtime) EntryRealm() (int, bool) {
	for i := range rt.frames {
		if f := rt.frames[i].f; f != nil && (f.File == nil || !rt.builtinFiles[f.File.Name()]) {
			return int(f.Realm), true
		}
	}
	return 0, false
}

// CallerRealm is the realm of the innermost script frame running that
// isn't a built-in's (MarkBuiltin): while a native runs, the realm of
// the page's code that called it, through any of the host's JS (the
// incumbent realm's stand-in). False when no script is running.
func (rt *Runtime) CallerRealm() (int, bool) {
	inner, found := 0, false
	for i := len(rt.frames) - 1; i >= 0; i-- {
		f := rt.frames[i].f
		if f == nil {
			continue
		}
		if f.File == nil || !rt.builtinFiles[f.File.Name()] {
			return int(f.Realm), true
		}
		if !found {
			inner, found = int(f.Realm), true
		}
	}
	return inner, found // (only built-ins: the innermost)
}
