package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/temporal"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// TemporalInfo is what Intl needs of one of Temporal's objects.
type TemporalInfo struct {
	Kind     string  // its type's name
	Ms       float64 // its time, in milliseconds: from 1970 as if UTC, if it's a plain one
	Calendar string  // "" for none
	Zone     string  // a ZonedDateTime's
	Duration []float64
}

// TemporalInfoOf is v's, if it's one of Temporal's objects.
func TemporalInfoOf(v value.Value) (r TemporalInfo, ok bool) {
	o := object.Of(v)
	if o == nil {
		return r, false
	}
	at := func(n temporal.Int) float64 {
		ms, _ := n.FloorDiv(temporal.I(1e6))
		return float64(ms.Int64())
	}
	noon := func(d temporal.Date) float64 { return float64(d.EpochDays())*864e5 + 432e5 }
	if c := calendarOf(o); c != nil {
		r.Calendar = c.ID
	}
	switch h := o.Host().(type) {
	case tDate:
		r.Kind, r.Ms = "PlainDate", noon(h.d)
	case tYearMonth:
		r.Kind, r.Ms = "PlainYearMonth", noon(h.d)
	case tMonthDay:
		r.Kind, r.Ms = "PlainMonthDay", noon(h.d)
	case tTime:
		r.Kind, r.Ms = "PlainTime", at(temporal.I(int64(h.t)))
	case tDateTime:
		r.Kind, r.Ms = "PlainDateTime", at(h.dt.EpochNs())
	case tInstant:
		r.Kind, r.Ms = "Instant", at(h.ns)
	case tZoned:
		r.Kind, r.Ms, r.Zone = "ZonedDateTime", at(h.ns), h.z.ID
	case temporal.Duration:
		r.Kind, r.Duration = "Duration", h[:]
	default:
		return r, false
	}
	return r, true
}

// CalendarDate is the date, day (from 1970), in calendar cal: ok false if
// there's no such calendar.
func CalendarDate(cal string, day int) (r temporal.CalDate, ok bool) {
	c, err := temporal.FindCalendar(cal)
	if err != nil {
		return r, false
	}
	return c.Of(temporal.FromEpochDays(day)), true
}

// SetTemporalLocale makes fn the current realm's toLocaleString of
// Temporal's objects: it gets the object, the locales and the options.
func (rt *Runtime) SetTemporalLocale(fn value.Value) { rt.temporalLocale = fn }

// localeArgs is what a list's toLocaleString gives its elements': the
// locales and the options, if there's Intl.
func (rt *Runtime) localeArgs(args []value.Value) []value.Value {
	if rt.temporalLocale.IsUndefined() {
		return nil
	}
	return []value.Value{arg(args, 0), arg(args, 1)}
}
