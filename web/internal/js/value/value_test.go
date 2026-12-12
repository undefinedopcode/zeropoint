package value

import (
	"math"
	"testing"
	"unsafe"
)

func TestSize(t *testing.T) {
	if s := unsafe.Sizeof(Value{}); s != 16 {
		t.Errorf("a Value is %d bytes, want 16", s)
	}
}

func TestKinds(t *testing.T) {
	h := &Header{Kind: KindObject}
	for _, c := range []struct {
		v    Value
		want Kind
	}{
		{Undefined, KindUndefined}, {Null, KindNull}, {True, KindBool}, {False, KindBool},
		{Int(3), KindInt}, {Float(3), KindFloat}, {Number(3), KindInt}, {Number(3.5), KindFloat},
		{Number(math.Copysign(0, -1)), KindFloat}, {Hole, KindHole}, {FromHeap(unsafe.Pointer(h)), KindObject},
	} {
		if got := c.v.Kind(); got != c.want {
			t.Errorf("%#v: kind %d, want %d", c.v, got, c.want)
		}
	}
	if !FromHeap(unsafe.Pointer(h)).IsHeap() || Null.IsHeap() || Int(1).IsHeap() {
		t.Error("IsHeap")
	}
}

// num reads a number back as a float, checking ints are ints.
func num(t *testing.T, v Value) float64 {
	t.Helper()
	if v.IsInt() && v.AsInt() == 0 && math.Signbit(v.Float64()) {
		t.Error("an int -0")
	}
	return v.Float64()
}

func same(a, b float64) bool {
	if math.IsNaN(a) {
		return math.IsNaN(b)
	}
	return a == b && math.Signbit(a) == math.Signbit(b)
}

func TestArithmetic(t *testing.T) {
	negz := math.Copysign(0, -1)
	inf := math.Inf(1)
	for _, c := range []struct {
		name    string
		got     Value
		want    float64
		wantInt bool
	}{
		{"1+2", Add(Int(1), Int(2)), 3, true},
		{"max+1", Add(Int(math.MaxInt32), Int(1)), 2147483648, false},
		{"min-1", Sub(Int(math.MinInt32), Int(1)), -2147483649, false},
		{"1.5+1.5", Add(Float(1.5), Float(1.5)), 3, false},
		{"6*7", Mul(Int(6), Int(7)), 42, true},
		{"0*-1", Mul(Int(0), Int(-1)), negz, false},
		{"big*big", Mul(Int(1<<20), Int(1<<20)), 1 << 40, false},
		{"6/3", Div(Int(6), Int(3)), 2, true},
		{"7/2", Div(Int(7), Int(2)), 3.5, false},
		{"0/-1", Div(Int(0), Int(-1)), negz, false},
		{"1/0", Div(Int(1), Int(0)), inf, false},
		{"min/-1", Div(Int(math.MinInt32), Int(-1)), 2147483648, false},
		{"7%3", Mod(Int(7), Int(3)), 1, true},
		{"-7%3", Mod(Int(-7), Int(3)), -1, true},
		{"-6%3", Mod(Int(-6), Int(3)), negz, false},
		{"1%0", Mod(Int(1), Int(0)), math.NaN(), false},
		{"5.5%2", Mod(Float(5.5), Int(2)), 1.5, false},
		{"-0", Neg(Int(0)), negz, false},
		{"-min", Neg(Int(math.MinInt32)), 2147483648, false},
		{"-5", Neg(Int(5)), -5, true},
		{"max++", Inc(Int(math.MaxInt32)), 2147483648, false},
		{"2**10", Exp(Int(2), Int(10)), 1024, true},
		{"1**inf", Exp(Int(1), Float(inf)), math.NaN(), false},
		{"-1>>>0", UShr(Int(-1), Int(0)), 4294967295, false},
		{"1<<33", Shl(Int(1), Int(33)), 2, true},
		{"-8>>1", Shr(Int(-8), Int(1)), -4, true},
		{"2^32+5|0", Or(Float(4294967301), Int(0)), 5, true},
		{"NaN&1", And(NaN, Int(1)), 0, true},
		{"~5", Not(Int(5)), -6, true},
	} {
		got := num(t, c.got)
		if !same(got, c.want) || c.got.IsInt() != c.wantInt {
			t.Errorf("%s = %v (int %v), want %v (int %v)", c.name, got, c.got.IsInt(), c.want, c.wantInt)
		}
	}
}

