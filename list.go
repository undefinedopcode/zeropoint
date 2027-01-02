package zeropoint

import (
	"fmt"
	"time"
)

// Activated reports a ListView row chosen with Enter or a double click:
// the row's Key.
type Activated struct {
	ID    string
	Value string
}

func (Activated) isEvent() {}

// ListView is a scrolling list with one selected row: the row whose Key
// is selected. Rows are the app's elements; those with a Key are items,
// and those without (headers, separators) are passed over. Clicking an
// item, or ↑↓, Page Up and Down, Home and End while the list is focused,
// sends Selected with its key, and the list scrolls to keep the selection
// in view; Enter and double clicks send Activated. The list is one tab
// stop. A row with its own ID sends Click with it for the other buttons
// (a right click, for a context menu); one without gets an ID made from
// the list's.
func ListView(t *Theme, id, selected string, rows ...*El) *El {
	for _, r := range rows {
		if r.key == "" {
			continue
		}
		if r.id == "" {
			r.id = id + "\x00" + r.key
		}
		r.role, r.optOf, r.optValue = roleListItem, id, r.key
		r.Radius(t.ControlRadius).Cursor(CursorPointer).Transition(t.Transition / 2).
			Hover(func(s *Style) {
				if s.Background.A == 0 {
					s.Background = t.Hover
				}
			})
		if r.key == selected {
			if t.spec().halo {
				haloSelect(t, r)
			} else {
				r.Bg(t.Accent.WithAlpha(0.22))
			}
		}
	}
	e := Col(Scroll(rows...).Grow(1)).ID(id).Focusable().MinH(Px(0)).
		Radius(t.ControlRadius).Border(1, Transparent).Transition(t.Transition).
		Focused(func(s *Style) { s.BorderColor = t.Accent.WithAlpha(0.6) })
	e.role, e.optValue = roleList, selected
	return e.widget("list")
}

// ListHeader is a collapsible group header for a ListView: a chevron, a
// label and a count (if count >= 0). Clicking it sends Toggled with the
// new state; it has no Key, so the list's keys pass over it.
func ListHeader(t *Theme, id, label string, count int, open bool) *El {
	rot := IconChevronDown
	if !open {
		rot = IconChevronRight
	}
	if t.spec().mac { // macOS: a small faint heading, its chevron showing under the pointer
		chev := Icon(rot, 10).Opacity(0).Transition(t.Transition).GroupHover(func(s *Style) { s.Opacity = 1 })
		row := Row(Text(label).Bold().Size(t.FontSize-2), Spacer(), chev).ID(id).HoverGroup().
			Align(Center).Padding(10, 8, 4, 8).Fg(macLabel3(t)).Cursor(CursorDefault)
		row.role, row.on = roleToggle, open
		return row.widget("list-header")
	}
	row := Row(Icon(rot, 12).Fg(t.TextDim), Text(label).Bold().Size(t.FontSize-1).Fg(t.TextDim), Spacer()).
		ID(id).Gap(6).Align(Center).Padding(6, 8, 4, 6).Cursor(CursorPointer).Radius(t.ControlRadius).
		Hover(func(s *Style) { s.Background = t.Hover })
	if count >= 0 {
		row.Kids(Text(fmt.Sprint(count)).Size(t.FontSize-2).Fg(t.TextDim).Padding(0, 6).Radius(8).Bg(t.Border.WithAlpha(0.6)))
	}
	row.role, row.on = roleToggle, open
	return row.widget("list-header")
}

// listItems are a list's item nodes, in order.
func listItems(list *node) []*node {
	var out []*node
	list.walk(func(n *node) bool {
		if n.el.role == roleListItem && n.el.optOf == list.el.id {
			out = append(out, n)
			return false
		}
		return true
	})
	return out
}

