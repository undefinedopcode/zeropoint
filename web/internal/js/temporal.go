package js

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/temporal"
)

// TemporalInfo is what Intl needs of one of Temporal's objects.
type TemporalInfo = interp.TemporalInfo

// TemporalInfoOf is v's, if it's one of Temporal's objects.
func TemporalInfoOf(v Value) (TemporalInfo, bool) { return interp.TemporalInfoOf(v.raw()) }

// CalendarDate is the date, day (from 1970-01-01), in one of Temporal's
// calendars; ok is false if there's no such calendar.
func CalendarDate(cal string, day int) (temporal.CalDate, bool) { return interp.CalendarDate(cal, day) }

// SetTemporalLocale makes fn toLocaleString of Temporal's objects: it
// gets the object, the locales and the options.
func (r *Runtime) SetTemporalLocale(fn Value) {
	r.rt.WithRealm(r.realm, func() { r.rt.SetTemporalLocale(fn.raw()) })
}
