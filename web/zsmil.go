package web

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/smil"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// SVG's animation elements in the page (<animate>, <set>,
// <animateTransform>, <animateMotion>): each outermost <svg> has a
// timeline (web/internal/smil), stepped once a frame; what its animations
// make of their targets is put over the targets' attributes and styles
// (dom.Anim), which are styled and drawn by it.

// smilDoc is a document's.
type smilDoc struct {
	gen   int // the document's AnimationsGen and Shape, when last read
	shape uint64
	roots map[*dom.Node]*smilRoot
	els   map[*dom.Node]*smilEl
	moved []*dom.Node // what's animated now
	bases map[*dom.Node]map[string]string
	timer *stopTimer
	live  bool // something runs
}

// smilRoot is an outermost <svg>'s timeline: it began at began, or if it's
// paused (or hasn't begun) stands still.
type smilRoot struct {
	svg    *dom.Node
	tl     smil.Timeline
	began  time.Time
	on     bool
	paused bool
}

type smilEl struct {
	n      *dom.Node
	a      *smil.Anim
	root   *smilRoot
	timing string // the attributes its timing is of
	order  int
}

// runs says whether any of them do now: a frame is wanted for the next
// step.
func (s *smilDoc) runs() bool { return s != nil && s.live }

func (r *smilRoot) now() float64 {
	if !r.on || r.paused {
		return r.tl.Now
	}
	return max(r.tl.Now, time.Since(r.began).Seconds())
}

// smilTarget is what an animation element animates.
func smilTarget(d *dom.Document, n *dom.Node) *dom.Node {
	if h, ok := n.SVGHref(); ok {
		id, ok := strings.CutPrefix(strings.TrimSpace(h), "#")
		if !ok {
			return nil
		}
		if t := d.ByID(id); t != nil && t.Namespace == "svg" {
			return t
		}
		return nil
	}
	if p := n.ParentElement(); p != nil && p.Namespace == "svg" {
		return p
	}
	return nil
}

var smilTiming = []string{"begin", "end", "dur", "repeatDur", "repeatCount", "min", "max", "restart", "fill"}

// smilRead reads d's animations again if its tree has changed.
func (z *Zero) smilRead(d *zeroDoc) *smilDoc {
	s := d.smil
	if s == nil {
		if !d.dom.HasAnimations() {
			return nil
		}
		s = &smilDoc{gen: -1, roots: map[*dom.Node]*smilRoot{}, els: map[*dom.Node]*smilEl{}, bases: map[*dom.Node]map[string]string{}}
		d.smil = s
	}
	if s.gen == d.dom.AnimationsGen && s.shape == d.dom.Shape {
		return s
	}
	s.gen, s.shape = d.dom.AnimationsGen, d.dom.Shape
	seen := map[*dom.Node]bool{}
	var added []*smilEl
	for i, n := range d.dom.Animations() {
		svg := n.Parent
		for p := svg; p != nil && p.Type == dom.ElementNode && p.Namespace == "svg"; p = p.Parent {
			svg = p
		}
		if !isSVGTag(svg, "svg") {
			continue
		}
		chosen := true
		for p := n; p != svg && chosen; p = p.Parent {
			chosen = svgChosen(p)
		}
		if !chosen {
			continue
		}
		seen[n] = true
		r := s.roots[svg]
		if r == nil {
			r = &smilRoot{svg: svg}
			r.tl.Base = func(_ *smil.Anim, id string) *smil.Anim {
				if el := s.els[d.dom.ByID(id)]; el != nil {
					return el.a
				}
				return nil
			}
			s.roots[svg] = r
		}
		var b strings.Builder
		for _, k := range smilTiming {
			if v, ok := n.Lookup(k); ok {
				b.WriteString(k + "=" + v + "\x00")
			}
		}
		el := s.els[n]
		if el != nil && el.root != r {
			el.root.tl.Remove(el.a)
			el = nil
		}
		if el == nil || el.timing != b.String() {
			if el == nil {
				el = &smilEl{n: n, a: &smil.Anim{Key: n}, root: r}
				s.els[n] = el
			}
			el.timing = b.String()
			readTiming(n, el.a)
			added = append(added, el)
		}
		el.order = i
	}
	for n, el := range s.els {
		if !seen[n] {
			el.root.tl.Remove(el.a)
			delete(s.els, n)
		}
	}
	// (all known before any's timed: they name each other)
	for _, el := range added {
		el.root.tl.Add(el.a)
	}
	return s
}

