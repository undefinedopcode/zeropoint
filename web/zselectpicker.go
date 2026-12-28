package web

import (
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// Drop-down selects the page draws (appearance: base-select): opening
// their ::picker(select) and closing it, and choosing in it with the
// mouse and the keyboard. (Styling makes the picker, dom.Picker; other
// selects are the toolkit's controls.)

// pickState is the open picker, and what's typed at one.
type pickState struct {
	sel *dom.Node // whose picker is open, or nil
	// as is the base appearance it was opened with: with another, it
	// closes.
	as dom.State
	// closed are the pickers closed that a transition may still show.
	closed []*dom.Node
	// opened says the button held now opened it: let go on an option, it
	// chooses that.
	opened bool
	at     [2]float32 // where, once it did
	show   *dom.Node  // the option to have in view, once it's laid out
	typed  string     // to find an option by
	last   time.Time
}

const baseStates = dom.BaseSelect | dom.BasePicker

// pageSelect says whether n is a drop-down select the page draws.
func pageSelect(n *dom.Node) bool {
	return n != nil && n.Is(atom.Select) && n.State&dom.BaseSelect != 0 && !dom.ListBox(n)
}

// pressedSelect is the select the page draws that a press on hit n is on
// (not in its picker), or nil.
func pressedSelect(n *dom.Node) *dom.Node {
	for x := element(n); x != nil; x = dom.FlatParentElement(x) {
		if dom.IsPicker(x) {
			return nil
		}
		if x.Is(atom.Select) {
			if pageSelect(x) {
				return x
			}
			return nil
		}
	}
	return nil
}

// optionAt is the option of the open picker that hit n is on, or nil.
func (z *Zero) optionAt(n *dom.Node) *dom.Node {
	if z.pick.sel == nil {
		return nil
	}
	for x := element(n); x != nil && !dom.IsPicker(x); x = dom.FlatParentElement(x) {
		if x.Is(atom.Option) {
			if dom.SelectOf(x) == z.pick.sel {
				return x
			}
			return nil
		}
	}
	return nil
}

// openSelect opens select sel's picker, with the focus on its selected
// option (visibly: it was a key).
func (z *Zero) openSelect(sel *dom.Node, visible bool) {
	if !pageSelect(sel) || sel == z.pick.sel || sel.HasAttr("disabled") || !sel.Connected() || dom.Inert(sel) {
		return
	}
	z.closeSelect(false)
	z.pick.sel, z.pick.as, z.pick.typed = sel, sel.State&baseStates, ""
	z.setState(sel, dom.PickerOpen, true)
	z.topSync()
	z.scriptStyled()
	if z.checkPicker(); z.pick.sel != sel {
		return // (open, it's of another appearance)
	}
	to := dom.SelectedOption(sel)
	if fs := z.dialogStops(sel); len(fs) > 0 {
		to = fs[0]
	} else if to == nil || dom.OptionDisabled(to) {
		if os := z.pickable(sel); len(os) > 0 {
			to = os[0]
		}
	}
	if to != nil {
		z.setFocus(to, visible)
		z.pick.show = to
		if z.scriptsOn() != nil {
			z.scriptLayout()
			z.showOption()
		}
	}
}

// dialogStops are what Tab goes through in sel's picker if there's more
// than options in it to take the focus: options too then, in order. (Nil
// for a picker of options, which Tab closes.)
func (z *Zero) dialogStops(sel *dom.Node) []*dom.Node {
	p := dom.Picker(sel)
	if p == nil {
		return nil
	}
	var out []*dom.Node
	dialog := false
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		if n.Type != dom.ElementNode {
			return
		}
		c := style.Of(n)
		if c == nil || c.Display.Kind == style.DisplayNone {
			return
		}
		if ok, i := focusable(n); ok && c.Visibility != "hidden" && c.Visibility != "collapse" && (i >= 0 || n.Is(atom.Option)) {
			out = append(out, n)
			dialog = dialog || !n.Is(atom.Option)
		}
		dom.FlatChildren(n, walk)
	}
	dom.FlatChildren(p, walk)
	if !dialog {
		return nil
	}
	return out
}

