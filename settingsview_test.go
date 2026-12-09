package zeropoint

import (
	"slices"
	"testing"
)

func testSettings() ([]SettingsPage, []Setting) {
	pages := []SettingsPage{
		{Key: "look", Label: "Appearance"},
		{Key: "term", Label: "Terminal", Keywords: []string{"cursor"}},
		{Key: "colours", Label: "Colours", Keywords: []string{"scheme", "gallery"}},
	}
	settings := []Setting{
		{ID: "font", Page: "look", Section: "Font", Label: "Family", Value: "Hack", Default: "monospace",
			Options: []Option{{Value: "monospace"}, {Value: "Hack"}}},
		{ID: "size", Page: "look", Section: "Font", Label: "Size", Value: 12.0, Default: 12.0, Min: 6, Max: 48, Step: 0.5, Suffix: "pt"},
		{ID: "bold", Page: "look", Section: "Rendering", Label: "Bold text in bright colours", Description: "As older terminals drew it.",
			Value: true, Default: false},
		{ID: "shape", Page: "term", Section: "Cursor", Label: "Shape", Keywords: []string{"caret"}, Value: "bar", Default: "block",
			Options: []Option{{Value: "block"}, {Value: "bar"}}},
		{ID: "contrast", Page: "colours", Section: "Readability", Label: "Minimum contrast", Value: 3.0, Default: 1.0,
			Slider: true, Min: 1, Max: 7, Step: 0.5, Format: "%.1f:1"},
		{ID: "blink", Page: "term", Section: "Cursor", Label: "Blink", Value: "on", Default: "on", Segmented: true,
			Options: []Option{{Value: "on"}, {Value: "off"}}},
		{ID: "dir", Page: "term", Label: "Start in", Value: "~/src", Default: ""},
		{ID: "silence", Page: "term", Label: "Silence", Control: func() *El { return Row(Switch(&DarkTheme, "watch", "", true)) }, Value: true, Default: false,
			Reset: []Event{Toggled{ID: "watch", On: false}}},
	}
	return pages, settings
}

func ids(ss []Setting) []string {
	var out []string
	for _, s := range ss {
		out = append(out, s.ID)
	}
	return out
}

