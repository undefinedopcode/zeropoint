package zeropoint

import (
	"slices"
	"strings"
	"time"
)

// A data table: columns with a header that stays put, sorting by a
// header's click, columns sized by dragging their edges, and rows picked
// singly or (with Ctrl and Shift) several, from the pointer or the
// keyboard. Only the rows in view (and a few either side) are built, so
// a table of a hundred thousand rows costs no more than one of fifty.
// The app owns the rows, their order (the sort) and what's selected; the
// toolkit tells it what changed.

// Column is one of a Table's.
type Column struct {
	Key      string
	Title    string
	Width    float32 // logical pixels; Table.Widths overrides it once dragged
	Fill     bool    // takes the room left over (Width its least)
	Numeric  bool    // right-aligned
	Sortable bool
}

// Table is a data table's state, kept by the app: give it to DataTable
// each frame, and its events to Event, then Apply.
type Table struct {
	ID       string
	Columns  []Column
	Keys     []string               // the rows, in the order shown (sorted)
	Cell     func(row, col int) *El // row's cell in column col
	Selected map[string]bool        // rows picked
	Cursor   string                 // the row the keyboard's on
	Anchor   string                 // where a Shift-selection runs from
	Sort     string                 // the column sorted by ("": none)
	Desc     bool                   // and downwards
	Widths   map[string]float32     // columns resized
	Multi    bool                   // Ctrl and Shift pick several
	RowH     float32                // a row's height (28 if 0)
	// Menu is a row's context menu (right click, or the Menu key on the
	// cursor's row), for the rows it's for: the ones picked, if the row
	// is one of them, or the row alone (which a right click picks:
	// Event says so). Nil: none.
	Menu func(keys []string) *El
	// DragOut is what rows dragged out to other apps offer (El.DragOut):
	// the ones picked, if the row's one of them, or the row alone. Nil,
	// or nothing offered: rows aren't dragged out.
	DragOut func(keys []string) DragData
	resize  struct {
		col  string
		from float32
	}
}

// TableEventKind is what a TableEvent says happened.
type TableEventKind uint8

const (
	TableSelect   TableEventKind = iota // Selected, Cursor and Anchor changed
	TableActivate                       // Enter or a double click on Cursor
	TableSort                           // sort by Column, Desc
	TableResize                         // Column is Width wide
)

// TableEvent is a data table's.
type TableEvent struct {
	ID       string
	Kind     TableEventKind
	Cursor   string
	Anchor   string
	Selected []string // TableSelect: every row picked, in row order
	Column   string
	Desc     bool
	Width    float32
}

func (TableEvent) isEvent() {}

// tableSpec is what the toolkit needs of a Table: copied from it, as
// DataTable saw it.
type tableSpec struct {
	id       string
	keys     []string
	selected map[string]bool
	cursor   string
	anchor   string
	sort     string
	desc     bool
	multi    bool
	rowH     float32
	row      func(i int) *El // builds row i
	// An IconView's: its items in rows (rowH tall), as many as fit, each
	// at least cellW wide.
	grid  bool
	cellW float32
	cell  func(i int) *El // builds item i
}

const tableOverscan = 12 // rows built either side of the view

