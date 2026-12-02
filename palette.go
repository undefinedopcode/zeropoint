package zeropoint

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// PaletteItem is one of a Palette's results.
type PaletteItem struct {
	Key      string
	Label    string
	Category string // dimmed, just after the label: "Pane", "App"
	Detail   string // dimmed, below the label
	Hint     string // dimmed, on the right: a kind, a count
	Keys     string // a shortcut, "Ctrl+Shift+T", as a key pill on the right
	// Recording shows the item waiting for a new shortcut (Window.RecordKey):
	// an accent pill in place of Keys saying so.
	Recording bool
	Icon      *IconImage
	// Checkable items show a tick circle, for picking several: Enter or a
	// click sends Activated, the app flips Checked, and Ctrl+Enter
	// (Submit) finishes.
	Checkable, Checked bool
}

// PaletteSpec is what a Palette shows.
type PaletteSpec struct {
	Title       string // optional: a prompt's question
	Note        string // optional: a dimmed line under the title, what to type
	Placeholder string
	Query       string // the field's text, as for TextInput
	Items       []PaletteItem
	Selected    string // the selected item's Key
	Empty       string // shown when there are no items
	// Footer is key hints, "key what" separated by four spaces, as
	// "↑↓ Move    ↵ Run    Esc Close" ("" for the default): each key
	// shown brighter than what it does.
	Footer string
}

// Palette is a command palette or prompt: a panel near the top of the
// window with a search field over a list of results, for the last layer
// of a Stack. The app filters Items as the query changes; words of the
// query are shown in bold in the labels. Focus stays in the field while
// ↑↓ and Page Up and Down move the selection (Selected{ID: id}); Enter or
// a click sends Activated{ID: id}, and Ctrl+Enter sends Submit with the
// query. The field's events carry id + ".query". Escape and clicks
// outside send Click{ID: id}, to close it. Keep it in the tree and toggle
// open, like Modal.
func Palette(t *Theme, id string, open bool, p PaletteSpec) *El {
	const d = 140 * time.Millisecond
	field := TextInput(t, id+".query", p.Query).Placeholder(p.Placeholder).W(Px(100)).Grow(1).
		Bg(Transparent).Border(0, Transparent).Padding(4, 2).Size(t.FontSize + 3).
		Focused(func(s *Style) { s.BorderColor = Transparent }).AutoFocus()
	field.listFor = id
	if slices.ContainsFunc(p.Items, func(it PaletteItem) bool { return it.Recording }) {
		field.ReadOnly(true) // the keys are for the shortcut
	}
	head := Row(Icon(IconSearch, 18).Fg(t.TextDim), field).Gap(8).Align(Center).Padding(10, 14)

	words := strings.Fields(strings.ToLower(p.Query))
	checkable := false
	var rows []*El
	for _, it := range p.Items {
		r := Row().Key(it.Key).Gap(10).Align(Center).Padding(7, 10)
		if it.Checkable {
			checkable = true
			r.Kids(tickCircle(t, it.Checked))
		}
		if it.Icon != nil {
			r.Kids(Icon(it.Icon, 16).Fg(t.TextDim))
		}
		var label *El
		if it.Category != "" {
			label = Col(Row(highlight(it.Label, words).Shrink(1),
				Text(it.Category).Fg(t.TextDim).Shrink(0)).Gap(8).Align(Center).MinW(Px(0))).Grow(1).MinW(Px(0))
		} else {
			label = Col(highlight(it.Label, words)).Grow(1).MinW(Px(0))
		}
		if it.Detail != "" {
			label.Kids(Text(it.Detail).Size(t.FontSize - 1).Fg(t.TextDim).Ellipsis())
		}
		r.Kids(label)
		if it.Hint != "" {
			r.Kids(Text(ChordLabel(it.Hint)).Size(t.FontSize - 1).Fg(t.TextDim).Shrink(0))
		}
		switch {
		case it.Recording:
			r.Kids(Text("Press the new shortcut…").Size(t.FontSize-2).Fg(t.Accent).Padding(1, 8).
				Radius(t.FontSize).Border(1, t.Accent).Shrink(0).widget("key-pill", "recording"))
		case it.Keys != "":
			r.Kids(KeyPill(t, it.Keys))
		}
		rows = append(rows, r)
	}
	panel := Col(head).Shrink(1).MinH(Px(0))
	if p.Title != "" || p.Note != "" {
		top := Col().Gap(3).Padding(12, 16, 0, 16)
		if p.Title != "" {
			top.Kids(Text(p.Title).Bold())
		}
		if p.Note != "" {
			top.Kids(Text(p.Note).Size(t.FontSize - 1).Fg(t.TextDim).Wrap())
		}
		panel = Col(top, head).Shrink(1).MinH(Px(0))
	}
	if len(rows) > 0 {
		list := ListView(t, id, p.Selected, rows...).Padding(4).MaxH(Px(360)).Border(0, Transparent).
			Focused(func(s *Style) { s.BorderColor = Transparent })
		list.focusable, list.listFor = false, id+".query"
		panel.Kids(Col().H(Px(1)).Bg(t.Border), list)
	} else if p.Empty != "" {
		panel.Kids(Col().H(Px(1)).Bg(t.Border), Text(p.Empty).Fg(t.TextDim).Padding(14, 16))
	}
	footer := p.Footer
	if footer == "" {
		footer = "↑↓ Navigate    ↵ Choose    Esc Cancel"
		if checkable {
			footer = "↑↓ Navigate    ↵ Toggle    Ctrl+↵ Done    Esc Cancel"
		}
	}
	panel.Kids(keyHints(t, footer).Padding(4, 14, 9, 14).widget("palette-footer"))

	ty, op, k := float32(0), float32(1), float32(1)
	if !open {
		ty, op, k = -8, 0, 0.98
	}
	box := panel.W(Px(560)).Bg(t.Surface).Border(1, t.Border).Radius(12).Clip().
		Shadow(Shadow{Y: 16, Blur: 48, Color: Hex("#000000").WithAlpha(0.5)}).
		BlockClicks().TrapFocus(open).Translate(0, ty).Scale(k).Transition(d).
		Enter(func(s *Style) { s.TranslateY, s.Scale = -8, 0.98 }).
		widget("palette")
	box.cancel = id
	return Col(box).ID(id+".backdrop").Align(Center).Padding(72, 24, 24, 24).
		Bg(Hex("#000000").WithAlpha(0.25)).Opacity(op).Inert(!open).Transition(d).
		Enter(func(s *Style) { s.Opacity = 0 }).
		widget("palette-backdrop").cancelAs(id)
}

