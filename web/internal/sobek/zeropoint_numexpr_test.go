package sobek

import (
	"strings"
	"testing"
)

// Number expressions give what their instructions one by one do, for
// every kind of number, and fall back (once, with its effects once) for
// what isn't one.
func TestNumExprs(t *testing.T) {
	r := New()
	v, err := r.RunString(`
var vals = [0, -0, 1, -1, 2.5, -2.5, 255, 65536, 2147483647, 2147483648, -2147483649, 4294967297, 9007199254740991, 1e300, -1e-300, NaN, Infinity, -Infinity, 0.1, 3];
function fast(x, y, o) {
	var t = x * y + 1;
	t = t * 2 - x;
	let u = (t & 7) + (x >> 1);
	var w = (function () { return x * u - y % 3 })();
	return [t, u, w, x + y * x - y, (x - y) / (y + x), x % y + -x, (x << y) ^ (x >>> 3) | ~y, (x & y) + (x | 1) * (y >> 2),
		o.a * o.b + o.a, -o.a % (o.b - 1), +x * 2 + 0.5, x * y * y * x / 3, (x ^ y) >>> 0];
}
// Conditions (fused, as an if's) and the same as values (not).
function conds(x, y) {
	var r = 0;
	if (x < y) r |= 1;
	if (x <= y) r |= 2;
	if (x > y + 0) r |= 4;
	if (x * 1 >= y) r |= 8;
	if (x == y) r |= 16;
	if (x != y) r |= 32;
	if (x === y) r |= 64;
	if (x !== y) r |= 128;
	return r;
}
function condVals(x, y) {
	var c = [x < y, x <= y, x > y + 0, x * 1 >= y, x == y, x != y, x === y, x !== y], r = 0;
	for (var k = 0; k < c.length; k++) if (c[k] === true) r |= 1 << k;
	return r;
}
var out = [];
for (var x of vals) for (var y of vals) {
	if (conds(x, y) !== condVals(x, y)) out.push("cond " + x + "," + y + ": " + conds(x, y) + "/" + condVals(x, y));
	var X0 = {valueOf() { return x }};
	if ((conds(X0, y) & 15) !== (condVals(x, y) & 15)) out.push("cond valueOf " + x + "," + y);
	var f = fast(x, y, {a: x, b: y});
	// The same with operands that aren't numbers (each a valueOf): the
	// instructions one by one.
	var X = {valueOf() { return x }}, Y = {valueOf() { return y }};
	var g = fast(X, Y, {a: X, b: Y});
	for (var k = 0; k < f.length; k++) if (!Object.is(f[k], g[k])) out.push(x + "," + y + ":" + k + ":" + f[k] + "/" + g[k]);
}
// Getters, and their effects (once).
var n = 0, o = {get a() { n++; return 2 }, b: 3};
var got = [o.a * o.b + o.a, n];
// Strings: + concatenates.
var s = "1", t = 2;
got.push(s + t * 3 - 1, t * 3 + s);
// A closure's variables, and arguments not passed.
function outer(k) { var m = 4; return function (z) { return k * m + k * 2 + (z | 0) * 1 }; }
got.push(outer(5)(), outer(5)(7));
// TDZ.
try { (function () { var r = q * 2 + 1; let q = 3; return r })() } catch (e) { got.push(e.name) }
// Elements: arrays (holes, getters, the prototype's), typed arrays,
// indexes out of range or not ints, and objects in arrays.
function el(a, i, j) { return a[i] * 2 + a[j] - a[i + j] }
var arr = [1, 2, 3, 4], holes = [1, , 3], ta = new Float64Array([0.5, 1.5, 2.5]), ia = new Int32Array([7, -8, 9]);
Object.defineProperty(holes, 3, {get() { n++; return 10 }});
Array.prototype[1] = 100;
got.push(el(arr, 1, 2), el(holes, 1, 2), el(holes, 0, 3), n, el(ta, 0, 2), el(ia, 1, 1), el(arr, 0.5, 1), el(arr, -1, 1), el(ta, 2, 1));
delete Array.prototype[1];
var bs = [{x: 1, m: 2}, {x: 5, m: 3}];
function d(i, j) { return (bs[i].x - bs[j].x) * bs[j].m }
got.push(d(0, 1), d(1, 0));
out.length ? out.slice(0, 10).join(" ") : got.join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "8 2 15 61 30 37 ReferenceError 3 193 2 5 1 -33 NaN NaN NaN -12 8"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// They're made.
	p, _ := Compile("", `function f(a, b, o) { return a * b + o.x * (a - b) >> 2 }`, false)
	var dump strings.Builder
	var fused bool
	for _, ins := range p.code {
		if nf, ok := ins.(*newFunc); ok {
			for _, c := range nf.prg.code {
				if _, ok := c.(*numExpr); ok {
					fused = true
				}
			}
		}
	}
	if !fused {
		p.dumpCode(func(f string, a ...interface{}) { dump.WriteString(f + "\n") })
		t.Errorf("no number expression made")
	}
}
