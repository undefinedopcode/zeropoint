package zeropoint

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Chips: small pills for filters and tags, and a field that turns what's
// typed into them.

// ChipSpec is a chip: a label (and icon), on or off if it toggles, and a
// remove button if it's removable.
type ChipSpec struct {
	ID        string
	Label     string
	Icon      *IconImage
	Toggle    bool // clicking it sends Toggled{ID, On: !On}
	On        bool
	Removable bool // its × sends Click{ID: ID + ".remove"}
}

// Chip is a small rounded pill: a filter to turn on and off, or a tag
// to remove.
func Chip(t *Theme, c ChipSpec) *El {
	fg, bg, border := t.Text, t.Raise(t.Surface, 0.04), t.Border
	if c.On {
		fg, bg, border = t.Text, t.Accent.WithAlpha(0.22), t.Accent.WithAlpha(0.7)
	}
	halo := t.spec().halo
	if halo { // faint, edged; on, tinted with the accent and in its words
		fg, bg, border = t.TextDim, t.Text.WithAlpha(0.045), haloEdge(t)
		if c.On {
			fg, bg, border = haloOnTint(t), haloTint(t), t.Accent.WithAlpha(0.35)
		}
	}
	e := Row().Gap(5).Align(Center).H(Px(24)).Padding(0, 10).Radius(12).Shrink(0).
		Fg(fg).Bg(bg).Border(1, border).Transition(t.Transition).widget("chip")
	if halo {
		if c.On {
			haloSelect(t, e)
		}
		e.Gap(6).H(Px(28)).Padding(0, 12).Radius(14)
	}
	if c.On && c.Toggle {
		tick := t.Accent
		if halo {
			tick = fg
		}
		e.Kids(Icon(IconCheck, 12).Fg(tick))
	}
	if c.Icon != nil {
		ic := t.TextDim
		if halo {
			ic = fg
		}
		e.Kids(Icon(c.Icon, 13).Fg(ic))
	}
	e.Kids(Text(c.Label).Size(t.FontSize - 1).NoWrap())
	if c.Removable {
		x := IconButton(t, c.ID+".remove", IconClose).Size(10).W(Px(16)).H(Px(16)).Radius(8).Tooltip("Remove")
		e.Kids(x).Padding(0, 4, 0, 10)
		if halo {
			x.W(Px(20)).H(Px(20)).Radius(10)
			e.Padding(0, 4, 0, 12)
		}
	}
	if c.Toggle && halo {
		e.ID(c.ID).Focusable().Cursor(CursorPointer).FocusVisible(t.focusRing)
		if !c.On {
			e.Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text })
		}
		e.role, e.on = roleToggle, c.On
	} else if c.Toggle {
		e.ID(c.ID).Focusable().Cursor(CursorPointer).
			Hover(func(s *Style) { s.BorderColor = t.Accent.WithAlpha(0.6) }).
			Focused(func(s *Style) { s.BorderColor = t.Accent })
		e.role, e.on = roleToggle, c.On
	}
	return e
}

// TokensChanged reports a TokenInput's tokens changed: one added, or
// removed.
type TokensChanged struct {
	ID     string
	Tokens []string
}

func (TokensChanged) isEvent() {}

// tokenSpec is a TokenInput's: its tokens, for the keys to change.
type tokenSpec struct {
	id     string
	tokens []string
}

// TokenInput is a field of tokens (tags, recipients, filters): its
// tokens as removable chips, then a field (its ID id + ".text", with
// TextInput's events) for the next. Space, a comma or Enter turns
// what's typed into a token; Backspace with nothing typed takes the
// last one off, as do the chips' ×s. Either way it sends
// TokensChanged{ID: id, Tokens}, and the app keeps them.
func TokenInput(t *Theme, id string, tokens []string, text, placeholder string) *El {
	spec := &tokenSpec{id: id, tokens: tokens}
	box := Row().ID(id).Wrap().Gap(4).Align(Center).Padding(3, 4).MinH(Px(32)).
		Radius(t.ControlRadius).Bg(t.Surface).Border(1, t.Border).Transition(t.Transition).FocusWithin(t.focusRing)
	if t.spec().halo {
		haloField(t, box)
	}
	for i, tok := range tokens {
		c := Chip(t, ChipSpec{ID: id + "\x00" + strconv.Itoa(i), Label: tok, Removable: true}).Key("tok." + tok)
		x := c.kids[len(c.kids)-1]
		x.role, x.optOf, x.optValue = roleTokenRemove, id, strconv.Itoa(i)
		x.tokens = spec
		box.Kids(c)
	}
	if len(tokens) > 0 {
		placeholder = ""
	}
	field := TextInput(t, id+".text", text).Key("field").Placeholder(placeholder).W(Px(60)).Grow(1).
		bare().Padding(3, 4).
		Focused(unringed)
	field.tokens = spec
	box.Kids(field)
	if t.spec().mac {
		// A field's height, as the text fields beside it, with its chips
		// fitting inside it.
		macFieldBox(t, box)
		box.MinH(Px(0)).Padding(0, 2)
		field.Padding(t.spec().fieldPad[0], 4)
		h := macM(t).btnH - 4
		for _, c := range box.kids[:len(tokens)] {
			c.H(Px(h)).Radius(h / 2)
		}
	}
	return box.widget("token-input")
}

// tokenKey handles the keys that make and remove tokens in a
// TokenInput's field; it reports whether it took the key.
func (w *Window) tokenKey(f *node, k Key, text string, mods Mods) bool {
	sp, ed := f.el.tokens, f.edit
	if sp == nil || ed == nil || mods&(ModCtrl|ModAlt|ModSuper) != 0 {
		return false
	}
	switch {
	case k == KeyBackspace && len(ed.text) == 0:
		if n := len(sp.tokens); n > 0 {
			w.emit(TokensChanged{ID: sp.id, Tokens: slices.Clone(sp.tokens[:n-1])})
		}
		return true
	case k == KeyEnter || k == keyKPEnter || text == "," || (text != "" && unicode.IsSpace([]rune(text)[0])):
		tok := strings.TrimSpace(strings.TrimRight(string(ed.text), ","))
		if tok == "" {
			return k != KeyEnter && k != keyKPEnter // a lone space or comma: nothing; Enter: the field's
		}
		ed.set("")
		w.emit(TextChanged{ID: f.el.id, Text: ed.changed()})
		if !slices.Contains(sp.tokens, tok) {
			w.emit(TokensChanged{ID: sp.id, Tokens: append(slices.Clone(sp.tokens), tok)})
		}
		w.styleDirty, w.dirty = true, true
		return true
	}
	return false
}

// tokenRemove handles a token chip's ×.
func (w *Window) tokenRemove(n *node) {
	sp := n.el.tokens
	i, err := strconv.Atoi(n.el.optValue)
	if sp == nil || err != nil || i < 0 || i >= len(sp.tokens) {
		return
	}
	w.emit(TokensChanged{ID: sp.id, Tokens: slices.Delete(slices.Clone(sp.tokens), i, i+1)})
	if f := w.byID(sp.id + ".text"); f != nil {
		w.setFocus(f)
	}
}
