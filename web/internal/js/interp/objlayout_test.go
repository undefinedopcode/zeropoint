package interp

import "testing"

// A constructor's objects are made with room for the slots the ones
// before grew to, after the object (object.NewSized): their properties
// are what they'd be however they grow, shrink or change past it.
func TestSizedObjects(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"grown to, and past, the room", `function P(n) { for (var i = 0; i < n; i++) this["p" + i] = i; }
new P(10); var a = new P(10), b = new P(12), c = new P(80), d = new P(10);
for (var i = 10; i < 100; i++) a["p" + i] = -i;
[a.p9, a.p10, a.p99, b.p11, c.p79, c.p40, d.p9, d.p10, Object.keys(a).length].join()`, "9,-10,-99,11,79,40,9,,100"},
		{"deleted and added again", `function Q() { for (var i = 0; i < 20; i++) this["q" + i] = i; }
new Q(); var q = new Q(); delete q.q19; q.q19 = "x"; delete q.q5; q.z = 1; q.q6 = "six";
[q.q4, q.q5, q.q6, q.q19, q.z, Object.keys(q).length].join()`, "4,,six,x,1,20"},
		{"classes, derived, and many of them", `class A { constructor() { for (var i = 0; i < 30; i++) this["a" + i] = i * 2; } }
class B extends A { constructor() { super(); for (var i = 0; i < 30; i++) this["b" + i] = i * 3; } }
var s = 0; for (var k = 0; k < 200; k++) { var o = new B(); o.extra = k; s += o.a29 + o.b29 + o.extra; } s`, "48900"},
		{"objects of the same constructor, different sizes", `function R(n) { this.a = 1; if (n) { for (var i = 0; i < n; i++) this["r" + i] = i; } }
var big = new R(50), small = new R(0); small.x = 5; for (var i = 0; i < 70; i++) small["s" + i] = i;
[big.r49, small.x, small.s69, small.a, JSON.stringify(new R(2))].join()`, `49,5,69,1,{"a":1,"r0":0,"r1":1}`},
		{"literals past the inline slots", `var o = {a: 1, b: 2, c: 3, d: 4, e: 5, f: 6, g: 7}; o.h = 8; delete o.a; o.i = 9;
[o.b, o.g, o.h, o.i, Object.keys(o).join("")].join()`, "2,7,8,9,bcdefghi"},
	}
	for _, c := range cases {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