// DataTable is the table tb: a header (click a sortable column's to sort
// by it, again to reverse; drag the edge between two to size the first),
// then its rows, scrolling under the header. Click a row to pick it;
// with Multi, Ctrl+click adds or takes one away and Shift+click picks a
// run. The keyboard (the table is one tab stop): ↑↓, Page Up and Down,
// Home and End move (with Shift, picking the run; with Ctrl, not
// picking, Space then adding the row), Ctrl+A picks every row, and Enter
// activates. Every change is a TableEvent; Apply it.
func DataTable(t *Theme, tb *Table) *El {
	// (the rows are built later, as the window paints, on its goroutine,
	// maybe after the app's changed tb for its next frame: they're built
	// from the table as it is now)
	snap := *tb
	snap.Selected, snap.Widths = cloneMap(tb.Selected), cloneMap(tb.Widths)
	tb = &snap
	mac := t.spec().mac
	rh := tb.RowH
	if rh <= 0 {
		rh = 28
		if mac {
			rh = 24
		}
	}
	width := func(c Column) float32 {
		if w, ok := tb.Widths[c.Key]; ok {
			return w
		}
		if c.Width > 0 {
			return c.Width
		}
		return 120
	}
	cell := func(c Column, e *El) *El {
		r := Row(e).Align(Center).Padding(0, 8).Shrink(0).Clip().MinW(Px(0))
		if c.Fill {
			r.Grow(1).MinW(Px(width(c))).Basis(Px(width(c)))
		} else {
			r.W(Px(width(c)))
		}
		if c.Numeric {
			r.Justify(End)
		}
		return r
	}
	head := Row().Shrink(0).H(Px(30)).Align(Stretch).Bg(t.Raise(t.Surface, 0.03)).
		Padding(0, 1).widget("table-header") // as wide as the rows inside their borders
	if mac { // macOS: the content's color, a hairline under it
		head.H(Px(28)).Bg(Transparent)
	}
	for _, c := range tb.Columns {
		title := Text(c.Title).Bold().Size(t.FontSize - 1).Fg(t.TextDim).Ellipsis().MinW(Px(0))
		if mac {
			title = Text(c.Title).Size(t.FontSize - 1).Fg(t.TextDim).Ellipsis().MinW(Px(0))
		}
		label := Row(title).Gap(4).Align(Center).MinW(Px(0))
		if c.Key == tb.Sort {
			ic := IconChevronUp
			if tb.Desc {
				ic = IconChevronDown
			}
			label.Kids(Icon(ic, 12).Fg(t.Accent).Shrink(0))
		}
		h := cell(c, label).Padding(0, 0, 0, 8)
		if c.Sortable {
			h.ID(tb.ID + "\x00col\x00" + c.Key).Cursor(CursorPointer).Transition(t.Transition).
				Hover(func(s *Style) { s.Background = t.Hover })
			h.role, h.optOf, h.optValue = roleTableHeader, tb.ID, c.Key
		}
		line := t.Border
		if mac {
			line = macSeparator(t)
		}
		grip := Row(Row().W(Px(1)).H(Px(14)).Bg(line)).ID(tb.ID + "\x00resize\x00" + c.Key).W(Px(7)).Shrink(0).Self(Stretch).
			Justify(Center).Align(Center).Cursor(CursorResizeCol).Draggable().
			Hover(func(s *Style) { s.Background = t.Accent.WithAlpha(0.3) })
		if c.Numeric { // the title over the numbers' ends
			h.kids = append([]*El{Spacer()}, h.kids...)
			h.Kids(grip)
		} else {
			h.Kids(Spacer(), grip)
		}
		head.Kids(h)
	}
	spec := &tableSpec{id: tb.ID, keys: tb.Keys, selected: tb.Selected, cursor: tb.Cursor, anchor: tb.Anchor,
		sort: tb.Sort, desc: tb.Desc, multi: tb.Multi, rowH: rh}
	spec.row = func(i int) *El {
		k := tb.Keys[i]
		r := Row().Key(k).ID(tb.ID+"\x00row\x00"+k).H(Px(rh)).Shrink(0).Align(Stretch).Border(1, Transparent).Transition(t.Transition / 2).
			Hover(func(s *Style) {
				if s.Background.A < 0.1 {
					s.Background = t.Hover
				}
			}).widget("table-row")
		if tb.DragOut != nil {
			r.DragOut(func() DragData { return tb.DragOut(tb.menuKeys(k)) })
		}
		switch {
		case mac:
			macTableRow(t, r, i, tb.Selected[k])
		default:
			if i%2 == 1 {
				if t.spec().halo {
					r.Bg(t.Text.WithAlpha(0.03))
				} else {
					r.Bg(t.Raise(t.Surface, 0.02).WithAlpha(0.5))
				}
			}
			if tb.Selected[k] {
				if t.spec().halo { // (flat: rows chosen together are one)
					r.Bg(haloTint(t))
				} else {
					r.Bg(t.Accent.WithAlpha(0.22))
				}
			}
			if k == tb.Cursor {
				r.Border(1, t.Accent.WithAlpha(0.55))
			}
		}
		if tb.Menu != nil {
			r.ContextMenu(func() *El { return tb.Menu(tb.menuKeys(k)) })
		}
		for j, c := range tb.Columns {
			var e *El
			if tb.Cell != nil {
				e = tb.Cell(i, j)
			}
			if e == nil {
				e = Text("")
			}
			r.Kids(cell(c, e))
		}
		r.role, r.optOf, r.optValue, r.table = roleTableRow, tb.ID, k, spec
		return r
	}
	body := Scroll().Grow(1)
	body.table = spec
	under := t.Border
	if mac {
		under = macSeparator(t)
	}
	e := Col(head, Row().H(Px(1)).Shrink(0).Bg(under), body).ID(tb.ID).Focusable().MinH(Px(0)).Clip().
		Radius(t.ControlRadius).Border(1, t.Border).Transition(t.Transition).
		Focused(func(s *Style) { s.BorderColor = t.Accent.WithAlpha(0.6) })
	if t.spec().halo {
		haloCard(t, e)
	}
	if mac { // macOS: no box of its own; the selection shows the focus
		e.Border(0.5, macSeparator(t))
		e.focus, e.baseFocus = nil, 0
	}
	e.role, e.table = roleTable, spec
	return e.widget("data-table")
}

