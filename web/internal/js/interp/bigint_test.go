package interp

import (
	"math/big"
	"math/rand"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// BigInt operations of all sizes and signs give what big.Int alone does,
// and leave what they were given as it was.
func TestBigIntSizes(t *testing.T) {
	rt := New()
	rnd := rand.New(rand.NewSource(1))
	num := func() *big.Int {
		n := new(big.Int).Rand(rnd, new(big.Int).Lsh(bigOne, uint(1+rnd.Intn(300))))
		switch rnd.Intn(8) {
		case 0:
			n.Lsh(bigOne, uint(rnd.Intn(130)))
		case 1:
			n.Sub(new(big.Int).Lsh(bigOne, uint(rnd.Intn(130))), bigOne)
		}
		if rnd.Intn(2) == 0 {
			n.Neg(n)
		}
		return n
	}
	for range 20000 {
		a, b, w := num(), num(), rnd.Intn(140)
		a0, b0 := a.String(), b.String()
		check := func(what string, v value.Value, th *Throw, want *big.Int) {
			t.Helper()
			if th != nil {
				t.Fatalf("%s of %s, %s, %d: threw", what, a0, b0, w)
			}
			if got := value.BigIntOf(v); got.Cmp(want) != 0 || a.String() != a0 || b.String() != b0 {
				t.Fatalf("%s of %s, %s, %d: got %s, want %s", what, a0, b0, w, got, want)
			}
		}
		x, y, n := value.NewBigInt(a), value.NewBigInt(b), value.BigFromInt64(int64(w))
		for op, f := range map[compiler.Op]func(r, a, b *big.Int) *big.Int{
			compiler.OpAdd: (*big.Int).Add, compiler.OpSub: (*big.Int).Sub, compiler.OpMul: (*big.Int).Mul,
			compiler.OpDiv: (*big.Int).Quo, compiler.OpMod: (*big.Int).Rem,
			compiler.OpBitAnd: (*big.Int).And, compiler.OpBitOr: (*big.Int).Or, compiler.OpBitXor: (*big.Int).Xor,
		} {
			if b.Sign() == 0 && (op == compiler.OpDiv || op == compiler.OpMod) {
				continue
			}
			v, th := rt.bigArith(op, x, y)
			check(op.String(), v, th, f(new(big.Int), a, b))
			v, th = rt.bigArith(op, x, x)
			if a.Sign() != 0 {
				check(op.String()+" (itself)", v, th, f(new(big.Int), a, a))
			}
		}
		v, th := rt.bigArith(compiler.OpShl, x, n)
		check("<<", v, th, new(big.Int).Lsh(a, uint(w)))
		v, th = rt.bigArith(compiler.OpSar, x, n)
		check(">>", v, th, new(big.Int).Rsh(a, uint(w)))
		mod := new(big.Int).Lsh(bigOne, uint(w))
		u := new(big.Int).Mod(a, mod)
		s := new(big.Int).Set(u)
		if w > 0 && s.Bit(w-1) == 1 {
			s.Sub(s, mod)
		}
		ctor, _ := rt.Get(rt.Global.Value(), rt.key("BigInt"))
		for name, want := range map[string]*big.Int{"asUintN": u, "asIntN": s} {
			f, _ := rt.Get(ctor, rt.key(name))
			v, th := rt.Call(f, ctor, []value.Value{value.Int(int32(w)), x})
			check(name, v, th, want)
		}
		if got, want := bigLow64(a), new(big.Int).Mod(a, new(big.Int).Lsh(bigOne, 64)).Uint64(); got != want {
			t.Fatalf("low bits of %s: got %d, want %d", a0, got, want)
		}
		f, _ := new(big.Float).SetInt(b).Float64()
		if got := bigToFloat(b); got != f {
			t.Fatalf("Number(%s): got %v, want %v", b0, got, f)
		}
		c, _ := bigCmpNum(a, f)
		if want := new(big.Float).SetInt(a).Cmp(new(big.Float).SetFloat64(f)); c != want {
			t.Fatalf("%s against %v: got %d, want %d", a0, f, c, want)
		}
	}
	for src, want := range map[string]string{
		"1n << -9223372036854775808n": "0", "-5n >> 99999999999999999999n": "-1", "5n >> 9223372036854775807n": "0",
		"BigInt(-9223372036854775808)": "-9223372036854775808", "BigInt(9223372036854775808)": "9223372036854775808",
		"BigInt(-0)": "0", "BigInt.asIntN(0, 5n)": "0", "BigInt.asUintN(0, -5n)": "0", "BigInt.asUintN(8, true)": "1",
		"0n >> 5n": "0", "-1n >> 1n": "-1",
	} {
		if got := eval(t, src); got != want {
			t.Errorf("%s: got %s, want %s", src, got, want)
		}
	}
}
