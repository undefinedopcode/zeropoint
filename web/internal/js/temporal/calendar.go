package temporal

import (
	"errors"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/js/zones"
)

// TypeError is an error scripts see as a TypeError (the others are
// RangeErrors).
type TypeError string

func (e TypeError) Error() string { return string(e) }

// MonthCode is a month's code: its number in a common year, and whether
// it's the leap month after that one.
type MonthCode struct {
	N    int
	Leap bool
}

func (c MonthCode) String() string {
	b := appendPad([]byte{'M'}, c.N, 2)
	if c.Leap {
		b = append(b, 'L')
	}
	return string(b)
}

func (c MonthCode) order() int {
	if c.Leap {
		return c.N*2 + 1
	}
	return c.N * 2
}

// year is a calendar's year: the day it starts on (from 1970), its
// months' lengths, and which of them is the leap month (from 1; 0: none).
type year struct {
	y, start, days, n, leap int
	lens                    [13]uint8
	leapYear                bool
}

// Calendar is a calendar.
type Calendar struct {
	ID       string
	yearsOff int // for those with the ISO calendar's months: its year less the ISO one's
	iso      bool
	make     func(y int) *year // the others' years
	guess    func(n int) int   // the year day n is in, or near it
	eras     []era
	eraOf    func(d Date, y int) (string, int)
	special  []MonthCode // the month codes besides M01 to M12
	midYear  bool        // eras can start in the middle of a year
	cache    [64]atomic.Pointer[year]
}

// era is an era of a calendar: its year's e is the calendar's off + e,
// or off - e going back.
type era struct {
	name, alias string
	off         int
	back        bool
}

// ISO is the calendar iso8601.
var ISO *Calendar

// calendars are all of them, by any name.
var calendars = map[string]*Calendar{}

// FindCalendar is CanonicalizeCalendar.
func FindCalendar(id string) (*Calendar, error) {
	if id == "iso8601" {
		return ISO, nil
	}
	if c := calendars[zones.Lower(id)]; c != nil {
		return c, nil
	}
	return nil, errors.New("Invalid calendar: " + id)
}

// maxYear bounds the years there's anything to compute for (any
// calendar's of the dates there are, and more).
const maxYear = 400000

func (c *Calendar) year(y int) *year {
	slot := &c.cache[uint(y)%64]
	if p := slot.Load(); p != nil && p.y == y {
		return p
	}
	var p *year
	if c.iso {
		p = &year{start: epochDays(y-c.yearsOff, 1, 1), n: 12, leapYear: leapYear(y - c.yearsOff)}
		for m := range 12 {
			p.lens[m] = uint8(isoDaysInMonth(y-c.yearsOff, m+1))
		}
	} else {
		p = c.make(y)
	}
	p.y = y
	for _, l := range p.lens {
		p.days += int(l)
	}
	slot.Store(p)
	return p
}

// code is the code of the year's month m, month the month of code k (0:
// the year hasn't one).
func (p *year) code(m int) MonthCode {
	switch {
	case p.leap == 0 || m < p.leap:
		return MonthCode{m, false}
	case m == p.leap:
		return MonthCode{m - 1, true}
	}
	return MonthCode{m - 1, false}
}

func (p *year) month(k MonthCode) int {
	if k.Leap {
		if p.leap == k.N+1 {
			return p.leap
		}
		return 0
	}
	if p.leap != 0 && k.N >= p.leap {
		return k.N + 1
	}
	return k.N
}

func (p *year) day(m, d int) int {
	n := p.start + d - 1
	for _, l := range p.lens[:m-1] {
		n += int(l)
	}
	return n
}

// date is a date in a calendar, its month by number.
type date struct{ y, m, d int }

func (c *Calendar) date(d Date) date {
	if c.iso {
		return date{d.Y + c.yearsOff, d.M, d.D}
	}
	n := d.EpochDays()
	y := c.guess(n)
	p := c.year(y)
	for n < p.start {
		p = c.year(p.y - 1)
	}
	for n >= p.start+p.days {
		p = c.year(p.y + 1)
	}
	n -= p.start
	m := 0
	for m < p.n-1 && n >= int(p.lens[m]) {
		n -= int(p.lens[m])
		m++
	}
	return date{p.y, m + 1, n + 1}
}

