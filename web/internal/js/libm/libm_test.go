package libm

import (
	_ "embed"
	"math"
	"strconv"
	"strings"
	"testing"
)

//go:embed testdata/chrome.txt
var chrome string

var one = map[string]func(float64) float64{"sin": Sin, "cos": Cos, "tan": Tan, "asin": Asin, "acos": Acos, "atan": Atan, "exp": Exp,
	"expm1": Expm1, "log": Log, "log2": Log2, "log10": Log10, "log1p": Log1p, "sinh": Sinh, "cosh": Cosh, "tanh": Tanh, "cbrt": Cbrt,
	"acosh": Acosh, "asinh": Asinh, "atanh": Atanh, "sqrt": math.Sqrt}

// Every answer is Chrome's, to the bit.
func TestChrome(t *testing.T) {
	n := 0
	for _, l := range strings.Split(chrome, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || f[0] == "#" {
			continue
		}
		var v []float64
		for _, s := range f[1:] {
			if s == "nan" {
				v = append(v, math.NaN())
				continue
			}
			b, err := strconv.ParseUint(s, 16, 64)
			if err != nil {
				t.Fatal(l, err)
			}
			v = append(v, math.Float64frombits(b))
		}
		want := v[len(v)-1]
		var got float64
		switch f[0] {
		case "pow":
			got = Pow(v[0], v[1])
		case "atan2":
			got = Atan2(v[0], v[1])
		case "hypot":
			got = Hypot(v[:len(v)-1]...)
		default:
			got = one[f[0]](v[0])
		}
		if n++; math.Float64bits(got) != math.Float64bits(want) && !(got != got && want != want) {
			t.Errorf("%s(%v) = %v, want %v", f[0], v[:len(v)-1], got, want)
		}
	}
	if n < 2000 {
		t.Errorf("only %d answers", n)
	}
}

var sink float64

func Benchmark(b *testing.B) {
	for _, k := range []string{"sin", "tan", "exp", "log", "atan", "cbrt"} {
		b.Run(k, func(b *testing.B) {
			for i := range b.N {
				sink = one[k](0.1 + float64(i&1023)*0.01)
			}
		})
	}
	b.Run("pow", func(b *testing.B) {
		for i := range b.N {
			sink = Pow(0.1+float64(i&1023)*0.01, 2.4)
		}
	})
	b.Run("math.Sin", func(b *testing.B) {
		for i := range b.N {
			sink = math.Sin(0.1 + float64(i&1023)*0.01)
		}
	})
	b.Run("math.Pow", func(b *testing.B) {
		for i := range b.N {
			sink = math.Pow(0.1+float64(i&1023)*0.01, 2.4)
		}
	})
}
