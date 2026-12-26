package temporal

import (
	"errors"
	"math"
	"strconv"
)

// Date is an ISO 8601 calendar date.
type Date struct{ Y, M, D int }

// Time is a time of day in nanoseconds.
type Time int64

// DateTime is a date and a time of day.
type DateTime struct {
	Date
	T Time
}

// The errors, all RangeErrors.
var (
	ErrLimits    = errors.New("Date is outside of the supported range")
	ErrDate      = errors.New("Invalid date")
	ErrTime      = errors.New("Invalid time value")
	ErrDuration  = errors.New("Invalid duration")
	ErrInstant   = errors.New("Instant is outside of the supported range")
	ErrOffset    = errors.New("Offset doesn't match the time zone")
	ErrAmbiguous = errors.New("No such time in the time zone, or more than one")
)

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func floorMod(a, b int) int { return a - b*floorDiv(a, b) }

// Clamp is f, an integer, kept to what the arithmetic here can take
// (years and days beyond it are out of range all the same).
func Clamp(f float64) int { return int(min(max(f, -1e15), 1e15)) }

// EpochDays is the day d.Y-d.M-d.D's number, from 1970-01-01.
func (d Date) EpochDays() int { return epochDays(d.Y, d.M, d.D) }

func epochDays(y, m, d int) int {
	if m <= 2 {
		y--
		m += 12
	}
	era := floorDiv(y, 400)
	yoe := y - era*400
	doy := (153*(m-3)+2)/5 + d - 1
	return era*146097 + yoe*365 + yoe/4 - yoe/100 + doy - 719468
}

// FromEpochDays is day n's date.
func FromEpochDays(n int) Date {
	n += 719468
	era := floorDiv(n, 146097)
	doe := n - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := Date{yoe + era*400, mp + 3, doy - (153*mp+2)/5 + 1}
	if d.M > 12 {
		d.M -= 12
		d.Y++
	}
	return d
}

