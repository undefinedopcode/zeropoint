package web

import (
	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// Controls worked from the keyboard, as Chrome's are: Space presses a
// button, a checkbox, a radio button or a summary and clicks it as it's let
// go; Enter clicks a button, a summary or a link at once, and in a tick
// submits its form; the arrows go round a group of radio buttons, which Tab
// stops at once.

// spaced says whether Space clicks n.
func spaced(n *dom.Node) bool {
	return n != nil && (n.Is(atom.Button) && n.Namespace == "" || inputButton(n) || ticked(n) || summaryDetails(n) != nil) && !dom.Disabled(n)
}

// inputButton says whether n's an input that's a button.
func inputButton(n *dom.Node) bool {
	if !n.Is(atom.Input) {
		return false
	}
	switch inputType(n) {
	case "button", "submit", "reset", "image", "file":
		return true
	}
	return false
}

// ticked says whether n's a checkbox or a radio button.
func ticked(n *dom.Node) bool {
	return n.Is(atom.Input) && (inputType(n) == "checkbox" || inputType(n) == "radio")
}

func spaceKey(k zp.WebKey) bool {
	return k.Key == zp.Key(' ') && k.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == 0
}

// spaceDown presses what has the focus, at being what had it as the key
// went down (a keydown that moved the focus presses nothing).
func (z *Zero) spaceDown(k zp.WebKey, at *dom.Node) bool {
	n := z.focusEl
	if !spaceKey(k) || n != at || z.focusPart != nil || !spaced(n) {
		return false
	}
	if z.keyHeld != n {
		z.keyHeld = n
		z.setState(n, dom.Active, true)
		z.restyled()
	}
	return true
}

// spaceUp lets go of what Space pressed, and clicks it if it still has the
// focus (ok: and the page let it).
func (z *Zero) spaceUp(k zp.WebKey, ok bool) bool {
	n := z.keyHeld
	if n == nil || k.Key != zp.Key(' ') {
		return false
	}
	z.keyUnheld()
	if ok && n == z.focusEl && n.Connected() && spaced(n) && !(n.IsRadio() && n.IsChecked()) {
		z.keyClick(n)
	}
	return true
}

// keyUnheld has nothing pressed by Space.
func (z *Zero) keyUnheld() {
	if n := z.keyHeld; n != nil {
		z.keyHeld = nil
		if z.activeEl == nil {
			z.setState(n, dom.Active, false)
			z.restyled()
		}
	}
}

// enterOn is Enter on what has the focus, which was at before the page
// heard of it; it reports whether that did something.
func (z *Zero) enterOn(at *dom.Node) bool {
	switch n := z.focusEl; {
	case n == nil:
	case n.IsLink():
		if n == at {
			z.keyClick(n)
			return true
		}
	case ticked(n):
		z.implicitSubmit(n)
		return true
	case spaced(n):
		z.keyClick(n)
		return true
	}
	return false
}

// implicitSubmit is Enter in control n of a form: a click on the form's
// first submit button; with none, a form whose one text field it is is sent.
func (z *Zero) implicitSubmit(n *dom.Node) {
	z.formFresh(n)
	f := z.fieldAt(n)
	if f == nil {
		return
	}
	z.form.owned()
	if f.form == nil {
		return
	}
	texts := 0
	for _, g := range z.form.fields {
		switch {
		case g.form != f.form:
		case g.kind == fieldSubmit:
			if !dom.Disabled(g.n) {
				z.keyClick(g.n)
			}
			return
		case submitsAlone(g.n):
			texts++
		}
	}
	if texts == 1 && submitsAlone(n) {
		z.submit(f, nil)
	}
}

// submitsAlone says whether Enter in input n submits a form with no button,
// if it's the only such.
func submitsAlone(n *dom.Node) bool {
	if !n.Is(atom.Input) {
		return false
	}
	switch inputType(n) {
	case "hidden", "checkbox", "radio", "button", "submit", "reset", "image", "file", "color", "range":
		return false
	}
	return true
}

// radioKey moves from radio button n to the next of its group (the one
// before, by Up and the arrow that points back), and picks it.
func (z *Zero) radioKey(n *dom.Node, key zp.Key) bool {
	if n == nil || !n.IsRadio() {
		return false
	}
	set := n.RadioSet()
	at := -1
	for i, x := range set {
		if x == n {
			at = i
		}
	}
	if at < 0 {
		return false
	}
	step := 1
	back := zp.KeyLeft
	if c := style.Of(n); c != nil && c.Direction == "rtl" {
		back = zp.KeyRight
	}
	if key == back || key == zp.KeyUp {
		step = len(set) - 1
	}
	for i := 1; i < len(set); i++ {
		x := set[(at+i*step)%len(set)]
		if ok, _ := focusable(x); !ok || !showsFor(x) {
			continue
		}
		z.focusOn(x, true, true)
		if z.focusEl == x {
			z.keyClick(x)
		}
		return true
	}
	return false
}

// tabSkips says whether Tab from element from goes by n: a radio button
// whose group from's in, or has another that's picked.
func tabSkips(n, from *dom.Node) bool {
	if !n.IsRadio() || n.Attr("name") == "" {
		return false
	}
	picked := false
	for _, x := range n.RadioGroup() {
		if x == from {
			return true
		}
		picked = picked || x.IsChecked()
	}
	return picked && !n.IsChecked()
}
