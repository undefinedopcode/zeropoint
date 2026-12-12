package interp

import (
	"math"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/date"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// dateData is a Date object's [[DateValue]] (its host value).
type dateData struct{ t float64 }

func now() float64 { return float64(time.Now().UnixMilli()) }

// thisTimeValue is the time value of this, a Date.
func (rt *Runtime) thisDate(this value.Value, method string) (*dateData, *Throw) {
	if o := object.Of(this); o != nil {
		if d, ok := o.Host().(*dateData); ok {
			return d, nil
		}
	}
	return nil, rt.typeError("Date.prototype.%s called on incompatible receiver %s", method, rt.describe(this))
}

// numberArgs converts args (up to n of them) to numbers, in order.
func (rt *Runtime) numberArgs(args []value.Value, n int) ([]float64, *Throw) {
	out := make([]float64, min(len(args), n))
	for i := range out {
		f, th := rt.toFloat(args[i])
		if th != nil {
			return nil, th
		}
		out[i] = f
	}
	return out, nil
}

// dateFromFields is the time value (local, unclipped) of the
// constructor's or Date.UTC's year, month, ... arguments.
func dateFromFields(f []float64) float64 {
	get := func(i int, def float64) float64 {
		if i < len(f) {
			return f[i]
		}
		return def
	}
	y := get(0, math.NaN())
	if !math.IsNaN(y) {
		if yi := math.Trunc(y); yi >= 0 && yi <= 99 {
			y = 1900 + yi
		}
	}
	return date.MakeDate(date.MakeDay(y, get(1, 0), get(2, 1)), date.MakeTime(get(3, 0), get(4, 0), get(5, 0), get(6, 0)))
}

func (rt *Runtime) setupDate() {
	proto := rt.NewObject()
	rt.DateProto = proto
	ctor := rt.ctorGlobal("Date", 7, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return atom.New(date.ToDateString(now())).Value(), nil
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		var tv float64
		switch len(args) {
		case 0:
			tv = now()
		case 1:
			v := args[0]
			if o := object.Of(v); o != nil {
				if d, ok := o.Host().(*dateData); ok {
					tv = d.t
					break
				}
			}
			p, th := rt.ToPrimitive(v, "")
			if th != nil {
				return value.Undefined, th
			}
			if p.HeapKind() == value.KindString {
				tv = date.Parse(atom.StringOf(p).String())
			} else {
				f, th := rt.toFloat(p)
				if th != nil {
					return value.Undefined, th
				}
				tv = date.TimeClip(f)
			}
		default:
			f, th := rt.numberArgs(args, 7)
			if th != nil {
				return value.Undefined, th
			}
			tv = date.TimeClip(date.UTC(dateFromFields(f)))
		}
		p, th := rt.protoFromConstructor(nt, rt.DateProto)
		if th != nil {
			return value.Undefined, th
		}
		o := object.New(rt.Realm, p)
		o.SetHost(&dateData{t: tv})
		return o.Value(), nil
	}, proto)
	c := &ctor.Object
	rt.method(c, "now", 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Number(now()), nil
	})
	rt.method(c, "parse", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return value.Number(date.Parse(s.String())), nil
	})
	rt.method(c, "UTC", 7, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		f, th := rt.numberArgs(args, 7)
		if th != nil {
			return value.Undefined, th
		}
		if len(f) == 0 {
			return value.Number(math.NaN()), nil
		}
		return value.Number(date.TimeClip(dateFromFields(f))), nil
	})

	// getters: of local or UTC time
	get := func(name string, utc bool, fn func(t float64) float64) {
		rt.method(proto, name, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
			d, th := rt.thisDate(this, name)
			if th != nil {
				return value.Undefined, th
			}
			if math.IsNaN(d.t) {
				return value.Number(math.NaN()), nil
			}
			t := d.t
			if !utc {
				t = date.LocalTime(t)
			}
			return value.Number(fn(t)), nil
		})
	}
	for _, utc := range []bool{false, true} {
		pre := "get"
		if utc {
			pre = "getUTC"
		}
		get(pre+"FullYear", utc, func(t float64) float64 { return float64(date.YearFromTime(t)) })
		get(pre+"Month", utc, func(t float64) float64 { _, m, _ := date.YearMonthDate(t); return float64(m) })
		get(pre+"Date", utc, func(t float64) float64 { _, _, d := date.YearMonthDate(t); return float64(d) })
		get(pre+"Day", utc, func(t float64) float64 { return float64(date.WeekDay(t)) })
		get(pre+"Hours", utc, func(t float64) float64 { h, _, _, _ := date.HourMinSecMs(t); return float64(h) })
		get(pre+"Minutes", utc, func(t float64) float64 { _, m, _, _ := date.HourMinSecMs(t); return float64(m) })
		get(pre+"Seconds", utc, func(t float64) float64 { _, _, s, _ := date.HourMinSecMs(t); return float64(s) })
		get(pre+"Milliseconds", utc, func(t float64) float64 { _, _, _, ms := date.HourMinSecMs(t); return float64(ms) })
	}
	get("getYear", false, func(t float64) float64 { return float64(date.YearFromTime(t)) - 1900 })
	get("getTime", true, func(t float64) float64 { return t })
	get("valueOf", true, func(t float64) float64 { return t })
	get("getTimezoneOffset", true, func(t float64) float64 { return date.Offset(t) })

	// setters: each takes the fields it sets, in order, and fills the
	// rest from the current time (+0 for setFullYear on an invalid date)
	type fields struct{ y, mo, d, h, mi, s, ms float64 }
	split := func(t float64) fields {
		y, mo, d := date.YearMonthDate(t)
		h, mi, s, ms := date.HourMinSecMs(t)
		return fields{float64(y), float64(mo), float64(d), float64(h), float64(mi), float64(s), float64(ms)}
	}
	set := func(name string, utc bool, length int, nanAsZero bool, apply func(f *fields, a []float64)) {
		rt.method(proto, name, length, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			d, th := rt.thisDate(this, name)
			if th != nil {
				return value.Undefined, th
			}
			t := d.t
			a, th := rt.numberArgs(args, length)
			if th != nil {
				return value.Undefined, th
			}
			if len(a) == 0 {
				a = []float64{math.NaN()}
			}
			if math.IsNaN(t) {
				if !nanAsZero {
					return value.Number(math.NaN()), nil
				}
				t = 0
			} else if !utc {
				t = date.LocalTime(t)
			}
			f := split(t)
			apply(&f, a)
			nt := date.MakeDate(date.MakeDay(f.y, f.mo, f.d), date.MakeTime(f.h, f.mi, f.s, f.ms))
			if !utc {
				nt = date.UTC(nt)
			}
			d.t = date.TimeClip(nt)
			return value.Number(d.t), nil
		})
	}
	opt := func(a []float64, i int, dst *float64) {
		if i < len(a) {
			*dst = a[i]
		}
	}
	for _, utc := range []bool{false, true} {
		pre := "set"
		if utc {
			pre = "setUTC"
		}
		set(pre+"FullYear", utc, 3, true, func(f *fields, a []float64) { f.y = a[0]; opt(a, 1, &f.mo); opt(a, 2, &f.d) })
		set(pre+"Month", utc, 2, false, func(f *fields, a []float64) { f.mo = a[0]; opt(a, 1, &f.d) })
		set(pre+"Date", utc, 1, false, func(f *fields, a []float64) { f.d = a[0] })
		set(pre+"Hours", utc, 4, false, func(f *fields, a []float64) { f.h = a[0]; opt(a, 1, &f.mi); opt(a, 2, &f.s); opt(a, 3, &f.ms) })
		set(pre+"Minutes", utc, 3, false, func(f *fields, a []float64) { f.mi = a[0]; opt(a, 1, &f.s); opt(a, 2, &f.ms) })
		set(pre+"Seconds", utc, 2, false, func(f *fields, a []float64) { f.s = a[0]; opt(a, 1, &f.ms) })
		set(pre+"Milliseconds", utc, 1, false, func(f *fields, a []float64) { f.ms = a[0] })
	}
	rt.method(proto, "setTime", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		d, th := rt.thisDate(this, "setTime")
		if th != nil {
			return value.Undefined, th
		}
		f, th := rt.toFloat(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		d.t = date.TimeClip(f)
		return value.Number(d.t), nil
	})
	rt.method(proto, "setYear", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		d, th := rt.thisDate(this, "setYear")
		if th != nil {
			return value.Undefined, th
		}
		y, th := rt.toFloat(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if math.IsNaN(y) {
			d.t = math.NaN()
			return value.Number(d.t), nil
		}
		if yi := math.Trunc(y); yi >= 0 && yi <= 99 {
			y = 1900 + yi
		}
		t := 0.0
		if !math.IsNaN(d.t) {
			t = date.LocalTime(d.t)
		}
		_, mo, dd := date.YearMonthDate(t)
		nt := date.MakeDate(date.MakeDay(y, float64(mo), float64(dd)), date.TimeWithinDay(t))
		d.t = date.TimeClip(date.UTC(nt))
		return value.Number(d.t), nil
	})

	// strings
	str := func(name string, fn func(t float64) string) {
		rt.method(proto, name, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
			d, th := rt.thisDate(this, name)
			if th != nil {
				return value.Undefined, th
			}
			if math.IsNaN(d.t) {
				return atom.New("Invalid Date").Value(), nil
			}
			return atom.New(fn(d.t)).Value(), nil
		})
	}
	str("toString", date.ToDateString)
	str("toDateString", func(t float64) string { return date.DateString(date.LocalTime(t)) })
	str("toTimeString", func(t float64) string { return date.TimeString(date.LocalTime(t)) + date.TimeZoneString(t) })
	str("toUTCString", date.UTCString)
	str("toLocaleString", func(t float64) string {
		l := date.LocalTime(t)
		return date.LocaleDateString(l) + ", " + date.LocaleTimeString(l)
	})
	str("toLocaleDateString", func(t float64) string { return date.LocaleDateString(date.LocalTime(t)) })
	str("toLocaleTimeString", func(t float64) string { return date.LocaleTimeString(date.LocalTime(t)) })
	utcString, _ := proto.GetOwnProperty(rt.key("toUTCString"))
	proto.DefineOwnProperty(rt.key("toGMTString"), object.Property{Value: utcString.Value, Flags: object.Writable | object.Configurable})
	rt.method(proto, "toISOString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		d, th := rt.thisDate(this, "toISOString")
		if th != nil {
			return value.Undefined, th
		}
		if math.IsNaN(d.t) {
			return value.Undefined, rt.rangeError("Invalid time value")
		}
		return atom.New(date.ISOString(d.t)).Value(), nil
	})
	rt.method(proto, "toJSON", 1, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(this)
		if th != nil {
			return value.Undefined, th
		}
		tv, th := rt.ToPrimitive(o.Value(), "number")
		if th != nil {
			return value.Undefined, th
		}
		if tv.IsNumber() {
			if f := tv.Float64(); math.IsNaN(f) || math.IsInf(f, 0) {
				return value.Null, nil
			}
		}
		return rt.invoke(o.Value(), "toISOString")
	})
	f := rt.NewNative("[Symbol.toPrimitive]", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if !isObject(this) {
			return value.Undefined, rt.typeError("Date.prototype[Symbol.toPrimitive] called on non-object")
		}
		hint := "default"
		if h := arg(args, 0); h.HeapKind() == value.KindString {
			hint = atom.StringOf(h).String()
		} else {
			hint = ""
		}
		switch hint {
		case "string", "default":
			return rt.ordinaryToPrimitive(this, "string")
		case "number":
			return rt.ordinaryToPrimitive(this, "number")
		}
		return value.Undefined, rt.typeError("Invalid hint: %s", rt.describe(arg(args, 0)))
	})
	proto.DefineOwnProperty(rt.sym.toPrimitive.Atom(), object.Property{Value: f.Value(), Flags: object.Configurable})
}
