package smil

import (
	"cmp"
	"math"
	"slices"
)

// An Anim is one animation element's timing.
type Anim struct {
	Begin, End []Cond
	HasEnd     bool // it has an end attribute, whatever's in it
	// Dur is the simple duration, RepeatDur how long it repeats for (both
	// Indefinite if not said), Count how many times (0: not said).
	Dur, RepeatDur, Count float64
	Min, Max              float64 // of the active duration
	Restart               Restart
	Freeze                bool

	Key any // the caller's

	begins, ends []inst
	cur, last    *interval
	started      bool
	iter         float64 // the iteration last told of
}

type Restart uint8

const (
	Always Restart = iota
	WhenNotActive
	Never
)

type interval struct{ b, e float64 }

// inst is a time it's to begin or end at: at, or an interval's of another.
type inst struct {
	at     float64
	of     *interval
	end    bool
	listed bool // an attribute's own (a rewind keeps it)
}

func (i inst) t() float64 {
	switch {
	case i.of == nil:
		return i.at
	case i.end && Finite(i.of.e):
		return i.of.e + i.at
	case i.end:
		return i.of.e
	}
	return i.of.b + i.at
}

// An Event is something that happened to an animation: "beginEvent",
// "endEvent" or "repeatEvent" (of iteration N), at time T.
type Event struct {
	Anim *Anim
	Name string
	N    int
	T    float64
}

// A Timeline is a document's (an outermost <svg>'s) animations.
type Timeline struct {
	Now   float64
	Anims []*Anim
	// Base finds the animation an id in one's begin or end names.
	Base func(from *Anim, id string) *Anim

	events []Event
	depth  int
}

// stepsMax is how many begins and ends one step takes at most: ones that
// start each other could go on for ever.
const stepsMax = 10000

// Add puts a in (or in again, its attributes changed), as of now.
func (tl *Timeline) Add(a *Anim) {
	if !slices.Contains(tl.Anims, a) {
		tl.Anims = append(tl.Anims, a)
	}
	tl.arm(a)
	// Those that wait for it, and those it waits for.
	for _, x := range tl.Anims {
		if x != a && x.cur != nil {
			tl.tellOne(x, x.cur, a)
		}
	}
	tl.resolveFirst(a)
}

// Remove takes a out.
func (tl *Timeline) Remove(a *Anim) {
	if i := slices.Index(tl.Anims, a); i >= 0 {
		tl.Anims = slices.Delete(tl.Anims, i, i+1)
	}
	if a.cur != nil && !a.started {
		tl.forget(a.cur)
	}
	a.cur, a.last, a.started = nil, nil, false
}

// arm gives a its attributes' own times, and drops all others.
func (tl *Timeline) arm(a *Anim) {
	if a.cur != nil {
		tl.forget(a.cur)
	}
	a.cur, a.last, a.started, a.iter = nil, nil, false, 0
	list := func(cs []Cond) (out []inst) {
		for _, c := range cs {
			switch c.Kind {
			case AtOffset:
				out = append(out, inst{at: c.Offset, listed: true})
			case AtIndefinite:
				out = append(out, inst{at: Indefinite, listed: true})
			}
		}
		return out
	}
	a.begins, a.ends = list(a.Begin), list(a.End)
}

// tell gives a's new interval to those that begin or end by it.
func (tl *Timeline) tell(a *Anim) {
	if tl.depth > 32 {
		return // (they go round in a circle)
	}
	tl.depth++
	defer func() { tl.depth-- }()
	for _, x := range slices.Clone(tl.Anims) {
		if tl.tellOne(a, a.cur, x) && x != a {
			tl.changed(x)
		}
	}
}

func (tl *Timeline) tellOne(a *Anim, iv *interval, x *Anim) bool {
	if tl.Base == nil || iv == nil {
		return false
	}
	any := false
	add := func(cs []Cond, to *[]inst) {
		for _, c := range cs {
			if c.Kind != AtSync || tl.Base(x, c.Base) != a {
				continue
			}
			in := inst{at: c.Offset, of: iv, end: c.Event == "end"}
			if !slices.Contains(*to, in) {
				*to = append(*to, in)
				any = true
			}
		}
	}
	add(x.Begin, &x.begins)
	add(x.End, &x.ends)
	return any
}

// forget takes back the times an interval that won't be gave.
func (tl *Timeline) forget(iv *interval) {
	for _, x := range tl.Anims {
		gone := func(i inst) bool { return i.of == iv }
		n := len(x.begins) + len(x.ends)
		x.begins, x.ends = slices.DeleteFunc(x.begins, gone), slices.DeleteFunc(x.ends, gone)
		if n != len(x.begins)+len(x.ends) && x.cur != nil && x.cur != iv && !x.started && tl.depth < 32 {
			tl.depth++
			tl.resolveNext(x)
			tl.depth--
		}
	}
}

