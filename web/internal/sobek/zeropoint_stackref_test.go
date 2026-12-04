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