// readTiming gives a its element's timing attributes.
func readTiming(n *dom.Node, a *smil.Anim) {
	a.Begin = []smil.Cond{{Repeat: -1}}
	if v, ok := n.Lookup("begin"); ok && strings.TrimSpace(v) != "" {
		a.Begin = smil.ParseConds(v)
	}
	v, ok := n.Lookup("end")
	a.End, a.HasEnd = smil.ParseConds(v), ok && strings.TrimSpace(v) != ""
	clock := func(k string, def float64) float64 {
		if t, ok := smil.ParseClock(n.Attr(k)); ok {
			return t
		}
		return def
	}
	if a.Dur = clock("dur", smil.Indefinite); a.Dur <= 0 {
		a.Dur = smil.Indefinite
	}
	if a.RepeatDur = clock("repeatDur", smil.Indefinite); a.RepeatDur <= 0 {
		a.RepeatDur = smil.Indefinite
	}
	a.Min, a.Max = clock("min", 0), clock("max", smil.Indefinite)
	if a.Max <= 0 {
		a.Max = smil.Indefinite
	}
	a.Count = 0
	if v := strings.TrimSpace(n.Attr("repeatCount")); v == "indefinite" {
		a.Count = smil.Indefinite
	} else if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && !math.IsInf(f, 0) {
		a.Count = f
	}
	a.Restart = smil.Always
	switch n.Attr("restart") {
	case "whenNotActive":
		a.Restart = smil.WhenNotActive
	case "never":
		a.Restart = smil.Never
	}
	a.Freeze = n.Attr("fill") == "freeze"
}

// smilTick steps d's animations to now, and puts what they make of their
// targets on them, to be styled.
func (z *Zero) smilTick(d *zeroDoc) {
	s := z.smilRead(d)
	if s == nil {
		return
	}
	e := z.jsOf(d)
	loaded := e == nil && !d.partial || e != nil && e.d == d && e.ready == "complete"
	next := smil.Unresolved
	s.live = false
	for svg, r := range s.roots {
		if !svg.Connected() {
			delete(s.roots, svg)
			continue
		}
		if !r.on {
			if !loaded {
				continue // (it's at 0 till the page has loaded)
			}
			r.on, r.began = true, time.Now().Add(-time.Duration(r.tl.Now*float64(time.Second)))
		}
		if r.paused {
			continue
		}
		z.smilTold(d, r.tl.Step(r.now()))
		switch t := r.tl.Next(); {
		case t <= r.tl.Now:
			s.live = true
		case smil.Finite(t):
			next = min(next, t-r.tl.Now)
		}
	}
	z.smilApply(d)
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.live && next < 1e6 {
		s.timer = z.waits.after(time.Duration(next*float64(time.Second))+time.Millisecond, z.restyled)
	}
}

// smilTold tells the page (and those that wait for them) of what happened
// to animations.
func (z *Zero) smilTold(d *zeroDoc, evs []smil.Event) {
	e := z.jsOf(d)
	for _, ev := range evs {
		n := ev.Anim.Key.(*dom.Node)
		if ev.Name == "repeatEvent" {
			z.smilEvent(d, n, "repeatEvent", ev.N, ev.T)
		} else {
			z.smilEvent(d, n, ev.Name, -1, ev.T)
		}
		if e != nil && e.d == d {
			e.post(func() { // (to those that listen by then)
				if e.wants(ev.Name) || e.wants(strings.TrimSuffix(ev.Name, "Event")) {
					e.fire(n, &jsEvent{typ: ev.Name, kind: "Event", trusted: true})
				}
			})
		}
	}
}

// smilEvent begins and ends the animations that wait for an event at n (or
// in it), at t in its timeline.
func (z *Zero) smilEvent(d *zeroDoc, n *dom.Node, typ string, repeat int, t float64) {
	s := d.smil
	if s == nil || n == nil {
		return
	}
	for _, el := range s.els {
		at := func(cs []smil.Cond, add func(*smil.Anim, float64)) {
			for _, c := range cs {
				if c.Kind != smil.AtEvent || c.Event != typ && !(c.Event+"Event" == typ) || c.Repeat >= 0 && c.Repeat != repeat {
					continue
				}
				on := smilTarget(d.dom, el.n)
				if c.Base != "" {
					on = d.dom.ByID(c.Base)
				}
				for x := n; x != nil; x = x.HostParent() {
					if x == on {
						if t < 0 {
							add(el.a, el.root.now()+c.Offset)
						} else {
							add(el.a, t+c.Offset)
						}
						z.restyled()
						break
					}
				}
			}
		}
		at(el.a.Begin, el.root.tl.BeginAt)
		at(el.a.End, el.root.tl.EndAt)
	}
}

// smilHeard is smilEvent, for an event the page was told of.
func (e *scriptEnv) smilHeard(n *dom.Node, typ string) {
	if e.d != nil && (e.d.smil != nil || e.d.dom.HasAnimations()) && !strings.HasSuffix(typ, "Event") {
		e.z.smilRead(e.d)
		e.z.smilEvent(e.d, n, typ, -1, -1)
	}
}