func leapYear(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

func isoDaysInMonth(y, m int) int {
	switch m {
	case 2:
		if leapYear(y) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}

// ValidDate is IsValidISODate.
func ValidDate(y, m, d int) bool { return m >= 1 && m <= 12 && d >= 1 && d <= isoDaysInMonth(y, m) }

// RegulateDate is RegulateISODate.
func RegulateDate(y, m, d int, reject bool) (Date, error) {
	if reject {
		if !ValidDate(y, m, d) {
			return Date{}, ErrDate
		}
		return Date{y, m, d}, nil
	}
	m = min(max(m, 1), 12)
	return Date{y, m, min(max(d, 1), isoDaysInMonth(y, m))}, nil
}

// balanceYearMonth is BalanceISOYearMonth.
func balanceYearMonth(y, m int) (int, int) { return y + floorDiv(m-1, 12), floorMod(m-1, 12) + 1 }

// AddDays is AddDaysToISODate.
func (d Date) AddDays(n int) Date { return FromEpochDays(d.EpochDays() + n) }

// Cmp is CompareISODate.
func (d Date) Cmp(e Date) int {
	for _, p := range [3][2]int{{d.Y, e.Y}, {d.M, e.M}, {d.D, e.D}} {
		if p[0] != p[1] {
			if p[0] < p[1] {
				return -1
			}
			return 1
		}
	}
	return 0
}

const (
	maxDay = 1e8 // the last exact time's day, from 1970
)

// maxInstant is nsMaxInstant (and minus it the least).
var maxInstant = I(maxDay).Mul(nsPerDay)

// WithinLimits is ISODateWithinLimits.
func (d Date) WithinLimits() bool {
	if d.Y < -271821 || d.Y > 275760 {
		return false
	}
	n := d.EpochDays()
	return n >= -maxDay-1 && n <= maxDay
}

// MonthWithinLimits is ISOYearMonthWithinLimits.
func (d Date) MonthWithinLimits() bool {
	return (d.Y > -271821 || d.Y == -271821 && d.M >= 4) && (d.Y < 275760 || d.Y == 275760 && d.M <= 9)
}

// DayOfWeek is ISODayOfWeek (1 Monday).
func (d Date) DayOfWeek() int { return floorMod(d.EpochDays()+3, 7) + 1 }

// DayOfYear is ISODayOfYear.
func (d Date) DayOfYear() int { return d.EpochDays() - epochDays(d.Y, 1, 1) + 1 }

// WeekOfYear is ISOWeekOfYear: the week and its year.
func (d Date) WeekOfYear() (week, year int) {
	n := d.EpochDays()
	thu := FromEpochDays(n - floorMod(n+3, 7) + 3)
	return (thu.DayOfYear()-1)/7 + 1, thu.Y
}

// ---- times

// MakeTime is a time of day of its fields, which must be valid.
func MakeTime(h, m, s, ms, us, ns int) Time {
	return Time(((int64(h)*60+int64(m))*60+int64(s))*1e9 + int64(ms)*1e6 + int64(us)*1e3 + int64(ns))
}

// Fields are the time's hour, minute, second, millisecond, microsecond
// and nanosecond.
func (t Time) Fields() [6]int {
	n := int(t)
	return [6]int{n / 3600e9, n / 60e9 % 60, n / 1e9 % 60, n / 1e6 % 1000, n / 1e3 % 1000, n % 1000}
}

// ValidTime is IsValidTime.
func ValidTime(f [6]int) bool {
	return f[0] >= 0 && f[0] < 24 && f[1] >= 0 && f[1] < 60 && f[2] >= 0 && f[2] < 60 &&
		f[3] >= 0 && f[3] < 1000 && f[4] >= 0 && f[4] < 1000 && f[5] >= 0 && f[5] < 1000
}

// RegulateTime is RegulateTime.
func RegulateTime(f [6]int, reject bool) (Time, error) {
	if reject {
		if !ValidTime(f) {
			return 0, ErrTime
		}
	} else {
		for i, hi := range [6]int{23, 59, 59, 999, 999, 999} {
			f[i] = min(max(f[i], 0), hi)
		}
	}
	return MakeTime(f[0], f[1], f[2], f[3], f[4], f[5]), nil
}

// balance is n nanoseconds from midnight as a time and its days on.
func balance(n Int) (Time, int) {
	q, r := n.FloorDiv(I(nsPerDay))
	return Time(r.Int64()), int(q.Int64())
}

// Add is AddTime: the time and the days on.
func (t Time) Add(d Int) (Time, int) { return balance(I(int64(t)).Add(d)) }

// Round is RoundTime: the time and the days on.
func (t Time) Round(inc int64, u Unit, m Mode) (Time, int) {
	if u == Day {
		return 0, int(Round(I(int64(t)), I(nsPerDay).Mul(inc), m).Int64() / nsPerDay)
	}
	up := int64(math.MaxInt64) // the unit above's length: what's above it stays
	if u > Hour {
		up = (u - 1).Len()
	}
	hi, lo := int64(t)/up*up, int64(t)%up
	return balance(I(hi).Add(Round(I(lo), I(u.Len()).Mul(inc), m)))
}

// ---- dates and times

// WithinLimits is ISODateTimeWithinLimits.
func (dt DateTime) WithinLimits() bool {
	if dt.Y < -271821 || dt.Y > 275760 {
		return false
	}
	lim := maxInstant.Add(I(nsPerDay))
	n := dt.EpochNs()
	return n.Cmp(lim.Neg()) > 0 && n.Cmp(lim) < 0
}

// EpochNs is GetUTCEpochNanoseconds.
func (dt DateTime) EpochNs() Int {
	return I(int64(dt.EpochDays())).Mul(nsPerDay).Add(I(int64(dt.T)))
}

// Cmp is CompareISODateTime.
func (dt DateTime) Cmp(e DateTime) int {
	if c := dt.Date.Cmp(e.Date); c != 0 {
		return c
	}
	return I(int64(dt.T)).Cmp(I(int64(e.T)))
}

// Round is RoundISODateTime.
func (dt DateTime) Round(inc int64, u Unit, m Mode) DateTime {
	t, days := dt.T.Round(inc, u, m)
	return DateTime{dt.AddDays(days), t}
}

// FromEpochNs is the date and time, in UTC, n nanoseconds from 1970.
func FromEpochNs(n Int) DateTime {
	t, days := balance(n)
	return DateTime{FromEpochDays(days), t}
}

// ValidInstant is IsValidEpochNanoseconds.
func ValidInstant(n Int) bool { return n.Abs().Cmp(maxInstant) <= 0 }

// AddInstant is AddInstant.
func AddInstant(n, d Int) (Int, error) {
	if n = n.Add(d); !ValidInstant(n) {
		return Int{}, ErrInstant
	}
	return n, nil
}

// checkDays is CheckISODaysRange.
func (d Date) checkDays() error {
	if d.Y < -300000 || d.Y > 300000 || d.EpochDays() > maxDay || d.EpochDays() < -maxDay {
		return ErrLimits
	}
	return nil
}

// ---- their strings

// The precisions of a time's string: digits after the seconds' point, or
const (
	PrecAuto   = -1 // as many as it needs
	PrecMinute = -2 // no seconds
)

func appendPad(b []byte, n, w int) []byte {
	s := strconv.Itoa(n)
	for i := len(s); i < w; i++ {
		b = append(b, '0')
	}
	return append(b, s...)
}

// appendYear is PadISOYear.
func appendYear(b []byte, y int) []byte {
	if y >= 0 && y <= 9999 {
		return appendPad(b, y, 4)
	}
	if y > 0 {
		return appendPad(append(b, '+'), y, 6)
	}
	return appendPad(append(b, '-'), -y, 6)
}

// AppendMonth appends the date's year and month, AppendMonthDay its
// month and day, Append all of it.
func (d Date) AppendMonth(b []byte) []byte { return appendPad(append(appendYear(b, d.Y), '-'), d.M, 2) }
func (d Date) AppendMonthDay(b []byte) []byte {
	return appendPad(append(appendPad(b, d.M, 2), '-'), d.D, 2)
}
func (d Date) Append(b []byte) []byte { return appendPad(append(d.AppendMonth(b), '-'), d.D, 2) }

// appendFraction is FormatFractionalSeconds.
func appendFraction(b []byte, ns, prec int) []byte {
	if prec == 0 || prec == PrecAuto && ns == 0 {
		return b
	}
	b = appendPad(append(b, '.'), ns, 9)
	if prec != PrecAuto {
		return b[:len(b)-9+prec]
	}
	for b[len(b)-1] == '0' {
		b = b[:len(b)-1]
	}
	return b
}

// Append appends the time, to prec.
func (t Time) Append(b []byte, prec int) []byte {
	f := t.Fields()
	b = appendPad(append(appendPad(b, f[0], 2), ':'), f[1], 2)
	if prec == PrecMinute {
		return b
	}
	return appendFraction(appendPad(append(b, ':'), f[2], 2), int(t%1e9), prec)
}

// Append is ISODateTimeToString (without a calendar).
func (dt DateTime) Append(b []byte, prec int) []byte {
	return dt.T.Append(append(dt.Date.Append(b), 'T'), prec)
}

// Precision is ToSecondsStringPrecisionRecord: of the smallest unit
// (Unset: digits, or PrecAuto).
func Precision(u Unit, digits int) (prec int, unit Unit, inc int64) {
	switch u {
	case Minute:
		return PrecMinute, Minute, 1
	case Second:
		return 0, Second, 1
	case Millisecond:
		return 3, u, 1
	case Microsecond:
		return 6, u, 1
	case Nanosecond:
		return 9, u, 1
	}
	pow := [...]int64{1, 10, 100}
	switch {
	case digits == PrecAuto:
		return digits, Nanosecond, 1
	case digits == 0:
		return 0, Second, 1
	case digits <= 3:
		return digits, Millisecond, pow[3-digits]
	case digits <= 6:
		return digits, Microsecond, pow[6-digits]
	}
	return digits, Nanosecond, pow[9-digits]
}
