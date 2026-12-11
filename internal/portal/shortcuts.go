// Package portal binds global shortcuts through xdg-desktop-portal's
// GlobalShortcuts: keys that reach the app while another has the
// keyboard. The desktop asks the user to confirm them (KDE Plasma shows
// a dialog the first time) and may bind others; it says which.
package portal

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
)

// Shortcut is a global shortcut: wanted (Trigger as the app would like
// it, "Ctrl+Alt+Space") or bound (Trigger as the desktop describes the
// keys it bound).
type Shortcut struct {
	ID, Description, Trigger string
}

const (
	portalName     = "org.freedesktop.portal.Desktop"
	portalPath     = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	shortcutsIface = "org.freedesktop.portal.GlobalShortcuts"
	requestIface   = "org.freedesktop.portal.Request"
	sessionIface   = "org.freedesktop.portal.Session"
	registryIface  = "org.freedesktop.host.portal.Registry"
)

// ErrCancelled is a binding the user cancelled.
var ErrCancelled = errors.New("portal: cancelled")

// Session is a GlobalShortcuts session: its shortcuts are the app's
// while it's open.
type Session struct {
	conn      *dbus.Conn
	sender    string // the connection's unique name, as request paths have it
	handle    dbus.ObjectPath
	activated func(id, token string)
	changed   func([]Shortcut)

	mu      sync.Mutex
	waiters map[dbus.ObjectPath]chan response
	sigs    chan *dbus.Signal
	closed  bool
}

type response struct {
	code    uint32
	results map[string]dbus.Variant
}

var tokens atomic.Int64

// Open starts a session, as appID (the app's desktop file name, which
// a host app tells the portal before anything else). activated is
// called with a shortcut's ID (and the token that lets the app raise a
// window, if the desktop gave one) when it's pressed; changed (if not
// nil) with the bindings when the user changes them in the desktop's
// settings. Both are called on a goroutine of the session's.
func Open(appID string, activated func(id, token string), changed func([]Shortcut)) (*Session, error) {
	conn, err := dbus.SessionBusPrivate()
	if err != nil {
		return nil, err
	}
	if err := conn.Auth(nil); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.Hello(); err != nil {
		conn.Close()
		return nil, err
	}
	s := &Session{conn: conn, activated: activated, changed: changed, waiters: map[dbus.ObjectPath]chan response{},
		sigs: make(chan *dbus.Signal, 16)}
	s.sender = strings.ReplaceAll(strings.TrimPrefix(conn.Names()[0], ":"), ".", "_")
	if appID != "" {
		// (Only a portal new enough to have the registry knows it; the
		// rest take the app's ID from its systemd unit.)
		conn.Object(portalName, portalPath).Call(registryIface+".Register", 0, appID, map[string]dbus.Variant{})
	}
	conn.Signal(s.sigs)
	if err := conn.AddMatchSignal(dbus.WithMatchSender(portalName), dbus.WithMatchInterface(requestIface),
		dbus.WithMatchMember("Response")); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.AddMatchSignal(dbus.WithMatchSender(portalName), dbus.WithMatchInterface(shortcutsIface)); err != nil {
		conn.Close()
		return nil, err
	}
	go s.dispatch()
	token := s.token()
	r, err := s.request("CreateSession", map[string]dbus.Variant{"session_handle_token": dbus.MakeVariant(token)})
	if err != nil {
		s.Close()
		return nil, err
	}
	switch v := r["session_handle"].Value().(type) {
	case string:
		s.handle = dbus.ObjectPath(v)
	case dbus.ObjectPath:
		s.handle = v
	default:
		s.Close()
		return nil, errors.New("portal: no session")
	}
	return s, nil
}

func (s *Session) token() string { return fmt.Sprintf("zp%d_%d", os.Getpid(), tokens.Add(1)) }

