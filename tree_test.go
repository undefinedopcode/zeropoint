package zeropoint

import "testing"

func testTree() Tree {
	return Tree{ID: "files", Selected: "src", Open: map[string]bool{"src": true}, Items: []TreeItem{
		{ID: "src", Label: "src", Kids: []TreeItem{
			{ID: "main.go", Label: "main.go", Badge: "M"},
			{ID: "ui", Label: "ui", Kids: []TreeItem{{ID: "ui/tree.go", Label: "tree.go"}}},
			{ID: "util", Label: "util", HasKids: true, Loading: true},
		}},
		{ID: "docs", Label: "docs", HasKids: true},
		{ID: "readme", Label: "README.md"},
		{ID: "sum", Label: "go.sum"},
	}}
}

// The tree's rows, indented; clicks and keys come back through
// Tree.Event, which Apply folds into the Tree.
func TestTreeView(t *testing.T) {
	th := &DarkTheme
	tr := testTree()
	view := func() *El { return Col(TreeView(th, tr).H(Px(400))).W(Px(300)) }
	h := newHarness(t, view())
	feed := func() []TreeEvent {
		var out []TreeEvent
		for _, ev := range h.events() {
			if e, ok := tr.Event(ev); ok {
				out = append(out, e)
				tr.Apply(e)
			}
		}
		h.show(view())
		return out
	}
	row := func(id string) *node { return h.w.byID("files\x00" + id) }
	if row("ui/tree.go") != nil || row("main.go") == nil || row("docs") == nil {
		t.Fatal("open and closed items")
	}
	if row("main.go").kids[0].abs.W <= row("src").kids[0].abs.W {
		t.Fatal("children not indented")
	}
	// The chevron opens; the row selects.
	h.click(h.node(treeToggle("files", "ui")))
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeOpen, "ui"}) || row("ui/tree.go") == nil {
		t.Fatalf("open: %+v", ev)
	}
	h.click(row("main.go"))
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeSelect, "main.go"}) {
		t.Fatalf("select: %+v", ev)
	}
	// The keys: down to ui, → into it, ← back to ui, ← closes it.
	h.key(KeyDown, "", 0)
	feed()
	h.key(KeyRight, "", 0) // ui's open: to its first child
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeSelect, "ui/tree.go"}) {
		t.Fatalf("→ into: %+v", ev)
	}
	h.key(KeyLeft, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeSelect, "ui"}) {
		t.Fatalf("← to the parent: %+v", ev)
	}
	h.key(KeyLeft, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeClose, "ui"}) || row("ui/tree.go") != nil {
		t.Fatalf("← closes: %+v", ev)
	}
	h.key(KeyRight, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeOpen, "ui"}) {
		t.Fatalf("→ opens: %+v", ev)
	}
	// A lazy item: opens to a loading row (not an item).
	tr.Selected = "util"
	h.show(view())
	h.key(KeyRight, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeOpen, "util"}) || len(listItems(h.node("files"))) != 8 {
		t.Fatalf("lazy: %+v, %d items", ev, len(listItems(h.node("files"))))
	}
	// Typeahead: "r" to README.md; "g" to go.sum; "d" wraps round to docs.
	for _, c := range []struct{ key, want string }{{"r", "readme"}, {"g", "sum"}, {"d", "docs"}} {
		h.node("files").typed = ""
		h.key(Key(c.key[0]), c.key, 0)
		if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeSelect, c.want}) {
			t.Fatalf("typed %q: %+v", c.key, ev)
		}
	}
	h.key(KeyEnter, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{TreeActivate, "docs"}) {
		t.Fatalf("enter: %+v", ev)
	}
}

// An item's context menu: a right click on its row opens Tree.Menu's for
// it (TreeMenu), and its items send their Clicks.
func TestTreeMenu(t *testing.T) {
	th := &DarkTheme
	tr := testTree()
	var asked []string
	tr.Menu = func(item string) *El {
		asked = append(asked, item)
		return Menu(th, MenuItem(th, "rename", "Rename "+item, ""))
	}
	view := func() *El { return Col(TreeView(th, tr).H(Px(400))).W(Px(300)) }
	h := newHarness(t, view())
	rightClick(h, h.w.byID("files\x00main.go"))
	var got []TreeEvent
	for _, ev := range h.events() {
		if e, ok := tr.Event(ev); ok {
			got = append(got, e)
		}
	}
	if len(got) != 1 || got[0] != (TreeEvent{TreeMenu, "main.go"}) {
		t.Fatalf("events %+v", got)
	}
	h.show(view())
	if len(asked) == 0 || asked[len(asked)-1] != "main.go" || !h.has("rename") {
		t.Fatalf("menu built for %v", asked)
	}
	h.click(h.node("rename"))
	if c := only[Click](h.events()); len(c) != 1 || c[0].ID != "rename" {
		t.Fatalf("clicks %+v", c)
	}
}
