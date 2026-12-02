package zeropoint

import (
	"log"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/internal/dbusmenu"
	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// A window's menu bar in the desktop's global menu: KDE Plasma's panel
// (exported over D-Bus, the window telling the compositor where), or
// macOS's menu bar, while the window is the key window. Choosing an item
// sends MenuChosen. Desktops without a global menu show nothing;
// HasGlobalMenu says which it is, for an app that would show its own.

// MenuChosen reports an item of the window's global menu being chosen.
type MenuChosen struct{ ID string }

func (MenuChosen) isEvent() {}

// MenuBarItem is a global menu's menu, or an item in one: its ID (sent
// in MenuChosen; a menu needs none), Label ("&File": & marks the
// mnemonic), Shortcut shown beside it ("Ctrl+Shift+T"), Icon (a theme
// icon name), Disabled, Check and Checked, Separator, and Items (a
// submenu, or a menu's items).
type MenuBarItem = dbusmenu.Item

// MenuBarCheck is how a global menu's item shows being on.
type MenuBarCheck = dbusmenu.Check

// MenuBarRole is where macOS shows an item, rather than where it's put:
// in the app's own menu, as Mac apps have their About and Settings items.
// Elsewhere it's where it's put.
type MenuBarRole = dbusmenu.Role

const (
	MenuRoleNone     = dbusmenu.RoleNone
	MenuRoleAbout    = dbusmenu.RoleAbout    // the app menu's first item
	MenuRoleSettings = dbusmenu.RoleSettings // after About; give it Ctrl+, (Command+,)
)

const (
	MenuCheckNone  = dbusmenu.CheckNone
	MenuCheckBox   = dbusmenu.CheckBox   // a checkmark
	MenuCheckRadio = dbusmenu.CheckRadio // one of a group
)

// globalMenu is a window's (its fields under Window.mu, but bar and
// shown, which only sync touches, and has).
type globalMenu struct {
	items  []MenuBarItem // wanted
	dirty  bool
	chosen []string // waiting to be sent

	bar   *dbusmenu.Bar
	shown bool // the compositor was told where it is
	has   atomic.Bool
	err   bool // exporting failed: not tried again
}

// SetGlobalMenu sets the window's menu bar for the desktop's global
// menu: its menus, each with its items. Call it again whenever an item
// changes (enabled, checked); unchanged menus cost nothing.
func (w *Window) SetGlobalMenu(menus []MenuBarItem) {
	w.mu.Lock()
	w.menu.items, w.menu.dirty = menus, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// HasGlobalMenu says whether the desktop shows the window's global menu
// (as far as it says: KDE's compositor takes one whether or not the
// panel has a Global Menu widget). False until the window is shown with
// a menu set.
func (w *Window) HasGlobalMenu() bool { return w.menu.has.Load() }

// syncMenu applies SetGlobalMenu and sends choices; on the window's
// goroutine, w.mu not held.
func (w *Window) syncMenu() {
	w.mu.Lock()
	items, dirty, chosen := w.menu.items, w.menu.dirty, w.menu.chosen
	w.menu.dirty, w.menu.chosen = false, nil
	w.mu.Unlock()
	for _, id := range chosen {
		w.emit(MenuChosen{ID: id})
	}
	if !dirty || w.menu.err {
		return
	}
	m := &w.menu
	if mb, ok := w.native.(platform.MenuBar); ok { // the platform's own (macOS's)
		mb.SetMenuBar(menuItems(items))
		m.has.Store(true)
		return
	}
	if m.bar == nil {
		bar, err := dbusmenu.Export(items, func(id string) {
			w.mu.Lock()
			w.menu.chosen = append(w.menu.chosen, id)
			w.mu.Unlock()
			w.app.sys.Wake()
		})
		if err != nil {
			log.Printf("zeropoint: global menu: %v", err)
			m.err = true
			return
		}
		m.bar = bar
	} else {
		m.bar.Set(items)
	}
	if !m.shown {
		m.shown = true
		service, path := m.bar.Address()
		m.has.Store(w.native.SetAppMenu(service, path))
	}
}

// closeMenu stops exporting the window's menu bar.
func (w *Window) closeMenu() {
	if w.menu.bar != nil {
		w.menu.bar.Close()
		w.menu.bar = nil
	}
}

// menuItems is items for a platform's own menu bar.
func menuItems(items []MenuBarItem) []platform.MenuItem {
	if items == nil {
		return nil
	}
	out := make([]platform.MenuItem, len(items))
	for i, it := range items {
		out[i] = platform.MenuItem{
			ID: it.ID, Label: it.Label, Shortcut: it.Shortcut, Disabled: it.Disabled,
			Checkable: it.Check != MenuCheckNone, Radio: it.Check == MenuCheckRadio, Checked: it.Checked,
			Separator: it.Separator, Items: menuItems(it.Items), Role: int(it.Role),
		}
	}
	return out
}
