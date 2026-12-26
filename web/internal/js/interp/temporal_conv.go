package interp

import (
	"errors"
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/temporal"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Temporal's objects are ordinary ones whose host value is one of these
// (or a temporal.Duration).
type (
	tDate struct {
		d   temporal.Date
		cal *temporal.Calendar
	}
	tTime     struct{ t temporal.Time }
	tDateTime struct {
		dt  temporal.DateTime
		cal *temporal.Calendar
	}
	tZoned struct {
		ns  temporal.Int
		z   *temporal.Zone
		cal *temporal.Calendar
	}
	tInstant   struct{ ns temporal.Int }
	tYearMonth struct {
		d   temporal.Date
		cal *temporal.Calendar
	}
	tMonthDay struct {
		d   temporal.Date
		cal *temporal.Calendar
	}
)

func (z tZoned) local() temporal.DateTime { return z.z.Local(z.ns) }

// tErr is a temporal error as scripts see it.
func (rt *Runtime) tErr(err error) *Throw {
	if te := temporal.TypeError(""); errors.As(err, &te) {
		return rt.typeError("%s", string(te))
	}
	return rt.rangeError("%s", err.Error())
}

// ---- options

// tOptions is GetOptionsObject (nil for undefined).
func (rt *Runtime) tOptions(v value.Value) (*object.Object, *Throw) {
	if v.IsUndefined() {
		return nil, nil
	}
	if o := object.Of(v); o != nil {
		return o, nil
	}
	return nil, rt.typeError("Options must be an object, not %s", rt.describe(v))
}

// tOptionsOr is an argument that may be a string: options with just that
// under key.
func (rt *Runtime) tOptionsOr(v value.Value, key string) (*object.Object, *Throw) {
	if v.IsUndefined() {
		return nil, rt.typeError("Options are required")
	}
	if v.HeapKind() == value.KindString {
		o := object.New(rt.Realm, nil)
		o.DefineOwnProperty(rt.key(key), object.Property{Value: v, Flags: object.Writable | object.Enumerable | object.Configurable})
		return o, nil
	}
	return rt.tOptions(v)
}

func (rt *Runtime) tGet(o *object.Object, key string) (value.Value, *Throw) {
	if o == nil {
		return value.Undefined, nil
	}
	return rt.getProp(o.Value(), o, rt.key(key))
}

// tEnum is an option that's one of names: its index (def if there's
// none).
func (rt *Runtime) tEnum(o *object.Object, key string, names []string, def int) (int, *Throw) {
	v, th := rt.tGet(o, key)
	if th != nil || v.IsUndefined() {
		return def, th
	}
	s, th := rt.ToString(v)
	if th != nil {
		return 0, th
	}
	str := s.String()
	for i, n := range names {
		if n == str {
			return i, nil
		}
	}
	return 0, rt.rangeError("Value %s out of range for Temporal options property %s", str, key)
}

func (rt *Runtime) tOverflow(o *object.Object) (reject bool, th *Throw) {
	i, th := rt.tEnum(o, "overflow", []string{"constrain", "reject"}, 0)
	return i == 1, th
}

// tOverflowOf is that of an options argument.
func (rt *Runtime) tOverflowOf(v value.Value) (reject bool, th *Throw) {
	o, th := rt.tOptions(v)
	if th != nil {
		return false, th
	}
	return rt.tOverflow(o)
}

func (rt *Runtime) tDisambiguation(o *object.Object) (temporal.Disambiguation, *Throw) {
	i, th := rt.tEnum(o, "disambiguation", temporal.DisambiguationNames[:], 0)
	return temporal.Disambiguation(i), th
}

func (rt *Runtime) tOffsetOption(o *object.Object, def temporal.OffsetOption) (temporal.OffsetOption, *Throw) {
	i, th := rt.tEnum(o, "offset", temporal.OffsetOptionNames[:], int(def))
	return temporal.OffsetOption(i), th
}

func (rt *Runtime) tMode(o *object.Object, def temporal.Mode) (temporal.Mode, *Throw) {
	i, th := rt.tEnum(o, "roundingMode", temporal.ModeNames[:], int(def))
	return temporal.Mode(i), th
}

func (rt *Runtime) tIncrement(o *object.Object) (int64, *Throw) {
	v, th := rt.tGet(o, "roundingIncrement")
	if th != nil || v.IsUndefined() {
		return 1, th
	}
	f, th := rt.tInteger(v)
	if th != nil {
		return 0, th
	}
	if f < 1 || f > 1e9 {
		return 0, rt.rangeError("roundingIncrement value is out of range.")
	}
	return int64(f), nil
}

// tCheckIncrement is ValidateTemporalRoundingIncrement (inclusive if the
// increment may be max itself).
func (rt *Runtime) tCheckIncrement(inc, max int64, inclusive bool) *Throw {
	limit := max
	if !inclusive {
		limit--
	}
	if inc > limit && inc > 1 || max%inc != 0 {
		return rt.rangeError("roundingIncrement value is out of range.")
	}
	return nil
}

// tUnit is GetTemporalUnitValuedOption (Unset: there's none).
func (rt *Runtime) tUnit(o *object.Object, key string) (temporal.Unit, *Throw) {
	v, th := rt.tGet(o, key)
	if th != nil || v.IsUndefined() {
		return temporal.Unset, th
	}
	s, th := rt.ToString(v)
	if th != nil {
		return 0, th
	}
	if u := temporal.UnitOf(s.String()); u != temporal.Unset {
		return u, nil
	}
	return 0, rt.rangeError("Value %s out of range for Temporal options property %s", s.String(), key)
}

// tCheckUnit is ValidateTemporalUnitValue: u is from hi to lo, unset, or
// extra.
func (rt *Runtime) tCheckUnit(u, hi, lo temporal.Unit, key string, extra ...temporal.Unit) *Throw {
	if u == temporal.Unset || u >= hi && u <= lo {
		return nil
	}
	for _, e := range extra {
		if u == e {
			return nil
		}
	}
	return rt.rangeError("Invalid unit argument for %s", key)
}

// tDigits is GetTemporalFractionalSecondDigitsOption.
func (rt *Runtime) tDigits(o *object.Object) (int, *Throw) {
	v, th := rt.tGet(o, "fractionalSecondDigits")
	if th != nil || v.IsUndefined() {
		return temporal.PrecAuto, th
	}
	bad := func() *Throw { return rt.rangeError("fractionalSecondDigits value is out of range.") }
	if !v.IsNumber() {
		s, th := rt.ToString(v)
		if th != nil {
			return 0, th
		}
		if s.String() != "auto" {
			return 0, bad()
		}
		return temporal.PrecAuto, nil
	}
	f := math.Floor(v.Float64())
	if !(f >= 0 && f <= 9) {
		return 0, bad()
	}
	return int(f), nil
}

// tPrecision reads the options of a time's string, in their order:
// fractionalSecondDigits, offset (if wanted), roundingMode, smallestUnit,
// and what comes before that's checked.
type tPrecision struct {
	prec int
	unit temporal.Unit
	inc  int64
	mode temporal.Mode
}

func (rt *Runtime) tPrecision(o *object.Object, afterDigits, afterUnit func() *Throw) (p tPrecision, th *Throw) {
	digits, th := rt.tDigits(o)
	if th != nil {
		return
	}
	if afterDigits != nil {
		if th = afterDigits(); th != nil {
			return
		}
	}
	if p.mode, th = rt.tMode(o, temporal.Trunc); th != nil {
		return
	}
	u, th := rt.tUnit(o, "smallestUnit")
	if th != nil {
		return
	}
	if afterUnit != nil {
		if th = afterUnit(); th != nil {
			return
		}
	}
	if th = rt.tCheckUnit(u, temporal.Minute, temporal.Nanosecond, "smallestUnit"); th != nil {
		return
	}
	p.prec, p.unit, p.inc = temporal.Precision(u, digits)
	return
}

var showCalendarNames = []string{"auto", "always", "never", "critical"}

func (rt *Runtime) tShowCalendar(o *object.Object) (int, *Throw) {
	return rt.tEnum(o, "calendarName", showCalendarNames, 0)
}

// annotate is FormatCalendarAnnotation.
func annotate(b []byte, cal *temporal.Calendar, show int) []byte {
	if show == 2 || show == 0 && cal == temporal.ISO {
		return b
	}
	b = append(b, '[')
	if show == 3 {
		b = append(b, '!')
	}
	return append(append(append(b, "u-ca="...), cal.ID...), ']')
}

// tDifference is GetDifferenceSettings: units from hi to lo.
func (rt *Runtime) tDifference(v value.Value, since bool, hi, lo, defSmallest, defLargest temporal.Unit) (r temporal.Rounding, th *Throw) {
	o, th := rt.tOptions(v)
	if th != nil {
		return
	}
	if r.Largest, th = rt.tUnit(o, "largestUnit"); th != nil {
		return
	}
	if r.Inc, th = rt.tIncrement(o); th != nil {
		return
	}
	if r.Mode, th = rt.tMode(o, temporal.Trunc); th != nil {
		return
	}
	if r.Smallest, th = rt.tUnit(o, "smallestUnit"); th != nil {
		return
	}
	if th = rt.tCheckUnit(r.Largest, hi, lo, "largestUnit", temporal.Auto); th != nil {
		return
	}
	if th = rt.tCheckUnit(r.Smallest, hi, lo, "smallestUnit"); th != nil {
		return
	}
	if r.Smallest == temporal.Unset {
		r.Smallest = defSmallest
	}
	if r.Largest <= temporal.Auto {
		r.Largest = temporal.Larger(defLargest, r.Smallest)
	}
	if r.Largest > r.Smallest {
		return r, rt.rangeError("smallestUnit must not be larger than largestUnit")
	}
	if max := r.Smallest.MaxIncrement(); max != 0 {
		if th = rt.tCheckIncrement(r.Inc, max, false); th != nil {
			return
		}
	}
	if since {
		r.Mode = r.Mode.Negate()
	}
	return
}

// ---- numbers

// tInteger is ToIntegerWithTruncation.
func (rt *Runtime) tInteger(v value.Value) (float64, *Throw) {
	f, th := rt.toFloat(v)
	if th != nil {
		return 0, th
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, rt.rangeError("Invalid value: %s isn't finite", value.NumberToString(f))
	}
	return math.Trunc(f), nil
}

// tIntegral is ToIntegerIfIntegral.
func (rt *Runtime) tIntegral(v value.Value) (float64, *Throw) {
	f, th := rt.toFloat(v)
	if th != nil {
		return 0, th
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, rt.rangeError("Invalid value: %s isn't an integer", value.NumberToString(f))
	}
	return f + 0, nil
}

// tIntArgs is integer arguments, those that may be left out (from opt
// on) being def's.
func (rt *Runtime) tIntArgs(args []value.Value, opt int, out ...*int) *Throw {
	for i, p := range out {
		if v := arg(args, i); i < opt || !v.IsUndefined() {
			f, th := rt.tInteger(v)
			if th != nil {
				return th
			}
			*p = temporal.Clamp(f)
		}
	}
	return nil
}

// tEpochNs is ToBigInt(v) as an exact time.
func (rt *Runtime) tEpochNs(v value.Value) (temporal.Int, *Throw) {
	b, th := rt.ToBigInt(v)
	if th != nil {
		return temporal.Int{}, th
	}
	if b.BitLen() > 80 || !temporal.ValidInstant(temporal.FromBig(b)) {
		return temporal.Int{}, rt.tErr(temporal.ErrInstant)
	}
	return temporal.FromBig(b), nil
}

func isStr(v value.Value) bool { return v.HeapKind() == value.KindString }

// tPrimString is ToPrimitive(v, string), which must be a string.
func (rt *Runtime) tPrimString(v value.Value) (string, *Throw) {
	p, th := rt.ToPrimitive(v, "string")
	if th != nil {
		return "", th
	}
	if !isStr(p) {
		return "", rt.typeError("Expected a string, not %s", rt.describe(p))
	}
	return atom.StringOf(p).String(), nil
}

// ---- calendars and zones

// calendarOf is the calendar of a Temporal object that has one.
func calendarOf(o *object.Object) *temporal.Calendar {
	switch h := o.Host().(type) {
	case tDate:
		return h.cal
	case tDateTime:
		return h.cal
	case tZoned:
		return h.cal
	case tYearMonth:
		return h.cal
	case tMonthDay:
		return h.cal
	}
	return nil
}

func (rt *Runtime) tFindCalendar(id string) (*temporal.Calendar, *Throw) {
	if id == "" {
		return temporal.ISO, nil
	}
	c, err := temporal.FindCalendar(id)
	if err != nil {
		return nil, rt.tErr(err)
	}
	return c, nil
}

// tCalendarArg is a constructor's calendar argument.
func (rt *Runtime) tCalendarArg(v value.Value) (*temporal.Calendar, *Throw) {
	if v.IsUndefined() {
		return temporal.ISO, nil
	}
	if !isStr(v) {
		return nil, rt.typeError("Calendar must be a string.")
	}
	c, err := temporal.FindCalendar(atom.StringOf(v).String())
	if err != nil {
		return nil, rt.tErr(err)
	}
	return c, nil
}

// toCalendar is ToTemporalCalendarIdentifier.
func (rt *Runtime) toCalendar(v value.Value) (*temporal.Calendar, *Throw) {
	if o := object.Of(v); o != nil {
		if c := calendarOf(o); c != nil {
			return c, nil
		}
	}
	if !isStr(v) {
		return nil, rt.typeError("Calendar must be a string.")
	}
	id, err := temporal.ParseCalendarString(atom.StringOf(v).String())
	if err != nil {
		return nil, rt.tErr(err)
	}
	return rt.tFindCalendar(id)
}

// tCalendarFrom is GetTemporalCalendarIdentifierWithISODefault.
func (rt *Runtime) tCalendarFrom(o *object.Object) (*temporal.Calendar, *Throw) {
	if c := calendarOf(o); c != nil {
		return c, nil
	}
	v, th := rt.tGet(o, "calendar")
	if th != nil || v.IsUndefined() {
		return temporal.ISO, th
	}
	return rt.toCalendar(v)
}

// toZone is ToTemporalTimeZoneIdentifier.
func (rt *Runtime) toZone(v value.Value) (*temporal.Zone, *Throw) {
	if o := object.Of(v); o != nil {
		if z, ok := o.Host().(tZoned); ok {
			return z.z, nil
		}
	}
	if !isStr(v) {
		return nil, rt.typeError("Time zone must be a string.")
	}
	z, err := temporal.ParseZone(atom.StringOf(v).String())
	if err != nil {
		return nil, rt.tErr(err)
	}
	return z, nil
}

// ---- fields

// tFields is PrepareCalendarFields: those in s, besides the calendar's
// own for them. partial: at least one is needed.
func (rt *Runtime) tFields(cal *temporal.Calendar, o *object.Object, s temporal.FieldSet, partial, needZone bool) (*temporal.Fields, *Throw) {
	f := &temporal.Fields{}
	s |= cal.Extra(s)
	for k := temporal.Field(0); k < temporal.NumFields; k++ {
		if !s.Has(k) {
			continue
		}
		v, th := rt.tGet(o, temporal.FieldNames[k])
		if th != nil {
			return nil, th
		}
		if v.IsUndefined() {
			if k == temporal.FTimeZone && needZone {
				return nil, rt.typeError("Required property timeZone is missing or undefined")
			}
			continue
		}
		f.Has |= temporal.Set(k)
		switch k {
		case temporal.FEra:
			s, th := rt.ToString(v)
			if th != nil {
				return nil, th
			}
			f.Era = s.String()
		case temporal.FMonthCode, temporal.FOffset:
			s, th := rt.tPrimString(v)
			if th != nil {
				return nil, th
			}
			var err error
			if k == temporal.FOffset {
				f.Offset, err = temporal.ParseOffset(s)
			} else {
				f.Code, err = temporal.ParseMonthCode(s)
			}
			if err != nil {
				return nil, rt.tErr(err)
			}
		case temporal.FTimeZone:
			if f.Zone, th = rt.toZone(v); th != nil {
				return nil, th
			}
		default:
			n, th := rt.tInteger(v)
			if th != nil {
				return nil, th
			}
			if (k == temporal.FDay || k == temporal.FMonth) && n < 1 {
				return nil, rt.rangeError("%s must be positive", temporal.FieldNames[k])
			}
			f.N[k] = temporal.Clamp(n)
		}
	}
	if partial && f.Has == 0 {
		return nil, rt.typeError("At least one property must be given")
	}
	return f, nil
}

// tPartial checks IsPartialTemporalObject(v).
func (rt *Runtime) tPartial(v value.Value) (*object.Object, *Throw) {
	o := object.Of(v)
	if o == nil {
		return nil, rt.typeError("Argument must be an object")
	}
	_, isTime := o.Host().(tTime)
	if isTime || calendarOf(o) != nil {
		return nil, rt.typeError("Argument must not be a Temporal object")
	}
	for _, k := range []string{"calendar", "timeZone"} {
		x, th := rt.tGet(o, k)
		if th != nil {
			return nil, th
		}
		if !x.IsUndefined() {
			return nil, rt.typeError("Argument must not have a %s property", k)
		}
	}
	return o, nil
}

// tDateTimeFrom is InterpretTemporalDateTimeFields.
func (rt *Runtime) tDateTimeFrom(cal *temporal.Calendar, f *temporal.Fields, reject bool) (dt temporal.DateTime, th *Throw) {
	var err error
	if dt.Date, err = cal.DateFrom(f, reject); err == nil {
		dt.T, err = temporal.RegulateTime(f.Time(), reject)
	}
	if err != nil {
		return dt, rt.tErr(err)
	}
	return dt, nil
}

// tParse is ParseISODateTime of a string, and its calendar.
func (rt *Runtime) tParse(v value.Value, formats ...temporal.Format) (*temporal.Parsed, *temporal.Calendar, *Throw) {
	if !isStr(v) {
		return nil, nil, rt.typeError("Expected a string or an object, not %s", rt.describe(v))
	}
	r, err := temporal.Parse(atom.StringOf(v).String(), formats...)
	if err != nil {
		return nil, nil, rt.tErr(err)
	}
	cal, th := rt.tFindCalendar(r.Calendar)
	return r, cal, th
}

// ---- conversions; opts are the options (from()'s), whose overflow is
// read even when it can't matter

func (rt *Runtime) toDate(v, opts value.Value) (d tDate, th *Throw) {
	if o := object.Of(v); o != nil {
		switch h := o.Host().(type) {
		case tDate:
			d = h
		case tZoned:
			d = tDate{h.local().Date, h.cal}
		case tDateTime:
			d = tDate{h.dt.Date, h.cal}
		}
		if d.cal != nil {
			_, th = rt.tOverflowOf(opts)
			return
		}
		if d.cal, th = rt.tCalendarFrom(o); th != nil {
			return
		}
		f, th := rt.tFields(d.cal, o, temporal.DateFields, false, false)
		if th != nil {
			return d, th
		}
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return d, th
		}
		var err error
		if d.d, err = d.cal.DateFrom(f, reject); err != nil {
			return d, rt.tErr(err)
		}
		return d, nil
	}
	r, cal, th := rt.tParse(v, temporal.FormatDateTime)
	if th != nil {
		return
	}
	if _, th = rt.tOverflowOf(opts); th != nil {
		return
	}
	if !r.Date.WithinLimits() {
		return d, rt.tErr(temporal.ErrLimits)
	}
	return tDate{r.Date, cal}, nil
}

