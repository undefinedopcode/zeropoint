package interp

import (
	"math/big"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/temporal"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// temporalProtos are the prototypes of Temporal's types.
type temporalProtos struct {
	Date, Time, DateTime, Zoned, Duration, Instant, YearMonth, MonthDay *object.Object

	fill func() // makes them (nil: they're made)
}

func (rt *Runtime) newT(proto *object.Object, h any) value.Value {
	o := object.New(rt.Realm, proto)
	o.SetHost(h)
	return o.Value()
}

func (rt *Runtime) newDuration(d temporal.Duration, err error) (value.Value, *Throw) {
	if err != nil {
		return value.Undefined, rt.tErr(err)
	}
	return rt.newT(rt.Temporal.Duration, d), nil
}

func (rt *Runtime) newZoned(ns temporal.Int, err error, z tZoned) (value.Value, *Throw) {
	if err != nil {
		return value.Undefined, rt.tErr(err)
	}
	z.ns = ns
	return rt.newT(rt.Temporal.Zoned, z), nil
}

func num(n int) value.Value { return value.Number(float64(n)) }

func strValue(b []byte) (value.Value, *Throw) { return atom.New(string(b)).Value(), nil }

// tKind is one of Temporal's types: T is its objects' host value.
type tKind[T any] struct {
	rt    *Runtime
	name  string
	ctor  *Function
	proto *object.Object
}

// newKind makes Temporal's type name, with the constructor make.
func newKind[T any](rt *Runtime, ns *object.Object, name string, length int, make func(rt *Runtime, args []value.Value) (T, *Throw)) *tKind[T] {
	k := &tKind[T]{rt: rt, name: name, proto: rt.NewObject()}
	k.ctor = rt.NewNativeCtor(name, length, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor Temporal.%s requires 'new'", name)
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		h, th := make(rt, args)
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.protoFromConstructor(nt, k.proto)
		if th != nil {
			return value.Undefined, th
		}
		return rt.newT(p, h), nil
	}, k.proto)
	rt.hidden(ns, name, k.ctor.Value())
	return k
}

func (k *tKind[T]) this(rt *Runtime, this value.Value, name string) (h T, th *Throw) {
	if o := object.Of(this); o != nil {
		if h, ok := o.Host().(T); ok {
			return h, nil
		}
	}
	return h, rt.typeError("Method Temporal.%s.prototype.%s called on incompatible receiver %s", k.name, name, rt.describe(this))
}

func (k *tKind[T]) method(name string, length int, fn func(rt *Runtime, h T, args []value.Value) (value.Value, *Throw)) {
	k.rt.method(k.proto, name, length, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		h, th := k.this(rt, this, name)
		if th != nil {
			return value.Undefined, th
		}
		return fn(rt, h, args)
	})
}

func (k *tKind[T]) get(name string, fn func(h T) value.Value) {
	k.rt.getter(k.proto, k.rt.key(name), name, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		h, th := k.this(rt, this, name)
		if th != nil {
			return value.Undefined, th
		}
		return fn(h), nil
	})
}

func (k *tKind[T]) from(length int, fn func(rt *Runtime, v, opts value.Value) (T, *Throw)) {
	k.rt.method(&k.ctor.Object, "from", length, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		h, th := fn(rt, arg(args, 0), arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		return rt.newT(k.proto, h), nil
	})
}

