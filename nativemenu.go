package zeropoint

import (
	"math"
	"os"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// Native menus: where the platform shows pop-up menus itself (macOS's
// NSMenu), a popover that's only a menu (a Menu of MenuItems, MenuChecks,
// SubMenus and MenuSeparators: a ContextMenu's, a DropdownMenu's, an
// app's Popover of one) and a Select's options open as one, rather than
// drawn. The app sees what it would of the drawn menu: an item's Click
// (and, for a Popover it opened, Dismiss), a Select's Selected.
// ZP_NATIVE_MENUS=0 draws them instead.

var nativeMenusOff = os.Getenv("ZP_NATIVE_MENUS") == "0"

// nativeMenu is the platform menu open: its anchor.
type nativeMenu struct{ anchor *node }

// nativeMenus reports whether the platform shows the window's menus.
func (w *Window) nativeMenus() bool {
	_, ok := w.native.(platform.PopupMenuer)
	return ok && !nativeMenusOff
}

// nativePopup shows a's popover as the platform's menu, if it can be one
// (it reports whether it is: then it isn't drawn).
func (w *Window) nativePopup(a *node) bool {
	pm, ok := w.native.(platform.PopupMenuer)
	if !ok || nativeMenusOff || a.el.popover == nil {
		return false
	}
	items, ok := popupItems(a.el)
	if !ok {
		return false
	}
	if !a.el.popOpen {
		a.nativeMenu = false
		return true
	}
	if a.nativeMenu {
		return true
	}
	a.nativeMenu = true
	a.ctxFocus, a.selFocus = false, false // the platform's menu takes the keyboard
	w.nativeOpen = &nativeMenu{anchor: a}
	sc := w.scale
	if sc == 0 {
		sc = 1
	}
	m := platform.PopupMenu{Items: items, X: a.abs.X / sc, Y: a.abs.Y / sc, W: a.abs.W / sc, H: a.abs.H / sc}
	switch {
	case a.el.role == roleSelect:
		m.Selected = a.el.id + "\x00" + a.el.optValue
	case a.el.popAt:
		m.X, m.Y, m.W, m.H = m.X+a.el.popX, m.Y+a.el.popY, 0, 0
	default:
		m.Below = true
	}
	pm.PopupMenu(m)
	return true
}

// popupItems is e's popover as a platform menu, if it's only a menu.
func popupItems(e *El) ([]platform.MenuItem, bool) {
	if e.role == roleSelect {
		var items []platform.MenuItem
		for _, o := range e.options {
			it := platform.MenuItem{ID: e.id + "\x00" + o.Value, Label: o.Label, Detail: o.Detail,
				Checkable: true, Checked: o.Value == e.optValue}
			if o.Icon != nil {
				it.Icon, it.IconSize = icon.Rasterize(o.Icon.ic, 32, 32), 32
			}
			items = append(items, it)
		}
		return items, true
	}
	if !e.popover.hasClass("menu") {
		return nil, false
	}
	return menuItemsOf(e.popover)
}

// menuItemsOf is a menu's items as a platform menu's: false if it holds
// anything else that takes input.
func menuItemsOf(menu *El) ([]platform.MenuItem, bool) {
	var items []platform.MenuItem
	var walk func(e *El) bool
	walk = func(e *El) bool {
		for _, k := range e.kids {
			if k == nil {
				continue
			}
			switch {
			case k.hasClass("menu-separator"):
				items = append(items, platform.MenuItem{Separator: true})
			case k.role == roleSubmenu:
				sub, ok := menuItemsOf(k.subMenu)
				if !ok {
					return false
				}
				items = append(items, platform.MenuItem{ID: k.id, Label: k.menuLabel, Disabled: k.disabled(), Items: sub})
			case k.hasClass("menu-item"):
				items = append(items, platform.MenuItem{ID: k.id, Label: k.menuLabel, Shortcut: k.menuKeys,
					Disabled: k.disabled(), Checkable: k.hasClass("menu-check"), Checked: k.on})
			case k.id != "" && k.focusable:
				it, ok := menuRowItem(k)
				if !ok {
					return false
				}
				items = append(items, it)
			case k.kind == kindText: // a heading
				if t := strings.TrimSpace(k.text); t != "" {
					items = append(items, platform.MenuItem{Label: t, Disabled: true, Header: true})
				}
			case k.focusable || k.id != "" && (k.ctxMenu != nil || len(k.active) > 0 || k.role != roleNone):
				return false // a control a native menu can't show
			default:
				if !walk(k) {
					return false
				}
			}
		}
		return true
	}
	if !walk(menu) || len(items) == 0 {
		return nil, false
	}
	return items, true
}

// nativeMenuDone is the platform menu's end: id chosen, or "".
func (w *Window) nativeMenuDone(id string) {
	nm := w.nativeOpen
	w.nativeOpen = nil
	if nm == nil {
		return
	}
	a := nm.anchor
	w.treeDirty, w.dirty = true, true
	if w.focus != nil && a.pop != nil && contains(a.pop, w.focus) { // (its unshown copy)
		if a.el.focusable {
			w.setFocus(a)
		} else {
			w.setFocus(nil)
		}
	}
	switch {
	case a.el.role == roleSelect:
		if v, ok := strings.CutPrefix(id, a.el.id+"\x00"); ok {
			w.emit(Selected{ID: a.el.id, Value: v})
		}
		w.setSelectOpen(a, false)
		if a.el.focusable {
			w.setFocus(a)
		}
	case a.el.ctxMenu != nil:
		if id != "" {
			w.emit(Click{ID: id, Count: 1})
		}
		a.ctxOpen, a.ctxClosed = false, time.Now()
	default: // the app's popover: it closes it
		if id != "" {
			w.emit(Click{ID: id, Count: 1})
		}
		w.emit(Dismiss{ID: a.el.id})
	}
}

// menuRowItem is a row an app built as a menu item (focusable, with an ID,
// clicked to choose it) as a platform menu's, if it holds only text,
// icons and dots: its label the text, its icon the first icon or dot.
func menuRowItem(row *El) (platform.MenuItem, bool) {
	if row.role != roleNone || row.ctxMenu != nil || row.popover != nil {
		return platform.MenuItem{}, false
	}
	it := platform.MenuItem{ID: row.id, Disabled: row.disabled()}
	var label []string
	ok := true
	var visit func(e *El, top bool)
	visit = func(e *El, top bool) {
		switch {
		case !ok:
		case !top && (e.focusable || e.id != "" || e.role != roleNone):
			ok = false // a control in it
		case e.kind == kindText:
			if t := strings.TrimSpace(e.text); t != "" {
				label = append(label, t)
			}
		case e.icon != nil:
			if it.Icon == nil && e.icon.ic != nil {
				it.Icon, it.IconSize = icon.Rasterize(e.icon.ic, 32, 32), 32
			}
		case !top && len(e.kids) == 0 && (e.style.Background.A > 0 || e.style.BorderWidth > 0): // a dot, or a ring
			if it.Icon == nil {
				bg := e.style.Background
				it.Icon, it.IconSize = dotMask(32, bg.A == 0), 32
				if bg.A > 0 {
					it.IconColor = [4]float32{bg.R, bg.G, bg.B, bg.A}
				}
			}
		default:
			for _, k := range e.kids {
				if k != nil {
					visit(k, false)
				}
			}
		}
	}
	visit(row, true)
	it.Label = strings.Join(label, " ")
	return it, ok && it.Label != ""
}

// dotMask is a dot (or a ring) half an n-pixel square icon across.
func dotMask(n int, ring bool) []byte {
	out := make([]byte, n*n)
	c, r := float64(n)/2, float64(n)/4
	for y := range n {
		for x := range n {
			d := math.Hypot(float64(x)+0.5-c, float64(y)+0.5-c)
			a := math.Max(0, math.Min(1, r+0.5-d))
			if ring {
				a -= math.Max(0, math.Min(1, r-3+0.5-d))
			}
			out[y*n+x] = uint8(a*255 + 0.5)
		}
	}
	return out
}
