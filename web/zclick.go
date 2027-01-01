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
	n     *dom.Node
	f     *zfield   // its field, if it's in the page
	was   bool      // whether it was checked
	other *dom.Node // the radio button of its group that was
	state dom.State // n's (indeterminate)
	moved bool
}

// preClick changes n, about to be told of a click, if it's a checkbox or
// a radio button (nil: it's neither).
func (z *Zero) preClick(n *dom.Node) *preClick {
	if n == nil || !n.Is(atom.Input) {
		return nil
	}
	p := &preClick{n: n, f: z.fieldAt(n), was: n.IsChecked(), state: n.State & dom.Indeterminate}
	if e := z.js; p.f == nil && e != nil && !e.closed {
		_, p.f = e.field(n)
	}
	switch inputType(n) {
	case "checkbox":
		p.moved = true
		n.SetIndeterminate(false)
		n.SetChecked(!p.was)
	case "radio":
		p.moved = !p.was
		for _, x := range n.RadioGroup() {
			if x.IsChecked() {
				p.other = x
			}
		}
		n.SetChecked(true)
	default:
		return nil
	}
	return p
}

// undo puts back what preClick did: the click was cancelled.
func (p *preClick) undo() {
	switch {
	case inputType(p.n) == "checkbox":
		p.n.SetChecked(p.was)
		p.n.SetIndeterminate(p.state != 0)
	case p.other != nil && p.other.IsRadio() && p.other.RootOf() == p.n.RootOf() &&
		p.other.FormOwner() == p.n.FormOwner() && p.other.Attr("name") == p.n.Attr("name"):
		p.other.SetChecked(true)
		if !p.n.IsRadio() { // (it's another control now: that didn't untick it)
			p.n.SetChecked(false)
		}
	default:
		p.n.SetChecked(p.was)
	}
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
		if t := z.targetOf(n); t != "" && !strings.EqualFold(t, "_self") {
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

// target is the element the click is for: the nearest that does something
// when clicked (nil: none does). Only it, if it's a checkbox or a radio
// button, changes before the event goes out.
func (c clickPath) target() *dom.Node {
	for _, x := range c.path {
		if x.IsLink() {
			return x
		}
		if x.Namespace != "" {
			continue
		}
		switch x.Atom {
		case atom.Button, atom.Input, atom.Select, atom.Summary:
			return x
		case atom.Label:
			if labelControl(x) != nil {
				return x
			}
		}
	}
	return nil
}

// clickThen changes n if a click does before it's told, and tells it with
// fire, which says whether nothing cancelled it. ok is what fire says;
// done, that all the click does is done.
func (z *Zero) clickThen(on clickPath, fire func() bool) (ok, done bool) {
	if len(on.path) == 0 {
		return fire(), false
	}
	hit := on.path[0]
	n := on.target()
	p := z.preClick(n)
	z.inClick++
	ok = fire()
	z.inClick--
	if z.inClick == 0 && len(z.plannedSubmit) > 0 && ok && z.linkGoes(hit) {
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
			if e.loadWait {
				e.post(e.loadWhenFramesLoaded) // (held back: it may be a frame that's gone somewhere)
			}
		})
	}
	if p == nil {
		return ok, false
	}
	if t := strings.ToLower(n.Attr("type")); ok && t != "checkbox" && t != "radio" {
		return ok, false // (it's another control now, with a click of its own)
	}
	if !ok {
		p.undo()
		return false, true
	}
	if p.moved && p.f != nil && n.Connected() {
		z.fieldChanged(p.f)
	}
	return true, true
}

// scriptClick is element.click(): the event, then what a click does.
func (z *Zero) scriptClick(n *dom.Node) { z.clickOn(n, false) }

// placelessKey is in the init of a click no pointer made: it's at its
// target's corner (offsetX and offsetY 0), wherever that is.
const placelessKey = "\x00placeless"

// clickOn is a click no pointer made: a script's, or (trusted) one a key
// or a label made.
func (z *Zero) clickOn(n *dom.Node, trusted bool) {
	e := z.js // (a frame's first document runs before it's laid out)
	if e == nil || e.closed || n.Doc() != e.d.dom || e.clicking[n] {
		return
	}
	if dom.Disabled(n) {
		switch n.Atom {
		case atom.Button, atom.Input, atom.Select, atom.Textarea:
			return
		}
	}
	e.clicking[n] = true
	defer delete(e.clicking, n)
	if trusted {
		defer e.timeEvent(n, "click", true, e.now(), nil)()
	}
	ev := &jsEvent{typ: "click", kind: "PointerEvent", bubbles: true, cancelable: true, composed: true, trusted: trusted,
		init: map[string]any{"button": 0, "detail": 0, "pointerId": -1, placelessKey: true}}
	on := pathOf(n)
	if ok, done := z.clickThen(pathOf(n), func() bool { return e.fire(n, ev) }); ok && !done {
		z.activate(on, trusted, nil)
	}
}

