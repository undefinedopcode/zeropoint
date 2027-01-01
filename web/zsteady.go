package web

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll anchoring, as Chrome's: what's in view stays where it is as the
// page above it grows (an ad come late, a picture's size). What stays is
// kept till its container is scrolled; it isn't followed if it, or what
// it's in, was moved by its own style (style.MovedBy), or something in the
// container was taken out of its flow, or put back in it.

// steady is what stays in a scroll container.
type steady struct {
	n    *dom.Node
	at   [2]float32 // where the container was scrolled to then
	from float32    // where it was in it, before the page is laid out again
	was  []steadyStyle
}

// steadyStyle is an element what stays is in, or is, and its style.
type steadyStyle struct {
	n *dom.Node
	s *style.Computed
}

// scrolledTo is where container n (nil: the viewport) is scrolled to.
func (z *Zero) scrolledTo(n *dom.Node) [2]float32 {
	if n == nil {
		return [2]float32{z.scrollX, z.scrollY}
	}
	return z.scrolls[n]
}

// scrolledNow is scrolledTo for scripts: the page laid out first, as that may
// move it. (Not if it's at its start: nothing
// does then, but what snaps, or has something to start at.)
func (z *Zero) scrolledNow(n *dom.Node) [2]float32 {
	if at := z.scrolledTo(n); at != [2]float32{} || n == nil && z.rightOrigin() || n != nil && z.page == nil || style.SnapSaid.Load() || style.AimSaid.Load() {
		z.scriptLayout()
		if n != nil && z.page != nil && !z.page.Scrolls(n) && !z.fieldAt(n).typedIn() {
			return [2]float32{} // (it keeps where it was, for when it scrolls again)
		}
		if f := z.fieldAt(n); n != nil && f.typedIn() {
			return z.fieldScrolledTo(f)
		}
		return z.scrolledTo(n)
	}
	return [2]float32{}
}

// steadyBefore notes where what stays is, in each container that's scrolled:
// d is about to be laid out again.
func (z *Zero) steadyBefore(d *zeroDoc) {
	if z.page == nil || z.cur != d || z.restoreSet {
		z.steadies, z.steadyOlds = nil, nil
		return
	}
	for c := range z.steadies {
		if z.atStart(c) {
			delete(z.steadies, c)
		}
	}
	z.steadyNote(d.styler.Changes)
	olds := z.steadyOlds
	z.steadyOlds = nil
	note := func(c *dom.Node) {
		if z.atStart(c) {
			return
		}
		at, s := z.scrolledTo(c), z.steadies[c]
		if s == nil || s.at != at || !s.n.Connected() {
			n := z.page.Steady(c, at, z.typedIn())
			if n == nil {
				delete(z.steadies, c)
				return
			}
			s = &steady{n: n, at: at}
			if z.steadies == nil {
				z.steadies = map[*dom.Node]*steady{}
			}
			z.steadies[c] = s
		}
		var ok bool
		if s.from, ok = z.page.SteadyAt(c, s.n); !ok {
			delete(z.steadies, c)
			return
		}
		s.was = s.was[:0]
		for n := s.n; n != nil; n = dom.FlatParent(n) {
			if n.Type == dom.ElementNode {
				was, ok := olds[n]
				if !ok {
					was = style.Of(n)
				}
				s.was = append(s.was, steadyStyle{n, was})
			}
			if n == c {
				break
			}
		}
	}
	note(nil)
	for c := range z.scrolls {
		note(c)
	}
}

// steadyNote keeps the styles changes were from, as the page is laid out
// with them.
func (z *Zero) steadyNote(changes []style.Change) {
	if len(changes) == 0 || z.scrollX == 0 && z.scrollY == 0 && len(z.scrolls) == 0 {
		return
	}
	if z.steadyOlds == nil {
		z.steadyOlds = map[*dom.Node]*style.Computed{}
	}
	for _, c := range changes {
		if _, ok := z.steadyOlds[c.Node]; !ok {
			z.steadyOlds[c.Node] = c.Old
		}
	}
}

// atStart says whether container c isn't scrolled the way its lines go on:
// nothing's to stay then.
func (z *Zero) atStart(c *dom.Node) bool {
	at := z.scrolledTo(c)
	if at == [2]float32{} && (c != nil || !z.rightOrigin()) {
		return true
	}
	if z.page.LinesRun(c) == "top" {
		return at[1] == 0
	}
	if c == nil && z.rightOrigin() {
		return z.fromRight == 0
	}
	return at[0] == 0
}