func (c *Calendar) isoDate(d date) Date {
	if c.iso {
		return Date{d.y - c.yearsOff, d.m, d.d}
	}
	return FromEpochDays(c.year(d.y).day(d.m, d.d))
}

// CalDate is a Calendar Date Record.
type CalDate struct {
	Era                     string // "" for none
	EraYear, Year           int
	Month                   int
	Code                    MonthCode
	Day                     int
	DayOfYear               int
	DaysInMonth, DaysInYear int
	MonthsInYear            int
	InLeapYear              bool
}

// Of is CalendarISOToDate.
func (c *Calendar) Of(d Date) CalDate {
	k := c.date(d)
	p := c.year(k.y)
	r := CalDate{Year: k.y, Month: k.m, Code: p.code(k.m), Day: k.d, DayOfYear: p.day(k.m, k.d) - p.start + 1,
		DaysInMonth: int(p.lens[k.m-1]), DaysInYear: p.days, MonthsInYear: p.n, InLeapYear: p.leapYear}
	if c.eraOf != nil {
		r.Era, r.EraYear = c.eraOf(d, k.y)
	}
	return r
}

// constrainCode is ConstrainMonthCode, and its month's number.
func (c *Calendar) constrainCode(p *year, k MonthCode, reject bool) (MonthCode, int, error) {
	if m := p.month(k); m != 0 {
		return k, m, nil
	}
	if reject {
		return k, 0, errors.New("Month code " + k.String() + " isn't in the year")
	}
	k.Leap = false
	if c.ID == "hebrew" { // (Adar I's in Adar)
		k.N++
	}
	return k, p.month(k), nil
}

// balance is months from the month m of year y (which it may be outside
// of), as a year and month.
func (c *Calendar) balance(y, m int) (*year, int, error) {
	if len(c.special) == 0 || !c.special[0].Leap {
		n := 12 + len(c.special)
		y, m = y+floorDiv(m-1, n), floorMod(m-1, n)+1
		if y < -maxYear || y > maxYear {
			return nil, 0, ErrLimits
		}
		return c.year(y), m, nil
	}
	p := c.year(y)
	for m < 1 && p.y > -maxYear {
		p = c.year(p.y - 1)
		m += p.n
	}
	for m > p.n && p.y < maxYear {
		m -= p.n
		p = c.year(p.y + 1)
	}
	if m < 1 || m > p.n {
		return nil, 0, ErrLimits
	}
	return p, m, nil
}

// Add is CalendarDateAdd.
func (c *Calendar) Add(d Date, dur DateDuration, reject bool) (Date, error) {
	n := d.EpochDays()
	if dur.Years != 0 || dur.Months != 0 {
		k := c.date(d)
		code := c.year(k.y).code(k.m)
		if y := k.y + dur.Years; y < -maxYear || y > maxYear {
			return d, ErrLimits
		}
		_, m, err := c.constrainCode(c.year(k.y+dur.Years), code, reject)
		if err != nil {
			return d, err
		}
		p, m, err := c.balance(k.y+dur.Years, m+dur.Months)
		if err != nil {
			return d, err
		}
		if l := int(p.lens[m-1]); k.d > l {
			if reject {
				return d, ErrDate
			}
			k.d = l
		}
		n = p.day(m, k.d)
	}
	n += dur.Weeks*7 + dur.Days
	if n < -maxDay-1 || n > maxDay {
		return d, ErrLimits
	}
	return FromEpochDays(n), nil
}