func (rt *Runtime) toDateTime(v, opts value.Value) (d tDateTime, th *Throw) {
	if o := object.Of(v); o != nil {
		switch h := o.Host().(type) {
		case tDate:
			d = tDateTime{temporal.DateTime{Date: h.d}, h.cal}
		case tZoned:
			d = tDateTime{h.local(), h.cal}
		case tDateTime:
			d = h
		}
		if d.cal != nil {
			if _, th = rt.tOverflowOf(opts); th != nil {
				return
			}
			return d, rt.tCheckDateTime(d.dt)
		}
		if d.cal, th = rt.tCalendarFrom(o); th != nil {
			return
		}
		f, th := rt.tFields(d.cal, o, temporal.DateFields|temporal.TimeFields, false, false)
		if th != nil {
			return d, th
		}
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return d, th
		}
		if d.dt, th = rt.tDateTimeFrom(d.cal, f, reject); th != nil {
			return d, th
		}
		return d, rt.tCheckDateTime(d.dt)
	}
	r, cal, th := rt.tParse(v, temporal.FormatDateTime)
	if th != nil {
		return
	}
	if _, th = rt.tOverflowOf(opts); th != nil {
		return
	}
	d = tDateTime{temporal.DateTime{Date: r.Date, T: r.T}, cal}
	return d, rt.tCheckDateTime(d.dt)
}

