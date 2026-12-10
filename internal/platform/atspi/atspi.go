// Package atspi shows an app's windows to Linux's assistive technology
// (Orca, and the other AT-SPI clients) over D-Bus, as GTK and Qt apps do.
//
// The app joins the accessibility bus (org.a11y.Bus on the session bus
// gives its address) and embeds itself in the registry. It answers for
// its elements there: the application at the root, a frame for each
// window, and in each the elements the toolkit described last (Win.Set),
// as objects under /org/a11y/atspi/accessible. Clients' requests (press,
// focus, set a value) come back through the Bridge's act function; what
// changes between descriptions is announced as AT-SPI's events.
//
// Bus calls arrive on godbus's goroutines: the descriptions they read are
// swapped whole under a lock.
package atspi

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/godbus/dbus/v5"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

const (
	base     = "/org/a11y/atspi/accessible"
	rootPath = base + "/root"
	nullPath = "/org/a11y/atspi/null"

	ifAccessible = "org.a11y.atspi.Accessible"
	ifApp        = "org.a11y.atspi.Application"
	ifComponent  = "org.a11y.atspi.Component"
	ifAction     = "org.a11y.atspi.Action"
	ifValue      = "org.a11y.atspi.Value"
	ifText       = "org.a11y.atspi.Text"
	ifEditable   = "org.a11y.atspi.EditableText"
	ifProps      = "org.freedesktop.DBus.Properties"
	ifCache      = "org.a11y.atspi.Cache"
	evObject     = "org.a11y.atspi.Event.Object"
	evWindow     = "org.a11y.atspi.Event.Window"
)

// Ref is an object on the bus: (so), as AT-SPI passes them.
type Ref struct {
	Name string
	Path dbus.ObjectPath
}

// Bridge is the app's place on the accessibility bus.
type Bridge struct {
	conn    *dbus.Conn
	name    string // our unique name on the bus
	appName string
	act     func(w *Win, e platform.A11yActionEvent)
	parent  Ref // the registry's root, which embeds us
	id      int32
	// on: something wants descriptions (a screen reader is running, or
	// a client asked us something).
	on atomic.Bool

	mu     sync.RWMutex
	wins   []*Win
	nextID int
}

// Win is a window's frame, and the elements in it.
type Win struct {
	b      *Bridge
	id     int
	path   dbus.ObjectPath
	title  string
	active bool
	nodes  []platform.A11yNode
	byID   map[uint32]int // index in nodes
	kids   [][]int        // each node's children (indexes); the frame's last
	focus  uint32
	closed bool
}

// Open joins the session's accessibility bus as appName, in the
// background: until that's done, or if there's none, the bridge is quiet.
// act gets clients' requests, on bus goroutines.
func Open(appName string, act func(w *Win, e platform.A11yActionEvent)) *Bridge {
	b := &Bridge{appName: appName, act: act}
	go func() {
		if err := b.join(); err != nil && os.Getenv("ZEROPOINT_A11Y_DEBUG") != "" {
			fmt.Fprintln(os.Stderr, "zeropoint: accessibility:", err)
		}
	}()
	return b
}

// join finds the accessibility bus and joins it.
func (b *Bridge) join() error {
	sess, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	bus := sess.Object("org.a11y.Bus", "/org/a11y/bus")
	var addr string
	if err := bus.Call("org.a11y.Bus.GetAddress", 0).Store(&addr); err != nil {
		sess.Close()
		return err
	}
	// Whether a screen reader (or anything) has turned accessibility on,
	// now and as it changes.
	enabled := func() bool {
		for _, p := range []string{"org.a11y.Status.IsEnabled", "org.a11y.Status.ScreenReaderEnabled"} {
			if v, err := bus.GetProperty(p); err == nil {
				if on, _ := v.Value().(bool); on {
					return true
				}
			}
		}
		return false
	}
	if err := sess.AddMatchSignal(dbus.WithMatchObjectPath("/org/a11y/bus"),
		dbus.WithMatchInterface(ifProps), dbus.WithMatchMember("PropertiesChanged")); err == nil {
		ch := make(chan *dbus.Signal, 8)
		sess.Signal(ch)
		go func() {
			for range ch {
				if enabled() {
					b.enable()
				}
			}
		}()
	}
	if err := b.connect(addr, true); err != nil {
		sess.Close()
		return err
	}
	if enabled() {
		b.enable()
	}
	return nil
}

// OpenAt joins the accessibility bus at addr (with no registry to embed
// in: for tests), wanting descriptions from the start.
func OpenAt(addr, appName string, act func(w *Win, e platform.A11yActionEvent)) (*Bridge, error) {
	b := &Bridge{appName: appName, act: act}
	if err := b.connect(addr, false); err != nil {
		return nil, err
	}
	b.on.Store(true)
	return b, nil
}