func (k *tKind[T]) compare(conv func(rt *Runtime, v value.Value) (T, *Throw), cmp func(a, b T) int) {
	k.rt.method(&k.ctor.Object, "compare", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		a, th := conv(rt, arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		b, th := conv(rt, arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		return num(cmp(a, b)), nil
	})
}

func (k *tKind[T]) equals(conv func(rt *Runtime, v value.Value) (T, *Throw), eq func(a, b T) bool) {
	k.method("equals", 1, func(rt *Runtime, h T, args []value.Value) (value.Value, *Throw) {
		b, th := conv(rt, arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return value.Bool(eq(h, b)), nil
	})
}

// plain is toJSON or toLocaleString (without Intl): the plain string.
func (k *tKind[T]) plain(name string, fn func(h T) []byte) {
	k.method(name, 0, func(rt *Runtime, h T, _ []value.Value) (value.Value, *Throw) { return strValue(fn(h)) })
}

// locale defines toLocaleString: Intl's, if there's Intl.
func (k *tKind[T]) locale(fn func(h T) []byte) {
	k.method("toLocaleString", 0, func(rt *Runtime, h T, args []value.Value) (value.Value, *Throw) {
		if !rt.temporalLocale.IsUndefined() {
			return rt.Call(rt.temporalLocale, value.Undefined, []value.Value{rt.newT(k.proto, h), arg(args, 0), arg(args, 1)})
		}
		return strValue(fn(h))
	})
}

func (k *tKind[T]) valueOf(instead string) {
	k.rt.method(k.proto, "valueOf", 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Do not use Temporal.%s.prototype.valueOf; use Temporal.%s.%s for comparison.", k.name, k.name, instead)
	})
}

func (k *tKind[T]) tag() { k.rt.tag(k.proto, "Temporal."+k.name) }

// addSubtract defines add and subtract.
func (k *tKind[T]) addSubtract(fn func(rt *Runtime, h T, d temporal.Duration, opts value.Value) (value.Value, *Throw)) {
	for _, name := range []string{"add", "subtract"} {
		k.method(name, 1, func(rt *Runtime, h T, args []value.Value) (value.Value, *Throw) {
			d, th := rt.toDuration(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			if name == "subtract" {
				d = d.Negated()
			}
			return fn(rt, h, d, arg(args, 1))
		})
	}
}

// difference defines until and since: units from hi to lo, and the
// defaults. fn returns the duration and the largest unit its time goes
// up to.
func (k *tKind[T]) difference(conv func(rt *Runtime, v value.Value) (T, *Throw), calOf func(h T) *temporal.Calendar, hi, lo, defSmallest, defLargest temporal.Unit,
	fn func(rt *Runtime, a, b T, r temporal.Rounding) (temporal.InternalDuration, temporal.Unit, error)) {
	for _, name := range []string{"until", "since"} {
		k.method(name, 1, func(rt *Runtime, h T, args []value.Value) (value.Value, *Throw) {
			b, th := conv(rt, arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			if calOf != nil && calOf(h) != calOf(b) {
				return value.Undefined, rt.rangeError("Mismatched calendars.")
			}
			r, th := rt.tDifference(arg(args, 1), name == "since", hi, lo, defSmallest, defLargest)
			if th != nil {
				return value.Undefined, th
			}
			d, largest, err := fn(rt, h, b, r)
			if err != nil {
				return value.Undefined, rt.tErr(err)
			}
			out, err := d.Duration(largest)
			if name == "since" {
				out = out.Negated()
			}
			return rt.newDuration(out, err)
		})
	}
}

// calendarFields defines the calendar's getters named, of an ISO date.
func calendarFields[T any](k *tKind[T], of func(h T) (temporal.Date, *temporal.Calendar), names ...string) {
	for _, name := range names {
		var fn func(c *temporal.CalDate) value.Value
		opt := func(ok bool, v value.Value) value.Value {
			if ok {
				return v
			}
			return value.Undefined
		}
		switch name {
		case "calendarId":
			k.get(name, func(h T) value.Value { _, c := of(h); return atom.New(c.ID).Value() })
			continue
		case "dayOfWeek":
			k.get(name, func(h T) value.Value { d, _ := of(h); return num(d.DayOfWeek()) })
			continue
		case "weekOfYear", "yearOfWeek":
			k.get(name, func(h T) value.Value {
				d, c := of(h)
				w, y := d.WeekOfYear()
				if name == "yearOfWeek" {
					w = y
				}
				return opt(c == temporal.ISO, num(w))
			})
			continue
		case "daysInWeek":
			fn = func(c *temporal.CalDate) value.Value { return num(7) }
		case "era":
			fn = func(c *temporal.CalDate) value.Value { return opt(c.Era != "", atom.New(c.Era).Value()) }
		case "eraYear":
			fn = func(c *temporal.CalDate) value.Value { return opt(c.Era != "", num(c.EraYear)) }
		case "year":
			fn = func(c *temporal.CalDate) value.Value { return num(c.Year) }
		case "month":
			fn = func(c *temporal.CalDate) value.Value { return num(c.Month) }
		case "monthCode":
			fn = func(c *temporal.CalDate) value.Value { return atom.New(c.Code.String()).Value() }
		case "day":
			fn = func(c *temporal.CalDate) value.Value { return num(c.Day) }
		case "dayOfYear":
			fn = func(c *temporal.CalDate) value.Value { return num(c.DayOfYear) }
		case "daysInMonth":
			fn = func(c *temporal.CalDate) value.Value { return num(c.DaysInMonth) }
		case "daysInYear":
			fn = func(c *temporal.CalDate) value.Value { return num(c.DaysInYear) }
		case "monthsInYear":
			fn = func(c *temporal.CalDate) value.Value { return num(c.MonthsInYear) }
		case "inLeapYear":
			fn = func(c *temporal.CalDate) value.Value { return value.Bool(c.InLeapYear) }
		}
		k.get(name, func(h T) value.Value {
			d, c := of(h)
			r := c.Of(d)
			return fn(&r)
		})
	}
}

// timeFields defines the getters of a time.
func timeFields[T any](k *tKind[T], of func(h T) temporal.Time) {
	for i, name := range [6]string{"hour", "minute", "second", "millisecond", "microsecond", "nanosecond"} {
		k.get(name, func(h T) value.Value { return num(of(h).Fields()[i]) })
	}
}

// tRounding is what round() reads: units from hi down (day at most once),
// max the largest increment of each or, if nil, its usual one.
func (rt *Runtime) tRounding(v value.Value, day bool, max func(u temporal.Unit) int64) (r temporal.Rounding, th *Throw) {
	o, th := rt.tOptionsOr(v, "smallestUnit")
	if th != nil {
		return
	}
	if r.Inc, th = rt.tIncrement(o); th != nil {
		return
	}
	if r.Mode, th = rt.tMode(o, temporal.HalfExpand); th != nil {
		return
	}
	if r.Smallest, th = rt.tUnit(o, "smallestUnit"); th != nil {
		return
	}
	hi := temporal.Hour
	if day {
		hi = temporal.Day
	}
	if r.Smallest == temporal.Unset {
		return r, rt.rangeError("Property smallestUnit is required.")
	}
	if th = rt.tCheckUnit(r.Smallest, hi, temporal.Nanosecond, "smallestUnit"); th != nil {
		return
	}
	switch {
	case max != nil:
		th = rt.tCheckIncrement(r.Inc, max(r.Smallest), true)
	case r.Smallest == temporal.Day:
		th = rt.tCheckIncrement(r.Inc, 1, true)
	default:
		th = rt.tCheckIncrement(r.Inc, r.Smallest.MaxIncrement(), false)
	}
	return
}

// setupTemporal makes the Temporal object, which fills in when a script
// first looks at it: few pages do.
func (rt *Runtime) setupTemporal() {
	ns := rt.NewObject()
	id := int(rt.realmID)
	rt.Temporal.fill = func() {
		rt.Temporal.fill = nil
		rt.fillTemporal(ns)
	}
	ns.SetLazy(func() { rt.WithRealm(id, func() { rt.temporal() }) })
	rt.hidden(rt.Global, "Temporal", ns.Value())
	rt.method(rt.DateProto, "toTemporalInstant", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		d, th := rt.thisDate(this, "toTemporalInstant")
		if th != nil {
			return value.Undefined, th
		}
		b, th := rt.numberToBigInt(d.t)
		if th != nil {
			return value.Undefined, th
		}
		return rt.newT(rt.temporal().Instant, tInstant{temporal.FromBig(b).Mul(1e6)}), nil
	})
}

// temporal is the realm's Temporal prototypes, made if they weren't.
func (rt *Runtime) temporal() *temporalProtos {
	if f := rt.Temporal.fill; f != nil {
		f()
	}
	return &rt.Temporal
}

func (rt *Runtime) fillTemporal(ns *object.Object) {
	ns.SetClass(nil) // (not lazy any more)
	rt.temporalNow(ns)
	rt.temporalDate(ns)
	rt.temporalTime(ns)
	rt.temporalDateTime(ns)
	rt.temporalZoned(ns)
	rt.temporalDuration(ns)
	rt.temporalInstant(ns)
	rt.temporalYearMonth(ns)
	rt.temporalMonthDay(ns)
	rt.tag(ns, "Temporal")
}

func nowNs() temporal.Int { return temporal.I(int64(now())).Mul(1e6) }

func (rt *Runtime) temporalNow(ns *object.Object) {
	n := rt.NewObject()
	rt.hidden(ns, "Now", n.Value())
	rt.method(n, "instant", 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return rt.newT(rt.Temporal.Instant, tInstant{nowNs()}), nil
	})
	rt.method(n, "timeZoneId", 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return atom.New(temporal.LocalZone().ID).Value(), nil
	})
	in := func(name string, fn func(rt *Runtime, z tZoned) value.Value) {
		rt.method(n, name, 0, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			z := temporal.LocalZone()
			if v := arg(args, 0); !v.IsUndefined() {
				var th *Throw
				if z, th = rt.toZone(v); th != nil {
					return value.Undefined, th
				}
			}
			return fn(rt, tZoned{nowNs(), z, temporal.ISO}), nil
		})
	}
	in("plainDateTimeISO", func(rt *Runtime, z tZoned) value.Value {
		return rt.newT(rt.Temporal.DateTime, tDateTime{z.local(), z.cal})
	})
	in("zonedDateTimeISO", func(rt *Runtime, z tZoned) value.Value { return rt.newT(rt.Temporal.Zoned, z) })
	in("plainDateISO", func(rt *Runtime, z tZoned) value.Value {
		return rt.newT(rt.Temporal.Date, tDate{z.local().Date, z.cal})
	})
	in("plainTimeISO", func(rt *Runtime, z tZoned) value.Value { return rt.newT(rt.Temporal.Time, tTime{z.local().T}) })
	rt.tag(n, "Temporal.Now")
}

// ---- PlainDate

func (h tDate) str(show int) []byte { return annotate(h.d.Append(nil), h.cal, show) }

