package webaudio

import (
	"errors"
	"math"
	"sort"
)

// Param is an AudioParam: a value (its intrinsic value, moved along by
// its automation events) plus what's connected to it, each sample (a-
// rate) or each quantum (k-rate), clamped to its nominal range.
type Param struct {
	Name      string
	owner     *Node
	g         *Graph
	Default   float32
	Min, Max  float32
	ARate     bool
	FixedRate bool // (its rate can't change)
	intrinsic float32
	current   float32
	events    []*pevent
	inputs    []conn
	pass      int64
	Vals      [Quantum]float32 // its values this quantum
	Const     bool             // (they're all Vals[0])
}

// Automation event kinds.
const (
	evSet = iota
	evLinear
	evExp
	evTarget
	evCurve
)

type pevent struct {
	kind  int
	t     float64 // its time (a ramp's: its end)
	v     float64 // its value (a target's: its target)
	tau   float64 // (a target's time constant)
	dur   float64 // (a curve's duration)
	curve []float32
	// a ramp with no event before it starts when it was scheduled, from
	// the value then
	t0, v0 float64
	// a target's value when it starts, once known
	start    float64
	hasStart bool
}

// Current is the param's value as the script side sees it: as of the
// last quantum rendered.
func (p *Param) Current() float32 { return p.current }

// SetValue is the value setter: the intrinsic value, and an event at the
// current time.
func (p *Param) SetValue(v float32) error {
	if err := p.insert(&pevent{kind: evSet, t: p.now(), v: float64(v)}); err != nil {
		return err
	}
	p.intrinsic = v
	p.current = min(max(v, p.Min), p.Max) // (what it'll be, clamped)
	return nil
}

func (p *Param) now() float64 { return float64(p.g.Frame) / p.g.Rate }

// ErrOverlap is a curve overlapping another event (or one overlapping a
// curve): NotSupportedError.
var ErrOverlap = errors.New("overlaps a curve")

func (p *Param) insert(e *pevent) error {
	// (a time past is now)
	e.t = max(e.t, p.now())
	// (no event may fall within a curve, nor a curve over events)
	for _, x := range p.events {
		if x.kind == evCurve && e.t >= x.t && e.t < x.t+x.dur {
			return ErrOverlap
		}
		if e.kind == evCurve && x.t > e.t && x.t < e.t+e.dur {
			return ErrOverlap
		}
		if e.kind == evCurve && x.kind == evCurve && x.t == e.t {
			return ErrOverlap
		}
	}
	// (after any at the same time)
	i := sort.Search(len(p.events), func(i int) bool { return p.events[i].t > e.t })
	p.events = append(p.events, nil)
	copy(p.events[i+1:], p.events[i:])
	p.events[i] = e
	p.invalidate(i)
	return nil
}

func (p *Param) invalidate(from int) {
	for _, e := range p.events[from:] {
		e.hasStart = false
	}
}

// SetValueAtTime and the rest are the automation methods (times in
// seconds; their arguments checked by the script side).
func (p *Param) SetValueAtTime(v, t float64) error {
	return p.insert(&pevent{kind: evSet, t: t, v: v})
}
func (p *Param) LinearRampToValueAtTime(v, t float64) error {
	return p.insert(&pevent{kind: evLinear, t: t, v: v, t0: p.now(), v0: float64(p.current)})
}
func (p *Param) ExponentialRampToValueAtTime(v, t float64) error {
	return p.insert(&pevent{kind: evExp, t: t, v: v, t0: p.now(), v0: float64(p.current)})
}
func (p *Param) SetTargetAtTime(v, t, tau float64) error {
	return p.insert(&pevent{kind: evTarget, t: t, v: v, tau: tau})
}
func (p *Param) SetValueCurveAtTime(curve []float32, t, dur float64) error {
	return p.insert(&pevent{kind: evCurve, t: t, dur: dur, curve: curve})
}

// CancelScheduledValues removes the events at or after t, and a curve
// still going then.
func (p *Param) CancelScheduledValues(t float64) {
	keep := p.events[:0]
	for _, e := range p.events {
		if e.t < t && !(e.kind == evCurve && e.t+e.dur > t) {
			keep = append(keep, e)
		}
	}
	p.events = keep
}

// CancelAndHoldAtTime removes the events after t, holding the value
// they'd have had at t.
func (p *Param) CancelAndHoldAtTime(t float64) {
	v := p.valueAt(t)
	i := sort.Search(len(p.events), func(i int) bool { return p.events[i].t > t })
	var next *pevent
	if i < len(p.events) {
		next = p.events[i]
	}
	keep := p.events[:i]
	var prev *pevent
	if i > 0 {
		prev = keep[i-1]
	}
	switch {
	case next != nil && (next.kind == evLinear || next.kind == evExp):
		// (the ramp in progress ends at t, where it was)
		r := *next
		r.t, r.v = t, v
		keep = append(keep, &r)
	case prev != nil && prev.kind == evCurve && t < prev.t+prev.dur:
		// (the curve's cut short)
		c := *prev
		n := len(c.curve)
		k := int(math.Floor(float64(n-1) * (t - c.t) / c.dur))
		vals := append([]float32(nil), c.curve[:k+1]...)
		vals = append(vals, float32(v))
		c.curve, c.dur = vals, t-c.t
		keep[i-1] = &c
	case prev != nil && prev.kind == evTarget:
		keep = append(keep, &pevent{kind: evSet, t: t, v: v})
	}
	p.events = keep
}