func (rt *Runtime) tCheckDateTime(dt temporal.DateTime) *Throw {
	if !dt.WithinLimits() {
		return rt.tErr(temporal.ErrLimits)
	}
	return nil
}

func (rt *Runtime) toTime(v, opts value.Value) (t tTime, th *Throw) {
	if o := object.Of(v); o != nil {
		is := true
		switch h := o.Host().(type) {
		case tTime:
			t = h
		case tDateTime:
			t.t = h.dt.T
		case tZoned:
			t.t = h.local().T
		default:
			is = false
		}
		if is {
			_, th = rt.tOverflowOf(opts)
			return
		}
		f, th := rt.tFields(temporal.ISO, o, temporal.TimeFields, true, false)
		if th != nil {
			return t, th
		}
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return t, th
		}
		var err error
		if t.t, err = temporal.RegulateTime(f.Time(), reject); err != nil {
			return t, rt.tErr(err)
		}
		return t, nil
	}
	r, _, th := rt.tParseTime(v)
	if th != nil {
		return
	}
	_, th = rt.tOverflowOf(opts)
	return tTime{r.T}, th
}

// tParseTime is a time's string, whose calendar doesn't matter.
func (rt *Runtime) tParseTime(v value.Value) (*temporal.Parsed, *temporal.Calendar, *Throw) {
	if !isStr(v) {
		return nil, nil, rt.typeError("Expected a string or an object, not %s", rt.describe(v))
	}
	r, err := temporal.Parse(atom.StringOf(v).String(), temporal.FormatTime)
	if err != nil {
		return nil, nil, rt.tErr(err)
	}
	return r, nil, nil
}

