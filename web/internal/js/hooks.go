package js

import "github.com/undefinedopcode/zeropoint/web/internal/js/object"

// The engine's hooks, each realm's own: a realm's Set... is its, and
// the engine's one hook calls the realm's whose it is (a promise's, a
// module's, or the realm running), or the first realm's if that realm
// has none.

type realmHooks struct {
	yield    func()
	throw    func(Value)
	reject   func(*Object, RejectionOp)
	fin      func(job func() error)
	resolve  ModuleResolver
	importer DynamicImporter
	meta     func(*Module, *Object)
	compile  func(src string, function, trusted bool) error
}

// SetCompileGuard sets whether code in r's realm may compile strings
// (eval, new Function): f's error (an EvalError's message) says no. A
// realm without one may. function: src is a Function constructor's;
// trusted: it's all from objects SetCodeOf knows.
func (r *Runtime) SetCompileGuard(f func(src string, function, trusted bool) error) {
	r.hooks().compile = f
	r.rt.SetCompileGuard(func(src string, function, trusted bool) error {
		id := r.rt.RealmID()
		if id < len(r.sh.hooks) && r.sh.hooks[id] != nil && r.sh.hooks[id].compile != nil {
			return r.sh.hooks[id].compile(src, function, trusted)
		}
		return nil
	})
}

// SetCodeOf sets what an object given to eval stands for in place of
// itself: f's code, if it says so (a TrustedScript's). Any realm's.
func (r *Runtime) SetCodeOf(f func(o *Object) (string, bool)) {
	r.rt.SetCodeOf(func(o *object.Object) (string, bool) { return f((*Object)(o)) })
}

// hooks are r's realm's.
func (r *Runtime) hooks() *realmHooks {
	for len(r.sh.hooks) <= r.realm {
		r.sh.hooks = append(r.sh.hooks, nil)
	}
	if r.sh.hooks[r.realm] == nil {
		r.sh.hooks[r.realm] = &realmHooks{}
	}
	return r.sh.hooks[r.realm]
}

// pick is realm id's hooks if has says they have the one wanted, else
// the first realm's if they do, else nil.
func (sh *shared) pick(id int, has func(*realmHooks) bool) *realmHooks {
	for _, i := range [2]int{id, 0} {
		if i < len(sh.hooks) && sh.hooks[i] != nil && has(sh.hooks[i]) {
			return sh.hooks[i]
		}
	}
	return nil
}

// any says whether any realm's hooks have the one wanted.
func (sh *shared) any(has func(*realmHooks) bool) bool {
	for _, h := range sh.hooks {
		if h != nil && has(h) {
			return true
		}
	}
	return false
}

// dispatchYield is the engine's yield: the running realm's.
func (sh *shared) dispatchYield() {
	if len(sh.views) == 0 {
		return
	}
	if h := sh.pick(sh.views[0].rt.RealmID(), func(h *realmHooks) bool { return h.yield != nil }); h != nil {
		h.yield()
	}
}
