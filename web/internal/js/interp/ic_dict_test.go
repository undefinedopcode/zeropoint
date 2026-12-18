package interp

import "testing"

// Inline caches of absent properties and of dictionary objects' (the
// global object's, and those with many properties) see every change that
// makes them stale: one site read before and after each.
func TestICAbsentAndDictionary(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"absent, then own", `function g(o) { return o.x; }
var o = {a: 1}, r = [g(o), g(o)]; o.x = 2; r.push(g(o)); r.join()`, ",,2"},
		{"absent, then on the prototype", `function g(o) { return o.x; }
function C() {} var o = new C(), r = [g(o), g(o)]; C.prototype.x = 3; r.push(g(o));
Object.prototype.y = 1; r.push(g(o)); delete C.prototype.x; r.push(g(o)); r.join()`, ",,3,3,"},
		{"absent, then on Object.prototype", `function g(o) { return o.zz; }
var o = {}, r = [g(o), g(o)]; Object.prototype.zz = 4; r.push(g(o)); delete Object.prototype.zz; r.push(g(o)); r.join()`, ",,4,"},
		{"absent, then a new prototype", `function g(o) { return o.x; }
var o = {}, r = [g(o), g(o)]; Object.setPrototypeOf(o, {x: 5}); r.push(g(o)); r.join()`, ",,5"},
		{"a proxy prototype's trap runs every time", `var n = 0; function g(o) { return o.x; }
var o = Object.create(new Proxy({}, {get: function () { n++; return n; }})); [g(o), g(o), g(o)].join()`, "1,2,3"},
		{"a dictionary's values, deletes and re-adds", `function g(o) { return o.k5; }
var o = {}; for (var i = 0; i < 200; i++) o["k" + i] = i;
var r = [g(o), g(o)]; o.k5 = "v"; r.push(g(o)); delete o.k5; r.push(g(o)); o.other = 7; r.push(g(o));
o.k5 = "back"; r.push(g(o)); r.join()`, "5,5,v,,,back"},
		{"a dictionary's freed slot reused by another key", `function g(o) { return o.k1; }
var o = {}; for (var i = 0; i < 200; i++) o["k" + i] = i;
var r = [g(o), g(o)]; delete o.k1; o.fresh = "f"; r.push(g(o), o.fresh); r.join()`, "1,1,,f"},
		{"a dictionary made an accessor", `function g(o) { return o.k3; }
var o = {}; for (var i = 0; i < 200; i++) o["k" + i] = i;
var r = [g(o), g(o)]; Object.defineProperty(o, "k3", {get: function () { return "got"; }}); r.push(g(o)); r.join()`, "3,3,got"},
		{"a dictionary's new prototype", `function g(o) { return o.p; }
var o = {}; for (var i = 0; i < 200; i++) o["k" + i] = i;
var r = [g(o), g(o)]; Object.setPrototypeOf(o, {p: "proto"}); r.push(g(o)); r.join()`, ",,proto"},
		{"a dictionary prototype", `function g(o) { return o.k9; }
var p = {}; for (var i = 0; i < 200; i++) p["k" + i] = i; var o = Object.create(p);
var r = [g(o), g(o)]; p.k9 = "n"; r.push(g(o)); delete p.k9; r.push(g(o)); r.join()`, "9,9,n,"},
		{"globals", `function g() { return typeof later === "undefined" ? "none" : later; }
var r = [g(), g(), undefined === void 0]; globalThis.later = "set"; r.push(g()); delete globalThis.later; r.push(g()); r.join()`, "none,none,true,set,none"},
		{"an undeclared global still throws", `function g() { return nope; } var r = []; for (var i = 0; i < 2; i++) { try { g(); } catch (e) { r.push(e.name); } }
globalThis.nope = 1; r.push(g()); r.join()`, "ReferenceError,ReferenceError,1"},
	}
	for _, c := range cases {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// for-in's keys cached by shape: right after every change that alters
// them (own and inherited keys added, deleted, made non-enumerable,
// elements, a new prototype), and deletions during a loop honoured.
func TestForInCache(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"own and inherited, shadowing", `function C() { this.a = 1; this.b = 2; } C.prototype.c = 3; C.prototype.a = 0;
function keys(o) { var r = []; for (var k in o) r.push(k); return r.join(""); }
var x = new C(), r = [keys(x), keys(x)]; C.prototype.d = 4; r.push(keys(x));
Object.defineProperty(C.prototype, "c", {enumerable: false}); r.push(keys(x));
x.e = 5; r.push(keys(x)); delete x.e; r.push(keys(x)); r.join()`, "abc,abc,abcd,abd,abed,abd"},
		{"elements, own and inherited", `function keys(o) { var r = []; for (var k in o) r.push(k); return r.join(""); }
var p = {q: 1}, o = Object.create(p); o.z = 2; var r = [keys(o), keys(o)]; o[0] = "x"; r.push(keys(o));
var o2 = Object.create(p); o2.z = 1; r.push(keys(o2)); p[1] = 1; r.push(keys(o2)); r.join()`, "zq,zq,0zq,zq,z1q"},
		{"Object.prototype gains a key", `function keys(o) { var r = []; for (var k in o) r.push(k); return r.join(""); }
var o = {m: 1}, r = [keys(o), keys(o)]; Object.prototype.extra = 1; r.push(keys(o)); delete Object.prototype.extra; r.push(keys(o)); r.join()`, "m,m,mextra,m"},
		{"a new prototype", `function keys(o) { var r = []; for (var k in o) r.push(k); return r.join(""); }
var o = {m: 1}, r = [keys(o), keys(o)]; Object.setPrototypeOf(o, {n: 1}); r.push(keys(o)); r.join()`, "m,m,mn"},
		{"deleted during the loop", `var o = {a: 1, b: 2, c: 3}, r = []; for (var k in o) { r.push(k); delete o.b; }
var p = {x: 1}, q = Object.create(p); q.y = 1; for (var k in q) { r.push(k); delete p.x; }
for (var k in o) r.push(k); r.join("")`, "acyac"},
		{"a proxy in the chain", `var n = 0, o = Object.create(new Proxy({}, {ownKeys: function () { n++; return []; }})); o.a = 1;
for (var k in o); for (var k in o); n`, "2"},
	}
	for _, c := range cases {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// Writing an element: one that's there is set in place, even when some
// prototype has elements; a hole or a new index still finds a
// prototype's setter.
func TestPutIndexWithIndexedPrototypes(t *testing.T) {
	got := eval(t, `var log = ""; Object.defineProperty(Array.prototype, 0, {set: function (v) { log += ",set" + v; }, configurable: true});
Object.defineProperty(Array.prototype, 3, {set: function (v) { log += ",three" + v; }, configurable: true});
var packed = [5, 6], holey = [, 7], floats = [1.5, 2.5], frozen = Object.freeze([9]);
packed[0] = 1; holey[0] = 2; holey[1] = 8; floats[0] = 3; packed[3] = 4; (function () { "use strict"; try { frozen[0] = 1; } catch (e) { log += "," + e.name; } })();
delete Array.prototype[0]; delete Array.prototype[3];
[log.slice(1), packed.join(), holey.join(), floats.join(), frozen[0], packed.length].join("|")`)
	if want := "set2,three4,TypeError|1,6|,8|3,2.5|9|2"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Writes to globals through the cache: right after the global's made
// read-only, deleted, or turned into an accessor, strict and sloppy.
func TestGlobalWriteCache(t *testing.T) {
	for _, pad := range []string{"", "for (var k = 0; k < 200; k++) globalThis['pad' + k] = k;"} { // (a page's global is a dictionary)
		globalWriteCache(t, pad)
	}
}

func globalWriteCache(t *testing.T, pad string) {
	got := eval(t, pad+`var g = 0, log = "";
function w(v) { g = v; } function ws(v) { "use strict"; g = v; }
function try_(f, v) { try { f(v); return "ok"; } catch (e) { return e.name; } }
w(1); w(2); ws(3); ws(4); log += g;
Object.defineProperty(globalThis, "g", {writable: false}); w(5); log += "," + g + try_(ws, 6) + g;
Object.defineProperty(globalThis, "h", {value: 1, writable: true, configurable: true});
function wh(v) { "use strict"; h = v; } wh(1); wh(2); log += "," + h; delete globalThis.h; log += try_(wh, 3);
Object.defineProperty(globalThis, "h", {set: function (v) { log += ",set" + v; }, configurable: true}); wh(4);
var many = 0; for (var i = 0; i < 50; i++) many += i; log += "," + many + "," + i; log`)
	if want := "4,4TypeError4,2ReferenceError,set4,1225,50"; got != want {
		t.Errorf("%q: got %q, want %q", pad, got, want)
	}
}

// A dictionary object's property written through the cache: not after
// it's made read-only, or an accessor.
func TestDictionaryWriteCache(t *testing.T) {
	got := eval(t, `"use strict"; var o = {}; for (var i = 0; i < 200; i++) o["k" + i] = i;
function w(v) { o.k7 = v; } var log = ""; w(1); w(2); log += o.k7;
Object.defineProperty(o, "k7", {writable: false}); try { w(3); } catch (e) { log += e.name; } log += o.k7;
Object.defineProperty(o, "k8", {set: function (v) { log += "set" + v; }}); (function (v) { o.k8 = v; })(1); (function (v) { o.k8 = v; })(2);
log`)
	if want := "2TypeError2set1set2"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