func (rt *Runtime) toYearMonth(v, opts value.Value) (y tYearMonth, th *Throw) {
	var err error
	if o := object.Of(v); o != nil {
		if h, ok := o.Host().(tYearMonth); ok {
			_, th = rt.tOverflowOf(opts)
			return h, th
		}
		if y.cal, th = rt.tCalendarFrom(o); th != nil {
			return
		}
		f, th := rt.tFields(y.cal, o, temporal.Set(temporal.FYear, temporal.FMonth, temporal.FMonthCode), false, false)
		if th != nil {
			return y, th
		}
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return y, th
		}
		if y.d, err = y.cal.YearMonthFrom(f, reject); err != nil {
			return y, rt.tErr(err)
		}
		return y, nil
	}
	r, cal, th := rt.tParse(v, temporal.FormatYearMonth)
	if th != nil {
		return
	}
	if _, th = rt.tOverflowOf(opts); th != nil {
		return
	}
	if !r.Date.MonthWithinLimits() {
		return y, rt.tErr(temporal.ErrLimits)
	}
	y.cal = cal
	if y.d, err = cal.YearMonthFrom(cal.Fields(r.Date, temporal.Set(temporal.FYear)), false); err != nil {
		return y, rt.tErr(err)
	}
	return
}

func (rt *Runtime) toMonthDay(v, opts value.Value) (m tMonthDay, th *Throw) {
	var err error
	if o := object.Of(v); o != nil {
		if h, ok := o.Host().(tMonthDay); ok {
			_, th = rt.tOverflowOf(opts)
			return h, th
		}
		if m.cal, th = rt.tCalendarFrom(o); th != nil {
			return
		}
		f, th := rt.tFields(m.cal, o, temporal.DateFields, false, false)
		if th != nil {
			return m, th
		}
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return m, th
		}
		if m.d, err = m.cal.MonthDayFrom(f, reject); err != nil {
			return m, rt.tErr(err)
		}
		return m, nil
	}
	r, cal, th := rt.tParse(v, temporal.FormatMonthDay)
	if th != nil {
		return
	}
	if _, th = rt.tOverflowOf(opts); th != nil {
		return
	}
	if cal == temporal.ISO {
		return tMonthDay{temporal.Date{Y: 1972, M: r.M, D: r.D}, cal}, nil
	}
	if !r.Date.WithinLimits() {
		return m, rt.tErr(temporal.ErrLimits)
	}
	m.cal = cal
	if m.d, err = cal.MonthDayFrom(cal.Fields(r.Date, temporal.Set(temporal.FDay)), false); err != nil {
		return m, rt.tErr(err)
	}
	return
}

