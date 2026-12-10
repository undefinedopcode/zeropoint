package zeropoint

import (
	"slices"
	"testing"
)

func TestChips(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Row(
		Chip(th, ChipSpec{ID: "f.running", Label: "Running", Toggle: true}),
		Chip(th, ChipSpec{ID: "tag.go", Label: "go", Removable: true}),
	).Gap(6))
	h.click(h.node("f.running"))
	if e := only[Toggled](h.events()); len(e) != 1 || e[0] != (Toggled{"f.running", true}) {
		t.Fatalf("toggle: %+v", e)
	}
	h.click(h.node("tag.go.remove"))
	if e := only[Click](h.events()); len(e) != 1 || e[0].ID != "tag.go.remove" {
		t.Fatalf("remove: %+v", e)
	}
}

// Words typed become tokens: space, comma or Enter; Backspace in an
// empty field and the chips' ×s take them off.
func TestTokenInput(t *testing.T) {
	th := &DarkTheme
	tokens, text := []string{"go"}, ""
	view := func() *El { return Col(TokenInput(th, "tags", tokens, text, "Add tags")).W(Px(400)) }
	h := newHarness(t, view())
	feed := func() []TokensChanged {
		var out []TokensChanged
		for _, ev := range h.events() {
			switch e := ev.(type) {
			case TokensChanged:
				tokens = e.Tokens
				out = append(out, e)
			case TextChanged:
				text = e.Text
			}
		}
		h.show(view())
		return out
	}
	h.click(h.node("tags.text"))
	h.typeText("rust")
	feed()
	h.key(Key(' '), " ", 0)
	if ev := feed(); len(ev) != 1 || !slices.Equal(tokens, []string{"go", "rust"}) || text != "" {
		t.Fatalf("space: %+v %v %q", ev, tokens, text)
	}
	h.typeText("zig")
	feed()
	h.key(Key(','), ",", 0)
	h.typeText("go") // already there: not again
	feed()
	h.key(KeyEnter, "", 0)
	feed()
	if !slices.Equal(tokens, []string{"go", "rust", "zig"}) || text != "" {
		t.Fatalf("comma, enter: %v %q", tokens, text)
	}
	h.key(Key(' '), " ", 0) // nothing typed: no token
	if ev := feed(); len(ev) != 0 {
		t.Fatalf("empty: %+v", ev)
	}
	h.key(KeyBackspace, "", 0)
	feed()
	if !slices.Equal(tokens, []string{"go", "rust"}) {
		t.Fatalf("backspace: %v", tokens)
	}
	h.click(h.node("tags\x000.remove"))
	feed()
	if !slices.Equal(tokens, []string{"rust"}) || h.w.focus != h.node("tags.text") {
		t.Fatalf("×: %v", tokens)
	}
}

func TestDisclosureAndAccordion(t *testing.T) {
	th := &DarkTheme
	open := false
	view := func() *El {
		return Col(Disclosure(th, "adv", "Advanced", open, Text("body").ID("adv.text"))).W(Px(300))
	}
	h := newHarness(t, view())
	if h.w.byID("adv.text") != nil {
		t.Fatal("closed: body shown")
	}
	h.click(h.node("adv"))
	if e := only[Toggled](h.events()); len(e) != 1 || !e[0].On {
		t.Fatalf("open: %+v", e)
	}
	open = true
	h.show(view())
	if h.w.byID("adv.text") == nil {
		t.Fatal("open: no body")
	}

	sec := "a"
	acc := func() *El {
		return Col(Accordion(th, "acc", sec,
			AccordionSection{Key: "a", Title: "A", Body: Text("aa").ID("a.body")},
			AccordionSection{Key: "b", Title: "B", Body: Text("bb").ID("b.body")})).W(Px(300))
	}
	h.show(acc())
	if h.w.byID("a.body") == nil || h.w.byID("b.body") != nil {
		t.Fatal("one open")
	}
	h.click(h.node("acc\x00b"))
	for _, ev := range h.events() {
		if k, ok := AccordionEvent("acc", ev); ok {
			sec = k
		}
	}
	h.show(acc())
	if sec != "b" || h.w.byID("b.body") == nil {
		t.Fatalf("now %q", sec)
	}
	h.click(h.node("acc\x00b"))
	for _, ev := range h.events() {
		if k, ok := AccordionEvent("acc", ev); ok {
			sec = k
		}
	}
	if sec != "" {
		t.Fatal("closing the open one")
	}
}