// request calls a method that answers with a Request's Response, the
// options last (a handle_token is added), and waits for it.
func (s *Session) request(method string, args ...any) (map[string]dbus.Variant, error) {
	opts := args[len(args)-1].(map[string]dbus.Variant)
	token := s.token()
	opts["handle_token"] = dbus.MakeVariant(token)
	path := dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/portal/desktop/request/%s/%s", s.sender, token))
	ch := make(chan response, 1)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("portal: closed")
	}
	s.waiters[path] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.waiters, path)
		s.mu.Unlock()
	}()
	var got dbus.ObjectPath
	if err := s.conn.Object(portalName, portalPath).Call(shortcutsIface+"."+method, 0, args...).Store(&got); err != nil {
		return nil, err
	}
	if got != path { // an old portal's own path
		s.mu.Lock()
		s.waiters[got] = ch
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.waiters, got)
			s.mu.Unlock()
		}()
	}
	r, ok := <-ch
	if !ok {
		return nil, errors.New("portal: closed")
	}
	switch r.code {
	case 0:
		return r.results, nil
	case 1:
		return nil, ErrCancelled
	}
	return nil, fmt.Errorf("portal: %s failed", method)
}

func (s *Session) dispatch() {
	for sig := range s.sigs {
		switch sig.Name {
		case requestIface + ".Response":
			if len(sig.Body) != 2 {
				continue
			}
			code, _ := sig.Body[0].(uint32)
			results, _ := sig.Body[1].(map[string]dbus.Variant)
			s.mu.Lock()
			ch := s.waiters[sig.Path]
			s.mu.Unlock()
			if ch != nil {
				select {
				case ch <- response{code, results}:
				default:
				}
			}
		case shortcutsIface + ".Activated":
			if len(sig.Body) < 2 || !s.ours(sig.Body[0]) {
				continue
			}
			id, _ := sig.Body[1].(string)
			token := ""
			if len(sig.Body) >= 4 {
				if opts, ok := sig.Body[3].(map[string]dbus.Variant); ok {
					token, _ = opts["activation_token"].Value().(string)
				}
			}
			if s.activated != nil {
				s.activated(id, token)
			}
		case shortcutsIface + ".ShortcutsChanged":
			if len(sig.Body) != 2 || !s.ours(sig.Body[0]) || s.changed == nil {
				continue
			}
			var raw []wireShortcut
			if dbus.Store(sig.Body[1:], &raw) == nil {
				s.changed(fromWire(raw))
			}
		}
	}
	s.mu.Lock()
	for p, ch := range s.waiters {
		close(ch)
		delete(s.waiters, p)
	}
	s.mu.Unlock()
}

func (s *Session) ours(v any) bool {
	switch p := v.(type) {
	case dbus.ObjectPath:
		return p == s.handle
	case string:
		return dbus.ObjectPath(p) == s.handle
	}
	return false
}

// wireShortcut is a(sa{sv})'s element.
type wireShortcut struct {
	ID    string
	Props map[string]dbus.Variant
}

func fromWire(raw []wireShortcut) []Shortcut {
	out := make([]Shortcut, 0, len(raw))
	for _, w := range raw {
		sc := Shortcut{ID: w.ID}
		sc.Description, _ = w.Props["description"].Value().(string)
		sc.Trigger, _ = w.Props["trigger_description"].Value().(string)
		out = append(out, sc)
	}
	return out
}

func bindResults(r map[string]dbus.Variant) []Shortcut {
	var raw []wireShortcut
	if v, ok := r["shortcuts"]; ok {
		dbus.Store([]any{v.Value()}, &raw)
	}
	return fromWire(raw)
}

