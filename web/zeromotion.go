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
	frames  map[style.FramesKey]*style.Frames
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
	seq    int // transitions started
	// gen are the nodes ::before and ::after move by (genmotion.go).
	gen map[*dom.Node]*[len(generatedNames)]*dom.Node
	// moved: a script changed an animation since the last step.
	moved bool
	// progress are the scroll and view timelines (scrolltimeline.go), by
	// id; told, those scripts have; progressRev counts their moves.
	progress    map[int]*progress
	told        map[int]bool
	progressRev int
	// vw and vh are the viewport's size, as last stepped in (viewMoved).
	vw, vh float64
}

type motionEvent struct {
	n       *dom.Node
	typ     string
	name    string // propertyName or animationName
	elapsed float64
	at      float64  // when it was due, on the timeline (ms)
	of      *cssAnim // the animation it's of
}

// elMotion is an element's.
type elMotion struct {
	base *style.Style // the cascade's
	// hid: it's in something that isn't shown, so nothing of its style's
	// runs till that is; then it starts afresh.
	hid   bool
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
	// live: its last step changed how it looks (one waiting for its
	// delay, or between two steps(), doesn't).
	live bool
	// rev is the timelines' progressRev it was last stepped at.
	rev int
}

type transition struct {
	from, to *style.Style
	// back is the style it came from, to tell a reversal by, and short
	// how much of its duration a reversal has it take (0: all).
	back  *style.Style
	short float64
	// ran, started: those events were sent.
	ran, started bool
	seq          int // in the order they're named in
	start        time.Time
	t            style.Transition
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
	// iter is the iteration last seen (for animationiteration).
	iter float64
	// for scripts (webcssanim.go): its id, how often its timing and its
	// play state changed, and, once a script has changed it, how it goes.
	id, rev, plays int
	// On a scroll or view timeline: by, that; hold, where it's paused;
	// phase, before (0), in (1) or after (2) its active time; tracksFor,
	// what its tracks were made for.
	by        *progress
	hold      *float64
	phase     int
	local     float64 // (where it last was, as events tell it)
	tracksFor trackRange
	ctl       *scriptAnim
	// tracks are each property's keyframes, and kf their styles (nil
	// until wanted; dropped when the element's style, or its parent's,
	// is no longer what they were made over: kfBase and kfParent).
	tracks           map[string][]kfPoint
	kf               []*style.Style
	kfBase, kfParent *style.Style
	// kfRounds are the sizes of containers they were made by
	// (Styler.ContainerRounds).
	kfRounds uint64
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
		m.st, m.frames, m.quiet = d.styler, map[style.FramesKey]*style.Frames{}, m.st != nil
		m.shared = nil
		for _, as := range m.scripts {
			for _, sa := range as {
				sa.a = anim{} // (its frames made again by the new styler)
			}
		}
		for n, em := range m.els {
			for _, a := range em.anims {
				same := false
				if old != nil && old.SameRegistered(d.styler) && !old.HasFunctions() && !d.styler.HasFunctions() {
					was, _, _ := old.KeyframesFor(n, a.a.Name)
					now, _, _ := d.styler.KeyframesFor(n, a.a.Name)
					same = reflect.DeepEqual(was, now)
				}
				a.frames, a.tracks = nil, nil
				if a.ctl != nil {
					a.ctl.a = anim{}
				}
				if !same {
					a.kf, a.kfBase, a.kfParent = nil, nil, nil
				}
			}
		}
		d.styler.OnStyle = m.styled
		d.styler.InMotion = func(n *dom.Node) bool { return m.els[n] != nil || len(m.scripts[n]) > 0 }
	}
	return m
}

