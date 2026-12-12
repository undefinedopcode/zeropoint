// Package date is the engine's date arithmetic, as the spec defines it
// over a time value (ms since the epoch, a float64 that may be NaN), with
// local time from Go's zone data, plus the parser (from the sobek fork)
// and the string formats.
package date

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	MsPerDay = 86400000
	// MaxTime is the largest time value's magnitude.
	MaxTime = 8.64e15
)

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func mod(a, b float64) float64 {
	r := math.Mod(a, b)
	if r < 0 {
		r += b
	}
	return r
}

// Day is Day(t).
func Day(t float64) int64 { return int64(math.Floor(t / MsPerDay)) }

// TimeWithinDay is TimeWithinDay(t).
func TimeWithinDay(t float64) float64 { return mod(t, MsPerDay) }

// DayFromYear is DayFromYear(y).
func DayFromYear(y int64) int64 {
	return 365*(y-1970) + floorDiv(y-1969, 4) - floorDiv(y-1901, 100) + floorDiv(y-1601, 400)
}

func inLeapYear(y int64) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

// YearFromTime is YearFromTime(t).
func YearFromTime(t float64) int64 {
	d := Day(t)
	y := int64(math.Floor(float64(d)/365.2425)) + 1970
	for DayFromYear(y) > d {
		y--
	}
	for DayFromYear(y+1) <= d {
		y++
	}
	return y
}

var cumDays = [2][13]int64{
	{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334, 365},
	{0, 31, 60, 91, 121, 152, 182, 213, 244, 274, 305, 335, 366},
}

func leap(y int64) int {
	if inLeapYear(y) {
		return 1
	}
	return 0
}

// YearMonthDate is YearFromTime, MonthFromTime (0-11) and DateFromTime
// (1-31).
func YearMonthDate(t float64) (int64, int, int) {
	y := YearFromTime(t)
	d := Day(t) - DayFromYear(y)
	c := &cumDays[leap(y)]
	m := 0
	for m < 11 && d >= c[m+1] {
		m++
	}
	return y, m, int(d-c[m]) + 1
}

// WeekDay is WeekDay(t): 0 for Sunday.
func WeekDay(t float64) int { return int(mod(float64(Day(t))+4, 7)) }

// HourMinSecMs is HourFromTime, MinFromTime, SecFromTime and msFromTime.
func HourMinSecMs(t float64) (int, int, int, int) {
	w := int64(TimeWithinDay(t))
	return int(w / 3600000), int(w / 60000 % 60), int(w / 1000 % 60), int(w % 1000)
}

func toInteger(f float64) float64 {
	if math.IsNaN(f) {
		return 0
	}
	return math.Trunc(f) + 0
}