// smilApply puts what the animations now make of their targets on them.
func (z *Zero) smilApply(d *zeroDoc) {
	s := d.smil
	type one struct {
		el *smilEl
		st smil.State
	}
	on := map[*dom.Node][]one{}
	var targets []*dom.Node
	for _, el := range s.els {
		st := el.a.At(el.root.tl.Now)
		if !st.On {
			continue
		}
		t := smilTarget(d.dom, el.n)
		if t == nil {
			continue
		}
		if on[t] == nil {
			targets = append(targets, t)
		}
		on[t] = append(on[t], one{el, st})
	}
	was := s.moved
	s.moved = nil
	attrs := false // (that change more than a picture)
	for _, t := range targets {
		list := on[t]
		// (the later begun over the earlier)
		slices.SortFunc(list, func(a, b one) int {
			return cmp.Or(cmp.Compare(a.st.Begin, b.st.Begin), cmp.Compare(a.el.order, b.el.order))
		})
		an := &dom.Anim{}
		vals := map[string]string{}
		var names []string
		for _, o := range list {
			if o.el.n.Tag == "animateMotion" {
				if m, ok := z.smilMotion(d, o.el.n, o.st, an.Motion); ok {
					an.Motion = m
				}
				continue
			}
			name := strings.TrimSpace(o.el.n.Attr("attributeName"))
			if i := strings.IndexByte(name, ':'); i >= 0 && name[i+1:] == "href" {
				if name != "xlink:href" || t.HasAttr("href") {
					continue // (no attribute it has, or not the one it goes by)
				}
				name = "href"
			}
			if name == "" || strings.HasPrefix(name, "on") {
				continue
			}
			base, ok := vals[name]
			if !ok {
				base = z.smilBase(d, t, name)
			}
			v, ok := z.smilValue(d, t, o.el.n, name, base, o.st)
			if !ok {
				continue
			}
			if _, ok := vals[name]; !ok {
				names = append(names, name)
			}
			vals[name] = v
		}
		for _, name := range names {
			if style.SVGAnimated(t, name) {
				an.Props = append(an.Props, dom.AnimProp{Name: name, Value: vals[name]})
				continue
			}
			if an.Attrs == nil {
				an.Attrs = map[string]string{}
			}
			an.Attrs[name] = vals[name]
		}
		if len(names) == 0 && an.Motion == "" {
			continue
		}
		s.moved = append(s.moved, t)
		old := t.Anim
		if t.SetAnim(an) {
			attrs = attrs || smilLays(t) && (len(an.Attrs) > 0 || old != nil && len(old.Attrs) > 0)
		}
	}
	for _, t := range was {
		if !slices.Contains(s.moved, t) {
			attrs = attrs || smilLays(t) && t.Anim != nil && len(t.Anim.Attrs) > 0
			t.SetAnim(nil)
			delete(s.bases, t)
		}
	}
	if attrs {
		d.needs.add(dueTree)
	}
}

// smilBase is what target t's name is without animations.
func (z *Zero) smilBase(d *zeroDoc, t *dom.Node, name string) string {
	if !style.SVGAnimated(t, name) {
		if name == "href" {
			h, _ := t.SVGHref()
			return h
		}
		if !t.HasAttr(name) {
			return smilDefault(name)
		}
		return t.Attr(name)
	}
	if v, ok := d.smil.bases[t][name]; ok && t.Anim != nil {
		return v
	}
	v := t.Attr(name)
	if c := style.Of(t); c != nil {
		if x, ok := style.Value(c.Style, name); ok && x != "" {
			v = x
		}
	}
	if d.smil.bases[t] == nil {
		d.smil.bases[t] = map[string]string{}
	}
	d.smil.bases[t][name] = v
	return v
}

// smilDefault is an attribute's value where there's none, to animate from.
func smilDefault(name string) string {
	switch smilKinds[name] {
	case "length", "number", "angle":
		return "0"
	}
	return ""
}

// smilKinds are the attributes whose values can be between others.
var smilKinds = func() map[string]string {
	m := map[string]string{"d": "path", "points": "points", "viewBox": "numbers", "orient": "angle"}
	for kind, names := range map[string]string{
		"length": "x y width height cx cy r rx ry x1 y1 x2 y2 fx fy fr refX refY markerWidth markerHeight startOffset textLength stroke-width " +
			"stroke-dashoffset font-size letter-spacing word-spacing",
		"lengths": "dx dy stroke-dasharray",
		"color":   "fill stroke color stop-color flood-color lighting-color",
		"number": "opacity fill-opacity stroke-opacity stop-opacity flood-opacity stroke-miterlimit offset pathLength k1 k2 k3 k4 scale seed bias " +
			"divisor surfaceScale diffuseConstant specularConstant specularExponent azimuth elevation z pointsAtX pointsAtY pointsAtZ " +
			"limitingConeAngle slope intercept amplitude exponent",
		"integer": "numOctaves targetX targetY",
		"numbers": "rotate tableValues values stdDeviation baseFrequency radius kernelMatrix kernelUnitLength order",
	} {
		for _, n := range strings.Fields(names) {
			m[n] = kind
		}
	}
	return m
}()