// syncTable builds the rows a table's body shows: those in view as it
// was last painted, and some either side; spacers stand in for the rest.
func (n *node) syncTable(e *El) {
	sp := e.table
	inner := e.kids[0]
	cols := 1
	if sp.grid {
		cols = sp.gridCols(n.tblWide)
		n.tblCols = cols
	}
	total := sp.lines(cols)
	view := n.tblView
	if view <= 0 {
		view = 600 // not laid out yet
	}
	first := max(0, int(n.tblTop/sp.rowH)-tableOverscan)
	last := min(total, int((n.tblTop+view)/sp.rowH)+1+tableOverscan)
	if first > last {
		first = last
	}
	n.tblFrom, n.tblTo = first, last
	kids := []*El{Row().Key("\x00above").H(Px(float32(first) * sp.rowH)).Shrink(0)}
	for i := first; i < last; i++ {
		if sp.grid {
			kids = append(kids, sp.gridRow(i, cols))
		} else {
			kids = append(kids, sp.row(i))
		}
	}
	kids = append(kids, Row().Key("\x00below").H(Px(float32(total-last)*sp.rowH)).Shrink(0))
	inner.kids = kids
}

// checkTable notes where a table's body is scrolled to, and asks for its
// rows again when the view's got near the end of those built.
func (n *node) checkTable(c *frameCtx) {
	sp := n.el.table
	sc := c.scale
	top, view := n.sy.cur/sc, n.viewH/sc
	n.tblTop, n.tblView, n.tblWide = top, view, n.viewW/sc
	from, to := float32(n.tblFrom)*sp.rowH, float32(n.tblTo)*sp.rowH
	margin := float32(tableOverscan/3) * sp.rowH
	cols := 1
	if sp.grid {
		cols = sp.gridCols(n.tblWide)
	}
	need := (n.tblFrom > 0 && top < from+margin) || (n.tblTo < sp.lines(cols) && top+view > to-margin) ||
		(sp.grid && cols != n.tblCols) // (resized: the rows hold more or fewer)
	if need && c.win != nil {
		c.win.treeDirty, c.win.dirty = true, true
	}
}

// tableBody is a table's scrolling body.
func tableBody(tbl *node) *node {
	for _, k := range tbl.kids {
		if k.el.role == roleScroll && k.el.table != nil {
			return k
		}
	}
	return nil
}

