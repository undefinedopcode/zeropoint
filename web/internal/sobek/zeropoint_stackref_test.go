package sobek

import "testing"

// A generator suspended between taking a reference to one of its stack
// variables and storing through it (with a with about, so the reference
// is resolved at run time) resumes with its frame elsewhere on the stack:
// the store went to another frame's slot, or past the stack's end (a Go
// panic, on Google's page).
func TestStackRefAcrossYield(t *testing.T) {
	const resume = ` function pad(a,b,c,d,e,f,g2,h){ var it = g(); it.next(); return it }
var it = pad(); (function(a,b,c,d,e,f,h,i,j,k){ var q = [1,2,3,4,5,6,7,8]; return it.next(42).value })()`
	for _, c := range []struct{ src, want string }{
		{`function* g(){ let x = 0; with ({}) { x = yield 1 } return x }`, "42"},
		{`function* g(){ var x = 0; with ({}) { x += yield 1 } return x }`, "42"},
		{`function* g(){ const x = 0; with ({}) { try { x = yield 1 } catch (e) { return e.name } } }`, "TypeError"},
		{`function* g(){ var x = 0; with ({}) { [x] = [yield 1] } return x }`, "42"},
	} {
		src, want := c.src+resume, c.want
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("%s: panic %v", src[:60], p)
				}
			}()
			v, err := New().RunString(src)
			if err != nil || v.String() != want {
				t.Errorf("%s: got %v, %v; want %s", src[:60], v, err, want)
			}
		}()
	}
}

// A Go runtime error in the engine fails the script, not the program,
// and the runtime goes on working. Like an uncatchable exception it
// isn't caught: script can't go on from a broken state.
func TestEnginePanicIsAnError(t *testing.T) {
	r := New()
	r.Set("boom", func() { var m map[string]int; m["x"]++; var s []int; _ = s[3] })
	_, err := r.RunString(`try { boom() } catch (e) { globalThis.caught = 1 }`)
	if _, ok := err.(*EnginePanic); !ok {
		t.Fatalf("got %T %v", err, err)
	}
	if v, err := r.RunString(`[1, 2].map(x => x * 2).join() + typeof caught`); err != nil || v.String() != "2,4undefined" {
		t.Errorf("after: %v %v", v, err)
	}
	f, _ := AssertFunction(r.Get("boom"))
	if _, err := f(nil); err == nil {
		t.Error("a call: no error")
	}
}

// A clone made in another runtime (a message to another window) is that
// runtime's, of every kind, with cycles kept.
func TestStructuredCloneTo(t *testing.T) {
	a, b := New(), New()
	v, err := a.RunString(`var o = {s: "x", n: 1.5, d: new Date(5), bad: new Date(NaN), r: /a+/gi, m: new Map([[1, {k: 2}]]), st: new Set(["q"]),
  u8: new Uint8Array([1, 2, 3]), e: new TypeError("t"), arr: [1, , 3], big: 10n}; o.self = o; o`)
	if err != nil {
		t.Fatal(err)
	}
	c, err := a.StructuredCloneTo(b, v, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Set("c", c)
	got, err := b.RunString(`[c.s, c.n, c.d instanceof Date, c.d.getTime(), isNaN(c.bad.getTime()), c.r instanceof RegExp, c.r.flags, c.m.get(1).k,
  c.st.has("q"), c.u8 instanceof Uint8Array, c.u8.join("-"), c.e instanceof TypeError, c.e.message, 1 in c.arr, c.arr.length, c.big === 10n,
  c.self === c, Object.getPrototypeOf(c) === Object.prototype].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "x,1.5,true,5,true,true,gi,2,true,true,1-2-3,true,t,false,3,true,true,true"; got.String() != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if _, err := a.RunString(`function f() {}`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.StructuredCloneTo(b, a.Get("f"), nil); err == nil {
		t.Error("a function cloned")
	}
}

// A private symbol's property is there for the host (which holds the
// symbol) and never among the object's keys.
func TestPrivateSymbol(t *testing.T) {
	r := New()
	o := r.NewObject()
	p := NewPrivateSymbol("slot")
	o.DefineDataPropertySymbol(p, r.ToValue(7), FLAG_FALSE, FLAG_FALSE, FLAG_FALSE)
	o.SetSymbol(SymToStringTag, "X")
	r.Set("o", o)
	got, err := r.RunString(`[Object.getOwnPropertySymbols(o).length, Reflect.ownKeys(o).length, Object.keys({...o}).length, String(o), JSON.stringify(Object.getOwnPropertyDescriptors(o))].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "1,1,0,[object X],{}" {
		t.Errorf("got %s", got)
	}
	if v := o.GetSymbol(p); v == nil || v.ToInteger() != 7 {
		t.Errorf("the host's slot: %v", v)
	}
}