// smilKind is how values of target t's attribute name are worked with.
func (z *Zero) smilKind(d *zeroDoc, t *dom.Node, name string) smil.Kind {
	kind := smilKinds[name]
	if isSVGTag(t, "text") || isSVGTag(t, "tspan") {
		if name == "x" || name == "y" {
			kind = "lengths"
		}
	}
	w, h := 0.0, 0.0
	if e := z.jsOf(d); e != nil && (kind == "length" || kind == "lengths") {
		w, h = e.svgViewport(t)
	}
	base := math.Sqrt((w*w + h*h) / 2)
	switch name {
	case "x", "width", "cx", "rx", "dx", "x1", "x2", "fx", "refX", "markerWidth":
		base = w
	case "y", "height", "cy", "ry", "dy", "y1", "y2", "fy", "refY", "markerHeight":
		base = h
	}
	px := func(s string) (float64, bool) {
		if s = strings.TrimSpace(s); !strings.Contains(s, "(") && strings.ContainsAny(s, " \t\n") {
			return 0, false
		}
		if v, ok := smilNum(strings.TrimSpace(s)); ok {
			return v, true
		}
		if d.styler == nil {
			return 0, false
		}
		return d.styler.UserLength(t, strings.TrimSpace(s), base)
	}
	switch kind {
	case "length":
		return smilLength{px}
	case "lengths":
		return smil.Vector{Parse: func(s string) []float64 {
			f := splitList(s)
			out := make([]float64, 0, len(f))
			for _, x := range f {
				v, ok := px(x)
				if !ok {
					return nil
				}
				out = append(out, v)
			}
			return out
		}, Write: joinNums}
	case "number", "integer":
		return smil.Vector{Parse: func(s string) []float64 {
			s = strings.TrimSpace(s)
			by := 1.0
			if p, ok := strings.CutSuffix(s, "%"); ok {
				s, by = p, .01
			}
			v, ok := smilNum(s)
			if !ok {
				return nil
			}
			return []float64{v * by}
		}, Write: func(v []float64) string {
			if kind == "integer" {
				return smil.Num(math.Round(v[0]))
			}
			return smil.Num(v[0])
		}}
	case "numbers", "points":
		return smil.Vector{Parse: func(s string) []float64 {
			f := splitList(s)
			out := make([]float64, 0, len(f))
			for _, x := range f {
				v, ok := smilNum(x)
				if !ok {
					return nil
				}
				out = append(out, v)
			}
			switch name {
			case "stdDeviation", "baseFrequency", "radius", "order", "kernelUnitLength":
				if len(out) == 1 { // (the second is the first)
					out = append(out, out[0])
				}
			}
			if name == "viewBox" && len(out) != 4 || name == "points" && len(out)%2 != 0 {
				return nil
			}
			return out
		}, Write: joinNums}
	case "angle":
		return smilAngle{}
	case "color":
		var cur style.Color
		if c := style.Of(t); c != nil {
			cur = c.Color
		}
		parse := func(s string) []float64 {
			s = strings.TrimSpace(s)
			c, ok := style.ParseColor(s)
			if ts := css.Tokenize(s); len(ts) == 1 && ts[0].Kind == css.Ident && strings.EqualFold(ts[0].Value, "currentcolor") {
				c, ok = cur, true
			}
			if !ok {
				return nil
			}
			return []float64{float64(c.R), float64(c.G), float64(c.B), float64(c.A)}
		}
		return smilPaint{smil.Vector{Parse: parse, Write: func(v []float64) string {
			// (not rounded: more may be added)
			c := func(x float64) string { return strconv.FormatFloat(min(1, max(0, x))*255, 'f', 4, 64) }
			if v[3] >= 1 {
				return fmt.Sprintf("rgb(%s, %s, %s)", c(v[0]), c(v[1]), c(v[2]))
			}
			return fmt.Sprintf("rgba(%s, %s, %s, %.4f)", c(v[0]), c(v[1]), c(v[2]), max(0, v[3]))
		}}}
	case "path":
		return smilPath{}
	}
	return smil.Words{}
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' })
}

func joinNums(v []float64) string {
	out := make([]string, len(v))
	for i, x := range v {
		out[i] = smil.Num(x)
	}
	return strings.Join(out, " ")
}

// smilLength is lengths: between two of one unit in it, else in the unit
// of the nearer.
type smilLength struct {
	px func(string) (float64, bool)
}

func (k smilLength) Valid(v string) bool { _, ok := k.px(v); return ok }

func lengthUnit(s string) string {
	s = strings.TrimSpace(s)
	return strings.ToLower(s[len(strings.TrimRight(s, "%abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")):])
}