func (rt *Runtime) toInstant(v value.Value) (n tInstant, th *Throw) {
	if o := object.Of(v); o != nil {
		switch h := o.Host().(type) {
		case tInstant:
			return h, nil
		case tZoned:
			return tInstant{h.ns}, nil
		}
	}
	s, th := rt.tPrimString(v)
	if th != nil {
		return
	}
	r, err := temporal.Parse(s, temporal.FormatInstant)
	if err != nil {
		return n, rt.tErr(err)
	}
	if n.ns, err = temporal.UTC().Interpret(r.Date, r.T, false, temporal.Offset{Kind: temporal.OffsetExact, Ns: r.Offset}, 0, 0); err != nil {
		return n, rt.tErr(err)
	}
	return
}

func (rt *Runtime) toZoned(v, opts value.Value) (z tZoned, th *Throw) {
	var dt temporal.DateTime
	var off temporal.Offset
	var f *temporal.Fields // (an object's: they wait for the options)
	start, done := false, false
	if o := object.Of(v); o != nil {
		if z, done = o.Host().(tZoned); !done {
			if z.cal, th = rt.tCalendarFrom(o); th != nil {
				return
			}
			f, th = rt.tFields(z.cal, o, temporal.DateFields|temporal.TimeFields|temporal.Set(temporal.FOffset, temporal.FTimeZone), false, true)
			if th != nil {
				return
			}
			z.z = f.Zone
			if f.Has.Has(temporal.FOffset) {
				off = temporal.Offset{Kind: temporal.OffsetGiven, Ns: f.Offset}
			}
		}
	} else {
		var r *temporal.Parsed
		if r, z.cal, th = rt.tParse(v, temporal.FormatZoned); th != nil {
			return
		}
		if z.z, th = rt.toZone(atom.New(r.Zone).Value()); th != nil {
			return
		}
		dt, off, start = temporal.DateTime{Date: r.Date, T: r.T}, r.TimeOffset(), !r.HasTime
	}
	o, th := rt.tOptions(opts)
	if th != nil {
		return
	}
	dis, th := rt.tDisambiguation(o)
	if th != nil {
		return
	}
	oo, th := rt.tOffsetOption(o, temporal.OffsetReject)
	if th != nil {
		return
	}
	reject, th := rt.tOverflow(o)
	if th != nil || done {
		return
	}
	if f != nil {
		if dt, th = rt.tDateTimeFrom(z.cal, f, reject); th != nil {
			return
		}
	}
	var err error
	if z.ns, err = z.z.Interpret(dt.Date, dt.T, start, off, dis, oo); err != nil {
		return z, rt.tErr(err)
	}
	return
}

