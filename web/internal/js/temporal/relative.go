package temporal

import (
	"errors"
	"math/big"
)

var errNoRelative = errors.New("A starting point is required for years, months or weeks arithmetic")

// DiffTime is DifferenceTime.
func DiffTime(a, b Time) Int { return I(int64(b - a)) }

// diffDateTime is DifferenceISODateTime.
func diffDateTime(a, b DateTime, cal *Calendar, largest Unit) InternalDuration {
	t := DiffTime(a.T, b.T)
	end := b.Date
	if s := t.Sign(); s != 0 && s == a.Date.Cmp(b.Date) {
		end = end.AddDays(s)
		t = t.Sub(I(int64(s) * nsPerDay))
	}
	d := cal.Until(a.Date, end, Larger(Day, largest))
	if largest > Day {
		t = t.Add(I(int64(d.Days)).Mul(nsPerDay))
		d.Days = 0
	}
	return InternalDuration{d, t}
}

// diffZoned is DifferenceZonedDateTime.
func diffZoned(n1, n2 Int, z *Zone, cal *Calendar, largest Unit) (InternalDuration, error) {
	if n1 == n2 {
		return InternalDuration{}, nil
	}
	a, b := z.Local(n1), z.Local(n2)
	if a.Date == b.Date {
		return InternalDuration{T: n2.Sub(n1)}, nil
	}
	sign, limit := -1, 2
	if n2.Cmp(n1) < 0 {
		sign, limit = 1, 1
	}
	k := 0
	if DiffTime(a.T, b.T).Sign() == sign {
		k++
	}
	for ; k <= limit; k++ {
		mid := b.AddDays(k * sign)
		n, err := z.Instant(DateTime{mid, a.T}, Compatible)
		if err != nil {
			return InternalDuration{}, err
		}
		if t := n2.Sub(n); t.Sign() != sign {
			return InternalDuration{cal.Until(a.Date, mid, Larger(largest, Day)), t}, nil
		}
	}
	return InternalDuration{}, ErrDuration
}

// Rounding is how a duration is rounded.
type Rounding struct {
	Largest, Smallest Unit
	Inc               int64
	Mode              Mode
}

func (r Rounding) none() bool { return r.Smallest == Nanosecond && r.Inc == 1 }

// DiffInstant is DifferenceInstant.
func DiffInstant(n1, n2 Int, r Rounding) (InternalDuration, error) {
	t, err := RoundTime(n2.Sub(n1), r.Inc, r.Smallest, r.Mode)
	return InternalDuration{T: t}, err
}

// relative is what a duration is rounded relative to: a local time, in
// a zone or none.
type relative struct {
	sign         int
	d            InternalDuration
	origin, dest Int
	dt           DateTime
	z            *Zone
	cal          *Calendar
}

// at is the exact time of the relative date and d on.
func (r *relative) at(d DateDuration) (Int, error) {
	if !d.valid() {
		return Int{}, ErrDuration
	}
	day, err := r.cal.Add(r.dt.Date, d, false)
	if err != nil {
		return Int{}, err
	}
	return r.on(day)
}

func (r *relative) on(day Date) (Int, error) {
	if r.z == nil {
		return DateTime{day, r.dt.T}.EpochNs(), nil
	}
	return r.z.Instant(DateTime{day, r.dt.T}, Compatible)
}

// window is ComputeNudgeWindow's: the multiples of a unit to round to.
type window struct {
	r1, r2     int
	start, end Int
	d1, d2     DateDuration
}

func truncTo(n, inc int) int { return n / inc * inc }

func (r *relative) window(inc int, u Unit, shift bool) (w window, err error) {
	d := r.d.DateDuration
	w.d1 = d
	step := inc * r.sign
	switch u {
	case Year:
		w.r1 = truncTo(d.Years, inc)
	case Month:
		w.r1 = truncTo(d.Months, inc)
	case Week:
		from, err := r.cal.Add(r.dt.Date, DateDuration{Years: d.Years, Months: d.Months}, false)
		if err != nil {
			return w, err
		}
		w.r1 = truncTo(d.Weeks+r.cal.Until(from, from.AddDays(d.Days), Week).Weeks, inc)
	case Day:
		w.r1 = truncTo(d.Days, inc)
	}
	if shift && u <= Month {
		w.r1 += step
	}
	w.r2 = w.r1 + step
	with := func(n int) DateDuration {
		switch u {
		case Year:
			return DateDuration{Years: n}
		case Month:
			return DateDuration{Years: d.Years, Months: n}
		case Week:
			return DateDuration{Years: d.Years, Months: d.Months, Weeks: n}
		}
		return DateDuration{d.Years, d.Months, d.Weeks, n}
	}
	w.d1, w.d2 = with(w.r1), with(w.r2)
	if w.start = r.origin; w.r1 != 0 {
		if w.start, err = r.at(w.d1); err != nil {
			return
		}
	}
	w.end, err = r.at(w.d2)
	return
}