func (k smilLength) of(v float64, unit string) string {
	if one, ok := k.px("1" + unit); ok && one != 0 && unit != "" {
		return smil.Num(v/one) + unit
	}
	return smil.Num(v)
}

func (k smilLength) Mix(a, b string, t float64) (string, bool) {
	x, ok := k.px(a)
	y, ok2 := k.px(b)
	u := lengthUnit(a)
	if t >= .5 {
		u = lengthUnit(b)
	}
	return k.of(x+(y-x)*t, u), ok && ok2
}

func (k smilLength) Add(a, b string, n float64) (string, bool) {
	x, ok := k.px(a)
	y, ok2 := k.px(b)
	return k.of(x+n*y, lengthUnit(b)), ok && ok2
}

func (k smilLength) Dist(a, b string) float64 {
	x, _ := k.px(a)
	y, _ := k.px(b)
	return math.Abs(x - y)
}

// smilPaint is colours, and paints that aren't (none, url()), which don't
// mix.
type smilPaint struct{ smil.Vector }

func (k smilPaint) Valid(v string) bool {
	v = strings.TrimSpace(v)
	return k.Vector.Valid(v) || v == "none" || v == "inherit" || strings.HasPrefix(v, "url(")
}

// smilAngle is a marker's orient: angles, and auto.
type smilAngle struct{}

func (smilAngle) deg(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	for _, u := range []struct {
		name string
		by   float64
	}{{"deg", 1}, {"grad", .9}, {"rad", 180 / math.Pi}, {"turn", 360}, {"", 1}} {
		if p, ok := strings.CutSuffix(s, u.name); ok {
			v, ok := smilNum(p)
			return v * u.by, ok
		}
	}
	return 0, false
}

func (k smilAngle) Valid(v string) bool {
	_, ok := k.deg(v)
	return ok || v == "auto" || v == "auto-start-reverse"
}

func (k smilAngle) Mix(a, b string, t float64) (string, bool) {
	x, ok := k.deg(a)
	y, ok2 := k.deg(b)
	return smil.Num(x + (y-x)*t), ok && ok2
}

func (k smilAngle) Add(a, b string, n float64) (string, bool) {
	x, ok := k.deg(a)
	y, ok2 := k.deg(b)
	return smil.Num(x + n*y), ok && ok2
}

func (k smilAngle) Dist(a, b string) float64 {
	x, _ := k.deg(a)
	y, _ := k.deg(b)
	return math.Abs(x - y)
}

// smilPath is path data.
type smilPath struct{}

func (smilPath) Valid(string) bool                         { return true }
func (smilPath) Mix(a, b string, t float64) (string, bool) { return style.BlendPathText(a, b, t) }
func (smilPath) Add(a, b string, n float64) (string, bool) { return style.AddPathText(a, b, n) }
func (smilPath) Dist(a, b string) float64                  { return 0 }

// smilValues reads an animation element's values.
func smilValues(n *dom.Node, mode string) *smil.Values {
	v := &smil.Values{Mode: cmp.Or(n.Attr("calcMode"), mode), Sum: n.Attr("additive") == "sum", Accumulate: n.Attr("accumulate") == "sum"}
	get := func(k string) *string {
		if s, ok := n.Lookup(k); ok {
			return &s
		}
		return nil
	}
	if s, ok := n.Lookup("values"); ok && n.Tag != "set" {
		v.List = smil.ParseList(s)
	}
	if v.To = get("to"); n.Tag != "set" {
		v.From, v.By = get("from"), get("by")
	}
	bad := false
	if s, ok := n.Lookup("keyTimes"); ok {
		v.Times = smil.ParseTimes(s, true)
		bad = v.Times == nil && v.Mode != "paced"
	}
	if s, ok := n.Lookup("keySplines"); ok && v.Mode == "spline" {
		v.Splines = smil.ParseSplines(s)
		bad = bad || v.Splines == nil
	}
	if s, ok := n.Lookup("keyPoints"); ok && n.Tag == "animateMotion" {
		v.Points = smil.ParseTimes(s, false)
	}
	if bad {
		return nil
	}
	return v
}