func TestToInt32(t *testing.T) {
	for _, c := range []struct {
		f    float64
		want int32
	}{
		{0, 0}, {-1.9, -1}, {2147483648, -2147483648}, {4294967296 + 7, 7}, {-4294967297, -1},
		{math.NaN(), 0}, {math.Inf(1), 0}, {1e21, -559939584},
	} {
		if got := ToInt32(c.f); got != c.want {
			t.Errorf("ToInt32(%v) = %d, want %d", c.f, got, c.want)
		}
	}
}

func TestCmp(t *testing.T) {
	if c, ok := Cmp(Int(1), Float(1.5)); c != -1 || !ok {
		t.Error("1 < 1.5")
	}
	if _, ok := Cmp(NaN, Int(1)); ok {
		t.Error("NaN compared")
	}
	if !NumEquals(Int(0), Float(math.Copysign(0, -1))) || SameNumber(Int(0), Float(math.Copysign(0, -1))) || !SameNumber(NaN, NaN) {
		t.Error("zero and NaN equality")
	}
}

func TestNumberStrings(t *testing.T) {
	for _, c := range []struct {
		f    float64
		want string
	}{
		{0, "0"}, {math.Copysign(0, -1), "0"}, {-12, "-12"}, {1.5, "1.5"}, {0.1, "0.1"}, {1e21, "1e+21"},
		{123456789012345680000, "123456789012345680000"}, {1e-7, "1e-7"}, {math.NaN(), "NaN"},
		{math.Inf(-1), "-Infinity"}, {5e-324, "5e-324"},
	} {
		if got := NumberToString(c.f); got != c.want {
			t.Errorf("NumberToString(%v) = %q, want %q", c.f, got, c.want)
		}
	}
	for _, c := range []struct {
		s    string
		want float64
	}{
		{"", 0}, {"  \n42　", 42}, {"-1.5e3", -1500}, {".5", 0.5}, {"5.", 5}, {"0x1F", 31}, {"0b101", 5},
		{"0o17", 15}, {"-0x10", math.NaN()}, {"+Infinity", math.Inf(1)}, {"infinity", math.NaN()},
		{"1_000", math.NaN()}, {"1e", math.NaN()}, {".", math.NaN()}, {"12px", math.NaN()},
		{"1e400", math.Inf(1)}, {"-0", math.Copysign(0, -1)}, {"0x", math.NaN()},
		{"0xFFFFFFFFFFFFFFFFFF", 4.722366482869645e21},
	} {
		if got := ParseNumber(c.s); !same(got, c.want) {
			t.Errorf("ParseNumber(%q) = %v, want %v", c.s, got, c.want)
		}
	}
}

func TestArrayIndex(t *testing.T) {
	for _, c := range []struct {
		v  Value
		i  uint32
		ok bool
	}{
		{Int(5), 5, true}, {Int(-1), 0, false}, {Float(4294967294), 4294967294, true},
		{Float(4294967295), 0, false}, {Float(1.5), 0, false}, {Float(math.Copysign(0, -1)), 0, true},
	} {
		if i, ok := ArrayIndex(c.v); i != c.i || ok != c.ok {
			t.Errorf("ArrayIndex(%v) = %d, %v", c.v.Float64(), i, ok)
		}
	}
}

// The arithmetic helpers are hot paths: they must not allocate.
func TestArithmeticAllocs(t *testing.T) {
	var sink Value
	a, b, f := Int(7), Int(3), Float(2.5)
	n := testing.AllocsPerRun(100, func() {
		sink = Add(a, b)
		sink = Add(sink, f)
		sink = Sub(sink, b)
		sink = Mul(sink, f)
		sink = Div(sink, b)
		sink = Mod(sink, a)
		sink = Add(Int(math.MaxInt32), a)
		sink = Neg(Inc(Dec(sink)))
		sink = UShr(Xor(Shl(And(a, b), b), Or(a, f)), b)
		sink = Number(sink.Float64())
	})
	if n != 0 {
		t.Errorf("%v allocations per run, want 0", n)
	}
	_ = sink
}

func TestModWhole(t *testing.T) {
	for _, c := range [][3]float64{{2147395600, 1000003, 2147395600 - 2147*1000003}, {-7, 3, -1}, {7, -3, 1}, {-6, 3, math.Copysign(0, -1)}, {1 << 52, 7, float64((1 << 52) % 7)}, {5.5, 2, 1.5}, {9e15, 7, math.Mod(9e15, 7)}} {
		got := Mod(Number(c[0]), Number(c[1])).Float64()
		if got != c[2] || math.Signbit(got) != math.Signbit(c[2]) {
			t.Errorf("%v %% %v = %v, want %v", c[0], c[1], got, c[2])
		}
	}
}
