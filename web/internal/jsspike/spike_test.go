package jsspike

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

func TestBasics(t *testing.T) {
	for _, c := range []struct {
		src  string
		want float64
	}{
		{"1 + 2 * 3", 7},
		{"(function (n) { var s = 0; for (var i = 0; i < n; i++) s += i; return s; })(10)", 45},
		{"(function () { function mk(k) { return function (x) { return x + k; }; } return mk(3)(4); })()", 7},
		{"(function () { var o = { a: 1, b: 2 }; o.c = 3; return o.a + o.b + o.c; })()", 6},
		{"(function () { function P(a) { this.a = a; } P.prototype.get = function () { return this.a; }; return new P(5).get(); })()", 5},
		{"(function () { var a = new Array(3); a[1] = 4; return (a[0] || 2) + a[1]; })()", 6},
		{"(function () { function f(k) { return k < 2 ? k : f(k - 1) + f(k - 2); } return f(10); })()", 55},
		{"(function () { var x = 2147483647; x = x + 1; return x; })()", 2147483648},
		{"(function () { var c = 0; function inc() { c++; } inc(); inc(); return c; })()", 2},
		{"(function () { var s = 0; for (var i = 0; i < 10; i++) { if (i === 5) break; if (i & 1) continue; s += i; } return s; })()", 6},
		// Exceptions.
		{"(function () { try { throw 3; } catch (e) { return e + 1; } })()", 4},
		{"(function () { var s = 0; try { s += 1; } finally { s += 10; } return s; })()", 11},
		{"(function () { var s = 0; try { try { throw 2; } finally { s += 10; } } catch (e) { s += e; } return s; })()", 12},
		{"(function () { var s = 0; try { throw 1; } catch (e) { s += e; } finally { s += 10; } return s; })()", 11},
		{"(function () { function f() { throw new Error('x'); } try { f(); } catch (e) { return e instanceof Error ? 1 : 2; } })()", 1},
		{"(function () { function f(n) { if (n === 0) throw 7; return f(n - 1); } try { return f(50); } catch (e) { return e; } })()", 7},
		{"(function () { try { var u; u.x = 1; } catch (e) { return e instanceof Error ? 5 : 6; } })()", 5},
		{"(function () { function f() { return f(); } try { f(); } catch (e) { return 9; } })()", 9},
		{"(function () { var s = 0; for (var i = 0; i < 5; i++) { try { if (i & 1) throw i; s += 1; } catch (e) { s += 100; } } return s; })()", 203},
		// Accessors.
		{"(function () { var o = { a: 2, get b() { return this.a * 10; } }; return o.b + o.b; })()", 40},
		{"(function () { var o = { _v: 0, set v(x) { this._v = x + 1; }, get v() { return this._v; } }; o.v = 4; o.v = 5; return o.v; })()", 6},
		{"(function () { var p = { get g() { return this.k; } }; var a = Object.create(p); a.k = 3; var b = Object.create(p); b.k = 4; var s = 0; for (var i = 0; i < 6; i++) s += (i & 1 ? a : b).g; return s; })()", 21},
		{"(function () { var log = 0; var p = { set x(v) { log += v; } }; var o = Object.create(p); o.x = 5; o.x = 6; return log + (o.x === undefined ? 100 : 0); })()", 111},
		{"(function () { var p = {}; var o = Object.create(p); var s = 0; for (var i = 0; i < 3; i++) { var q = Object.create(p); q.y = i; s += q.y; } return s; })()", 3},
		{"(function () { var o = { get t() { throw 8; } }; try { return o.t; } catch (e) { return e; } })()", 8},
		// Classes.
		{"(function () { class A { constructor(x) { this.x = x; } get2() { return this.x * 2; } } return new A(4).get2(); })()", 8},
		{"(function () { class A { constructor(x) { this.x = x; } f() { return 1; } } class B extends A { constructor() { super(5); this.y = 2; } f() { return super.f() + this.x + this.y; } } return new B().f(); })()", 8},
		{"(function () { class A { get t() { return this.v + 1; } static mk(v) { var a = new A(); a.v = v; return a; } } return A.mk(9).t; })()", 10},
		{"(function () { class A { #n = 3; n() { return this.#n; } inc() { this.#n += 2; } } var a = new A(); a.inc(); return a.n(); })()", 5},
		{"(function () { class A { constructor(a, b) { this.s = a + b; } } class B extends A { k = 1; } var b = new B(2, 3); return b.s + b.k + (b instanceof A ? 10 : 0); })()", 16},
		{"(function () { class A { static s() { return 4; } } class B extends A {} return B.s(); })()", 4},
		{"(function () { class A { set v(x) { this._v = x * 3; } get v() { return this._v; } } var a = new A(); a.v = 2; return a.v; })()", 6},
		{"(function () { var C = class { m() { return 7; } }; return new C().m(); })()", 7},
		// arguments.
		{"(function () { function f() { var t = 0; for (var i = 0; i < arguments.length; i++) t += arguments[i]; return t; } return f(1, 2, 3) + f(); })()", 6},
		{"(function () { function f(a) { var x = arguments; return x.length * 10 + x[1]; } return f(1, 7); })()", 27},
		{"(function () { function f(a, b) { return a * b + arguments.length; } return f.apply(null, [3, 4]); })()", 14},
		{"(function () { function f() { function g() { return arguments.length; } return g(1, 2, 3) * 10 + arguments.length; } return f(9); })()", 31},
		{"(function () { var o = { k: 2, f: function (a, b) { return this.k * a + b; } }; var b = o.f.bind(o, 3); return b(4) + Math.max.apply(Math, [1, 9, 4]); })()", 19},
		// delete, dictionaries, for-in.
		{"(function () { var o = { a: 1, b: 2, c: 3 }; delete o.b; var s = 0; for (var k in o) s += o[k]; return s + (o.b === undefined ? 10 : 0); })()", 14},
		{"(function () { var s = 0; for (var i = 0; i < 5; i++) { var o = { a: 1 }; o.b = 2; delete o.b; o.c = 3; s += o.a + o.c + (o.b === undefined ? 100 : 0); } return s; })()", 520},
		{"(function () { function P() {} P.prototype.v = 4; var o = new P(); var s = 0; for (var i = 0; i < 4; i++) { if (i === 2) delete P.prototype.v; s += o.v === undefined ? 100 : o.v; } return s; })()", 208},
		{"(function () { var d = {}; for (var i = 0; i < 200; i++) d['k' + i] = i; delete d.k5; var s = 0; for (var k in d) s += d[k]; return s + Object.keys(d).length; })()", 20094},
		{"(function () { var d = {}; for (var i = 0; i < 100; i++) d['k' + i] = i; var s = 0; for (var j = 0; j < 3; j++) { d.k7 = d.k7 + 1; s += d.k7; } return s; })()", 27},
		{"(function () { var o = { a: 1 }; return (o.hasOwnProperty('a') ? 1 : 0) + (o.hasOwnProperty('toString') ? 10 : 0); })()", 1},
		{"(function () { class A { m() {} } var a = new A(); a.x = 1; var n = 0; for (var k in a) n++; return n; })()", 1},
		// let: a binding each iteration, and block scopes.
		{"(function () { var fs = []; for (let i = 0; i < 3; i++) fs.push(function () { return i; }); return fs[0]() * 100 + fs[1]() * 10 + fs[2](); })()", 12},
		{"(function () { var fs = []; for (var i = 0; i < 3; i++) fs.push(function () { return i; }); return fs[0]() * 100 + fs[1]() * 10 + fs[2](); })()", 333},
		{"(function () { var fs = []; for (var i = 0; i < 3; i++) { let j = i * 2; fs.push(function () { return j; }); } return fs[0]() + fs[1]() * 10 + fs[2]() * 100; })()", 420},
		{"(function () { let s = 0; for (let i = 0; i < 3; i++) { (function () { i += 0; s += i; })(); } return s; })()", 3},
		{"(function () { var fs = []; for (let i = 0; i < 10; i++) { let k = i; fs.push(function () { return k; }); if (i === 1) continue; if (i === 3) break; } return fs.length * 100 + fs[3](); })()", 403},
		{"(function () { var r = 0; for (let i = 0; i < 3; i++) { try { let y = i; var f = function () { return y + i; }; if (i === 1) throw f; } catch (e) { r += e() * 10; } r += f(); } return r; })()", 26},
		{"(function () { var o = { a: 1, b: 2 }; var fs = []; for (let k in o) fs.push(function () { return o[k]; }); return fs[0]() * 10 + fs[1](); })()", 12},
		{"(function () { var s = 0; { function f() { return 3; } s = f(); } return s; })()", 3},
		{"(function () { var s = 0; for (var i = 0; i < 3; i++) { let x; if (i === 0) x = 5; s += x === undefined ? 1 : x; } return s; })()", 7},
	} {
		f, err := Compile(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		v, err := New().Run(f)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := v.ToFloat(); got != c.want {
			t.Errorf("%s = %v, want %v", c.src, got, c.want)
		}
	}
}

// TestSpikeVsFork runs jsbench kernels (ZZ_JS=all.js) on this spike and
// on the sobek fork: the same answer, and each's best time and
// allocations per run.
func TestSpikeVsFork(t *testing.T) {
	src, err := os.ReadFile(os.Getenv("ZZ_JS"))
	if err != nil {
		t.Skip("ZZ_JS not set")
	}
	runs := 7
	fmt.Sscan(os.Getenv("ZZ_RUNS"), &runs)
	names := []string{"closures", "object-alloc", "fib-recursive", "proto-dispatch", "property-polymorphic", "try-catch", "accessors", "es6-class", "arguments-apply", "dictionary", "arith-int", "sieve"}
	if o := os.Getenv("ZZ_ONLY"); o != "" {
		names = strings.Split(o, ",")
	}
	r := sobek.New()
	if _, err := r.RunString(string(src)); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("%-22s %9s %9s %6s %10s %10s %9s %9s\n", "kernel", "fork ms", "spike ms", "ratio", "fork alloc", "spike alloc", "fork MB", "spike MB")
	var lf, ls float64
	var n int
	for _, name := range names {
		var fsrc string
		var arg int64
		if x, ok := extraKernels[name]; ok {
			fsrc, arg = x.src, x.n
		} else {
			r.Set("__name", name)
			v, err := r.RunString(`BENCH[__name].f.toString()`)
			if err != nil {
				t.Fatal(err)
			}
			fsrc = v.String()
			bn, _ := r.RunString(`BENCH[__name].n`)
			arg = int64(math.Max(1, math.Round(float64(bn.ToInteger())*0.1)))
			if name == "fib-recursive" {
				arg = bn.ToInteger() - 5
			}
		}
		// The fork.
		fv, err := r.RunString("(" + fsrc + ")")
		if err != nil {
			t.Fatal(err)
		}
		ffn, _ := sobek.AssertFunction(fv)
		var forkRes float64
		forkT, forkA, forkB := measureB(runs, func() {
			x, err := ffn(sobek.Undefined(), r.ToValue(arg))
			if err != nil {
				t.Fatal(err)
			}
			forkRes = x.ToFloat()
		})
		// The spike.
		cf, err := Compile("(" + fsrc + ")")
		if err != nil {
			fmt.Printf("%-22s %9.2f %9s  (%v)\n", name, forkT, "-", err)
			continue
		}
		srt := New()
		sv, err := srt.Run(cf)
		if err != nil {
			fmt.Printf("%-22s %9.2f %9s  (%v)\n", name, forkT, "-", err)
			continue
		}
		var spikeRes float64
		var spikeErr error
		spikeT, spikeA, spikeB := measureB(runs, func() {
			x, err := srt.CallErr(sv.Object(), Undefined, Int(int32(arg)))
			if err != nil {
				spikeErr = err
			}
			spikeRes = x.ToFloat()
		})
		if spikeErr != nil {
			fmt.Printf("%-22s %9.2f %9s  (%v)\n", name, forkT, "-", spikeErr)
			continue
		}
		if spikeRes != forkRes {
			t.Errorf("%s: spike %v, fork %v", name, spikeRes, forkRes)
		}
		fmt.Printf("%-22s %9.2f %9.2f %5.2fx %10.0f %10.0f %9.1f %9.1f\n", name, forkT, spikeT, forkT/spikeT, forkA, spikeA, forkB/1e6, spikeB/1e6)
		lf += math.Log(forkT)
		ls += math.Log(spikeT)
		n++
	}
	if n > 0 {
		fmt.Printf("geomean %.2f -> %.2f ms (%.2fx)\n", math.Exp(lf/float64(n)), math.Exp(ls/float64(n)), math.Exp((lf-ls)/float64(n)))
	}
}

// measure is fn's best time (ms) of runs, and its allocations per run.
func measure(runs int, fn func()) (float64, float64) {
	t, a, _ := measureB(runs, fn)
	return t, a
}

// measureB is measure, and the bytes allocated per run.
func measureB(runs int, fn func()) (float64, float64, float64) {
	fn() // (warm)
	var best time.Duration
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	m0, b0 := ms.Mallocs, ms.TotalAlloc
	for i := 0; i < runs; i++ {
		st := time.Now()
		fn()
		if d := time.Since(st); i == 0 || d < best {
			best = d
		}
	}
	runtime.ReadMemStats(&ms)
	return float64(best.Microseconds()) / 1000, float64(ms.Mallocs-m0) / float64(runs), float64(ms.TotalAlloc-b0) / float64(runs)
}

// extraKernels are kernels of this test's own, in the page's form.
var extraKernels = map[string]struct {
	src string
	n   int64
}{
	"accessors": {`function (n) {
  var proto = { get total() { return this.legs + this.extra; } };
  var objs = [];
  for (var i = 0; i < 4; i++) { var o = Object.create(proto); o.legs = i; o.extra = 1; objs[i] = o; }
  var box = { _v: 0, set v(x) { this._v = x * 2; }, get v() { return this._v; } };
  var s = 0;
  for (var i = 0; i < n; i++) {
    s = (s + objs[i & 3].total) | 0;
    box.v = i & 7;
    s = (s + box.v) | 0;
  }
  return s;
}`, 200000},
}