// smilValue is what animation element n makes of target t's name.
func (z *Zero) smilValue(d *zeroDoc, t, n *dom.Node, name, base string, st smil.State) (string, bool) {
	v := smilValues(n, "linear")
	if v == nil {
		return "", false
	}
	switch n.Tag {
	case "set":
		if v.To == nil {
			return "", false
		}
		if k := z.smilKind(d, t, name); !k.Valid(*v.To) {
			return "", false
		}
		return *v.To, true
	case "animateTransform":
		if name != "transform" && name != "gradientTransform" && name != "patternTransform" {
			return "", false
		}
		return smilTransform(n, v, base, st)
	}
	if name == "transform" || name == "gradientTransform" || name == "patternTransform" {
		return "", false
	}
	k := z.smilKind(d, t, name)
	if _, ok := k.(smilPath); ok && v.List == nil && v.From == nil && (strings.TrimSpace(base) == "" || strings.TrimSpace(base) == "none") {
		return "", false // (nothing to go from)
	}
	// inherit is what the parent has.
	inherit := func(s string) string {
		if strings.TrimSpace(s) != "inherit" {
			return s
		}
		p := t.ParentElement()
		if p == nil {
			return s
		}
		if name == "d" && d.styler != nil {
			return strings.TrimSuffix(strings.TrimPrefix(d.styler.SVGValue(p, name), `path("`), `")`)
		}
		return z.smilBase(d, p, name)
	}
	for _, p := range []**string{&v.From, &v.To, &v.By} {
		if *p != nil {
			*p = strPtr(inherit(**p))
		}
	}
	for i := range v.List {
		v.List[i] = inherit(v.List[i])
	}
	x, ok := v.At(k, st, base)
	if _, path := k.(smilPath); path && ok && (v.Sum || v.By != nil && v.From == nil && v.List == nil) && strings.TrimSpace(base) != "" {
		// (what can't be added to it leaves it)
		if _, ok := k.Mix(base, x, .5); !ok {
			return base, true
		}
	}
	return x, ok
}

// smilTransform is <animateTransform>'s.
func smilTransform(n *dom.Node, v *smil.Values, base string, st smil.State) (string, bool) {
	typ := cmp.Or(n.Attr("type"), "translate")
	size := map[string]int{"translate": 2, "scale": 2, "rotate": 3, "skewX": 1, "skewY": 1}[typ]
	if size == 0 {
		return "", false
	}
	k := smil.Vector{Parse: func(s string) []float64 {
		f := splitList(s)
		out := make([]float64, 0, size)
		for _, x := range f {
			x, ok := smilNum(x)
			if !ok {
				return nil
			}
			out = append(out, x)
		}
		switch {
		case len(out) == 0 || len(out) > size || typ == "rotate" && len(out) == 2:
			return nil
		case typ == "scale" && len(out) == 1:
			out = append(out, out[0])
		}
		for len(out) < size {
			out = append(out, 0)
		}
		return out
	}, Write: joinNums}
	// (added, it's one more in the list; to alone is from none of it)
	sum := v.Sum || v.By != nil && v.From == nil && v.List == nil
	w := *v
	w.Sum = false
	zero := map[bool]string{true: "1", false: "0"}[typ == "scale"]
	if w.List == nil && w.From == nil {
		if w.To != nil {
			w.From = &zero
			if typ != "scale" {
				w.From = new(string)
				*w.From = "0"
			}
		} else if w.By != nil {
			nought := "0"
			w.From, w.To, w.By = &nought, w.By, nil
		}
	}
	x, ok := w.At(k, st, zero)
	if !ok {
		return "", false
	}
	x = typ + "(" + x + ")"
	if sum && strings.TrimSpace(base) != "" {
		x = strings.TrimSpace(base) + " " + x
	}
	return x, true
}