type nudged struct {
	d      InternalDuration
	at     Int
	expand bool
}

// calendarUnit is NudgeToCalendarUnit; total is only worked out if
// wanted.
func (r *relative) calendarUnit(inc int, u Unit, m Mode, wantTotal bool) (n nudged, total float64, err error) {
	w, err := r.window(inc, u, false)
	if err != nil {
		return
	}
	in := func() bool { return r.dest.Cmp(w.start)*r.sign >= 0 && r.dest.Cmp(w.end)*r.sign <= 0 }
	if !in() {
		if w, err = r.window(inc, u, true); err != nil {
			return
		}
		n.expand = true
		if !in() {
			return n, 0, ErrDuration
		}
	}
	num, den := r.dest.Sub(w.start).Abs(), w.end.Sub(w.start).Abs()
	if den.Sign() == 0 {
		return n, 0, ErrDuration
	}
	if wantTotal {
		// r1 + num/den × inc × sign
		t := new(big.Int).Mul(num.Big(), big.NewInt(int64(inc*r.sign)))
		t.Add(t, new(big.Int).Mul(den.Big(), big.NewInt(int64(w.r1))))
		return n, ratio(t, den.Big()), nil
	}
	n.d.DateDuration, n.at = w.d1, w.start
	if num == den || num.Sign() != 0 && m.up(r.sign < 0, num.Add(num).Cmp(den), w.r1/inc%2 != 0) {
		n.d.DateDuration, n.at, n.expand = w.d2, w.end, true
	}
	return
}

// zonedTime is NudgeToZonedTime.
func (r *relative) zonedTime(inc int64, u Unit, m Mode) (n nudged, err error) {
	day, err := r.cal.Add(r.dt.Date, r.d.DateDuration, false)
	if err != nil {
		return
	}
	start, err := r.on(day)
	if err != nil {
		return
	}
	end, err := r.on(day.AddDays(r.sign))
	if err != nil {
		return
	}
	t, err := RoundTime(r.d.T, inc, u, m)
	if err != nil {
		return
	}
	n.d.DateDuration = r.d.DateDuration
	n.at = start
	if beyond := t.Sub(end.Sub(start)); beyond.Sign() != -r.sign {
		if t, err = RoundTime(beyond, inc, u, m); err != nil {
			return
		}
		n.expand, n.at = true, end
		n.d.Days += r.sign
	}
	n.d.T, n.at = t, n.at.Add(t)
	return
}

// dayOrTime is NudgeToDayOrTime.
func (r *relative) dayOrTime(largest Unit, inc int64, u Unit, m Mode) (n nudged, err error) {
	t := r.d.T.Add(I(int64(r.d.Days)).Mul(nsPerDay))
	rt, err := RoundTime(t, inc, u, m)
	if err != nil {
		return
	}
	was, _ := t.QuoRem(I(nsPerDay))
	days, rest := rt.QuoRem(I(nsPerDay))
	n.expand = days.Sub(was).Sign() == t.Sign()
	n.at = r.dest.Add(rt.Sub(t))
	n.d = InternalDuration{r.d.DateDuration, rt}
	n.d.Days = 0
	if largest <= Day {
		n.d.Days, n.d.T = int(days.Int64()), rest
	}
	return
}