// typedIn is what's being typed in, if anything is: it stays before what's
// first in view.
func (z *Zero) typedIn() *dom.Node {
	n := z.focusEl
	if n == nil || z.js == nil {
		return nil
	}
	if f := z.form; f != nil && f.byNode[n] != nil {
		if f.byNode[n].kind == fieldText || f.byNode[n].kind == fieldTextArea {
			return n
		}
		return nil
	}
	if e, h := z.editing(); e != nil {
		if at := e.ed.sel.EC; h.Contains(at) {
			return at // (where the caret is)
		}
		return h
	}
	return nil
}

// steadyAfter scrolls what was laid out again so that what's to stay does.
func (z *Zero) steadyAfter(d *zeroDoc) {
	flowed := d.styler.Reflowed
	d.styler.Reflowed = nil
	for c, s := range z.steadies {
		now, ok := z.page.SteadyAt(c, s.n)
		if !ok {
			delete(z.steadies, c)
			continue
		}
		stay := !slices.ContainsFunc(flowed, func(n *dom.Node) bool { return c == nil || inFlat(n, c) })
		for _, w := range s.was {
			st := style.Of(w.n)
			if st == nil || w.s == nil {
				continue
			}
			if st.SaidValue("overflow-anchor") == "none" {
				stay = false
				break
			}
			if w.s != st && style.MovedBy(w.s, st) {
				stay = false
			}
		}
		if !stay { // (another's looked for next time)
			delete(z.steadies, c)
			continue
		}
		if by := now - s.from; by > 1.0/64 || by < -1.0/64 {
			z.steadyMove(c, by)
			s.at = z.scrolledTo(c)
		}
	}
	z.holdScrolls()
}

// scrollsGone forgets where what's in n, which was taken out of the page,
// is scrolled to: it's at its start if it's put back.
func (z *Zero) scrollsGone(n *dom.Node) {
	for c := range z.scrolls {
		x := c
		for x != nil && x != n {
			x = x.HostParent()
		}
		if x == n {
			z.stopGlide(c)
			delete(z.scrolls, c)
			delete(z.steadies, c)
		}
	}
}

// holdScrolls keeps what's scrolled in the page within what it has now.
func (z *Zero) holdScrolls() {
	for c, at := range z.scrolls {
		if at == [2]float32{} {
			continue
		}
		// (what's shorter now is scrolled back to its end, for good)
		if !z.page.Scrolls(c) {
			continue // (a field's is its own; one that doesn't scroll for now keeps it)
		}
		if to := z.page.ScrollIn(c, at, true); to != at {
			z.scrolls[c] = to
			if s := z.steadies[c]; s != nil && s.at == at {
				s.at = to
			}
			z.scrolledIn(c)
			z.shifted(c)
		}
	}
}

// shifted has scrollend told at container c (nil: the viewport), which a
// layout scrolled, unless it's on its way somewhere: that's to end yet.
func (z *Zero) shifted(c *dom.Node) {
	if z.glideOf(c) == nil {
		z.scrollEnded(c)
	}
}

// inFlat says whether n is in c, as the page is shown.
func inFlat(n, c *dom.Node) bool {
	for ; n != nil; n = dom.FlatParent(n) {
		if n == c {
			return true
		}
	}
	return false
}

// steadyMove scrolls container c on by by, the way its lines go on, and
// where it's on its way to with it.
func (z *Zero) steadyMove(c *dom.Node, by float32) {
	was, i := z.scrolledTo(c), 1
	to := was
	if z.page.LinesRun(c) != "top" {
		i = 0
	}
	to[i] += by
	if z.js != nil {
		z.js.shifts.hold(c, i, by)
	}
	if c == nil {
		if i == 1 {
			to[1] = max(0, min(to[1], z.page.Height-z.laid.h))
			z.scrollY = to[1] // (placeScroll tells the page)
		} else if z.rightOrigin() {
			z.fromRight = max(0, z.fromRight-by)
			z.syncX()
			to = z.scrolledTo(nil)
			was[0] = to[0] - by
		} else {
			z.scrollX = to[0]
			z.syncX()
			to = z.scrolledTo(nil)
		}
	} else {
		if to = z.page.ScrollIn(c, to, true); to == was {
			return
		}
		z.scrolls[c] = to
		z.scrolledIn(c)
		z.shifted(c)
	}
	if g := z.glideOf(c); g != nil {
		by := to[i] - was[i]
		g.from[i], g.to[i], g.at[i] = g.from[i]+by, g.to[i]+by, g.at[i]+by
	}
}