// smilMotion is <animateMotion>'s transform, over under.
func (z *Zero) smilMotion(d *zeroDoc, n *dom.Node, st smil.State, under string) (string, bool) {
	v := smilValues(n, "paced")
	if v == nil {
		return "", false
	}
	var segs []icon.Seg
	path := false
	for k := n.FirstChild; k != nil; k = k.Next {
		if !isSVGTag(k, "mpath") {
			continue
		}
		if h, ok := k.SVGHref(); ok {
			if p := d.dom.ByID(strings.TrimPrefix(h, "#")); p != nil && strings.HasPrefix(h, "#") {
				segs, path = z.smilOutline(d, p), true
			}
		}
		break
	}
	if p, ok := n.Lookup("path"); ok && !path {
		segs, _ = icon.ParsePath(p)
		path = true
	}
	var x, y, turn float64
	at := func(p *polyline, f float64) { x, y, turn = p.at(f) }
	switch {
	case path:
		p := newPolyline(flattenSegs(segs))
		if len(p.pts) == 0 {
			return "", false
		}
		f := st.Pos
		if v.Points != nil {
			// (keyPoints say how far along the path it is at each time)
			if len(v.Points) != len(v.Times) {
				return "", false
			}
			w := smil.Values{Times: v.Times, Splines: v.Splines, Mode: v.Mode}
			for _, k := range v.Points {
				w.List = append(w.List, smil.Num(k))
			}
			if w.Mode == "paced" {
				w.Mode = "linear"
			}
			s, ok := w.At(smil.Vector{Parse: func(s string) []float64 { f, _ := strconv.ParseFloat(s, 64); return []float64{f} }, Write: joinNums}, smil.State{Pos: st.Pos}, "")
			if !ok {
				return "", false
			}
			f, _ = strconv.ParseFloat(s, 64)
		} else if v.Mode != "paced" {
			f = p.byVertex(segs, v, st.Pos)
		}
		at(p, f)
		if v.Mode == "discrete" && v.Points == nil {
			// (at one of its points, which a move to may be)
			i, ok := v.Step(len(segs), st.Pos)
			if !ok {
				return "", false
			}
			if s := segs[i]; s.Op == icon.CubeTo {
				x, y = s.P[2].X, s.P[2].Y
			} else if s.Op != icon.Close {
				x, y = s.P[0].X, s.P[0].Y
			} else {
				for ; i > 0 && segs[i].Op != icon.MoveTo; i-- {
				}
				x, y = segs[i].P[0].X, segs[i].P[0].Y
			}
		}
		if v.Accumulate && st.Iter > 0 {
			ex, ey, _ := p.at(1)
			x, y = x+ex*st.Iter, y+ey*st.Iter
		}
	default:
		k := smil.Vector{Parse: func(s string) []float64 {
			f := splitList(s)
			if len(f) != 2 {
				return nil
			}
			a, ok := smilNum(f[0])
			b, ok2 := smilNum(f[1])
			if !ok || !ok2 {
				return nil
			}
			return []float64{a, b}
		}, Write: joinNums}
		w := *v
		w.Sum = false
		if v.List == nil && v.From == nil && v.By != nil {
			w.From, w.To, w.By = strPtr("0 0"), v.By, nil
		}
		s, ok := w.At(k, st, "0 0")
		if !ok {
			return "", false
		}
		p := k.Parse(s)
		x, y = p[0], p[1]
		// (which way it's going: by where it is a moment on)
		near := st
		near.Pos = min(1, st.Pos+1e-4)
		q := p
		if s, ok := w.At(k, near, "0 0"); ok {
			q = k.Parse(s)
		}
		if near.Pos = max(0, st.Pos-1e-4); q[0] == p[0] && q[1] == p[1] {
			if s, ok := w.At(k, near, "0 0"); ok {
				p, q = k.Parse(s), p
			}
		}
		turn = math.Atan2(q[1]-p[1], q[0]-p[0]) * 180 / math.Pi
	}
	switch r := strings.TrimSpace(n.Attr("rotate")); r {
	case "auto":
	case "auto-reverse":
		turn += 180
	default:
		turn, _ = smilNum(r)
	}
	m := icon.Affine{1, 0, 0, 1, x, y}
	if turn != 0 {
		sin, cos := math.Sincos(turn * math.Pi / 180)
		m = icon.Affine{cos, sin, -sin, cos, x, y}
	}
	if v.Sum && under != "" {
		var u icon.Affine
		for i, f := range strings.Fields(under) {
			u[i], _ = strconv.ParseFloat(f, 64)
		}
		m = u.Mul(m)
	}
	out := make([]string, len(m))
	for i, f := range m {
		out[i] = strconv.FormatFloat(f, 'g', -1, 64)
	}
	return strings.Join(out, " "), true
}

func strPtr(s string) *string { return &s }

// polyline is a path in short lines, with how far along each point is.
type polyline struct {
	pts  []icon.Point
	far  []float64
	jump []bool // (a point moved to, not drawn to)
}

func newPolyline(subs [][]icon.Point) *polyline {
	p := &polyline{}
	d := 0.0
	for _, s := range subs {
		for i, q := range s {
			if i > 0 {
				d += math.Hypot(q.X-s[i-1].X, q.Y-s[i-1].Y)
			}
			p.pts, p.far, p.jump = append(p.pts, q), append(p.far, d), append(p.jump, i == 0)
		}
	}
	return p
}

// at is where fraction f of the path's length is, and which way it goes
// there, in degrees.
func (p *polyline) at(f float64) (x, y, turn float64) {
	n := len(p.pts)
	d := f * p.far[n-1]
	i, _ := slices.BinarySearch(p.far, d)
	i = min(max(i, 1), n-1)
	for i < n-1 && (p.jump[i] || p.far[i] == p.far[i-1]) {
		i++
	}
	for i > 0 && (p.jump[i] || p.far[i] == p.far[i-1]) {
		i--
	}
	if i <= 0 {
		return p.pts[n-1].X, p.pts[n-1].Y, 0
	}
	a, b := p.pts[i-1], p.pts[i]
	t := min(1, max(0, (d-p.far[i-1])/(p.far[i]-p.far[i-1])))
	return a.X + (b.X-a.X)*t, a.Y + (b.Y-a.Y)*t, math.Atan2(b.Y-a.Y, b.X-a.X) * 180 / math.Pi
}