// Search finds settings by label, description, keyword, section and
// page, every word.
func TestSettingsSearch(t *testing.T) {
	pages, settings := testSettings()
	for q, want := range map[string][]string{
		"size":           {"size"},
		"OLDER":          {"bold"},         // the description
		"caret":          {"shape"},        // a keyword
		"font":           {"font", "size"}, // the section
		"terminal start": {"dir"},          // the page and the label
		"contrast min":   {"contrast"},     // words in any order
		"bold nothing":   nil,              // every word
	} {
		if got := ids(SettingsMatches(q, pages, settings)); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
	if len(SettingsMatches("  ", pages, settings)) != 0 {
		t.Error("an empty search found something")
	}
}

// Resets are the controls' own events with their defaults; a page's,
// every setting on it away from its default.
func TestSettingsReset(t *testing.T) {
	pages, settings := testSettings()
	_ = pages
	st := &SettingsState{ID: "set", Page: "look"}
	for id, want := range map[string]Event{
		"font.reset":     Selected{ID: "font", Value: "monospace"},
		"bold.reset":     Toggled{ID: "bold", On: false},
		"contrast.reset": ValueChanged{ID: "contrast", Value: 1, Final: true},
		"dir.reset":      TextChanged{ID: "dir", Text: ""},
		"silence.reset":  Toggled{ID: "watch", On: false},
	} {
		r, ok := st.Event(Click{ID: id}, settings)
		if !ok || len(r.Changes) != 1 || r.Changes[0] != want {
			t.Errorf("%s: %+v %v, want %+v", id, r.Changes, ok, want)
		}
	}
	r, _ := st.Event(Click{ID: "set.resetpage"}, settings)
	if len(r.Changes) != 2 { // font and bold; size is at its default
		t.Errorf("page reset: %+v", r.Changes)
	}
	if settings[1].modified() || !settings[0].modified() {
		t.Error("modified")
	}
	if _, ok := st.Event(Click{ID: "nothing.reset"}, settings); ok {
		t.Error("an unknown setting's reset taken")
	}
}

func TestSettingsState(t *testing.T) {
	_, settings := testSettings()
	st := &SettingsState{ID: "set"}
	st.Event(Selected{ID: "set.page", Value: "term"}, settings)
	st.Event(TextChanged{ID: "set.search", Text: "cur"}, settings)
	if st.Page != "term" || st.Query != "cur" {
		t.Fatalf("%+v", st)
	}
	st.Event(Click{ID: "set.goto.colours"}, settings)
	if st.Page != "colours" || st.Query != "" {
		t.Fatalf("goto: %+v", st)
	}
	if r, ok := st.Event(ShortcutPressed{ID: "set.find"}, settings); !ok || r.Focus != "set.search" {
		t.Fatal("find")
	}
	st.Event(Click{ID: "set.back"}, settings)
	if st.Page != "" {
		t.Fatal("back")
	}
	if _, ok := st.Event(Selected{ID: "other", Value: "x"}, settings); ok {
		t.Fatal("took another's event")
	}
}

// The view: the page's rows with resets where modified; the search's
// results by page; narrow, the list, then a page with a back button.
func TestSettingsView(t *testing.T) {
	pages, settings := testSettings()
	st := &SettingsState{ID: "set"}
	view := func() *El { return Col(SettingsView(&DarkTheme, st, pages, settings)).W(Px(760)).H(Px(560)) }
	h := newHarness(t, view())
	if st.Page != "look" || !h.has("font") || !h.has("size") || h.has("shape") {
		t.Fatal("first page")
	}
	if !h.has("font.reset") || h.has("size.reset") || !h.has("set.resetpage") {
		t.Fatal("resets")
	}
	h.click(h.node("bold.reset"))
	ev := h.events()
	if len(ev) != 1 {
		t.Fatalf("%+v", ev)
	}
	if r, ok := st.Event(ev[0], settings); !ok || r.Changes[0] != (Toggled{ID: "bold", On: false}) {
		t.Fatalf("reset click: %+v", r)
	}

	st.Query = "s" // size, shape, start in, silence, colours' "scheme" ...
	h.show(view())
	for _, id := range []string{"set.goto.look", "set.goto.term", "set.goto.colours", "size", "shape", "set.clear"} {
		if !h.has(id) {
			t.Fatalf("search: no %s", id)
		}
	}
	st.Query = "zzz"
	h.show(view())
	if h.has("font") || h.has("set.goto.look") {
		t.Fatal("nothing should match")
	}

	st.Query, st.Narrow, st.Page = "", true, ""
	h.show(view())
	if !h.has("set.page") || h.has("font") {
		t.Fatal("narrow: not the list")
	}
	st.Page = "term"
	h.show(view())
	if !h.has("set.back") || !h.has("shape") || h.has("set.page") {
		t.Fatal("narrow page")
	}
	if !h.has("blink\x00off") || h.node("shape").el.role != roleSelect {
		t.Fatal("segmented: a Segmented's options, a Select's not")
	}
}

// The search field keeps the keyboard as the first letter's typed (the
// clear button showing beside it then).
func TestSettingsSearchKeepsFocus(t *testing.T) {
	pages, settings := testSettings()
	st := &SettingsState{ID: "set"}
	view := func() *El { return Col(SettingsView(&DarkTheme, st, pages, settings)).W(Px(700)).H(Px(500)) }
	h := newHarness(t, view())
	h.click(h.node("set.search"))
	for i, c := range "sil" {
		h.typeText(string(c))
		for _, ev := range h.events() {
			st.Event(ev, settings)
		}
		h.show(view())
		if h.w.focus != h.node("set.search") {
			t.Fatalf("after %d letters (%q): focus lost", i+1, st.Query)
		}
	}
	if st.Query != "sil" || !h.has("set.clear") {
		t.Fatalf("query %q", st.Query)
	}
}

// A wide setting's control goes under its label, the row's width.
func TestSettingsWide(t *testing.T) {
	list := Setting{ID: "fonts", Label: "Fonts", Control: func() *El { return Col().ID("fonts.list") }, Wide: true}
	row := settingRow(&DarkTheme, list, nil)
	if !row.style.Column || len(row.kids) != 2 || row.kids[1].style.Width != Pct(100) {
		t.Fatalf("wide row %+v", row.style)
	}
	list.Wide = false
	if row := settingRow(&DarkTheme, list, nil); row.style.Column {
		t.Fatal("a narrow row's a column")
	}
}

// A wide setting's label and description are the page's width: its
// description wraps there.
func TestSettingsWideWraps(t *testing.T) {
	long := "A description long enough that it can't be on one line in a settings window five hundred pixels wide, so it has to wrap."
	for _, look := range []Look{LookZeropoint, LookTahoe} {
		thv := DarkTheme.WithLook(look)
		th := &thv
		pages := []SettingsPage{{Key: "p", Label: "Page"}}
		set := []Setting{
			{ID: "n", Page: "p", Section: "S", Label: "Narrow", Value: true, Default: true},
			{ID: "fonts", Page: "p", Section: "S", Label: "Fonts", Description: long, Wide: true,
				Control: func() *El {
					return Col(ListView(th, "fonts.lv", "", Row(Text("a.sf2").Ellipsis()).Key("a")).H(Px(40))).ID("fonts.list")
				}},
		}
		st := &SettingsState{ID: "set", Page: "p", Query: "fonts"}
		h := newHarness(t, Col(SettingsView(th, st, pages, set)).W(Px(700)).H(Px(400)))
		list := h.node("fonts.list")
		var row *node
		h.w.tree.walk(func(n *node) bool {
			if n.el.key == "fonts" {
				row = n
			}
			return row == nil
		})
		if row == nil {
			t.Fatal("no row")
		}
		head := row.kids[0]
		if head.abs.X < row.abs.X-0.5 || head.abs.X+head.abs.W > row.abs.X+row.abs.W+0.5 || head.abs.H < 30 || list.abs.W < head.abs.W-1 {
			t.Fatalf("%v: the label's row %+v, the list %+v, in %+v", look, head.abs, list.abs, row.abs)
		}
	}
}
