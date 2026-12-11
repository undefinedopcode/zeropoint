package portal

import (
	"os"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// Fake is xdg-desktop-portal's GlobalShortcuts for tests, on a bus of
// their own: StartFake skips the test where a real portal has the name.
// It binds what it's asked to ("Bound " and the trigger), and cancels a
// shortcut with the ID "cancel".
type Fake struct {
	Conn  *dbus.Conn
	mu    sync.Mutex
	App   string
	Sess  dbus.ObjectPath
	Binds int
	Have  []Shortcut // what ListShortcuts answers
}

// TB is what StartFake needs of a testing.TB (this package's not
// importing testing).
type TB interface {
	Helper()
	Cleanup(func())
	Fatal(args ...any)
	Skip(args ...any)
}

// Lock and Unlock guard its fields.
func (p *Fake) Lock()   { p.mu.Lock() }
func (p *Fake) Unlock() { p.mu.Unlock() }

// fakeRegistry is the host portal registry.
type fakeRegistry struct{ p *Fake }

func (r fakeRegistry) Register(app string, opts map[string]dbus.Variant) *dbus.Error {
	r.p.mu.Lock()
	r.p.App = app
	r.p.mu.Unlock()
	return nil
}

func senderPath(kind string, sender dbus.Sender, opts map[string]dbus.Variant, key string) dbus.ObjectPath {
	tok, _ := opts[key].Value().(string)
	s := strings.ReplaceAll(strings.TrimPrefix(string(sender), ":"), ".", "_")
	return dbus.ObjectPath("/org/freedesktop/portal/desktop/" + kind + "/" + s + "/" + tok)
}

// respond answers a request.
func (p *Fake) respond(path dbus.ObjectPath, code uint32, results map[string]dbus.Variant) {
	go func() {
		time.Sleep(10 * time.Millisecond)
		p.Conn.Emit(path, requestIface+".Response", code, results)
	}()
}

func (p *Fake) CreateSession(opts map[string]dbus.Variant, sender dbus.Sender) (dbus.ObjectPath, *dbus.Error) {
	req := senderPath("request", sender, opts, "handle_token")
	sess := senderPath("session", sender, opts, "session_handle_token")
	p.mu.Lock()
	p.Sess = sess
	p.mu.Unlock()
	p.respond(req, 0, map[string]dbus.Variant{"session_handle": dbus.MakeVariant(string(sess))})
	return req, nil
}

// BindShortcuts, CreateSession and ListShortcuts are the portal's.
func (p *Fake) BindShortcuts(sess dbus.ObjectPath, scs []wireShortcut, parent string, opts map[string]dbus.Variant,
	sender dbus.Sender) (dbus.ObjectPath, *dbus.Error) {
	req := senderPath("request", sender, opts, "handle_token")
	p.mu.Lock()
	p.Binds++
	p.mu.Unlock()
	var out []wireShortcut
	for _, sc := range scs {
		if sc.ID == "cancel" {
			p.respond(req, 1, map[string]dbus.Variant{})
			return req, nil
		}
		trig, _ := sc.Props["preferred_trigger"].Value().(string)
		out = append(out, wireShortcut{sc.ID, map[string]dbus.Variant{
			"description":         sc.Props["description"],
			"trigger_description": dbus.MakeVariant("Bound " + trig),
		}})
	}
	p.respond(req, 0, map[string]dbus.Variant{"shortcuts": dbus.MakeVariant(out)})
	return req, nil
}

func (p *Fake) ListShortcuts(sess dbus.ObjectPath, opts map[string]dbus.Variant, sender dbus.Sender) (dbus.ObjectPath, *dbus.Error) {
	req := senderPath("request", sender, opts, "handle_token")
	p.mu.Lock()
	out := []wireShortcut{}
	for _, sc := range p.Have {
		out = append(out, wireShortcut{sc.ID, map[string]dbus.Variant{
			"description": dbus.MakeVariant(sc.Description), "trigger_description": dbus.MakeVariant(sc.Trigger)}})
	}
	p.mu.Unlock()
	p.respond(req, 0, map[string]dbus.Variant{"shortcuts": dbus.MakeVariant(out)})
	return req, nil
}

// StartFake starts one on the session bus, for t.
func StartFake(t TB) *Fake {
	t.Helper()
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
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
	p := &Fake{Conn: c}
	c.Export(p, portalPath, shortcutsIface)
	c.Export(fakeRegistry{p}, portalPath, registryIface)
	if r, err := c.RequestName(portalName, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Skip("a real portal runs on this bus: not binding keys with it")
	}
	return p
}