// tableSelect works out a pick of row i, as with mods (from the keyboard:
// a move, where Ctrl moves without picking), and sends it.
func (w *Window) tableSelect(sp *tableSpec, i int, mods Mods, keyboard bool) {
	if i < 0 || i >= len(sp.keys) {
		return
	}
	k := sp.keys[i]
	sel := map[string]bool{}
	anchor := k
	switch {
	case sp.multi && mods&ModShift != 0:
		anchor = sp.anchor
		a := slices.Index(sp.keys, anchor)
		if a < 0 {
			a, anchor = i, k
		}
		if mods&ModCtrl != 0 {
			maps(sel, sp.selected)
		}
		for j := min(a, i); j <= max(a, i); j++ {
			sel[sp.keys[j]] = true
		}
	case sp.multi && mods&ModCtrl != 0 && keyboard: // move without picking
		maps(sel, sp.selected)
		anchor = sp.anchor
	case sp.multi && mods&ModCtrl != 0:
		maps(sel, sp.selected)
		if sel[k] {
			delete(sel, k)
		} else {
			sel[k] = true
		}
	default:
		sel[k] = true
	}
	w.emit(TableEvent{ID: sp.id, Kind: TableSelect, Cursor: k, Anchor: anchor, Selected: inOrder(sp.keys, sel)})
	sp.cursor, sp.anchor, sp.selected = k, anchor, sel // till the app's answer
}