// listKey moves a focused list's selection.
func (w *Window) listKey(list *node, k Key) bool {
	items := listItems(list)
	if len(items) == 0 {
		return false
	}
	cur := -1
	for i, n := range items {
		if n.el.optValue == list.listShown() {
			cur = i
		}
	}
	page := 1
	if sc := scrollIn(list); sc != nil && cur >= 0 && items[cur].abs.H > 0 {
		page = max(1, int(sc.viewH/items[cur].abs.H)-1)
	}
	next := cur
	switch k {
	case KeyUp:
		next = max(cur-1, 0)
	case KeyDown:
		next = min(cur+1, len(items)-1)
	case KeyPageUp:
		next = max(cur-page, 0)
	case KeyPageDown:
		next = min(cur+page, len(items)-1)
	case KeyHome:
		next = 0
	case KeyEnd:
		next = len(items) - 1
	case KeyEnter, keyKPEnter:
		if cur >= 0 {
			w.emit(Activated{ID: list.el.id, Value: items[cur].el.optValue})
		}
		return true
	default:
		return false
	}
	if cur < 0 && (k == KeyDown || k == KeyUp) {
		next = 0
	}
	if next != cur {
		w.listSelect(list, items[next])
	}
	if sc := scrollIn(list); sc != nil && next == 0 && sc.scrollBy(0, -sc.sy.to, w.scale, true, time.Now()) {
		w.dirty = true // the top, headers and all
	}
	return true
}

// listSelect selects item in list (ahead of the app answering) and
// scrolls it into view.
func (w *Window) listSelect(list, item *node) {
	list.listSel, list.listFrom, list.listSet = item.el.optValue, list.el.optValue, true
	if list.el.comboOf == "" { // a Combobox's pick is its own until chosen
		w.emit(Selected{ID: list.el.id, Value: item.el.optValue})
	}
	w.reveal(item)
}

// listShown is the key a list shows as selected: the app's, or one
// chosen since that the app hasn't answered.
func (n *node) listShown() string {
	if n.listSet {
		return n.listSel
	}
	return n.el.optValue
}

// scrollIn is the Scroll directly inside a ListView.
func scrollIn(list *node) *node {
	if len(list.kids) == 1 && list.kids[0].el.role == roleScroll {
		return list.kids[0]
	}
	return nil
}

// reveal scrolls n's enclosing Scrolls just enough to show it.
func (w *Window) reveal(n *node) {
	path := pathTo(w.tree, n)
	pad := 4 * w.scale
	// into is how far to scroll so [lo, hi) shows in a view size long.
	into := func(lo, hi, size float32) float32 {
		lo, hi = lo-pad, hi+pad
		switch {
		case lo < 0:
			return lo
		case hi > size:
			return min(hi-size, lo)
		}
		return 0
	}
	for i := len(path) - 2; i >= 0; i-- {
		s := path[i]
		if s.el.role != roleScroll {
			continue
		}
		var dx, dy float32
		if s.el.scrollX && s.contentW > s.viewW {
			dx = into(n.abs.X-s.abs.X, n.abs.X+n.abs.W-s.abs.X, s.viewW)
		}
		if s.el.scrollY && s.contentH > s.viewH {
			dy = into(n.abs.Y-s.abs.Y, n.abs.Y+n.abs.H-s.abs.Y, s.viewH)
		}
		if (dx != 0 || dy != 0) && s.scrollBy(dx, dy, w.scale, true, time.Now()) {
			w.dirty = true
		}
	}
}

// pathTo is the nodes from root down to n, or nil if n isn't under root.
func pathTo(root, n *node) []*node {
	if root == n {
		return []*node{n}
	}
	for _, k := range root.kids {
		if p := pathTo(k, n); p != nil {
			return append([]*node{root}, p...)
		}
	}
	if root.pop != nil {
		if p := pathTo(root.pop, n); p != nil {
			return append([]*node{root}, p...)
		}
	}
	return nil
}

// listFocus is what takes focus when a list's row is clicked: the list,
// or the field that drives it (a Palette's).
func (w *Window) listFocus(list *node) *node {
	if list.el.listFor != "" {
		if f := w.byID(list.el.listFor); f != nil {
			return f
		}
	}
	return list
}

// paletteKey handles the keys a Palette's field passes to its list.
func (w *Window) paletteKey(field *node, k Key, mods Mods) bool {
	list := w.byID(field.el.listFor)
	switch {
	case (k == KeyEnter || k == keyKPEnter) && mods&ModCtrl != 0:
		w.emit(Submit{ID: field.el.id, Text: string(field.edit.text)})
		return true
	case mods&(ModCtrl|ModAlt|ModSuper) != 0 || list == nil:
		return false
	}
	switch k {
	case KeyUp, KeyDown, KeyPageUp, KeyPageDown, KeyEnter, keyKPEnter:
		return w.listKey(list, k)
	}
	return false
}
