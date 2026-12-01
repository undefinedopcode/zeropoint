package zeropoint

import "testing"

// The filter: an icon that opens into a field (with the keyboard), the
// query typed, Escape clearing and closing it, and focus leaving it empty
// closing it.
func TestFilterField(t *testing.T) {
	th := &DarkTheme
	f := &FilterState{ID: "flt"}
	view := func() *El {
		return Col(Row(FilterField(th, f, "Filter tabs"), Spacer(), IconButton(th, "new", IconPlus)).W(Px(240)), TextInput(th, "other", "")).H(Px(200))
	}
	h := newHarness(t, view())
	if !h.has("flt.open") || h.has("flt") || h.node("flt.open").abs.W > 30*h.w.scale {
		t.Fatal("closed: an icon")
	}
	h.click(h.node("flt.open"))
	for _, ev := range h.events() {
		f.Event(ev)
	}
	h.show(view())
	if !f.Open || !h.has("flt") || h.w.focus == nil || h.w.focus.el.id != "flt" {
		t.Fatal("opened: the field, focused")
	}
	if box := keyed(h, "flt.box"); box.abs.W < 180*h.w.scale {
		t.Fatalf("open: %v wide, not filling the row", box.abs.W/h.w.scale)
	}
	h.typeText("moth")
	for _, ev := range h.events() {
		f.Event(ev)
	}
	if f.Query != "moth" || !f.Matches("april@quiet-moth:~") || f.Matches("brisk-drake") {
		t.Fatalf("query %q", f.Query)
	}
	h.show(view())
	h.key(KeyEscape, "", 0)
	for _, ev := range h.events() {
		f.Event(ev)
	}
	if f.Open || f.Query != "" {
		t.Fatalf("escape: %+v", f)
	}
	// Open and empty, focus elsewhere closes it; with words, it stays.
	f.Open = true
	f.Event(FocusMoved{ID: "other"})
	if f.Open {
		t.Fatal("empty and unfocused, still open")
	}
	f.Open, f.Query = true, "x"
	f.Event(FocusMoved{ID: "other"})
	if !f.Open {
		t.Fatal("closed with a query")
	}
}

func TestFilterNav(t *testing.T) {
	n := testNav(true)
	n.Sections[0].Collapsed = true
	f := &FilterState{Query: "  "}
	if got := FilterNav(n, f, func(it NavItem) string { return it.Label }); len(got.Items) != 4 || !got.Reorderable {
		t.Fatal("no query: all of them")
	}
	f.Query = "dr"
	got := FilterNav(n, f, func(it NavItem) string { return it.Label })
	if len(got.Items) != 1 || got.Items[0].ID != "b" || got.Reorderable || got.Sections[0].Collapsed || !n.Sections[0].Collapsed {
		t.Fatalf("%+v", got)
	}
}