// round is RoundRelativeDuration.
func (r *relative) round(o Rounding) (InternalDuration, error) {
	var n nudged
	var err error
	r.sign = 1
	if r.d.sign() < 0 {
		r.sign = -1
	}
	switch {
	case o.Smallest.Calendar() || r.z != nil && o.Smallest == Day:
		n, _, err = r.calendarUnit(int(o.Inc), o.Smallest, o.Mode, false)
	case r.z != nil:
		n, err = r.zonedTime(o.Inc, o.Smallest, o.Mode)
	default:
		n, err = r.dayOrTime(o.Largest, o.Inc, o.Smallest, o.Mode)
	}
	if err != nil || !n.expand || o.Smallest == Week {
		return n.d, err
	}
	// BubbleRelativeDuration: is it a whole larger unit now?
	d := n.d
	for u := Larger(o.Smallest, Day) - 1; u >= o.Largest; u-- {
		if u == Week && o.Largest != Week { // (weeks only if asked for)
			continue
		}
		e := d.DateDuration
		e.Days = 0
		switch u {
		case Year:
			e = DateDuration{Years: e.Years + r.sign}
		case Month:
			e = DateDuration{Years: e.Years, Months: e.Months + r.sign}
		case Week:
			e.Weeks += r.sign
		}
		end, err := r.at(e)
		if err != nil {
			return d, err
		}
		if n.at.Cmp(end) == -r.sign {
			break
		}
		d = InternalDuration{DateDuration: e}
	}
	return d, nil
}

// total is TotalRelativeDuration.
func (r *relative) total(u Unit) (float64, error) {
	if u.Calendar() || r.z != nil && u == Day {
		r.sign = 1
		if r.d.sign() < 0 {
			r.sign = -1
		}
		_, t, err := r.calendarUnit(1, u, Trunc, true)
		return t, err
	}
	return TotalTime(r.d.T.Add(I(int64(r.d.Days)).Mul(nsPerDay)), u), nil
}

// DiffPlain is DifferencePlainDateTimeWithRounding.
func DiffPlain(a, b DateTime, cal *Calendar, o Rounding) (InternalDuration, error) {
	if a == b {
		return InternalDuration{}, nil
	}
	if !a.WithinLimits() || !b.WithinLimits() {
		return InternalDuration{}, ErrLimits
	}
	d := diffDateTime(a, b, cal, o.Largest)
	if o.none() {
		return d, nil
	}
	return (&relative{d: d, origin: a.EpochNs(), dest: b.EpochNs(), dt: a, cal: cal}).round(o)
}

// TotalPlain is DifferencePlainDateTimeWithTotal.
func TotalPlain(a, b DateTime, cal *Calendar, u Unit) (float64, error) {
	if a == b {
		return 0, nil
	}
	if !a.WithinLimits() || !b.WithinLimits() {
		return 0, ErrLimits
	}
	d := diffDateTime(a, b, cal, u)
	return (&relative{d: d, origin: a.EpochNs(), dest: b.EpochNs(), dt: a, cal: cal}).total(u)
}

// DiffZoned is DifferenceZonedDateTimeWithRounding.
func DiffZoned(n1, n2 Int, z *Zone, cal *Calendar, o Rounding) (InternalDuration, error) {
	if o.Largest > Day {
		return DiffInstant(n1, n2, o)
	}
	d, err := diffZoned(n1, n2, z, cal, o.Largest)
	if err != nil || o.none() {
		return d, err
	}
	return (&relative{d: d, origin: n1, dest: n2, dt: z.Local(n1), z: z, cal: cal}).round(o)
}

// TotalZoned is DifferenceZonedDateTimeWithTotal.
func TotalZoned(n1, n2 Int, z *Zone, cal *Calendar, u Unit) (float64, error) {
	if u > Day {
		return TotalTime(n2.Sub(n1), u), nil
	}
	d, err := diffZoned(n1, n2, z, cal, u)
	if err != nil {
		return 0, err
	}
	return (&relative{d: d, origin: n1, dest: n2, dt: z.Local(n1), z: z, cal: cal}).total(u)
}

// DiffDates is a plain date's difference (or, with smallest at least a
// month, a year and month's), its days whole.
func DiffDates(a, b Date, cal *Calendar, o Rounding) (InternalDuration, error) {
	d := InternalDuration{DateDuration: cal.Until(a, b, o.Largest)}
	if (o.Smallest == Day || o.Smallest == Month && d.Days == 0) && o.Inc == 1 {
		return d, nil
	}
	dt := DateTime{a, 0}
	return (&relative{d: d, origin: dt.EpochNs(), dest: DateTime{b, 0}.EpochNs(), dt: dt, cal: cal}).round(o)
}

