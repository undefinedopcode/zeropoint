package zeropoint

import (
	"errors"
	"slices"
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/portal"
)

// Global shortcuts are keys that reach the app while another has the
// keyboard: a quick-capture key, say. On Linux the desktop binds them
// through xdg-desktop-portal: it asks the user to confirm them the first
// time (KDE Plasma shows a dialog), may bind other keys, and lets the
// user change them in its settings. On macOS they're hot keys, bound as
// asked unless another app has them.

// GlobalShortcut is a global shortcut: wanted (Keys as the app would
// like them, "Ctrl+Alt+Space", with Ctrl as Command on macOS, as for
// menus), or bound (Keys as the desktop shows the ones it bound).
type GlobalShortcut struct {
	ID, Description, Keys string
}

// GlobalShortcutOptions are an app's global shortcuts.
type GlobalShortcutOptions struct {
	// AppID is the app's desktop file name ("zerotask"), which the portal
	// keeps the user's choices by.
	AppID     string
	Shortcuts []GlobalShortcut
	// Pressed is called with a shortcut's ID when it's pressed, and a
	// token for Window.Activate (where the desktop gave one). Bound is
	// called with the shortcuts bound once the desktop has said, and
	// again whenever the user changes them; err is why some or all
	// weren't. Both are called on goroutines of their own.
	Pressed func(id, token string)
	Bound   func(bound []GlobalShortcut, err error)
}

// GlobalShortcuts are an app's global shortcuts, bound.
type GlobalShortcuts struct {
	app  *App
	opts GlobalShortcutOptions

	mu     sync.Mutex
	closed bool
	sess   *portal.Session
	keys   []int // macOS's hot keys
}

// ErrShortcutTaken is a global shortcut another app has (or keys the
// platform doesn't know).
var ErrShortcutTaken = errors.New("zeropoint: global shortcut taken")

var (
	hotkeyMu   sync.Mutex
	hotkeyNext int
)

// BindGlobalShortcuts binds o's shortcuts; safe from any goroutine.
// Bound says what came of it.
func (a *App) BindGlobalShortcuts(o GlobalShortcutOptions) *GlobalShortcuts {
	g := &GlobalShortcuts{app: a, opts: o}
	if hk, ok := a.sys.(platform.HotKeys); ok {
		a.Post(func() { g.bindHotKeys(hk) })
		return g
	}
	go g.bindPortal()
	return g
}

func (g *GlobalShortcuts) pressed(id, token string) {
	g.mu.Lock()
	closed := g.closed
	g.mu.Unlock()
	if !closed && g.opts.Pressed != nil {
		g.opts.Pressed(id, token)
	}
}

func (g *GlobalShortcuts) bound(b []GlobalShortcut, err error) {
	g.mu.Lock()
	closed := g.closed
	g.mu.Unlock()
	if !closed && g.opts.Bound != nil {
		g.opts.Bound(b, err)
	}
}

// bindHotKeys binds them as macOS's hot keys (on the event loop).
func (g *GlobalShortcuts) bindHotKeys(hk platform.HotKeys) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	var bound []GlobalShortcut
	var err error
	for _, sc := range g.opts.Shortcuts {
		hotkeyMu.Lock()
		hotkeyNext++
		n := hotkeyNext
		hotkeyMu.Unlock()
		id := sc.ID
		if !hk.RegisterHotKey(n, sc.Keys, func() { g.pressed(id, "") }) {
			err = ErrShortcutTaken
			continue
		}
		g.keys = append(g.keys, n)
		bound = append(bound, GlobalShortcut{ID: sc.ID, Description: sc.Description, Keys: macChord(sc.Keys)})
	}
	go g.bound(bound, err)
}

// bindPortal binds them through the desktop's portal: those it has
// already (the user chose them on an earlier run) as they are, else
// asking for them all.
func (g *GlobalShortcuts) bindPortal() {
	sess, err := portal.Open(g.opts.AppID, g.pressed, func(b []portal.Shortcut) { g.bound(fromPortal(b), nil) })
	if err != nil {
		g.bound(nil, err)
		return
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		sess.Close()
		return
	}
	g.sess = sess
	g.mu.Unlock()
	have, err := sess.List()
	if err == nil && g.allIn(have) {
		g.bound(fromPortal(have), nil)
		return
	}
	want := make([]portal.Shortcut, len(g.opts.Shortcuts))
	for i, sc := range g.opts.Shortcuts {
		want[i] = portal.Shortcut{ID: sc.ID, Description: sc.Description, Trigger: sc.Keys}
	}
	got, err := sess.Bind(want, "")
	g.bound(fromPortal(got), err)
}

func (g *GlobalShortcuts) allIn(have []portal.Shortcut) bool {
	for _, sc := range g.opts.Shortcuts {
		if !slices.ContainsFunc(have, func(h portal.Shortcut) bool { return h.ID == sc.ID }) {
			return false
		}
	}
	return len(g.opts.Shortcuts) > 0
}

func fromPortal(b []portal.Shortcut) []GlobalShortcut {
	out := make([]GlobalShortcut, len(b))
	for i, sc := range b {
		out[i] = GlobalShortcut{ID: sc.ID, Description: sc.Description, Keys: sc.Trigger}
	}
	return out
}

// Configure opens the desktop's settings for the app's global shortcuts,
// where it has them (a recent portal: KDE Plasma's); an error where it
// hasn't.
func (g *GlobalShortcuts) Configure() error {
	g.mu.Lock()
	sess := g.sess
	g.mu.Unlock()
	if sess == nil {
		return errors.New("zeropoint: the desktop has no settings for global shortcuts")
	}
	return sess.Configure("")
}

// Close unbinds them.
func (g *GlobalShortcuts) Close() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	sess, keys := g.sess, g.keys
	g.sess, g.keys = nil, nil
	g.mu.Unlock()
	if sess != nil {
		sess.Close()
	}
	if hk, ok := g.app.sys.(platform.HotKeys); ok && len(keys) > 0 {
		g.app.Post(func() {
			for _, n := range keys {
				hk.UnregisterHotKey(n)
			}
		})
	}
}
