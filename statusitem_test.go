package zeropoint

import (
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// fakeStatusSys shows status items itself, as macOS's display does.
type fakeStatusSys struct {
	fakeSys
	set     map[int]platform.StatusItem
	sets    int
	removed []int
}

func (f *fakeStatusSys) SetStatusItem(id int, s platform.StatusItem) {
	f.set[id] = s
	f.sets++
}
func (f *fakeStatusSys) RemoveStatusItem(id int) { f.removed = append(f.removed, id) }

func runPosted(a *App) {
	a.mu.Lock()
	posted := a.posted
	a.posted = nil
	a.mu.Unlock()
	for _, f := range posted {
		f()
	}
}

func TestStatusItemPlatform(t *testing.T) {
	sys := &fakeStatusSys{set: map[int]platform.StatusItem{}}
	a := &App{sys: sys}
	acts := make(chan string, 1)
	s := a.NewStatusItem(StatusItemOptions{ID: "zptest", Title: "ZP Test", Text: "25:00", Icon: IconClose,
		Menu:      []MenuBarItem{{ID: "about", Label: "&About", Role: MenuRoleAbout}, {ID: "quit", Label: "Quit"}},
		Activated: func(tok string) { acts <- "act:" + tok }})
	runPosted(a)
	got, ok := sys.set[s.id]
	if !ok || got.Text != "25:00" || got.Tooltip != "ZP Test" || got.IconSize != 36 || len(got.Icon) != 36*36 {
		t.Fatalf("shown %+v", got)
	}
	if len(got.Menu) != 2 || got.Menu[0].Label != "&About" || got.Menu[1].ID != "quit" {
		t.Fatalf("menu %+v", got.Menu)
	}
	got.Activated()
	if a := <-acts; a != "act:" {
		t.Fatalf("activated %q", a)
	}
	if !s.Shown() {
		t.Fatal("the menu bar always shows it")
	}

	// The text alone: the icon's the one rasterized before.
	icon := &got.Icon[0]
	s.SetText("24:59")
	s.SetText("24:59")
	runPosted(a)
	if sys.sets != 2 || sys.set[s.id].Text != "24:59" || &sys.set[s.id].Icon[0] != icon {
		t.Fatalf("after SetText: %d sets, %+v", sys.sets, sys.set[s.id].Text)
	}

	s.Close()
	s.SetText("never")
	runPosted(a)
	if len(sys.removed) != 1 || sys.removed[0] != s.id || sys.set[s.id].Text != "24:59" || s.Shown() {
		t.Fatalf("after Close: removed %v, %q", sys.removed, sys.set[s.id].Text)
	}
}

func TestTrayPixmaps(t *testing.T) {
	var c pixCache
	ps := c.pixmaps(IconPlus, Color{})
	if len(ps) != len(trayIconSizes) {
		t.Fatalf("%d pixmaps", len(ps))
	}
	p := ps[1] // 22: the plus's middle is drawn, in white
	if p.W != 22 || len(p.ARGB) != 4*22*22 {
		t.Fatalf("pixmap %dx%d, %d bytes", p.W, p.H, len(p.ARGB))
	}
	mid := 4 * (11*22 + 11)
	if p.ARGB[mid] < 200 || p.ARGB[mid+1] != 255 || p.ARGB[mid+3] != 255 || p.ARGB[0] != 0 {
		t.Fatalf("middle %v, corner alpha %d", p.ARGB[mid:mid+4], p.ARGB[0])
	}
	if again := c.pixmaps(IconPlus, Color{}); &again[0] != &ps[0] {
		t.Fatal("the same icon rasterized again")
	}
	if dark := c.pixmaps(IconPlus, RGB(0, 0, 0)); dark[1].ARGB[mid+1] != 0 {
		t.Fatal("not in the colour given")
	}
}

// statusWatcher is a tray's, on the test's own bus.
type statusWatcher struct{ got chan string }

func (w statusWatcher) RegisterStatusNotifierItem(service string) *dbus.Error {
	w.got <- service
	return nil
}

func TestStatusItemTray(t *testing.T) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	c, err := dbus.SessionBusPrivate()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Auth(nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Hello(); err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 2)
	c.Export(statusWatcher{got}, "/StatusNotifierWatcher", "org.kde.StatusNotifierWatcher")
	if r, err := c.RequestName("org.kde.StatusNotifierWatcher", dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Skip("a tray's watcher runs on this bus: not putting an icon in it")
	}

	a := &App{sys: &fakeSys{}}
	chosen := make(chan string, 1)
	s := a.NewStatusItem(StatusItemOptions{ID: "zptest", Title: "ZP Test", Text: "25:00", Icon: IconPlus,
		Menu: []MenuBarItem{{ID: "quit", Label: "Quit"}}, Chosen: func(id string) { chosen <- id }})
	defer s.Close()
	var service string
	select {
	case service = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("not registered")
	}
	if !s.Shown() {
		t.Fatal("not shown")
	}
	obj := c.Object(service, "/StatusNotifierItem")
	tip, err := obj.GetProperty("org.kde.StatusNotifierItem.ToolTip")
	if err != nil {
		t.Fatal(err)
	}
	var tt struct {
		Icon    string
		Pixmaps []struct {
			W, H int32
			ARGB []byte
		}
		Title, Text string
	}
	if err := dbus.Store([]any{tip.Value()}, &tt); err != nil || tt.Title != "ZP Test" || tt.Text != "25:00" ||
		len(tt.Pixmaps) != len(trayIconSizes) {
		t.Fatalf("tooltip %v %v", tt.Title, err)
	}
	if v, _ := obj.GetProperty("org.kde.StatusNotifierItem.ItemIsMenu"); v.Value() != true {
		t.Fatal("without Activated, a click is the menu")
	}
	s.SetText("24:59")
	if v, _ := obj.GetProperty("org.kde.StatusNotifierItem.XAyatanaLabel"); v.Value() != "24:59" {
		t.Fatalf("label %v", v.Value())
	}
}