// Until is CalendarDateUntil.
func (c *Calendar) Until(a, b Date, largest Unit) (r DateDuration) {
	na, nb := a.EpochDays(), b.EpochDays()
	sign := 1
	if na == nb {
		return
	} else if na > nb {
		sign = -1
	}
	if largest <= Month {
		ka, kb := c.date(a), c.date(b)
		pa, pb := c.year(ka.y), c.year(kb.y)
		past := func(y, m, d int) bool { // is it beyond b?
			switch {
			case y != kb.y:
				return (y > kb.y) == (sign > 0)
			case m != kb.m:
				return (m > kb.m) == (sign > 0)
			}
			return d != kb.d && (d > kb.d) == (sign > 0)
		}
		code := pa.code(ka.m)
		if largest == Year {
			r.Years = kb.y - ka.y
			if r.Years != 0 {
				// (by the month's code, whether the year has it or not)
				o, ob := code.order(), pb.code(kb.m).order()
				_, m, _ := c.constrainCode(pb, code, false)
				if o != ob && (o > ob) == (sign > 0) || past(kb.y, m, ka.d) {
					r.Years -= sign
				}
			}
		}
		p := c.year(ka.y + r.Years)
		_, m, _ := c.constrainCode(p, code, false)
		// the months to b's
		r.Months = kb.m - m
		if len(c.special) == 0 || !c.special[0].Leap {
			r.Months += (kb.y - p.y) * p.n
		} else {
			for y := p.y; y < kb.y; y++ {
				r.Months += c.year(y).n
			}
			for y := kb.y; y < p.y; y++ {
				r.Months -= c.year(y).n
			}
		}
		if r.Months*sign < 0 {
			r.Months = 0
		} else if r.Months != 0 && past(kb.y, kb.m, ka.d) {
			r.Months -= sign
		}
		p, m, _ = c.balance(p.y, m+r.Months)
		na = p.day(m, min(ka.d, int(p.lens[m-1])))
	}
	r.Days = nb - na
	if largest == Week {
		r.Weeks, r.Days = r.Days/7, r.Days%7
	}
	return
}

// ---- fields

// Field is a property dates and times are made from, in the order
// they're read.
type Field int

const (
	FDay Field = iota
	FEra
	FEraYear
	FHour
	FMicrosecond
	FMillisecond
	FMinute
	FMonth
	FMonthCode
	FNanosecond
	FOffset
	FSecond
	FTimeZone
	FYear
	NumFields
)

// FieldNames are their properties.
var FieldNames = [NumFields]string{"day", "era", "eraYear", "hour", "microsecond", "millisecond", "minute", "month", "monthCode",
	"nanosecond", "offset", "second", "timeZone", "year"}

// FieldSet is some of them.
type FieldSet uint32

func Set(fs ...Field) (s FieldSet) {
	for _, f := range fs {
		s |= 1 << f
	}
	return
}

func (s FieldSet) Has(f Field) bool { return s&(1<<f) != 0 }

// The sets that go together.
var (
	DateFields = Set(FYear, FMonth, FMonthCode, FDay)
	TimeFields = Set(FHour, FMinute, FSecond, FMillisecond, FMicrosecond, FNanosecond)
)

// Fields is a Calendar Fields Record.
type Fields struct {
	Has    FieldSet
	Era    string
	Code   MonthCode
	Offset int64
	Zone   *Zone
	N      [NumFields]int // the numbers
}

// Time is the time's fields, in order.
func (f *Fields) Time() [6]int {
	return [6]int{f.N[FHour], f.N[FMinute], f.N[FSecond], f.N[FMillisecond], f.N[FMicrosecond], f.N[FNanosecond]}
}

// SetTime sets them to t's.
func (f *Fields) SetTime(t Time) {
	v := t.Fields()
	for i, k := range [6]Field{FHour, FMinute, FSecond, FMillisecond, FMicrosecond, FNanosecond} {
		f.N[k] = v[i]
	}
	f.Has |= TimeFields
}

// Extra is CalendarExtraFields: the fields besides those in s.
func (c *Calendar) Extra(s FieldSet) FieldSet {
	if s.Has(FYear) && c.eras != nil {
		return Set(FEra, FEraYear)
	}
	return 0
}

// Fields is ISODateToFields, of the fields in s.
func (c *Calendar) Fields(d Date, s FieldSet) *Fields {
	k := c.date(d)
	f := &Fields{Has: s&Set(FYear, FDay) | Set(FMonthCode), Code: c.year(k.y).code(k.m)}
	f.N[FDay], f.N[FYear] = k.d, k.y
	return f
}

