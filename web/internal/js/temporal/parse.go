package temporal

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/zones"
)

// Format is what a string may be: an ISO 8601 / RFC 9557 one, by the
// specification's goals.
type Format int

const (
	FormatDateTime  Format = iota // TemporalDateTimeString[~Zoned]
	FormatZoned                   // TemporalDateTimeString[+Zoned]
	FormatInstant                 // TemporalInstantString
	FormatTime                    // TemporalTimeString
	FormatMonthDay                // TemporalMonthDayString
	FormatYearMonth               // TemporalYearMonthString
)

// Parsed is ParseISODateTime's result.
type Parsed struct {
	Date
	NoYear, noDay bool
	T             Time
	HasTime       bool
	Z             bool
	HasOffset     bool
	Offset        int64 // in nanoseconds
	SubMinute     bool  // the offset was written with seconds
	Zone          string
	Calendar      string // "" for none
}

// TimeOffset is what the string says of the time's offset.
func (r *Parsed) TimeOffset() Offset {
	switch {
	case r.Z:
		return Offset{Kind: OffsetExact}
	case r.HasOffset:
		return Offset{Kind: OffsetGiven, Ns: r.Offset, Minutes: !r.SubMinute}
	}
	return Offset{}
}

type parser struct {
	s string
	i int
}

