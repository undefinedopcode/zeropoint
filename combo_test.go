package zeropoint

import (
	"strings"
	"testing"
)

func TestCombobox(t *testing.T) {
	th := &DarkTheme
	hosts := []string{"pallid-owl", "quiet-moth", "brisk-drake", "ninjakittylx"}
	text, strict := "", false
	view := func() *El {
		var items []Option
		for _, h := range hosts {
			if text != "" && strings.Contains(h, text) {
				items = append(items, Option{Value: h})
			}
		}
		return Col(Combobox(th, "host", text, items, strict).W(Px(260)), Button(th, "other", "Other")).Padding(20).Gap(8).Align(Start)
	}
	h := newHarness(t, view())
	feed := func() []Event {
		evs := h.events()
		for _, ev := range evs {
			if e, ok := ev.(TextChanged); ok && e.ID == "host" {
				text = e.Text
			}
		}
		h.show(view())
		return evs
	}
	field := h.node("host")
	sugg := func(v string) bool { return h.w.byID(comboList("host")+"\x00"+v) != nil }
	open := func() bool { return field.comboOpen && field.pop != nil && field.el.popOpen }

	h.click(field)
	h.typeText("l")
	feed()
	if !open() || !sugg("pallid-owl") || !sugg("ninjakittylx") || sugg("quiet-moth") {
		t.Fatal("typing: suggestions")
	}
	// ↓↓ picks the second; Enter chooses it.
	h.key(KeyDown, "", 0)
	h.key(KeyDown, "", 0)
	if evs := h.events(); len(evs) != 0 {
		t.Fatalf("picking told the app: %+v", evs)
	}
	h.key(KeyEnter, "", 0)
	evs := feed()
	if s := only[Selected](evs); len(s) != 1 || s[0] != (Selected{"host", "ninjakittylx"}) || text != "ninjakittylx" {
		t.Fatalf("enter: %+v, text %q", evs, text)
	}
	if open() || string(field.edit.text) != "ninjakittylx" || len(only[Submit](evs)) != 0 {
		t.Fatal("after choosing: closed, the field has it, no Submit")
	}

	// Tab chooses the first when none is picked.
	h.key(KeyBackspace, "", 0)
	feed() // "ninjakittyl"
	h.key(KeyTab, "", 0)
	if s := only[Selected](feed()); len(s) != 1 || s[0].Value != "ninjakittylx" || h.w.focus != field {
		t.Fatalf("tab: %+v", s)
	}

	// Escape closes; ↓ opens again; a click chooses.
	h.typeText("x")
	feed()
	text = "k"
	h.show(view())
	h.key(KeyDown, "", 0)
	h.show(view())
	if !open() {
		t.Fatal("↓ didn't open")
	}
	h.key(KeyEscape, "", 0)
	h.show(view())
	if open() {
		t.Fatal("Escape didn't close")
	}
	h.key(KeyDown, "", 0)
	h.show(view())
	h.click(h.w.byID(comboList("host") + "\x00brisk-drake"))
	if s := only[Selected](feed()); len(s) != 1 || s[0].Value != "brisk-drake" || open() {
		t.Fatalf("click: %+v", s)
	}

	// Free text: Enter with none picked submits; strict, it doesn't.
	h.typeText("z")
	feed()
	h.key(KeyEnter, "", 0)
	if s := only[Submit](h.events()); len(s) != 1 {
		t.Fatal("free text: no Submit")
	}
	strict = true
	h.show(view())
	h.key(KeyEnter, "", 0)
	if s := only[Submit](h.events()); len(s) != 0 {
		t.Fatal("strict: Submit")
	}

	// Leaving the field closes them.
	text = "a"
	h.show(view())
	h.key(KeyDown, "", 0)
	h.show(view())
	h.click(h.node("other"))
	h.show(view())
	if open() {
		t.Fatal("leaving didn't close")
	}
}

func TestComboboxButton(t *testing.T) {
	th := LookMac.Theme(false)
	view := func() *El {
		return Col(Combobox(&th, "font", "Helvetica", Opts("Helvetica", "Menlo", "Monaco"), false).W(Px(200))).Padding(20).Align(Start)
	}
	h := newHarness(t, view())
	field := h.node("font")
	var btn *node
	field.walk(func(n *node) bool {
		if n.el.comboBtn != "" {
			btn = n
		}
		return true
	})
	if btn == nil {
		t.Fatal("no ▾")
	}
	if b, f := btn.abs, field.abs; b.X+b.W > f.X+f.W || b.X < f.X+f.W-30 {
		t.Fatalf("the ▾ at %v, the field %v: want it at the field's end", b, f)
	}
	h.click(btn)
	h.show(view())
	if h.w.focus != field || !field.comboOpen || field.pop == nil {
		t.Fatalf("clicked the ▾: focus %v, open %v; want the suggestions", h.w.focus == field, field.comboOpen)
	}
	h.click(btn)
	h.show(view())
	if field.comboOpen {
		t.Fatal("clicked again: still open")
	}
}

// A suggestion with a very long detail (a history entry's URL) is cut
// short: the menu stays the width asked for, not the line's (which made
// a popup surface 14,000 pixels wide, and crashed the GPU driver).
func TestSuggestionsLongDetail(t *testing.T) {
	th := &DarkTheme
	long := "https://example.com/search?q=" + strings.Repeat("aaaaaaaaaa", 400)
	items := []Option{{Value: long, Label: "A page", Detail: long}, {Value: "b", Label: long}}
	for _, width := range []float32{400, 0} {
		view := func() *El {
			return Col(TextInput(th, "addr", "a").Suggestions(th, items, width).W(Px(300))).Padding(20)
		}
		h := newHarness(t, view())
		field := h.node("addr")
		h.click(field)
		h.typeText("a")
		h.show(view())
		if !field.comboOpen || field.pop == nil || field.pop.ln == nil {
			t.Fatalf("width %v: no suggestions shown", width)
		}
		got := field.pop.ln.Layout.W / h.w.scale
		want := width
		if want == 0 {
			want = 560
		}
		if got > want+1 {
			t.Errorf("width %v: menu %.0f wide, want at most %.0f", width, got, want)
		}
	}
}