// Merge is CalendarMergeFields.
func (c *Calendar) Merge(a, b *Fields) *Fields {
	ignore := b.Has
	if s := Set(FMonth, FMonthCode); ignore&s != 0 {
		ignore |= s
	}
	if s := Set(FEra, FEraYear, FYear); c.eras != nil && ignore&s != 0 {
		ignore |= s
	}
	if c.midYear && ignore&Set(FDay, FMonth, FMonthCode) != 0 {
		ignore |= Set(FEra, FEraYear)
	}
	r := *a
	r.Has &^= ignore
	r.Has |= b.Has
	for i := range r.N {
		if b.Has.Has(Field(i)) {
			r.N[i] = b.N[i]
		}
	}
	if b.Has.Has(FEra) {
		r.Era = b.Era
	}
	if b.Has.Has(FMonthCode) {
		r.Code = b.Code
	}
	if b.Has.Has(FOffset) {
		r.Offset = b.Offset
	}
	if b.Has.Has(FTimeZone) {
		r.Zone = b.Zone
	}
	return &r
}

func (c *Calendar) validCode(k MonthCode) bool {
	if !k.Leap && k.N >= 1 && k.N <= 12 {
		return true
	}
	for _, s := range c.special {
		if s == k {
			return true
		}
	}
	return false
}

// resolve is CalendarResolveFields: s has the year if one's needed, and
// the day.
func (c *Calendar) resolve(f *Fields, s FieldSet) error {
	need := func(k Field) error {
		return TypeError("Required property " + FieldNames[k] + " is missing or undefined")
	}
	needYear := s.Has(FYear)
	if c != ISO && (!f.Has.Has(FMonthCode) || f.Has.Has(FMonth)) {
		needYear = true
	}
	if needYear && !f.Has.Has(FYear) && (c.eras == nil || !f.Has.Has(FEra) || !f.Has.Has(FEraYear)) {
		return need(FYear)
	}
	if c.eras != nil && f.Has.Has(FEra) != f.Has.Has(FEraYear) {
		return TypeError("era and eraYear must be given together")
	}
	if s.Has(FDay) && !f.Has.Has(FDay) {
		return need(FDay)
	}
	if f.Has&Set(FMonth, FMonthCode) == 0 {
		return need(FMonth)
	}
	if c.eras != nil && f.Has.Has(FEraYear) {
		found := false
		for _, e := range c.eras {
			if e.name != f.Era && (e.alias == "" || e.alias != f.Era) {
				continue
			}
			found = true
			y := e.off + f.N[FEraYear]
			if e.back {
				y = e.off - f.N[FEraYear]
			}
			if f.Has.Has(FYear) && f.N[FYear] != y {
				return errors.New("year, era and eraYear don't agree")
			}
			f.N[FYear] = y
			f.Has |= Set(FYear)
		}
		if !found {
			return errors.New("Invalid era: " + f.Era)
		}
	}
	f.Has &^= Set(FEra, FEraYear)
	if c != ISO && f.Has.Has(FYear) && (f.N[FYear] < -maxYear || f.N[FYear] > maxYear) {
		return ErrLimits
	}
	if f.Has.Has(FMonthCode) {
		if !c.validCode(f.Code) {
			return errors.New("Invalid month code: " + f.Code.String())
		}
		if c == ISO || f.Has.Has(FYear) {
			m := f.Code.N
			if c != ISO {
				_, m, _ = c.constrainCode(c.year(f.N[FYear]), f.Code, false)
			}
			if f.Has.Has(FMonth) && f.N[FMonth] != m {
				return errors.New("month and monthCode don't agree")
			}
			f.N[FMonth] = m
			f.Has |= Set(FMonth)
		}
	}
	return nil
}

// toISO is CalendarDateToISO.
func (c *Calendar) toISO(f *Fields, reject bool) (Date, error) {
	if c == ISO {
		return RegulateDate(f.N[FYear], f.N[FMonth], f.N[FDay], reject)
	}
	p := c.year(f.N[FYear])
	if f.Has.Has(FMonthCode) {
		if _, _, err := c.constrainCode(p, f.Code, reject); err != nil {
			return Date{}, err
		}
	}
	m, d := f.N[FMonth], f.N[FDay]
	if reject && (m > p.n || d > int(p.lens[m-1])) {
		return Date{}, ErrDate
	}
	m = min(m, p.n)
	return c.isoDate(date{p.y, m, min(d, int(p.lens[m-1]))}), nil
}