func (p *parser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *parser) accept(set string) bool {
	if c := p.peek(); c != 0 && strings.IndexByte(set, c) >= 0 {
		p.i++
		return true
	}
	return false
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

func alpha(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// num is n digits, from lo to hi.
func (p *parser) num(n, lo, hi int) (int, bool) {
	if p.i+n > len(p.s) {
		return 0, false
	}
	v := 0
	for _, c := range []byte(p.s[p.i : p.i+n]) {
		if !digit(c) {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	if v < lo || v > hi {
		return 0, false
	}
	p.i += n
	return v, true
}

func (p *parser) year() (int, bool) {
	switch c := p.peek(); c {
	case '+', '-':
		p.i++
		y, ok := p.num(6, 0, 999999)
		if c == '-' {
			return -y, ok && y != 0
		}
		return y, ok
	}
	return p.num(4, 0, 9999)
}

func (p *parser) date() (d Date, ok bool) {
	if d.Y, ok = p.year(); !ok {
		return
	}
	ext := p.accept("-")
	if d.M, ok = p.num(2, 1, 12); !ok || ext != p.accept("-") {
		return d, false
	}
	d.D, ok = p.num(2, 1, 31)
	return d, ok && ValidDate(d.Y, d.M, d.D)
}

func (p *parser) yearMonth() (d Date, ok bool) {
	if d.Y, ok = p.year(); !ok {
		return
	}
	p.accept("-")
	d.M, ok = p.num(2, 1, 12)
	d.D = 1
	return
}

func (p *parser) monthDay() (d Date, ok bool) {
	if strings.HasPrefix(p.s[p.i:], "--") {
		p.i += 2
	}
	d.Y = 1972
	if d.M, ok = p.num(2, 1, 12); !ok {
		return
	}
	p.accept("-")
	d.D, ok = p.num(2, 1, 31)
	return d, ok && ValidDate(d.Y, d.M, d.D)
}

// fraction is an optional decimal fraction of 1 to 9 digits, of 10**9.
func (p *parser) fraction() (n int, some, ok bool) {
	if !p.accept(".,") {
		return 0, false, true
	}
	i := p.i
	for digit(p.peek()) {
		p.i++
	}
	if w := p.i - i; w < 1 || w > 9 {
		return 0, true, false
	}
	n, _ = strconv.Atoi((p.s[i:p.i] + "00000000")[:9])
	return n, true, true
}

// clock is a time, or an offset's: hours, minutes, seconds (to maxSec)
// and nanoseconds; parts is how many of the first three there were.
func (p *parser) clock(maxSec int) (t Time, parts int, ok bool) {
	h, ok := p.num(2, 0, 23)
	if !ok {
		return 0, 0, false
	}
	ext := p.accept(":")
	if !ext && !digit(p.peek()) {
		return MakeTime(h, 0, 0, 0, 0, 0), 1, true
	}
	m, ok := p.num(2, 0, 59)
	if !ok {
		return 0, 0, false
	}
	if ext && !p.accept(":") || !ext && !digit(p.peek()) {
		return MakeTime(h, m, 0, 0, 0, 0), 2, true
	}
	s, ok := p.num(2, 0, maxSec)
	if !ok {
		return 0, 0, false
	}
	f, _, ok := p.fraction()
	return MakeTime(h, m, min(s, 59), 0, 0, f), 3, ok
}

func (p *parser) offset() (ns int64, parts int, ok bool) {
	neg := p.peek() == '-'
	if !p.accept("+-") {
		return 0, 0, false
	}
	t, parts, ok := p.clock(59)
	if neg {
		t = -t
	}
	return int64(t), parts, ok
}

// timeOffset is a time, and the offset that may follow it (Z, if it may
// be).
func (p *parser) timeOffset(r *Parsed, z bool) (ok bool) {
	r.HasTime = true
	if r.T, _, ok = p.clock(60); !ok {
		return false
	}
	switch p.peek() {
	case 'Z', 'z':
		p.i++
		r.Z = true
		return z
	case '+', '-':
		var parts int
		r.Offset, parts, ok = p.offset()
		r.HasOffset, r.SubMinute = true, parts == 3
	}
	return ok
}

func zoneName(s string) bool {
	for part := range strings.SplitSeq(s, "/") {
		if part == "" {
			return false
		}
		for i, c := range []byte(part) {
			if !alpha(c) && c != '.' && c != '_' && (i == 0 || !digit(c) && c != '-' && c != '+') {
				return false
			}
		}
	}
	return true
}

// parseZoneID is ParseTimeZoneIdentifier: a name, or an offset in
// minutes.
func parseZoneID(s string) (name string, min int, ok bool) {
	if zoneName(s) {
		return s, 0, true
	}
	p := &parser{s: s}
	ns, parts, ok := p.offset()
	if !ok || parts > 2 || p.i != len(s) {
		return "", 0, false
	}
	return "", int(ns / 60e9), true
}

func annotationValue(s string) bool {
	for part := range strings.SplitSeq(s, "-") {
		if part == "" {
			return false
		}
		for _, c := range []byte(part) {
			if !alpha(c) && !digit(c) {
				return false
			}
		}
	}
	return true
}

// annotations are the [zone] and [key=value]s to the string's end.
func (p *parser) annotations(r *Parsed) bool {
	calCritical := false
	for first := true; p.i < len(p.s); first = false {
		end := strings.IndexByte(p.s[p.i:], ']')
		if p.s[p.i] != '[' || end < 0 {
			return false
		}
		a, critical := strings.CutPrefix(p.s[p.i+1:p.i+end], "!")
		p.i += end + 1
		key, val, kv := strings.Cut(a, "=")
		if !kv {
			if _, _, ok := parseZoneID(a); !ok || !first {
				return false
			}
			r.Zone = a
			continue
		}
		if key == "" || !annotationValue(val) {
			return false
		}
		for i, c := range []byte(key) {
			if (c < 'a' || c > 'z') && c != '_' && (i == 0 || !digit(c) && c != '-') {
				return false
			}
		}
		if key != "u-ca" {
			if critical {
				return false
			}
			continue
		}
		if r.Calendar == "" {
			r.Calendar, calCritical = val, critical
		} else if critical || calCritical {
			return false
		}
	}
	return true
}

func parseDateTime(s string, zoned, needTime bool) (r Parsed, ok bool) {
	p := &parser{s: s}
	if r.Date, ok = p.date(); !ok {
		return
	}
	if p.accept(" Tt") {
		if !p.timeOffset(&r, zoned) {
			return r, false
		}
	} else if needTime {
		return r, false
	}
	return r, p.annotations(&r) && (!zoned || r.Zone != "")
}

func parseInstant(s string) (r Parsed, ok bool) {
	p := &parser{s: s}
	if r.Date, ok = p.date(); !ok || !p.accept(" Tt") || !p.timeOffset(&r, true) || !r.Z && !r.HasOffset {
		return r, false
	}
	return r, p.annotations(&r)
}

func parseTime(s string) (r Parsed, ok bool) {
	p := &parser{s: s}
	r.Date = Date{0, 1, 1}
	if !p.accept("Tt") {
		// (one that could be a month and day, or a year and month, isn't)
		if !p.timeOffset(&r, false) {
			return r, false
		}
		for _, f := range []func(*parser) (Date, bool){(*parser).monthDay, (*parser).yearMonth} {
			q := &parser{s: s[:p.i]}
			if _, ok := f(q); ok && q.i == len(q.s) {
				return r, false
			}
		}
	} else if !p.timeOffset(&r, false) {
		return r, false
	}
	return r, p.annotations(&r)
}

func parsePart(s string, md bool) (r Parsed, ok bool) {
	p := &parser{s: s}
	if md {
		r.NoYear = true
		r.Date, ok = p.monthDay()
	} else {
		r.noDay = true
		r.Date, ok = p.yearMonth()
	}
	return r, ok && p.annotations(&r)
}

// Parse is ParseISODateTime, to any of the formats.
func Parse(s string, formats ...Format) (*Parsed, error) {
	for _, f := range formats {
		var r Parsed
		var ok bool
		switch f {
		case FormatDateTime:
			r, ok = parseDateTime(s, false, false)
		case FormatZoned:
			r, ok = parseDateTime(s, true, false)
		case FormatInstant:
			r, ok = parseInstant(s)
		case FormatTime:
			if r, ok = parseTime(s); !ok {
				r, ok = parseDateTime(s, false, true)
			}
		case FormatMonthDay, FormatYearMonth:
			if r, ok = parsePart(s, f == FormatMonthDay); !ok {
				r, ok = parseDateTime(s, false, false)
			}
		}
		if !ok {
			continue
		}
		if (r.NoYear || r.noDay) && r.Calendar != "" && !strings.EqualFold(r.Calendar, "iso8601") {
			break
		}
		return &r, nil
	}
	if len(s) > 100 {
		s = s[:100] + "..."
	}
	return nil, errors.New("Invalid ISO 8601 string: " + s)
}

var anyFormat = []Format{FormatZoned, FormatDateTime, FormatInstant, FormatTime, FormatMonthDay, FormatYearMonth}

// ParseCalendarString is ParseTemporalCalendarString.
func ParseCalendarString(s string) (string, error) {
	if annotationValue(s) {
		if _, ok := calendars[zones.Lower(s)]; ok {
			return s, nil
		}
	}
	r, err := Parse(s, anyFormat...)
	if err == nil {
		if r.Calendar == "" {
			return "iso8601", nil
		}
		return r.Calendar, nil
	}
	if annotationValue(s) {
		return s, nil
	}
	return "", errors.New("Invalid calendar: " + s)
}

// ParseZone is ToTemporalTimeZoneIdentifier of a string.
func ParseZone(s string) (*Zone, error) {
	name, min, ok := parseZoneID(s)
	if !ok {
		r, err := Parse(s, anyFormat...)
		switch {
		case err != nil:
			return nil, errors.New("Invalid time zone: " + s)
		case r.Zone != "":
			name, min, _ = parseZoneID(r.Zone)
		case r.Z:
			name = "UTC"
		case r.HasOffset && !r.SubMinute:
			min = int(r.Offset / 60e9)
		default:
			return nil, errors.New("Invalid time zone: " + s)
		}
	}
	if name == "" {
		return OffsetZone(min), nil
	}
	if z := NamedZone(name); z != nil {
		return z, nil
	}
	return nil, errors.New("Invalid time zone: " + name)
}

// ZoneID is a zone by its identifier alone.
func ZoneID(s string) (*Zone, error) {
	if _, _, ok := parseZoneID(s); !ok {
		return nil, errors.New("Invalid time zone: " + s)
	}
	return ParseZone(s)
}

// ParseOffset is ParseDateTimeUTCOffset.
func ParseOffset(s string) (int64, error) {
	p := &parser{s: s}
	ns, _, ok := p.offset()
	if !ok || p.i != len(s) {
		return 0, errors.New("Invalid offset: " + s)
	}
	return ns, nil
}

// ParseMonthCode is ParseMonthCode of a string.
func ParseMonthCode(s string) (MonthCode, error) {
	if len(s) == 3 || len(s) == 4 && s[3] == 'L' {
		if s[0] == 'M' && digit(s[1]) && digit(s[2]) {
			return MonthCode{int(s[1]-'0')*10 + int(s[2]-'0'), len(s) == 4}, nil
		}
	}
	return MonthCode{}, errors.New("Invalid month code: " + s)
}

// ParseDuration is ParseTemporalDurationString.
func ParseDuration(s string) (Duration, error) {
	d, ok := parseDuration(s)
	if !ok || !d.Valid() {
		return d, errors.New("Invalid duration: " + s)
	}
	return d, nil
}

func parseDuration(s string) (d Duration, ok bool) {
	p := &parser{s: s}
	neg := p.peek() == '-'
	p.accept("+-")
	if !p.accept("Pp") {
		return d, false
	}
	any, inTime := false, false
	next := 0 // the first field there may still be
	for p.i < len(p.s) {
		if !inTime && p.accept("Tt") {
			inTime, any, next = true, false, 4
			continue
		}
		i := p.i
		for digit(p.peek()) {
			p.i++
		}
		if p.i == i {
			return d, false
		}
		v, _ := strconv.ParseFloat(p.s[i:p.i], 64)
		if math.IsInf(v, 0) {
			return d, false
		}
		f, some, ok := p.fraction()
		if !ok || some && !inTime {
			return d, false
		}
		units, at := "YMWD", 0
		if inTime {
			units, at = "HMS", 4
		}
		k := strings.IndexByte(units, p.peek()&^0x20)
		if k < 0 || !alpha(p.peek()) || at+k < next {
			return d, false
		}
		p.i++
		d[at+k], any, next = v, true, at+k+1
		if some { // (it's the last)
			ns := f * int([]int64{3600, 60, 1}[k])
			for j := range [5]int{} {
				if u := 5 + j; u > at+k {
					l := int((Hour + Unit(j) + 1).Len())
					d[u] = float64(ns / l)
					ns %= l
				}
			}
			break
		}
	}
	if !any || p.i != len(p.s) {
		return d, false
	}
	if neg {
		d = d.Negated()
	}
	return d, true
}
