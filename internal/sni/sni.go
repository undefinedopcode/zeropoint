// Package sni shows an app's item in the desktop's system tray as a
// StatusNotifierItem over D-Bus (KDE Plasma's, and GNOME's with the
// AppIndicator extension), its menu exported as com.canonical.dbusmenu.
// The item registers with the tray's watcher, and again whenever the
// watcher restarts (the panel, say).
package sni

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"

	"github.com/undefinedopcode/zeropoint/internal/dbusmenu"
)

// Item is what the tray shows.
type Item struct {
	ID       string // the app's: "zerotask"
	Title    string // the app's name
	Text     string // a label beside the icon, where the tray shows one (GNOME's AppIndicator)
	Tooltip  string // under the title in its tooltip
	IconName string // a theme icon, preferred to Pixmaps where the theme has it
	Pixmaps  []Pixmap
	Menu     []dbusmenu.Item
	// Activatable: a click calls Activated; otherwise it opens the menu.
	Activatable bool
}

// Pixmap is an icon image: ARGB, 4 bytes a pixel, in network byte order.
type Pixmap struct {
	W, H int32
	ARGB []byte
}

type toolTip struct {
	Icon    string
	Pixmaps []Pixmap
	Title   string
	Text    string
}

const (
	itemIface    = "org.kde.StatusNotifierItem"
	watcherName  = "org.kde.StatusNotifierWatcher"
	watcherPath  = dbus.ObjectPath("/StatusNotifierWatcher")
	watcherIface = "org.kde.StatusNotifierWatcher"
)

var seq atomic.Int32

// Tray is an exported item.
type Tray struct {
	conn      *dbus.Conn
	name      string // its bus name
	path      dbus.ObjectPath
	register  string // what the watcher's told: the name, or a path
	props     *prop.Properties
	menu      *dbusmenu.Bar
	activated func(token string)

	mu    sync.Mutex
	item  Item
	token string // the xdg-activation token the tray gave for the next Activate

	registered atomic.Bool
	signals    chan *dbus.Signal
	done       chan struct{}
	closeOnce  sync.Once
}

// Export puts it in the tray. chosen is called with the ID of a menu
// item the user chooses, and activated (with the tray's xdg-activation
// token, if it gave one) when the item's clicked: both on D-Bus
// goroutines.
func Export(it Item, chosen func(id string), activated func(token string)) (*Tray, error) {
	conn, err := dbusmenu.Session()
	if err != nil {
		return nil, err
	}
	n := seq.Add(1)
	t := &Tray{conn: conn, activated: activated, item: clone(it), done: make(chan struct{}),
		name: fmt.Sprintf("org.kde.StatusNotifierItem-%d-%d", os.Getpid(), n)}
	// The first at the path a bus name implies; more (rare) at paths of
	// their own, registered as such.
	t.path, t.register = "/StatusNotifierItem", t.name
	if n > 1 {
		t.path = dbus.ObjectPath(fmt.Sprintf("/StatusNotifierItem/%d", n))
		t.register = string(t.path)
	}
	if t.menu, err = dbusmenu.Export(it.Menu, chosen); err != nil {
		return nil, err
	}
	_, menuPath := t.menu.Address()
	if err := conn.Export(methods{t}, t.path, itemIface); err != nil {
		t.menu.Close()
		return nil, err
	}
	pm := prop.Map{itemIface: {}}
	add := func(name string, v any) { pm[itemIface][name] = &prop.Prop{Value: v, Emit: prop.EmitFalse} }
	add("Category", "ApplicationStatus")
	add("Id", it.ID)
	add("Status", "Active")
	add("WindowId", int32(0))
	add("Menu", dbus.ObjectPath(menuPath))
	add("IconThemePath", "")
	add("OverlayIconName", "")
	add("OverlayIconPixmap", []Pixmap{})
	add("AttentionIconName", "")
	add("AttentionIconPixmap", []Pixmap{})
	add("AttentionMovieName", "")
	add("XAyatanaLabelGuide", "")
	for k, v := range shown(it) {
		add(k, v)
	}
	if t.props, err = prop.Export(conn, t.path, pm); err != nil {
		t.unexport()
		return nil, err
	}
	node := &introspect.Node{Name: string(t.path), Interfaces: []introspect.Interface{
		introspect.IntrospectData, prop.IntrospectData,
		{Name: itemIface, Methods: introspect.Methods(methods{t}), Properties: t.props.Introspection(itemIface),
			Signals: []introspect.Signal{
				{Name: "NewTitle"}, {Name: "NewIcon"}, {Name: "NewAttentionIcon"}, {Name: "NewOverlayIcon"},
				{Name: "NewToolTip"}, {Name: "NewMenu"},
				{Name: "NewStatus", Args: []introspect.Arg{{Name: "status", Type: "s"}}},
				{Name: "XAyatanaNewLabel", Args: []introspect.Arg{{Name: "label", Type: "s"}, {Name: "guide", Type: "s"}}},
			}},
	}}
	conn.Export(introspect.NewIntrospectable(node), t.path, "org.freedesktop.DBus.Introspectable")
	if reply, err := conn.RequestName(t.name, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.unexport()
		if err == nil {
			err = fmt.Errorf("sni: %s is taken", t.name)
		}
		return nil, err
	}
	// Register now, and whenever a watcher (re)appears.
	if err := conn.AddMatchSignal(dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, watcherName)); err == nil {
		t.signals = make(chan *dbus.Signal, 8)
		conn.Signal(t.signals)
		go t.watch()
	}
	t.registerNow()
	return t, nil
}

