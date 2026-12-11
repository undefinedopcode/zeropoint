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
	return [x + y * x - y, (x - y) / (y + x), x % y + -x, (x << y) ^ (x >>> 3) | ~y, (x & y) + (x | 1) * (y >> 2),
		o.a * o.b + o.a, -o.a % (o.b - 1), +x * 2 + 0.5, x * y * y * x / 3, (x ^ y) >>> 0];
}
var out = [];
for (var x of vals) for (var y of vals) {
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
out.length ? out.slice(0, 10).join(" ") : got.join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "8 2 15 61 30 37 ReferenceError"; got != want {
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
