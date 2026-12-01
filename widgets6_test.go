package zeropoint

import (
	"slices"
	"testing"
)

// A hover card opens once the pointer rests, stays while it's on the
// element or the card, and goes a moment after it leaves both.
func TestHoverCard(t *testing.T) {
	th := &DarkTheme
	built := 0
	view := func() *El {
		return Col(
			Text("user").ID("user").Tooltip("ignored").HoverCard(func() *El {
				built++
				return HoverCardPanel(th, Text("Ada Lovelace").ID("card.name"), Button(th, "card.follow", "Follow"))
			}),
			Spacer().H(Px(300)),
			Text("elsewhere").ID("away"),
		).W(Px(400)).H(Px(500))
	}
	h := newHarness(t, view())
	if built != 0 {
		t.Fatal("built before it's shown")
	}
	h.over(h.node("user"))
	h.frame()
	u := h.node("user")
	if !u.hcOpen || h.w.byID("card.name") == nil || built == 0 {
		t.Fatalf("not open: %v", u.hcOpen)
	}
	if h.w.tip.visible {
		t.Fatal("the tooltip shows too")
	}
	// Into the card: stays.
	h.over(h.node("card.follow"))
	h.frame()
	if !u.hcOpen {
		t.Fatal("closed on moving into it")
	}
	h.click(h.node("card.follow"))
	if e := only[Click](h.events()); len(e) != 1 || e[0].ID != "card.follow" {
		t.Fatalf("clicking in the card: %+v", e)
	}
	// Away: goes after the grace.
	h.over(h.node("away"))
	h.frame()
	if u.hcOpen {
		t.Fatal("still open after leaving")
	}
	// Escape closes it.
	h.over(h.node("user"))
	h.frame()
	if !u.hcOpen {
		t.Fatal("not reopened")
	}
	h.key(KeyEscape, "", 0)
	h.frame()
	if u.hcOpen {
		t.Fatal("Escape")
	}
}

func TestShortcutSheet(t *testing.T) {
	th := &DarkTheme
	if s := ShortcutLabel(Key('t'), ModCtrl|ModShift); s != ChordLabel("Ctrl+Shift+T") {
		t.Fatal(s)
	}
	if s := ShortcutLabel(KeyPageDown, ModAlt); s != ChordLabel("Alt+PgDn") {
		t.Fatal(s)
	}
	if s := ShortcutLabel(0xffbe+4, 0); s != "F5" {
		t.Fatal(s)
	}
	sc := []Shortcut{{ID: "new", Key: 't', Mods: ModCtrl}, {ID: "close", Key: 'w', Mods: ModCtrl}, {ID: "secret", Key: 'q', Mods: ModCtrl}}
	labels := map[string][2]string{"new": {"Tabs", "New tab"}, "close": {"Tabs", "Close tab"}}
	items := HelpFor(sc, func(id string) (string, string) { return labels[id][0], labels[id][1] })
	items = append(items, ShortcutHelp{Group: "Mouse", Label: "Open link", Keys: "Ctrl+Click"})
	if len(items) != 3 {
		t.Fatalf("unlabelled kept: %+v", items)
	}
	query := ""
	view := func() *El {
		return Stack(Text("app"), Modal(th, "keys", true, ShortcutSheet(th, "keys", items, query)))
	}
	h := newHarness(t, view())
	if h.w.focus == nil || h.w.focus.el.id != "keys.search" {
		t.Fatal("search doesn't take the keyboard")
	}
	primaryCap := "Ctrl"
	if macCommand {
		primaryCap = "⌘"
	}
	count := func() (n int) {
		h.w.tree.walk(func(x *node) bool {
			if slices.Contains(x.el.classes, "keycap") && x.el.text == primaryCap {
				n++
			}
			return true
		})
		return
	}
	if count() != 3 {
		t.Fatalf("all: %d", count())
	}
	h.typeText("close")
	for _, ev := range h.events() {
		if e, ok := ev.(TextChanged); ok {
			query = e.Text
		}
	}
	h.show(view())
	if count() != 1 {
		t.Fatalf("filtered: %d", count())
	}
	query = "zzz"
	h.show(view())
	if count() != 0 {
		t.Fatal("none")
	}
}

func TestCoachmark(t *testing.T) {
	th := &DarkTheme
	step := 0
	view := func() *El {
		a, b := Button(th, "a", "Filter"), Button(th, "b", "New")
		if step == 0 {
			Coachmark(th, a, CoachSpec{ID: "tour", Title: "Filter tabs", Text: "Ctrl+Alt+F", Step: 0, Steps: 2})
		} else if step == 1 {
			Coachmark(th, b, CoachSpec{ID: "tour", Title: "New tab", Text: "Ctrl+T", Step: 1, Steps: 2})
		}
		return Row(a, b).Gap(10)
	}
	h := newHarness(t, view())
	if h.w.byID("tour.next") == nil || h.w.byID("tour.back") != nil || h.w.byID("tour.skip") != nil {
		t.Fatal("step 1's buttons")
	}
	if len(h.node("a").style.Shadows) == 0 {
		t.Fatal("no ring")
	}
	h.click(h.node("tour.next"))
	if e := only[Click](h.events()); len(e) != 1 || e[0].ID != "tour.next" {
		t.Fatalf("next: %+v", e)
	}
	step = 1
	h.show(view())
	if h.w.byID("tour.back") == nil || h.w.byID("tour.done") == nil || h.w.byID("tour.next") != nil {
		t.Fatal("last step's buttons")
	}
	if h.w.focus != nil && h.w.focus.el.id == "tour.done" {
		t.Fatal("took the keyboard without Focus")
	}
	h.key(KeyEscape, "", 0)
	if e := only[Click](h.events()); len(e) != 1 || e[0].ID != "tour.done" {
		t.Fatalf("escape: %+v", e)
	}
}