// closeSelect closes the open picker, if one is; back says the focus, if
// it's in it, goes to the select.
func (z *Zero) closeSelect(back bool) {
	sel := z.pick.sel
	if sel == nil {
		return
	}
	z.pick.sel, z.pick.opened = nil, false
	if p := dom.Picker(sel); p != nil && !slices.Contains(z.pick.closed, p) {
		z.pick.closed = append(z.pick.closed, p)
	}
	z.setState(sel, dom.PickerOpen, false)
	z.topSync()
	if f := z.focusEl; f != nil && f != sel && dom.FlatParent(f) != nil && within(f, sel) {
		if back {
			z.setFocus(sel, f.State&dom.FocusVisible != 0)
		} else {
			z.setFocus(nil, false)
		}
	}
}

// within says whether n is a, or in it.
func within(n, a *dom.Node) bool {
	for ; n != nil; n = n.HostParent() {
		if n == a {
			return true
		}
	}
	return false
}

// checkPicker closes the open picker if its select is gone, or no longer
// what it was opened as.
func (z *Zero) checkPicker() {
	if s := z.pick.sel; s != nil && (z.cur == nil || !s.Connected() || s.Doc() != z.cur.dom || dom.ListBox(s) || s.State&baseStates != z.pick.as) {
		z.closeSelect(true)
	}
}

// pickerLaid is checkPicker as the page has been laid out: after that,
// as closing tells the page.
func (z *Zero) pickerLaid() {
	if z.pick.sel == nil {
		return
	}
	if e := z.scriptsOn(); e != nil {
		e.post(z.checkPicker)
		return
	}
	z.checkPicker()
}

// showOption has the option the picker opened with the focus on in view.
func (z *Zero) showOption() {
	o := z.pick.show
	if z.pick.show = nil; o == nil || z.pick.sel == nil || z.page == nil {
		return
	}
	block, v := "nearest", z.page.View(z.page, z.scrollX, z.scrollY, z.viewed.h)
	p, ok := v.Rect(dom.Picker(z.pick.sel))
	if at, laid := v.Rect(o); ok && laid && (at[1] < p[1] || at[1]+at[3] > p[1]+p[3]) {
		block = "center" // (as focusing has what isn't in view)
	}
	z.scrolling(nil, "instant", func() { z.intoView(o, layout.Aim{Block: block, Inline: "nearest"}) })
}

// faceOf is the select hit n is in the button of (its face, which is
// inert), or nil.
func faceOf(n *dom.Node) *dom.Node {
	for x := element(n); x != nil && !dom.IsPicker(x); x = x.Parent {
		if p := x.Parent; x.Is(atom.Button) && p != nil && pageSelect(p) && dom.SelectButton(p) == x {
			return p
		}
	}
	return nil
}

// shownOver closes the open picker as n, a popover or a dialog that
// isn't in it, is shown.
func (z *Zero) shownOver(n *dom.Node) {
	if s := z.pick.sel; s != nil && !within(n, s) {
		z.closeSelect(true)
	}
}

// topSync gives layout the top layer as it is now.
func (z *Zero) topSync() {
	if z.page != nil {
		z.topTo(z.page)
	}
	z.restyled()
}

// topTo puts the document's top layer in page pg: what scripts put there,
// then pickers.
func (z *Zero) topTo(pg *layout.Page) {
	if e := z.scriptsOn(); e != nil && e.d == z.cur {
		e.topTo(pg)
	} else {
		pg.TopLayer = pg.TopLayer[:0]
	}
	z.pick.closed = slices.DeleteFunc(z.pick.closed, func(p *dom.Node) bool {
		c := style.Of(p)
		return z.pick.sel == p.Pseudo.Of || c == nil || !p.Pseudo.Of.Connected() || c.Display.Kind == style.DisplayNone
	})
	pg.TopLayer = append(pg.TopLayer, z.pick.closed...)
	if s := z.pick.sel; s != nil && dom.Picker(s) != nil {
		pg.TopLayer = append(pg.TopLayer, dom.Picker(s))
	}
}

// pickable are select sel's options that can be chosen, and show.
func (z *Zero) pickable(sel *dom.Node) []*dom.Node {
	return slices.DeleteFunc(dom.Options(sel), func(o *dom.Node) bool {
		if dom.OptionDisabled(o) {
			return true
		}
		for x := o; x != nil && x != sel; x = x.Parent {
			if c := style.Of(x); c == nil || c.Display.Kind == style.DisplayNone {
				return true
			}
		}
		c := style.Of(o)
		return c.Visibility == "hidden" || c.Visibility == "collapse"
	})
}

