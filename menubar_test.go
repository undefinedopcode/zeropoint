package zeropoint

import (
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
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
