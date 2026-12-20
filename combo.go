package zeropoint

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/layout"
)

// A combobox: a text field with suggestions below it, which the app
// works out from what's typed (completing a path, say, or a host from
// those known). The toolkit opens and closes the suggestions itself.

// comboSpec is a Combobox's suggestions.
type comboSpec struct {
	items  []Option
	strict bool
	width  float32 // the list's least width (Suggestions)
}

// Combobox is a text field (its events are TextInput's, with id) with
// suggestions below it while it's typed in: the app gives those for
// text (Option Labels shown, the words typed in bold; Values what
// choosing one puts in the field). ↓ opens them or moves down them, ↑
// up; Enter or a click chooses the one picked, and Tab chooses it, or
// the first if none is. Choosing puts its Value in the field (sending
// TextChanged, so the app can suggest again from there) and sends
// Selected{ID: id, Value}. Escape, or leaving the field, closes them.
// With strict, Enter with none picked does nothing (the value must be
// one of them); otherwise it sends Submit with the text, as a TextInput
// does.
func Combobox(t *Theme, id, text string, items []Option, strict bool) *El {
	e := TextInput(t, id, text)
	e.combo = &comboSpec{items: items, strict: strict}
	e.theme = t
	// The ▾ at its end opens the suggestions, as Down does: in the
	// padding, so the text stops short of it.
	btn := Row(Icon(IconChevronDown, 10)).W(Px(16)).H(Px(16)).Shrink(0).Justify(Center).Align(Center).
		Margin(0, -20, 0, 0).Self(Center).Fg(t.TextDim).Cursor(CursorDefault).widget("combobox-button")
	if t.spec().mac && !macM(t).plainPopup {
		macLit(t, btn.Radius(4), t.Accent).Fg(white)
	} else if t.spec().mac && macM(t).flatFace { // in a box of the controls' fill
		btn.Radius(4).Bg(macControlFill(t)).Fg(t.Text)
	}
	btn.comboBtn = id
	e.style.Padding.Right += 20
	return e.Kids(btn).Justify(End).widget("combobox")
}

// Suggestions gives a TextInput a Combobox's suggestions, without its ▾:
// for a search or address field, whose suggestions only follow what's
// typed. They work as a Combobox's (which see), and the field's events
// are the same; the list is width wide at least (0: as wide as the
// field, if its width is fixed, or 220).
func (e *El) Suggestions(t *Theme, items []Option, width float32) *El {
	e.combo = &comboSpec{items: items, width: width}
	e.theme = t
	return e
}

// comboList is a Combobox's suggestions' list's ID.
func comboList(id string) string { return id + ".suggestions" }

// comboMenu is a Combobox's popover: its suggestions as a list driven
// from the field (which keeps the keyboard).
func comboMenu(e *El, text string) *El {
	t := e.theme
	words := strings.Fields(strings.ToLower(text))
	var rows []*El
	for _, o := range e.combo.items {
		r := Row().Key(o.Value).Gap(8).Align(Center).Padding(5, 8)
		if o.Icon != nil {
			r.Kids(Icon(o.Icon, 15).Fg(t.TextDim))
		}
		label := o.Label
		if label == "" {
			label = o.Value
		}
		r.Kids(Col(highlight(label, words)).Grow(1).MinW(Px(0)))
		if o.Detail != "" { // (a long URL is cut short, not the menu made wide)
			r.Kids(Text(o.Detail).Size(t.FontSize - 1).Fg(t.TextDim).Ellipsis().MinW(Px(0)).MaxW(Pct(50)))
		}
		rows = append(rows, r)
	}
	list := ListView(t, comboList(e.id), "", rows...).MaxH(Px(280)).Border(0, Transparent).
		Focused(unringed)
	list.focusable, list.listFor, list.comboOf = false, e.id, e.id
	w := float32(220)
	if d := e.style.Width; d.kind == layout.DimLength && d.v > w {
		w = d.v // as wide as the field
	}
	if e.combo.width > 0 { // just that wide: longer suggestions are cut short
		return Menu(t, list).W(Px(e.combo.width)).Padding(3).widget("combobox-menu")
	}
	// As wide as its suggestions, within reason.
	return Menu(t, list).MinW(Px(w)).MaxW(Px(max(w, 560))).Padding(3).widget("combobox-menu")
}

// comboKey handles the arrows, Enter and Tab in a Combobox's field; it
// reports whether it took the key.
func (w *Window) comboKey(f *node, k Key, mods Mods) bool {
	if mods&(ModCtrl|ModAlt|ModSuper) != 0 {
		return false
	}
	list := (*node)(nil)
	if f.comboOpen && f.pop != nil {
		list = w.byID(comboList(f.el.id))
	}
	switch k {
	case KeyDown, KeyUp, KeyPageDown, KeyPageUp:
		if list == nil {
			if len(f.el.combo.items) > 0 && (k == KeyDown || k == KeyPageDown) {
				w.setComboOpen(f, true)
			}
			return true
		}
		return w.listKey(list, k)
	case KeyEnter, keyKPEnter:
		if list != nil {
			if v := list.listShown(); v != "" && list.listSet {
				w.comboChoose(f, v)
				return true
			}
		}
		if f.el.combo.strict {
			return true
		}
		w.setComboOpen(f, false)
		return false // the field's Submit
	case KeyTab:
		if list == nil || mods&ModShift != 0 {
			return false
		}
		v := list.listShown()
		if !list.listSet || v == "" {
			if items := listItems(list); len(items) > 0 {
				v = items[0].el.optValue
			}
		}
		if v == "" {
			return false
		}
		w.comboChoose(f, v)
		return true
	}
	return false
}

// comboChoose puts suggestion v in f and tells the app.
func (w *Window) comboChoose(f *node, v string) {
	w.setComboOpen(f, false)
	if f.edit != nil {
		f.edit.set(v) // the caret at its end
		w.emit(TextChanged{ID: f.el.id, Text: f.edit.changed()})
	}
	w.emit(Selected{ID: f.el.id, Value: v})
	w.setFocus(f)
}

// setComboOpen shows or hides a Combobox's suggestions; closed, nothing
// is picked.
func (w *Window) setComboOpen(f *node, open bool) {
	if f.comboOpen == open {
		return
	}
	f.comboOpen = open
	if l := w.byID(comboList(f.el.id)); l != nil {
		l.listSet, l.listSel = false, ""
	}
	w.treeDirty, w.dirty = true, true
}
