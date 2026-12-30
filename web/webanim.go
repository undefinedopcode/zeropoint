package web

import (
	_ "embed"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Web Animations: element.animate() and the Animation objects scripts
// make. Their timing model (playing, pausing, seeking, finishing, the
// promises and events) is the scripts' side, zscript_anim.js; it hands
// the engine each animation's keyframes and timing, and its start time,
// hold time and playback rate whenever they change (animSet). Each frame
// the engine steps them as it steps CSS animations, over the element's
// own style, above its CSS animations and transitions, in the order they
// were made.

//go:embed zscript_anim.js
var scriptAnimJS string

// scriptAnim is an animation a script made, on an element.
type scriptAnim struct {
	id     int
	off    bool // (a CSS animation's ctl: cancelled)
	spec   animSpec
	ease   []style.Easing // each keyframe's (to the next)
	timing style.Easing
	// a has its keyframes as a @keyframes rule's are kept: frames,
	// tracks and their styles; vw and vh the viewport those were made
	// in (viewport units in them change with it).
	a      anim
	vw, vh float64
}

// animSpec is what the scripts' side hands over.
type animSpec struct {
	Frames []struct {
		Offset float64 `json:"offset"`
		Range  string  `json:"range"` // (Offset is through that range of a view timeline)
		Easing string  `json:"easing"`
		CSS    string  `json:"css"`
		Comp   string  `json:"composite"` // "auto": the effect's
	} `json:"frames"`
	// Own: the frames are a script's (a CSS animation's or transition's
	// are the page's otherwise). NoEffect: it has none. Elsewhere: that is
	// on another element (stepped as a script's own animation there).
	Own       bool       `json:"own"`
	NoEffect  bool       `json:"noEffect"`
	Elsewhere bool       `json:"elsewhere"`
	Comp      string     `json:"composite"`
	Timing    animTiming `json:"timing"`
	Start     *float64   `json:"start"` // ms on the document's timeline
	Hold      *float64   `json:"hold"`  // ms of the animation's own time
	Rate      float64    `json:"rate"`
	// On a scroll or view timeline (TL, its id; 0: the document's), times
	// are in percent. Auto: it starts where its range does, whatever Start
	// says.
	TL         int    `json:"tl"`
	Auto       bool   `json:"auto"`
	RangeStart string `json:"rangeStart"`
	RangeEnd   string `json:"rangeEnd"`
}

type animTiming struct {
	Delay          float64 `json:"delay"`
	EndDelay       float64 `json:"endDelay"`
	Duration       float64 `json:"duration"`
	Auto           bool    `json:"auto"` // its duration is
	Iterations     float64 `json:"iterations"`
	Infinite       bool    `json:"infinite"`
	IterationStart float64 `json:"iterationStart"`
	Direction      string  `json:"direction"`
	Fill           string  `json:"fill"`
	Easing         string  `json:"easing"`
}

// timelineNow is d's timeline's time at the frame: ms since its time
// origin (performance.now's). It stands still between the steps of a
// frame.
func (z *Zero) timelineNow() float64 {
	if z.cur != nil && z.cur.motion != nil && !z.stepDue {
		if at := z.cur.motion.stepped; !at.IsZero() && !z.frameNow.After(at) && z.clock().Sub(at) < motionFrame {
			return z.timelineAt(at)
		}
	}
	return float64(z.clock().Sub(z.scriptStart).Microseconds()) / 1000
}

// animTarget is the node animations of n's pseudo-element (as scripts
// name it; "": of n) are stepped on, nil if the engine has none.
func (z *Zero) animTarget(n *dom.Node, pseudo string) *dom.Node {
	if n == nil || pseudo == "" {
		return n
	}
	if pseudo == "::picker(select)" {
		return dom.Picker(n)
	}
	if pseudo == "::details-content" {
		return dom.DetailsContent(n)
	}
	if slices.Contains(generatedNames[:], pseudo[2:]) {
		if z.cur == nil {
			return nil
		}
		g := z.motionOf(z.cur).genNode(n, pseudo[2:])
		if g.Style == nil {
			// (n not styled yet: genStyled gives it its style)
			gc := &style.Computed{Style: notShown}
			if c := style.Of(n); c != nil && *generatedOf(c, pseudo[2:]) != nil {
				gc.Style = *generatedOf(c, pseudo[2:])
			}
			g.Style = gc
		}
		return g
	}
	return z.vtNode(n, pseudo)
}

// animSet makes or changes n's animation id; data is an animSpec.
func (z *Zero) animSet(d *zeroDoc, n *dom.Node, pseudo string, id int, data string) {
	if n = z.animTarget(n, pseudo); n == nil || d == nil {
		return
	}
	var spec animSpec
	if json.Unmarshal([]byte(data), &spec) != nil {
		return
	}
	m := z.motionOf(d)
	if m.scripts == nil {
		m.scripts = map[*dom.Node]map[int]*scriptAnim{}
	}
	as := m.scripts[n]
	if as == nil {
		as = map[int]*scriptAnim{}
		m.scripts[n] = as
	}
	sa := as[id]
	if sa == nil {
		sa = &scriptAnim{id: id}
		as[id] = sa
	}
	if !sameFrames(sa.spec, spec) {
		sa.a = anim{} // (its frames made again)
	}
	sa.spec = spec
	sa.setEasing()
	z.animMoved(m, n)
}

// animDrop ends n's animation id: it no longer shows.
func (z *Zero) animDrop(d *zeroDoc, n *dom.Node, pseudo string, id int) {
	if n = z.animTarget(n, pseudo); n == nil || d == nil || d.motion == nil {
		return
	}
	m := d.motion
	if as := m.scripts[n]; as != nil && as[id] != nil {
		delete(as, id)
		if len(as) == 0 {
			delete(m.scripts, n)
		}
		z.animMoved(m, n)
	}
}

// animMoved has n stepped at the next frame (or a script's next read of
// its style), with its animations as they are now.
func (z *Zero) animMoved(m *motion, n *dom.Node) {
	m.moved = true
	em := m.els[n]
	if em == nil {
		c, _ := n.Style.(*style.Computed)
		if c == nil || c.Style == nil {
			return // (not styled yet: its first styling takes them in)
		}
		em = &elMotion{trans: map[string]*transition{}, base: c.Style}
		m.els[n] = em
	}
	em.held, em.last, em.settled = nil, nil, false
	z.restyled()
}

func sameFrames(a, b animSpec) bool {
	if len(a.Frames) != len(b.Frames) {
		return false
	}
	for i := range a.Frames {
		if a.Frames[i] != b.Frames[i] {
			return false
		}
	}
	return true
}

// scriptAnims are n's animations from scripts, in the order they were
// made.
func (m *motion) scriptAnims(n *dom.Node) []*scriptAnim {
	as := m.scripts[n]
	if len(as) == 0 {
		return nil
	}
	out := make([]*scriptAnim, 0, len(as))
	for _, sa := range as {
		out = append(out, sa)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// scriptFrames has sa's keyframes ready to step.
func (m *motion) scriptFrames(sa *scriptAnim) {
	a, sp := &sa.a, &sa.spec
	if a.frames == nil {
		var k css.Keyframes
		for _, f := range sp.Frames {
			kf := css.Keyframe{Offsets: []float64{f.Offset}, Decls: css.ParseDecls(f.CSS)}
			if f.Range != "" {
				kf.Offsets, kf.Named = nil, []css.NamedOffset{{Range: f.Range, At: f.Offset}}
			}
			k.Frames = append(k.Frames, kf)
		}
		a.frames, a.tracks, a.kf = m.st.Frames(k), nil, nil
	}
	if a.tracks == nil {
		a.tracks = tracks(a.frames)
	}
}

// stepScript sets s's properties sa animates to their step now; it
// reports whether it set them, and whether it's running (its time moves).
func (z *Zero) stepScript(m *motion, n *dom.Node, em *elMotion, sa *scriptAnim, s *style.Style) (applied, moving bool) {
	a := &sa.a
	m.scriptFrames(sa)
	sp, local, ok, running, edge := z.scriptLocal(m, sa)
	if !ok {
		return false, false // idle
	}
	p, ok := effectProgress(sp, sa.timing, local, edge)
	if !ok {
		return false, running
	}
	// Its keyframes' styles stand while the element's style and its
	// parent's are as they were made over.
	parent := parentStyle(n)
	if env := m.st.Env(); env.Width != sa.vw || env.Height != sa.vh {
		a.kf, sa.vw, sa.vh = nil, env.Width, env.Height
	}
	if a.kf != nil && a.kfRounds != m.st.ContainerRounds() {
		a.kf = nil
	}
	if a.kf != nil && (a.kfBase != em.base || a.kfParent != parent) &&
		!(style.SameStyle(a.kfBase, em.base) && sameParent(a, parent)) {
		a.kf = nil
	}
	if a.kf == nil {
		a.kf = make([]*style.Style, len(a.frames.Offsets))
		a.kfBase, a.kfParent, a.kfRounds = em.base, parent, m.st.ContainerRounds()
	}
	m.stepTracks(n, a, s, p, func(i int) *style.Easing {
		if i >= 0 && i < len(sa.ease) {
			return &sa.ease[i]
		}
		return &style.Linear
	}, func(i int) style.Composite {
		if i < len(sp.Frames) && sp.Frames[i].Comp != "" && sp.Frames[i].Comp != "auto" {
			return style.CompositeOf(sp.Frames[i].Comp)
		}
		return style.CompositeOf(sp.Comp)
	})
	return true, running
}

// effectProgress is the progress (eased, through the iteration as its
// direction goes) of an animation timed as sp says, at its time local
// (ms); false where it has no effect (outside its active interval, not
// filling). edge: its timeline is at an end, where what it comes to at its
// own ends shows.
func effectProgress(sp *animSpec, ease style.Easing, local float64, edge bool) (float64, bool) {
	t := &sp.Timing
	iters := t.Iterations
	if t.Infinite {
		iters = math.Inf(1)
	}
	dur := max(0, t.Duration)
	active := dur * iters
	if dur == 0 || iters == 0 {
		active = 0
	}
	end := max(0, t.Delay+active+t.EndDelay)
	before := min(max(t.Delay, 0), end)
	activeEnd := min(max(t.Delay+active, 0), end)
	if edge {
		// (at an end but for rounding: at it)
		if math.Abs(local-activeEnd) < 1e-3 {
			local = activeEnd
		} else if math.Abs(local-before) < 1e-3 {
			local = before
		}
	}
	var at float64
	var phase int // 0 before, 1 active, 2 after
	switch {
	case local < before || sp.Rate < 0 && local == before && !edge:
		phase = 0
		if t.Fill != "backwards" && t.Fill != "both" {
			return 0, false
		}
		at = max(local-t.Delay, 0)
	case local > activeEnd || local == activeEnd && sp.Rate >= 0 && !edge:
		phase = 2
		if t.Fill != "forwards" && t.Fill != "both" {
			return 0, false
		}
		at = max(min(local-t.Delay, active), 0)
	default:
		phase = 1
		at = local - t.Delay
	}
	var overall float64
	switch {
	case dur == 0 && phase == 0:
		overall = t.IterationStart
	case dur == 0:
		overall = t.IterationStart + iters
	default:
		overall = at/dur + t.IterationStart
	}
	var simple float64
	if math.IsInf(overall, 1) {
		simple = math.Mod(t.IterationStart, 1)
	} else {
		simple = overall - math.Floor(overall)
	}
	if simple == 0 && phase != 0 && at == active && iters != 0 && overall != 0 {
		simple = 1
	}
	var iter float64
	switch {
	case phase == 2 && math.IsInf(iters, 1):
		iter = math.Inf(1)
	case simple == 1:
		iter = math.Floor(overall) - 1
	default:
		iter = math.Floor(overall)
	}
	rev := false
	switch t.Direction {
	case "reverse":
		rev = true
	case "alternate", "alternate-reverse":
		odd := !math.IsInf(iter, 0) && int64(iter)%2 != 0
		rev = odd != (t.Direction == "alternate-reverse")
	}
	if rev {
		simple = 1 - simple
	}
	return ease.At(simple), true
}

// animCommit is the values an animation (data: its animSpec) gives the
// properties it animates on n now, as CSS text (for commitStyles).
func (z *Zero) animCommit(d *zeroDoc, n *dom.Node, data string) map[string]string {
	if n == nil || d == nil {
		return nil
	}
	if d == z.cur {
		z.scriptStyled() // (styles brought up to date, as getComputedStyle has them)
	}
	m := z.motionOf(d)
	c, _ := n.Style.(*style.Computed)
	if c == nil || c.Style == nil {
		return nil
	}
	em := m.els[n]
	if em == nil || em.base == nil {
		em = &elMotion{base: c.Style}
	}
	sa := &scriptAnim{}
	if json.Unmarshal([]byte(data), &sa.spec) != nil {
		return nil
	}
	sa.setEasing()
	s := *em.base
	if ok, _ := z.stepScript(m, n, em, sa, &s); !ok {
		return nil
	}
	// Each property the keyframes set, as computed now (shorthands' as
	// their longhands').
	out := map[string]string{}
	for _, f := range sa.spec.Frames {
		for _, d := range css.ParseDecls(f.CSS) {
			for _, p := range style.Expand(d.Name) {
				if v, ok := style.ValueIn(&s, p, 0, 0, false); ok {
					out[p] = v
				}
			}
		}
	}
	// Where it rests on a keyframe's value of one whose computed value
	// keeps what was written (a line-height number, a transform list),
	// that, as browsers commit them.
	if len(sa.a.kf) == len(sa.spec.Frames) {
		for i, f := range sa.spec.Frames {
			for _, d := range css.ParseDecls(f.CSS) {
				switch d.Name {
				case "line-height", "transform":
				default:
					continue
				}
				fs := sa.a.kf[i]
				if fs == nil {
					fs = m.keyframe(n, &sa.a, i)
				}
				if v, ok := style.ValueIn(fs, d.Name, 0, 0, false); ok && v == out[d.Name] {
					out[d.Name] = css.Serialize(css.TrimWS(d.Value))
				}
			}
		}
	}
	return out
}

// animEaseAt is timing function v at x (x if v isn't one).
func animEaseAt(v string, x float64) float64 {
	if e, ok := style.ParseEasing(v); ok {
		return e.At(x)
	}
	return x
}

// animEasing is timing function v as CSS serializes it, but exact ("" if it isn't
// one).
func animEasing(v string) string {
	ts := css.TrimWS(css.Tokenize(strings.TrimSpace(v)))
	if len(ts) == 0 {
		return ""
	}
	e, ok := style.ParseEasing(css.Serialize(ts))
	if !ok {
		return ""
	}
	return e.Exact()
}

// easingText is a timing function from animEasing as scripts see it.
func easingText(v string) string {
	if e, ok := style.ParseEasing(v); ok {
		return e.String()
	}
	return v
}
