package interp

import (
	"math"
	"reflect"
	"unsafe"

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

// switchRealm makes realm id current, returning the realm that was.
func (rt *Runtime) switchRealm(id uint16) uint16 {
	prev := rt.realmID
	if id != prev {
		*rt.realms[prev] = rt.realmState
		rt.realmState = *rt.realms[id]
		rt.realmID = id
	}
	return prev
}

// NewRealm makes a realm with its own global object and built-ins, and
// returns its id. The current realm stays current.
func (rt *Runtime) NewRealm() int {
	id := len(rt.realms)
	if id >= anyRealm {
		panic("js: too many realms")
	}
	rt.realms = append(rt.realms, new(realmState))
	prev := rt.realmID
	*rt.realms[prev] = rt.realmState
	rt.realmState = realmState{}
	rt.realmID = uint16(id)
	rt.initRealmState()
	rt.setup()
	rt.switchRealm(prev)
	return id
}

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
	f.Realm = rt.realmID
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
	cur, other := reflect.ValueOf(&rt.realmState).Elem(), reflect.ValueOf(rt.realms[id]).Elem()
	objType := reflect.TypeFor[*object.Object]()
	for i := range cur.NumField() {
		f := cur.Field(i)
		switch {
		case f.Type() == objType:
			if f.Pointer() == uintptr(unsafe.Pointer(def)) {
				return (*object.Object)(unsafe.Pointer(other.Field(i).Pointer()))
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
		if p == def && i < len(rt.realms[id].ctorProtos) {
			return rt.realms[id].ctorProtos[i]
		}
	}
	for name, p := range rt.errorProtos {
		if p == def {
			return rt.realms[id].errorProtos[name]
		}
	}
	return def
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
// prototypes on o's prototype chain (false for an object with no
// realm's prototype on its chain, as a null-prototype object).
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
		if x.IsProxy() {
			return 0, false
		}
		for id, st := range rt.realms {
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

// CallerRealm is the realm of the innermost script frame running: while
// a native runs, the realm of the code that called it (the entry
// realm's stand-in). False when no script is running.
func (rt *Runtime) CallerRealm() (int, bool) {
	for i := len(rt.frames) - 1; i >= 0; i-- {
		if f := rt.frames[i].f; f != nil {
			return int(f.Realm), true
		}
	}
	return 0, false
}
