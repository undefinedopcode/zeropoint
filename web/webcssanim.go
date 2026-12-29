package web

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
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
	id int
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
	Fresh bool     `json:"fresh"` // it waits for a frame, to start or to pause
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
		s.Gone = !shown || a.absent || c.id != a.id || !slicesContains(em.anims, a)
		s.Rev, s.Play, s.Pause = a.rev, a.plays, a.a.Paused
		if p, doc := z.timelineFor(m, c.n, a); !doc {
			s.Rev = a.rev
			if s.TL = -1; p != nil {
				s.TL = m.tell(p)
				s.Fresh = a.fresh && p.on
			}
			switch {
			case p == nil:
				s.Hold = f(0)
			case a.hold != nil:
				s.Hold = f(*a.hold)
			default:
				s.Start = f(0) // (where its range starts)
			}
		} else if s.Fresh = a.fresh; a.fresh && a.paused.IsZero() {
			s.Hold = f(float64(a.at.Microseconds()) / 1000)
		} else if a.paused.IsZero() || a.going {
			s.Start = f(z.timelineAt(a.start))
		} else {
			s.Hold = f(float64(a.paused.Sub(a.start).Microseconds()) / 1000)
		}
	} else {
		tr := c.tr
		s.Done = tr.done
		s.Gone = !tr.done && (!shown || em.trans[tr.prop] != tr)
		if s.Rev, s.Fresh = tr.rev, tr.fresh; tr.fresh {
			s.Hold = f(0)
		} else {
			s.Start = f(z.timelineAt(tr.start))
		}
	}
	return s
}

// motionOrder is where the elements of d, and the pseudo-elements that
// move, come in the order their animations are given and told of.
func (z *Zero) motionOrder(d *zeroDoc) map[*dom.Node]int {
	m := d.motion
	order := map[*dom.Node]int{}
	d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		order[n] = len(order) * 1000
		if p := dom.Inner(n); p != nil {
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
	return order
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
	order := z.motionOrder(d)
	var els []*dom.Node
	for n := range m.els {
		if _, in := order[n]; in && !dom.IsDetailsContent(n) { // (that's its element's own, as in Chrome)
			els = append(els, n)
		}
	}
	sort.Slice(els, func(i, j int) bool { return order[els[i]] < order[els[j]] })
	add := func(c *cssAnim) {
		if t, in := z.cssAnimInfo(m, c); !in.Gone {
			ns, infos = append(ns, t), append(infos, in)
		}
	}
	var trs []*cssAnim
	for _, n := range els {
		for _, p := range slices.Sorted(maps.Keys(m.els[n].trans)) {
			tr := m.els[n].trans[p]
			tr.prop = p
			trs = append(trs, &cssAnim{n: n, tr: tr})
		}
	}
	// (those started together first)
	slices.SortStableFunc(trs, func(a, b *cssAnim) int { return a.tr.gen - b.tr.gen })
	for _, c := range trs {
		add(c)
	}
	for _, n := range els {
		for _, a := range m.els[n].anims {
			if _, ok := m.st.Keyframes[a.a.Name]; ok && !a.absent {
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
	c.id = *id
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
	b, _ := json.Marshal(s)
	return string(b)
}

// cssAnimForget: the scripts have no more to ask of animation id.
func (z *Zero) cssAnimForget(d *zeroDoc, id int) {
	if d != nil && d.motion != nil {
		delete(d.motion.given, id)
	}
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
	if a := c.a; a != nil {
		at := z.animLocal(a)
		a.ctl = sa
		if sa.off || sa.spec.TL == 0 && sa.spec.Start == nil && sa.spec.Hold == nil {
			z.cancelAnimAt(d.motion, c.n, a, at)
		}
	} else if tr := c.tr; tr != nil {
		tr.local = z.transLocal(tr, z.clock())
		if tr.ctl = sa; sa.off || sa.spec.Start == nil && sa.spec.Hold == nil {
			z.transitionIdle(d.motion, c.n, tr)
		}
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

// cssAnimFrames are animation id's keyframes; bare, only those its
// @keyframes rule has, not the ends that are the element's own values.
func (z *Zero) cssAnimFrames(d *zeroDoc, id int, bare bool) []cssKeyframe {
	if d == nil || d.motion == nil || d.motion.given[id] == nil {
		return nil
	}
	m := d.motion
	c := m.given[id]
	value := func(s *style.Style, p string) string {
		if strings.HasPrefix(p, "--") {
			v, _ := s.Custom.Get(p)
			return css.Serialize(css.TrimWS(v))
		}
		return style.KeyframeValue(s, p)
	}
	if tr := c.tr; tr != nil {
		return []cssKeyframe{{0, "", "linear", "auto", map[string]string{tr.prop: value(tr.from, tr.prop)}},
			{1, "", "linear", "auto", map[string]string{tr.prop: value(tr.to, tr.prop)}}}
	}
	a, cur := c.a, style.Of(c.n)
	var base *style.Style
	if em := m.els[c.n]; em != nil {
		base = em.base
	} else if cur != nil {
		base = cur.Style
	}
	if base == nil || !m.framesFor(c.n, a) {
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
		st, k := base, key{off, rng, a.a.Ease.String(), "auto"}
		if frame < 0 && at[k] != nil {
			// (it goes into the rule's own there, if that's eased alike)
			at[k].Props[p] = value(st, p)
			return
		}
		if frame >= 0 {
			st = m.keyframe(c.n, a, frame)
			if e := a.frames.Ease[frame]; e != nil {
				k.ease = e.String()
			}
			if c := a.frames.Comp[frame]; c != nil {
				k.comp = c.String()
			}
		} else {
			k.comp = "replace"
			frame = len(a.frames.Offsets) // (after the rule's own there)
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
		if p != "" {
			f.Props[p] = value(st, p)
		}
	}
	any := false
	for i, props := range a.frames.Props {
		any = any || len(props) > 0
		if !slices.ContainsFunc(props, func(p string) bool { return !strings.HasPrefix(p, "--") }) {
			// (one that sets nothing, but a timing function perhaps, or
			// custom properties, which aren't given)
			for _, off := range a.frames.Offsets[i] {
				add("", off, "", i)
			}
			for _, o := range a.frames.Named[i] {
				add("", o.At, o.Range, i)
			}
		}
	}
	if !any {
		return nil
	}
	// (the rule's own first, for the ends to go into)
	for _, own := range []bool{true, false} {
		for p, pts := range a.tracks {
			for _, pt := range pts {
				if !strings.HasPrefix(p, "--") && own == (pt.frame >= 0) && (own && !a.frames.HasNamed || !own && !bare) {
					add(p, pt.off, "", pt.frame)
				}
			}
		}
	}
	if a.frames.HasNamed {
		for i, props := range a.frames.Props {
			for _, p := range props {
				if strings.HasPrefix(p, "--") {
					continue
				}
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
