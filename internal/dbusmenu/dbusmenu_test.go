package dbusmenu

import (
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func live(t *testing.T) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
}

func TestMenuLabels(t *testing.T) {
	if got := mnemonic("&Edit_Me && You"); got != "_Edit__Me & You" {
		t.Fatalf("mnemonic %q", got)
	}
	sc := shortcut("Ctrl+Shift+T, Ctrl++")
	if len(sc) != 2 || len(sc[0]) != 3 || sc[0][0] != "Control" || sc[0][2] != "T" || sc[1][1] != "+" {
		t.Fatalf("shortcut %q", sc)
	}
}

func TestMenuBar(t *testing.T) {
	live(t)
	chosen := make(chan string, 1)
	items := []Item{
		{Label: "&File", Items: []Item{
			{ID: "new", Label: "&New Tab", Shortcut: "Ctrl+Shift+T"},
			{Separator: true},
			{ID: "quit", Label: "&Quit", Disabled: true},
		}},
		{Label: "&View", Items: []Item{{ID: "sidebar", Label: "Sidebar", Check: CheckBox, Checked: true}}},
	}
	m, err := Export(items, func(id string) { chosen <- id })
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	service, path := m.Address()

	client, err := dbus.SessionBusPrivate()
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Auth(nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Hello(); err != nil {
		t.Fatal(err)
	}
	obj := client.Object(service, dbus.ObjectPath(path))
	var rev uint32
	var layout menuLayout
	if err := obj.Call(menuIface+".GetLayout", 0, int32(0), int32(-1), []string{}).Store(&rev, &layout); err != nil {
		t.Fatal(err)
	}
	if len(layout.Children) != 2 {
		t.Fatalf("top level: %d menus", len(layout.Children))
	}
	var file menuLayout
	if err := dbus.Store([]any{layout.Children[0].Value()}, &file); err != nil {
		t.Fatal(err)
	}
	if file.Props["label"].Value() != "_File" || len(file.Children) != 3 {
		t.Fatalf("file menu %+v", file)
	}
	var newTab, quit menuLayout
	dbus.Store([]any{file.Children[0].Value()}, &newTab)
	dbus.Store([]any{file.Children[2].Value()}, &quit)
	if sc, _ := newTab.Props["shortcut"].Value().([][]string); len(sc) != 1 || sc[0][0] != "Control" {
		t.Fatalf("new tab %+v", newTab.Props)
	}
	if quit.Props["enabled"].Value() != false {
		t.Fatalf("quit %+v", quit.Props)
	}
	var version dbus.Variant
	if err := obj.Call("org.freedesktop.DBus.Properties.Get", 0, menuIface, "Version").Store(&version); err != nil || version.Value() != uint32(3) {
		t.Fatalf("version %v %v", version, err)
	}

	// Choosing: a disabled item isn't.
	obj.Call(menuIface+".Event", 0, quit.ID, "clicked", dbus.MakeVariant(int32(0)), uint32(0))
	if err := obj.Call(menuIface+".Event", 0, newTab.ID, "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err; err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-chosen:
		if id != "new" {
			t.Fatalf("chose %q", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no choice")
	}
	// The bar's own methods aren't on the bus.
	if err := obj.Call(menuIface+".Close", 0).Err; err == nil {
		t.Fatal("Close callable over D-Bus")
	}

	// An update: told, and the item keeps its ID.
	sigs := make(chan *dbus.Signal, 4)
	client.Signal(sigs)
	client.AddMatchSignal(dbus.WithMatchInterface(menuIface))
	items[0].Items[2].Disabled = false
	m.Set(items)
	m.Set(items) // the same: not told again
	select {
	case s := <-sigs:
		if s.Name != menuIface+".LayoutUpdated" || s.Body[0].(uint32) != rev+1 {
			t.Fatalf("signal %v %v", s.Name, s.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no LayoutUpdated")
	}
	var props []menuItemProps
	if err := obj.Call(menuIface+".GetGroupProperties", 0, []int32{quit.ID}, []string{}).Store(&props); err != nil {
		t.Fatal(err)
	}
	if len(props) != 1 || props[0].Props["enabled"].Value() == false {
		t.Fatalf("quit after update %+v", props)
	}
	select {
	case s := <-sigs:
		t.Fatalf("told twice: %v", s.Name)
	case <-time.After(200 * time.Millisecond):
	}
}