// shown are the properties that follow the item, by name.
func shown(it Item) map[string]any {
	pix := it.Pixmaps
	if pix == nil {
		pix = []Pixmap{}
	}
	return map[string]any{
		"Title":         it.Title,
		"IconName":      it.IconName,
		"IconPixmap":    pix,
		"ToolTip":       toolTip{Icon: it.IconName, Pixmaps: pix, Title: it.Title, Text: it.Tooltip},
		"ItemIsMenu":    !it.Activatable,
		"XAyatanaLabel": it.Text,
	}
}

// signalsFor are the New* signals that tell the tray a property changed.
var signalsFor = map[string]string{
	"Title": "NewTitle", "IconName": "NewIcon", "IconPixmap": "NewIcon", "ToolTip": "NewToolTip",
}

func (t *Tray) registerNow() {
	err := t.conn.Object(watcherName, watcherPath).Call(watcherIface+".RegisterStatusNotifierItem", 0, t.register).Err
	t.registered.Store(err == nil)
}

func (t *Tray) watch() {
	for {
		select {
		case <-t.done:
			return
		case s, ok := <-t.signals:
			if !ok {
				return
			}
			if s.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(s.Body) != 3 {
				continue
			}
			if name, _ := s.Body[0].(string); name != watcherName {
				continue
			}
			if owner, _ := s.Body[2].(string); owner != "" {
				t.registerNow()
			} else {
				t.registered.Store(false)
			}
		}
	}
}

// Registered says whether a tray's watcher took the item.
func (t *Tray) Registered() bool { return t.registered.Load() }

// Service is the item's bus name and object path.
func (t *Tray) Service() (name string, path string) { return t.name, string(t.path) }

// Set changes what the tray shows; it's told only of what changed.
func (t *Tray) Set(it Item) {
	t.mu.Lock()
	old := t.item
	t.item = clone(it)
	t.mu.Unlock()
	if !reflect.DeepEqual(old.Menu, it.Menu) {
		t.menu.Set(it.Menu)
	}
	was, now := shown(old), shown(it)
	var emit []string
	for k, v := range now {
		if reflect.DeepEqual(was[k], v) {
			continue
		}
		t.props.SetMust(itemIface, k, v)
		switch {
		case k == "XAyatanaLabel":
			t.conn.Emit(t.path, itemIface+".XAyatanaNewLabel", it.Text, "")
		case signalsFor[k] != "" && !slices.Contains(emit, signalsFor[k]):
			emit = append(emit, signalsFor[k])
		}
	}
	slices.Sort(emit)
	for _, sig := range emit {
		t.conn.Emit(t.path, itemIface+"."+sig)
	}
}

// Close takes the item out of the tray.
func (t *Tray) Close() {
	t.closeOnce.Do(func() {
		close(t.done)
		if t.signals != nil {
			t.conn.RemoveSignal(t.signals)
		}
		t.conn.ReleaseName(t.name)
		t.unexport()
	})
}

func (t *Tray) unexport() {
	for _, iface := range []string{itemIface, "org.freedesktop.DBus.Properties", "org.freedesktop.DBus.Introspectable"} {
		t.conn.Export(nil, t.path, iface)
	}
	t.menu.Close()
}

// clone is it, sharing nothing with the caller's.
func clone(it Item) Item {
	it.Menu = cloneMenu(it.Menu)
	it.Pixmaps = slices.Clone(it.Pixmaps)
	return it
}

func cloneMenu(items []dbusmenu.Item) []dbusmenu.Item {
	if items == nil {
		return nil
	}
	out := make([]dbusmenu.Item, len(items))
	for i, it := range items {
		it.Items = cloneMenu(it.Items)
		out[i] = it
	}
	return out
}

// The org.kde.StatusNotifierItem methods, on a type of their own so
// Tray's aren't exported to the bus.
type methods struct{ t *Tray }

func (m methods) Activate(x, y int32) *dbus.Error {
	t := m.t
	t.mu.Lock()
	ok, token := t.item.Activatable, t.token
	t.token = ""
	t.mu.Unlock()
	if ok && t.activated != nil {
		t.activated(token)
	}
	return nil
}

// SecondaryActivate (a middle click) activates it too.
func (m methods) SecondaryActivate(x, y int32) *dbus.Error { return m.Activate(x, y) }

// ContextMenu: trays show the exported menu themselves.
func (m methods) ContextMenu(x, y int32) *dbus.Error { return nil }

func (m methods) Scroll(delta int32, orientation string) *dbus.Error { return nil }

// ProvideXdgActivationToken is Plasma's, before an Activate: the token
// that lets the app raise its window on Wayland.
func (m methods) ProvideXdgActivationToken(token string) *dbus.Error {
	m.t.mu.Lock()
	m.t.token = token
	m.t.mu.Unlock()
	return nil
}