// clickPath is what a click goes up through, from what was clicked, as
// it was before scripts heard of it.
type clickPath struct {
	path []*dom.Node // elements, out of shadow trees to their hosts
	over int         // where on it an open popover is (len(path): none): buttons around that don't invoke
}

func pathOf(n *dom.Node) clickPath {
	c := clickPath{over: -1}
	for x := element(n); x != nil && (x.Type == dom.ElementNode || x.IsShadowRoot()); x = eventParent(x, nil, true) {
		if x.Type != dom.ElementNode {
			continue
		}
		if c.path = append(c.path, x); c.over < 0 && x.State&dom.PopoverOpen != 0 {
			c.over = len(c.path) - 1
		}
	}
	if c.over < 0 {
		c.over = len(c.path)
	}
	return c
}

// alone is c for an event that doesn't bubble.
func (c clickPath) alone() clickPath {
	c.path = c.path[:min(1, len(c.path))]
	c.over = min(c.over, len(c.path))
	return c
}

// activate does what a click on c does when no script prevents it: each
// element it goes up through has its turn, till one takes it, as Blink's
// default event handlers do. (So a button in a link submits its form; one
// with no form to submit leaves the click to the link.) user: the click
// is the user's, or one theirs made. follow follows a link (nil: as a
// script's click does). It reports whether something took it.
func (z *Zero) activate(c clickPath, user bool, follow func(a *dom.Node)) bool {
	if len(c.path) == 0 {
		return false
	}
	for _, x := range c.path { // (the page may have taken out what was clicked)
		z.formFresh(x)
	}
	own := false     // (something with a click of its own: a label around it isn't clicked)
	control := false // (a control, whose click doesn't open a summary around it)
	took := false
	for i, x := range c.path {
		if href, ok := x.Link(); ok {
			if follow != nil {
				follow(x)
			} else if link := z.resolve(href); link != "" {
				z.linkEl = x
				z.followTarget(link, z.targetOf(x))
			}
			return true
		}
		if x.Namespace != "" {
			continue
		}
		f := z.fieldAt(x)
		off := dom.Disabled(x) && (x.Is(atom.Button) || x.Is(atom.Input) || x.Is(atom.Select) || x.Is(atom.Textarea))
		if off && i == 0 {
			return true
		}
		switch {
		case off:
		case isFileInput(x):
			z.chooseFiles(x) // (in the document or not)
			return true
		case x.Is(atom.Button) || x.Is(atom.Input):
			if f != nil && (f.kind == fieldSubmit || f.kind == fieldReset) {
				z.form.owned()
			}
			if f != nil && f.form != nil && (f.kind == fieldSubmit || f.kind == fieldReset) {
				if f.kind == fieldSubmit {
					z.submit(f, f)
					return true
				}
				z.formReset(f.form)
				z.form.gen++
				z.restyled()
				return true
			}
			if f != nil && (f.kind == fieldCheck || f.kind == fieldRadio) {
				if x != c.target() {
					continue // (what's nearer had the click)
				}
				if z.page != nil && z.page.Controls[x] != 0 {
					return false // its control has the click
				}
				if on := x.IsChecked(); on && f.kind == fieldRadio {
					return true // (a checked radio button stays so: no input, no change)
				} else {
					x.SetChecked(!on)
				}
				z.fieldChanged(f)
				z.form.gen++
				z.restyled()
				return true
			}
			if invokes(x) && (i <= c.over || !x.HasAttr("popovertarget") && !x.HasAttr("commandfor")) {
				if e := z.scriptsOn(); e != nil && e.popInvoke(x) {
					took = true // (and what's around it has its turn)
				}
			}
		case x.Is(atom.Label) && !own:
			// (its click is one of its control's, for scripts to see)
			if ctl := labelControl(x); ctl != nil {
				if dom.Disabled(ctl) {
					return true
				}
				if user || z.js == nil {
					z.labelClick(x)
				} else {
					z.scriptClick(ctl)
				}
				return true
			}
		case x.Is(atom.Summary) && !control || i == 0 && x.Is(atom.Details):
			if d := summaryDetails(x); d != nil {
				toggleDetails(d)
				z.restyled()
				return true
			}
		}
		own = own || interactive(x)
		switch x.Atom {
		case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Label, atom.Embed, atom.Summary:
			control = true
		}
	}
	return took
}

// invokes says whether x is a button that may act on a popover or a
// dialog: one that has nothing to submit or reset.
func invokes(x *dom.Node) bool {
	if x.Is(atom.Button) {
		return true
	}
	switch strings.ToLower(x.Attr("type")) {
	case "button", "submit", "reset", "image":
		return true
	}
	return false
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
	case "img":
		return n.HasAttr("usemap")
	case "input":
		return !strings.EqualFold(n.Attr("type"), "hidden")
	case "button", "details", "embed", "iframe", "label", "select", "textarea":
		return true
	}
	return false
}
