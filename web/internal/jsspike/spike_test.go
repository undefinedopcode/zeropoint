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
	names := []string{"closures", "object-alloc", "fib-recursive", "proto-dispatch", "property-polymorphic", "arith-int", "arith-float", "sieve"}
	if o := os.Getenv("ZZ_ONLY"); o != "" {
		names = strings.Split(o, ",")
	}
	r := sobek.New()
	if _, err := r.RunString(string(src)); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("%-22s %9s %9s %6s %10s %10s\n", "kernel", "fork ms", "spike ms", "ratio", "fork alloc", "spike alloc")
	var lf, ls float64
	var n int
	for _, name := range names {
		r.Set("__name", name)
		v, err := r.RunString(`BENCH[__name].f.toString()`)
		if err != nil {
			t.Fatal(err)
		}
		fsrc := v.String()
		bn, _ := r.RunString(`BENCH[__name].n`)
		arg := int64(math.Max(1, math.Round(float64(bn.ToInteger())*0.1)))
		if name == "fib-recursive" {
			arg = bn.ToInteger() - 5
		}
		// The fork.
		fv, err := r.RunString("(" + fsrc + ")")
		if err != nil {
			t.Fatal(err)
		}
		ffn, _ := sobek.AssertFunction(fv)
		var forkRes float64
		forkT, forkA := measure(runs, func() {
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
		spikeT, spikeA := measure(runs, func() {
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
		fmt.Printf("%-22s %9.2f %9.2f %5.2fx %10.0f %10.0f\n", name, forkT, spikeT, forkT/spikeT, forkA, spikeA)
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
	fn() // (warm)
	var best time.Duration
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	m0 := ms.Mallocs
	for i := 0; i < runs; i++ {
		st := time.Now()
		fn()
		if d := time.Since(st); i == 0 || d < best {
			best = d
		}
	}
	runtime.ReadMemStats(&ms)
	return float64(best.Microseconds()) / 1000, float64(ms.Mallocs-m0) / float64(runs)
}