// keyHints is a footer's "key what    key what": the keys brighter.
func keyHints(t *Theme, s string) *El {
	row := Row().Gap(16).Align(Center)
	for _, h := range strings.Split(s, "    ") {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		key, what, _ := strings.Cut(h, " ")
		hint := Row(Text(ChordLabel(key)).Size(t.FontSize - 2).Fg(t.Text.Mix(t.TextDim, 0.35))).Gap(5).Align(Center)
		if what = strings.TrimSpace(what); what != "" {
			hint.Kids(Text(what).Size(t.FontSize - 2).Fg(t.TextDim))
		}
		row.Kids(hint)
	}
	return row
}

// cancelAs makes clicks on e report Click{ID: id}.
func (e *El) cancelAs(id string) *El { e.clickAs = id; return e }

// tickCircle is a multiple-choice mark: an empty ring, or a filled circle
// with a tick.
func tickCircle(t *Theme, on bool) *El {
	c := Row(Icon(IconCheck, 12).Fg(t.OnAccent()).Opacity(0)).W(Px(18)).H(Px(18)).Shrink(0).Radius(9).
		Justify(Center).Align(Center).Border(1.5, t.TextDim).Transition(t.Transition)
	if on {
		c = Row(Icon(IconCheck, 12).Fg(t.OnAccent())).W(Px(18)).H(Px(18)).Shrink(0).Radius(9).
			Justify(Center).Align(Center).Bg(t.Accent).Border(1.5, t.Accent).Transition(t.Transition)
	}
	return c.widget("tick-circle")
}

// highlight shows s with the parts matching any of words (lower case) in
// bold.
func highlight(s string, words []string) *El {
	if len(words) == 0 {
		return Text(s).Ellipsis()
	}
	lower := strings.ToLower(s)
	if len(lower) != len(s) { // case mapping changed byte lengths: no highlights
		return Text(s).Ellipsis()
	}
	mark := make([]bool, len(s))
	for _, w := range words {
		for i := 0; ; {
			j := strings.Index(lower[i:], w)
			if j < 0 {
				break
			}
			for k := i + j; k < i+j+len(w); k++ {
				mark[k] = true
			}
			i += j + max(1, len(w))
		}
	}
	row := Row().MinW(Px(0)).widget("highlight")
	start := 0
	for i := 1; i <= len(s); i++ {
		if i < len(s) && (mark[i] == mark[start] || !utf8.RuneStart(s[i])) {
			continue
		}
		run := Text(s[start:i]).Shrink(0)
		if mark[start] {
			run.Bold()
		}
		row.Kids(run)
		start = i
	}
	if len(row.kids) > 0 {
		row.kids[len(row.kids)-1].Shrink(1).Ellipsis()
	}
	return row
}