func (z *Zero) revealOption(o *dom.Node) {
	z.scrolling(nil, "instant", func() { z.intoView(o, layout.Aim{Block: "nearest", Inline: "nearest"}) })
}

// choose is the user choosing option o of the select whose picker is
// open: it's selected, and the picker closes.
func (z *Zero) choose(o *dom.Node) {
	sel := z.pick.sel
	if sel == nil || dom.OptionDisabled(o) {
		return
	}
	z.chosen(sel, dom.SelectedOption(sel), o)
	if z.pick.sel == sel {
		z.closeSelect(true) // (the page's told first)
	}
}

// chosen selects option o of sel, and tells the page if that's another
// than was.
func (z *Zero) chosen(sel, was, o *dom.Node) {
	dom.PickOption(sel, o) // (its attribute no longer says, even so)
	if was == o {
		return
	}
	z.formFresh(sel)
	if f := z.fieldAt(sel); f != nil {
		z.form.gen++
		z.fieldChanged(f)
	}
	z.restyled()
}

// pickerDismiss closes the open picker if a press on hit n is outside it
// and its select.
func (z *Zero) pickerDismiss(n *dom.Node) {
	sel := z.pick.sel
	if sel == nil || pressedSelect(n) == sel {
		return
	}
	for x := element(n); x != nil; x = dom.FlatParentElement(x) {
		if dom.IsPicker(x) && x.Pseudo.Of == sel {
			return
		}
	}
	z.closeSelect(true)
}

// pickerPress is a press of the left button on hit n, where it's a
// select the page draws: its picker opens, or closes. It says whether
// that's all the press does.
func (z *Zero) pickerPress(n *dom.Node) bool {
	sel := pressedSelect(n)
	if sel == nil {
		return false
	}
	if sel == z.pick.sel {
		z.closeSelect(true)
		return true
	}
	if z.openSelect(sel, false); z.focusEl == nil || !within(z.focusEl, sel) {
		return false // (it takes the focus itself, if it can)
	}
	z.pick.opened, z.pick.at = z.pick.sel == sel, [2]float32{z.px, z.py}
	return true
}

// pickerRelease is the left button let go on hit n, having been pressed
// on element pressed.
func (z *Zero) pickerRelease(n, pressed *dom.Node) {
	opened := z.pick.opened && z.pick.at != [2]float32{z.px, z.py} // (moved there)
	z.pick.opened = false
	if o := z.optionAt(n); o != nil && (opened || pressed != nil && z.optionAt(pressed) != nil) {
		z.choose(o)
	}
}