func TestBreadcrumb(t *testing.T) {
	th := &DarkTheme
	cr := []Crumb{{Key: "home", Label: "Home"}, {Key: "src", Label: "src"}, {Key: "zp", Label: "zeropoint"}, {Key: "cmd", Label: "cmd"}, {Key: "demo", Label: "zeropoint-demo"}}
	h := newHarness(t, Row(Breadcrumb(th, "bc", cr, 0)).W(Px(700)))
	if !h.has("bc\x00home") || !h.has("bc\x00cmd") || h.has("bc\x00demo") {
		t.Fatal("all but the current are links")
	}
	h.click(h.node("bc\x00src"))
	if k, ok := CrumbOf("bc", h.events()[0]); !ok || k != "src" {
		t.Fatalf("crumb %q", k)
	}
	// Three at most: Home, …, cmd, zeropoint-demo; the … opens a menu of
	// the others.
	h.show(Row(Breadcrumb(th, "bc", cr, 3)).W(Px(700)))
	if !h.has("bc\x00home") || h.has("bc\x00src") || !h.has("bc\x00cmd") || !h.has("bc.more") {
		t.Fatal("collapsed")
	}
	h.click(h.node("bc.more"))
	h.show(Row(Breadcrumb(th, "bc", cr, 3)).W(Px(700)))
	if !h.has("bc\x00src") || !h.has("bc\x00zp") {
		t.Fatal("the … menu")
	}
	if e := h.events(); len(e) != 0 {
		t.Fatalf("opening told the app: %+v", e)
	}
	h.click(h.node("bc\x00zp"))
	if k, ok := CrumbOf("bc", h.events()[0]); !ok || k != "zp" {
		t.Fatalf("from the menu %q", k)
	}
	h.show(Row(Breadcrumb(th, "bc", cr, 3)).W(Px(700)))
	if h.node("bc.more").ctxOpen {
		t.Fatal("menu still open")
	}
}

func TestDetails(t *testing.T) {
	th := DarkTheme
	view := func() *El {
		return Col(
			Details(&th, "d", false, Text("Summary"), Text("Hidden body").ID("body")),
			Text("After").ID("after"),
		).SelectableText()
	}
	h := newHarness(t, view())
	d := h.node("d")
	closedY := h.node("after").abs.Y
	shown := func() bool { return h.node("after").abs.Y > closedY }
	var head *node
	d.walk(func(n *node) bool {
		if n.el.foldHead {
			head = n
		}
		return head == nil
	})
	// Clicking the summary opens it; what's below moves down.
	h.click(head)
	if !shown() {
		t.Fatal("clicked: still closed")
	}
	var toggled []Toggled
	for _, e := range h.events() {
		if tg, ok := e.(Toggled); ok {
			toggled = append(toggled, tg)
		}
	}
	if len(toggled) != 1 || toggled[0] != (Toggled{ID: "d", On: true}) {
		t.Fatalf("events %v", toggled)
	}
	// A rebuilt view (still saying closed) keeps it open.
	h.show(view())
	if !shown() {
		t.Fatal("rebuilt: closed again")
	}
	// Space on its focused header closes it.
	h.w.setFocus(head)
	h.key(keySpace, " ", 0)
	if shown() {
		t.Fatal("Space: still open")
	}
}

// On a Mac a TokenInput is a text field's height, chips and all, so it
// lines up with the fields beside it.
func TestTokenInputMacHeight(t *testing.T) {
	for _, look := range []Look{LookMac, LookTahoe} {
		th := look.Theme(true)
		h := newHarness(t, Col(
			TextInput(&th, "name", "x"),
			TokenInput(&th, "empty", nil, "", "Add a tag"),
			TokenInput(&th, "tags", []string{"work", "home"}, "", ""),
		).W(Px(300)).Gap(8))
		want := h.node("name").abs.H / h.w.scale
		for _, id := range []string{"empty", "tags"} {
			if got := h.node(id).abs.H / h.w.scale; got != want {
				t.Errorf("%v %s: %vpx high; the text field is %v", look, id, got, want)
			}
		}
	}
}
