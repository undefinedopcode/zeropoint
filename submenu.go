package zeropoint

import "time"

// SubMenu is a menu item that opens a menu of items beside it: when the
// pointer rests on it, or it's clicked, or Right or Enter while it has
// the keyboard (Left or Escape closes it again). Its items send their
// Clicks as a menu's do; choosing one closes the menus it's in.
func SubMenu(t *Theme, id, label string, items ...*El) *El {
	row := MenuItem(t, id, label, "")
	row.Kids(Icon(IconChevronRight, 12).Margin(0, -3, 0, 12))
	row.subMenu, row.theme, row.role = Menu(t, items...), t, roleSubmenu
	return row.widget("submenu")
}

// subMenuDelay is how long the pointer rests on a menu's item before its
// submenu opens, or another's closes: long enough to cross an item on
// the way into the open one.
const subMenuDelay = 160 * time.Millisecond

// subMenuPad is a menu's padding: a submenu goes that far past its item,
// to the menu's edge, and that far up, its first item level with it.
const subMenuPad = 5

// subHover is the menu item the pointer's on, and since when.
type subHover struct {
	over  *node
	since time.Time
	done  bool // acted on: the keyboard can open and close them meanwhile
}

// syncSubmenu attaches n's menu, beside it, while it's open, its item
// lit meanwhile.
func (n *node) syncSubmenu(e *El) {
	if n.subOpen && e.theme != nil {
		t := e.theme
		if t.spec().mac {
			e.Bg(t.Accent).Fg(white)
		} else {
			e.Bg(t.Hover)
		}
	}
	e.Popover(n.subOpen, e.subMenu).PopoverSide(SideRight)
}

// setSubOpen opens or closes a SubMenu's menu; focus gives its first item
// the keyboard once it's shown.
func (w *Window) setSubOpen(n *node, open, focus bool) {
	if n.subOpen == open && !focus {
		return
	}
	n.subOpen, n.subFocus = open, open && focus
	w.treeDirty, w.dirty = true, true
}

// updateSubmenus opens the submenu of the item the pointer rests on, and
// closes the others open in its menu. The window calls it each frame.
func (w *Window) updateSubmenus(now time.Time) {
	var row *node
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		if n := w.hoverPath[i]; n.el.role == roleSubmenu || menuChoice(n) {
			row = n
			break
		}
	}
	if row == nil {
		w.sub = subHover{} // off the menus: they stay as they are
		return
	}
	if row != w.sub.over {
		w.sub = subHover{over: row, since: now}
	}
	o := w.overlayContaining(row)
	if o == nil || w.sub.done {
		return
	}
	due := w.sub.since.Add(subMenuDelay)
	if now.Before(due) {
		w.wakeBy(due)
		return
	}
	for _, a := range w.openPopovers() {
		if a.el.role == roleSubmenu && a != row && a.subOpen && contains(o.root, a) {
			w.setSubOpen(a, false, false)
		}
	}
	if row.el.role == roleSubmenu && !row.subOpen {
		w.setSubOpen(row, true, false)
	}
	w.sub.done = true
}