// tRelativeTo is GetTemporalRelativeToOption: one of the two, or
// neither.
func (rt *Runtime) tRelativeTo(o *object.Object) (plain *tDate, zoned *tZoned, th *Throw) {
	v, th := rt.tGet(o, "relativeTo")
	if th != nil || v.IsUndefined() {
		return
	}
	var cal *temporal.Calendar
	var z *temporal.Zone
	var dt temporal.DateTime
	var off temporal.Offset
	start := false
	if o := object.Of(v); o != nil {
		switch h := o.Host().(type) {
		case tZoned:
			return nil, &h, nil
		case tDate:
			return &h, nil, nil
		case tDateTime:
			return &tDate{h.dt.Date, h.cal}, nil, nil
		}
		if cal, th = rt.tCalendarFrom(o); th != nil {
			return
		}
		f, th := rt.tFields(cal, o, temporal.DateFields|temporal.TimeFields|temporal.Set(temporal.FOffset, temporal.FTimeZone), false, false)
		if th != nil {
			return nil, nil, th
		}
		if dt, th = rt.tDateTimeFrom(cal, f, false); th != nil {
			return nil, nil, th
		}
		z = f.Zone
		if f.Has.Has(temporal.FOffset) {
			off = temporal.Offset{Kind: temporal.OffsetGiven, Ns: f.Offset}
		}
	} else {
		var r *temporal.Parsed
		if r, cal, th = rt.tParse(v, temporal.FormatZoned, temporal.FormatDateTime); th != nil {
			return
		}
		if r.Zone != "" {
			if z, th = rt.toZone(atom.New(r.Zone).Value()); th != nil {
				return
			}
			off, start = r.TimeOffset(), !r.HasTime
		}
		dt = temporal.DateTime{Date: r.Date, T: r.T}
	}
	if z == nil {
		if !dt.Date.WithinLimits() {
			return nil, nil, rt.tErr(temporal.ErrLimits)
		}
		return &tDate{dt.Date, cal}, nil, nil
	}
	ns, err := z.Interpret(dt.Date, dt.T, start, off, temporal.Compatible, temporal.OffsetReject)
	if err != nil {
		return nil, nil, rt.tErr(err)
	}
	return nil, &tZoned{ns, z, cal}, nil
}