// startOf is the value at e's time from the events before it (index i).
func (p *Param) startOf(i int) float64 {
	e := p.events[i]
	if !e.hasStart {
		e.start = p.eval(i-1, e.t, nil)
		e.hasStart = true
	}
	return e.start
}

// endOf is event i's time and value once it's done (a ramp's next
// event starts from there).
func (p *Param) endOf(i int) (float64, float64) {
	e := p.events[i]
	switch e.kind {
	case evCurve:
		return e.t + e.dur, float64(e.curve[len(e.curve)-1])
	case evTarget:
		return e.t, p.startOf(i)
	}
	return e.t, e.v
}

// eval is the value at t with event i the last at or before t (-1: none)
// and next the one after, if any.
func (p *Param) eval(i int, t float64, next *pevent) float64 {
	if next != nil && (next.kind == evLinear || next.kind == evExp) {
		t0, v0 := next.t0, next.v0
		if i >= 0 {
			t0, v0 = p.endOf(i)
		}
		t1, v1 := next.t, next.v
		if t1 <= t0 || t >= t1 {
			return v1
		}
		if t < t0 {
			return v0
		}
		f := (t - t0) / (t1 - t0)
		if next.kind == evLinear {
			return v0 + (v1-v0)*f
		}
		if v0 == 0 || v0*v1 < 0 {
			return v0
		}
		return v0 * math.Pow(v1/v0, f)
	}
	if i < 0 {
		return float64(p.intrinsic)
	}
	e := p.events[i]
	switch e.kind {
	case evTarget:
		if e.tau == 0 {
			return e.v
		}
		s := p.startOf(i)
		return e.v + (s-e.v)*math.Exp(-(t-e.t)/e.tau)
	case evCurve:
		n := len(e.curve)
		if t >= e.t+e.dur {
			return float64(e.curve[n-1])
		}
		k := float64(n-1) * (t - e.t) / e.dur
		k0 := int(k)
		if k0 >= n-1 {
			return float64(e.curve[n-1])
		}
		a, b := float64(e.curve[k0]), float64(e.curve[k0+1])
		return a + (b-a)*(k-float64(k0))
	}
	return e.v
}

// valueAt is the automation's value at t.
func (p *Param) valueAt(t float64) float64 {
	j := sort.Search(len(p.events), func(i int) bool { return p.events[i].t > t })
	var next *pevent
	if j < len(p.events) {
		next = p.events[j]
	}
	return p.eval(j-1, t, next)
}

// render computes the param's values for the quantum at frame t.
func (p *Param) render(pass, t int64) {
	if p.pass == pass {
		return
	}
	p.pass = pass
	p.prune(t)
	rate := p.g.Rate
	n := Quantum
	if !p.ARate {
		n = 1
	}
	if len(p.events) == 0 {
		for i := range n {
			p.Vals[i] = p.intrinsic
		}
	} else {
		j := 0
		for i := range n {
			tt := float64(t+int64(i)) / rate
			for j < len(p.events) && p.events[j].t <= tt {
				j++
			}
			var next *pevent
			if j < len(p.events) {
				next = p.events[j]
			}
			p.Vals[i] = float32(p.eval(j-1, tt, next))
		}
	}
	if len(p.inputs) > 0 {
		in := newBus(1)
		for _, c := range p.inputs {
			o := c.from.pull(pass, t)
			if o == nil || c.out >= len(o) || o[c.out] == nil {
				continue
			}
			MixInto(in, o[c.out], Speakers)
		}
		for i := range n {
			p.Vals[i] += in[0][i]
		}
	}
	for i := range n {
		v := p.Vals[i]
		if v < p.Min {
			v = p.Min
		} else if v > p.Max {
			v = p.Max
		} else if v != v {
			v = p.Default
		}
		p.Vals[i] = v
	}
	if !p.ARate {
		for i := 1; i < Quantum; i++ {
			p.Vals[i] = p.Vals[0]
		}
	}
	p.Const = !p.ARate
	if p.ARate {
		p.Const = true
		for i := 1; i < Quantum; i++ {
			if p.Vals[i] != p.Vals[0] {
				p.Const = false
				break
			}
		}
	}
	p.current = p.Vals[0]
}

// prune drops events wholly in the past that no later one depends on:
// one whose next event's time has passed (a target's start is kept
// with it first).
func (p *Param) prune(t int64) {
	now := float64(t) / p.g.Rate
	for len(p.events) > 1 && p.events[1].t < now && p.events[1].kind != evCurve || len(p.events) > 1 && p.events[1].kind == evCurve && p.events[1].t+p.events[1].dur < now {
		if p.events[1].kind == evTarget {
			p.startOf(1)
		}
		p.events = p.events[1:]
	}
}
