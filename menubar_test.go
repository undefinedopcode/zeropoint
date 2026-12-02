package zeropoint

import (
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// Run with a session bus (dbus-run-session -- go test -run GlobalMenu).
func TestGlobalMenu(t *testing.T) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	h := newHarness(t, Col())
	h.native.appMenu = true
	h.w.SetGlobalMenu([]MenuBarItem{{Label: "&File", Items: []MenuBarItem{{ID: "new", Label: "&New Tab"}}}})
	h.w.sync()
	service, path := h.native.menuAt[0], h.native.menuAt[1]
	if service == "" || path == "" || !h.w.HasGlobalMenu() {
		t.Fatalf("compositor told %q %q; has %v", service, path, h.w.HasGlobalMenu())
	}
	defer h.w.closeMenu()

	conn, err := dbus.SessionBusPrivate()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Auth(nil)
	conn.Hello()
	// The File menu is 1 and New Tab 2, numbered in order.
	if err := conn.Object(service, dbus.ObjectPath(path)).Call("com.canonical.dbusmenu.Event", 0,
		int32(2), "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err; err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.w.sync()
		for _, e := range h.events() {
			if c, ok := e.(MenuChosen); ok && c.ID == "new" {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no MenuChosen")
}

// menuNative is a platform window with its own menu bar (macOS's).
type menuNative struct {
	*fakeNative
	menus [][]platform.MenuItem
}

func (m *menuNative) SetMenuBar(menus []platform.MenuItem) { m.menus = append(m.menus, menus) }

// A platform with its own menu bar gets the menu as is (no D-Bus), and
// its choices are MenuChosen.
func TestNativeMenuBar(t *testing.T) {
	h := newHarness(t, Col())
	nat := &menuNative{fakeNative: h.native}
	h.w.native = nat
	h.w.SetGlobalMenu([]MenuBarItem{{Label: "&View", Items: []MenuBarItem{
		{ID: "wrap", Label: "&Wrap", Shortcut: "Ctrl+W", Check: MenuCheckBox, Checked: true},
		{Separator: true},
		{ID: "dark", Label: "Dark", Check: MenuCheckRadio, Disabled: true},
		{ID: "prefs", Label: "&Settings…", Shortcut: "Ctrl+,", Role: MenuRoleSettings},
	}}})
	h.w.sync()
	if !h.w.HasGlobalMenu() || len(nat.menus) != 1 || h.w.menu.bar != nil {
		t.Fatalf("has %v, set %d times, dbus %v", h.w.HasGlobalMenu(), len(nat.menus), h.w.menu.bar)
	}
	view := nat.menus[0][0]
	want := []platform.MenuItem{
		{ID: "wrap", Label: "&Wrap", Shortcut: "Ctrl+W", Checkable: true, Checked: true},
		{Separator: true},
		{ID: "dark", Label: "Dark", Checkable: true, Radio: true, Disabled: true},
		{ID: "prefs", Label: "&Settings…", Shortcut: "Ctrl+,", Role: platform.MenuRoleSettings},
	}
	if view.Label != "&View" || !reflect.DeepEqual(view.Items, want) {
		t.Fatalf("menu %+v", view)
	}
	h.w.sync()
	if len(nat.menus) != 1 {
		t.Fatal("set again unchanged")
	}
	h.w.handle(platform.MenuEvent{ID: "wrap"})
	for _, e := range h.events() {
		if c, ok := e.(MenuChosen); ok && c.ID == "wrap" {
			return
		}
	}
	t.Fatal("no MenuChosen")
}