func (b *Bridge) connect(addr string, embed bool) error {
	conn, err := dbus.Dial(addr)
	if err != nil {
		return err
	}
	if err := conn.Auth(nil); err != nil {
		conn.Close()
		return err
	}
	if err := conn.Hello(); err != nil {
		conn.Close()
		return err
	}
	b.conn = conn
	b.name = conn.Names()[0]
	b.parent = Ref{"", nullPath}
	o := object{b}
	for iface, v := range map[string]any{
		ifAccessible: accessible{o}, ifApp: application{o}, ifComponent: component{o}, ifAction: action{o},
		ifText: text{o}, ifEditable: editable{o}, ifProps: properties{o},
	} {
		if err := conn.ExportSubtree(v, base, iface); err != nil {
			conn.Close()
			return err
		}
	}
	// libatspi asks for everything at once here; it's told nothing, and
	// asks each object instead.
	if err := conn.Export(cache{o}, "/org/a11y/atspi/cache", ifCache); err != nil {
		conn.Close()
		return err
	}
	if embed {
		var parent Ref
		reg := conn.Object("org.a11y.atspi.Registry", rootPath)
		if err := reg.Call("org.a11y.atspi.Socket.Embed", 0, Ref{b.name, rootPath}).Store(&parent); err != nil {
			conn.Close()
			return fmt.Errorf("embedding in the registry: %w", err)
		}
		b.mu.Lock()
		b.parent = parent
		b.mu.Unlock()
	}
	return nil
}

// enable starts the descriptions: each window is asked for its own.
func (b *Bridge) enable() {
	if b.on.Swap(true) {
		return
	}
	b.mu.RLock()
	wins := append([]*Win(nil), b.wins...)
	b.mu.RUnlock()
	for _, w := range wins {
		b.act(w, platform.A11yActionEvent{Action: platform.A11yRefresh})
	}
}

// Close leaves the bus.
func (b *Bridge) Close() {
	if b.conn != nil {
		b.conn.Close()
	}
}

// NewWindow adds a window's frame.
func (b *Bridge) NewWindow(title string) *Win {
	b.mu.Lock()
	b.nextID++
	w := &Win{b: b, id: b.nextID, title: title, byID: map[uint32]int{}, kids: [][]int{nil}}
	w.path = dbus.ObjectPath(fmt.Sprintf("%s/w%d", base, w.id))
	b.wins = append(b.wins, w)
	i := len(b.wins) - 1
	b.mu.Unlock()
	b.emit(rootPath, evObject+".ChildrenChanged", "add", int32(i), 0, dbus.MakeVariant(b.ref(w.path)))
	return w
}

// Wanted reports whether anything wants the window's elements.
func (w *Win) Wanted() bool { return w.b.conn != nil && w.b.on.Load() }

// SetTitle names the window's frame.
func (w *Win) SetTitle(title string) {
	b := w.b
	b.mu.Lock()
	same := w.title == title
	w.title = title
	b.mu.Unlock()
	if !same {
		b.emit(w.path, evObject+".PropertyChange", "accessible-name", 0, 0, dbus.MakeVariant(title))
	}
}

// SetActive says whether the window has the keyboard.
func (w *Win) SetActive(on bool) {
	b := w.b
	b.mu.Lock()
	same := w.active == on
	w.active = on
	b.mu.Unlock()
	if same {
		return
	}
	b.emit(w.path, evObject+".StateChanged", "active", bint(on), 0, dbus.MakeVariant(int32(0)))
	if on {
		b.emit(w.path, evWindow+".Activate", "", 0, 0, dbus.MakeVariant(w.title))
	} else {
		b.emit(w.path, evWindow+".Deactivate", "", 0, 0, dbus.MakeVariant(w.title))
	}
}

// Close removes the window's frame.
func (w *Win) Close() {
	b := w.b
	b.mu.Lock()
	i := -1
	for k, o := range b.wins {
		if o == w {
			i = k
		}
	}
	if i >= 0 {
		b.wins = append(b.wins[:i], b.wins[i+1:]...)
	}
	w.closed = true
	b.mu.Unlock()
	if i >= 0 {
		b.emit(rootPath, evObject+".ChildrenChanged", "remove", int32(i), 0, dbus.MakeVariant(b.ref(w.path)))
	}
}

func (b *Bridge) ref(p dbus.ObjectPath) Ref { return Ref{b.name, p} }

func (w *Win) nodePath(id uint32) dbus.ObjectPath {
	return dbus.ObjectPath(fmt.Sprintf("%s/w%dn%d", base, w.id, id))
}

func bint(on bool) int32 {
	if on {
		return 1
	}
	return 0
}

