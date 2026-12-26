package web

import (
	"encoding/json"
	"math"
	"sort"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// CSS animations and transitions as scripts see them: getAnimations'
// CSSAnimation and CSSTransition objects (zscript_anim.js). The engine
// makes and steps them (zeromotion.go), and an object only reads how one
// goes, until a script changes it (pauses it, seeks it, gives it other
// timing): from then on it goes as the object says (its ctl), as a
// script's own animation does.

// cssAnim is an animation or a transition a script has been given.
type cssAnim struct {
	n  *dom.Node
	a  *anim
	tr *transition
}

// cssAnimInfo is what a script's object is made of.
type cssAnimInfo struct {
	ID     int           `json:"id"`
	Name   string        `json:"name"` // animation-name, or the property
	Trans  bool          `json:"trans"`
	Pseudo string        `json:"pseudo,omitempty"`
	Timing cssAnimTiming `json:"timing"`
	cssAnimState
}

type cssAnimTiming struct {
	Delay      float64 `json:"delay"`
	Duration   float64 `json:"duration"`
	Iterations float64 `json:"iterations"` // < 0: for ever
	Direction  string  `json:"direction"`
	Fill       string  `json:"fill"`
	Easing     string  `json:"easing"`
	Comp       string  `json:"composite,omitempty"`
	Auto       bool    `json:"auto,omitempty"`
	RangeStart string  `json:"rangeStart,omitempty"`
	RangeEnd   string  `json:"rangeEnd,omitempty"`
}

// cssAnimState is how one goes: on the document's timeline, in ms.
type cssAnimState struct {
	Rev   int      `json:"rev"`   // it's changed when this has
	Gone  bool     `json:"gone"`  // it was cancelled (its name taken away, its element not shown)
	Done  bool     `json:"done"`  // a transition that ended
	Start *float64 `json:"start"` // its start time
	Hold  *float64 `json:"hold"`  // its time, paused
	Play  int      `json:"play"`  // how often animation-play-state changed
	Pause bool     `json:"pause"` // and what it is
	// TL is the scroll or view timeline it goes by (0: the document's,
	// -1: none).
	TL int `json:"tl,omitempty"`
}

// timelineAt is t on the document's timeline.
func (z *Zero) timelineAt(t time.Time) float64 {
	return float64(t.Sub(z.scriptStart).Microseconds()) / 1000
}

func (z *Zero) cssState(m *motion, c *cssAnim) cssAnimState {
	var s cssAnimState
	f := func(v float64) *float64 { return &v }
	em := m.els[c.n]
	cur := style.Of(c.n)
	shown := em != nil && cur != nil && (cur.Display.Kind != style.DisplayNone || em.base != nil && em.base.Display.Kind != style.DisplayNone) && c.n.Parent != nil && !hiddenAbove(c.n)
	if a := c.a; a != nil {
		s.Gone = !shown || !slicesContains(em.anims, a)
		s.Rev, s.Play, s.Pause = a.rev, a.plays, a.a.Paused
		if p, doc := z.timelineFor(m, c.n, a); !doc {
			s.Rev = a.rev
			if s.TL = -1; p != nil {
				s.TL = m.tell(p)
			}
			switch {
			case p == nil:
				s.Hold = f(0)
			case a.hold != nil:
				s.Hold = f(*a.hold)
			default:
				s.Start = f(0) // (where its range starts)
			}
		} else if a.paused.IsZero() {
			s.Start = f(z.timelineAt(a.start))
		} else {
			s.Hold = f(float64(a.paused.Sub(a.start).Microseconds()) / 1000)
		}
	} else {
		tr := c.tr
		s.Done = tr.done
		s.Gone = !tr.done && (!shown || em.trans[tr.prop] != tr)
		s.Start = f(z.timelineAt(tr.start))
	}
	return s
}

// cssAnims are d's CSS animations and transitions, with their elements:
// transitions first, each kind in the document's order.
func (z *Zero) cssAnims(d *zeroDoc) (ns []*dom.Node, infos []cssAnimInfo) {
	if d == nil {
		return nil, nil
	}
	if d == z.cur {
		z.scriptStyled()
	}
	m := d.motion
	if m == nil || len(m.els) == 0 {
		return nil, nil
	}
	order := map[*dom.Node]int{}
	d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		order[n] = len(order) * 1000
		if p := dom.Picker(n); p != nil {
			order[p] = order[n] + 500
		}
		return true
	})
	k := 0
	z.vtNodes(func(n *dom.Node) { k++; order[n] = order[n.Pseudo.Of] + k })
	for of, g := range m.gen {
		for i, n := range g {
			if at, in := order[of]; in && n != nil {
				order[n] = at + i + 1
			}
		}
	}
	var els []*dom.Node
	for n := range m.els {
		if _, in := order[n]; in {
			els = append(els, n)
		}
	}
	sort.Slice(els, func(i, j int) bool { return order[els[i]] < order[els[j]] })
	add := func(c *cssAnim) {
		if t, in := z.cssAnimInfo(m, c); !in.Gone {
			ns, infos = append(ns, t), append(infos, in)
		}
	}
	for _, n := range els {
		var ps []string
		for p := range m.els[n].trans {
			ps = append(ps, p)
		}
		sort.Strings(ps)
		for _, p := range ps {
			tr := m.els[n].trans[p]
			tr.prop = p
			add(&cssAnim{n: n, tr: tr})
		}
	}
	for _, n := range els {
		for _, a := range m.els[n].anims {
			if _, ok := m.st.Keyframes[a.a.Name]; ok {
				add(&cssAnim{n: n, a: a})
			}
		}
	}
	return ns, infos
}

