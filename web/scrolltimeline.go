package web

import (
	"math"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll and view timelines: animations that go by how far something's
// scrolled (animation-timeline, and scripts' ScrollTimeline and
// ViewTimeline). Their time is a percentage: 0 to 100 from one end of the
// scrolling to the other, or as an element comes into its scroller's view
// and leaves it.
//
// A timeline's time is taken once a frame, and stands till the next (as
// browsers have it): what a script scrolls in between shows at the next.
// After a layout they're taken again, and what moved with them is stepped
// once more before it's painted.

// progress is a scroll or view timeline.
type progress struct {
	id  int
	key progressKey
	// declared: a scroll-timeline or view-timeline names it.
	declared bool
	// As it was last taken: on (it has a time), now in percent; the px
	// scrolled at 0% and 100%, and, of a view timeline, what its ranges
	// go by.
	on         bool
	now        float64
	src        *dom.Node // the scroller (the root element: the viewport)
	start, end float64
	at, size   float64 // the subject's place
	axis       layout.ScrollAxis
	inset      [2]float64
}

// progressKey is what a timeline is of.
type progressKey struct {
	view    bool
	node    *dom.Node // the scroller, or a view timeline's subject
	nearest bool      // (of the scroller node is in: scroll(nearest))
	axis    string
	inset   string
}

// newProgress is a timeline of k's.
func (m *motion) newProgress(k progressKey) *progress {
	if m.progress == nil {
		m.progress = map[int]*progress{}
	}
	m.lastID++
	p := &progress{id: m.lastID, key: k}
	m.progress[p.id] = p
	return p
}

// take has p's time as the page is laid out and scrolled now; it reports
// whether it changed.
func (z *Zero) take(p *progress) bool {
	was := *p
	z.measureProgress(p)
	return was.on != p.on || was.now != p.now || was.start != p.start || was.end != p.end || was.at != p.at || was.size != p.size ||
		was.inset != p.inset || was.src != p.src || was.axis != p.axis
}

func (z *Zero) measureProgress(p *progress) {
	p.on, p.now, p.src = false, 0, nil
	pg, n := z.page, p.key.node
	if pg == nil || n == nil || z.cur == nil {
		return
	}
	of := n
	if generated(n) {
		of = n.Pseudo.Of // (the pseudo-element's box isn't told apart from its element's)
	}
	box := pg.BoxOf(of)
	root := scrollingElement(z.cur.dom)
	axis := p.key.axis
	var c *layout.Box // the scroller; nil for the viewport
	switch {
	case p.key.view || p.key.nearest:
		if box == nil {
			return
		}
		c = pg.ScrollParent(box)
		if generated(n) && !p.key.view && layoutScrolls(pg, box) {
			c = box
		}
		// The nearest that scrolls on the axis, as the nearest of all has
		// that run.
		across := pg.AcrossAxis(c, axis)
		if axis = "y"; across {
			axis = "x"
		}
		for c != nil && !layout.ScrollsOn(c, across) {
			c = pg.ScrollParent(c)
		}
		if p.src = root; c != nil {
			p.src = c.Node
		}
	case n.Is(atom.Html) || n == root:
		p.src = n
	default:
		if box == nil {
			return
		}
		p.src, c = n, box
	}
	a, ok := pg.ScrollAxisOf(c, axis, z.viewX(), z.scrollY)
	if !ok {
		return
	}
	p.axis = a
	p.start, p.end = 0, a.Most
	if p.key.view {
		x, y, w, h := box.X, box.Y, box.W, box.H
		if box.Kind == layout.Inline {
			r, ok := pg.RectOf(of)
			if !ok {
				return
			}
			x, y, w, h = r[0], r[1], r[2], r[3]
		}
		p.at, p.size = a.Place(x, y, w, h)
		in, _ := style.ParseTimelineInset(p.key.inset)
		for i := range in {
			if in[i].IsAuto() {
				p.inset[i] = a.Pad[i]
			} else {
				p.inset[i] = float64(in[i].Resolve(float32(a.Port)))
			}
		}
		p.start, p.end = p.at-a.Port+p.inset[1], p.at+p.size-p.inset[0]
	}
	if p.end == p.start || a.Most <= 0 {
		return
	}
	p.on, p.now = true, (a.At-p.start)/(p.end-p.start)*100
}

// scrollingElement is what the viewport's scrolling is of: the root
// element, or in quirks mode, the body.
func scrollingElement(d *dom.Document) *dom.Node {
	if d.Quirks {
		b := d.Body()
		// (it scrolls itself if the page's overflow is <html>'s)
		if b == nil {
			return nil
		}
		if own := style.Of(b); own != nil && ownOverflow(own.Style) {
			if up := style.Of(d.DocumentElement()); up != nil && ownOverflow(up.Style) {
				return nil
			}
		}
		return b
	}
	return d.DocumentElement()
}

func ownOverflow(s *style.Style) bool {
	return s.OverflowX != "visible" && s.OverflowX != "clip" || s.OverflowY != "visible" && s.OverflowY != "clip"
}

func layoutScrolls(pg *layout.Page, b *layout.Box) bool {
	_, ok := pg.ScrollAxisOf(b, "y", 0, 0)
	return ok
}

// named are the px scrolled where p's range name starts and ends.
func (p *progress) named(name string) (from, to float64) {
	if !p.key.view {
		return p.start, p.end
	}
	port := p.axis.Port
	inStart := p.at - port + p.inset[1]                      // its start at the view's end
	inEnd := p.at + p.size - port + p.inset[1]               // its end there
	outStart, outEnd := p.at-p.inset[0], p.end               // its start, and its end, at the view's start
	full, last := min(outStart, inEnd), max(outStart, inEnd) // where it's all in view (or fills it)
	switch name {
	case "contain":
		return full, last
	case "entry":
		return inStart, full
	case "exit":
		return last, outEnd
	case "entry-crossing":
		return inStart, inEnd
	case "exit-crossing":
		return outStart, outEnd
	case "scroll":
		return 0, p.axis.Most
	}
	return p.start, p.end
}

// percent is where r is on p.
func (p *progress) percent(r style.TimelineRange) float64 {
	if p.end == p.start {
		if !p.key.view {
			return float64(r.At.Resolve(100)) - float64(r.At.Resolve(0)) // (not laid out: what's known without)
		}
		return 0
	}
	from, to := p.named(r.Name)
	px := float64(r.At.Resolve(0))
	at := from + px + (float64(r.At.Resolve(100))-px)/100*(to-from)
	return (at - p.start) / (p.end - p.start) * 100
}

// span is an animation-range on p, in percent.
func (p *progress) span(start, end string) (from, to float64) {
	to = 100
	if start != "" && start != "normal" {
		if r, ok := style.ParseTimelineRange(start, false); ok {
			from = p.percent(r)
		}
	}
	if end != "" && end != "normal" {
		if r, ok := style.ParseTimelineRange(end, true); ok {
			to = p.percent(r)
		}
	}
	return from, to
}

// atEnd says whether p's scroller is at one end or the other: there,
// what an animation comes to at its ends still shows.
func (p *progress) atEnd() bool {
	return p.axis.At <= 0.01 || p.axis.At >= p.axis.Most-0.01
}

// fitted is timing t made to fill a span of a progress timeline (in
// percent): its times keep their proportions, and an auto duration takes
// all there is.
func (t animTiming) fitted(span float64) animTiming {
	iters := t.Iterations
	span = max(0, span)
	if t.Infinite {
		t.Delay, t.EndDelay, t.Duration = 0, 0, 0
		return t
	}
	if t.Auto {
		t.Delay, t.EndDelay, t.Duration = 0, 0, 0
		if iters > 0 {
			t.Duration = span / iters
		}
		return t
	}
	whole := t.Delay + t.Duration*iters + t.EndDelay
	if whole <= 0 || math.IsInf(whole, 1) {
		t.Delay, t.EndDelay, t.Duration = 0, 0, 0
		return t
	}
	k := span / whole
	t.Delay, t.EndDelay, t.Duration = t.Delay*k, t.EndDelay*k, t.Duration*k
	return t
}

// held is local kept to t's end, going at rate (or its start, going back):
// an animation finished stands there. What takes no time shows there too.
func (t *animTiming) held(local, rate float64, atEnd bool) (float64, bool) {
	end := t.Delay + t.Duration*t.Iterations + t.EndDelay
	if rate > 0 && local > end {
		local = end
	}
	return local, atEnd || end == 0
}

// takeProgress takes the timelines' times for a frame.
func (z *Zero) takeProgress(d *zeroDoc) bool {
	if d == nil || d.motion == nil || len(d.motion.progress) == 0 {
		return false
	}
	m, changed := d.motion, false
	for id, p := range m.progress {
		if n := p.key.node; n != nil && !p.scripted(m) && !m.uses(p) {
			delete(m.progress, id)
			continue
		}
		if z.take(p) {
			changed = true
		}
	}
	if changed {
		m.progressRev++
		if e := z.scriptsOn(); e != nil && e.d == d {
			e.timelinesMoved()
		}
	}
	return changed
}

// timelinesMoved notes that timelines scripts may be waiting on moved:
// their animations are brought up to date at the next frame.
func (e *scriptEnv) timelinesMoved() {
	if len(e.d.motion.told) > 0 {
		e.progMoved = true
		e.z.restyled()
	}
}

// progressFrame takes the timelines' times at the start of a frame, before
// its callbacks.
func (e *scriptEnv) progressFrame() {
	z := e.z
	if e.d == nil || e.d != z.cur || e.d.motion == nil || len(e.d.motion.progress) == 0 {
		return
	}
	z.scriptLayout()
	z.takeProgress(e.d)
	if e.progMoved {
		e.progMoved = false
		e.runTimelines()
	}
}

// settleProgress takes the timelines' times after d's laid out, and steps
// and lays out again what they moved.
func (z *Zero) settleProgress(d *zeroDoc, again func()) {
	if z.laying || !z.takeProgress(d) {
		return
	}
	changes, moving := z.motionTick(d)
	z.moving = z.moving || moving
	if len(changes) == 0 || z.page.Restyle(changes) {
		return
	}
	again()
	if z.takeProgress(d) {
		z.moving = true // (once a frame: the rest at the next)
	}
}

// newTimeline is a script's timeline: its id.
func (z *Zero) newTimeline(d *zeroDoc, view bool, n *dom.Node, axis, inset string) int {
	if d == nil {
		return 0
	}
	m := z.motionOf(d)
	p := m.newProgress(progressKey{view: view, node: n, axis: axis, inset: inset})
	if d == z.cur {
		z.scriptLayout()
		z.take(p)
	}
	return m.tell(p)
}

// progressState is a timeline as scripts read it.
type progressState struct {
	Now   *float64 `json:"now"`
	Start float64  `json:"start"` // px
	End   float64  `json:"end"`
	View  bool     `json:"view"`
	Axis  string   `json:"axis"`
	Edge  bool     `json:"edge"` // its scroller is at one end or the other
}

func (z *Zero) timelineState(d *zeroDoc, id int, nodes bool) (s progressState, src, node *dom.Node) {
	if d == nil || d.motion == nil || d.motion.progress[id] == nil {
		return
	}
	p := d.motion.progress[id]
	if nodes && d == z.cur {
		// (what it's of now, not as of the frame)
		z.scriptLayout()
		q := *p
		z.measureProgress(&q)
		p = &q
	}
	s = progressState{Start: p.start, End: p.end, View: p.key.view, Axis: p.key.axis}
	if p.on {
		now := p.now
		s.Now, s.Edge = &now, p.atEnd()
	}
	if src = p.src; src == nil && !p.key.view && !p.key.nearest {
		src = p.key.node
	}
	if node = p.key.node; node != nil && node.Pseudo != nil {
		node = node.Pseudo.Of
	}
	if src != nil && src.Pseudo != nil {
		src = src.Pseudo.Of
	}
	return s, src, node
}

// timelineSpan is an animation-range on timeline id, in percent.
func (z *Zero) timelineSpan(d *zeroDoc, id int, start, end string) [2]float64 {
	if d == nil || d.motion == nil || d.motion.progress[id] == nil {
		return [2]float64{0, 100}
	}
	from, to := d.motion.progress[id].span(start, end)
	return [2]float64{from, to}
}

// timelineRange reads one side of an animation-range for scripts: its
// range's name and its offset as CSS text; ok false if it isn't one.
func timelineRange(v string, end bool) (name, at string, ok bool) {
	r, ok := style.ParseTimelineRange(v, end)
	if !ok {
		return "", "", false
	}
	if r.Normal {
		return "normal", "", true
	}
	if name = r.Name; name == "" {
		name = "none"
	}
	return name, r.At.String(), true
}

// scripted says whether scripts have p.
func (p *progress) scripted(m *motion) bool { return m.told[p.id] }

// uses says whether an animation goes by p.
func (m *motion) uses(p *progress) bool {
	for _, em := range m.els {
		for _, a := range em.anims {
			if a.by == p {
				return true
			}
		}
	}
	return false
}

// tell gives scripts p to know by its id from here on.
func (m *motion) tell(p *progress) int {
	if m.told == nil {
		m.told = map[int]bool{}
	}
	m.told[p.id] = true
	return p.id
}

// timelineFor is the timeline n's animation a goes by: doc, the
// document's; else p, nil for none.
func (z *Zero) timelineFor(m *motion, n *dom.Node, a *anim) (p *progress, doc bool) {
	v, had := a.a.Timeline, a.by
	defer func() {
		if a.by != had {
			a.rev++ // (scripts' objects are told)
		}
	}()
	switch v {
	case "", "auto":
		a.by = nil
		return nil, true
	case "none":
		a.by = nil
		return nil, false
	}
	k, ok := z.timelineKey(n, v)
	if !ok {
		a.by = nil
		return nil, false
	}
	if a.by != nil && a.by.key == k {
		return a.by, false
	}
	if v[0] == '-' {
		// (one a name declares is one, whoever goes by it)
		for _, q := range m.progress {
			if q.key == k && q.declared {
				a.by = q
				return q, false
			}
		}
	}
	a.by = m.newProgress(k)
	a.by.declared = v[0] == '-'
	z.take(a.by)
	return a.by, false
}

// timelineKey is what n's animation-timeline v names.
func (z *Zero) timelineKey(n *dom.Node, v string) (k progressKey, ok bool) {
	fn, args, isFn := cutFunc(v)
	switch {
	case isFn && fn == "scroll":
		k.axis = "block"
		scroller := "nearest"
		for _, w := range args {
			switch w {
			case "root", "self", "nearest":
				scroller = w
			default:
				k.axis = w
			}
		}
		k.node = n
		switch scroller {
		case "root":
			k.node = scrollingElement(z.cur.dom)
		case "nearest":
			k.nearest = true
		}
		return k, k.node != nil
	case isFn && fn == "view":
		k = progressKey{view: true, node: n, axis: "block", inset: "auto"}
		in := ""
		for _, w := range args {
			switch w {
			case "block", "inline", "x", "y":
				k.axis = w
			default:
				if in != "" {
					in += " "
				}
				in += w
			}
		}
		if in != "" {
			k.inset = in
		}
		return k, true
	}
	// A name: n's own, or the nearest of its ancestors', or one in the
	// tree of an ancestor whose timeline-scope takes it in.
	for p := n; p != nil; p = flatUp(p) {
		c := style.Of(p)
		if c == nil || c.Style == nil {
			continue
		}
		if d, ok := c.Style.Timeline(v); ok {
			return declaredKey(p, d), true
		}
		if c.Style.ScopesTimeline(v) {
			var found []progressKey
			var walk func(q *dom.Node)
			walk = func(q *dom.Node) {
				for k := q.FirstChild; k != nil; k = k.Next {
					if k.Type != dom.ElementNode {
						continue
					}
					kc := style.Of(k)
					if kc == nil || kc.Style == nil || kc.Style.Display.Kind == style.DisplayNone {
						continue
					}
					if d, ok := kc.Style.Timeline(v); ok {
						found = append(found, declaredKey(k, d))
					}
					if kc.Style.ScopesTimeline(v) {
						continue // (its own)
					}
					walk(k)
					if s := k.Shadow(); s != nil {
						walk(s)
					}
				}
			}
			walk(p)
			if len(found) == 1 {
				return found[0], true
			}
			return k, false // (none, or no telling which)
		}
	}
	return k, false
}

func declaredKey(n *dom.Node, d style.DeclaredTimeline) progressKey {
	if d.View {
		return progressKey{view: true, node: n, axis: d.Axis, inset: d.Inset}
	}
	return progressKey{node: n, axis: d.Axis}
}

func flatUp(n *dom.Node) *dom.Node {
	if n.Pseudo != nil {
		return n.Pseudo.Of
	}
	return dom.FlatParentElement(n)
}

// cutFunc is a computed function's name and its arguments' words.
func cutFunc(v string) (name string, args []string, ok bool) {
	if v == "" || v[len(v)-1] != ')' {
		return "", nil, false
	}
	i := 0
	for i < len(v) && v[i] != '(' {
		i++
	}
	name, v = v[:i], v[i+1:len(v)-1]
	depth, from := 0, 0
	for j := 0; j <= len(v); j++ {
		if j == len(v) || v[j] == ' ' && depth == 0 {
			if j > from {
				args = append(args, v[from:j])
			}
			from = j + 1
			continue
		}
		switch v[j] {
		case '(':
			depth++
		case ')':
			depth--
		}
	}
	return name, args, true
}

// animateBy is animate for an animation that goes by timeline p (nil: by
// none, standing at its start).
func (z *Zero) animateBy(m *motion, n *dom.Node, a *anim, s *style.Style, p *progress) (applied, running bool) {
	sp := animSpec{Rate: 1}
	sp.Timing = animTiming{Delay: a.a.Delay * 1000, Duration: a.a.Duration * 1000, Iterations: a.a.Iterations,
		Auto: a.a.AutoDuration, Direction: a.a.Direction, Fill: a.a.Fill}
	if math.IsInf(a.a.Iterations, 1) {
		sp.Timing.Infinite, sp.Timing.Iterations = true, 0
	}
	local, edge := 0.0, false
	if p != nil {
		if !p.on {
			a.hold = nil
			return false, false
		}
		from, to := p.span(a.a.RangeStart, a.a.RangeEnd)
		sp.Timing = sp.Timing.fitted(to - from)
		local, edge = sp.Timing.held(p.now-from, 1, p.atEnd())
		a.ranged(from, to, p)
	}
	if a.a.Paused {
		if a.hold == nil {
			at := local
			a.hold = &at
			a.rev++
		}
		local = *a.hold
	} else {
		a.hold = nil
	}
	if p != nil {
		z.progressPhases(m, n, a, local, &sp.Timing)
	}
	f, ok := effectProgress(&sp, style.Linear, local, edge)
	if !ok {
		return false, false
	}
	z.animateAt(m, n, a, s, f)
	return true, false
}

// ranged has a's keyframes that are along p's ranges where those are
// between from and to.
func (a *anim) ranged(from, to float64, p *progress) {
	if a.frames == nil || !a.frames.HasNamed {
		return
	}
	was := a.tracksFor
	a.tracksFor = trackRange{p, from, to, p.start, p.end, p.at, p.size}
	if was == a.tracksFor && a.tracks != nil {
		return
	}
	a.tracks = tracksOn(a.frames, func(name string, at float64) (float64, bool) {
		if !p.key.view || to == from {
			return 0, false
		}
		return (p.percent(style.TimelineRange{Name: name, At: style.Pct(float32(at * 100))}) - from) / (to - from), true
	})
}

// trackRange is what a's tracks' named offsets were worked out for.
type trackRange struct {
	p                              *progress
	from, to, start, end, at, size float64
}

// progressPhases queues the events local brings (in percent), as
// animPhases does: scrolled back, an animation starts and ends again.
func (z *Zero) progressPhases(m *motion, n *dom.Node, a *anim, local float64, t *animTiming) {
	active := t.Duration * t.Iterations
	phase := 1
	switch {
	case local < t.Delay:
		phase = 0
	case local >= t.Delay+active && !(local == t.Delay+active && a.by != nil && a.by.atEnd()):
		phase = 2
	}
	// (events' elapsed times are in seconds: a percentage has none that
	// means much)
	const sec = 1e-4
	it := 0.0
	if t.Duration > 0 {
		it = math.Floor(max(0, min(local-t.Delay, active)) / t.Duration)
	}
	send := func(typ string, at float64) {
		m.eventAt(n, typ, a.a.Name, at*sec, z.timelineNow(), &cssAnim{n: n, a: a})
	}
	was := a.phase
	if !a.started && phase != 0 && was == 0 {
		send("animationstart", 0)
		a.started = true
		if phase == 2 {
			send("animationend", active)
		}
	} else if was != phase {
		switch {
		case phase == 1 && was == 0:
			send("animationstart", 0)
		case phase == 1 && was == 2:
			send("animationstart", active)
		case phase == 2 && was == 1:
			send("animationend", active)
		case phase == 2 && was == 0:
			send("animationstart", 0)
			send("animationend", active)
		case phase == 0 && was == 1:
			send("animationend", 0)
		case phase == 0 && was == 2:
			send("animationstart", active)
			send("animationend", 0)
		}
	} else if phase == 1 && it != a.iter {
		send("animationiteration", it*t.Duration)
	}
	a.phase, a.iter, a.local = phase, it, local*sec
}

// local is where script animation sa is in its own time now, and the
// timing and timeline it goes by: on a progress timeline, in percent.
func (z *Zero) scriptLocal(m *motion, sa *scriptAnim) (sp *animSpec, local float64, ok, running, edge bool) {
	sp = &sa.spec
	if sp.TL == 0 {
		local, ok, running = sa.local(z.timelineNow())
		if sp.Timing.Auto {
			t := *sp
			t.Timing.Duration = 0
			sp = &t
		}
		return sp, local, ok, running, false
	}
	p := m.progress[sp.TL]
	if p == nil || sa.off {
		return sp, 0, false, false, false
	}
	from, to := p.span(sp.RangeStart, sp.RangeEnd)
	t := *sp
	t.Timing = sp.Timing.fitted(to - from)
	if sp.Hold != nil && (p.on || !sp.Auto || sp.Start == nil) {
		return &t, *sp.Hold, p.on || sp.Hold != nil, false, p.on && p.atEnd()
	}
	if sp.Start == nil || !p.on {
		return &t, 0, false, false, false
	}
	start := *sp.Start
	if sp.Auto {
		if start = from; sp.Rate < 0 {
			start = to
		}
	}
	sa.a.ranged(from, to, p)
	local, edge = t.Timing.held((p.now-start)*sp.Rate, sp.Rate, p.atEnd())
	return &t, local, true, false, edge
}
