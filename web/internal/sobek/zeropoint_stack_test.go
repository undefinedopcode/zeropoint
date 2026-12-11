package sobek

import "testing"

// Calls into the runtime from Go (a page's event handlers and timers)
// reuse its stack, not grow a new one each time.
func TestStackKeptBetweenRuns(t *testing.T) {
	r := New()
	if _, err := r.RunString(`function deep(n) { return n === 0 ? 0 : 1 + deep(n - 1); }`); err != nil {
		t.Fatal(err)
	}
	fn, _ := AssertFunction(r.Get("deep"))
	if _, err := fn(Undefined(), r.ToValue(200)); err != nil {
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(50, func() {
		if _, err := fn(Undefined(), r.ToValue(200)); err != nil {
			t.Fatal(err)
		}
	})
	if allocs > 5 {
		t.Errorf("%v allocations a call, want the stack reused", allocs)
	}
	// What a run left on the stack isn't kept alive by it.
	for i, v := range r.vm.stack[:cap(r.vm.stack)] {
		if v != nil {
			t.Fatalf("stack[%d] still holds %v", i, v)
		}
	}
}

// Past SetCallDepthLimit, a call throws a RangeError that's caught like
// any other, through getters too.
func TestCallDepthLimit(t *testing.T) {
	r := New()
	r.SetCallDepthLimit(1000)
	v, err := r.RunString(`
		var o = { get a() { return this.b; }, get b() { try { return this.a; } catch (e) { return e instanceof RangeError ? "caught" : "other"; } } };
		function f(n) { return f(n + 1); }
		var g;
		try { f(0); } catch (e) { g = e instanceof RangeError && e.message; }
		[o.a, g, (function h(n) { return n === 0 ? 0 : 1 + h(n - 1); })(900)].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "caught,Maximum call stack size exceeded,900" {
		t.Errorf("got %q", got)
	}
}
