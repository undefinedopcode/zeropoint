package web

import (
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Motion: CSS transitions and @keyframes animations. The styler tells of
// each element it styles (style.Styler.OnStyle); a change of a property
// an element transitions starts a transition from what was shown, and an
// animation-name starts an animation. Each frame, an element in motion
// shows its cascaded style with the properties in motion set to their
// step (style.Interpolate), taken into the laid-out page as a restyle when
// only painting changes (opacity, colours, transforms) and laid out again
// when not (widths, margins). With reduced motion, transitions don't run
// and animations go straight to their end.

// motion is a document's transitions and animations.
type motion struct {
	st      *style.Styler // the one frames are of
	els     map[*dom.Node]*elMotion
	pending []style.Change // styled since the last frame (Old nil: the first time)
	frames  map[string]*style.Frames
	// shared are keyframes' styles made, for elements alike: those
	// sharing a style (the styler shares one only between elements with
	// the same rules and the same parent style) and a parent's get the
	// same (a page's placeholders, all shimmering, made one each).
	shared map[kfKey]*style.Style
	// events are transitionend and animation events for scripts, fired
	// at the next pump (not in the middle of laying out).
	events []motionEvent
	// quiet keeps restyles from starting transitions (all the sheets
	// coming in at once isn't a change to animate).
	quiet bool
	// stepped is when the last frame's step was (a layout a script asks
	// for steps nothing on: it takes in only what was restyled since, at
	// the frame's time, as browsers step animations once a frame).
	stepped time.Time
	// unlaid are steps taken for scripts (reading a style between frames)
	// that the laid-out page hasn't taken in: the next frame's restyle
	// takes them, before its own.
	unlaid []style.Change
	// scripts are the animations scripts made (webanim.go), by element
	// and id.
	scripts map[*dom.Node]map[int]*scriptAnim
	// given are the CSS animations and transitions scripts have objects
	// for (webcssanim.go), by id; lastID the last one given.
	given  map[int]*cssAnim
	lastID int
}

type motionEvent struct {
	n       *dom.Node
	typ     string
	name    string // propertyName or animationName
	elapsed float64
	of      *cssAnim // the animation it's of
}

// elMotion is an element's.
type elMotion struct {
	base  *style.Style // the cascade's
	trans map[string]*transition
	anims []*anim
	// inherited: the element moved something its children inherit.
	inherited bool
	// held is its style while nothing runs but animations fill (kept,
	// not made each frame).
	held *style.Style
	// last is the style its last step showed.
	last *style.Style
	// settled: nothing runs, its animations holding their ends (held):
	// till it's restyled, there's nothing to step.
	settled bool
}

type transition struct {
	from, to *style.Style
	start    time.Time
	t        style.Transition
	// for scripts (webcssanim.go): its id and property, whether it
	// ended, and, once a script has changed it, how it goes.
	id   int
	prop string
	done bool
	ctl  *scriptAnim
}

type anim struct {
	a      style.Animation
	frames *style.Frames
	start  time.Time
	// paused is when it was paused (zero: running).
	paused time.Time
	// started and ended: its events were sent.
	started, ended bool
	// for scripts (webcssanim.go): its id, how often its timing and its
	// play state changed, and, once a script has changed it, how it goes.
	id, rev, plays int
	ctl            *scriptAnim
	// tracks are each property's keyframes, and kf their styles (nil
	// until wanted; dropped when the element's style, or its parent's,
	// is no longer what they were made over: kfBase and kfParent).
	tracks           map[string][]kfPoint
	kf               []*style.Style
	kfBase, kfParent *style.Style
}

// kfPoint is a property's keyframe: at off, frame (-1: the element's own
// value).
type kfPoint struct {
	off   float64
	frame int
}

// inherited are the properties children inherit that motion moves.
var inheritedMotion = map[string]bool{"color": true, "font-size": true, "font-weight": true, "letter-spacing": true,
	"word-spacing": true, "line-height": true, "visibility": true, "text-shadow": true, "text-indent": true, "fill": true, "zoom": true}

func (z *Zero) motionOf(d *zeroDoc) *motion {
	m := d.motion
	if m == nil {
		m = &motion{els: map[*dom.Node]*elMotion{}}
		d.motion = m
	}
	if m.st != d.styler {
		// A new styler (sheets came late, or a script changed them): its
		// keyframes, and quiet. Keyframes' styles made over the old one
		// stand where their @keyframes rule is as it was (pages add
		// sheets all the time, and making them again is a cascade per
		// keyframe): the element's own restyle, as the new styler styles
		// everything again, drops them if its style changed.
		old := m.st
		m.st, m.frames, m.quiet = d.styler, map[string]*style.Frames{}, m.st != nil
		m.shared = nil
		for _, as := range m.scripts {
			for _, sa := range as {
				sa.a = anim{} // (its frames made again by the new styler)
			}
		}
		for _, em := range m.els {
			for _, a := range em.anims {
				name := a.a.Name
				a.frames, a.tracks = nil, nil
				if a.ctl != nil {
					a.ctl.a = anim{}
				}
				if old == nil || !old.SameRegistered(d.styler) || !reflect.DeepEqual(old.Keyframes[name], d.styler.Keyframes[name]) {
					a.kf, a.kfBase, a.kfParent = nil, nil, nil
				}
			}
		}
		d.styler.OnStyle = m.styled
	}
	return m
}

// styled is the styler's OnStyle.
func (m *motion) styled(n *dom.Node, old, c *style.Computed) {
	if m.els[n] == nil && (old == nil || !old.Moves()) && !c.Moves() {
		return
	}
	m.pending = append(m.pending, style.Change{Node: n, Old: old, New: c})
}

// joinPending makes one change of the changes of each element since the
// last frame: from the style it had then to the one it has now (those
// between, before its containers had their sizes, weren't shown).
func (m *motion) joinPending() {
	at := map[*dom.Node]int{}
	out := m.pending[:0]
	for _, c := range m.pending {
		if i, ok := at[c.Node]; ok {
			out[i].New = c.New
			continue
		}
		at[c.Node] = len(out)
		out = append(out, c)
	}
	m.pending = out
}

// clock is the frame's time, or the script task's.
func (z *Zero) clock() time.Time {
	if !z.frameNow.IsZero() {
		return z.frameNow
	}
	if !z.turnNow.IsZero() {
		return z.turnNow
	}
	return time.Now()
}

// motionStyled starts and stops what the elements styled since the last
// frame do (UI thread).
func (z *Zero) motionStyled(d *zeroDoc) {
	m := z.motionOf(d)
	if len(m.pending) == 0 {
		m.quiet = false
		return
	}
	now := z.clock()
	for _, c := range m.pending {
		n := c.Node
		if cur, _ := n.Style.(*style.Computed); cur != c.New {
			continue // styled again since
		}
		em := m.els[n]
		if c.New.Display.Kind == style.DisplayNone {
			delete(m.els, n) // nothing runs on what isn't shown
			continue
		}
		if em == nil && len(m.scripts[n]) > 0 {
			em = &elMotion{trans: map[string]*transition{}} // (made shown again: its animations go on)
		}
		if em == nil {
			em = &elMotion{trans: map[string]*transition{}}
		}
		oldBase, shown := (*style.Style)(nil), (*style.Style)(nil)
		if c.Old != nil && c.Old.Display.Kind != style.DisplayNone {
			// (a style that wasn't rendered is no style to move from)
			oldBase, shown = c.Old.Style, c.Old.Style
			if em.base != nil {
				oldBase = em.base
			}
		}
		base := c.New.Style
		em.base = base
		if oldBase == nil && !z.reduced && len(base.Transitions()) > 0 {
			if s := d.styler.Starting(n); s != nil && s.Display.Kind != style.DisplayNone {
				oldBase, shown = s, s
			}
		}
		parent := parentStyle(n)
		// Transitions.
		if oldBase != nil && !m.quiet && !z.reduced {
			want := map[string]style.Transition{}
			for _, t := range base.Transitions() {
				for _, p := range style.Longhands(t.Property) {
					if style.Interpolable(base, p) {
						want[p] = t // (the last for a property)
					}
				}
				if t.Property == "all" {
					for _, p := range style.CustomsMoved(shown, base) {
						want[p] = t
					}
				}
			}
			for p, t := range want {
				if t.Duration+t.Delay <= 0 {
					delete(want, p) // (takes no time: no transition)
				}
			}
			for p := range em.trans {
				if _, ok := want[p]; !ok {
					delete(em.trans, p) // no longer transitioned
				}
			}
			for p, t := range want {
				if style.Same(oldBase, base, p) || style.CurrentColorIn(oldBase, p) && style.CurrentColorIn(base, p) {
					// (unchanged: currentcolor both times is, though the
					// colour it is changed)
					if tr := em.trans[p]; tr != nil {
						tr.to = base
					}
					continue
				}
				if tr := em.trans[p]; tr != nil && style.Same(tr.to, base, p) {
					tr.to = base
					continue
				}
				if style.Same(shown, base, p) || !style.Blendable(shown, base, p) {
					delete(em.trans, p) // (values that don't blend don't transition)
					continue
				}
				em.trans[p] = &transition{from: shown, to: base, start: now, t: t}
			}
		} else {
			clear(em.trans)
		}
		// Animations: those named that weren't start, those gone stop.
		var anims []*anim
		for _, a := range base.Animations() {
			var have *anim
			for _, x := range em.anims {
				if x.a.Name == a.Name && !slicesContains(anims, x) {
					have = x
					break
				}
			}
			if have == nil {
				have = &anim{start: now}
			}
			if had := have.a; had.Name != "" && !reflect.DeepEqual(had, a) {
				have.rev++
				if had.Paused != a.Paused {
					have.plays++
				}
			}
			switch {
			case a.Paused && have.paused.IsZero():
				have.paused = now
			case !a.Paused && !have.paused.IsZero():
				have.start = have.start.Add(now.Sub(have.paused))
				have.paused = time.Time{}
			}
			have.a = a
			// The element was styled again: its keyframes' styles stand
			// if its style and its parent's are as they were (a page's
			// scripts restyle much that doesn't change, and making them
			// again each time is a cascade per keyframe).
			if have.kf != nil && !(style.SameStyle(have.kfBase, base) && sameParent(have, parent)) {
				have.kf = nil
			}
			if have.kf == nil {
				have.kfBase, have.kfParent = base, parent
			}
			anims = append(anims, have)
		}
		em.anims, em.held = anims, nil
		if len(em.trans) == 0 && len(em.anims) == 0 && len(m.scripts[n]) == 0 {
			delete(m.els, n)
			continue
		}
		m.els[n] = em
	}
	m.pending = m.pending[:0]
	m.quiet = false
}

// motionForScripts steps d's motion for a script reading styles between
// frames (after styling what changed): what it reads is as animated at
// the frame's time, as browsers give it. The steps are kept for the
// frame to lay out.
func (z *Zero) motionForScripts(d *zeroDoc) {
	m := d.motion
	if m == nil || z.page == nil || d != z.cur {
		return
	}
	z.motionStyled(d)
	if len(m.els) == 0 {
		return
	}
	z.stepping = true
	changes, moving := z.motionTick(d)
	z.stepping = false
	m.unlaid = append(m.unlaid, changes...)
	z.moving = z.moving || moving
}

func slicesContains(as []*anim, a *anim) bool {
	for _, x := range as {
		if x == a {
			return true
		}
	}
	return false
}

// motionTick sets the elements in motion to their step now, returning
// what changed (for Page.Restyle) and whether anything is still moving.
func (z *Zero) motionTick(d *zeroDoc) (changes []style.Change, moving bool) {
	m := d.motion
	if m == nil || len(m.els) == 0 {
		return nil, false
	}
	now := z.clock()
	forced := z.laying || z.stepping // a layout or a style a script asked for, not a frame's
	// Work between frames (a timer, a chunk of the network, a video's
	// frame decoded) lays out too, often thousands of times a second:
	// within a frame's time of the last step, it steps nothing new (as
	// browsers step once a frame), only taking in what was restyled.
	between := !forced && z.frameNow.IsZero() && !m.stepped.IsZero() && now.Sub(m.stepped) < motionFrame
	if between {
		forced = true
		defer func() { moving = moving || z.moving }() // (still running, unstepped)
	}
	newer := !z.frameNow.IsZero() && z.frameNow.After(m.stepped) || z.stepDue // (a frame's callbacks: its step comes before them)
	z.stepDue = false
	if newer {
		m.stepped = now
	}
	if forced && !m.stepped.IsZero() {
		now = m.stepped
	} else if !forced {
		m.stepped = now
	}
	for n, em := range m.els {
		c, _ := n.Style.(*style.Computed)
		if c == nil || n.Parent == nil {
			delete(m.els, n) // gone from the tree
			delete(m.scripts, n)
			continue
		}
		if c.Display.Kind == style.DisplayNone {
			continue // (an element with script animations, not shown)
		}
		if c.Style != nil && (c.Style == em.last && forced && !newer || c.Style == em.held && em.settled) {
			continue // as stepped, and not restyled since
		}
		if hiddenAbove(n) {
			// Inside what isn't shown: nothing to step (as browsers,
			// which don't run those). Shown again, the layout that
			// takes it in steps it.
			continue
		}
		s := *em.base
		applied, running := false, false
		var props []string // what's stepped: all s may differ in from shown
		var over []string  // what's applied, over @position-try rules too
		for _, a := range em.anims {
			ap, run := z.animate(m, n, a, &s, now)
			applied, running = applied || ap, running || run
			if ap && len(s.PositionTries) > 0 {
				over = append(over, slices.Collect(maps.Keys(a.tracks))...)
			}
			for p := range a.tracks {
				props = append(props, p)
			}
			if a.ctl != nil {
				for p := range a.ctl.a.tracks {
					props = append(props, p)
				}
			}
		}
		for p := range em.trans {
			props = append(props, p)
		}
		scripted := m.scriptAnims(n)
		for p, tr := range em.trans {
			if tr.ctl != nil {
				// As a script has it go.
				local, ok, run := tr.ctl.local(z.timelineNow())
				if !ok {
					delete(em.trans, p)
					continue
				}
				t := &tr.ctl.spec.Timing
				if run && tr.ctl.spec.Rate > 0 && local >= t.Delay+t.Duration*t.Iterations && !t.Infinite || !run && !tr.ctl.live(0) {
					delete(em.trans, p)
					tr.prop, tr.done = p, true
					m.event(n, "transitionend", p, tr.t.Duration, &cssAnim{n: n, tr: tr})
					continue
				}
				running = running || run
				if f, ok := effectProgress(&tr.ctl.spec, tr.ctl.timing, local); ok {
					style.Interpolate(&s, tr.from, tr.to, p, f)
					over = append(over, p)
					applied = true
				}
				continue
			}
			el := now.Sub(tr.start).Seconds() - tr.t.Delay
			var f float64
			switch {
			case el < 0:
				f = 0
			case tr.t.Duration <= 0 || el >= tr.t.Duration:
				delete(em.trans, p)
				tr.prop, tr.done = p, true
				m.event(n, "transitionend", p, tr.t.Duration, &cssAnim{n: n, tr: tr})
				continue
			default:
				f = tr.t.Ease.At(el / tr.t.Duration)
			}
			style.Interpolate(&s, tr.from, tr.to, p, f)
			over = append(over, p)
			applied, running = true, true
		}
		// Scripts' animations, above both.
		for _, sa := range scripted {
			ap, run := z.stepScript(m, n, em, sa, &s)
			applied, running = applied || ap, running || run
			if ap && len(s.PositionTries) > 0 {
				over = append(over, slices.Collect(maps.Keys(sa.a.tracks))...)
			}
			for p := range sa.a.tracks {
				props = append(props, p)
			}
		}
		moved := (applied || running) && !style.SameCustoms(&s, em.base)
		if moved {
			// What reads the custom properties stepped goes along.
			w := *m.st.WithCustoms(n, s.Custom)
			for _, p := range props {
				if !strings.HasPrefix(p, "--") {
					style.Interpolate(&w, &s, &s, p, 0)
				}
			}
			s = w
		}
		style.OverTries(&s, over)
		shown := c.Style
		next := em.base
		switch {
		case running:
			next, em.held = &s, nil
		case applied:
			// Filling: the same style each frame.
			if em.held == nil {
				em.held = &s
			}
			next = em.held
		}
		em.settled = !running && applied && len(em.trans) == 0
		if !running && len(em.trans) == 0 && len(em.anims) == 0 && len(scripted) == 0 {
			delete(m.els, n)
		}
		moving = moving || running
		if next == shown {
			em.last = next
			continue
		}
		c.Style = next
		ch := style.Change{Node: n, Old: &style.Computed{Style: shown, Before: c.Before, After: c.After, Marker: c.Marker},
			New: &style.Computed{Style: next, Before: c.Before, After: c.After, Marker: c.Marker}}
		customs := !style.SameCustoms(shown, next)
		if customs {
			c.Before, c.After, c.Marker = m.st.Pseudos(n, c, next)
			ch.New.Before, ch.New.After, ch.New.Marker = c.Before, c.After, c.Marker
			em.last = nil
		}
		if !customs && (running || applied) && em.steppedOver(shown) {
			// From the last step (or the base it was made over), only
			// what's stepped changed.
			ch.Props = props
		}
		em.last = next
		if n.Pseudo != nil {
			z.vt.page = nil // (no box of the page's)
		} else {
			changes = append(changes, ch)
		}
		inh := customs && !style.SameCustomsBelow(shown, next)
		if ch.Props != nil {
			for _, p := range ch.Props {
				if inheritedMotion[p] && !style.Same(shown, next, p) {
					inh = true
					break
				}
			}
		} else {
			for p := range inheritedMotion {
				if !style.Same(shown, next, p) {
					inh = true
					break
				}
			}
		}
		if inh || em.inherited {
			// Children take the step at the next frame.
			em.inherited = inh
			marked := false
			for k := n.FirstChild; k != nil; k = k.Next {
				if k.Type == dom.ElementNode {
					k.Dirty |= dom.StyleDirty
					marked = true
				}
			}
			if marked {
				for p := n; p != nil; p = p.Parent {
					p.Dirty |= dom.ChildStyleDirty
				}
				moving = true
			}
		}
	}
	return changes, moving
}

// motionFrame is how often animations step at most, outside frames.
const motionFrame = time.Second / 60

// animate sets s's properties a animates to its step now; it reports
// whether it set them, and whether it is running (needs frames: not
// ended, nor paused).
func (z *Zero) animate(m *motion, n *dom.Node, a *anim, s *style.Style, now time.Time) (applied, running bool) {
	if !m.framesFor(a) {
		return false, false
	}
	if a.ctl != nil {
		return z.animateCtl(m, n, a, s)
	}
	at := now
	if !a.paused.IsZero() {
		at = a.paused
	}
	dur, delay, iters := a.a.Duration, a.a.Delay, a.a.Iterations
	if z.reduced {
		dur, delay = 0, 0 // straight to the end
	}
	local := at.Sub(a.start).Seconds() - delay
	active := dur * iters
	if dur == 0 {
		active = 0
	}
	if local >= 0 && !a.started {
		a.started = true
		m.event(n, "animationstart", a.a.Name, 0, &cssAnim{n: n, a: a})
	}
	if local >= active && !a.ended && !math.IsInf(active, 1) {
		a.ended = true
		m.event(n, "animationend", a.a.Name, active, &cssAnim{n: n, a: a})
	}
	var iter, p float64
	running = a.paused.IsZero()
	switch {
	case local < 0:
		if a.a.Fill != "backwards" && a.a.Fill != "both" {
			return false, running
		}
		iter, p = 0, 0
	case local >= active:
		running = false
		if a.a.Fill != "forwards" && a.a.Fill != "both" {
			return false, false
		}
		if math.IsInf(iters, 1) {
			iters = 1 // an infinite animation of no duration
		}
		iter, p = math.Ceil(iters)-1, iters-math.Floor(iters)
		if p == 0 {
			p = 1
		} else {
			iter = math.Floor(iters)
		}
		if iters == 0 {
			iter, p = 0, 0
		}
	default:
		iter = math.Floor(local / dur)
		p = local/dur - iter
	}
	rev := false
	switch a.a.Direction {
	case "reverse":
		rev = true
	case "alternate":
		rev = int64(iter)%2 == 1
	case "alternate-reverse":
		rev = int64(iter)%2 == 0
	}
	if rev {
		p = 1 - p
	}
	z.animateAt(m, n, a, s, p)
	return true, running
}

// animateCtl is animate for an animation a script has changed.
func (z *Zero) animateCtl(m *motion, n *dom.Node, a *anim, s *style.Style) (applied, running bool) {
	local, ok, running := a.ctl.local(z.timelineNow())
	if !ok {
		return false, false
	}
	t := &a.ctl.spec.Timing
	if local >= t.Delay && !a.started {
		a.started = true
		m.event(n, "animationstart", a.a.Name, 0, &cssAnim{n: n, a: a})
	}
	if active := t.Duration * t.Iterations; local >= t.Delay+active && !t.Infinite && !a.ended {
		a.ended = true
		m.event(n, "animationend", a.a.Name, active/1000, &cssAnim{n: n, a: a})
	}
	if len(a.ctl.spec.Frames) > 0 {
		// (its keyframes a script's too)
		return z.stepScript(m, n, m.els[n], a.ctl, s)
	}
	p, ok := effectProgress(&a.ctl.spec, a.ctl.timing, local)
	if ok {
		z.animateAt(m, n, a, s, p)
	}
	return ok, running
}

// animateAt sets s's properties a animates to what they are p (0 to 1)
// through its keyframes.
func (z *Zero) animateAt(m *motion, n *dom.Node, a *anim, s *style.Style, p float64) {
	if len(a.kf) != len(a.frames.Offsets) {
		a.kf = make([]*style.Style, len(a.frames.Offsets))
	}
	frame := func(i int) *style.Style {
		if a.kf[i] == nil {
			a.kf[i] = m.keyframe(n, a, i)
		}
		return a.kf[i]
	}
	own := *s // the value below the animation, for the implicit ends
	for prop, pts := range a.tracks {
		j := sort.Search(len(pts), func(i int) bool { return pts[i].off > p }) // the keyframe after p
		var x, y kfPoint
		switch {
		case j == 0:
			x, y = pts[0], pts[min(1, len(pts)-1)]
		case j == len(pts):
			x, y = pts[max(0, len(pts)-2)], pts[len(pts)-1]
		default:
			x, y = pts[j-1], pts[j]
		}
		fx, fy := &own, &own
		if x.frame >= 0 {
			fx = frame(x.frame)
		}
		if y.frame >= 0 {
			fy = frame(y.frame)
		}
		t := 1.0
		if y.off > x.off {
			ease := &a.a.Ease
			if x.frame >= 0 && a.frames.Ease[x.frame] != nil {
				ease = a.frames.Ease[x.frame]
			}
			t = ease.At((p - x.off) / (y.off - x.off))
		}
		style.Interpolate(s, fx, fy, prop, t)
	}
}

// kfKey is what a keyframe's style is made of: the frame, and the
// element's style and its parent's.
type kfKey struct {
	f            *style.Frames
	i            int
	base, parent *style.Style
}

// keyframe is frame i of a's keyframes on n: made, or one made for an
// element alike.
func (m *motion) keyframe(n *dom.Node, a *anim, i int) *style.Style {
	if a.kfBase == nil {
		return m.st.Keyframe(n, a.frames, i)
	}
	k := kfKey{a.frames, i, a.kfBase, parentStyle(n)}
	if s := m.shared[k]; s != nil {
		return s
	}
	s := m.st.Keyframe(n, a.frames, i)
	if m.shared == nil || len(m.shared) > 4096 {
		m.shared = map[kfKey]*style.Style{} // (an animated parent's style is new each frame)
	}
	m.shared[k] = s
	return s
}

// tracks are each animated property's keyframes, in order, with the
// element's own value at 0% and 100% where no frame sets it.
func tracks(f *style.Frames) map[string][]kfPoint {
	out := map[string][]kfPoint{}
	for i, props := range f.Props {
		for _, p := range props {
			for _, off := range f.Offsets[i] {
				out[p] = append(out[p], kfPoint{off, i})
			}
		}
	}
	for p, pts := range out {
		sort.SliceStable(pts, func(i, j int) bool { return pts[i].off < pts[j].off })
		if pts[0].off > 0 {
			pts = append([]kfPoint{{0, -1}}, pts...)
		}
		if pts[len(pts)-1].off < 1 {
			pts = append(pts, kfPoint{1, -1})
		}
		out[p] = pts
	}
	return out
}

// event queues an event for scripts (only so many: a page that never
// pumps doesn't pile them up).
func (m *motion) event(n *dom.Node, typ, name string, elapsed float64, of *cssAnim) {
	if len(m.events) < 1000 {
		m.events = append(m.events, motionEvent{n, typ, name, elapsed, of})
	}
}

// parentStyle is the style of n's parent element (in the flat tree), nil
// for none.
// sameParent says whether a's keyframes' styles, made over a parent
// styled a.kfParent, stand over one styled p.
func sameParent(a *anim, p *style.Style) bool {
	if a.frames == nil {
		return style.SameStyle(a.kfParent, p)
	}
	return a.frames.SameParent(a.kfParent, p)
}

// hiddenAbove says whether an element of n's flat tree's ancestors isn't
// shown (display: none).
func hiddenAbove(n *dom.Node) bool {
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		if c, ok := p.Style.(*style.Computed); ok && c.Display.Kind == style.DisplayNone {
			return true
		}
	}
	return false
}

// steppedOver says whether shown is em's last step, or the base its
// steps are made over: what's stepped is then all that changes from it.
func (em *elMotion) steppedOver(shown *style.Style) bool {
	return shown != nil && (shown == em.last || shown == em.base)
}

func parentStyle(n *dom.Node) *style.Style {
	if fp := dom.FlatParentElement(n); fp != nil {
		if c, ok := fp.Style.(*style.Computed); ok {
			return c.Style
		}
	}
	return nil
}
