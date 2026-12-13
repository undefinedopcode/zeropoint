package js

import (
	"fmt"
	"testing"
)

// Realms of one engine: each its own globals and built-ins; objects are
// each other's directly; a function runs in its own realm, so a native's
// errors are its realm's; one job queue.
func TestRealmViews(t *testing.T) {
	a := New()
	b := a.NewRealm()
	if b.Realm() == a.Realm() || !a.SameEngine(b) {
		t.Fatal("realm ids")
	}
	if _, err := a.RunScript("a.js", "var onlyA = 1"); err != nil {
		t.Fatal(err)
	}
	if v, _ := b.RunScript("b.js", "typeof onlyA"); v.String() != "undefined" {
		t.Errorf("b sees a's global: %v", v)
	}
	// b's native, called from a's script, throws b's TypeError.
	b.Global().Set("bFail", b.NewFunction("bFail", 0, func(c Call) Value {
		if c.Runtime() != b {
			t.Errorf("native's runtime is realm %d", c.Runtime().Realm())
		}
		if o := c.Runtime().NewObject(); func() bool { r, ok := a.RealmOf(o); return !ok || r != b }() {
			t.Error("an object made in b's native isn't b's")
		}
		panic(c.Runtime().TypeError("from b"))
	}).Value())
	a.Global().Set("B", b.Global().Value())
	got, err := a.RunScript("a2.js", `
var r = [];
try { B.bFail() } catch (e) { r.push(e instanceof TypeError, e.constructor === B.TypeError, e.message) }
var o = new B.Object();
r.push(o instanceof Object, Object.getPrototypeOf(o) === B.Object.prototype, B.Array.isArray([]), [] instanceof B.Array);
B.shared = o; r.push(B.shared === o);
r.join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "false true from b false true true false true"; got.String() != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// After all that, a's realm is current again: its objects are a's.
	if r, ok := a.RealmOf(a.NewObject()); !ok || r != a {
		t.Error("a's object isn't a's")
	}
	if r, ok := a.RealmOf(b.NewArray()); !ok || r != b {
		t.Error("b's array isn't b's")
	}
	// One job queue: a promise of b's reacts in a's code.
	if _, err := a.RunScript("a3.js", `var seen = ""; B.Promise.resolve("x").then(v => { seen = v })`); err != nil {
		t.Fatal(err)
	}
	if err := b.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if v, _ := a.RunScript("a4.js", "seen"); v.String() != "x" {
		t.Errorf("job didn't run: %q", v.String())
	}
	// Compiled code is its realm's: a function of b's made from a's call.
	f, _ := b.RunScript("b2.js", "(function () { return new Error('e') })")
	v, err := a.Call(f, Undefined)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := a.RealmOf(v.Object()); !ok || r != b {
		t.Error("b's function's error isn't b's")
	}
}

// Each realm's hooks are its own: a promise's rejection is told to its
// realm's tracker, whichever realm's code rejected it; a realm with no
// tracker of its own falls back to the first realm's.
func TestRealmHooks(t *testing.T) {
	a := New()
	b := a.NewRealm()
	c := a.NewRealm() // (no hooks)
	var heard []string
	a.SetRejectionTracker(func(p *Object, op RejectionOp) {
		if op == RejectionReject {
			heard = append(heard, "a")
		}
	})
	b.SetRejectionTracker(func(p *Object, op RejectionOp) {
		if op == RejectionReject {
			heard = append(heard, "b")
		}
	})
	a.Global().Set("B", b.Global().Value())
	a.Global().Set("C", c.Global().Value())
	if _, err := a.RunScript("a.js", `Promise.reject(1); B.Promise.reject(2); C.Promise.reject(3)`); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(heard); got != "[a b a]" {
		t.Errorf("heard %s, want [a b a]", got)
	}
}