// pickerKey acts on a key pressed at a select the page draws, or in its
// picker; it says whether it did.
func (z *Zero) pickerKey(k zp.WebKey) bool {
	f := z.focusEl
	if f == nil || k.Mods&(zp.ModCtrl|zp.ModSuper) != 0 {
		return false
	}
	sel := z.pick.sel
	if sel == nil || !within(f, sel) {
		if !pageSelect(f) || f.HasAttr("disabled") {
			return false
		}
		switch k.Key {
		case zp.KeyUp, zp.KeyDown, zp.KeyLeft, zp.KeyRight:
			z.openSelect(f, true)
			return true
		case zp.KeyEnter:
			if runtime.GOOS != "darwin" {
				z.openSelect(f, true)
			}
			return true
		case zp.Key(' '):
			if z.typing() {
				break
			}
			z.openSelect(f, true)
			return true
		}
		if o := z.typeTo(f, dom.SelectedOption(f), k); o != nil {
			z.chosen(f, dom.SelectedOption(f), o)
		}
		return printable(k)
	}
	switch k.Key {
	case zp.KeyEscape:
		z.closeSelect(true)
		return true
	case zp.KeyTab:
		if fs := z.dialogStops(sel); len(fs) > 0 {
			i := slices.Index(fs, f) + 1
			if k.Mods&zp.ModShift != 0 {
				i += len(fs) - 2
			}
			z.setFocus(fs[i%len(fs)], true)
			z.revealOption(z.focusEl)
			return true
		}
		z.closeSelect(true)
		return z.tab(k.Mods&zp.ModShift != 0)
	}
	if k.Mods&zp.ModAlt != 0 {
		if k.Key == zp.KeyUp || k.Key == zp.KeyDown {
			z.closeSelect(true)
			return true
		}
		return false
	}
	at := f
	if f == sel {
		at = nil
	} else if at = z.optionAt(f); f != at {
		// (something else in the picker has the focus: only what goes to
		// other options is the picker's)
		if k.Key != zp.KeyUp && k.Key != zp.KeyDown || f.Is(atom.Input) || f.Is(atom.Textarea) || f.Is(atom.Select) {
			return false
		}
	}
	os := z.pickable(sel)
	i := slices.Index(os, at)
	to := -1
	switch k.Key {
	case zp.KeyUp:
		to = i - 1
	case zp.KeyDown:
		to = i + 1
	case zp.KeyHome:
		to = 0
	case zp.KeyEnd:
		to = len(os) - 1
	case zp.KeyPageUp:
		to = z.pageFrom(sel, os, i, -1)
	case zp.KeyPageDown:
		to = z.pageFrom(sel, os, i, 1)
	case zp.KeyLeft, zp.KeyRight:
		// (along the options, where they're in columns)
		mode := ""
		if c := style.Of(dom.Picker(sel)); c != nil {
			mode = c.WritingMode
		}
		if mode == "" || mode == "horizontal-tb" {
			return true
		}
		to = i + 1
		if (k.Key == zp.KeyLeft) != strings.HasSuffix(mode, "-rl") {
			to = i - 1
		}
	case zp.KeyEnter:
		if at != nil {
			z.choose(at)
		}
		return true
	default:
		if k.Key == zp.Key(' ') && !z.typing() {
			if at != nil {
				z.choose(at)
			}
			return true
		}
		o := z.typeTo(sel, at, k)
		if o == nil {
			return printable(k)
		}
		to = slices.Index(os, o)
	}
	if len(os) > 0 {
		o := os[min(max(to, 0), len(os)-1)]
		z.setFocus(o, true)
		z.revealOption(o)
	}
	return true
}

// pageFrom is where Page Up (by -1) or Down (1) goes from option i of os:
// the last that way that shows, or if that's where it is, one a page on.
func (z *Zero) pageFrom(sel *dom.Node, os []*dom.Node, i, by int) int {
	z.scriptLayout()
	if z.page == nil || i < 0 {
		return i
	}
	v := z.page.View(z.page, z.scrollX, z.scrollY, z.viewed.h)
	p, ok := v.Rect(dom.Picker(sel))
	if !ok {
		return i
	}
	// last is the last option from i on that's within d of the picker's
	// view.
	last := func(d float32) int {
		to := i
		for j := i + by; j >= 0 && j < len(os); j += by {
			o, ok := v.Rect(os[j])
			if !ok {
				continue
			}
			if by > 0 && o[1]+o[3] > p[1]+p[3]+d || by < 0 && o[1] < p[1]-d {
				break
			}
			to = j
		}
		return to
	}
	if to := last(0); to != i {
		return to
	}
	if to := last(p[3]); to != i {
		return to
	}
	return i + by
}

// typeWait is how long what's typed to find an option by goes on.
const typeWait = time.Second

func (z *Zero) typing() bool { return z.pick.typed != "" && time.Since(z.pick.last) < typeWait }

func printable(k zp.WebKey) bool {
	return k.Text != "" && k.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == 0 && !strings.ContainsFunc(k.Text, unicode.IsControl)
}

// typeTo is the option of sel that typing k as well goes to from at, or
// nil: the next that starts so (a letter over and over, each that does).
func (z *Zero) typeTo(sel, at *dom.Node, k zp.WebKey) *dom.Node {
	if !printable(k) {
		return nil
	}
	if !z.typing() {
		z.pick.typed = ""
	}
	z.pick.typed += strings.ToLower(k.Text)
	z.pick.last = time.Now()
	q := z.pick.typed
	if strings.Trim(q, q[:len(string([]rune(q)[0]))]) == "" {
		q = string([]rune(q)[0])
	}
	os := z.pickable(sel)
	i := slices.Index(os, at)
	if len([]rune(q)) == 1 {
		i++ // (on from here)
	}
	for j := range os {
		if o := os[(max(i, 0)+j)%len(os)]; strings.HasPrefix(strings.ToLower(optionLabel(o)), q) {
			return o
		}
	}
	return nil
}
