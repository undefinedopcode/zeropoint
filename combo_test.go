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
