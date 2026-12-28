package zeropoint

import (
	"strings"
	"time"
	"unicode"
)

// A tree: items in a hierarchy, each folded or open, drawn as a ListView
// (so it scrolls, has one selected row and is one tab stop) of indented
// rows. The app keeps the Tree, as it does a Nav, and reads events back
// with Tree.Event.

// TreeItem is an item: its children are shown while it's open. HasKids
// makes it openable before its children are known (they're loaded when
// it opens: Loading shows a row saying so meanwhile).
type TreeItem struct {
	ID      string
	Label   string
	Icon    *IconImage
	Badge   string // a count or short text, dimmed at the row's end
	Kids    []TreeItem
	HasKids bool
	Loading bool
}

// openable reports whether it can open.
func (it *TreeItem) openable() bool { return len(it.Kids) > 0 || it.HasKids || it.Loading }

// Tree is a tree's state: its items, the selected one, and which are
// open.
type Tree struct {
	ID       string
	Items    []TreeItem
	Selected string
	Open     map[string]bool
	// Show is an item to scroll to, once each time it's another one: for
	// an app that selects one itself. ("": none.)
	Show string
	// Menu is an item's context menu (a right click on its row, or the
	// Menu key on the selected one), built while it's open; nil, none.
	// Its opening is a TreeMenu event; its items send their Clicks.
	Menu func(item string) *El
	// Move lets items be dragged onto others: it says whether item may be
	// dropped on onto (another item, or "" for below the rows: the top
	// level). While one's dragged, a place it may go is ringed; dropped
	// there, it's a TreeMove event, for the app to move it (and give the
	// tree its new Items). nil: items stay put.
	Move func(item, onto string) bool
}

// TreeEventKind is what a TreeEvent says.
type TreeEventKind uint8

const (
	TreeSelect   TreeEventKind = iota // Item was selected (a click, the arrow keys)
	TreeActivate                      // Item was chosen: Enter or a double click
	TreeOpen                          // Item was opened: load its children if they aren't
	TreeClose                         // Item was closed
	TreeMenu                          // Item's context menu (Tree.Menu) opened
	TreeMove                          // Item was dropped on Onto (Tree.Move)
)

// TreeEvent is a tree's event, from Tree.Event.
type TreeEvent struct {
	Kind TreeEventKind
	Item string
	Onto string // TreeMove: the item it was dropped on ("": the top level)
}

// treeIndent is how far each level is indented.
const treeIndent = 16

// treeToggle is the ID of item's chevron in the tree id; its Toggled
// opens and closes it.
func treeToggle(id, item string) string { return id + "\x00open\x00" + item }

// TreeView draws tr: each open item's children below it, indented, with
// guides down from it. Clicking a row selects it, its chevron opens or
// closes it; with the keyboard, ↑↓ (Page Up and Down, Home, End) move,
// → opens an item or goes to its first child, ← closes it or goes to its
// parent, Enter activates, and typing goes to the next item starting
// with what's typed.
func TreeView(t *Theme, tr Tree) *El {
	var rows []*El
	var add func(items []TreeItem, depth int, parent string)
	add = func(items []TreeItem, depth int, parent string) {
		for i := range items {
			it := &items[i]
			open := tr.Open[it.ID] && it.openable()
			row := treeRow(t, tr.ID, it, depth, open, parent)
			if tr.Menu != nil {
				item, menu := it.ID, tr.Menu
				row.ID(tr.ID + "\x00" + item).ContextMenu(func() *El { return menu(item) })
			}
			rows = append(rows, row)
			if !open {
				continue
			}
			if len(it.Kids) == 0 && it.Loading {
				// Where a child's icon and label would be.
				rows = append(rows, Row(treeGuides(t, depth+1), Row().W(Px(treeIndent)).Shrink(0), Spinner(t, 12, "Loading…").Self(Center)).
					Align(Stretch).Padding(0, 8, 0, 4).H(Px(26)).widget("tree-loading"))
			}
			add(it.Kids, depth+1, it.ID)
		}
	}
	add(tr.Items, 0, "")
	list := ListView(t, tr.ID, tr.Selected, rows...).widget("tree")
	list.treeMove, list.treeShow = tr.Move, tr.Show
	return list
}

// treeGuides are depth columns, each with a faint line down its middle.
func treeGuides(t *Theme, depth int) *El {
	g := Row().Shrink(0).Align(Stretch)
	for range depth {
		g.Kids(Row(Col().W(Px(1)).Bg(t.Border.WithAlpha(0.7))).W(Px(treeIndent)).Justify(Center).Shrink(0))
	}
	return g
}

