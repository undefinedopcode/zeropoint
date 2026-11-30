// Package dbusmenu exports a menu bar over D-Bus as
// com.canonical.dbusmenu, as Qt and GTK apps export theirs, for a
// desktop's global menu (KDE Plasma's panel). The window says where it
// is; zeropoint's Window.SetGlobalMenu does both.
package dbusmenu

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

// Item is a menu bar's menu, or an item in one.
type Item struct {
	ID        string // reported when chosen; a menu needs none
	Label     string // "&File": & marks the mnemonic ("&&" is an ampersand)
	Shortcut  string // shown beside it: "Ctrl+Shift+T"
	Icon      string // an icon theme name
	Disabled  bool   // shown, but can't be chosen
	Check     Check  // a checkbox or radio item
	Checked   bool   // and whether it's on
	Separator bool   // a line between groups (nothing else is used)
	Items     []Item // a submenu (or, at the top, a menu's items)
}

// Check is how a menu item shows being on.
type Check uint8

const (
	CheckNone Check = iota
	CheckBox
	CheckRadio
)

// Bar is an exported menu bar.
type Bar struct {
	conn      *dbus.Conn
	path      dbus.ObjectPath
	activated func(id string)

	mu    sync.Mutex
	items []Item
	rev   uint32
	nodes map[int32]*menuNode // by D-Bus ID; 0 is the root
	ids   map[string]int32    // an item's key → its D-Bus ID, kept across updates
	next  int32
}

type menuNode struct {
	item     Item
	children []int32
}

const menuIface = "com.canonical.dbusmenu"

var (
	busOnce sync.Once
	bus     *dbus.Conn
	busErr  error
)

// session is the session bus, connected once, shared by the menu bars.
func session() (*dbus.Conn, error) {
	busOnce.Do(func() {
		bus, busErr = dbus.SessionBusPrivate()
		if busErr == nil {
			if busErr = bus.Auth(nil); busErr == nil {
				busErr = bus.Hello()
			}
		}
	})
	return bus, busErr
}

var menuSeq atomic.Int32

// Export exports items on the session bus; activated is called
// (on a D-Bus goroutine) with the ID of an item the user chooses.
func Export(items []Item, activated func(id string)) (*Bar, error) {
	conn, err := session()
	if err != nil {
		return nil, err
	}
	m := &Bar{conn: conn, activated: activated, ids: map[string]int32{},
		path: dbus.ObjectPath(fmt.Sprintf("/MenuBar/%d", menuSeq.Add(1)))}
	m.build(items)
	if err := conn.Export(dbusMenu{m}, m.path, menuIface); err != nil {
		return nil, err
	}
	props, err := prop.Export(conn, m.path, prop.Map{menuIface: {
		"Version":       {Value: uint32(3)},
		"TextDirection": {Value: "ltr"},
		"Status":        {Value: "normal"},
		"IconThemePath": {Value: []string{}},
	}})
	if err != nil {
		conn.Export(nil, m.path, menuIface)
		return nil, err
	}
	node := &introspect.Node{Name: string(m.path), Interfaces: []introspect.Interface{
		introspect.IntrospectData, prop.IntrospectData,
		{Name: menuIface, Methods: introspect.Methods(dbusMenu{m}), Properties: props.Introspection(menuIface),
			Signals: []introspect.Signal{
				{Name: "ItemsPropertiesUpdated", Args: []introspect.Arg{{Name: "updatedProps", Type: "a(ia{sv})"}, {Name: "removedProps", Type: "a(ias)"}}},
				{Name: "LayoutUpdated", Args: []introspect.Arg{{Name: "revision", Type: "u"}, {Name: "parent", Type: "i"}}},
				{Name: "ItemActivationRequested", Args: []introspect.Arg{{Name: "id", Type: "i"}, {Name: "timestamp", Type: "u"}}},
			}},
	}}
	conn.Export(introspect.NewIntrospectable(node), m.path, "org.freedesktop.DBus.Introspectable")
	return m, nil
}

// Address is where the menu bar is: the connection's bus name and the
// object's path.
func (m *Bar) Address() (service, path string) {
	if names := m.conn.Names(); len(names) > 0 {
		service = names[0]
	}
	return service, string(m.path)
}

// Set replaces the menus; the desktop is told only if they changed.
func (m *Bar) Set(items []Item) {
	m.mu.Lock()
	if reflect.DeepEqual(items, m.items) {
		m.mu.Unlock()
		return
	}
	m.build(items)
	rev := m.rev
	m.mu.Unlock()
	m.conn.Emit(m.path, menuIface+".LayoutUpdated", rev, int32(0))
}

// Close stops exporting the menu bar.
func (m *Bar) Close() {
	for _, iface := range []string{menuIface, "org.freedesktop.DBus.Properties", "org.freedesktop.DBus.Introspectable"} {
		m.conn.Export(nil, m.path, iface)
	}
}

// build numbers items' nodes (m.mu held, or not yet shared), an item
// keeping its number while its key does.
func (m *Bar) build(items []Item) {
	m.items = cloneItems(items)
	m.rev++
	m.nodes = map[int32]*menuNode{}
	var add func(items []Item, path string) []int32
	add = func(items []Item, path string) []int32 {
		var ids []int32
		for i, it := range items {
			key := it.ID
			if key == "" {
				key = fmt.Sprintf("%s/%d:%s", path, i, it.Label)
			}
			id, ok := m.ids[key]
			if !ok {
				m.next++
				id = m.next
				m.ids[key] = id
			}
			if m.nodes[id] != nil { // two items with one ID: number the second apart
				m.next++
				id = m.next
			}
			n := &menuNode{item: it}
			m.nodes[id] = n
			n.children = add(it.Items, key)
			ids = append(ids, id)
		}
		return ids
	}
	m.nodes[0] = &menuNode{children: add(m.items, "")}
	m.nodes[0].item.Items = m.items
}