// cssAnimInfo is c as a script's object is made of, and its element (a
// pseudo-element's originating one). One that isn't gone is known by its
// id from here on.
func (z *Zero) cssAnimInfo(m *motion, c *cssAnim) (*dom.Node, cssAnimInfo) {
	var in cssAnimInfo
	var id *int
	if a := c.a; a != nil {
		id, in.Name, in.Timing = &a.id, a.a.Name, timingOf(a.a)
	} else {
		tr := c.tr
		id, in.Name, in.Trans = &tr.id, tr.prop, true
		in.Timing = cssAnimTiming{Delay: tr.t.Delay * 1000, Duration: tr.t.Duration * 1000, Iterations: 1,
			Direction: "normal", Fill: "backwards", Easing: tr.t.Ease.String()}
	}
	if *id == 0 {
		m.lastID++
		*id = m.lastID
	}
	in.ID, in.cssAnimState = *id, z.cssState(m, c)
	n := c.n
	if n.Pseudo != nil {
		n, in.Pseudo = n.Pseudo.Of, n.Pseudo.Selector()
	}
	if !in.Gone {
		if m.given == nil {
			m.given = map[int]*cssAnim{}
		}
		m.given[*id] = c
	}
	return n, in
}

func timingOf(a style.Animation) cssAnimTiming {
	t := cssAnimTiming{Delay: a.Delay * 1000, Duration: a.Duration * 1000, Iterations: a.Iterations, Direction: a.Direction,
		Fill: a.Fill, Easing: "linear", Comp: a.Comp.String(), Auto: a.AutoDuration, RangeStart: a.RangeStart, RangeEnd: a.RangeEnd}
	if math.IsInf(t.Iterations, 1) {
		t.Iterations = -1
	}
	if t.Direction == "" {
		t.Direction = "normal"
	}
	if t.Fill == "" {
		t.Fill = "none"
	}
	return t
}