// emit sends an event, if anything's listening.
func (b *Bridge) emit(path dbus.ObjectPath, name, minor string, d1, d2 int32, v dbus.Variant) {
	if b.conn == nil || !b.on.Load() {
		return
	}
	b.conn.Emit(path, name, minor, d1, d2, v, map[string]dbus.Variant{})
}

// Set replaces the window's elements (as platform.AccessibleWindow's
// SetA11y), announcing what changed.
func (w *Win) Set(nodes []platform.A11yNode, focus uint32) {
	b := w.b
	byID := make(map[uint32]int, len(nodes))
	kids := make([][]int, len(nodes)+1)
	for i, n := range nodes {
		byID[n.ID] = i
		p := n.Parent
		if p < 0 || p >= i {
			p = len(nodes)
		}
		kids[p] = append(kids[p], i)
	}
	b.mu.Lock()
	old, oldByID, oldFocus := w.nodes, w.byID, w.focus
	w.nodes, w.byID, w.kids, w.focus = nodes, byID, kids, focus
	b.mu.Unlock()
	if !w.Wanted() {
		return
	}

	parentOf := func(ns []platform.A11yNode, i int) uint32 {
		if p := ns[i].Parent; p >= 0 && p < i {
			return ns[p].ID
		}
		return 0
	}
	pathOf := func(id uint32) dbus.ObjectPath {
		if id == 0 {
			return w.path
		}
		return w.nodePath(id)
	}
	indexIn := func(i int) int32 {
		p := nodes[i].Parent
		if p < 0 || p >= i {
			p = len(nodes)
		}
		for k, c := range kids[p] {
			if c == i {
				return int32(k)
			}
		}
		return -1
	}
	// Gone: the top of each subtree that left.
	for i, o := range old {
		if _, ok := byID[o.ID]; ok {
			continue
		}
		b.emit(w.nodePath(o.ID), evObject+".StateChanged", "defunct", 1, 0, dbus.MakeVariant(int32(0)))
		p := parentOf(old, i)
		if _, kept := byID[p]; p == 0 || kept {
			b.emit(pathOf(p), evObject+".ChildrenChanged", "remove", -1, 0, dbus.MakeVariant(b.ref(w.nodePath(o.ID))))
		}
	}
	for i, n := range nodes {
		path := w.nodePath(n.ID)
		oi, had := oldByID[n.ID]
		p := parentOf(nodes, i)
		if !had || parentOf(old, oi) != p {
			// New here: announced at the top of what's new.
			if _, parentHad := oldByID[p]; p == 0 || parentHad {
				b.emit(pathOf(p), evObject+".ChildrenChanged", "add", indexIn(i), 0, dbus.MakeVariant(b.ref(path)))
			}
			continue
		}
		o := old[oi]
		for _, s := range []struct {
			bit  uint32
			name string
		}{
			{platform.A11yChecked, "checked"}, {platform.A11ySelected, "selected"},
			{platform.A11yExpanded, "expanded"}, {platform.A11yDisabled, "enabled"},
		} {
			if (o.State^n.State)&s.bit != 0 {
				on := n.State&s.bit != 0
				if s.bit == platform.A11yDisabled {
					on = !on
					b.emit(path, evObject+".StateChanged", "sensitive", bint(on), 0, dbus.MakeVariant(int32(0)))
				}
				b.emit(path, evObject+".StateChanged", s.name, bint(on), 0, dbus.MakeVariant(int32(0)))
			}
		}
		if o.Label != n.Label {
			b.emit(path, evObject+".PropertyChange", "accessible-name", 0, 0, dbus.MakeVariant(n.Label))
		}
		if o.Desc != n.Desc {
			b.emit(path, evObject+".PropertyChange", "accessible-description", 0, 0, dbus.MakeVariant(n.Desc))
		}
		if n.HasNum && o.Num != n.Num {
			b.emit(path, evObject+".PropertyChange", "accessible-value", 0, 0, dbus.MakeVariant(n.Num))
		}
		if hasText(&n) {
			if o.Value != n.Value {
				ot, nt := []rune(textOf(o)), []rune(textOf(n))
				pre := 0
				for pre < len(ot) && pre < len(nt) && ot[pre] == nt[pre] {
					pre++
				}
				suf := 0
				for suf < len(ot)-pre && suf < len(nt)-pre && ot[len(ot)-1-suf] == nt[len(nt)-1-suf] {
					suf++
				}
				if gone := ot[pre : len(ot)-suf]; len(gone) > 0 {
					b.emit(path, evObject+".TextChanged", "delete", int32(pre), int32(len(gone)), dbus.MakeVariant(string(gone)))
				}
				if added := nt[pre : len(nt)-suf]; len(added) > 0 {
					b.emit(path, evObject+".TextChanged", "insert", int32(pre), int32(len(added)), dbus.MakeVariant(string(added)))
				}
			}
			if c := caretOf(n); c != caretOf(o) || o.Value != n.Value {
				b.emit(path, evObject+".TextCaretMoved", "", int32(c), 0, dbus.MakeVariant(""))
			}
		}
		if n.Role == platform.A11yStatus && n.Value != o.Value && n.Value != "" {
			b.emit(path, evObject+".Announcement", "", 1, 0, dbus.MakeVariant(n.Value))
		}
	}
	if focus != oldFocus {
		if _, ok := byID[oldFocus]; ok && oldFocus != 0 {
			b.emit(w.nodePath(oldFocus), evObject+".StateChanged", "focused", 0, 0, dbus.MakeVariant(int32(0)))
		}
		if focus != 0 {
			b.emit(w.nodePath(focus), evObject+".StateChanged", "focused", 1, 0, dbus.MakeVariant(int32(0)))
		}
	}
}