func cloneItems(items []Item) []Item {
	if items == nil {
		return nil
	}
	out := make([]Item, len(items))
	for i, it := range items {
		it.Items = cloneItems(it.Items)
		out[i] = it
	}
	return out
}

// props are an item's dbusmenu properties (those in names, or all).
func (m *Bar) props(id int32, names []string) map[string]dbus.Variant {
	n := m.nodes[id]
	p := map[string]dbus.Variant{}
	if n == nil {
		return p
	}
	it := n.item
	switch {
	case id == 0:
		p["children-display"] = dbus.MakeVariant("submenu")
	case it.Separator:
		p["type"] = dbus.MakeVariant("separator")
	default:
		p["label"] = dbus.MakeVariant(mnemonic(it.Label))
		if it.Disabled {
			p["enabled"] = dbus.MakeVariant(false)
		}
		if it.Icon != "" {
			p["icon-name"] = dbus.MakeVariant(it.Icon)
		}
		if len(it.Items) > 0 {
			p["children-display"] = dbus.MakeVariant("submenu")
		}
		if it.Check != CheckNone {
			p["toggle-type"] = dbus.MakeVariant(map[Check]string{CheckBox: "checkmark", CheckRadio: "radio"}[it.Check])
			state := int32(0)
			if it.Checked {
				state = 1
			}
			p["toggle-state"] = dbus.MakeVariant(state)
		}
		if sc := shortcut(it.Shortcut); sc != nil {
			p["shortcut"] = dbus.MakeVariant(sc)
		}
	}
	if len(names) > 0 {
		for k := range p {
			if !contains(names, k) {
				delete(p, k)
			}
		}
	}
	return p
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// mnemonic turns Qt's & into dbusmenu's _ (escaping underscores).
func mnemonic(label string) string {
	var b strings.Builder
	for i := 0; i < len(label); i++ {
		switch c := label[i]; {
		case c == '_':
			b.WriteString("__")
		case c == '&' && i+1 < len(label) && label[i+1] == '&':
			b.WriteByte('&')
			i++
		case c == '&':
			b.WriteByte('_')
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// shortcut is "Ctrl+Shift+T" as dbusmenu has it: [["Control","Shift","T"]].
// Several, comma-separated, are several.
func shortcut(s string) [][]string {
	var out [][]string
	for _, one := range strings.Split(s, ",") {
		one = strings.TrimSpace(one)
		if one == "" {
			continue
		}
		var keys []string
		for _, k := range strings.SplitAfter(one, "+") {
			k = strings.TrimSuffix(k, "+")
			if k == "" { // "Ctrl++": the plus key
				k = "+"
			}
			if k == "Ctrl" {
				k = "Control"
			}
			keys = append(keys, k)
		}
		out = append(out, keys)
	}
	return out
}

// menuLayout is dbusmenu's (ia{sv}av).
type menuLayout struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

func (m *Bar) layout(id int32, depth int32, names []string) menuLayout {
	l := menuLayout{ID: id, Props: m.props(id, names), Children: []dbus.Variant{}}
	if n := m.nodes[id]; n != nil && depth != 0 {
		for _, c := range n.children {
			l.Children = append(l.Children, dbus.MakeVariant(m.layout(c, depth-1, names)))
		}
	}
	return l
}

// The com.canonical.dbusmenu methods, on a type of their own so the
// menu bar's other methods aren't exported to the bus.
type dbusMenu struct{ m *Bar }

func (d dbusMenu) GetLayout(parent int32, depth int32, names []string) (uint32, menuLayout, *dbus.Error) {
	m := d.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nodes[parent] == nil {
		return 0, menuLayout{}, dbus.MakeFailedError(fmt.Errorf("no menu item %d", parent))
	}
	return m.rev, m.layout(parent, depth, names), nil
}

type menuItemProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

func (d dbusMenu) GetGroupProperties(ids []int32, names []string) ([]menuItemProps, *dbus.Error) {
	m := d.m
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []menuItemProps{}
	for _, id := range ids {
		if m.nodes[id] != nil {
			out = append(out, menuItemProps{id, m.props(id, names)})
		}
	}
	return out, nil
}

func (d dbusMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	m := d.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.props(id, nil)[name]; ok {
		return v, nil
	}
	return dbus.MakeVariant(""), dbus.MakeFailedError(fmt.Errorf("menu item %d has no %q", id, name))
}

func (d dbusMenu) Event(id int32, event string, data dbus.Variant, timestamp uint32) *dbus.Error {
	m := d.m
	if event != "clicked" {
		return nil
	}
	m.mu.Lock()
	n := m.nodes[id]
	m.mu.Unlock()
	if n == nil {
		return dbus.MakeFailedError(fmt.Errorf("no menu item %d", id))
	}
	if n.item.ID != "" && !n.item.Disabled && m.activated != nil {
		m.activated(n.item.ID)
	}
	return nil
}

type menuEvent struct {
	ID        int32
	Event     string
	Data      dbus.Variant
	Timestamp uint32
}

func (d dbusMenu) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	bad := []int32{}
	for _, e := range events {
		if err := d.Event(e.ID, e.Event, e.Data, e.Timestamp); err != nil {
			bad = append(bad, e.ID)
		}
	}
	return bad, nil
}

func (d dbusMenu) AboutToShow(id int32) (bool, *dbus.Error) { return false, nil }

func (d dbusMenu) AboutToShowGroup(ids []int32) ([]int32, []int32, *dbus.Error) {
	return []int32{}, []int32{}, nil
}