// treeRow is it's row, depth levels in.
func treeRow(t *Theme, id string, it *TreeItem, depth int, open bool, parent string) *El {
	chev := Row().W(Px(treeIndent)).Shrink(0).Justify(Center).Align(Center)
	if it.openable() {
		ic := IconChevronRight
		if open {
			ic = IconChevronDown
		}
		chev.Kids(Icon(ic, 12).Fg(t.TextDim))
		chev.ID(treeToggle(id, it.ID)).Cursor(CursorPointer).Radius(4).
			Hover(func(s *Style) { s.Background = t.Hover })
		chev.role, chev.on = roleToggle, open
	}
	row := Row(treeGuides(t, depth), Row(chev).Align(Center)).Key(it.ID).Align(Stretch).Padding(0, 8, 0, 4).H(Px(26))
	inner := Row().Gap(6).Align(Center).Grow(1).MinW(Px(0))
	if it.Icon != nil {
		inner.Kids(Icon(it.Icon, 15).Fg(t.TextDim).Shrink(0))
	}
	inner.Kids(Text(it.Label).Ellipsis().MinW(Px(0)).Shrink(1))
	if it.Badge != "" {
		inner.Kids(Spacer(), Text(it.Badge).Size(t.FontSize-2).Fg(t.TextDim).Shrink(0))
	}
	row.Kids(inner)
	row.tree = &treeInfo{depth: depth, open: open, openable: it.openable(), parent: parent, label: it.Label, toggle: treeToggle(id, it.ID)}
	return row.widget("tree-row")
}

// treeInfo is a tree row's place: for the keys.
type treeInfo struct {
	depth          int
	open, openable bool
	parent, label  string
	toggle         string // its chevron's ID
}

// treeKey handles ← → and typing in a focused tree; it reports whether
// it took the key.
func (w *Window) treeKey(list *node, k Key, text string) bool {
	items := listItems(list)
	cur := -1
	for i, n := range items {
		if n.el.optValue == list.listShown() {
			cur = i
		}
	}
	if cur < 0 {
		return false
	}
	ti := items[cur].el.tree
	if ti == nil {
		return false // a plain list
	}
	switch k {
	case KeyRight:
		switch {
		case ti.openable && !ti.open:
			w.emit(Toggled{ID: ti.toggle, On: true})
		case ti.open && cur+1 < len(items) && items[cur+1].el.tree.depth > ti.depth:
			w.listSelect(list, items[cur+1])
		}
		return true
	case KeyLeft:
		switch {
		case ti.open:
			w.emit(Toggled{ID: ti.toggle, On: false})
		case ti.parent != "":
			for _, n := range items[:cur] {
				if n.el.optValue == ti.parent {
					w.listSelect(list, n)
				}
			}
		}
		return true
	}
	// Typeahead: the next item (after this one, round to the start)
	// whose label starts with what's been typed in the last second.
	r := []rune(text)
	if len(r) != 1 || !unicode.IsPrint(r[0]) || (r[0] == ' ' && list.typed == "") {
		return false
	}
	now := time.Now()
	if now.Sub(list.typedAt) > time.Second {
		list.typed = ""
	}
	list.typedAt = now
	list.typed += text
	prefix := strings.ToLower(list.typed)
	from := cur // a word being typed: this one may still match
	if len(r) == len([]rune(list.typed)) || strings.Trim(prefix, strings.ToLower(text)) == "" {
		// A first letter, or one letter again: step on through those.
		prefix, from = strings.ToLower(text), cur+1
	}
	for i := range items {
		n := items[(from+i)%len(items)]
		if strings.HasPrefix(strings.ToLower(n.el.tree.label), prefix) {
			if n != items[cur] {
				w.listSelect(list, n)
			}
			return true
		}
	}
	return true
}

// Event reads ev as one of tr's: a row selected or activated, an item
// opened or closed (its chevron, or → and ←). It reports whether ev was
// tr's. The app updates tr (Selected, Open) itself.
func (tr Tree) Event(ev Event) (TreeEvent, bool) {
	switch e := ev.(type) {
	case Selected:
		if e.ID == tr.ID {
			return TreeEvent{Kind: TreeSelect, Item: e.Value}, true
		}
	case Activated:
		if e.ID == tr.ID {
			return TreeEvent{Kind: TreeActivate, Item: e.Value}, true
		}
	case TreeMoved:
		if e.ID == tr.ID {
			return TreeEvent{Kind: TreeMove, Item: e.Item, Onto: e.Onto}, true
		}
	case ContextMenuOpened:
		if item, ok := strings.CutPrefix(e.ID, tr.ID+"\x00"); ok {
			return TreeEvent{Kind: TreeMenu, Item: item}, true
		}
	case Toggled:
		if item, ok := strings.CutPrefix(e.ID, tr.ID+"\x00open\x00"); ok {
			if e.On {
				return TreeEvent{Kind: TreeOpen, Item: item}, true
			}
			return TreeEvent{Kind: TreeClose, Item: item}, true
		}
	}
	return TreeEvent{}, false
}

// Apply updates tr as e says: the selection, or an item opened or closed.
func (tr *Tree) Apply(e TreeEvent) {
	switch e.Kind {
	case TreeSelect:
		tr.Selected = e.Item
	case TreeOpen, TreeClose:
		if tr.Open == nil {
			tr.Open = map[string]bool{}
		}
		tr.Open[e.Item] = e.Kind == TreeOpen
	}
}