// Bind asks for the shortcuts; it waits for the user to confirm them
// (or not), and returns those the desktop bound. parentWindow is
// "wayland:<handle>" or "x11:<xid>", or "".
func (s *Session) Bind(shortcuts []Shortcut, parentWindow string) ([]Shortcut, error) {
	wire := make([]wireShortcut, 0, len(shortcuts))
	for _, sc := range shortcuts {
		props := map[string]dbus.Variant{"description": dbus.MakeVariant(sc.Description)}
		if t := Trigger(sc.Trigger); t != "" {
			props["preferred_trigger"] = dbus.MakeVariant(t)
		}
		wire = append(wire, wireShortcut{sc.ID, props})
	}
	r, err := s.request("BindShortcuts", s.handle, wire, parentWindow, map[string]dbus.Variant{})
	if err != nil {
		return nil, err
	}
	return bindResults(r), nil
}

// List is the shortcuts bound now.
func (s *Session) List() ([]Shortcut, error) {
	r, err := s.request("ListShortcuts", s.handle, map[string]dbus.Variant{})
	if err != nil {
		return nil, err
	}
	return bindResults(r), nil
}

// Configure opens the desktop's settings for the app's shortcuts
// (version 2 of the portal; an error where it hasn't it).
func (s *Session) Configure(parentWindow string) error {
	return s.conn.Object(portalName, portalPath).Call(shortcutsIface+".ConfigureShortcuts", 0,
		s.handle, parentWindow, map[string]dbus.Variant{}).Err
}

// Close ends the session (its shortcuts no longer reach the app).
func (s *Session) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	if s.handle != "" {
		s.conn.Object(portalName, s.handle).Call(sessionIface+".Close", 0)
	}
	s.conn.RemoveSignal(s.sigs)
	close(s.sigs)
	s.conn.Close()
}

// Trigger is a shortcut ("Ctrl+Alt+Space") as the shortcuts spec writes
// one ("CTRL+ALT+space"): modifiers CTRL, ALT, SHIFT and LOGO, then the
// key's XKB name.
func Trigger(chord string) string {
	if chord == "" {
		return ""
	}
	var mods []string
	key := ""
	parts := strings.Split(chord, "+")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if p == "" && i+1 < len(parts) { // "Ctrl++"
			key = "plus"
			i++
			continue
		}
		switch strings.ToLower(p) {
		case "ctrl", "control":
			mods = append(mods, "CTRL")
		case "alt", "option":
			mods = append(mods, "ALT")
		case "shift":
			mods = append(mods, "SHIFT")
		case "super", "meta", "cmd", "command", "logo":
			mods = append(mods, "LOGO")
		default:
			key = keysym(p)
		}
	}
	return strings.Join(append(mods, key), "+")
}

// keysym is a key's XKB name.
func keysym(k string) string {
	if len(k) == 1 {
		c := k[0]
		switch {
		case c >= 'A' && c <= 'Z':
			return strings.ToLower(k)
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			return k
		}
		if name, ok := punct[c]; ok {
			return name
		}
		return k
	}
	switch strings.ToLower(k) {
	case "space":
		return "space"
	case "enter", "return":
		return "Return"
	case "esc", "escape":
		return "Escape"
	case "tab":
		return "Tab"
	case "backspace":
		return "BackSpace"
	case "del", "delete":
		return "Delete"
	case "ins", "insert":
		return "Insert"
	case "home":
		return "Home"
	case "end":
		return "End"
	case "pgup", "pageup":
		return "Prior"
	case "pgdn", "pagedown":
		return "Next"
	case "up", "down", "left", "right":
		return strings.ToUpper(k[:1]) + strings.ToLower(k[1:])
	case "print":
		return "Print"
	}
	for _, name := range punct { // "Comma"
		if strings.EqualFold(k, name) {
			return name
		}
	}
	return k // F1..F12 and others are their names
}

var punct = map[byte]string{
	'-': "minus", '=': "equal", ',': "comma", '.': "period", '/': "slash", ';': "semicolon",
	'\'': "apostrophe", '[': "bracketleft", ']': "bracketright", '\\': "backslash", '`': "grave",
	'+': "plus", ' ': "space",
}
