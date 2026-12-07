package zeropoint

import (
	"fmt"
	"slices"
	"sort"
	"testing"
)

func tableHarness(t *testing.T, n int, multi bool) (*harness, *Table, func()) {
	th := &DarkTheme
	type proc struct {
		name string
		cpu  int
	}
	procs := make([]proc, n)
	for i := range procs {
		procs[i] = proc{fmt.Sprintf("p%05d", i), (i * 37) % 101}
	}
	tb := &Table{ID: "procs", Multi: multi, Columns: []Column{
		{Key: "name", Title: "Name", Width: 160, Fill: true, Sortable: true},
		{Key: "cpu", Title: "CPU", Width: 60, Numeric: true, Sortable: true},
	}}
	order := func() {
		sort.SliceStable(procs, func(a, b int) bool {
			less := procs[a].name < procs[b].name
			if tb.Sort == "cpu" {
				less = procs[a].cpu < procs[b].cpu
			}
			if tb.Desc {
				return !less && procs[a] != procs[b]
			}
			return less
		})
		tb.Keys = tb.Keys[:0]
		for _, p := range procs {
			tb.Keys = append(tb.Keys, p.name)
		}
	}
	order()
	tb.Cell = func(r, c int) *El {
		if c == 0 {
			return Text(procs[r].name)
		}
		return Text(fmt.Sprint(procs[r].cpu))
	}
	view := func() *El { return Col(DataTable(th, tb).Grow(1)).W(Px(400)).H(Px(330)) }
	h := newHarness(t, view())
	feed := func() {
		for _, ev := range h.events() {
			if e, ok := tb.Event(ev); ok {
				tb.Apply(e)
				if e.Kind == TableSort {
					order()
				}
			}
		}
		h.show(view())
	}
	return h, tb, feed
}

func rowsBuilt(h *harness) (n int) {
	h.w.tree.walk(func(x *node) bool {
		if x.el.role == roleTableRow {
			n++
			return false
		}
		return true
	})
	return
}

// A hundred thousand rows: only those in view (and a few either side)
// are built, and scrolling builds the next.
func TestDataTableVirtual(t *testing.T) {
	h, tb, _ := tableHarness(t, 100000, false)
	if n := rowsBuilt(h); n == 0 || n > 60 {
		t.Fatalf("%d rows built", n)
	}
	body := tableBody(h.node("procs"))
	if body.contentH < 100000*28-1 {
		t.Fatalf("content %v tall", body.contentH)
	}
	body.scrollBy(0, 50000*28, 1, false, h.now)
	h.frame()
	if !h.has("procs\x00row\x00"+tb.Keys[50005]) || h.has("procs\x00row\x00"+tb.Keys[0]) {
		t.Fatal("scrolled: the rows in view not built")
	}
	if n := rowsBuilt(h); n > 60 {
		t.Fatalf("%d rows built after scrolling", n)
	}
}

func TestDataTableSelect(t *testing.T) {
	h, tb, feed := tableHarness(t, 50, true)
	row := func(i int) *node { return h.node("procs\x00row\x00" + tb.Keys[i]) }
	h.click(row(2))
	feed()
	if tb.Cursor != tb.Keys[2] || !slices.Equal(inOrder(tb.Keys, tb.Selected), []string{tb.Keys[2]}) {
		t.Fatalf("click: %v %v", tb.Cursor, tb.Selected)
	}
	if h.w.focus != h.node("procs") {
		t.Fatal("not focused")
	}
	// Shift+click: a run; Ctrl+click: one more.
	h.w.mods = ModShift
	h.click(row(5))
	feed()
	h.w.mods = ModCtrl
	h.click(row(8))
	feed()
	h.w.mods = 0
	if got := inOrder(tb.Keys, tb.Selected); !slices.Equal(got, []string{tb.Keys[2], tb.Keys[3], tb.Keys[4], tb.Keys[5], tb.Keys[8]}) {
		t.Fatalf("shift, ctrl: %v", got)
	}
	// Keys: ↓ picks the next alone; Shift+↓ extends; Ctrl+↓ moves only,
	// Ctrl+Space adds; Ctrl+A all; End; Enter activates.
	h.key(KeyDown, "", 0)
	feed()
	if tb.Cursor != tb.Keys[9] || len(tb.Selected) != 1 {
		t.Fatalf("down: %v %v", tb.Cursor, tb.Selected)
	}
	h.key(KeyDown, "", ModShift)
	feed()
	if len(tb.Selected) != 2 || tb.Anchor != tb.Keys[9] {
		t.Fatalf("shift+down: %v", tb.Selected)
	}
	h.key(KeyDown, "", ModCtrl)
	h.key(KeyDown, "", ModCtrl)
	feed()
	if tb.Cursor != tb.Keys[12] || len(tb.Selected) != 2 {
		t.Fatalf("ctrl+down: %v %v", tb.Cursor, tb.Selected)
	}
	h.key(Key(' '), " ", ModCtrl)
	feed()
	if len(tb.Selected) != 3 || !tb.Selected[tb.Keys[12]] {
		t.Fatalf("ctrl+space: %v", tb.Selected)
	}
	h.key(Key('a'), "", ModCtrl)
	feed()
	if len(tb.Selected) != 50 {
		t.Fatalf("ctrl+a: %d", len(tb.Selected))
	}
	h.key(KeyEnd, "", 0)
	feed()
	if tb.Cursor != tb.Keys[49] || !h.has("procs\x00row\x00"+tb.Keys[49]) {
		t.Fatal("end: not scrolled to")
	}
	if b := tableBody(h.node("procs")); b.sy.to <= 0 {
		t.Fatal("end didn't scroll")
	}
	h.key(KeyEnter, "", 0)
	if e := only[TableEvent](h.events()); len(e) != 1 || e[0].Kind != TableActivate || e[0].Cursor != tb.Keys[49] {
		t.Fatalf("enter: %+v", e)
	}
}

