package sobek

import "testing"

// Inline caches (zeropoint_ic.go) give what a lookup would, whatever
// changes between one use of an instruction and the next: each case runs
// the same code (the same instructions) on objects before and after a
// change, and says what it got.
func TestInlineCaches(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"proto method replaced", `
function A() { this.v = 1 } A.prototype.f = function () { return "a" };
function call(o) { return o.f() }
var a = new A(), out = [call(a), call(a)];
A.prototype.f = function () { return "b" }; out.push(call(a));
out.join()`, "a,a,b"},
		{"shadowed on the chain", `
function B() {} B.prototype.f = function () { return "b" };
function C() {} C.prototype = Object.create(B.prototype);
function call(o) { return o.f() }
var c = new C(), out = [call(c), call(c)];
C.prototype.f = function () { return "c" }; out.push(call(c));
delete C.prototype.f; out.push(call(c));
out.join()`, "b,b,c,b"},
		{"own shadows", `
function A() {} A.prototype.x = 1;
function get(o) { return o.x }
var a = new A(), out = [get(a), get(a)];
a.x = 2; out.push(get(a)); delete a.x; out.push(get(a));
out.join()`, "1,1,2,1"},
		{"missing then added", `
function get(o) { return o.nope }
var o = {a: 1}, out = [get(o), get(o)];
Object.prototype.nope = "yes"; out.push(get(o)); delete Object.prototype.nope; out.push(get(o));
out.join()`, ",,yes,"},
		{"setter added on the chain", `
function P() {} var log = [];
function set(o, v) { o.x = v }
var a = new P(), b = new P(); set(a, 1); set(b, 2);
Object.defineProperty(P.prototype, "x", {set: function (v) { log.push("set" + v) }, configurable: true});
var c = new P(); set(c, 3);
[a.x, b.x, c.hasOwnProperty("x"), log.join()].join()`, "1,2,false,set3"},
		{"read-only on the chain", `
function P() {}
function set(o, v) { o.y = v }
var a = new P(); set(a, 1); set(new P(), 1);
Object.defineProperty(P.prototype, "y", {value: "ro", writable: false});
var b = new P(); set(b, 2);
[a.y, b.y, b.hasOwnProperty("y")].join()`, "1,ro,false"},
		{"frozen", `
"use strict";
function set(o, v) { o.z = v }
var a = {z: 1}; set(a, 2); set(a, 3); Object.freeze(a);
var err = ""; try { set(a, 4) } catch (e) { err = e.constructor.name }
[a.z, err].join()`, "3,TypeError"},
		{"not extensible", `
function set(o, v) { o.w = v }
var a = {}, b = {}; set(a, 1); Object.preventExtensions(b); set(b, 2);
[a.w, b.w, "w" in b].join()`, "1,,false"},
		{"prototype changed", `
var p1 = {f: function () { return 1 }}, p2 = {f: function () { return 2 }};
function call(o) { return o.f() }
var o = Object.create(p1), out = [call(o), call(o)];
Object.setPrototypeOf(o, p2); out.push(call(o));
var mid = Object.create(p1), o2 = Object.create(mid); out.push(call(o2), call(o2));
Object.setPrototypeOf(mid, p2); out.push(call(o2));
out.join()`, "1,1,2,1,1,2"},
		{"getter on the chain", `
var n = 0, proto = {get g() { return this.k + (++n) }};
function get(o) { return o.g }
var a = Object.create(proto); a.k = 10; var b = Object.create(proto); b.k = 20;
[get(a), get(a), get(b)].join()`, "11,12,23"},
		{"accessor own", `
function get(o) { return o.v }
var a = {v: 1}, out = [get(a), get(a)];
Object.defineProperty(a, "v", {get: function () { return 9 }}); out.push(get(a));
out.join()`, "1,1,9"},
		{"several shapes", `
function get(o) { return o.k }
var objs = [{k: 1}, {a: 0, k: 2}, {b: 0, c: 0, k: 3}, {d: 0, k: 4}, {e: 0, k: 5}, {k: 6, f: 0}], s = 0;
for (var r = 0; r < 3; r++) for (var i = 0; i < objs.length; i++) s += get(objs[i]);
s`, "63"},
		{"arrays", `
function call(a) { return a.push(1) }
function get(a) { return a.extra }
var x = [], y = []; call(x); call(y); y.push = function () { return "own" }; x.extra = "e";
Array.prototype.extra = "proto";
[call(x), call(y), get(x), get(y)].join()`, "2,own,e,proto"},
		{"dictionary mode", `
function get(o) { return o.a }
var o = {a: 1, b: 2}, out = [get(o), get(o)];
delete o.b; out.push(get(o)); o.a = 3; out.push(get(o)); delete o.a; out.push(get(o));
out.join()`, "1,1,1,3,"},
		{"templated namespace", `
function call(o, x) { return o.floor(x) }
var out = [call(Math, 1.5), call(Math, 2.5)];
Math.floor = function () { return "mine" }; out.push(call(Math, 3.5));
out.join()`, "1,2,mine"},
		{"same shape, other prototype", `
function A() {} A.prototype.f = function () { return "a" };
function B() {} B.prototype.f = function () { return "b" };
function call(o) { return o.f() }
[call(new A()), call(new B()), call(new A()), call(new B())].join()`, "a,b,a,b"},
		{"added in order", `
function mk(i) { var o = {}; o.a = i; o.b = i * 2; o.c = i * 3; return o }
var s = []; for (var i = 0; i < 4; i++) { var o = mk(i); s.push(Object.keys(o).join("") + o.a + o.b + o.c) }
s.join()`, "abc000,abc123,abc246,abc369"},
		{"arguments", `
function f(a) { var out = [arguments.length, arguments[0]]; a = "changed"; out.push(arguments[0], arguments.callee === f); return out.join() }
function g() { "use strict"; return arguments.length + ":" + [...arguments].join("") }
[f(1), f(2, 3), g(), g(4, 5), g(6)].join("|")`, "1,1,changed,true|2,2,changed,true|0:|2:45|1:6"},
		{"arguments' symbols", `
function f() { return [typeof arguments[Symbol.iterator], Object.getOwnPropertySymbols(arguments).length, Array.from(arguments).join(""), Reflect.ownKeys(arguments).length].join() }
function g() { delete arguments[Symbol.iterator]; return typeof arguments[Symbol.iterator] }
function h() { "use strict"; return Object.getOwnPropertySymbols(arguments).length + typeof arguments[Symbol.iterator] }
[f(1, 2), g(), h()].join("|")`, "function,1,12,5|undefined|1function"},
		{"typed arrays", `
function len(a) { return a.length }
var a = new Float64Array(3), b = new Uint8Array(5), out = [len(a), len(b), len(a)];
Object.defineProperty(Float64Array.prototype, "length", {get: function () { return "mine" }, configurable: true});
out.push(len(a), len(b)); delete Float64Array.prototype.length; out.push(len(a));
a.Infinity = 1; out.push(a.Infinity, a.NaN, a["-0"]);
out.join()`, "3,5,3,mine,5,3,,,"},
		{"__proto__ set", `
function set(o, v) { o.__proto__ = v }
var p = {q: 1}, a = {}, b = {}; set(a, p); set(b, p);
[a.q, b.q, Object.keys(a).length].join()`, "1,1,0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := New()
			v, err := r.RunString(c.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// Objects of many shapes, adding names in many orders, and many names:
// they're all still found (dictionary mode, the shapes' indexes).
func TestShapesMany(t *testing.T) {
	r := New()
	v, err := r.RunString(`
var bad = 0;
for (var i = 0; i < 300; i++) {
	var o = {};
	for (var j = 0; j < (i % 90); j++) o["k" + ((i * 7 + j * 13) % 97)] = j;
	for (var j = 0; j < (i % 90); j++) if (o["k" + ((i * 7 + j * 13) % 97)] !== j) bad++;
	if (Object.keys(o).length !== (i % 90)) bad++;
}
var big = {}; for (var i = 0; i < 1000; i++) big["p" + i] = i;
for (var i = 0; i < 1000; i++) if (big["p" + i] !== i) bad++;
bad`)
	if err != nil {
		t.Fatal(err)
	}
	if v.ToInteger() != 0 {
		t.Errorf("%d lookups wrong", v.ToInteger())
	}
}

// Objects starting with many different names (a page's thousands of
// kinds of object) are still in shape mode, and cached.
func TestShapesManyFirstNames(t *testing.T) {
	r := New()
	if _, err := r.RunString(`for (var i = 0; i < 500; i++) { var o = {}; o["first" + i] = i }`); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`({x: 1, y: 2})`)
	if err != nil {
		t.Fatal(err)
	}
	if b := v.(*Object).self.(*baseObject); b.values.dict != nil {
		t.Error("in dictionary mode")
	}
}