// byVertex is how far along the path pos is where the path's commands are
// the values (calcMode linear, discrete and spline).
func (p *polyline) byVertex(segs []icon.Seg, v *smil.Values, pos float64) float64 {
	total := p.far[len(p.far)-1]
	if total == 0 {
		return 0
	}
	var list []string
	for i := range segs {
		q := newPolyline(flattenSegs(segs[:i+1]))
		if segs[i].Op == icon.MoveTo && i > 0 {
			continue
		}
		d := 0.0
		if len(q.far) > 0 {
			d = q.far[len(q.far)-1]
		}
		list = append(list, strconv.FormatFloat(d/total, 'g', -1, 64))
	}
	w := smil.Values{List: list, Times: v.Times, Splines: v.Splines, Mode: v.Mode}
	s, ok := w.At(smil.Vector{Parse: func(s string) []float64 { f, _ := strconv.ParseFloat(s, 64); return []float64{f} }, Write: joinNums}, smil.State{Pos: pos}, "")
	if !ok {
		return pos
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// ---------------------------------------------------------- for scripts --

// smilSetup gives the SVG DOM's script smil(el, op, a): an animation
// element's or an <svg>'s, and smilAttr(el, name): an attribute's animated
// value, or null.
func (e *scriptEnv) smilSetup() {
	e.hostObj.SetOperation("smilAttr", 2, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil && n.Anim != nil {
			name := c.Arg(1).String()
			if v, ok := n.Animated(name); ok {
				return e.vm.ToValue(v)
			}
		}
		return js.Null
	})
	e.hostObj.SetOperation("smil", 3, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Null
		}
		o := e.envOf(n)
		if o == nil || o.d == nil {
			return js.Null
		}
		return e.vm.ToValue(o.smilOp(n, c.Arg(1).String(), c.Arg(2).ToNumber()))
	})
}

func (e *scriptEnv) smilOp(n *dom.Node, op string, a float64) any {
	z, d := e.z, e.d
	if op == "target" {
		return e.wrap(smilTarget(d.dom, n))
	}
	s := z.smilRead(d)
	if n.Tag == "svg" {
		if s == nil {
			// (nothing's animated: its clock runs all the same)
			s = &smilDoc{gen: -1, roots: map[*dom.Node]*smilRoot{}, els: map[*dom.Node]*smilEl{}, bases: map[*dom.Node]map[string]string{}}
			d.smil = s
		}
		r := s.roots[n]
		if r == nil {
			r = &smilRoot{svg: n}
			r.tl.Base = func(_ *smil.Anim, id string) *smil.Anim {
				if el := s.els[d.dom.ByID(id)]; el != nil {
					return el.a
				}
				return nil
			}
			if r.on = e.ready == "complete"; r.on {
				r.began = time.Now()
			}
			s.roots[n] = r
		}
		switch op {
		case "paused":
			return r.paused
		case "pause":
			if !r.paused {
				t := r.now()
				z.smilTold(d, r.tl.Step(t))
				r.paused = true
			}
		case "unpause":
			if r.paused {
				r.paused = false
				r.began = time.Now().Add(-time.Duration(r.tl.Now * float64(time.Second)))
			}
		case "now":
			return r.now()
		case "seek":
			t := max(0, a)
			z.scriptStyled() // (what lengths are of)
			z.scriptLayout()
			z.smilTold(d, r.tl.Seek(t))
			r.began = time.Now().Add(-time.Duration(min(t, 1e9) * float64(time.Second)))
			z.smilApply(d)
		}
		z.restyled()
		return nil
	}
	if s == nil || s.els[n] == nil {
		return nil
	}
	el := s.els[n]
	switch op {
	case "start":
		if t, ok := el.a.Start(); ok {
			return t
		}
		return nil
	case "dur":
		if smil.Finite(el.a.Dur) {
			return el.a.Dur
		}
		return nil
	case "begin":
		el.root.tl.BeginAt(el.a, el.root.now()+a)
	case "end":
		if a > 0 || el.a.Active() { // (one that isn't running has nothing to end)
			el.root.tl.EndAt(el.a, el.root.now()+a)
		}
	}
	z.restyled()
	return nil
}

// smilOutline is the outline of what an <mpath> names.
func (z *Zero) smilOutline(d *zeroDoc, n *dom.Node) []icon.Seg {
	if e := z.jsOf(d); e != nil {
		return e.svgOutline(n)
	}
	segs, _ := icon.ParsePath(n.AttrNow("d"))
	return segs
}

// smilNum is a plain number (no unit).
func smilNum(s string) (float64, bool) {
	if s == "" || strings.Trim(s, "0123456789+-.eE") != "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// jsOf is d's scripting, if it has any (it may not be shown yet).
func (z *Zero) jsOf(d *zeroDoc) *scriptEnv {
	if z.js != nil && z.js.d == d {
		return z.js
	}
	return nil
}

// smilLays says whether t's attributes are the page's layout's concern:
// others change only the picture of the <svg> it's in.
func smilLays(t *dom.Node) bool {
	return isSVGTag(t, "foreignObject") || isSVGTag(t, "svg") && outermostSVG(t)
}