// ---- durations

var durationFields = [10]string{"years", "months", "weeks", "days", "hours", "minutes", "seconds", "milliseconds", "microseconds", "nanoseconds"}

// durationOrder is their alphabetical order, which they're read in.
var durationOrder = [10]int{3, 4, 8, 7, 5, 1, 9, 6, 2, 0}

// tPartialDuration sets those of d that v has.
func (rt *Runtime) tPartialDuration(v value.Value, d *temporal.Duration) *Throw {
	o := object.Of(v)
	if o == nil {
		return rt.typeError("Expected a duration, not %s", rt.describe(v))
	}
	any := false
	for _, i := range durationOrder {
		x, th := rt.tGet(o, durationFields[i])
		if th != nil {
			return th
		}
		if x.IsUndefined() {
			continue
		}
		any = true
		if d[i], th = rt.tIntegral(x); th != nil {
			return th
		}
	}
	if !any {
		return rt.typeError("At least one duration property must be given")
	}
	if !d.Valid() {
		return rt.tErr(temporal.ErrDuration)
	}
	return nil
}

func (rt *Runtime) toDuration(v value.Value) (d temporal.Duration, th *Throw) {
	if o := object.Of(v); o != nil {
		if h, ok := o.Host().(temporal.Duration); ok {
			return h, nil
		}
		return d, rt.tPartialDuration(v, &d)
	}
	if !isStr(v) {
		return d, rt.typeError("Expected a duration, not %s", rt.describe(v))
	}
	d, err := temporal.ParseDuration(atom.StringOf(v).String())
	if err != nil {
		return d, rt.tErr(err)
	}
	return d, nil
}