// ------------------------------------------------------------ the objects --

// object answers for every path under base: which one is in the message.
type object struct{ b *Bridge }

// target is what a path names: the application (w nil), a window's
// frame (n < 0) or one of its elements.
type target struct {
	b *Bridge
	w *Win
	n int
}

var errUnknown = dbus.NewError("org.freedesktop.DBus.Error.UnknownObject", []any{"no such object"})

// at resolves the message's path, under the read lock (the caller
// unlocks).
func (o object) at(m dbus.Message) (target, *dbus.Error) {
	b := o.b
	if !b.on.Load() {
		go b.enable() // a client is asking: describe the windows
	}
	b.mu.RLock()
	p, _ := m.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)
	s := strings.TrimPrefix(string(p), base+"/")
	if s == "root" {
		return target{b: b}, nil
	}
	if !strings.HasPrefix(s, "w") {
		b.mu.RUnlock()
		return target{}, errUnknown
	}
	s = s[1:]
	ws, ns, hasNode := strings.Cut(s, "n")
	wid, err := strconv.Atoi(ws)
	if err != nil {
		b.mu.RUnlock()
		return target{}, errUnknown
	}
	for _, w := range b.wins {
		if w.id != wid {
			continue
		}
		if !hasNode {
			return target{b: b, w: w, n: -1}, nil
		}
		id, err := strconv.ParseUint(ns, 10, 32)
		if i, ok := w.byID[uint32(id)]; err == nil && ok {
			return target{b: b, w: w, n: i}, nil
		}
	}
	b.mu.RUnlock()
	return target{}, errUnknown
}

func (t target) done() { t.b.mu.RUnlock() }

func (t target) node() *platform.A11yNode {
	if t.w == nil || t.n < 0 {
		return nil
	}
	return &t.w.nodes[t.n]
}

func (t target) path() dbus.ObjectPath {
	switch {
	case t.w == nil:
		return rootPath
	case t.n < 0:
		return t.w.path
	}
	return t.w.nodePath(t.w.nodes[t.n].ID)
}

func (t target) ref() Ref { return t.b.ref(t.path()) }

// children are the target's children.
func (t target) children() []target {
	var out []target
	switch {
	case t.w == nil:
		for _, w := range t.b.wins {
			out = append(out, target{b: t.b, w: w, n: -1})
		}
	default:
		k := len(t.w.nodes)
		if t.n >= 0 {
			k = t.n
		}
		if k < len(t.w.kids) {
			for _, i := range t.w.kids[k] {
				out = append(out, target{b: t.b, w: t.w, n: i})
			}
		}
	}
	return out
}

func (t target) parent() target {
	switch {
	case t.w == nil:
		return target{b: t.b, n: -2}
	case t.n < 0:
		return target{b: t.b}
	}
	if p := t.w.nodes[t.n].Parent; p >= 0 && p < t.n {
		return target{b: t.b, w: t.w, n: p}
	}
	return target{b: t.b, w: t.w, n: -1}
}

func (t target) parentRef() Ref {
	if t.w == nil {
		return t.b.parent
	}
	return t.parent().ref()
}

func (t target) indexInParent() int32 {
	if t.w == nil {
		return -1
	}
	for i, k := range t.parent().children() {
		if k.w == t.w && k.n == t.n {
			return int32(i)
		}
	}
	return -1
}

func (t target) name() string {
	switch {
	case t.w == nil:
		return t.b.appName
	case t.n < 0:
		return t.w.title
	}
	return t.w.nodes[t.n].Label
}

func (t target) desc() string {
	if n := t.node(); n != nil {
		return n.Desc
	}
	return ""
}

// act passes a request to the toolkit.
func (t target) act(a platform.A11yAction, value string, num float64) bool {
	n := t.node()
	if n == nil || t.b.act == nil {
		return false
	}
	t.b.act(t.w, platform.A11yActionEvent{ID: n.ID, Action: a, Value: value, Num: num})
	return true
}