func finite(fs ...float64) bool {
	for _, f := range fs {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	return true
}

// MakeTime is MakeTime(hour, min, sec, ms).
func MakeTime(h, m, s, ms float64) float64 {
	if !finite(h, m, s, ms) {
		return math.NaN()
	}
	return toInteger(h)*3600000 + toInteger(m)*60000 + toInteger(s)*1000 + toInteger(ms)
}

// MakeDay is MakeDay(year, month, date).
func MakeDay(year, month, date float64) float64 {
	if !finite(year, month, date) {
		return math.NaN()
	}
	y, m, dt := toInteger(year), toInteger(month), toInteger(date)
	ym := y + math.Floor(m/12)
	if math.Abs(ym) > 400000 {
		return math.NaN()
	}
	mn := int(mod(m, 12))
	yi := int64(ym)
	day := DayFromYear(yi) + cumDays[leap(yi)][mn]
	return float64(day) + dt - 1
}

// MakeDate is MakeDate(day, time).
func MakeDate(day, t float64) float64 {
	tv := day*MsPerDay + t
	if !finite(tv) {
		return math.NaN()
	}
	return tv
}

// TimeClip is TimeClip(t).
func TimeClip(t float64) float64 {
	if !finite(t) || math.Abs(t) > MaxTime {
		return math.NaN()
	}
	return toInteger(t)
}

// offset is the local zone's offset (ms) and abbreviation at UTC time t.
func offset(t float64) (float64, string) {
	name, off := time.UnixMilli(int64(t)).In(time.Local).Zone()
	return float64(off) * 1000, name
}

// LocalTime is LocalTime(t).
func LocalTime(t float64) float64 {
	off, _ := offset(t)
	return t + off
}

// UTC is UTC(t) for local time t.
func UTC(t float64) float64 {
	if !finite(t) {
		return math.NaN()
	}
	off, _ := offset(t)
	off2, _ := offset(t - off)
	return t - off2
}

// Offset is the local zone's offset from UTC in minutes at time t (as
// getTimezoneOffset reports it, the other way round).
func Offset(t float64) float64 {
	off, _ := offset(t)
	return -off / 60000
}

// Parse is Date.parse(s): NaN if s isn't a date.
func Parse(s string) float64 {
	d, ok := parseDateISOString(s)
	if !ok {
		d, ok = parseDateOtherString(s)
	}
	if !ok || d.month > 12 || d.day > 31 || d.hour > 24 || d.min > 59 || d.sec > 59 ||
		(d.hour == 24 && (d.min != 0 || d.sec != 0 || d.msec != 0)) {
		return math.NaN()
	}
	t := MakeDate(MakeDay(float64(d.year), float64(d.month-1), float64(d.day)),
		MakeTime(float64(d.hour), float64(d.min), float64(d.sec), float64(d.msec)))
	if d.isLocal {
		t = UTC(t)
	} else {
		t -= float64(d.timeZoneOffset) * 60000
	}
	return TimeClip(t)
}

var (
	dayNames   = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	monthNames = [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
)

func yearString(y int64) string {
	if y < 0 {
		return fmt.Sprintf("-%04d", -y)
	}
	return fmt.Sprintf("%04d", y)
}

// DateString is DateString(tv) for local tv: "Tue Feb 01 2022".
func DateString(tv float64) string {
	y, m, d := YearMonthDate(tv)
	return fmt.Sprintf("%s %s %02d %s", dayNames[WeekDay(tv)], monthNames[m], d, yearString(y))
}

// TimeString is TimeString(tv): "13:04:05 GMT".
func TimeString(tv float64) string {
	h, m, s, _ := HourMinSecMs(tv)
	return fmt.Sprintf("%02d:%02d:%02d GMT", h, m, s)
}

// TimeZoneString is TimeZoneString(t) for UTC t: "+0100 (CET)".
func TimeZoneString(t float64) string {
	off, name := offset(t)
	sign := '+'
	if off < 0 {
		sign, off = '-', -off
	}
	mins := int64(off / 60000)
	s := fmt.Sprintf("%c%02d%02d", sign, mins/60, mins%60)
	if name != "" && !strings.ContainsAny(name, "+-0123456789") {
		s += " (" + name + ")"
	}
	return s
}

// ToDateString is ToDateString(t) for UTC t (Date.prototype.toString).
func ToDateString(t float64) string {
	if math.IsNaN(t) {
		return "Invalid Date"
	}
	l := LocalTime(t)
	return DateString(l) + " " + TimeString(l) + TimeZoneString(t)
}

// UTCString is toUTCString's: "Tue, 01 Feb 2022 13:04:05 GMT".
func UTCString(t float64) string {
	y, m, d := YearMonthDate(t)
	return fmt.Sprintf("%s, %02d %s %s %s", dayNames[WeekDay(t)], d, monthNames[m], yearString(y), TimeString(t))
}

// ISOString is toISOString's (t finite).
func ISOString(t float64) string {
	y, mo, d := YearMonthDate(t)
	h, mi, s, ms := HourMinSecMs(t)
	ys := fmt.Sprintf("%04d", y)
	if y < 0 {
		ys = fmt.Sprintf("-%06d", -y)
	} else if y > 9999 {
		ys = fmt.Sprintf("+%06d", y)
	}
	return fmt.Sprintf("%s-%02d-%02dT%02d:%02d:%02d.%03dZ", ys, mo+1, d, h, mi, s, ms)
}

// LocaleDateString and LocaleTimeString are en-US's: "2/1/2022" and
// "1:04:05 PM", for local tv.
func LocaleDateString(tv float64) string {
	y, m, d := YearMonthDate(tv)
	return fmt.Sprintf("%d/%d/%d", m+1, d, y)
}

func LocaleTimeString(tv float64) string {
	h, m, s, _ := HourMinSecMs(tv)
	ampm := "AM"
	if h >= 12 {
		ampm = "PM"
	}
	h %= 12
	if h == 0 {
		h = 12
	}
	return fmt.Sprintf("%d:%02d:%02d %s", h, m, s, ampm)
}