func TestDataTableSortResize(t *testing.T) {
	h, tb, feed := tableHarness(t, 30, false)
	h.click(h.node("procs\x00col\x00cpu"))
	feed()
	if tb.Sort != "cpu" || tb.Desc {
		t.Fatalf("sort: %q %v", tb.Sort, tb.Desc)
	}
	h.click(h.node("procs\x00col\x00cpu"))
	feed()
	if !tb.Desc {
		t.Fatal("not reversed")
	}
	// Sorted downwards: the first row's CPU is the most.
	first := tb.Cell(0, 1).text
	for i := range tb.Keys {
		if tb.Cell(i, 1).text > first && len(tb.Cell(i, 1).text) >= len(first) {
			t.Fatalf("row %d (%s) above %s", i, tb.Cell(i, 1).text, first)
		}
	}
	// The CPU column's edge, dragged 40 wider.
	g := h.node("procs\x00resize\x00cpu")
	h.over(g)
	h.press()
	h.at((g.abs.X+g.abs.W/2)/h.w.scale+40, (g.abs.Y+g.abs.H/2)/h.w.scale)
	h.release()
	evs := h.events()
	for _, ev := range evs {
		if e, ok := tb.Event(ev); ok {
			tb.Apply(e)
		}
	}
	feed()
	if w := tb.Widths["cpu"]; w < 95 || w > 105 {
		t.Fatalf("width %v", w)
	}
	hdr, cell := h.node("procs\x00col\x00cpu"), h.node("procs\x00row\x00" + tb.Keys[0]).kids[1]
	if d := hdr.abs.W - cell.abs.W; d > 0.5 || d < -0.5 {
		t.Fatalf("header %v, cells %v wide", hdr.abs.W, cell.abs.W)
	}
}

// TestDataTableMenu: a row's menu is for the rows picked, if it's one of
// them; a right click on another picks it alone, and the menu's for it.
func TestDataTableMenu(t *testing.T) {
	h, tb, feed := tableHarness(t, 20, true)
	var got []string
	tb.Menu = func(keys []string) *El {
		got = keys
		return Menu(&DarkTheme, MenuItem(&DarkTheme, "m.play", "Play", ""))
	}
	feed()
	row := func(i int) *node { return h.node("procs\x00row\x00" + tb.Keys[i]) }
	h.click(row(2))
	feed()
	h.w.mods = ModCtrl
	h.click(row(4))
	feed()
	h.w.mods = 0
	rightClick(h, row(4))
	feed()
	if !slices.Equal(got, []string{tb.Keys[2], tb.Keys[4]}) || !h.has("m.play") {
		t.Fatalf("on a picked row: %v", got)
	}
	h.key(KeyEscape, "", 0)
	feed()
	rightClick(h, row(7))
	feed()
	if !slices.Equal(inOrder(tb.Keys, tb.Selected), []string{tb.Keys[7]}) || tb.Cursor != tb.Keys[7] {
		t.Fatalf("picked %v", tb.Selected)
	}
	if !slices.Equal(got, []string{tb.Keys[7]}) {
		t.Fatalf("on another: %v", got)
	}
}