// moved sees to those an interval whose end changed gave times to.
func (tl *Timeline) moved(iv *interval) {
	if tl.depth > 32 {
		return
	}
	tl.depth++
	defer func() { tl.depth-- }()
	for _, x := range slices.Clone(tl.Anims) {
		if x.cur != iv && (slices.ContainsFunc(x.begins, func(i inst) bool { return i.of == iv }) ||
			slices.ContainsFunc(x.ends, func(i inst) bool { return i.of == iv })) {
			tl.changed(x)
		}
	}
}

// BeginAt and EndAt add a time a script or an event gave.
func (tl *Timeline) BeginAt(a *Anim, t float64) {
	if a.started && (a.Restart == Never || a.Restart == WhenNotActive && t < a.cur.e) || a.Restart == Never && a.last != nil {
		return
	}
	a.begins = append(a.begins, inst{at: t})
	tl.changed(a)
}

func (tl *Timeline) EndAt(a *Anim, t float64) {
	a.ends = append(a.ends, inst{at: t})
	tl.changed(a)
}

// changed works a's interval out again, its times having changed.
func (tl *Timeline) changed(a *Anim) {
	if !a.started {
		if a.last == nil {
			tl.resolveFirst(a)
		} else {
			tl.resolveNext(a)
		}
		return
	}
	if e := a.endOf(a.cur.b, a.cur.b, false); e != a.cur.e {
		a.cur.e = max(e, min(tl.Now, a.cur.e))
		tl.moved(a.cur)
	}
}

// next is the first of list at t or after (after: after it).
func next(list []inst, t float64, after bool) float64 {
	best := Unresolved
	for _, i := range list {
		if v := i.t(); v < best && (v > t || !after && v == t) {
			best = v
		}
	}
	return best
}

// activeEnd is when an interval begun at b ends, its end said to be e.
func (a *Anim) activeEnd(b, e float64) float64 {
	d := a.repeating()
	if Finite(e) {
		d = min(d, e-b)
	}
	if a.Min <= a.Max {
		d = min(a.Max, max(a.Min, d))
	}
	if !Finite(d) {
		return Indefinite
	}
	return b + d
}

// repeating is how long it goes on for, repeats and all.
func (a *Anim) repeating() float64 {
	d := a.Dur
	if a.Count > 0 && Finite(a.Dur) {
		if d = a.Dur * a.Count; !Finite(a.Count) {
			d = Indefinite
		}
	} else if a.Count > 0 || Finite(a.RepeatDur) {
		d = Indefinite
	}
	if Finite(a.RepeatDur) {
		d = min(d, a.RepeatDur)
	}
	return min(d, Indefinite)
}

// endOf is the end of an interval begun at b (Unresolved: there's none),
// by the end times from t on.
func (a *Anim) endOf(b, t float64, after bool) float64 {
	e := Unresolved
	if a.HasEnd && len(a.End) > 0 || len(a.ends) > 0 {
		e = next(a.ends, max(b, t), after)
		if e == Unresolved && len(a.ends) > 0 && a.HasEnd && !slices.ContainsFunc(a.End, func(c Cond) bool { return c.Kind == AtEvent || c.Kind == AtSync }) {
			return Unresolved
		}
	}
	end := a.activeEnd(b, e)
	if a.Restart == Always {
		if n := next(a.begins, b, true); n < end {
			end = n
		}
	}
	return end
}

func (a *Anim) resolve(from float64, first, after bool) *interval {
	for range 4*len(a.begins) + 16 {
		b := next(a.begins, from, after)
		if !Finite(b) {
			return nil
		}
		e := a.endOf(b, b, after && a.last != nil && a.last.e == b && a.last.b == b)
		if e == Unresolved {
			return nil
		}
		if !first || e > 0 || b == 0 && e == 0 {
			return &interval{b, e}
		}
		from, after = e, e == b
	}
	return nil
}

func (tl *Timeline) resolveFirst(a *Anim) { tl.put(a, a.resolve(math.Inf(-1), true, false)) }

func (tl *Timeline) resolveNext(a *Anim) {
	if a.Restart == Never && a.last != nil {
		tl.put(a, nil)
		return
	}
	from, after := math.Inf(-1), false
	if a.last != nil {
		from, after = a.last.e, a.last.b == a.last.e
	}
	tl.put(a, a.resolve(from, a.last == nil, after))
}