// styled is the styler's OnStyle.
func (m *motion) styled(n *dom.Node, old, c *style.Computed) {
	if n.Pseudo == nil {
		m.genStyled(n, old, c)
	}
	if m.els[n] == nil && len(m.scripts[n]) == 0 && (old == nil || !old.Moves()) && !c.Moves() {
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

// pinClock has the clock stand still till what it returns is called.
func (z *Zero) pinClock() func() {
	if !z.frameNow.IsZero() || !z.turnNow.IsZero() {
		return func() {}
	}
	z.turnNow = time.Now()
	return func() { z.turnNow = time.Time{} }
}

// motionStyled starts and stops what the elements styled since the last
// frame do (UI thread).
func (z *Zero) motionStyled(d *zeroDoc) {
	m := z.motionOf(d)
	if len(m.pending) == 0 {
		m.quiet = false
		return
	}
	defer z.pinClock()()
	now := z.clock()
	for _, c := range m.pending {
		n := c.Node
		if cur, _ := n.Style.(*style.Computed); cur != c.New {
			continue // styled again since
		}
		em := m.els[n]
		if c.New.Display.Kind == style.DisplayNone && !z.leaves(m, c) {
			z.motionGone(m, n) // nothing runs on what isn't shown
			continue
		}
		if em == nil && len(m.scripts[n]) > 0 {
			em = &elMotion{trans: map[string]*transition{}} // (made shown again: its animations go on)
		}
		if em == nil {
			em = &elMotion{trans: map[string]*transition{}}
		}
		if m.hiddenAbove(n) {
			m.els[n] = em
			em.base = c.New.Style
			z.motionHid(m, n, em)
			continue
		}
		oldBase, shown := (*style.Style)(nil), (*style.Style)(nil)
		if hid := em.hid; hid {
			em.hid = false // (as if shown for the first time)
		} else if c.Old != nil && c.Old.Display.Kind != style.DisplayNone {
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
			var order []string
			for _, t := range base.Transitions() {
				names := style.Longhands
				if t.Discrete {
					if t.Property == "all" && style.SameStyle(shown, base) && style.SameStyle(oldBase, base) {
						continue
					}
					names = style.Discretes
				}
				for _, p := range names(t.Property) {
					if t.Discrete || style.Interpolable(base, p) {
						want[p] = t // (the last for a property)
						order = append(order, p)
					} else {
						delete(want, p)
					}
				}
				if t.Property == "all" {
					if !t.Discrete {
						maps.DeleteFunc(want, func(p string, t style.Transition) bool { return t.Discrete && !style.Interpolable(base, p) })
					}
					for _, p := range style.CustomsMoved(shown, base) {
						want[p] = t
						order = append(order, p)
					}
				}
			}
			for p, t := range want {
				if t.Duration+t.Delay <= 0 {
					delete(want, p) // (takes no time: no transition)
				}
			}
			for _, p := range motionKeys(em.trans) {
				if _, ok := want[p]; !ok {
					z.cancelTransition(m, n, em, p) // no longer transitioned
				}
			}
			for _, p := range order {
				t, ok := want[p]
				if !ok {
					continue
				}
				delete(want, p) // (named twice, once)
				tr := em.trans[p]
				if z.animates(m, n, em, p) {
					continue // (it wouldn't show)
				}
				if style.Same(oldBase, base, p) || style.CurrentColorIn(oldBase, p) && style.CurrentColorIn(base, p) {
					// (unchanged: currentcolor both times is, though the
					// colour it is changed)
					if tr != nil {
						tr.to = base
					}
					continue
				}
				if tr != nil && style.Same(tr.to, base, p) {
					tr.to = base
					continue
				}
				if style.Same(shown, base, p) || !t.Discrete && !style.Blendable(shown, base, p) {
					z.cancelTransition(m, n, em, p) // (values that don't blend don't transition)
					continue
				}
				nt := &transition{from: shown, to: base, back: shown, start: now, t: t, short: 1}
				if tr != nil && tr.ctl == nil && style.Same(tr.back, base, p) {
					// Turned back on its way: it takes as long as it had
					// got.
					f := 0.0
					if el := now.Sub(tr.start).Seconds() - tr.t.Delay; el >= 0 && tr.t.Duration > 0 {
						f = tr.t.Ease.At(min(1, el/tr.t.Duration))
					}
					nt.short = min(1, max(0, math.Abs(f*tr.short+1-tr.short)))
					nt.t.Duration *= nt.short
					if nt.t.Delay < 0 {
						nt.t.Delay *= nt.short
					}
					nt.back = tr.to
				}
				z.cancelTransition(m, n, em, p)
				m.seq++
				nt.seq = m.seq
				em.trans[p] = nt
			}
		} else {
			for _, p := range motionKeys(em.trans) {
				z.cancelTransition(m, n, em, p)
			}
		}
		if base.Display.Kind == style.DisplayNone && em.trans["display"] == nil {
			m.els[n] = em
			z.motionGone(m, n)
			continue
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
			if have.kf != nil && !(have.kfRounds == m.st.ContainerRounds() && style.SameStyle(have.kfBase, base) && sameParent(have, parent)) {
				have.kf = nil
			}
			if have.kf == nil {
				have.kfBase, have.kfParent, have.kfRounds = base, parent, m.st.ContainerRounds()
			}
			anims = append(anims, have)
		}
		for _, x := range em.anims {
			if !slicesContains(anims, x) {
				z.cancelAnim(m, n, x)
			}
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

// animates says whether an animation in effect sets n's p.
func (z *Zero) animates(m *motion, n *dom.Node, em *elMotion, p string) bool {
	for _, a := range em.anims {
		if a.tracks[p] != nil && a.started && !a.ended && a.ctl == nil {
			return true
		}
	}
	for _, sa := range m.scripts[n] {
		if sp, local, ok, _, edge := z.scriptLocal(m, sa); ok {
			if _, ok := effectProgress(sp, sa.timing, local, edge); ok {
				if m.scriptFrames(sa); sa.a.tracks[p] != nil {
					return true
				}
			}
		}
	}
	return false
}

// leaves says whether c's element, now display: none, is still shown for
// a while: it transitions display (with allow-discrete), or its scripts'
// animations go on.
func (z *Zero) leaves(m *motion, c style.Change) bool {
	em := m.els[c.Node]
	if m.quiet || z.reduced || c.Old == nil || c.Old.Display.Kind == style.DisplayNone && (em == nil || em.trans["display"] == nil) {
		return false
	}
	if em != nil && em.base != nil && em.base.Display.Kind == style.DisplayNone && em.trans["display"] == nil {
		return false
	}
	on := false
	for _, t := range c.New.Transitions() {
		if t.Property == "display" || t.Property == "all" {
			on = t.Discrete && t.Duration+t.Delay > 0
		}
	}
	return on
}

// motionHid stops what n's style has it do, as something it's in isn't
// shown (what scripts animate goes on, unseen).
func (z *Zero) motionHid(m *motion, n *dom.Node, em *elMotion) {
	for _, p := range motionKeys(em.trans) {
		z.cancelTransition(m, n, em, p)
	}
	for _, a := range em.anims {
		z.cancelAnim(m, n, a)
	}
	em.hid, em.anims, em.held, em.last, em.settled, em.live = true, nil, nil, nil, false, false
	if c := style.Of(n); c != nil && !generated(n) {
		c.Style = em.base
	}
}

// motionShown stops what's in motion in what's no longer shown, and
// starts what's in what's shown again.
func (z *Zero) motionShown(d *zeroDoc, m *motion) {
	back := false
	for n, em := range m.els {
		switch hid := m.hiddenAbove(n); {
		case hid == em.hid:
		case hid:
			z.motionHid(m, n, em)
		default:
			if c := style.Of(n); c != nil {
				m.pending = append(m.pending, style.Change{Node: n, New: c})
				back = true
			}
		}
	}
	if back {
		z.motionStyled(d)
	}
}

// motionGone ends what runs on n, no longer shown.
func (z *Zero) motionGone(m *motion, n *dom.Node) {
	em := m.els[n]
	if em == nil {
		return
	}
	for _, p := range motionKeys(em.trans) {
		z.cancelTransition(m, n, em, p)
	}
	for _, a := range em.anims {
		z.cancelAnim(m, n, a)
	}
	delete(m.els, n)
}

// takenOut says whether n, animated by its style, is in what was taken
// out of the document (one a script animates may go on).
func (z *Zero) takenOut(m *motion, n *dom.Node) bool {
	if n.Pseudo != nil && !dom.IsPicker(n) {
		if !generated(n) {
			return false // (a view transition's: in no tree)
		}
		n = n.Pseudo.Of
	}
	return len(m.scripts[n]) == 0 && !n.Connected()
}

// leftTop takes n out of the top layer, if it was leaving it: its overlay
// has transitioned.
func (z *Zero) leftTop(n *dom.Node, p string) {
	if p == "overlay" && n.State&dom.TopLeaving != 0 {
		n.SetStateReach(dom.TopLeaving, false, true, false, false, false, false)
		z.topSync()
	}
}

// cancelTransition ends n's transition of p before its time.
func (z *Zero) cancelTransition(m *motion, n *dom.Node, em *elMotion, p string) {
	tr := em.trans[p]
	if tr == nil {
		return
	}
	delete(em.trans, p)
	z.leftTop(n, p)
	if tr.prop = p; !tr.ran {
		return
	}
	el := 0.0
	if tr.ctl != nil {
		if local, ok, _ := tr.ctl.local(z.timelineNow()); ok {
			el = local/1000 - tr.t.Delay
		}
	} else {
		el = z.clock().Sub(tr.start).Seconds() - tr.t.Delay
	}
	m.eventAt(n, "transitioncancel", p, max(0, el), z.timelineNow(), &cssAnim{n: n, tr: tr})
	z.restyled() // (a frame to send it in, on a page gone idle)
}

// cancelAnim ends n's animation a, its name taken away or its element not
// shown.
func (z *Zero) cancelAnim(m *motion, n *dom.Node, a *anim) {
	if a.ended || m.st.Keyframes[a.a.Name].Frames == nil {
		return
	}
	a.ended = true
	at := z.clock()
	if !a.paused.IsZero() {
		at = a.paused
	}
	m.eventAt(n, "animationcancel", a.a.Name, max(0, at.Sub(a.start).Seconds()-a.a.Delay), z.timelineNow(), &cssAnim{n: n, a: a})
	z.restyled() // (a frame to send it in, on a page gone idle)
}

// transitionPhases sends what's due of tr's transitionrun and
// transitionstart (with, el seconds into its active interval, before is
// it).
func (z *Zero) transitionPhases(m *motion, n *dom.Node, p string, tr *transition, el float64) {
	tr.prop = p
	since := min(max(-tr.t.Delay, 0), tr.t.Duration)
	at := z.timelineAt(tr.start)
	if !tr.ran {
		tr.ran = true
		m.eventAt(n, "transitionrun", p, since, at, &cssAnim{n: n, tr: tr})
	}
	if el >= 0 && !tr.started {
		tr.started = true
		m.eventAt(n, "transitionstart", p, since, at+max(0, tr.t.Delay)*1000, &cssAnim{n: n, tr: tr})
	}
}

// animPhases sends what's due of a's events, local seconds into its
// active interval.
func (z *Zero) animPhases(m *motion, n *dom.Node, a *anim, local, dur, iters float64) {
	active := dur * iters
	if dur == 0 {
		active = 0
	}
	at := z.timelineAt(a.start) + a.a.Delay*1000
	if local >= 0 && !a.started {
		a.started = true
		since := min(max(-a.a.Delay, 0), active)
		if dur > 0 {
			a.iter = math.Floor(max(0, min(local, active)) / dur)
		}
		m.eventAt(n, "animationstart", a.a.Name, since, at+since*1000, &cssAnim{n: n, a: a})
	}
	if local >= 0 && local < active && dur > 0 {
		if it := math.Floor(local / dur); it != a.iter {
			a.iter = it
			m.eventAt(n, "animationiteration", a.a.Name, it*dur, at+it*dur*1000, &cssAnim{n: n, a: a})
		}
	}
	if local >= active && !a.ended && !math.IsInf(active, 1) {
		a.ended = true
		m.eventAt(n, "animationend", a.a.Name, active, at+active*1000, &cssAnim{n: n, a: a})
	}
}

// unshown says whether the laid-out page is behind m's animations: a
// script changed one, or had them stepped to read a style.
func (m *motion) unshown() bool { return m != nil && (m.moved || len(m.unlaid) > 0) }

// motionKeys are the properties transitioned, in the order those started.
func motionKeys(m map[string]*transition) []string {
	if len(m) == 0 {
		return nil
	}
	ps := slices.Collect(maps.Keys(m))
	slices.SortFunc(ps, func(a, b string) int { return m[a].seq - m[b].seq })
	return ps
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
	m.moved = false
	defer z.pinClock()()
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
	m.viewMoved()
	z.motionShown(d, m)
	for n, em := range m.els {
		c, _ := n.Style.(*style.Computed)
		if c == nil || n.Parent == nil || generated(n) && n.Parent.Parent == nil || z.takenOut(m, n) {
			z.motionGone(m, n) // gone from the tree
			delete(m.scripts, n)
			if generated(n) {
				delete(m.gen, n.Pseudo.Of)
			}
			continue
		}
		if em.base.Display.Kind == style.DisplayNone && em.trans["display"] == nil && !m.showing(n) {
			continue // (an element with script animations, not shown)
		}
		if em.rev != m.progressRev {
			em.held, em.settled, em.last, em.rev = nil, false, nil, m.progressRev // (its timeline may have moved)
		}
		if c.Style != nil && (c.Style == em.last && forced && !newer || c.Style == em.held && em.settled) {
			continue // as stepped, and not restyled since
		}
		if em.hid || hiddenAbove(n) {
			// Inside what isn't shown: nothing to step (as browsers,
			// which don't run those). Shown again, the layout that
			// takes it in steps it.
			continue
		}
		s := *em.base
		applied, running, raised := false, false, false
		var props []string // what's stepped: all s may differ in from shown
		var over []string  // what's applied, over @position-try rules too
		for _, a := range em.anims {
			ap, run := z.animate(m, n, a, &s, now)
			applied, running = applied || ap, running || run
			raised = raised || (ap || run || !a.paused.IsZero()) && raises(a.frames)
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
		for _, p := range motionKeys(em.trans) {
			tr := em.trans[p]
			if tr.ctl != nil {
				// As a script has it go.
				local, ok, run := tr.ctl.local(z.timelineNow())
				if !ok {
					z.transitionPhases(m, n, p, tr, -tr.t.Delay)
					z.cancelTransition(m, n, em, p)
					continue
				}
				t := &tr.ctl.spec.Timing
				z.transitionPhases(m, n, p, tr, (local-t.Delay)/1000)
				if run && tr.ctl.spec.Rate > 0 && local >= t.Delay+t.Duration*t.Iterations && !t.Infinite || !run && !tr.ctl.live(0) {
					delete(em.trans, p)
					z.leftTop(n, p)
					tr.prop, tr.done = p, true
					m.eventAt(n, "transitionend", p, tr.t.Duration, z.timelineAt(tr.start)+(tr.t.Delay+tr.t.Duration)*1000, &cssAnim{n: n, tr: tr})
					continue
				}
				running = running || run
				if f, ok := effectProgress(&tr.ctl.spec, tr.ctl.timing, local, false); ok {
					style.Interpolate(&s, tr.from, tr.to, p, f)
					over = append(over, p)
					applied = true
				}
				continue
			}
			el := max(0, now.Sub(tr.start).Seconds()) - tr.t.Delay
			z.transitionPhases(m, n, p, tr, el)
			var f float64
			switch {
			case el < 0:
				f = 0
			case tr.t.Duration <= 0 || el >= tr.t.Duration:
				delete(em.trans, p)
				z.leftTop(n, p)
				tr.prop, tr.done = p, true
				m.eventAt(n, "transitionend", p, tr.t.Duration, z.timelineAt(tr.start)+(tr.t.Delay+tr.t.Duration)*1000, &cssAnim{n: n, tr: tr})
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
			raised = raised || (ap || run) && raises(sa.a.frames)
			if ap && len(s.PositionTries) > 0 {
				over = append(over, slices.Collect(maps.Keys(sa.a.tracks))...)
			}
			for p := range sa.a.tracks {
				props = append(props, p)
			}
		}
		for p := range em.trans {
			raised = raised || raising[p]
		}
		if raised {
			s.Raised, applied = true, true
		}
		moved := (applied || running) && (!style.SameCustoms(&s, em.base) || s.Font.Size != em.base.Font.Size && s.EffectiveZoom() == em.base.EffectiveZoom())
		if moved {
			// What goes by the custom properties stepped, or the font's
			// size, goes along.
			w := *m.st.WithMotion(n, s.Custom, s.Font.Size)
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
			em.last, em.live = next, false
			continue
		}
		if running && em.steppedOver(shown) && shown == em.last && shown.Raised == next.Raised && sameProps(shown, next, props) {
			em.live = false
			continue // (as it is)
		}
		em.live = true
		c.Style = next
		n.MarkBox()
		if generated(n) {
			em.last = next
			if ch, ok := genStep(n, shown, next); ok {
				changes = append(changes, ch)
			}
			continue
		}
		ch := style.Change{Node: n, Old: c.With(shown), New: c.With(next)}
		customs := !style.SameCustoms(shown, next) || shown.Font.Size != next.Font.Size
		if customs {
			m.st.Pseudos(n, c, next)
			ch.New = c.With(next)
			em.last = nil
		}
		if !customs && (running || applied) && em.steppedOver(shown) {
			// From the last step (or the base it was made over), only
			// what's stepped changed.
			ch.Props = props
		}
		em.last = next
		if transitional(n) {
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
		if inh && !customs && (c.Before != nil || c.After != nil || c.Check != nil || c.Icon != nil || c.Letter != nil || c.Line != nil) && m.gen[n] == nil {
			// (they inherit it too)
			i := len(changes) - 1
			m.st.Pseudos(n, c, next)
			if i >= 0 && changes[i].Node == n {
				changes[i].Props = nil
				changes[i].New = c.With(next)
			}
		}
		if inh || em.inherited {
			// Children take the step at the next frame.
			em.inherited = inh
			marked := false
			mark := func(k *dom.Node) {
				if k.Type == dom.ElementNode {
					k.Dirty |= dom.StyleDirty
					marked = true
				}
			}
			for k := n.FirstChild; k != nil; k = k.Next {
				mark(k)
			}
			if dom.IsPicker(n) {
				dom.FlatChildren(n, mark)
				n.Pseudo.Of.Dirty |= dom.ChildStyleDirty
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

// raising are the properties animating which makes a stacking context,
// as Chrome's.
var raising = map[string]bool{"opacity": true, "transform": true, "translate": true, "rotate": true, "scale": true,
	"filter": true, "backdrop-filter": true, "clip-path": true}

func raises(f *style.Frames) bool {
	if f == nil {
		return false
	}
	for _, ps := range f.Props {
		for _, p := range ps {
			if raising[p] {
				return true
			}
		}
	}
	return false
}

// motionFrame is how often animations step at most, outside frames.
const motionFrame = time.Second / 60

// animate sets s's properties a animates to its step now; it reports
// whether it set them, and whether it is running (needs frames: not
// ended, nor paused).
func (z *Zero) animate(m *motion, n *dom.Node, a *anim, s *style.Style, now time.Time) (applied, running bool) {
	if !m.framesFor(n, a) {
		return false, false
	}
	if a.ctl != nil {
		return z.animateCtl(m, n, a, s)
	}
	if p, doc := z.timelineFor(m, n, a); !doc {
		return z.animateBy(m, n, a, s, p)
	}
	at := now
	if !a.paused.IsZero() {
		at = a.paused
	}
	dur, delay, iters := a.a.Duration, a.a.Delay, a.a.Iterations
	if z.reduced {
		dur, delay = 0, 0 // straight to the end
	}
	local := max(0, at.Sub(a.start).Seconds()) - delay // (the frame's time may be before it)
	active := dur * iters
	if dur == 0 {
		active = 0
	}
	z.animPhases(m, n, a, local, dur, iters)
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
	own := len(a.ctl.spec.Frames) > 0 // (its keyframes a script's too)
	if own {
		m.scriptFrames(a.ctl)
	} else {
		a.ctl.a.frames, a.ctl.a.tracks, a.ctl.a.tracksFor = a.frames, a.tracks, a.tracksFor
	}
	sp, local, ok, running, edge := z.scriptLocal(m, a.ctl)
	if !own {
		a.tracks, a.tracksFor = a.ctl.a.tracks, a.ctl.a.tracksFor
	}
	if !ok {
		if sp.TL == 0 || a.ctl.off {
			z.cancelAnim(m, n, a)
		}
		return false, false
	}
	t := &sp.Timing
	iters := t.Iterations
	if t.Infinite {
		iters = math.Inf(1)
	}
	if sp.TL == 0 {
		z.animPhases(m, n, a, (local-t.Delay)/1000, t.Duration/1000, iters)
	} else {
		z.progressPhases(m, n, a, local, t)
	}
	if own {
		return z.stepScript(m, n, m.els[n], a.ctl, s)
	}
	p, ok := effectProgress(sp, a.ctl.timing, local, edge)
	if ok {
		z.animateAt(m, n, a, s, p)
	}
	return ok, running
}

// animateAt sets s's properties a animates to what they are p (0 to 1)
// through its keyframes.
func (z *Zero) animateAt(m *motion, n *dom.Node, a *anim, s *style.Style, p float64) {
	m.stepTracks(n, a, s, p, func(i int) *style.Easing {
		if i >= 0 && a.frames.Ease[i] != nil {
			return a.frames.Ease[i]
		}
		return &a.a.Ease
	}, func(i int) style.Composite {
		if c := a.frames.Comp[i]; c != nil {
			return *c
		}
		return a.a.Comp
	})
}

// stepTracks sets s's properties a's keyframes set to what they are p
// (0 to 1) through them; ease is the timing function from a frame to the
// next (-1: from the element's own value), comp how a frame's values go
// with s's.
func (m *motion) stepTracks(n *dom.Node, a *anim, s *style.Style, p float64, ease func(i int) *style.Easing, comp func(i int) style.Composite) {
	if len(a.kf) != len(a.frames.Offsets) {
		a.kf = make([]*style.Style, len(a.frames.Offsets))
	}
	own := *s // the value below the animation, for the implicit ends
	frame := func(pt kfPoint, prop string) *style.Style {
		if pt.frame < 0 {
			return &own
		}
		f := a.kf[pt.frame]
		if f == nil {
			f = m.keyframe(n, a, pt.frame)
			a.kf[pt.frame] = f
		}
		if c := comp(pt.frame); c != style.Replace {
			sum := *f
			style.Compose(&sum, &own, f, prop, c)
			return &sum
		}
		return f
	}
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
		t := 1.0
		if y.off > x.off {
			t = ease(x.frame).At((p - x.off) / (y.off - x.off))
		} else if p < x.off {
			t = 0
		}
		style.Interpolate(s, frame(x, prop), frame(y, prop), prop, t)
	}
}

// viewMoved has the keyframes that go by the viewport's size made again if
// it's another than when they were (scripts' own are in stepScript).
func (m *motion) viewMoved() {
	env := m.st.Env()
	if env.Width == m.vw && env.Height == m.vh {
		return
	}
	m.vw, m.vh, m.shared = env.Width, env.Height, nil
	for _, em := range m.els {
		for _, a := range em.anims {
			if slices.ContainsFunc(a.kf, func(s *style.Style) bool { return s != nil && s.GoesByView() }) {
				a.kf = nil
				em.held, em.settled, em.last = nil, false, nil
			}
		}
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
	if a.kfBase == nil || m.st.ContainerRounds() != 0 { // (its containers may not be theirs)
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
func tracks(f *style.Frames) map[string][]kfPoint { return tracksOn(f, nil) }

// tracksOn is tracks, with the frames that are along a view timeline at
// where named gives (nil: they're left out).
func tracksOn(f *style.Frames, named func(rng string, at float64) (float64, bool)) map[string][]kfPoint {
	out := map[string][]kfPoint{}
	for i, props := range f.Props {
		for _, p := range props {
			for _, off := range f.Offsets[i] {
				out[p] = append(out[p], kfPoint{off, i})
			}
			if named == nil {
				continue
			}
			for _, o := range f.Named[i] {
				if off, ok := named(o.Range, o.At); ok {
					out[p] = append(out[p], kfPoint{off, i})
				}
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

// eventAt queues an event for scripts (only so many: a page that never
// pumps doesn't pile them up).
func (m *motion) eventAt(n *dom.Node, typ, name string, elapsed, at float64, of *cssAnim) {
	if len(m.events) < 1000 {
		m.events = append(m.events, motionEvent{n, typ, name, elapsed, at, of})
	}
}

// showing says whether a script's animation of n sets display.
func (m *motion) showing(n *dom.Node) bool {
	for _, sa := range m.scripts[n] {
		for _, f := range sa.spec.Frames {
			if strings.Contains(f.CSS, "display:") {
				return true
			}
		}
	}
	return false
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

// hiddenAbove is hiddenAbove, one that goes on being shown while its
// display transitions being shown.
func (m *motion) hiddenAbove(n *dom.Node) bool {
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		if c, ok := p.Style.(*style.Computed); ok && c.Display.Kind == style.DisplayNone {
			if em := m.els[p]; em == nil || em.hid || em.trans["display"] == nil {
				return true
			}
		}
	}
	return false
}

// steppedOver says whether shown is em's last step, or the base its
// steps are made over: what's stepped is then all that changes from it.
func (em *elMotion) steppedOver(shown *style.Style) bool {
	return shown != nil && (shown == em.last || shown == em.base)
}

// sameProps says whether two styles are the same in props.
func sameProps(a, b *style.Style, props []string) bool {
	for _, p := range props {
		if !style.Same(a, b, p) {
			return false
		}
	}
	return true
}

// shows says whether n, or what's in it, may be seen: in the page, and
// the page in what it's a frame of.
func (z *Zero) shows(n *dom.Node) bool {
	if n.Pseudo != nil && !dom.IsPicker(n) {
		if !generated(n) {
			return true // (a view transition's)
		}
		n = n.Pseudo.Of
	}
	if z.page == nil || !z.page.Shows(n, z.scrollY) {
		return z.page == nil
	}
	h := z.host
	return h == nil || h.parent == nil || h.el == nil || h.parent.shows(h.el)
}

func (z *Zero) showsAny(changes []style.Change) bool {
	for _, c := range changes {
		if z.shows(c.Node) {
			return true
		}
	}
	return false
}

// motionShows says whether anything in motion that changes how it looks
// may be seen: the page is painted each frame for it.
func (z *Zero) motionShows() bool {
	d := z.cur
	if d == nil {
		return false
	}
	if d.smil.runs() {
		for svg := range d.smil.roots {
			if z.shows(svg) {
				return true
			}
		}
	}
	if d.motion == nil {
		return false
	}
	for n, em := range d.motion.els {
		if em.live && z.shows(n) {
			return true
		}
	}
	return false
}

// ticks says whether animations can step without the page being painted:
// on its own thread, with scripts (whose tasks lay it out).
func (z *Zero) ticks() bool {
	return z.top().th != nil && z.scriptsOn() != nil
}

// motionWants asks for the next step's time if anything's in motion, as
// requestAnimationFrame does: what it changes is painted, if it's seen.
func (z *Zero) motionWants() {
	if !z.moving || !z.ticks() {
		return
	}
	th := z.top().th
	th.mu.Lock()
	th.rafReq = true // (the page's goroutine looks when its work's done)
	th.mu.Unlock()
}

func parentStyle(n *dom.Node) *style.Style {
	if fp := dom.FlatParentElement(n); fp != nil {
		if c, ok := fp.Style.(*style.Computed); ok {
			return c.Style
		}
	}
	return nil
}
