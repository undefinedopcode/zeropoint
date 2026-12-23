package libm

import "math"

// Pow is x ** y. Chrome takes it from the system's C library, not V8's, so
// it isn't always the nearest double: 3 ** 34 is one off. This is Linux's
// (glibc's, from ARM's optimized-routines), with its products fused into
// sums where the compiler fuses them.
//
// Copyright (c) 2018-2020, Arm Limited.
// SPDX-License-Identifier: MIT
func Pow(x, y float64) float64 {
	switch {
	// Where JavaScript's differs from C's.
	case y != y || (x == 1 || x == -1) && math.IsInf(y, 0):
		return math.NaN()
	// What V8 does without asking.
	case y == 2:
		return x * x
	case y == 0.5:
		if math.IsInf(x, 0) {
			return math.Inf(1)
		}
		return math.Sqrt(x + 0)
	case y == 0 || x == 1:
		return 1
	case x != x || x == 0 || math.IsInf(x, 0) || math.IsInf(y, 0):
		return math.Pow(x, y) // (exact)
	}
	sign := uint64(0)
	if x < 0 {
		if y != math.Trunc(y) {
			return math.NaN()
		}
		if math.Abs(y) < 0x1p53 && int64(y)&1 != 0 {
			sign = 1 << 63
		}
		x = -x
	}
	if ay := math.Abs(y); ay < 0x1p-65 {
		return 1
	} else if ay >= 0x1p63 {
		switch {
		case x == 1:
			return 1
		case (x > 1) == (y > 0):
			return math.Inf(1)
		}
		return 0
	}
	ix := math.Float64bits(x)
	if x < 0x1p-1022 {
		ix = math.Float64bits(x*0x1p52) - 52<<52
	}
	hi, lo := powLogOf(ix)
	p := float64(y * hi)
	return powExpOf(p, math.FMA(y, lo, math.FMA(y, hi, -p)), sign)
}

// powLogOf is log(x) as a sum, x given by its bits (its exponent under 0
// for the smallest numbers).
func powLogOf(ix uint64) (y, tail float64) {
	tmp := ix - 0x3fe6955500000000
	t := &powLog[tmp>>45&127]
	z := math.Float64frombits(ix - tmp&(0xfff<<52))
	k := float64(int64(tmp) >> 52)

	r := math.FMA(z, t[0], -1)
	t1 := math.FMA(k, 0x1.62e42fefa3800p-1, t[1])
	t2 := t1 + r
	lo1 := math.FMA(k, 0x1.ef35793c76730p-45, t[2])
	lo2 := t1 - t2 + r

	ar := float64(-0.5 * r)
	ar2 := float64(r * ar)
	ar3 := float64(r * ar2)
	hi := t2 + ar2
	lo3 := math.FMA(ar, r, -ar2)
	lo4 := t2 - hi + ar2
	p := math.FMA(ar2, math.FMA(r, -0x1.0002b8b263fc3p-3*-8, 0x1.2495b9b4845e9p-3*-8), math.FMA(r, -0x1.555555529a47ap-3*4, 0x1.999999959554ep-3*4))
	p = math.FMA(ar2, p, math.FMA(r, -0x1.0000000000006p-2*-2, 0x1.555555555556p-2*-2))
	lo := math.FMA(ar3, p, lo1+lo2+lo3+lo4)
	y = hi + lo
	return y, hi - y + lo
}

// powExpOf is e^(x+tail), with sign's bit.
func powExpOf(x, tail float64, sign uint64) float64 {
	a := math.Abs(x)
	switch {
	case a < 0x1p-54:
		return math.Copysign(1+x, math.Float64frombits(sign))
	case a >= 1024 && x > 0:
		return math.Copysign(math.Inf(1), math.Float64frombits(sign))
	case a >= 1024:
		return math.Float64frombits(sign)
	}
	const shift = 0x1.8p52
	k := math.FMA(0x1.71547652b82fep0*128, x, shift)
	ki := math.Float64bits(k)
	k -= shift
	r := math.FMA(k, -0x1.cf79abc9e3b3ap-47, math.FMA(k, -0x1.62e42fefa0000p-8, x)) + tail
	i := ki & 127 * 2
	bits := powExp[i+1] + ki<<45 + sign
	r2 := float64(r * r)
	t := math.FMA(r2, math.FMA(r, 0x1.555555555543cp-3, 0x1.ffffffffffdbdp-2), math.Float64frombits(powExp[i])+r)
	t = math.FMA(float64(r2*r2), math.FMA(r, 0x1.1111167a4d017p-7, 0x1.55555cf172b91p-5), t)
	if a < 512 {
		s := math.Float64frombits(bits)
		return math.FMA(s, t, s)
	}
	if ki&0x80000000 == 0 {
		s := math.Float64frombits(bits - 1009<<52)
		return 0x1p1009 * math.FMA(s, t, s)
	}
	// Perhaps among the smallest doubles: rounded there, once.
	s := math.Float64frombits(bits + 1022<<52)
	y := math.FMA(s, t, s)
	if math.Abs(y) < 1 {
		one := math.Copysign(1, y)
		lo := math.FMA(s, t, s-y)
		hi := one + y
		lo = one - hi + y + lo
		if y = hi + lo - one; y == 0 {
			y = math.Float64frombits(sign)
		}
	}
	return 0x1p-1022 * y
}
