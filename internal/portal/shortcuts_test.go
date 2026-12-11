package portal

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestTrigger(t *testing.T) {
	for in, want := range map[string]string{
		"Ctrl+Alt+Space":   "CTRL+ALT+space",
		"Super+Shift+T":    "LOGO+SHIFT+t",
		"Ctrl++":           "CTRL+plus",
		"Alt+F12":          "ALT+F12",
		"Ctrl+Enter":       "CTRL+Return",
		"Meta+PageDown":    "LOGO+Next",
		"Ctrl+Shift+Comma": "CTRL+SHIFT+comma",
		"Ctrl+,":           "CTRL+comma",
		"":                 "",
	} {
		if got := Trigger(in); got != want {
			t.Errorf("Trigger(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShortcuts(t *testing.T) {
	p := StartFake(t)
	p.Have = []Shortcut{{ID: "capture", Description: "Capture", Trigger: "Meta+C"}}
	type act struct{ id, token string }
	acts := make(chan act, 2)
	changes := make(chan []Shortcut, 1)
	s, err := Open("zptest", func(id, tok string) { acts <- act{id, tok} }, func(b []Shortcut) { changes <- b })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p.mu.Lock()
	app, sess := p.App, p.Sess
	p.mu.Unlock()
	if app != "zptest" || s.handle != sess {
		t.Fatalf("app %q, session %q (portal's %q)", app, s.handle, sess)
	}

	bound, err := s.Bind([]Shortcut{{ID: "capture", Description: "Capture a task", Trigger: "Ctrl+Alt+Space"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(bound) != 1 || bound[0].ID != "capture" || bound[0].Trigger != "Bound CTRL+ALT+space" || bound[0].Description != "Capture a task" {
		t.Fatalf("bound %+v", bound)
	}
	if _, err := s.Bind([]Shortcut{{ID: "cancel"}}, ""); err != ErrCancelled {
		t.Fatalf("cancel: %v", err)
	}
	if l, err := s.List(); err != nil || len(l) != 1 || l[0].Trigger != "Meta+C" {
		t.Fatalf("list %+v %v", l, err)
	}

	// Presses: ours, and another session's (not ours).
	p.Conn.Emit(portalPath, shortcutsIface+".Activated", dbus.ObjectPath("/other"), "capture", uint64(1), map[string]dbus.Variant{})
	p.Conn.Emit(portalPath, shortcutsIface+".Activated", sess, "capture", uint64(2),
		map[string]dbus.Variant{"activation_token": dbus.MakeVariant("tok-9")})
	select {
	case a := <-acts:
		if a.id != "capture" || a.token != "tok-9" {
			t.Fatalf("activated %+v", a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not activated")
	}
	select {
	case a := <-acts:
		t.Fatalf("another session's press: %+v", a)
	case <-time.After(100 * time.Millisecond):
	}

	p.Conn.Emit(portalPath, shortcutsIface+".ShortcutsChanged", sess, []wireShortcut{
		{"capture", map[string]dbus.Variant{"trigger_description": dbus.MakeVariant("Meta+Space")}}})
	select {
	case b := <-changes:
		if len(b) != 1 || b[0].Trigger != "Meta+Space" {
			t.Fatalf("changed %+v", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no change")
	}
}
