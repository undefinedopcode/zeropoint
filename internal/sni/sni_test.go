package sni

import (
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/undefinedopcode/zeropoint/internal/dbusmenu"
)

// watcher is a tray's StatusNotifierWatcher, on a bus of the test's own:
// the test skips where a real one runs (it'd put an icon in the tray).
type watcher struct{ got chan string }

func (w watcher) RegisterStatusNotifierItem(service string, sender dbus.Sender) *dbus.Error {
	w.got <- service
	return nil
}

func client(t *testing.T) *dbus.Conn {
	t.Helper()
	c, err := dbus.SessionBusPrivate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.Auth(nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Hello(); err != nil {
		t.Fatal(err)
	}
	return c
}

// fakeWatcher owns the watcher's name on a new connection; closing the
// connection is the watcher going away.
func fakeWatcher(t *testing.T) (*dbus.Conn, chan string) {
	t.Helper()
	c := client(t)
	got := make(chan string, 4)
	if err := c.Export(watcher{got}, watcherPath, watcherIface); err != nil {
		t.Fatal(err)
	}
	reply, err := c.RequestName(watcherName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Skip("a tray's watcher runs on this bus: not putting an icon in it")
	}
	return c, got
}

func recv[T any](t *testing.T, ch chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("no %s", what)
	}
	var zero T
	return zero
}

func TestTray(t *testing.T) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	w, registered := fakeWatcher(t)
	chosen, activated := make(chan string, 2), make(chan string, 2)
	item := Item{ID: "zptest", Title: "ZP Test", Text: "25:00", Tooltip: "Writing", IconName: "clock",
		Pixmaps: []Pixmap{{W: 1, H: 1, ARGB: []byte{255, 1, 2, 3}}},
		Menu:    []dbusmenu.Item{{ID: "start", Label: "&Start"}, {Separator: true}, {ID: "quit", Label: "Quit"}}}
	tr, err := Export(item, func(id string) { chosen <- id }, func(tok string) { activated <- tok })
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	name, path := tr.Service()
	if got := recv(t, registered, "registration"); got != name {
		t.Fatalf("registered %q, want %q", got, name)
	}
	if !tr.Registered() {
		t.Fatal("not registered")
	}

	c := client(t)
	obj := c.Object(name, dbus.ObjectPath(path))
	get := func(p string) any {
		t.Helper()
		v, err := obj.GetProperty(itemIface + "." + p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		return v.Value()
	}
	if get("Id") != "zptest" || get("Title") != "ZP Test" || get("IconName") != "clock" || get("XAyatanaLabel") != "25:00" {
		t.Fatalf("properties: %v %v %v %v", get("Id"), get("Title"), get("IconName"), get("XAyatanaLabel"))
	}
	if get("ItemIsMenu") != true {
		t.Fatal("an item that can't be activated is a menu")
	}
	var tip toolTip
	if err := dbus.Store([]any{get("ToolTip")}, &tip); err != nil || tip.Title != "ZP Test" || tip.Text != "Writing" {
		t.Fatalf("tooltip %+v %v", tip, err)
	}
	var pix []Pixmap
	if err := dbus.Store([]any{get("IconPixmap")}, &pix); err != nil || len(pix) != 1 || pix[0].ARGB[3] != 3 {
		t.Fatalf("pixmap %+v %v", pix, err)
	}

	// Choosing from its menu.
	menuPath, _ := get("Menu").(dbus.ObjectPath)
	var rev uint32
	var layout struct {
		ID       int32
		Props    map[string]dbus.Variant
		Children []dbus.Variant
	}
	menu := c.Object(name, menuPath)
	if err := menu.Call("com.canonical.dbusmenu.GetLayout", 0, int32(0), int32(-1), []string{}).Store(&rev, &layout); err != nil {
		t.Fatal(err)
	}
	if len(layout.Children) != 3 {
		t.Fatalf("menu has %d items", len(layout.Children))
	}
	var first struct {
		ID       int32
		Props    map[string]dbus.Variant
		Children []dbus.Variant
	}
	if err := dbus.Store([]any{layout.Children[0].Value()}, &first); err != nil {
		t.Fatal(err)
	}
	if err := menu.Call("com.canonical.dbusmenu.Event", 0, first.ID, "clicked", dbus.MakeVariant(""), uint32(0)).Err; err != nil {
		t.Fatal(err)
	}
	if got := recv(t, chosen, "choice"); got != "start" {
		t.Fatalf("chose %q", got)
	}

	// Changes: a signal for each, and none for what didn't.
	if err := c.AddMatchSignal(dbus.WithMatchObjectPath(dbus.ObjectPath(path)), dbus.WithMatchInterface(itemIface)); err != nil {
		t.Fatal(err)
	}
	sigs := make(chan *dbus.Signal, 16)
	c.Signal(sigs)
	item.Text, item.Activatable = "24:59", true
	tr.Set(item)
	s := recv(t, sigs, "label signal")
	if s.Name != itemIface+".XAyatanaNewLabel" || s.Body[0] != "24:59" {
		t.Fatalf("signal %s %v", s.Name, s.Body)
	}
	if get("XAyatanaLabel") != "24:59" || get("ItemIsMenu") != false {
		t.Fatal("not set")
	}
	item.Tooltip = "Reading"
	tr.Set(item)
	if s := recv(t, sigs, "tooltip signal"); s.Name != itemIface+".NewToolTip" {
		t.Fatalf("signal %s", s.Name)
	}
	select {
	case s := <-sigs:
		t.Fatalf("a second signal: %s", s.Name)
	case <-time.After(100 * time.Millisecond):
	}

	// A click, with Plasma's token first.
	if err := obj.Call(itemIface+".ProvideXdgActivationToken", 0, "tok-1").Err; err != nil {
		t.Fatal(err)
	}
	if err := obj.Call(itemIface+".Activate", 0, int32(10), int32(10)).Err; err != nil {
		t.Fatal(err)
	}
	if got := recv(t, activated, "activation"); got != "tok-1" {
		t.Fatalf("token %q", got)
	}

	// The watcher restarting: registered again.
	w.Close()
	w2, again := fakeWatcher(t)
	defer w2.Close()
	if got := recv(t, again, "registration again"); got != name {
		t.Fatalf("registered again as %q", got)
	}
}
