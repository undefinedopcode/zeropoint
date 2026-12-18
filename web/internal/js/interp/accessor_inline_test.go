package interp

import "testing"

// Getters and setters that are JS functions run in the interpreter's
// loop, as calls do: their this, results, throws, stacks and depth are
// as before.
func TestAccessorsInline(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"this and results", `var o = {v: 2, get x() { return this.v * 10; }, set x(n) { this.v = n; return "ignored"; }};
var r = [o.x]; var s = (o.x = 7); r.push(s, o.x); var c = Object.create(o); c.x = 1; r.push(c.x, o.x); r.join()`, "20,7,70,10,70"},
		{"sloppy and strict this", `var p = {get t() { return typeof this; }}; var q = {get t() { "use strict"; return this === q; }};
[p.t, q.t].join()`, "object,true"},
		{"a getter's throw is caught by its caller", `var o = {get x() { throw new Error("g"); }, set x(v) { throw new TypeError("s" + v); }};
var r = []; try { o.x; } catch (e) { r.push(e.message); } try { o.x = 1; } catch (e) { r.push(e.name + e.message); }
function f() { try { return o.x; } finally { r.push("fin"); } } try { f(); } catch (e) { r.push("out"); } r.join()`, "g,TypeErrors1,fin,out"},
		{"the stack shows the accessor", `var o = {get boom() { return new Error("e").stack.split("\n")[1].trim(); }}; o.boom`, "at get boom (test.js:1:30)"},
		{"recursion is a RangeError", `var o = {get x() { return this.x; }}; try { o.x; "no"; } catch (e) { e instanceof RangeError; }`, "true"},
		{"generator and async getters", `var o = {get g() { return (function* () { yield 1; yield 2; })(); }, get a() { return (async function () { return 5; })(); }};
[Array.from(o.g).join("+"), o.a instanceof Promise].join()`, "1+2,true"},
		{"super in class accessors", `class A { get n() { return "A"; } set n(v) { this.got = "A" + v; } }
class B extends A { get n() { return super.n + "B"; } set n(v) { super.n = v + "!"; } }
var b = new B(); b.n = "x"; [b.n, b.got].join()`, "AB,Ax!"},
		{"a class constructor as a getter throws", `var o = {}; Object.defineProperty(o, "x", {get: class K {}}); try { o.x; } catch (e) { e.constructor.name; }`, "TypeError"},
		{"setter argument isn't kept or reused", `var seen = []; var o = {set a(v) { seen.push(v); }, set b(v) { o.a = v + 1; seen.push(v); }};
o.b = 1; o.a = "z"; seen.join()`, "2,1,z"},
		{"a native getter and setter", `var d = Object.getOwnPropertyDescriptor(Object.prototype, "__proto__"); var o = {}; o.__proto__ = {k: 3}; [o.k, Object.getPrototypeOf(o).k].join()`, "3,3"},
	}
	for _, c := range cases {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
