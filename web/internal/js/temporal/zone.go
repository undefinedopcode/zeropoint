package temporal

import (
	"sort"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js/zones"
)

// Zone is a time zone: a named one, or an offset.
type Zone struct {
	ID      string // as it was written, in its proper case; or ±HH:MM
	primary string // the zone's name, of all it has ("" for an offset)
	loc     *time.Location
	offset  int64 // an offset's, in nanoseconds
}

var zoneCache sync.Map // ID, in lower case → *Zone

// links are the zones Temporal takes for others that Intl keeps apart.
var links = map[string]string{"CST6CDT": "America/Chicago", "EST5EDT": "America/New_York", "MST7MDT": "America/Denver", "PST8PDT": "America/Los_Angeles"}

// NamedZone is GetAvailableNamedTimeZoneIdentifier (nil: none).
func NamedZone(name string) *Zone {
	key := zones.Lower(name)
	if z, ok := zoneCache.Load(key); ok {
		return z.(*Zone)
	}
	id := zones.Name(name)
	if id == "" || id == "Factory" {
		return nil
	}
	loc, primary, err := zones.Load(name)
	if err != nil {
		return nil
	}
	if p := links[primary]; p != "" {
		primary = p
	}
	z, _ := zoneCache.LoadOrStore(key, &Zone{ID: id, primary: primary, loc: loc})
	return z.(*Zone)
}

// UTC is the zone "UTC", LocalZone the system's.
func UTC() *Zone { return NamedZone("UTC") }

func LocalZone() *Zone {
	if z := NamedZone(zones.Primary(zones.Local())); z != nil {
		return z
	}
	return UTC()
}

// OffsetZone is the zone of an offset in minutes.
func OffsetZone(min int) *Zone {
	return &Zone{ID: string(appendOffset(nil, min)), offset: int64(min) * 60e9}
}

// Equal is TimeZoneEquals.
func (z *Zone) Equal(o *Zone) bool { return z.ID == o.ID || z.loc != nil && z.primary == o.primary }

// Named reports whether z isn't just an offset.
func (z *Zone) Named() bool { return z.loc != nil }

func (z *Zone) at(sec int64) int64 {
	_, off := time.Unix(sec, 0).In(z.loc).Zone()
	return int64(off)
}

func epochSec(n Int) int64 {
	q, _ := n.FloorDiv(I(1e9))
	return q.Int64()
}

// Offset is GetOffsetNanosecondsFor.
func (z *Zone) Offset(n Int) int64 {
	if z.loc == nil {
		return z.offset
	}
	if z.loc == time.UTC {
		return 0
	}
	return z.at(epochSec(n)) * 1e9
}

// Local is GetISODateTimeFor.
func (z *Zone) Local(n Int) DateTime { return FromEpochNs(n.Add(I(z.Offset(n)))) }

// possible is GetPossibleEpochNanoseconds: the exact times dt can be,
// the earliest first.
func (z *Zone) possible(dt DateTime) ([]Int, error) {
	utc := dt.EpochNs()
	var ns []Int
	if z.loc == nil {
		n := utc.Sub(I(z.offset))
		if FromEpochNs(n).checkDays() != nil {
			return nil, ErrLimits
		}
		ns = []Int{n}
	} else {
		sec := epochSec(utc)
		var seen [3]int64
		for i, d := range [3]int64{-86400, 0, 86400} {
			off := z.at(sec + d)
			seen[i] = off
			if i > 0 && off == seen[0] || i > 1 && off == seen[1] {
				continue
			}
			if z.at(sec-off) == off {
				ns = append(ns, utc.Sub(I(off*1e9)))
			}
		}
		sort.Slice(ns, func(i, j int) bool { return ns[i].Cmp(ns[j]) < 0 })
	}
	for _, n := range ns {
		if !ValidInstant(n) {
			return nil, ErrInstant
		}
	}
	return ns, nil
}

// Disambiguation says which exact time a local one is, when it's more
// than one or none.
type Disambiguation int

const (
	Compatible Disambiguation = iota
	Earlier
	Later
	Reject
)

// DisambiguationNames are their names.
var DisambiguationNames = [...]string{"compatible", "earlier", "later", "reject"}

// Instant is GetEpochNanosecondsFor.
func (z *Zone) Instant(dt DateTime, d Disambiguation) (Int, error) {
	ns, err := z.possible(dt)
	if err != nil {
		return Int{}, err
	}
	return z.disambiguate(ns, dt, d)
}

func (z *Zone) disambiguate(ns []Int, dt DateTime, d Disambiguation) (Int, error) {
	switch {
	case len(ns) == 1:
		return ns[0], nil
	case d == Reject:
		return Int{}, ErrAmbiguous
	case len(ns) > 1:
		if d == Later {
			return ns[len(ns)-1], nil
		}
		return ns[0], nil
	}
	// (a gap: as the clocks were before it, or after)
	sec := epochSec(dt.EpochNs())
	shift := (z.at(sec+86400) - z.at(sec-86400)) * 1e9
	if d == Earlier {
		shift = -shift
	}
	ns, err := z.possible(FromEpochNs(dt.EpochNs().Add(I(shift))))
	if err != nil {
		return Int{}, err
	}
	if len(ns) == 0 {
		return Int{}, ErrAmbiguous
	}
	if d == Earlier {
		return ns[0], nil
	}
	return ns[len(ns)-1], nil
}

