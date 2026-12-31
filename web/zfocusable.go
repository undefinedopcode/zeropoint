package web

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// showsFor says whether n shows as far as its styles go: what's hidden
// can't have the focus.
func showsFor(n *dom.Node) bool {
	if n.Is(atom.Area) {
		if n = n.AreaImage(); n == nil { // (never drawn itself)
			return false
		}
	}
	for x := n; x != nil; x = dom.FlatParentElement(x) {
		c := style.Of(x)
		if c == nil {
			// (in what isn't shown, whose styles aren't worked out; or what
			// has none yet, just made)
			continue
		}
		if c.Display.Kind == style.DisplayNone {
			return false
		}
		if x == n && c.Visibility != "visible" && c.Visibility != "" || x != n && c.ContentVisibility == "hidden" {
			return false
		}
	}
	return true
}

// dropFocus takes the focus from an element that's stopped being one that
// can have it since: hidden, disabled, inert.
func (z *Zero) dropFocus() {
	lost := func() bool {
		n := z.focusEl
		if n == nil || !n.Connected() || z.cur == nil || n.Doc() != z.cur.dom {
			return false
		}
		if dom.Inert(n) || !showsFor(n) {
			return true
		}
		if p := z.focusPart; p != nil {
			return z.page != nil && z.page.PartBox(p) == nil || p.Pseudo.Off
		}
		if n.IsFrame() || n.Is(atom.Object) || n.Is(atom.Embed) || dom.IsPicker(n) || dom.PickerIn(n) != nil {
			return false
		}
		if ok, _ := focusable(n); !ok {
			return true
		}
		f := z.fieldAt(n)
		return f != nil && f.disabled
	}
	if !lost() {
		return
	}
	z.post(func() {
		if n := z.focusEl; lost() {
			z.target.from = n // (Tab goes on from there)
			z.setFocus(nil, false)
		}
	})
}

// focusRemoved: what had the focus, or something it was in, has left the
// page, from being in from after what's now before it. It's told of
// nothing; Tab goes on from there.
func (z *Zero) focusRemoved(prev, from *dom.Node) {
	n := z.focusEl
	if n == nil || n.Connected() && n.Doc() == z.cur.dom {
		return
	}
	z.setState(z.focusHolder(), dom.Focus, false)
	z.setState(z.focusHolder(), dom.FocusVisible, false)
	z.focusEl, z.focusPart = nil, nil
	z.holdFocus(nil)
	for prev != nil && prev.LastChild != nil {
		prev = prev.LastChild
	}
	if prev == nil {
		prev = from
	}
	z.target.from = prev
	z.restyled()
}

// autofocus gives the focus to the first element with autofocus that can
// have it, by when they came to the page: once for a page (and those in
// its frames), at the start of a frame, if nothing has it and it isn't at
// a fragment's element.
func (z *Zero) autofocus(d *zeroDoc) {
	if !d.dom.Autofocus || d.autoAll && len(d.autoQ) == 0 || d != z.cur {
		return
	}
	top := z.top()
	if top.cur == nil || top.cur.autoDone {
		d.autoQ, d.autoNot = nil, nil
		return
	}
	if e := z.scriptsOn(); e != nil && e.sheetsComing > 0 {
		return
	}
	if top.focusEl != nil || top.frameFocus != nil || z.focusEl != nil {
		top.cur.autoDone = true
		return
	}
	if !d.autoAll {
		d.autoLook(nil)
		d.autoAll = !d.partial && !d.coming.Load()
	}
	if z.target.el != nil || !z.sameOriginUp() || !z.featuresByThemselves() {
		d.autoQ = nil
		return
	}
	for x := z; x != top; x = x.host.parent {
		if x.host.parent.target.el != nil {
			d.autoQ = nil
			return
		}
	}
	z.scriptStyled()
	for len(d.autoQ) > 0 {
		n := d.autoQ[0]
		d.autoQ = d.autoQ[1:]
		if !n.Connected() || n.Doc() != d.dom {
			continue
		}
		if to := z.canFocus(n); to != nil {
			top.cur.autoDone = true
			d.autoQ, d.autoNot = nil, nil
			z.focusOn(to, true, true)
			return
		}
	}
}