// cloneMap is m copied (nil stays nil).
func cloneMap[V any](m map[string]V) map[string]V {
	if m == nil {
		return nil
	}
	c := make(map[string]V, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

func maps(dst, src map[string]bool) {
	for k, v := range src {
		if v {
			dst[k] = true
		}
	}
}

// inOrder is the keys in sel, in keys' order.
func inOrder(keys []string, sel map[string]bool) []string {
	out := []string{}
	for _, k := range keys {
		if sel[k] {
			out = append(out, k)
		}
	}
	return out
}

// tableClick handles clicks on a table's rows and headers.
func (w *Window) tableClick(n *node) {
	e := n.el
	switch e.role {
	case roleTableHeader:
		sp := w.tableOf(e.optOf)
		if sp == nil {
			return
		}
		w.emit(TableEvent{ID: sp.id, Kind: TableSort, Column: e.optValue, Desc: sp.sort == e.optValue && !sp.desc})
	case roleTableRow:
		sp := e.table
		if t := w.byID(sp.id); t != nil && w.focus != t {
			w.setFocus(t)
		}
		if w.countClick(e.id) >= 2 {
			w.emit(TableEvent{ID: sp.id, Kind: TableActivate, Cursor: e.optValue})
			return
		}
		w.tableSelect(sp, slices.Index(sp.keys, e.optValue), w.mods, false)
	}
}

// tableOf is the spec of the table with ID id.
func (w *Window) tableOf(id string) *tableSpec {
	if t := w.byID(id); t != nil {
		return t.el.table
	}
	return nil
}

// tableKey moves a focused table's cursor and selection.
func (w *Window) tableKey(tbl *node, k Key, mods Mods) bool {
	sp := tbl.el.table
	if sp == nil || len(sp.keys) == 0 || mods&(ModAlt|ModSuper) != 0 {
		return false
	}
	n := len(sp.keys)
	cur := slices.Index(sp.keys, sp.cursor)
	page := 10
	b := tableBody(tbl)
	if b != nil && b.tblView > 0 {
		page = max(1, int(b.tblView/sp.rowH)-1)
	}
	step := 1 // ↑↓: a row's items
	if sp.grid {
		if b != nil {
			step = max(1, b.tblCols)
		}
		page *= step
	}
	to := cur
	switch k {
	case KeyDown:
		to = cur + step
		if cur < 0 {
			to = 0
		}
	case KeyUp:
		to = cur - step
		if cur < 0 {
			to = 0
		}
	case KeyRight, KeyLeft:
		if !sp.grid {
			return false
		}
		to = cur + 1
		if k == KeyLeft {
			to = cur - 1
		}
		if cur < 0 {
			to = 0
		}
	case KeyPageDown:
		to = cur + page
	case KeyPageUp:
		to = cur - page
	case KeyHome:
		to = 0
	case KeyEnd:
		to = n - 1
	case KeyEnter, keyKPEnter:
		if sp.cursor != "" {
			w.emit(TableEvent{ID: sp.id, Kind: TableActivate, Cursor: sp.cursor})
		}
		return true
	case keySpace:
		if cur >= 0 {
			if sp.multi && mods&ModCtrl != 0 {
				w.tableSelect(sp, cur, ModCtrl, false) // toggle it
			} else {
				w.tableSelect(sp, cur, 0, false)
			}
		}
		return true
	default:
		if sp.multi && mods&ModCtrl != 0 && (k == Key('a') || k == Key('A')) {
			all := map[string]bool{}
			for _, key := range sp.keys {
				all[key] = true
			}
			w.emit(TableEvent{ID: sp.id, Kind: TableSelect, Cursor: sp.cursor, Anchor: sp.anchor, Selected: slices.Clone(sp.keys)})
			sp.selected = all
			return true
		}
		return false
	}
	to = max(0, min(to, n-1))
	w.tableSelect(sp, to, mods, true)
	w.tableReveal(tbl, to)
	return true
}

// tableReveal scrolls a table's body to show row i.
func (w *Window) tableReveal(tbl *node, i int) {
	b := tableBody(tbl)
	if b == nil {
		return
	}
	sc := w.scale
	sp := b.el.table
	rh := sp.rowH * sc
	if sp.grid {
		i /= max(1, b.tblCols)
	}
	y0, y1 := float32(i)*rh, float32(i+1)*rh
	var dy float32
	switch {
	case y0 < b.sy.to:
		dy = y0 - b.sy.to
	case y1 > b.sy.to+b.viewH:
		dy = y1 - (b.sy.to + b.viewH)
	}
	if dy != 0 && b.scrollBy(0, dy, sc, false, time.Now()) {
		w.treeDirty, w.dirty = true, true
	}
}

// Event reads ev as the table's, if it is: its TableEvents, and the drags
// of its columns' edges (as TableResize).
func (tb *Table) Event(ev Event) (TableEvent, bool) {
	switch e := ev.(type) {
	case TableEvent:
		return e, e.ID == tb.ID
	case ContextMenuOpened: // (on a row not picked: it alone is)
		k, ok := strings.CutPrefix(e.ID, tb.ID+"\x00row\x00")
		if !ok || tb.Selected[k] {
			return TableEvent{}, false
		}
		return TableEvent{ID: tb.ID, Kind: TableSelect, Cursor: k, Anchor: k, Selected: []string{k}}, true
	case Drag:
		col, ok := strings.CutPrefix(e.ID, tb.ID+"\x00resize\x00")
		if !ok {
			return TableEvent{}, false
		}
		if e.Phase == DragStart || tb.resize.col != col {
			tb.resize.col, tb.resize.from = col, 120
			for _, c := range tb.Columns {
				if c.Key == col {
					tb.resize.from = c.Width
				}
			}
			if w, ok := tb.Widths[col]; ok {
				tb.resize.from = w
			}
		}
		return TableEvent{ID: tb.ID, Kind: TableResize, Column: col, Width: max(40, tb.resize.from+e.DX)}, true
	}
	return TableEvent{}, false
}

// menuKeys are the rows row k's menu is for: the ones picked, in row
// order, if k is one of them; otherwise k.
func (tb *Table) menuKeys(k string) []string {
	if !tb.Selected[k] {
		return []string{k}
	}
	var ks []string
	for _, r := range tb.Keys {
		if tb.Selected[r] {
			ks = append(ks, r)
		}
	}
	return ks
}

// Apply updates tb as e says (all but the sort's effect on Keys, which is
// the app's).
func (tb *Table) Apply(e TableEvent) {
	switch e.Kind {
	case TableSelect:
		tb.Cursor, tb.Anchor = e.Cursor, e.Anchor
		tb.Selected = map[string]bool{}
		for _, k := range e.Selected {
			tb.Selected[k] = true
		}
	case TableSort:
		tb.Sort, tb.Desc = e.Column, e.Desc
	case TableResize:
		if tb.Widths == nil {
			tb.Widths = map[string]float32{}
		}
		tb.Widths[e.Column] = e.Width
	}
}