// cssAnimNow is how the animation a script knows as id goes, as JSON:
// "" for one that's gone altogether.
func (z *Zero) cssAnimNow(d *zeroDoc, id int) string {
	if d == nil || d.motion == nil || d.motion.given[id] == nil {
		return ""
	}
	if d == z.cur {
		z.scriptStyled()
	}
	c := d.motion.given[id]
	s := struct {
		cssAnimState
		Timing *cssAnimTiming `json:"timing"`
	}{cssAnimState: z.cssState(d.motion, c)}
	if c.a != nil {
		t := timingOf(c.a.a)
		s.Timing = &t
	}
	if s.Gone || s.Done {
		delete(d.motion.given, id)
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// cssAnimSet has animation id go as data (an animSpec, its frames only if
// a script set them) says, or, with "", not at all.
func (z *Zero) cssAnimSet(d *zeroDoc, id int, data string) {
	if d == nil || d.motion == nil {
		return
	}
	c := d.motion.given[id]
	if c == nil {
		return
	}
	sa := &scriptAnim{off: true}
	if data != "" {
		if json.Unmarshal([]byte(data), &sa.spec) != nil {
			return
		}
		sa.off = false
		sa.setEasing()
	}
	if c.a != nil {
		c.a.ctl = sa
		if sa.live(z.timelineNow()) {
			c.a.ended = false
		}
	} else {
		c.tr.ctl = sa
	}
	z.animMoved(d.motion, c.n)
}

// cssKeyframe is a keyframe as getKeyframes gives it.
type cssKeyframe struct {
	Offset float64           `json:"offset"`
	Range  string            `json:"range,omitempty"` // (Offset is through that range)
	Easing string            `json:"easing"`
	Comp   string            `json:"composite"`
	Props  map[string]string `json:"props"` // by CSS name
}

// cssAnimFrames are animation id's keyframes.
func (z *Zero) cssAnimFrames(d *zeroDoc, id int) []cssKeyframe {
	if d == nil || d.motion == nil || d.motion.given[id] == nil {
		return nil
	}
	m := d.motion
	c := m.given[id]
	value := func(s *style.Style, p string) string {
		v, _ := style.ValueIn(s, p, 0, 0, false)
		return v
	}
	if tr := c.tr; tr != nil {
		return []cssKeyframe{{0, "", "linear", "auto", map[string]string{tr.prop: value(tr.from, tr.prop)}},
			{1, "", "linear", "auto", map[string]string{tr.prop: value(tr.to, tr.prop)}}}
	}
	a, em := c.a, m.els[c.n]
	if em == nil || em.base == nil {
		return nil
	}
	if !m.framesFor(c.n, a) {
		return nil
	}
	type key struct {
		off  float64
		rng  string
		ease string
		comp string
	}
	at := map[key]*cssKeyframe{}
	place := map[*cssKeyframe]int{} // the first rule in each (the last, along a range)
	var out []*cssKeyframe
	add := func(p string, off float64, rng string, frame int) {
		st, k := em.base, key{off, rng, a.a.Ease.String(), "auto"}
		if frame >= 0 {
			st = m.keyframe(c.n, a, frame)
			if e := a.frames.Ease[frame]; e != nil {
				k.ease = e.String()
			}
			if c := a.frames.Comp[frame]; c != nil {
				k.comp = c.String()
			}
		} else if a.frames.HasNamed {
			k.comp = "replace"
		}
		f := at[k]
		if f == nil {
			f = &cssKeyframe{off, rng, k.ease, k.comp, map[string]string{}}
			at[k] = f
			out = append(out, f)
			place[f] = frame
		}
		if rng != "" {
			place[f] = max(place[f], frame)
		} else {
			place[f] = min(place[f], frame)
		}
		f.Props[p] = value(st, p)
	}
	for p, pts := range a.tracks {
		for _, pt := range pts {
			if pt.frame < 0 || !a.frames.HasNamed {
				add(p, pt.off, "", pt.frame)
			}
		}
	}
	if a.frames.HasNamed {
		for i, props := range a.frames.Props {
			for _, p := range props {
				for _, off := range a.frames.Offsets[i] {
					add(p, off, "", i)
				}
				for _, o := range a.frames.Named[i] {
					add(p, o.At, o.Range, i)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Range == "") != (b.Range == "") {
			return a.Range == ""
		}
		if a.Range != "" {
			return place[a] < place[b]
		}
		return a.Offset < b.Offset || a.Offset == b.Offset && place[a] < place[b]
	})
	fs := make([]cssKeyframe, len(out))
	for i, f := range out {
		fs[i] = *f
	}
	return fs
}

// framesFor has a's keyframes ready to step; false if there are none of
// its name.
func (m *motion) framesFor(n *dom.Node, a *anim) bool {
	if a.frames == nil {
		f, ok := m.st.FramesFor(n, a.a.Name, m.frames)
		if !ok {
			return false
		}
		a.frames, a.tracks = f, nil
	}
	if a.tracks == nil {
		a.tracks = tracks(a.frames)
	}
	return true
}

// local is a script-timed animation's own time (ms) at the timeline's
// time now, whether it has one, and whether it's moving.
func (sa *scriptAnim) local(now float64) (t float64, ok, running bool) {
	switch sp := &sa.spec; {
	case sa.off:
		return 0, false, false
	case sp.Hold != nil:
		return *sp.Hold, true, false
	case sp.Start != nil:
		return (now - *sp.Start) * sp.Rate, true, sp.Rate != 0
	}
	return 0, false, false
}

// setEasing reads the timing functions sa's spec has.
func (sa *scriptAnim) setEasing() {
	sa.ease = sa.ease[:0]
	for _, f := range sa.spec.Frames {
		e, ok := style.ParseEasing(f.Easing)
		if !ok {
			e = style.Linear
		}
		sa.ease = append(sa.ease, e)
	}
	sa.timing = style.Linear
	if e, ok := style.ParseEasing(sa.spec.Timing.Easing); ok {
		sa.timing = e
	}
}