// autoDone says whether autofocus has had its turn.
func (e *scriptEnv) autoDone() bool {
	top := e.z.top()
	return top.cur != nil && top.cur.autoDone
}

// autoLook puts the elements with autofocus not seen yet in d's queue for
// it, in the tree's order; those in n, just put in, last.
func (d *zeroDoc) autoLook(n *dom.Node) {
	add := func(x *dom.Node) {
		if x.Type == dom.ElementNode && x.HasAttr("autofocus") && !d.autoNot[x] {
			if d.autoNot == nil {
				d.autoNot = map[*dom.Node]bool{}
			}
			d.autoNot[x] = true
			d.autoQ = append(d.autoQ, x)
		}
	}
	if n == nil || len(d.autoNot) == 0 {
		eachFlat(d.dom.Root, n, add)
	}
	if n != nil {
		eachFlat(n, nil, func(x *dom.Node) {
			if d.autoNot[x] {
				delete(d.autoNot, x)
				d.autoQ = slices.DeleteFunc(d.autoQ, func(o *dom.Node) bool { return o == x })
			}
			add(x)
		})
	}
}

// eachFlat calls f for n and what's in it, shadow trees too, but not not
// and what's in that.
func eachFlat(n, not *dom.Node, f func(*dom.Node)) {
	if n == not {
		return
	}
	f(n)
	if r := n.Shadow(); r != nil {
		eachFlat(r, not, f)
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		eachFlat(c, not, f)
	}
}

// canFocus is what focusing n would give the focus to: it, or what its
// shadow root has it go to; nil if nothing can take it.
func (z *Zero) canFocus(n *dom.Node) *dom.Node {
	if r := n.Shadow(); r != nil && r.ShadowInfo().DelegatesFocus {
		if n = focusDelegate(n); n == nil {
			return nil
		}
	} else if ok, _ := focusable(n); !ok {
		return nil
	}
	if f := z.fieldAt(n); f != nil && f.disabled || !showsFor(n) {
		return nil
	}
	return n
}

// framesFocused has the pages z is in say its frame has the focus.
func (z *Zero) framesFocused() {
	for x := z; x.host != nil && x.host.parent != nil; x = x.host.parent {
		p := x.host.parent
		f := p.frames[x.host.el]
		if f == nil || p.frameFocus == f {
			continue
		}
		if p.focusEl != nil && p.focusEl != f.el {
			p.setFocus(nil, false)
		} else if e := p.scriptsOn(); e != nil {
			e.interestFocus(nil)
		}
		p.frameFocusTo(f)
	}
}

// featuresByThemselves says whether what a page does by itself (autofocus)
// is let: not in a frame sandboxed without scripts.
func (z *Zero) featuresByThemselves() bool {
	for x := z; x != nil && x.host != nil; x = x.host.parent {
		if x.sandboxed("allow-scripts") {
			return false
		}
	}
	return true
}

// sameOriginUp says whether every page z's is in is of its origin.
func (z *Zero) sameOriginUp() bool {
	for x := z; x != nil; x = x.host.parent {
		if !x.sameOriginAsTop() {
			return false
		}
		if x.host == nil {
			break
		}
	}
	return true
}

// focusTarget is what focusing the first thing in n focuses, by its
// children (or its shadow tree): the first that can be, or (auto) the
// first with autofocus.
func (z *Zero) focusTarget(n *dom.Node, auto bool) *dom.Node {
	var first *dom.Node
	n.Walk(func(x *dom.Node) bool {
		if first != nil {
			return false
		}
		if x == n || x.Type != dom.ElementNode || auto && !x.HasAttr("autofocus") {
			return true
		}
		to := z.canFocus(x)
		if to == nil {
			return true
		}
		first = to
		return false
	})
	return first
}