// StartOfDay is GetStartOfDay.
func (z *Zone) StartOfDay(d Date) (Int, error) {
	dt := DateTime{d, 0}
	ns, err := z.possible(dt)
	if err != nil {
		return Int{}, err
	}
	if len(ns) > 0 {
		return ns[0], nil
	}
	// (midnight's skipped: the day starts as the clocks go forward)
	sec := epochSec(dt.EpochNs())
	start, _ := time.Unix(sec-z.at(sec-86400), 0).In(z.loc).ZoneBounds()
	return I(start.Unix()).Mul(1e9), nil
}

// Next is GetNamedTimeZoneNextTransition, Previous
// GetNamedTimeZonePreviousTransition.
func (z *Zone) Next(n Int) (Int, bool) {
	if z.loc == nil || z.loc == time.UTC {
		return Int{}, false
	}
	t := time.Unix(epochSec(n), 0).In(z.loc)
	for {
		_, off := t.Zone()
		_, end := t.ZoneBounds()
		if end.IsZero() || end.Unix() > maxDay*86400 {
			return Int{}, false
		}
		if _, o := end.Zone(); o != off {
			return I(end.Unix()).Mul(1e9), true
		}
		t = end
	}
}

func (z *Zone) Previous(n Int) (Int, bool) {
	if z.loc == nil || z.loc == time.UTC {
		return Int{}, false
	}
	t := time.Unix(epochSec(n.Sub(I(1))), 0).In(z.loc)
	for {
		start, _ := t.ZoneBounds()
		if start.IsZero() || start.Unix() < -maxDay*86400 {
			return Int{}, false
		}
		before := start.Add(-time.Second)
		_, off := t.Zone()
		if _, o := before.Zone(); o != off {
			return I(start.Unix()).Mul(1e9), true
		}
		t = before
	}
}

// ---- offsets' strings

// appendOffset is FormatOffsetTimeZoneIdentifier.
func appendOffset(b []byte, min int) []byte {
	if min < 0 {
		b, min = append(b, '-'), -min
	} else {
		b = append(b, '+')
	}
	return appendPad(append(appendPad(b, min/60, 2), ':'), min%60, 2)
}

// AppendOffsetRounded is FormatDateTimeUTCOffsetRounded.
func AppendOffsetRounded(b []byte, ns int64) []byte {
	return appendOffset(b, int(Round(I(ns), I(60e9), HalfExpand).Int64()/60e9))
}

// OffsetString is FormatUTCOffsetNanoseconds.
func OffsetString(ns int64) string {
	b := []byte{'+'}
	if ns < 0 {
		b[0], ns = '-', -ns
	}
	prec := PrecAuto
	if ns%60e9 == 0 {
		prec = PrecMinute
	}
	return string(Time(ns).Append(b, prec))
}

// ---- times with an offset

// OffsetOption is what an offset given with a local time counts for.
type OffsetOption int

const (
	OffsetPrefer OffsetOption = iota
	OffsetUse
	OffsetIgnore
	OffsetReject
)

// OffsetOptionNames are their names.
var OffsetOptionNames = [...]string{"prefer", "use", "ignore", "reject"}

// Offset is a time's offset, as it was given.
type Offset struct {
	Kind    OffsetKind
	Ns      int64
	Minutes bool // Ns may be the zone's rounded to minutes
}

// OffsetKind is where the offset comes from.
type OffsetKind int

const (
	OffsetWall  OffsetKind = iota // there's none: a local time
	OffsetExact                   // Z: a time in UTC
	OffsetGiven                   // Ns
)

// Interpret is InterpretISODateTimeOffset; start: d's start of day
// rather than t.
func (z *Zone) Interpret(d Date, t Time, start bool, off Offset, dis Disambiguation, opt OffsetOption) (Int, error) {
	if start {
		return z.StartOfDay(d)
	}
	dt := DateTime{d, t}
	if off.Kind == OffsetWall || off.Kind == OffsetGiven && opt == OffsetIgnore {
		return z.Instant(dt, dis)
	}
	if d.Y < -300000 || d.Y > 300000 {
		return Int{}, ErrLimits
	}
	utc := dt.EpochNs()
	if off.Kind == OffsetExact || opt == OffsetUse {
		n := utc.Sub(I(off.Ns))
		if !ValidInstant(n) {
			return Int{}, ErrInstant
		}
		return n, nil
	}
	if err := d.checkDays(); err != nil {
		return Int{}, err
	}
	ns, err := z.possible(dt)
	if err != nil {
		return Int{}, err
	}
	for _, n := range ns {
		o := utc.Sub(n)
		if o == I(off.Ns) || off.Minutes && Round(o, I(60e9), HalfExpand) == I(off.Ns) {
			return n, nil
		}
	}
	if opt == OffsetReject {
		return Int{}, ErrOffset
	}
	return z.disambiguate(ns, dt, dis)
}
