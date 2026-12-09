package zeropoint

import (
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// IconGrid is a grid of items, each an icon (or a picture) over its
// label: Finder's icon view, Photos' grid. Its picking is a Table's: it
// sends TableEvents (TableSelect, TableActivate), which Apply takes.
type IconGrid struct {
	ID       string
	Keys     []string // the items, in the order shown
	Item     func(i int) (icon *El, label string)
	Selected map[string]bool // items picked
	Cursor   string          // the item the keyboard's on
	Anchor   string          // where a Shift-selection runs from
	Multi    bool            // Ctrl and Shift pick several, and a drag over empty space picks those it covers
	// CellW and CellH are an item's room (96×96 if 0): as many as fit go
	// in a row, sharing out what's left.
	CellW, CellH float32
	// Menu is an item's context menu, as a Table's rows' (see Table.Menu).
	Menu func(keys []string) *El
}

// IconView is the grid g, scrolling. Click an item to pick it, twice to
// activate it; with Multi, Ctrl+click adds or takes one away,
// Shift+click picks a run, and dragging over empty space picks the
// items the band covers (with Shift, adding them; with Ctrl, flipping
// them). The keyboard (the grid's one tab stop): the arrows move, ↑↓ a
// row; Page Up and Down, Home and End; Shift picks the run, Ctrl moves
// without picking (Space then adds the item); Ctrl+A picks every item;
// Enter activates. Every change is a TableEvent: Apply it.
func IconView(t *Theme, g *IconGrid) *El {
	snap := *g // (as DataTable: built later, from the grid as it is now)
	snap.Selected = cloneMap(g.Selected)
	g = &snap
	cw, ch := g.CellW, g.CellH
	if cw <= 0 {
		cw = 96
	}
	if ch <= 0 {
		ch = 96
	}
	mac := t.spec().mac
	spec := &tableSpec{id: g.ID, keys: g.Keys, selected: g.Selected, cursor: g.Cursor, anchor: g.Anchor,
		multi: g.Multi, rowH: ch, cellW: cw, grid: true}
	spec.cell = func(i int) *El {
		k := g.Keys[i]
		var icon *El
		label := k
		if g.Item != nil {
			icon, label = g.Item(i)
		}
		if icon == nil {
			icon = Icon(IconFile, 48).Fg(t.TextDim)
		}
		sel := g.Selected[k]
		well := Row(icon).Padding(4).Radius(8).Justify(Center).Align(Center).Shrink(0)
		fs := t.FontSize - 1 // (two lines at most)
		name := Text(label).Size(fs).TextCenter().Wrap().MaxH(Px(fs*1.35*2+2)).Clip().Padding(1, 5).Radius(5)
		if sel { // Finder's: a grey well round the icon, the name on the selection
			well.Bg(t.Text.WithAlpha(0.1))
			fill := t.Accent
			if mac {
				fill = macSelection(t)
			}
			name.Bg(fill).Fg(white).WindowInactive(func(s *Style) {
				s.Background, s.Foreground = t.Text.WithAlpha(0.12), t.Text
			})
		}
		if k == g.Cursor && !mac {
			well.Border(1, t.Accent.WithAlpha(0.55))
		}
		c := Col(well, name).Key(k).ID(g.ID+"\x00row\x00"+k).Gap(3).Align(Center).Padding(6, 4).
			MinW(Px(0)).Shrink(1).widget("icon-item")
		if g.Menu != nil {
			c.ContextMenu(func() *El { return g.Menu((&Table{Keys: g.Keys, Selected: g.Selected}).menuKeys(k)) })
		}
		c.role, c.optOf, c.optValue, c.table = roleTableRow, g.ID, k, spec
		return c
	}
	body := Scroll().Grow(1)
	body.table = spec
	e := Col(body).ID(g.ID).Focusable().MinH(Px(0)).Clip()
	e.role, e.table = roleTable, spec
	return e.widget("icon-view")
}

// Event reads ev as the grid's, if it is: its TableEvents.
func (g *IconGrid) Event(ev Event) (TableEvent, bool) {
	tb := Table{ID: g.ID, Selected: g.Selected}
	return tb.Event(ev)
}

// Apply updates g as e says.
func (g *IconGrid) Apply(e TableEvent) {
	if e.Kind == TableSelect {
		tb := Table{}
		tb.Apply(e)
		g.Cursor, g.Anchor, g.Selected = tb.Cursor, tb.Anchor, tb.Selected
	}
}

// gridCols is how many items a row of a grid w wide holds.
func (sp *tableSpec) gridCols(w float32) int {
	if w <= 0 {
		w = 600
	}
	return max(1, int(w/sp.cellW))
}

// lines is how many rows a table's body has: its rows, or a grid's rows
// of cols items.
func (sp *tableSpec) lines(cols int) int {
	if !sp.grid {
		return len(sp.keys)
	}
	return (len(sp.keys) + cols - 1) / cols
}

// gridRow builds row r of a grid of cols columns.
func (sp *tableSpec) gridRow(r, cols int) *El {
	row := Row().Key("\x00r" + itoa(r)).H(Px(sp.rowH)).Shrink(0).Align(Stretch)
	for i := r * cols; i < min(len(sp.keys), (r+1)*cols); i++ {
		row.Kids(sp.cell(i).W(Pct(100 / float32(cols))))
	}
	return row
}

func itoa(i int) string { return string(appendInt(nil, i)) }

func appendInt(b []byte, i int) []byte {
	if i >= 10 {
		b = appendInt(b, i/10)
	}
	return append(b, byte('0'+i%10))
}

// bandSelect picks the items a rubber band covers, from (x0, y0) to
// (x1, y1) in the grid body's content (logical pixels), its view w wide;
// with Shift adding them to base, with Ctrl flipping them in it.
func (w *Window) bandSelect(sp *tableSpec, x0, y0, x1, y1, width float32, base map[string]bool, mods Mods) {
	cols := sp.gridCols(width)
	cw := width / float32(cols)
	lx, hx := min(x0, x1), max(x0, x1)
	ly, hy := min(y0, y1), max(y0, y1)
	sel := map[string]bool{}
	if mods&(ModShift|ModCtrl) != 0 {
		maps(sel, base)
	}
	cursor := ""
	c0, c1 := int(math.Floor(float64(lx/cw))), int(math.Floor(float64(hx/cw)))
	r0, r1 := int(math.Floor(float64(ly/sp.rowH))), int(math.Floor(float64(hy/sp.rowH)))
	// An item's where its icon and name are: its cell's middle, not the
	// room round it (as Finder's band catches them).
	inX, inY := cw*0.22, float32(6)
	for r := max(r0, 0); r <= r1; r++ {
		for c := max(c0, 0); c <= min(c1, cols-1); c++ {
			i := r*cols + c
			x, y := float32(c)*cw, float32(r)*sp.rowH
			if i >= len(sp.keys) || hx < x+inX || lx > x+cw-inX || hy < y+inY || ly > y+sp.rowH-inY {
				continue
			}
			k := sp.keys[i]
			if mods&ModCtrl != 0 && base[k] {
				delete(sel, k)
			} else {
				sel[k] = true
			}
			cursor = k
		}
	}
	if cursor == "" {
		cursor = sp.cursor
	}
	got := inOrder(sp.keys, sel)
	if slices.Equal(got, inOrder(sp.keys, sp.selected)) && cursor == sp.cursor {
		return
	}
	w.emit(TableEvent{ID: sp.id, Kind: TableSelect, Cursor: cursor, Anchor: cursor, Selected: got})
	sp.cursor, sp.anchor, sp.selected = cursor, cursor, sel
}

// bandPress handles a press on an IconView's empty space: it unpicks
// everything (unless Shift or Ctrl's held), and with Multi starts a
// rubber band. It reports whether t was such a press.
func (w *Window) bandPress(t *node) bool {
	sp := t.el.table
	if sp == nil || !sp.grid || (t.el.role != roleTable && t.el.role != roleScroll) {
		return false
	}
	grid, body := t, t
	if t.el.role == roleTable {
		body = tableBody(t)
	} else {
		grid = w.byID(sp.id)
	}
	if body == nil {
		return false
	}
	if grid != nil {
		w.setFocus(grid)
	}
	mods := w.mods
	if mods&(ModShift|ModCtrl) == 0 && len(sp.selected) > 0 {
		w.emit(TableEvent{ID: sp.id, Kind: TableSelect, Cursor: sp.cursor, Anchor: sp.anchor, Selected: []string{}})
		sp.selected = map[string]bool{}
	}
	if !sp.multi {
		return true
	}
	sc := w.scale
	x, y := w.ptrX-body.abs.X/sc+body.sx.cur/sc, w.ptrY-body.abs.Y/sc+body.sy.cur/sc
	w.drag = dragState{kind: dragBand, node: body, startX: w.ptrX, startY: w.ptrY, bandX: x, bandY: y,
		bandBase: cloneMap(sp.selected)}
	return true
}

// bandMove stretches a rubber band to the pointer, picking what it covers.
func (w *Window) bandMove(d *dragState) {
	if !d.started {
		if math.Hypot(float64(w.ptrX-d.startX), float64(w.ptrY-d.startY)) < dragThreshold {
			return
		}
		d.started = true
	}
	b := d.node
	sc := w.scale
	x, y := w.ptrX-b.abs.X/sc+b.sx.cur/sc, w.ptrY-b.abs.Y/sc+b.sy.cur/sc
	b.band, b.bandOn = [4]float32{d.bandX, d.bandY, x, y}, true
	w.bandSelect(b.el.table, d.bandX, d.bandY, x, y, b.viewW/sc, d.bandBase, w.mods)
	w.dirty = true
}

// paintBand draws a body's rubber band, r its rectangle.
func (n *node) paintBand(l *render.List, c *frameCtx, r render.Rect, op float32) {
	if !n.bandOn {
		return
	}
	sc := c.scale
	b := n.band
	x0, x1 := min(b[0], b[2]), max(b[0], b[2])
	y0, y1 := min(b[1], b[3]), max(b[1], b[3])
	rect := render.Rect{X: r.X + x0*sc - n.sx.cur, Y: r.Y + y0*sc - n.sy.cur, W: (x1 - x0) * sc, H: (y1 - y0) * sc}
	t := c.theme
	fill, edge := t.Text.WithAlpha(0.1), t.Text.WithAlpha(0.35)
	if !t.spec().mac {
		fill, edge = t.Accent.WithAlpha(0.15), t.Accent.WithAlpha(0.6)
	}
	l.AddQuad(render.Quad{Rect: rect, Fill: fill.r(), Border: edge.r(), BorderWidth: sc, Opacity: op})
}
