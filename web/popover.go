package web

// Popovers' share of the top layer, and the top layer as layout gets it.
// What popovers do (showPopover and the rest, auto popovers' stack,
// light dismiss) is the prelude's; here are their "showing" state
// (:popover-open), their place in the top layer, and the click on an
// invoker (a button with popovertarget), handed to the prelude.

import (
	js "github.com/undefinedopcode/zeropoint/web/internal/js"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// popState is a document's open popovers, in top layer order.
type popState struct {
	open []*dom.Node
	// source is each popover's source (the invoker, or showPopover's
	// source): its implicit anchor.
	source map[*dom.Node]*dom.Node
}

// popSource sets popover n's source (nil for none).
func (e *scriptEnv) popSource(n, src *dom.Node) {
	if src == nil {
		delete(e.pop.source, n)
		return
	}
	if e.pop.source == nil {
		e.pop.source = map[*dom.Node]*dom.Node{}
	}
	e.pop.source[n] = src
}

// implicitAnchor is element n's implicit anchor: a showing popover's
// source.
func (e *scriptEnv) implicitAnchor(n *dom.Node) *dom.Node {
	if n.State&dom.PopoverOpen == 0 {
		return nil
	}
	return e.pop.source[n]
}

// popSet shows or hides popover n: its state, and its place in the top
// layer (last when it's shown).
func (e *scriptEnv) popSet(n *dom.Node, on bool) { e.topSet(n, on, dom.PopoverOpen) }

// topSet puts n in the top layer (last) with state s (PopoverOpen, or
// Modal: a modal dialog's), or takes it out.
//
// What's taken out by its page stays till its overlay has transitioned, if
// it does.
func (e *scriptEnv) topSet(n *dom.Node, on bool, s dom.State) {
	if !on && n.Connected() && n.Doc() == e.d.dom && e.d == e.z.cur {
		e.z.scriptStyled() // (what it transitions from)
	}
	was := n.State & dom.InTop
	if c := style.Of(n); !on && was&^(s|dom.TopLeaving) == 0 && n.Connected() && n.Doc() == e.d.dom && !e.z.reduced && c != nil && c.Overlay == "auto" {
		n.SetStateReach(dom.TopLeaving, true, true, false, false, false, false)
		n.SetStateReach(s, false, false, false, false, false, true)
		e.topped()
		return
	}
	n.SetStateReach(dom.TopLeaving, false, true, false, false, false, false)
	for i, x := range e.pop.open {
		if x == n {
			e.pop.open = append(e.pop.open[:i], e.pop.open[i+1:]...)
			break
		}
	}
	if on || n.State&(dom.PopoverOpen|dom.Modal)&^s != 0 {
		e.pop.open = append(e.pop.open, n) // (or still there as the other)
	}
	n.SetStateReach(s, on, false, false, false, false, true)
	if on && (s != dom.PopoverOpen || !strings.EqualFold(n.Attr("popover"), "manual")) {
		e.z.shownOver(n)
	}
	e.topped()
}

// topped brings what goes by the top layer up to date with it.
func (e *scriptEnv) topped() {
	// The topmost modal dialog: the rest of the document is inert.
	d := e.d.dom
	d.Modal = nil
	for _, x := range e.pop.open {
		if x.State&dom.Modal != 0 && x.Connected() {
			d.Modal = x
		}
	}
	e.syncTop()
}

// popShowing says whether n is a showing popover. One that has left
// the document isn't (it's hidden as it goes, without events).
func (e *scriptEnv) popShowing(n *dom.Node) bool {
	if n.State&dom.PopoverOpen == 0 {
		return false
	}
	if !n.Connected() {
		e.popSet(n, false)
		return false
	}
	return true
}

// syncTop gives layout the top layer: fullscreen elements (on black),
// then open popovers.
func (e *scriptEnv) syncTop() {
	e.z.topSync()
}

// topTo puts the document's top layer in page pg.
func (e *scriptEnv) topTo(pg *layout.Page) {
	e.pop.open = slices.DeleteFunc(e.pop.open, func(n *dom.Node) bool { return n.State&(dom.InTop&^dom.Fullscreen) == 0 })
	pg.TopLayer = append(pg.TopLayer[:0], e.fs.top...)
	for _, n := range e.pop.open {
		if n.Connected() {
			pg.TopLayer = append(pg.TopLayer, n)
		}
	}
}

// popoverInvoker is the button whose activation a click on n is, if it
// has a popover target to act on: a <button> or an <input> button that
// has popovertarget (or an element set as its target) and that doesn't
// submit or reset a form.
func (z *Zero) popoverInvoker(n *dom.Node) *dom.Node {
	for x := element(n); x != nil && x.Type == dom.ElementNode; x = dom.FlatParentElement(x) {
		if x.Namespace != "" {
			continue
		}
		var typ string
		if x.State&dom.PopoverOpen != 0 && !x.Is(atom.Button) {
			return nil // (a click in a popover isn't on what that's in)
		}
		switch {
		case x.Is(atom.Button):
			typ = strings.ToLower(x.Attr("type"))
			if typ != "reset" && typ != "button" {
				typ = "submit"
			}
		case x.Is(atom.Input):
			switch typ = strings.ToLower(x.Attr("type")); typ {
			case "button", "submit", "reset", "image":
			default:
				return nil
			}
		default:
			continue
		}
		if typ != "button" && z.form != nil {
			if f := z.form.byNode[x]; f != nil && f.form != nil {
				return nil // (it submits or resets its form)
			}
		}
		return x
	}
	return nil
}

// popRemoved: n left the document; the popovers in it are hidden (no
// events: the spec's "hide popover" without firing them).
func (e *scriptEnv) popRemoved(n *dom.Node) {
	if len(e.pop.open) == 0 {
		return
	}
	for _, x := range append([]*dom.Node(nil), e.pop.open...) {
		if !x.Connected() || x.Doc() != e.d.dom {
			was := x.State&dom.PopoverOpen != 0
			e.topSet(x, false, dom.PopoverOpen|dom.Modal)
			if was && e.popGone != nil {
				e.guard("a popover's leaving", func() error {
					_, err := e.popGone(js.Undefined, e.wrap(x)) // (what's shown over it goes)
					return err
				})
			}
		}
	}
}

// popoverAttrChanged: n's popover attribute changed (from old, or none
// if !had); a showing popover whose type that changes is hidden, as
// by hidePopover.
func (e *scriptEnv) popoverAttrChanged(n *dom.Node, old string, had bool) {
	if n.State&dom.PopoverOpen == 0 {
		return
	}
	typ := func(v string, ok bool) string {
		switch v = strings.ToLower(v); {
		case !ok:
			return ""
		case v == "" || v == "auto":
			return "auto"
		case v == "hint":
			return "hint"
		}
		return "manual"
	}
	if typ(old, had) != typ(n.Attr("popover"), n.HasAttr("popover")) {
		if e.popTyped != nil {
			e.guard("a popover's change", func() error {
				_, err := e.popTyped(js.Undefined, e.wrap(n)) // (the prelude's: its events, its stack)
				return err
			})
		} else {
			e.popSet(n, false)
		}
	}
}

// interested tells the prelude that the pointer (kind "hover") or the focus
// ("focus") moved from old to n, for interestfor.
func (e *scriptEnv) interested(kind string, old, n *dom.Node) {
	if e.interest == nil || !e.d.dom.Interests {
		return
	}
	e.guard("interest", func() error {
		_, err := e.interest(js.Undefined, js.Str(kind), nodeValue(e, old), nodeValue(e, n))
		return err
	})
}

// interestFocus is interested for the focus, now on n, or nothing (nil), if
// it isn't in a frame.
func (e *scriptEnv) interestFocus(n *dom.Node) {
	if e.interest == nil || !e.d.dom.Interests {
		return
	}
	if f := e.z.frameFocus; n == nil && f != nil {
		n = f.el
	}
	if old := e.interestAt; old != n {
		e.interestAt = n
		e.interested("focus", old, n)
	}
}

func nodeValue(e *scriptEnv, n *dom.Node) js.Value {
	if n == nil {
		return js.Null
	}
	return e.wrap(n)
}
