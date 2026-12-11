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
// Truth: of elements, fields and arithmetic, each way.
var things = [0, -0, NaN, 1, "", "a", null, undefined, {}, [], 0n, 2n, Symbol()], truths = [];
function truth(a, o, i) {
	var r = 0;
	if (a[i]) r |= 1;
	if (!a[i]) r |= 2;
	if (o.v) r |= 4;
	while (a[i] & 1) { r |= 8; break; }
	if (!(i * 2 - 1)) r |= 16;
	return r;
}
for (var k = 0; k < things.length; k++) {
	try { truths.push(truth(things, {v: things[k]}, k)) } catch (e) { truths.push(e.name) }
}
truths.push(truth([1, , 3], {}, 1), truth([5], {}, 7));
got.push(truths.join(","));
// Element stores: arrays (there, holes, past the end, frozen, setters),
// typed arrays (and BigInt ones), and a value that's read.
function st(a, i, v) { a[i] = v * 2; a[i + 1] = a[i]; var t = a[i]; return t; }
var stores = [];
var plain = [1, 2, 3], holey = [1, , 3], frozen = Object.freeze([1, 2, 3]), sparse = [];
sparse[1000000] = 1;
var setter = [1, 2, 3], log = [];
Object.defineProperty(setter, 1, {set(v) { log.push(v) }, get() { return 9 }});
var f32 = new Float32Array(3), u8 = new Uint8Array(3), big = new BigInt64Array(3);
for (var a of [plain, holey, frozen, sparse, setter, f32, u8]) {
	try { stores.push(st(a, 0, 1.3), st(a, 1, 200), st(a, 5, 1)) } catch (e) { stores.push(e.name) }
	stores.push(JSON.stringify(Array.from(a.length > 10 ? [] : a)));
}
try { big[0] = 5 } catch (e) { stores.push(e.name) }
(function () { "use strict"; try { frozen[0] = 7 } catch (e) { stores.push(e.name) } })();
stores.push(log.join("/"));
got.push(stores.join(" "));
// j += i, as the sieve's.
var sum = 0;
for (var j = 0; j < 100; j += 7) sum += j;
got.push(sum);
// Math's functions (fused: Math.f(x) * 1), and as values (not).
var mfs = ["abs", "acos", "acosh", "asin", "asinh", "atan", "atanh", "cbrt", "ceil", "cos", "cosh", "exp", "expm1", "floor", "fround", "log", "log1p", "log10", "log2", "sin", "sinh", "sqrt", "tan", "tanh", "trunc", "round", "sign"];
var fused = new Function("x", "return [" + mfs.map(function (f) { return "Math." + f + "(x) * 1" }).join(", ") + "]");
for (var x of vals) {
	var r = fused(x);
	for (var k = 0; k < mfs.length; k++) {
		var g = Math[mfs[k]], w = g(x);
		if (!Object.is(r[k], w)) out.push("Math." + mfs[k] + "(" + x + "): " + r[k] + "/" + w);
	}
}
// Math changed, a getter, shadowed, with; a global's variables (and one
// not yet set, or not there).
function sq(x) { return Math.sqrt(x) + 1 }
var ms = [sq(16)];
var realSqrt = Math.sqrt;
Math.sqrt = function (x) { return -x };
ms.push(sq(16));
Object.defineProperty(Math, "sqrt", {get() { n++; return realSqrt }, configurable: true});
ms.push(sq(16), n);
Object.defineProperty(Math, "sqrt", {value: realSqrt, writable: true, configurable: true});
ms.push(sq(16), (function () { var Math = {sqrt: function () { return 0 }}; return Math.sqrt(4) + 1 })());
with ({Math: {sqrt: function () { return 7 }}}) ms.push(Math.sqrt(4) * 1);
var gv = 3;
function useG(x) { return gv * x + 1 }
ms.push(useG(2));
try { (function () { return gl * 2 + 1 })() } catch (e) { ms.push(e.name) }
try { (function () { return notThere * 2 + 1 })() } catch (e) { ms.push(e.name) }
got.push(ms.join(" "));
// Fields stored: plain, setters, read-only (and strict), += on
// elements of typed arrays, and where an error's thrown.
var fs = [], so = {x: 1, get y() { return 2 }, set y(v) { fs.push("set " + v) }};
Object.defineProperty(so, "ro", {value: 5, writable: false});
function upd(o, k) { o.x -= k * 2; o.y += k * 3; o.ro *= k + 1; return o.x }
fs.push(upd(so, 2), so.ro);
function updStrict(o, k) { "use strict"; o.x += k * 1; o.ro *= k + 1 }
try { updStrict(so, 1) } catch (e) { fs.push(e.name, e.stack.split("\n")[1].trim()) }
var ct = new Float64Array(4), cb = [1, 2, 3, 4];
function mm(n) { for (var i = 0; i < 2; i++) for (var j = 0; j < 2; j++) { ct[i * n + j] += cb[j * n + i] * 2; cb[i * n + j] -= i + j; } }
mm(2); mm(2);
fs.push(Array.from(ct).join(","), cb.join(","));
got.push(fs.join(" "));
// Lengths, prototypes' fields, and let loops.
var ls = [];
function lens(a) { var s = 0; for (let i = 0; i < a.length; i++) s += a[i] * 1; return s + a.length * 1 }
var t8 = new Uint8Array([1, 2, 3]), t8b = new Uint8Array([4, 5]);
ls.push(lens([1, 2, 3]), lens(t8));
var TA = Object.getPrototypeOf(Uint8Array.prototype), lenDesc = Object.getOwnPropertyDescriptor(TA, "length");
Object.defineProperty(TA, "length", {get() { n++; return 1 }, configurable: true});
ls.push(lens(t8), n);
Object.defineProperty(TA, "length", lenDesc);
Object.defineProperty(t8b, "length", {value: 1});
ls.push(lens(t8b), lens(t8));
function P() {} P.prototype.k = 10; Object.defineProperty(P.prototype, "g", {get() { n++; return 3 }});
function pf(o) { var r = o.k * 2 + 1; if (o.missing) r = 0; return r + o.g * 1 }
var po = new P();
ls.push(pf(po), pf(po), n);
P.prototype.k = 20;
ls.push(pf(po));
function tdz() { var r = []; for (let i = 0; i < 3; i++) r.push(i); try { q++; } catch (e) { r.push(e.name) } let q = 1; for (let j = 5; j > 3; j--) r.push(j); return r.join("") }
ls.push(tdz());
got.push(ls.join(" "));
var result = out.length ? out.slice(0, 10).join(" ") : got.join(" ");
let gl = 1;
result`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "8 2 15 61 30 37 ReferenceError 3 193 2 5 1 -33 NaN NaN NaN -12 8 "+
		"2,2,2,13,2,5,2,2,5,5,TypeError,TypeError,TypeError,2,2 "+
		"2.6 400 2 [2.6,400,400,null,null,2,2] 2.6 400 2 [2.6,400,400,null,null,2,2] 1 2  [1,2,3] 2.6 400 2 [] "+
		"2.6 9 2 [2.6,9,9,null,null,2,2] 2.5999999046325684 400  [2.5999999046325684,400,400] 2 144  [2,144,144] "+
		"TypeError TypeError 2.6/400 735 5 -15 5 6 5 1 7 7 ReferenceError ReferenceError "+
		"set 8 -3 5 TypeError at updStrict (<eval>:134:58(16)) 4,10,2,12 1,0,1,0 "+
		"9 9 2 9 5 9 24 24 11 44 012ReferenceError54"; got != want {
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