// DateFrom is CalendarDateFromFields.
func (c *Calendar) DateFrom(f *Fields, reject bool) (Date, error) {
	if err := c.resolve(f, Set(FYear, FDay)); err != nil {
		return Date{}, err
	}
	d, err := c.toISO(f, reject)
	if err == nil && !d.WithinLimits() {
		err = ErrLimits
	}
	return d, err
}

// YearMonthFrom is CalendarYearMonthFromFields.
func (c *Calendar) YearMonthFrom(f *Fields, reject bool) (Date, error) {
	f.N[FDay] = 1
	f.Has |= Set(FDay)
	if err := c.resolve(f, Set(FYear)); err != nil {
		return Date{}, err
	}
	d, err := c.toISO(f, reject)
	if err == nil && !d.MonthWithinLimits() {
		err = ErrLimits
	}
	return d, err
}

// MonthDayFrom is CalendarMonthDayFromFields.
func (c *Calendar) MonthDayFrom(f *Fields, reject bool) (Date, error) {
	if err := c.resolve(f, Set(FDay)); err != nil {
		return Date{}, err
	}
	d := f.N[FDay]
	if c == ISO {
		y := 1972
		if f.Has.Has(FYear) {
			y = f.N[FYear]
		}
		r, err := RegulateDate(y, f.N[FMonth], d, reject)
		return Date{1972, r.M, r.D}, err
	}
	code := f.Code
	var days int
	if f.Has.Has(FYear) {
		p := c.year(f.N[FYear])
		if !FromEpochDays(p.start).WithinLimits() && !FromEpochDays(p.start+p.days-1).WithinLimits() {
			return Date{}, ErrLimits
		}
		m := f.N[FMonth]
		if m > p.n && reject {
			return Date{}, ErrDate
		}
		m = min(m, p.n)
		if !f.Has.Has(FMonthCode) {
			code = p.code(m)
		} else {
			var err error
			if code, _, err = c.constrainCode(p, code, reject); err != nil {
				return Date{}, err
			}
		}
		days = int(p.lens[m-1])
	} else if c.lunar() {
		days = 30
	} else {
		last := c.date(Date{1972, 12, 31}).y
		for y := last - 40; y <= last; y++ {
			if p := c.year(y); p.month(code) != 0 {
				days = max(days, int(p.lens[p.month(code)-1]))
			}
		}
	}
	if d > days && reject {
		return Date{}, ErrDate
	}
	d = min(d, days)
	r, ok := c.reference(code, d)
	if !ok && code.Leap {
		// (one that hasn't been, and isn't known to come)
		if reject {
			return Date{}, ErrDate
		}
		r, ok = c.reference(MonthCode{code.N, false}, d)
	}
	if !ok {
		return Date{}, ErrDate
	}
	return r, nil
}

func (c *Calendar) lunar() bool { return c.ID == "chinese" || c.ID == "dangi" }

// reference is the ISO date that stands for a month and day: the latest
// from 1900 to 1972, or else the earliest to 2035.
func (c *Calendar) reference(k MonthCode, d int) (Date, bool) {
	try := func(y int) (Date, bool) {
		p := c.year(y)
		m := p.month(k)
		if m == 0 || d > int(p.lens[m-1]) {
			return Date{}, false
		}
		return FromEpochDays(p.day(m, d)), true
	}
	last := c.date(Date{1972, 12, 31}).y
	for y := last; y > last-75; y-- {
		if r, ok := try(y); ok && r.Y <= 1972 && r.Y >= 1900 {
			return r, true
		}
	}
	for y := last; y < last+66; y++ {
		if r, ok := try(y); ok && r.Y > 1972 && r.Y <= 2035 {
			return r, true
		}
	}
	return Date{}, false
}