// AddZoned is AddZonedDateTime.
func AddZoned(n Int, z *Zone, cal *Calendar, d InternalDuration, reject bool) (Int, error) {
	if d.DateDuration.sign() == 0 {
		return AddInstant(n, d.T)
	}
	dt := z.Local(n)
	day, err := cal.Add(dt.Date, d.DateDuration, reject)
	if err != nil {
		return n, err
	}
	if dt.Date = day; !dt.WithinLimits() {
		return n, ErrLimits
	}
	if n, err = z.Instant(dt, Compatible); err != nil {
		return n, err
	}
	return AddInstant(n, d.T)
}

// AddPlain is AddDurationToDateTime.
func AddPlain(dt DateTime, cal *Calendar, dur Duration, reject bool) (DateTime, error) {
	d := dur.Internal24()
	t, days := dt.T.Add(d.T)
	d.Days = days
	day, err := cal.Add(dt.Date, d.DateDuration, reject)
	if err != nil {
		return dt, err
	}
	dt = DateTime{day, t}
	if !dt.WithinLimits() {
		return dt, ErrLimits
	}
	return dt, nil
}

// after is a plain date and d on, from its midnight.
func (d Duration) after(day Date, cal *Calendar) (from, to DateTime, err error) {
	in := d.Internal24()
	t, days := Time(0).Add(in.T)
	in.Days = days
	end, err := cal.Add(day, in.DateDuration, false)
	return DateTime{day, 0}, DateTime{end, t}, err
}

// RoundZoned, RoundPlain and RoundDuration are Duration.prototype.round's
// ways: relative to a time in a zone, a date, or nothing. TotalZoned...
// are total's.
func RoundZoned(d Duration, n Int, z *Zone, cal *Calendar, r Rounding) (Duration, error) {
	end, err := AddZoned(n, z, cal, d.Internal(), false)
	if err != nil {
		return d, err
	}
	in, err := DiffZoned(n, end, z, cal, r)
	if err != nil {
		return d, err
	}
	return in.Duration(max(r.Largest, Hour))
}

func RoundPlain(d Duration, day Date, cal *Calendar, r Rounding) (Duration, error) {
	a, b, err := d.after(day, cal)
	if err != nil {
		return d, err
	}
	in, err := DiffPlain(a, b, cal, r)
	if err != nil {
		return d, err
	}
	return in.Duration(r.Largest)
}

func RoundDuration(d Duration, r Rounding) (Duration, error) {
	if d.Largest().Calendar() || r.Largest.Calendar() {
		return d, errNoRelative
	}
	t, err := RoundTime(d.Internal24().T, r.Inc, r.Smallest, r.Mode)
	if err != nil {
		return d, err
	}
	return InternalDuration{T: t}.Duration(r.Largest)
}

func TotalZonedDuration(d Duration, n Int, z *Zone, cal *Calendar, u Unit) (float64, error) {
	end, err := AddZoned(n, z, cal, d.Internal(), false)
	if err != nil {
		return 0, err
	}
	return TotalZoned(n, end, z, cal, u)
}

func TotalPlainDuration(d Duration, day Date, cal *Calendar, u Unit) (float64, error) {
	a, b, err := d.after(day, cal)
	if err != nil {
		return 0, err
	}
	return TotalPlain(a, b, cal, u)
}

func TotalDuration(d Duration, u Unit) (float64, error) {
	if d.Largest().Calendar() || u.Calendar() {
		return 0, errNoRelative
	}
	return TotalTime(d.Internal24().T, u), nil
}

// ExactDuration is d in nanoseconds, its years, months and weeks from day.
func ExactDuration(d Duration, day Date, cal *Calendar) (Int, error) {
	in := d.Internal()
	days := in.Days
	if in.Years != 0 || in.Months != 0 || in.Weeks != 0 {
		in.Days = 0
		end, err := cal.Add(day, in.DateDuration, false)
		if err != nil {
			return Int{}, err
		}
		days += end.EpochDays() - day.EpochDays()
	}
	return AddTime(in.T, I(int64(days)).Mul(nsPerDay))
}

// RoundTime is d with its time part rounded, as its string has it.
func (d Duration) RoundTime(inc int64, u Unit, m Mode) (Duration, error) {
	in := d.Internal()
	var err error
	if in.T, err = RoundTime(in.T, inc, u, m); err != nil {
		return d, err
	}
	return in.Duration(Larger(d.Largest(), Second))
}