// put makes iv a's interval, to begin.
func (tl *Timeline) put(a *Anim, iv *interval) {
	switch old := a.cur; {
	case old == nil && iv == nil:
		return
	case old != nil && iv != nil && old.b == iv.b:
		if old.e != iv.e {
			old.e = iv.e
			tl.moved(old)
		}
		return
	case old != nil:
		a.cur = nil
		tl.forget(old)
	}
	if a.cur = iv; iv != nil {
		tl.tell(a)
	}
}

// due is when a next begins or ends.
func (a *Anim) due() float64 {
	switch {
	case a.cur == nil:
		return Unresolved
	case !a.started:
		return a.cur.b
	}
	return a.cur.e
}

// Step moves the time on to t, and gives what happened, in order.
func (tl *Timeline) Step(t float64) []Event {
	t = max(t, tl.Now)
	for range stepsMax {
		var a *Anim
		for _, x := range tl.Anims {
			// (at one time, what ends does before others begin)
			if a == nil || x.due() < a.due() || x.due() == a.due() && x.started && !a.started {
				a = x
			}
		}
		if a == nil || !(a.due() <= t) || !Finite(a.due()) {
			break
		}
		at := a.due()
		tl.Now = max(tl.Now, at)
		if !a.started {
			a.started, a.iter = true, 0
			tl.happened(a, "beginEvent", 0, at)
			continue
		}
		a.last, a.cur, a.started = a.cur, nil, false
		tl.happened(a, "endEvent", 0, at)
		tl.resolveNext(a)
	}
	tl.Now = t
	for _, a := range tl.Anims {
		if !a.started {
			continue
		}
		if s := a.At(t); s.Iter != a.iter {
			a.iter = s.Iter
			tl.happened(a, "repeatEvent", int(s.Iter), t)
		}
	}
	out := tl.events
	tl.events = nil
	slices.SortStableFunc(out, func(a, b Event) int { return cmp.Compare(a.T, b.T) })
	return out
}

func (tl *Timeline) happened(a *Anim, name string, n int, t float64) {
	tl.events = append(tl.events, Event{a, name, n, t})
}

// Seek sets the time. Going back starts all over: what scripts and events
// had begun or ended is forgotten. What's told is what's different from
// before, not all that happened between.
func (tl *Timeline) Seek(t float64) []Event {
	was := map[*Anim]float64{}
	for _, a := range tl.Anims {
		if a.started {
			was[a] = a.cur.b
		}
	}
	if t < tl.Now {
		for _, a := range tl.Anims {
			tl.arm(a)
		}
		tl.Now, tl.events = 0, nil
		for _, a := range tl.Anims {
			tl.resolveFirst(a)
		}
	}
	tl.Step(t)
	var out []Event
	for _, a := range tl.Anims {
		b, ran := was[a]
		same := a.started && ran && a.cur.b == b
		if ran && !same {
			out = append(out, Event{a, "endEvent", 0, t})
		}
		if a.started && !same {
			out = append(out, Event{a, "beginEvent", 0, a.cur.b})
		}
	}
	return out
}

// State is how far along an animation is: On if it has an effect (being
// active, or frozen), Pos in its simple duration (0 to 1), in iteration
// Iter, begun at Begin.
type State struct {
	On, Active bool
	Pos, Iter  float64
	Begin      float64
}

// At is a's state at t, the time it was last stepped to.
func (a *Anim) At(t float64) State {
	iv, active := a.cur, a.started
	if !active {
		if iv = a.last; iv == nil || !a.Freeze {
			return State{}
		}
	}
	s := State{On: true, Active: active, Begin: iv.b}
	if !active {
		t = iv.e
	}
	at, whole := t-iv.b, a.repeating()
	if at >= whole {
		if at > whole && !a.Freeze {
			return State{} // (kept going by its min, with nothing to show)
		}
		at, active = whole, false
	}
	if !Finite(a.Dur) || a.Dur <= 0 {
		return s
	}
	n := at / a.Dur
	if s.Iter = math.Floor(n); true {
		s.Pos = (at - s.Iter*a.Dur) / a.Dur
	}
	if s.Pos = min(1, max(0, s.Pos)); !active && s.Iter > 0 && s.Pos < 1e-9 {
		s.Iter, s.Pos = s.Iter-1, 1
	}
	return s
}

// Start is when a's interval (being, or to come) begins.
func (a *Anim) Start() (float64, bool) {
	if a.cur == nil {
		return 0, false
	}
	return a.cur.b, true
}

// Next is when something next changes: now, if any animation runs.
func (tl *Timeline) Next() float64 {
	t := Unresolved
	for _, a := range tl.Anims {
		if a.started && Finite(a.Dur) {
			return tl.Now
		}
		t = min(t, a.due())
	}
	return t
}

// Active says whether a runs.
func (a *Anim) Active() bool { return a.started }
