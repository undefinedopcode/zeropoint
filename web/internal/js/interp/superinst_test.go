package interp

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
)

// The superinstructions (a product and a sum, this.x, a checked context
// read, a loop's i++ and test) are what the pairs were, in the same
// order, on any values.
func TestSuperinstructions(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"numbers", `function f(a, b, c) { return [a * b + c, c + a * b]; }
[f(2, 3, 4), f(1.5, 2, 0.25), f(0x7fffffff, 2, 1), f(-1, 0, 0), f(0, -1, -0), f(0.1, 0.2, 0.3)].map(r => r.map(x => Object.is(x, -0) ? "-0" : String(x)).join("/")).join()`,
			"10/10,3.25/3.25,4294967295/4294967295,0/0,-0/-0,0.32/0.32"},
		{"rounded before the sum", `function f(a, b, c) { return a * b + c; } f(1 + 2 ** -52, 1 - 2 ** -53, -1) === (1 + 2 ** -52) * (1 - 2 ** -53) - 1`, "true"},
		{"strings and order", `var log = []; function v(n, x) { return {valueOf() { log.push(n); return x; }, toString() { log.push(n + "s"); return "s" + n; }}; }
function f(a, b, c) { return a * b + c; } function g(a, b, c) { return c + a * b; }
var r = [f(2, 3, "x"), g(2, 3, "x"), f(v("a", 2), v("b", 3), v("c", 1)), g(v("a", 2), v("b", 3), v("c", 1))]; r.join() + "|" + log.join()`,
			"6x,x6,7,7|a,b,c,a,b,c"},
		{"a throw in the product or the sum", `function f(a, b, c) { return a * b + c; } var r = [];
try { f(1n, 2, 3); } catch (e) { r.push(e.constructor.name); } try { f(1n, 2n, 3); } catch (e) { r.push(e.constructor.name); }
r.push(String(f(2n, 3n, 4n))); r.join()`, "TypeError,TypeError,10"},
		{"operands reassigned", `function f() { var a = 2, b = 3; return a * b + (a = 10); } function g() { var a = 2; return a + (a = 5) * a; } [f(), g()].join()`, "16,27"},
		{"this.x", `var o = {v: 4, get g() { return this.v + 1; }, m() { return this.v + this.g + this.missing; }, n() { "use strict"; return this.v; }};
var r = [o.m()]; try { o.n.call(undefined); } catch (e) { r.push(e.message); } r.push(o.n.call("str") === undefined, function () { return this.v; }.call({v: 9})); r.join()`,
			"NaN,Cannot read properties of undefined (reading 'v'),true,9"},
		{"a captured let before its declaration", `function f() { var g = () => x; try { g(); } catch (e) { var m = e.message; } let x = 3; return m + "/" + g(); } f()`,
			"Cannot access 'x' before initialization/3"},
		{"loops", `var r = [];
for (var i = 0; i < 3; i++) r.push(i); r.push(i);
for (var i = 0; i <= 3; i++) r.push(i);
var n = 2.5; for (var i = 0; i < n; i++) r.push(i);
for (var i = 0.5; i < 2; i++) r.push(i);
for (var i = "1"; i < 3; i++) r.push(typeof i + i);
for (var i = 2147483646; i < 2147483649; i++) r.push(i);
var lim = {valueOf() { r.push("v"); return 2; }}; for (var i = 0; i < lim; i++) r.push(i);
for (var i = 0; i < 5; i++) { if (i == 1) continue; if (i == 3) break; r.push("c" + i); }
r.join()`, "0,1,2,3,0,1,2,3,0,1,2,0.5,1.5,string1,number2,2147483646,2147483647,2147483648,v,0,v,1,v,c0,c2"},
		{"a loop's update throws", `var r; try { for (var i = 0; i < 3; i++) { if (i == 1) i = Symbol(); } } catch (e) { r = e.constructor.name; } r`, "TypeError"},
		{"a const loop variable", `var r; try { for (const i = 0; i < 3; i++) {} } catch (e) { r = e.constructor.name; } r`, "TypeError"},
	}
	for _, c := range cases {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// and they're what's compiled
	rt := New()
	if _, err := rt.RunScript("s.js", `function f(a, b, c) { for (var i = 0; i < a; i++) c = c + a * b; return this.x + c * a + (a * b + 1); }
function g() { return () => y; let y; }`); err != nil {
		t.Fatal(err)
	}
	seen := map[compiler.Op]bool{}
	var walk func(f *compiler.Func)
	walk = func(f *compiler.Func) {
		for pc := 0; pc < len(f.Code); pc += compiler.Op(f.Code[pc] & 0xff).Len() {
			seen[compiler.Op(f.Code[pc]&0xff)] = true
		}
		for _, in := range f.Inner {
			walk(in)
		}
	}
	for _, n := range []string{"f", "g"} {
		v, _ := rt.Get(rt.Global.Value(), rt.Atoms.InternString(n))
		walk(fnOfValue(v).code)
	}
	for _, op := range []compiler.Op{compiler.OpAddMul, compiler.OpMulAdd, compiler.OpThisP, compiler.OpIncLoopLt, compiler.OpGetCtxC} {
		if !seen[op] {
			t.Errorf("%v isn't compiled", op)
		}
	}
}
