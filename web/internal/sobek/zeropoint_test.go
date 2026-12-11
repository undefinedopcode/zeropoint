package sobek

import "testing"

// Tests for zeropoint's changes to sobek (PATCHES.md).

func runJS(t *testing.T, src string) string {
	t.Helper()
	vm := New()
	v, err := vm.RunString(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return v.String()
}

// Extra arguments don't land in a function's own variables when its
// parameters and variables are captured (stashed).
func TestExtraArgsNotInVars(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`function f(k) { var v; return function () { if (v === undefined) v = k * 10; return v; }; } f(1, 99)()`, "10"},
		{`var out = []; [1, 2, 3].forEach(function (k) { var v; out.push(function () { if (v === undefined) v = k * 10; return v; }); }); out.map(function (f) { return f(); }).join(" ")`, "10 20 30"},
		{`function g(a) { var b, c; return function () { return [a, b, c, arguments.length].join(); }; } g(1, 2, 3, 4)()`, "1,,,0"},
		{`function h(a) { var b; return function () { return [a, b].join() + "|" + h2(); }; function h2() { return arguments.length; } } h(1, 2, 3)()`, "1,|0"},
		{`function k(a) { var b; var r = function () { return b; }; return String(r()) + " " + arguments.length + " " + arguments[2]; } k(1, 2, 3)`, "undefined 3 3"},
	} {
		if got := runJS(t, c.src); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

// Arithmetic's and bitwise operations' fast paths agree with the slow.
func TestNumberFastPaths(t *testing.T) {
	r := New()
	v, err := r.RunString(`
var vals = [0, -0, 1, -1, 2.5, -2.5, 255, 256, -257, 2147483647, 2147483648, -2147483649, 4294967296, 9007199254740991, -9007199254740992, 1e300, -1e-300, NaN, Infinity, -Infinity, 0.1];
var out = [];
for (var x of vals) for (var y of vals) {
	var o = {valueOf() { return x }}; // the slow path's answer
	out.push(Object.is(x + y, o + y), Object.is(x - y, o - y), Object.is(x * y, o * y), Object.is(x / y, o / y),
		(x << y) === (o << y), (x >> y) === (o >> y), (x >>> y) === (o >>> y), (x & y) === (o & y), (x | y) === (o | y), (x ^ y) === (o ^ y),
		(x < y) === (o < y), (x <= y) === (o <= y), (x > y) === (o > y), (x >= y) === (o >= y));
}
out.indexOf(false) + " " + (0x7fffffff << 1) + " " + (-1 >>> 0) + " " + (4294967297 | 0) + " " + (1/(-0 * 1)) + " " + (1/(0 / -5))`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "-1 -2 4294967295 1 -Infinity -Infinity"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Host values: an object's own, a proxy's its target's, never seen by
// scripts.
func TestHost(t *testing.T) {
	r := New()
	o := r.NewObject()
	if !o.SetHost(42) || o.Host() != 42 {
		t.Fatal("not kept")
	}
	p := r.NewProxy(o, &ProxyTrapConfig{})
	pp := r.NewProxy(r.ToValue(p).(*Object), &ProxyTrapConfig{})
	if r.ToValue(p).(*Object).Host() != 42 || r.ToValue(pp).(*Object).Host() != 42 {
		t.Error("a proxy's isn't its target's")
	}
	r.Set("o", o)
	v, _ := r.RunString(`Object.getOwnPropertyNames(o).length + Object.getOwnPropertySymbols(o).length + " " + (Object.create(o) === null)`)
	if v.String() != "0 false" {
		t.Errorf("seen: %s", v)
	}
	c, _ := r.RunString(`Object.create(o)`)
	if c.(*Object).Host() != nil {
		t.Error("inherited")
	}
}

// An array's new elements go to a setter of the prototype chain's for
// their index, once there is one (and not before).
func TestArrayProtoIndexes(t *testing.T) {
	r := New()
	v, err := r.RunString(`
var a = [], got = [];
a[0] = 1; a.push(2);
Object.defineProperty(Array.prototype, "2", {set(v) { got.push("A" + v) }, configurable: true});
a[2] = 3; a.push(4);
delete Array.prototype[2];
a[2] = 5;
Object.defineProperty(Object.prototype, "7", {set(v) { got.push("O" + v) }, configurable: true});
a[7] = 6;
var p = Object.create(Array.prototype); var b = []; Object.setPrototypeOf(b, p); Object.defineProperty(p, "0", {set(v) { got.push("P" + v) }});
b[0] = 7; b[1] = 8;
delete Object.prototype[7];
[got.join(), a.length, a[2], b.length].join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "A3,A4,O6,P7 3 5 2"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