func (rt *Runtime) temporalDate(ns *object.Object) {
	k := newKind(rt, ns, "PlainDate", 3, func(rt *Runtime, args []value.Value) (h tDate, th *Throw) {
		if th = rt.tIntArgs(args, 3, &h.d.Y, &h.d.M, &h.d.D); th != nil {
			return
		}
		if h.cal, th = rt.tCalendarArg(arg(args, 3)); th != nil {
			return
		}
		if !temporal.ValidDate(h.d.Y, h.d.M, h.d.D) {
			return h, rt.tErr(temporal.ErrDate)
		}
		if !h.d.WithinLimits() {
			return h, rt.tErr(temporal.ErrLimits)
		}
		return
	})
	rt.Temporal.Date = k.proto
	conv := func(rt *Runtime, v value.Value) (tDate, *Throw) { return rt.toDate(v, value.Undefined) }
	k.from(1, (*Runtime).toDate)
	k.compare(conv, func(a, b tDate) int { return a.d.Cmp(b.d) })
	calendarFields(k, func(h tDate) (temporal.Date, *temporal.Calendar) { return h.d, h.cal }, "era", "eraYear", "calendarId", "year", "month", "monthCode", "day",
		"dayOfWeek", "dayOfYear", "weekOfYear", "yearOfWeek", "daysInWeek", "daysInMonth", "daysInYear", "monthsInYear", "inLeapYear")
	k.method("toPlainYearMonth", 0, func(rt *Runtime, h tDate, _ []value.Value) (value.Value, *Throw) {
		d, err := h.cal.YearMonthFrom(h.cal.Fields(h.d, temporal.Set(temporal.FYear)), false)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.YearMonth, tYearMonth{d, h.cal}), nil
	})
	k.method("toPlainMonthDay", 0, func(rt *Runtime, h tDate, _ []value.Value) (value.Value, *Throw) {
		d, err := h.cal.MonthDayFrom(h.cal.Fields(h.d, temporal.Set(temporal.FDay)), false)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.MonthDay, tMonthDay{d, h.cal}), nil
	})
	k.addSubtract(func(rt *Runtime, h tDate, d temporal.Duration, opts value.Value) (value.Value, *Throw) {
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return value.Undefined, th
		}
		day, err := h.cal.Add(h.d, d.WithoutTime(), reject)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.Date, tDate{day, h.cal}), nil
	})
	k.method("with", 1, func(rt *Runtime, h tDate, args []value.Value) (value.Value, *Throw) {
		f, th := rt.tWith(arg(args, 0), h.cal, h.cal.Fields(h.d, temporal.DateFields), temporal.DateFields)
		if th != nil {
			return value.Undefined, th
		}
		reject, th := rt.tOverflowOf(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		d, err := h.cal.DateFrom(f, reject)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.Date, tDate{d, h.cal}), nil
	})
	k.method("withCalendar", 1, func(rt *Runtime, h tDate, args []value.Value) (value.Value, *Throw) {
		c, th := rt.toCalendar(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return rt.newT(rt.Temporal.Date, tDate{h.d, c}), nil
	})
	k.difference(conv, func(h tDate) *temporal.Calendar { return h.cal }, temporal.Year, temporal.Day, temporal.Day, temporal.Day,
		func(rt *Runtime, a, b tDate, r temporal.Rounding) (temporal.InternalDuration, temporal.Unit, error) {
			d, err := temporal.DiffDates(a.d, b.d, a.cal, r)
			return d, temporal.Day, err
		})
	k.equals(conv, func(a, b tDate) bool { return a == b })
	k.method("toPlainDateTime", 0, func(rt *Runtime, h tDate, args []value.Value) (value.Value, *Throw) {
		t, th := rt.tTimeOrMidnight(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		dt := temporal.DateTime{Date: h.d, T: t}
		if th = rt.tCheckDateTime(dt); th != nil {
			return value.Undefined, th
		}
		return rt.newT(rt.Temporal.DateTime, tDateTime{dt, h.cal}), nil
	})
	k.method("toZonedDateTime", 1, func(rt *Runtime, h tDate, args []value.Value) (value.Value, *Throw) {
		zv, tv := arg(args, 0), value.Undefined
		if o := object.Of(zv); o != nil {
			v, th := rt.tGet(o, "timeZone")
			if th != nil {
				return value.Undefined, th
			}
			if !v.IsUndefined() {
				zv = v
				if _, th := rt.toZone(zv); th != nil {
					return value.Undefined, th
				}
				if tv, th = rt.tGet(o, "plainTime"); th != nil {
					return value.Undefined, th
				}
			}
		}
		z, th := rt.toZone(zv)
		if th != nil {
			return value.Undefined, th
		}
		if tv.IsUndefined() {
			n, err := z.StartOfDay(h.d)
			return rt.newZoned(n, err, tZoned{z: z, cal: h.cal})
		}
		t, th := rt.toTime(tv, value.Undefined)
		if th != nil {
			return value.Undefined, th
		}
		dt := temporal.DateTime{Date: h.d, T: t.t}
		if th = rt.tCheckDateTime(dt); th != nil {
			return value.Undefined, th
		}
		n, err := z.Instant(dt, temporal.Compatible)
		return rt.newZoned(n, err, tZoned{z: z, cal: h.cal})
	})
	k.method("toString", 0, func(rt *Runtime, h tDate, args []value.Value) (value.Value, *Throw) {
		show, th := rt.tShowCalendarOf(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return strValue(h.str(show))
	})
	k.locale(func(h tDate) []byte { return h.str(0) })
	k.plain("toJSON", func(h tDate) []byte { return h.str(0) })
	k.valueOf("compare")
	k.tag()
}

func (rt *Runtime) tShowCalendarOf(v value.Value) (int, *Throw) {
	o, th := rt.tOptions(v)
	if th != nil {
		return 0, th
	}
	return rt.tShowCalendar(o)
}

// tWith reads with()'s argument over f.
func (rt *Runtime) tWith(v value.Value, cal *temporal.Calendar, f *temporal.Fields, s temporal.FieldSet) (*temporal.Fields, *Throw) {
	o, th := rt.tPartial(v)
	if th != nil {
		return nil, th
	}
	g, th := rt.tFields(cal, o, s, true, false)
	if th != nil {
		return nil, th
	}
	return cal.Merge(f, g), nil
}

func (rt *Runtime) tTimeOrMidnight(v value.Value) (temporal.Time, *Throw) {
	if v.IsUndefined() {
		return 0, nil
	}
	t, th := rt.toTime(v, value.Undefined)
	return t.t, th
}

// ---- PlainTime

func (rt *Runtime) temporalTime(ns *object.Object) {
	k := newKind(rt, ns, "PlainTime", 0, func(rt *Runtime, args []value.Value) (h tTime, th *Throw) {
		h.t, th = rt.tTimeArgs(args)
		return
	})
	rt.Temporal.Time = k.proto
	conv := func(rt *Runtime, v value.Value) (tTime, *Throw) { return rt.toTime(v, value.Undefined) }
	k.from(1, (*Runtime).toTime)
	k.compare(conv, func(a, b tTime) int { return temporal.I(int64(a.t)).Cmp(temporal.I(int64(b.t))) })
	timeFields(k, func(h tTime) temporal.Time { return h.t })
	k.addSubtract(func(rt *Runtime, h tTime, d temporal.Duration, _ value.Value) (value.Value, *Throw) {
		t, _ := h.t.Add(d.Internal().T)
		return rt.newT(rt.Temporal.Time, tTime{t}), nil
	})
	k.method("with", 1, func(rt *Runtime, h tTime, args []value.Value) (value.Value, *Throw) {
		f := &temporal.Fields{}
		f.SetTime(h.t)
		f, th := rt.tWith(arg(args, 0), temporal.ISO, f, temporal.TimeFields)
		if th != nil {
			return value.Undefined, th
		}
		reject, th := rt.tOverflowOf(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		t, err := temporal.RegulateTime(f.Time(), reject)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.Time, tTime{t}), nil
	})
	k.difference(conv, nil, temporal.Hour, temporal.Nanosecond, temporal.Nanosecond, temporal.Hour,
		func(rt *Runtime, a, b tTime, r temporal.Rounding) (temporal.InternalDuration, temporal.Unit, error) {
			t, err := temporal.RoundTime(temporal.DiffTime(a.t, b.t), r.Inc, r.Smallest, r.Mode)
			return temporal.InternalDuration{T: t}, r.Largest, err
		})
	k.method("round", 1, func(rt *Runtime, h tTime, args []value.Value) (value.Value, *Throw) {
		r, th := rt.tRounding(arg(args, 0), false, nil)
		if th != nil {
			return value.Undefined, th
		}
		t, _ := h.t.Round(r.Inc, r.Smallest, r.Mode)
		return rt.newT(rt.Temporal.Time, tTime{t}), nil
	})
	k.equals(conv, func(a, b tTime) bool { return a == b })
	str := func(h tTime) []byte { return h.t.Append(nil, temporal.PrecAuto) }
	k.locale(str)
	k.method("toString", 0, func(rt *Runtime, h tTime, args []value.Value) (value.Value, *Throw) {
		o, th := rt.tOptions(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.tPrecision(o, nil, nil)
		if th != nil {
			return value.Undefined, th
		}
		t, _ := h.t.Round(p.inc, p.unit, p.mode)
		return strValue(t.Append(nil, p.prec))
	})
	k.plain("toJSON", str)
	k.valueOf("compare")
	k.tag()
}

// tTimeArgs is a time of a constructor's arguments.
func (rt *Runtime) tTimeArgs(args []value.Value) (temporal.Time, *Throw) {
	var f [6]int
	if th := rt.tIntArgs(args, 0, &f[0], &f[1], &f[2], &f[3], &f[4], &f[5]); th != nil {
		return 0, th
	}
	t, err := temporal.RegulateTime(f, true)
	if err != nil {
		return 0, rt.tErr(err)
	}
	return t, nil
}

// ---- PlainDateTime

func (h tDateTime) str(prec, show int) []byte { return annotate(h.dt.Append(nil, prec), h.cal, show) }

func (rt *Runtime) temporalDateTime(ns *object.Object) {
	k := newKind(rt, ns, "PlainDateTime", 3, func(rt *Runtime, args []value.Value) (h tDateTime, th *Throw) {
		var f [6]int
		d := &h.dt.Date
		if th = rt.tIntArgs(args, 3, &d.Y, &d.M, &d.D, &f[0], &f[1], &f[2], &f[3], &f[4], &f[5]); th != nil {
			return
		}
		if h.cal, th = rt.tCalendarArg(arg(args, 9)); th != nil {
			return
		}
		if !temporal.ValidDate(d.Y, d.M, d.D) {
			return h, rt.tErr(temporal.ErrDate)
		}
		var err error
		if h.dt.T, err = temporal.RegulateTime(f, true); err != nil {
			return h, rt.tErr(err)
		}
		return h, rt.tCheckDateTime(h.dt)
	})
	rt.Temporal.DateTime = k.proto
	conv := func(rt *Runtime, v value.Value) (tDateTime, *Throw) { return rt.toDateTime(v, value.Undefined) }
	calOf := func(h tDateTime) *temporal.Calendar { return h.cal }
	k.from(1, (*Runtime).toDateTime)
	k.compare(conv, func(a, b tDateTime) int { return a.dt.Cmp(b.dt) })
	of := func(h tDateTime) (temporal.Date, *temporal.Calendar) { return h.dt.Date, h.cal }
	calendarFields(k, of, "calendarId", "era", "eraYear", "year", "month", "monthCode", "day")
	timeFields(k, func(h tDateTime) temporal.Time { return h.dt.T })
	calendarFields(k, of, "dayOfWeek", "dayOfYear", "weekOfYear", "yearOfWeek", "daysInWeek", "daysInMonth", "daysInYear", "monthsInYear", "inLeapYear")
	wrap := func(rt *Runtime, dt temporal.DateTime, cal *temporal.Calendar) (value.Value, *Throw) {
		if th := rt.tCheckDateTime(dt); th != nil {
			return value.Undefined, th
		}
		return rt.newT(rt.Temporal.DateTime, tDateTime{dt, cal}), nil
	}
	k.method("with", 1, func(rt *Runtime, h tDateTime, args []value.Value) (value.Value, *Throw) {
		f := h.cal.Fields(h.dt.Date, temporal.DateFields)
		f.SetTime(h.dt.T)
		f, th := rt.tWith(arg(args, 0), h.cal, f, temporal.DateFields|temporal.TimeFields)
		if th != nil {
			return value.Undefined, th
		}
		reject, th := rt.tOverflowOf(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		dt, th := rt.tDateTimeFrom(h.cal, f, reject)
		if th != nil {
			return value.Undefined, th
		}
		return wrap(rt, dt, h.cal)
	})
	k.method("withCalendar", 1, func(rt *Runtime, h tDateTime, args []value.Value) (value.Value, *Throw) {
		c, th := rt.toCalendar(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return wrap(rt, h.dt, c)
	})
	k.method("withPlainTime", 0, func(rt *Runtime, h tDateTime, args []value.Value) (value.Value, *Throw) {
		t, th := rt.tTimeOrMidnight(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return wrap(rt, temporal.DateTime{Date: h.dt.Date, T: t}, h.cal)
	})
	k.addSubtract(func(rt *Runtime, h tDateTime, d temporal.Duration, opts value.Value) (value.Value, *Throw) {
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return value.Undefined, th
		}
		dt, err := temporal.AddPlain(h.dt, h.cal, d, reject)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.DateTime, tDateTime{dt, h.cal}), nil
	})
	k.difference(conv, calOf, temporal.Year, temporal.Nanosecond, temporal.Nanosecond, temporal.Day,
		func(rt *Runtime, a, b tDateTime, r temporal.Rounding) (temporal.InternalDuration, temporal.Unit, error) {
			d, err := temporal.DiffPlain(a.dt, b.dt, a.cal, r)
			return d, r.Largest, err
		})
	k.method("round", 1, func(rt *Runtime, h tDateTime, args []value.Value) (value.Value, *Throw) {
		r, th := rt.tRounding(arg(args, 0), true, nil)
		if th != nil {
			return value.Undefined, th
		}
		return wrap(rt, h.dt.Round(r.Inc, r.Smallest, r.Mode), h.cal)
	})
	k.equals(conv, func(a, b tDateTime) bool { return a == b })
	str := func(h tDateTime) []byte { return h.str(temporal.PrecAuto, 0) }
	k.locale(str)
	k.plain("toJSON", str)
	k.method("toString", 0, func(rt *Runtime, h tDateTime, args []value.Value) (value.Value, *Throw) {
		o, th := rt.tOptions(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		show, th := rt.tShowCalendar(o)
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.tPrecision(o, nil, nil)
		if th != nil {
			return value.Undefined, th
		}
		h.dt = h.dt.Round(p.inc, p.unit, p.mode)
		if th = rt.tCheckDateTime(h.dt); th != nil {
			return value.Undefined, th
		}
		return strValue(h.str(p.prec, show))
	})
	k.valueOf("compare")
	k.method("toZonedDateTime", 1, func(rt *Runtime, h tDateTime, args []value.Value) (value.Value, *Throw) {
		z, th := rt.toZone(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		o, th := rt.tOptions(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		dis, th := rt.tDisambiguation(o)
		if th != nil {
			return value.Undefined, th
		}
		n, err := z.Instant(h.dt, dis)
		return rt.newZoned(n, err, tZoned{z: z, cal: h.cal})
	})
	k.method("toPlainDate", 0, func(rt *Runtime, h tDateTime, _ []value.Value) (value.Value, *Throw) {
		return rt.newT(rt.Temporal.Date, tDate{h.dt.Date, h.cal}), nil
	})
	k.method("toPlainTime", 0, func(rt *Runtime, h tDateTime, _ []value.Value) (value.Value, *Throw) {
		return rt.newT(rt.Temporal.Time, tTime{h.dt.T}), nil
	})
	k.tag()
}

// ---- ZonedDateTime

// str is TemporalZonedDateTimeToString; zone and offset by their option's
// names' index.
func (h tZoned) str(p tPrecision, show, zone, offset int) []byte {
	ns := temporal.RoundAsIfPositive(h.ns, temporal.I(p.unit.Len()).Mul(p.inc), p.mode)
	b := h.z.Local(ns).Append(nil, p.prec)
	if offset == 0 {
		b = temporal.AppendOffsetRounded(b, h.z.Offset(ns))
	}
	if zone != 1 {
		b = append(b, '[')
		if zone == 2 {
			b = append(b, '!')
		}
		b = append(append(b, h.z.ID...), ']')
	}
	return annotate(b, h.cal, show)
}

var autoPrecision = tPrecision{temporal.PrecAuto, temporal.Nanosecond, 1, temporal.Trunc}

func (rt *Runtime) temporalZoned(ns *object.Object) {
	k := newKind(rt, ns, "ZonedDateTime", 2, func(rt *Runtime, args []value.Value) (h tZoned, th *Throw) {
		if h.ns, th = rt.tEpochNs(arg(args, 0)); th != nil {
			return
		}
		zv := arg(args, 1)
		if !isStr(zv) {
			return h, rt.typeError("Time zone must be a string.")
		}
		var err error
		if h.z, err = temporal.ZoneID(atom.StringOf(zv).String()); err != nil {
			return h, rt.tErr(err)
		}
		h.cal, th = rt.tCalendarArg(arg(args, 2))
		return
	})
	rt.Temporal.Zoned = k.proto
	conv := func(rt *Runtime, v value.Value) (tZoned, *Throw) { return rt.toZoned(v, value.Undefined) }
	calOf := func(h tZoned) *temporal.Calendar { return h.cal }
	k.from(1, (*Runtime).toZoned)
	k.compare(conv, func(a, b tZoned) int { return a.ns.Cmp(b.ns) })
	k.get("timeZoneId", func(h tZoned) value.Value { return atom.New(h.z.ID).Value() })
	of := func(h tZoned) (temporal.Date, *temporal.Calendar) { return h.local().Date, h.cal }
	calendarFields(k, of, "calendarId", "era", "eraYear", "year", "month", "monthCode", "day")
	timeFields(k, func(h tZoned) temporal.Time { return h.local().T })
	epochGetters(k, func(h tZoned) temporal.Int { return h.ns })
	calendarFields(k, of, "dayOfWeek", "dayOfYear", "weekOfYear", "yearOfWeek")
	day := func(h tZoned) (a, b temporal.Int, err error) {
		d := h.local().Date
		if a, err = h.z.StartOfDay(d); err == nil {
			b, err = h.z.StartOfDay(d.AddDays(1))
		}
		return
	}
	k.rt.getter(k.proto, rt.key("hoursInDay"), "hoursInDay", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		h, th := k.this(rt, this, "hoursInDay")
		if th != nil {
			return value.Undefined, th
		}
		a, b, err := day(h)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return value.Number(temporal.TotalTime(b.Sub(a), temporal.Hour)), nil
	})
	calendarFields(k, of, "daysInWeek", "daysInMonth", "daysInYear", "monthsInYear", "inLeapYear")
	k.get("offsetNanoseconds", func(h tZoned) value.Value { return value.Number(float64(h.z.Offset(h.ns))) })
	k.get("offset", func(h tZoned) value.Value { return atom.New(temporal.OffsetString(h.z.Offset(h.ns))).Value() })
	k.method("with", 1, func(rt *Runtime, h tZoned, args []value.Value) (value.Value, *Throw) {
		dt := h.local()
		f := h.cal.Fields(dt.Date, temporal.DateFields)
		f.SetTime(dt.T)
		f.Offset = h.z.Offset(h.ns)
		f, th := rt.tWith(arg(args, 0), h.cal, f, temporal.DateFields|temporal.TimeFields|temporal.Set(temporal.FOffset))
		if th != nil {
			return value.Undefined, th
		}
		o, th := rt.tOptions(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		dis, th := rt.tDisambiguation(o)
		if th != nil {
			return value.Undefined, th
		}
		oo, th := rt.tOffsetOption(o, temporal.OffsetPrefer)
		if th != nil {
			return value.Undefined, th
		}
		reject, th := rt.tOverflow(o)
		if th != nil {
			return value.Undefined, th
		}
		if dt, th = rt.tDateTimeFrom(h.cal, f, reject); th != nil {
			return value.Undefined, th
		}
		n, err := h.z.Interpret(dt.Date, dt.T, false, temporal.Offset{Kind: temporal.OffsetGiven, Ns: f.Offset}, dis, oo)
		return rt.newZoned(n, err, h)
	})
	k.method("withCalendar", 1, func(rt *Runtime, h tZoned, args []value.Value) (v value.Value, th *Throw) {
		if h.cal, th = rt.toCalendar(arg(args, 0)); th != nil {
			return
		}
		return rt.newZoned(h.ns, nil, h)
	})
	k.method("withPlainTime", 0, func(rt *Runtime, h tZoned, args []value.Value) (value.Value, *Throw) {
		d := h.local().Date
		if v := arg(args, 0); !v.IsUndefined() {
			t, th := rt.toTime(v, value.Undefined)
			if th != nil {
				return value.Undefined, th
			}
			n, err := h.z.Instant(temporal.DateTime{Date: d, T: t.t}, temporal.Compatible)
			return rt.newZoned(n, err, h)
		}
		n, err := h.z.StartOfDay(d)
		return rt.newZoned(n, err, h)
	})
	k.method("withTimeZone", 1, func(rt *Runtime, h tZoned, args []value.Value) (v value.Value, th *Throw) {
		if h.z, th = rt.toZone(arg(args, 0)); th != nil {
			return
		}
		return rt.newZoned(h.ns, nil, h)
	})
	k.addSubtract(func(rt *Runtime, h tZoned, d temporal.Duration, opts value.Value) (value.Value, *Throw) {
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return value.Undefined, th
		}
		n, err := temporal.AddZoned(h.ns, h.z, h.cal, d.Internal(), reject)
		return rt.newZoned(n, err, h)
	})
	k.difference(conv, calOf, temporal.Year, temporal.Nanosecond, temporal.Nanosecond, temporal.Hour,
		func(rt *Runtime, a, b tZoned, r temporal.Rounding) (d temporal.InternalDuration, u temporal.Unit, err error) {
			if r.Largest <= temporal.Day {
				if !a.z.Equal(b.z) {
					return d, 0, errMismatchedZones
				}
				if a.ns == b.ns {
					return d, temporal.Hour, nil
				}
			}
			d, err = temporal.DiffZoned(a.ns, b.ns, a.z, a.cal, r)
			return d, max(r.Largest, temporal.Hour), err
		})
	k.method("round", 1, func(rt *Runtime, h tZoned, args []value.Value) (value.Value, *Throw) {
		r, th := rt.tRounding(arg(args, 0), true, nil)
		if th != nil {
			return value.Undefined, th
		}
		if r.Smallest == temporal.Day {
			a, b, err := day(h)
			if err != nil {
				return value.Undefined, rt.tErr(err)
			}
			n, err := temporal.AddInstant(a, temporal.Round(h.ns.Sub(a), b.Sub(a), r.Mode))
			return rt.newZoned(n, err, h)
		}
		if r.Smallest == temporal.Nanosecond && r.Inc == 1 {
			return rt.newZoned(h.ns, nil, h)
		}
		dt := h.local().Round(r.Inc, r.Smallest, r.Mode)
		n, err := h.z.Interpret(dt.Date, dt.T, false, temporal.Offset{Kind: temporal.OffsetGiven, Ns: h.z.Offset(h.ns)}, temporal.Compatible, temporal.OffsetPrefer)
		return rt.newZoned(n, err, h)
	})
	k.equals(conv, func(a, b tZoned) bool { return a.ns == b.ns && a.z.Equal(b.z) && a.cal == b.cal })
	str := func(h tZoned) []byte { return h.str(autoPrecision, 0, 0, 0) }
	k.locale(str)
	k.method("toString", 0, func(rt *Runtime, h tZoned, args []value.Value) (value.Value, *Throw) {
		o, th := rt.tOptions(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		show, th := rt.tShowCalendar(o)
		if th != nil {
			return value.Undefined, th
		}
		var zone, offset int
		p, th := rt.tPrecision(o, func() (th *Throw) {
			offset, th = rt.tEnum(o, "offset", []string{"auto", "never"}, 0)
			return
		}, func() (th *Throw) {
			zone, th = rt.tEnum(o, "timeZoneName", []string{"auto", "never", "critical"}, 0)
			return
		})
		if th != nil {
			return value.Undefined, th
		}
		return strValue(h.str(p, show, zone, offset))
	})
	k.plain("toJSON", str)
	k.valueOf("compare")
	k.method("startOfDay", 0, func(rt *Runtime, h tZoned, _ []value.Value) (value.Value, *Throw) {
		n, err := h.z.StartOfDay(h.local().Date)
		return rt.newZoned(n, err, h)
	})
	k.method("getTimeZoneTransition", 1, func(rt *Runtime, h tZoned, args []value.Value) (value.Value, *Throw) {
		o, th := rt.tOptionsOr(arg(args, 0), "direction")
		if th != nil {
			return value.Undefined, th
		}
		dir, th := rt.tEnum(o, "direction", []string{"next", "previous"}, -1)
		if th != nil {
			return value.Undefined, th
		}
		if dir < 0 {
			return value.Undefined, rt.rangeError("Property direction is required.")
		}
		find := h.z.Next
		if dir == 1 {
			find = h.z.Previous
		}
		n, ok := find(h.ns)
		if !ok {
			return value.Null, nil
		}
		return rt.newZoned(n, nil, h)
	})
	k.method("toInstant", 0, func(rt *Runtime, h tZoned, _ []value.Value) (value.Value, *Throw) {
		return rt.newT(rt.Temporal.Instant, tInstant{h.ns}), nil
	})
	k.method("toPlainDate", 0, func(rt *Runtime, h tZoned, _ []value.Value) (value.Value, *Throw) {
		return rt.newT(rt.Temporal.Date, tDate{h.local().Date, h.cal}), nil
	})
	k.method("toPlainTime", 0, func(rt *Runtime, h tZoned, _ []value.Value) (value.Value, *Throw) {
		return rt.newT(rt.Temporal.Time, tTime{h.local().T}), nil
	})
	k.method("toPlainDateTime", 0, func(rt *Runtime, h tZoned, _ []value.Value) (value.Value, *Throw) {
		return rt.newT(rt.Temporal.DateTime, tDateTime{h.local(), h.cal}), nil
	})
	k.tag()
}

type rangeErr string

func (e rangeErr) Error() string { return string(e) }

const errMismatchedZones = rangeErr("Mismatched time zones.")

// epochGetters defines epochMilliseconds and epochNanoseconds.
func epochGetters[T any](k *tKind[T], of func(h T) temporal.Int) {
	k.get("epochMilliseconds", func(h T) value.Value {
		ms, _ := of(h).FloorDiv(temporal.I(1e6))
		return value.Number(float64(ms.Int64()))
	})
	k.get("epochNanoseconds", func(h T) value.Value { return value.NewBigInt(of(h).Big()) })
}

// ---- Duration

func (rt *Runtime) temporalDuration(ns *object.Object) {
	k := newKind(rt, ns, "Duration", 0, func(rt *Runtime, args []value.Value) (d temporal.Duration, th *Throw) {
		for i := range d {
			if v := arg(args, i); !v.IsUndefined() {
				if d[i], th = rt.tIntegral(v); th != nil {
					return
				}
			}
		}
		if !d.Valid() {
			return d, rt.tErr(temporal.ErrDuration)
		}
		return
	})
	rt.Temporal.Duration = k.proto
	k.from(1, func(rt *Runtime, v, _ value.Value) (temporal.Duration, *Throw) { return rt.toDuration(v) })
	rt.method(&k.ctor.Object, "compare", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		a, th := rt.toDuration(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		b, th := rt.toDuration(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		o, th := rt.tOptions(arg(args, 2))
		if th != nil {
			return value.Undefined, th
		}
		plain, zoned, th := rt.tRelativeTo(o)
		if th != nil {
			return value.Undefined, th
		}
		if a == b {
			return num(0), nil
		}
		la, lb := a.Largest(), b.Largest()
		var ta, tb temporal.Int
		for _, p := range [2]struct {
			d temporal.Duration
			t *temporal.Int
		}{{a, &ta}, {b, &tb}} {
			var err error
			switch {
			case zoned != nil && min(la, lb) <= temporal.Day:
				*p.t, err = temporal.AddZoned(zoned.ns, zoned.z, zoned.cal, p.d.Internal(), false)
			case la.Calendar() || lb.Calendar():
				if plain == nil {
					return value.Undefined, rt.rangeError("A starting point is required for years, months or weeks arithmetic")
				}
				*p.t, err = temporal.ExactDuration(p.d, plain.d, plain.cal)
			default:
				*p.t = p.d.Internal24().T
			}
			if err != nil {
				return value.Undefined, rt.tErr(err)
			}
		}
		return num(ta.Cmp(tb)), nil
	})
	for i, name := range durationFields {
		k.get(name, func(d temporal.Duration) value.Value { return value.Number(d[i]) })
	}
	k.get("sign", func(d temporal.Duration) value.Value { return num(d.Sign()) })
	k.get("blank", func(d temporal.Duration) value.Value { return value.Bool(d.Sign() == 0) })
	k.method("with", 1, func(rt *Runtime, d temporal.Duration, args []value.Value) (value.Value, *Throw) {
		if th := rt.tPartialDuration(arg(args, 0), &d); th != nil {
			return value.Undefined, th
		}
		return rt.newDuration(d, nil)
	})
	k.method("negated", 0, func(rt *Runtime, d temporal.Duration, _ []value.Value) (value.Value, *Throw) {
		return rt.newDuration(d.Negated(), nil)
	})
	k.method("abs", 0, func(rt *Runtime, d temporal.Duration, _ []value.Value) (value.Value, *Throw) {
		return rt.newDuration(d.Abs(), nil)
	})
	k.addSubtract(func(rt *Runtime, a, b temporal.Duration, _ value.Value) (value.Value, *Throw) {
		return rt.newDuration(temporal.AddDurations(a, b))
	})
	k.method("round", 1, func(rt *Runtime, d temporal.Duration, args []value.Value) (value.Value, *Throw) {
		o, th := rt.tOptionsOr(arg(args, 0), "smallestUnit")
		if th != nil {
			return value.Undefined, th
		}
		var r temporal.Rounding
		if r.Largest, th = rt.tUnit(o, "largestUnit"); th != nil {
			return value.Undefined, th
		}
		plain, zoned, th := rt.tRelativeTo(o)
		if th != nil {
			return value.Undefined, th
		}
		if r.Inc, th = rt.tIncrement(o); th != nil {
			return value.Undefined, th
		}
		if r.Mode, th = rt.tMode(o, temporal.HalfExpand); th != nil {
			return value.Undefined, th
		}
		if r.Smallest, th = rt.tUnit(o, "smallestUnit"); th != nil {
			return value.Undefined, th
		}
		if th = rt.tCheckUnit(r.Smallest, temporal.Year, temporal.Nanosecond, "smallestUnit"); th != nil {
			return value.Undefined, th
		}
		if r.Smallest == temporal.Unset {
			if r.Largest == temporal.Unset {
				return value.Undefined, rt.rangeError("One of smallestUnit and largestUnit is required.")
			}
			r.Smallest = temporal.Nanosecond
		}
		if r.Largest <= temporal.Auto {
			r.Largest = temporal.Larger(d.Largest(), r.Smallest)
		}
		if r.Largest > r.Smallest {
			return value.Undefined, rt.rangeError("smallestUnit must not be larger than largestUnit")
		}
		if max := r.Smallest.MaxIncrement(); max != 0 {
			if th = rt.tCheckIncrement(r.Inc, max, false); th != nil {
				return value.Undefined, th
			}
		}
		if r.Inc > 1 && r.Largest != r.Smallest && r.Smallest <= temporal.Day {
			return value.Undefined, rt.rangeError("roundingIncrement value is out of range.")
		}
		var err error
		switch {
		case zoned != nil:
			d, err = temporal.RoundZoned(d, zoned.ns, zoned.z, zoned.cal, r)
		case plain != nil:
			d, err = temporal.RoundPlain(d, plain.d, plain.cal, r)
		default:
			d, err = temporal.RoundDuration(d, r)
		}
		return rt.newDuration(d, err)
	})
	k.method("total", 1, func(rt *Runtime, d temporal.Duration, args []value.Value) (value.Value, *Throw) {
		o, th := rt.tOptionsOr(arg(args, 0), "unit")
		if th != nil {
			return value.Undefined, th
		}
		plain, zoned, th := rt.tRelativeTo(o)
		if th != nil {
			return value.Undefined, th
		}
		u, th := rt.tUnit(o, "unit")
		if th != nil {
			return value.Undefined, th
		}
		if u == temporal.Unset {
			return value.Undefined, rt.rangeError("Property unit is required.")
		}
		if th = rt.tCheckUnit(u, temporal.Year, temporal.Nanosecond, "unit"); th != nil {
			return value.Undefined, th
		}
		var f float64
		var err error
		switch {
		case zoned != nil:
			f, err = temporal.TotalZonedDuration(d, zoned.ns, zoned.z, zoned.cal, u)
		case plain != nil:
			f, err = temporal.TotalPlainDuration(d, plain.d, plain.cal, u)
		default:
			f, err = temporal.TotalDuration(d, u)
		}
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return value.Number(f), nil
	})
	str := func(d temporal.Duration) []byte { return d.Append(nil, temporal.PrecAuto) }
	k.locale(str)
	k.method("toString", 0, func(rt *Runtime, d temporal.Duration, args []value.Value) (value.Value, *Throw) {
		o, th := rt.tOptions(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.tPrecision(o, nil, nil)
		if th != nil {
			return value.Undefined, th
		}
		if p.unit == temporal.Minute {
			return value.Undefined, rt.rangeError("Invalid unit argument for smallestUnit")
		}
		if p.unit != temporal.Nanosecond || p.inc != 1 {
			var err error
			if d, err = d.RoundTime(p.inc, p.unit, p.mode); err != nil {
				return value.Undefined, rt.tErr(err)
			}
		}
		return strValue(d.Append(nil, p.prec))
	})
	k.plain("toJSON", str)
	k.valueOf("compare")
	k.tag()
}

// ---- Instant

func (h tInstant) str(p tPrecision, z *temporal.Zone) []byte {
	ns := temporal.RoundAsIfPositive(h.ns, temporal.I(p.unit.Len()).Mul(p.inc), p.mode)
	if z == nil {
		return append(temporal.FromEpochNs(ns).Append(nil, p.prec), 'Z')
	}
	return temporal.AppendOffsetRounded(z.Local(ns).Append(nil, p.prec), z.Offset(ns))
}

func (rt *Runtime) temporalInstant(ns *object.Object) {
	k := newKind(rt, ns, "Instant", 1, func(rt *Runtime, args []value.Value) (h tInstant, th *Throw) {
		h.ns, th = rt.tEpochNs(arg(args, 0))
		return
	})
	rt.Temporal.Instant = k.proto
	conv := (*Runtime).toInstant
	k.from(1, func(rt *Runtime, v, _ value.Value) (tInstant, *Throw) { return rt.toInstant(v) })
	rt.method(&k.ctor.Object, "fromEpochMilliseconds", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		f, th := rt.toFloat(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		b, th := rt.numberToBigInt(f)
		if th != nil {
			return value.Undefined, th
		}
		n, th := rt.tEpochNs(value.NewBigInt(b.Mul(b, big.NewInt(1e6))))
		if th != nil {
			return value.Undefined, th
		}
		return rt.newT(rt.Temporal.Instant, tInstant{n}), nil
	})
	rt.method(&k.ctor.Object, "fromEpochNanoseconds", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		n, th := rt.tEpochNs(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return rt.newT(rt.Temporal.Instant, tInstant{n}), nil
	})
	k.compare(conv, func(a, b tInstant) int { return a.ns.Cmp(b.ns) })
	epochGetters(k, func(h tInstant) temporal.Int { return h.ns })
	k.addSubtract(func(rt *Runtime, h tInstant, d temporal.Duration, _ value.Value) (value.Value, *Throw) {
		if d.Largest() <= temporal.Day {
			return value.Undefined, rt.rangeError("Largest unit cannot be a date unit")
		}
		n, err := temporal.AddInstant(h.ns, d.Internal24().T)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.Instant, tInstant{n}), nil
	})
	k.difference(conv, nil, temporal.Hour, temporal.Nanosecond, temporal.Nanosecond, temporal.Second,
		func(rt *Runtime, a, b tInstant, r temporal.Rounding) (temporal.InternalDuration, temporal.Unit, error) {
			d, err := temporal.DiffInstant(a.ns, b.ns, r)
			return d, r.Largest, err
		})
	k.method("round", 1, func(rt *Runtime, h tInstant, args []value.Value) (value.Value, *Throw) {
		r, th := rt.tRounding(arg(args, 0), false, func(u temporal.Unit) int64 { return temporal.Day.Len() / u.Len() })
		if th != nil {
			return value.Undefined, th
		}
		n := temporal.RoundAsIfPositive(h.ns, temporal.I(r.Smallest.Len()).Mul(r.Inc), r.Mode)
		if !temporal.ValidInstant(n) {
			return value.Undefined, rt.tErr(temporal.ErrInstant)
		}
		return rt.newT(rt.Temporal.Instant, tInstant{n}), nil
	})
	k.equals(conv, func(a, b tInstant) bool { return a == b })
	str := func(h tInstant) []byte { return h.str(autoPrecision, nil) }
	k.locale(str)
	k.method("toString", 0, func(rt *Runtime, h tInstant, args []value.Value) (value.Value, *Throw) {
		o, th := rt.tOptions(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		zv := value.Undefined
		p, th := rt.tPrecision(o, nil, func() (th *Throw) {
			zv, th = rt.tGet(o, "timeZone")
			return
		})
		if th != nil {
			return value.Undefined, th
		}
		var z *temporal.Zone
		if !zv.IsUndefined() {
			if z, th = rt.toZone(zv); th != nil {
				return value.Undefined, th
			}
		}
		return strValue(h.str(p, z))
	})
	k.plain("toJSON", str)
	k.valueOf("compare")
	k.method("toZonedDateTimeISO", 1, func(rt *Runtime, h tInstant, args []value.Value) (value.Value, *Throw) {
		z, th := rt.toZone(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return rt.newZoned(h.ns, nil, tZoned{z: z, cal: temporal.ISO})
	})
	k.tag()
}

// ---- PlainYearMonth

func (h tYearMonth) str(show int) []byte {
	if show == 1 || show == 3 || h.cal != temporal.ISO {
		return annotate(h.d.Append(nil), h.cal, show)
	}
	return h.d.AppendMonth(nil)
}

var yearMonthFields = temporal.Set(temporal.FYear, temporal.FMonth, temporal.FMonthCode)

func (rt *Runtime) temporalYearMonth(ns *object.Object) {
	k := newKind(rt, ns, "PlainYearMonth", 2, func(rt *Runtime, args []value.Value) (h tYearMonth, th *Throw) {
		h.d.D = 1
		if th = rt.tIntArgs(args, 2, &h.d.Y, &h.d.M); th != nil {
			return
		}
		if h.cal, th = rt.tCalendarArg(arg(args, 2)); th != nil {
			return
		}
		if len(args) > 3 {
			if th = rt.tIntArgs(args[3:], 0, &h.d.D); th != nil {
				return
			}
		}
		if !temporal.ValidDate(h.d.Y, h.d.M, h.d.D) {
			return h, rt.tErr(temporal.ErrDate)
		}
		if !h.d.MonthWithinLimits() {
			return h, rt.tErr(temporal.ErrLimits)
		}
		return
	})
	rt.Temporal.YearMonth = k.proto
	conv := func(rt *Runtime, v value.Value) (tYearMonth, *Throw) { return rt.toYearMonth(v, value.Undefined) }
	calOf := func(h tYearMonth) *temporal.Calendar { return h.cal }
	k.from(1, (*Runtime).toYearMonth)
	k.compare(conv, func(a, b tYearMonth) int { return a.d.Cmp(b.d) })
	calendarFields(k, func(h tYearMonth) (temporal.Date, *temporal.Calendar) { return h.d, h.cal }, "calendarId", "era", "eraYear", "year", "month", "monthCode",
		"daysInYear", "daysInMonth", "monthsInYear", "inLeapYear")
	k.method("with", 1, func(rt *Runtime, h tYearMonth, args []value.Value) (value.Value, *Throw) {
		f, th := rt.tWith(arg(args, 0), h.cal, h.cal.Fields(h.d, temporal.Set(temporal.FYear)), yearMonthFields)
		if th != nil {
			return value.Undefined, th
		}
		reject, th := rt.tOverflowOf(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		d, err := h.cal.YearMonthFrom(f, reject)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.YearMonth, tYearMonth{d, h.cal}), nil
	})
	// first is the month's first day
	first := func(h tYearMonth) (temporal.Date, error) {
		f := h.cal.Fields(h.d, temporal.Set(temporal.FYear, temporal.FDay))
		f.N[temporal.FDay] = 1
		return h.cal.DateFrom(f, false)
	}
	k.addSubtract(func(rt *Runtime, h tYearMonth, d temporal.Duration, opts value.Value) (value.Value, *Throw) {
		reject, th := rt.tOverflowOf(opts)
		if th != nil {
			return value.Undefined, th
		}
		in := d.Internal()
		if in.Weeks != 0 || in.Days != 0 || in.T.Sign() != 0 {
			return value.Undefined, rt.rangeError("Only years and months can be added to a Temporal.PlainYearMonth")
		}
		day, err := first(h)
		if err == nil {
			if day, err = h.cal.Add(day, in.DateDuration, reject); err == nil {
				day, err = h.cal.YearMonthFrom(h.cal.Fields(day, temporal.Set(temporal.FYear)), reject)
			}
		}
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.YearMonth, tYearMonth{day, h.cal}), nil
	})
	k.difference(conv, calOf, temporal.Year, temporal.Month, temporal.Month, temporal.Year,
		func(rt *Runtime, a, b tYearMonth, r temporal.Rounding) (d temporal.InternalDuration, u temporal.Unit, err error) {
			if a.d == b.d {
				return d, temporal.Day, nil
			}
			var x, y temporal.Date
			if x, err = first(a); err == nil {
				if y, err = first(b); err == nil {
					d, err = temporal.DiffDates(x, y, a.cal, r)
				}
			}
			return d, temporal.Day, err
		})
	k.equals(conv, func(a, b tYearMonth) bool { return a == b })
	k.locale(func(h tYearMonth) []byte { return h.str(0) })
	k.method("toString", 0, func(rt *Runtime, h tYearMonth, args []value.Value) (value.Value, *Throw) {
		show, th := rt.tShowCalendarOf(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return strValue(h.str(show))
	})
	k.plain("toJSON", func(h tYearMonth) []byte { return h.str(0) })
	k.valueOf("compare")
	k.method("toPlainDate", 1, func(rt *Runtime, h tYearMonth, args []value.Value) (value.Value, *Throw) {
		return rt.tCompleteDate(arg(args, 0), h.cal, h.cal.Fields(h.d, temporal.Set(temporal.FYear)), temporal.FDay)
	})
	k.tag()
}

// tCompleteDate is the date of f and the field missing, from v.
func (rt *Runtime) tCompleteDate(v value.Value, cal *temporal.Calendar, f *temporal.Fields, missing temporal.Field) (value.Value, *Throw) {
	o := object.Of(v)
	if o == nil {
		return value.Undefined, rt.typeError("Argument must be an object")
	}
	g, th := rt.tFields(cal, o, temporal.Set(missing), false, false)
	if th != nil {
		return value.Undefined, th
	}
	d, err := cal.DateFrom(cal.Merge(f, g), false)
	if err != nil {
		return value.Undefined, rt.tErr(err)
	}
	return rt.newT(rt.Temporal.Date, tDate{d, cal}), nil
}

// ---- PlainMonthDay

func (h tMonthDay) str(show int) []byte {
	if show == 1 || show == 3 || h.cal != temporal.ISO {
		return annotate(h.d.Append(nil), h.cal, show)
	}
	return h.d.AppendMonthDay(nil)
}

func (rt *Runtime) temporalMonthDay(ns *object.Object) {
	k := newKind(rt, ns, "PlainMonthDay", 2, func(rt *Runtime, args []value.Value) (h tMonthDay, th *Throw) {
		h.d.Y = 1972
		if th = rt.tIntArgs(args, 2, &h.d.M, &h.d.D); th != nil {
			return
		}
		if h.cal, th = rt.tCalendarArg(arg(args, 2)); th != nil {
			return
		}
		if len(args) > 3 {
			if th = rt.tIntArgs(args[3:], 0, &h.d.Y); th != nil {
				return
			}
		}
		if !temporal.ValidDate(h.d.Y, h.d.M, h.d.D) {
			return h, rt.tErr(temporal.ErrDate)
		}
		if !h.d.WithinLimits() {
			return h, rt.tErr(temporal.ErrLimits)
		}
		return
	})
	rt.Temporal.MonthDay = k.proto
	conv := func(rt *Runtime, v value.Value) (tMonthDay, *Throw) { return rt.toMonthDay(v, value.Undefined) }
	k.from(1, (*Runtime).toMonthDay)
	calendarFields(k, func(h tMonthDay) (temporal.Date, *temporal.Calendar) { return h.d, h.cal }, "calendarId", "monthCode", "day")
	k.method("with", 1, func(rt *Runtime, h tMonthDay, args []value.Value) (value.Value, *Throw) {
		f, th := rt.tWith(arg(args, 0), h.cal, h.cal.Fields(h.d, temporal.Set(temporal.FDay)), temporal.DateFields)
		if th != nil {
			return value.Undefined, th
		}
		reject, th := rt.tOverflowOf(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		d, err := h.cal.MonthDayFrom(f, reject)
		if err != nil {
			return value.Undefined, rt.tErr(err)
		}
		return rt.newT(rt.Temporal.MonthDay, tMonthDay{d, h.cal}), nil
	})
	k.equals(conv, func(a, b tMonthDay) bool { return a == b })
	k.locale(func(h tMonthDay) []byte { return h.str(0) })
	k.method("toString", 0, func(rt *Runtime, h tMonthDay, args []value.Value) (value.Value, *Throw) {
		show, th := rt.tShowCalendarOf(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return strValue(h.str(show))
	})
	k.plain("toJSON", func(h tMonthDay) []byte { return h.str(0) })
	k.valueOf("prototype.equals")
	k.method("toPlainDate", 1, func(rt *Runtime, h tMonthDay, args []value.Value) (value.Value, *Throw) {
		return rt.tCompleteDate(arg(args, 0), h.cal, h.cal.Fields(h.d, temporal.Set(temporal.FDay)), temporal.FYear)
	})
	k.tag()
}
