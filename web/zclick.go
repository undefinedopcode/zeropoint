package web

import (
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// Clicks: a checkbox or a radio button is another state by the time its
// click event's told (onclick="show(this.checked)"), and has its old one
// back if a script cancels it; else input and change events follow.

// preClick is a checkbox or radio button a click has changed already.
type preClick struct {
	loose *dom.Node // one that's in no page: its attribute says (as .checked has it), and had said wasOn
	wasOn bool
	fm    *zform
	f     *zfield
	was   map[*zfield]bool // it, or its group: what was checked
	state dom.State        // n's (indeterminate)
	moved bool
}

// preClick changes n, about to be told of a click, if it's a checkbox or
// a radio button (nil: it's neither).
func (z *Zero) preClick(n *dom.Node) *preClick {
	if n == nil || !n.Is(atom.Input) {
		return nil
	}
	fm, f := z.form, z.fieldAt(n)
	if e := z.js; f == nil && e != nil && !e.closed {
		fm, f = e.field(n) // (one that's not in the page)
	}
	if f == nil {
		switch strings.ToLower(n.Attr("type")) {
		case "checkbox", "radio":
			p := &preClick{loose: n, wasOn: n.HasAttr("checked")}
			looseCheck(n, !p.wasOn || strings.EqualFold(n.Attr("type"), "radio"))
			return p
		}
		return nil
	}
	if f.kind != fieldCheck && f.kind != fieldRadio {
		return nil
	}
	p := &preClick{fm: fm, f: f, was: map[*zfield]bool{}, state: n.State & dom.Indeterminate}
	v := fm.value(f)
	if f.kind == fieldCheck {
		p.was[f] = v.checked
		v.checked, p.moved = !v.checked, true
		n.State &^= dom.Indeterminate
	} else {
		p.was[f] = v.checked
		for _, o := range fm.fields {
			if o.kind == fieldRadio {
				p.was[o] = fm.value(o).checked
			}
		}
		p.moved = !v.checked
		fm.pick(f)
		v.checked = true
	}
	z.checksMoved(fm)
	return p
}

// linkGoes says whether n's in a link to another page: not to a place in
// the one that's where it leads, nor a script (many pages submit a form
// as such a link's clicked).
func (z *Zero) linkGoes(n *dom.Node) bool {
	for ; n != nil; n = n.Parent {
		if !n.Is(atom.A) && !n.Is(atom.Area) || !n.HasAttr("href") {
			continue
		}
		u, err := url.Parse(z.resolve(n.Attr("href")))
		if err != nil || strings.EqualFold(u.Scheme, "javascript") {
			return false
		}
		x := z
		if t := n.Attr("target"); t != "" && !strings.EqualFold(t, "_self") {
			if x = z.targetEngine(t); x == nil {
				return true
			}
		}
		at := x.pageURL()
		if at == nil || u.Fragment == "" && !strings.HasSuffix(strings.TrimSpace(n.Attr("href")), "#") {
			return true
		}
		a, b := *u, *at
		a.Fragment, a.RawFragment, b.Fragment, b.RawFragment = "", "", "", ""
		return a.String() != b.String()
	}
	return false
}

func looseCheck(n *dom.Node, on bool) {
	if on {
		n.SetAttr("checked", "")
	} else {
		n.RemoveAttr("checked")
	}
}

// checksMoved has the page show fm's checkboxes and radio buttons, which
// changed, and :checked match them.
func (z *Zero) checksMoved(fm *zform) {
	if fm == z.form && z.cur != nil {
		z.checkedStates(z.cur)
	}
	fm.gen++
	z.restyled()
}

// clickThen changes n if a click does before it's told, and tells it with
// fire, which says whether nothing cancelled it. ok is what fire says;
// done, that all the click does is done.
func (z *Zero) clickThen(n *dom.Node, fire func() bool) (ok, done bool) {
	p := z.preClick(n)
	z.inClick++
	ok = fire()
	z.inClick--
	if z.inClick == 0 && len(z.plannedSubmit) > 0 && ok && z.linkGoes(n) {
		// (sent before the link's followed, which then goes instead)
		for f, run := range z.plannedSubmit {
			delete(z.plannedSubmit, f)
			run()
		}
	}
	if e := z.js; z.inClick == 0 && len(z.plannedSubmit) > 0 && e != nil {
		// (submitted in the event: done, unless the click itself submits)
		e.post(func() {
			for f, run := range z.plannedSubmit {
				delete(z.plannedSubmit, f)
				run()
			}
		})
	}
	if p == nil {
		return ok, false
	}
	if t := strings.ToLower(n.Attr("type")); ok && t != "checkbox" && t != "radio" {
		return ok, false // (it's another control now, with a click of its own)
	}
	if p.loose != nil {
		if !ok {
			looseCheck(n, p.wasOn)
		}
		return ok, true
	}
	if !ok {
		for f, on := range p.was {
			p.fm.value(f).checked = on
		}
		n.State |= p.state
		z.checksMoved(p.fm)
		return false, true
	}
	if p.moved && n.Connected() {
		z.fieldChanged(p.f)
	}
	return true, true
}

// scriptClick is element.click(): the event, then what a click does.
func (z *Zero) scriptClick(n *dom.Node) { z.clickOn(n, false) }

// clickOn is a click no pointer made: a script's, or (trusted) one a key
// or a label made.
func (z *Zero) clickOn(n *dom.Node, trusted bool) {
	e := z.js // (a frame's first document runs before it's laid out)
	if e == nil || e.closed || n.Doc() != e.d.dom || e.clicking[n] {
		return
	}
	if n.HasAttr("disabled") {
		switch n.Atom {
		case atom.Button, atom.Input, atom.Select, atom.Textarea:
			return
		}
	}
	e.clicking[n] = true
	defer delete(e.clicking, n)
	ev := &jsEvent{typ: "click", kind: "PointerEvent", bubbles: true, cancelable: true, composed: true, trusted: trusted,
		init: map[string]any{"button": 0, "detail": 0, "pointerId": -1}}
	on := activated(n) // (as things are before scripts hear of it)
	if ok, done := z.clickThen(n, func() bool { return e.fire(n, ev) }); ok && !done && on != nil {
		z.activate(on)
	}
}

// activated is what a click on n does something to: the nearest that
// activates, on the event's path (n itself, if none that's known does).
func activated(n *dom.Node) *dom.Node {
	over := false
	own := false // (something with a click of its own: a label around it isn't clicked)
	for x := n; x != nil && (x.Type == dom.ElementNode || x.IsShadowRoot()); x = eventParent(x, nil, true) {
		if x.Type != dom.ElementNode || x.Is(atom.Label) && own {
			continue
		}
		if x.Is(atom.Button) && over && (x.HasAttr("popovertarget") || x.HasAttr("commandfor")) {
			return nil // (it was in a popover in it)
		}
		over = over || x.State&dom.PopoverOpen != 0
		if activates(x) {
			if x.HasAttr("disabled") && (x.Is(atom.Button) || x.Is(atom.Input)) {
				return nil
			}
			return x
		}
		if f, _ := focusable(x); f || interactive(x) {
			own = true
		}
	}
	if own {
		return nil
	}
	return n
}

// activates says whether a click on n itself does something (a click
// event that doesn't bubble is n's alone).
func activates(n *dom.Node) bool {
	if n.IsSVG("a") {
		return true
	}
	switch n.Atom {
	case atom.A, atom.Area, atom.Button, atom.Input, atom.Label, atom.Summary:
		return true
	}
	return false
}

// interactive reports HTML's interactive content, whose clicks aren't the
// label's around it.
func interactive(n *dom.Node) bool {
	switch n.Tag {
	case "a":
		return n.IsLink()
	case "audio", "video":
		return n.HasAttr("controls")
	case "img", "object":
		return n.HasAttr("usemap")
	case "input":
		return !strings.EqualFold(n.Attr("type"), "hidden")
	case "button", "details", "embed", "iframe", "label", "select", "textarea":
		return true
	}
	return false
}
