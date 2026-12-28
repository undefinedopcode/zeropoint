package zeropoint

import (
	"fmt"
	"testing"
	"time"
)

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
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeOpen, Item: "ui"}) || row("ui/tree.go") == nil {
		t.Fatalf("open: %+v", ev)
	}
	h.click(row("main.go"))
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeSelect, Item: "main.go"}) {
		t.Fatalf("select: %+v", ev)
	}
	// The keys: down to ui, → into it, ← back to ui, ← closes it.
	h.key(KeyDown, "", 0)
	feed()
	h.key(KeyRight, "", 0) // ui's open: to its first child
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeSelect, Item: "ui/tree.go"}) {
		t.Fatalf("→ into: %+v", ev)
	}
	h.key(KeyLeft, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeSelect, Item: "ui"}) {
		t.Fatalf("← to the parent: %+v", ev)
	}
	h.key(KeyLeft, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeClose, Item: "ui"}) || row("ui/tree.go") != nil {
		t.Fatalf("← closes: %+v", ev)
	}
	h.key(KeyRight, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeOpen, Item: "ui"}) {
		t.Fatalf("→ opens: %+v", ev)
	}
	// A lazy item: opens to a loading row (not an item).
	tr.Selected = "util"
	h.show(view())
	h.key(KeyRight, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeOpen, Item: "util"}) || len(listItems(h.node("files"))) != 8 {
		t.Fatalf("lazy: %+v, %d items", ev, len(listItems(h.node("files"))))
	}
	// Typeahead: "r" to README.md; "g" to go.sum; "d" wraps round to docs.
	for _, c := range []struct{ key, want string }{{"r", "readme"}, {"g", "sum"}, {"d", "docs"}} {
		h.node("files").typed = ""
		h.key(Key(c.key[0]), c.key, 0)
		if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeSelect, Item: c.want}) {
			t.Fatalf("typed %q: %+v", c.key, ev)
		}
	}
	h.key(KeyEnter, "", 0)
	if ev := feed(); len(ev) != 1 || ev[0] != (TreeEvent{Kind: TreeActivate, Item: "docs"}) {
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
	if len(got) != 1 || got[0] != (TreeEvent{Kind: TreeMenu, Item: "main.go"}) {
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

// Show scrolls to an item, once it's there, and leaves the user's
// scrolling alone after.
func TestTreeShow(t *testing.T) {
	th := &DarkTheme
	tr := Tree{ID: "t"}
	view := func() *El { return Col(TreeView(th, tr).H(Px(200))).W(Px(300)) }
	h := newHarness(t, view())
	for i := range 100 {
		tr.Items = append(tr.Items, TreeItem{ID: fmt.Sprint("i", i), Label: fmt.Sprint("item ", i)})
	}
	at := func() float32 {
		h.show(view())
		time.Sleep(400 * time.Millisecond) // (it glides)
		h.frame()
		return scrollIn(h.node("t")).sy.cur
	}
	if y := at(); y != 0 {
		t.Fatalf("at %v to begin with", y)
	}
	tr.Show = "i200"
	if y := at(); y != 0 {
		t.Fatalf("at %v for one that isn't there", y)
	}
	tr.Items = append(tr.Items, TreeItem{ID: "i200", Label: "late"})
	y := at()
	if y < 1000 {
		t.Fatalf("at %v, not shown", y)
	}
	scrollIn(h.node("t")).scrollBy(0, -500, h.w.scale, false, time.Now())
	if z := at(); z >= y {
		t.Errorf("scrolled back to %v", z)
	}
}

// With Move, an item dragged onto another, or below the rows, is a
// TreeMove there, if Move allows it; a place it mayn't go takes nothing.
func TestTreeMove(t *testing.T) {
	th := &DarkTheme
	tr := testTree()
	folders := map[string]bool{"": true, "src": true, "ui": true, "docs": true}
	tr.Move = func(item, onto string) bool { return folders[onto] }
	view := func() *El { return Col(TreeView(th, tr).H(Px(400))).W(Px(300)) }
	h := newHarness(t, view())
	drag := func(item string, to func()) []TreeEvent {
		h.events()
		h.over(h.node("files\x00" + item))
		h.press()
		to()
		h.frame()
		h.release()
		h.frame()
		var out []TreeEvent
		for _, ev := range h.events() {
			if e, ok := tr.Event(ev); ok && e.Kind != TreeSelect {
				out = append(out, e)
			}
		}
		return out
	}
	onto := func(id string) func() {
		return func() {
			n := h.node("files\x00" + id)
			h.at((n.abs.X+10)/h.w.scale, (n.abs.Y+4)/h.w.scale) // a step on the way
			h.over(n)
			if !h.w.drag.started || h.w.drag.treeOnto != id {
				t.Fatalf("over %s: %+v", id, h.w.drag)
			}
		}
	}
	if got := drag("main.go", onto("docs")); len(got) != 1 || got[0] != (TreeEvent{Kind: TreeMove, Item: "main.go", Onto: "docs"}) {
		t.Fatalf("onto docs: %+v", got)
	}
	if got := drag("main.go", onto("readme")); len(got) != 0 {
		t.Fatalf("onto a file: %+v", got)
	}
	below := func() {
		tn := h.node("files")
		h.at((tn.abs.X+20)/h.w.scale, (tn.abs.Y+tn.abs.H-10)/h.w.scale)
	}
	if got := drag("ui", below); len(got) != 1 || got[0] != (TreeEvent{Kind: TreeMove, Item: "ui"}) {
		t.Fatalf("below: %+v", got)
	}
	// A click is still a click.
	h.events()
	h.click(h.node("files\x00readme"))
	var sel []TreeEvent
	for _, ev := range h.events() {
		if e, ok := tr.Event(ev); ok {
			sel = append(sel, e)
		}
	}
	if len(sel) != 1 || sel[0] != (TreeEvent{Kind: TreeSelect, Item: "readme"}) {
		t.Fatalf("click: %+v", sel)
	}
}
