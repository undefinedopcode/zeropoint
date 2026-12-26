package temporal

// Unit is a Temporal unit, the largest first.
type Unit int

const (
	Unset Unit = iota
	Auto
	Year
	Month
	Week
	Day
	Hour
	Minute
	Second
	Millisecond
	Microsecond
	Nanosecond
)

// UnitNames are the units' singular names.
var UnitNames = [...]string{Year: "year", Month: "month", Week: "week", Day: "day", Hour: "hour", Minute: "minute",
	Second: "second", Millisecond: "millisecond", Microsecond: "microsecond", Nanosecond: "nanosecond"}

// UnitOf is the unit named s, in the singular or plural (Unset: none).
func UnitOf(s string) Unit {
	if s == "auto" {
		return Auto
	}
	for u := Year; u <= Nanosecond; u++ {
		if n := UnitNames[u]; s == n || len(s) == len(n)+1 && s[len(n)] == 's' && s[:len(n)] == n {
			return u
		}
	}
	return Unset
}

// Larger is LargerOfTwoTemporalUnits.
func Larger(a, b Unit) Unit { return min(a, b) }

// Calendar reports whether u's length depends on the calendar.
func (u Unit) Calendar() bool { return u >= Year && u <= Week }

// Date reports whether u is a date unit, IsTime a time unit.
func (u Unit) Date() bool   { return u >= Year && u <= Day }
func (u Unit) IsTime() bool { return u >= Hour }

// MaxIncrement is MaximumTemporalDurationRoundingIncrement (0: none).
func (u Unit) MaxIncrement() int64 {
	switch u {
	case Hour:
		return 24
	case Minute, Second:
		return 60
	case Millisecond, Microsecond, Nanosecond:
		return 1000
	}
	return 0
}

const nsPerDay = 86400e9

// Len is the unit's length in nanoseconds (a day's or a smaller one's).
func (u Unit) Len() int64 {
	switch u {
	case Day:
		return nsPerDay
	case Hour:
		return 3600e9
	case Minute:
		return 60e9
	case Second:
		return 1e9
	case Millisecond:
		return 1e6
	case Microsecond:
		return 1e3
	}
	return 1
}

// Mode is a rounding mode.
type Mode int

const (
	Ceil Mode = iota
	Floor
	Expand
	Trunc
	HalfCeil
	HalfFloor
	HalfExpand
	HalfTrunc
	HalfEven
)

// ModeNames are the modes' names, by Mode.
var ModeNames = [...]string{"ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven"}

// Negate is NegateRoundingMode.
func (m Mode) Negate() Mode {
	switch m {
	case Ceil:
		return Floor
	case Floor:
		return Ceil
	case HalfCeil:
		return HalfFloor
	case HalfFloor:
		return HalfCeil
	}
	return m
}

// up reports whether a quantity between two multiples goes to the
// farther from zero: neg is its sign, half how it compares to the middle
// (-1, 0, 1), odd whether the nearer to zero is an odd multiple.
func (m Mode) up(neg bool, half int, odd bool) bool {
	switch m {
	case Ceil:
		return !neg
	case Floor:
		return neg
	case Expand:
		return true
	case Trunc:
		return false
	}
	if half != 0 {
		return half > 0
	}
	switch m {
	case HalfCeil:
		return !neg
	case HalfFloor:
		return neg
	case HalfExpand:
		return true
	case HalfTrunc:
		return false
	}
	return odd
}

// Round is RoundNumberToIncrement(x, inc, m).
func Round(x, inc Int, m Mode) Int {
	q, r := x.Abs().QuoRem(inc)
	if r.Sign() != 0 && m.up(x.Sign() < 0, r.Add(r).Cmp(inc), q.lo&1 == 1) {
		q = q.Add(I(1))
	}
	q = mulInt(q, inc)
	if x.Sign() < 0 {
		return q.Neg()
	}
	return q
}

// RoundAsIfPositive is RoundNumberToIncrementAsIfPositive.
func RoundAsIfPositive(x, inc Int, m Mode) Int {
	q, r := x.FloorDiv(inc)
	if r.Sign() != 0 && m.up(false, r.Add(r).Cmp(inc), q.lo&1 == 1) {
		q = q.Add(I(1))
	}
	return mulInt(q, inc)
}

// mulInt is a * b, where one of them fits an int64.
func mulInt(a, b Int) Int {
	if b == I(b.Int64()) {
		return a.Mul(b.Int64())
	}
	return b.Mul(a.Int64())
}
