package temporal

import (
	"math"
	"math/big"
	"strconv"
)

// Duration is a duration's years, months, weeks, days, hours, minutes,
// seconds, milliseconds, microseconds and nanoseconds, integers each.
type Duration [10]float64

// DateDuration is its date part, InternalDuration that and the rest in
// nanoseconds.
type DateDuration struct{ Years, Months, Weeks, Days int }

type InternalDuration struct {
	DateDuration
	T Int
}

// maxTime is maxTimeDuration.
var maxTime = I(1 << 53).Mul(1e9).Sub(I(1))

func (d Duration) Negated() Duration {
	for i, v := range d {
		d[i] = 0 - v
	}
	return d
}

func (d Duration) Abs() Duration {
	for i, v := range d {
		d[i] = math.Abs(v)
	}
	return d
}

// Sign is DurationSign.
func (d Duration) Sign() int {
	for _, v := range d {
		if v < 0 {
			return -1
		}
		if v > 0 {
			return 1
		}
	}
	return 0
}

// time is the days' (as 24 hours) and smaller units' nanoseconds, from
// field i on; false if they're far too many.
func (d Duration) time(i int) (t Int, ok bool) {
	for ; i < 10; i++ {
		l := (Day + Unit(i-3)).Len()
		if math.Abs(d[i])*float64(l) > 1e25 {
			return t, false
		}
		t = t.Add(FromFloat(d[i]).Mul(l))
	}
	return t, true
}

// Valid is IsValidDuration.
func (d Duration) Valid() bool {
	sign := d.Sign()
	for i, v := range d {
		if v < 0 && sign > 0 || v > 0 && sign < 0 || i < 3 && math.Abs(v) >= 1<<32 {
			return false
		}
	}
	t, ok := d.time(3)
	return ok && t.Abs().Cmp(maxTime) <= 0
}

func (d DateDuration) valid() bool {
	return Duration{float64(d.Years), float64(d.Months), float64(d.Weeks), float64(d.Days)}.Valid()
}

func (d DateDuration) sign() int {
	for _, v := range [4]int{d.Years, d.Months, d.Weeks, d.Days} {
		if v != 0 {
			return I(int64(v)).Sign()
		}
	}
	return 0
}

func (d InternalDuration) sign() int {
	if s := d.DateDuration.sign(); s != 0 {
		return s
	}
	return d.T.Sign()
}

// Internal is ToInternalDurationRecord, Internal24
// ToInternalDurationRecordWith24HourDays.
func (d Duration) Internal() InternalDuration {
	t, _ := d.time(4)
	return InternalDuration{DateDuration{int(d[0]), int(d[1]), int(d[2]), int(d[3])}, t}
}

func (d Duration) Internal24() InternalDuration {
	t, _ := d.time(3)
	return InternalDuration{DateDuration{int(d[0]), int(d[1]), int(d[2]), 0}, t}
}

// WithoutTime is ToDateDurationRecordWithoutTime.
func (d Duration) WithoutTime() DateDuration {
	n := d.Internal24()
	q, _ := n.T.QuoRem(I(nsPerDay))
	n.Days = int(q.Int64())
	return n.DateDuration
}

// Largest is DefaultTemporalLargestUnit.
func (d Duration) Largest() Unit {
	for i, v := range d {
		if v != 0 {
			return Year + Unit(i)
		}
	}
	return Nanosecond
}

// Duration is TemporalDurationFromInternal: the time balanced up to
// largest.
func (d InternalDuration) Duration(largest Unit) (Duration, error) {
	r := Duration{float64(d.Years), float64(d.Months), float64(d.Weeks), float64(d.Days)}
	t := d.T
	for u := max(largest, Day); u <= Nanosecond; u++ {
		var q Int
		q, t = t.QuoRem(I(u.Len()))
		r[u-Year] += q.Float64()
	}
	if !r.Valid() {
		return r, ErrDuration
	}
	return r, nil
}

// AddTime is AddTimeDuration.
func AddTime(a, b Int) (Int, error) {
	a = a.Add(b)
	if a.Abs().Cmp(maxTime) > 0 {
		return a, ErrDuration
	}
	return a, nil
}

// RoundTime is RoundTimeDuration.
func RoundTime(t Int, inc int64, u Unit, m Mode) (Int, error) {
	return AddTime(Round(t, I(u.Len()).Mul(inc), m), Int{})
}

// TotalTime is TotalTimeDuration.
func TotalTime(t Int, u Unit) float64 {
	if u == Nanosecond {
		return t.Float64()
	}
	return ratio(t.Big(), big.NewInt(u.Len()))
}

// AddDurations is AddDurations, but for the operands' conversion.
func AddDurations(a, b Duration) (Duration, error) {
	largest := Larger(a.Largest(), b.Largest())
	if largest.Calendar() {
		return a, errNoRelative
	}
	t, err := AddTime(a.Internal24().T, b.Internal24().T)
	if err != nil {
		return a, err
	}
	return InternalDuration{T: t}.Duration(largest)
}

// Append is TemporalDurationToString.
func (d Duration) Append(b []byte, prec int) []byte {
	if d.Sign() < 0 {
		b = append(b, '-')
	}
	b = append(b, 'P')
	part := func(i int, c byte) {
		if d[i] != 0 {
			b = append(strconv.AppendFloat(b, math.Abs(d[i]), 'f', -1, 64), c)
		}
	}
	part(0, 'Y')
	part(1, 'M')
	part(2, 'W')
	part(3, 'D')
	secs, _ := Duration{6: d[6], 7: d[7], 8: d[8], 9: d[9]}.time(6)
	some := secs.Sign() != 0 || d.Largest() >= Second || prec != PrecAuto
	if d[4] != 0 || d[5] != 0 || some {
		b = append(b, 'T')
	}
	part(4, 'H')
	part(5, 'M')
	if some {
		q, r := secs.Abs().QuoRem(I(1e9))
		b = append(appendFraction(strconv.AppendInt(b, q.Int64(), 10), int(r.Int64()), prec), 'S')
	}
	return b
}
