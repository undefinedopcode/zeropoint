// Package secrets keeps secrets in the desktop's keyring: the
// freedesktop Secret Service (GNOME Keyring, KDE's ksecretd, KeePassXC
// …) over D-Bus, in its default collection. Items are found by their
// attributes (which aren't secret); their secrets are read and written
// over a plain session (the bus is the user's own).
package secrets

import (
	"errors"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	service    = "org.freedesktop.secrets"
	servicePth = dbus.ObjectPath("/org/freedesktop/secrets")
	iface      = "org.freedesktop.Secret."
)

// ErrNone is a bus with no Secret Service; ErrDismissed a prompt (to
// unlock the keyring, say) the person dismissed.
var (
	ErrNone      = errors.New("secrets: no Secret Service")
	ErrDismissed = errors.New("secrets: dismissed")
)

// promptWait is how long a prompt (unlocking the keyring) is waited for.
var promptWait = 2 * time.Minute

// Keyring is a connection to a Secret Service.
type Keyring struct {
	conn    *dbus.Conn
	session dbus.ObjectPath
}

// Item is a secret and what it's kept by.
type Item struct {
	Label      string
	Attributes map[string]string
	Secret     []byte
}

// secret is the Secret Service's Secret struct.
type secret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

// Available says whether the session bus has a Secret Service (running,
// or to be started when it's used), without starting it.
func Available() bool {
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer c.Close()
	return has(c)
}

func has(c *dbus.Conn) bool {
	var owned bool
	if c.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, service).Store(&owned) == nil && owned {
		return true
	}
	var names []string
	if c.BusObject().Call("org.freedesktop.DBus.ListActivatableNames", 0).Store(&names) != nil {
		return false
	}
	for _, n := range names {
		if n == service {
			return true
		}
	}
	return false
}

// Open connects to the session bus's Secret Service.
func Open() (*Keyring, error) {
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	k, err := OpenOn(c)
	if err != nil {
		c.Close()
	}
	return k, err
}

// OpenOn uses conn's Secret Service (conn is the keyring's to close).
func OpenOn(conn *dbus.Conn) (*Keyring, error) {
	if !has(conn) {
		return nil, ErrNone
	}
	var out dbus.Variant
	var session dbus.ObjectPath
	if err := conn.Object(service, servicePth).Call(iface+"Service.OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&out, &session); err != nil {
		return nil, fmt.Errorf("secrets: %v", err)
	}
	return &Keyring{conn: conn, session: session}, nil
}

// Close ends the session.
func (k *Keyring) Close() error {
	k.conn.Object(service, k.session).Call(iface+"Session.Close", 0)
	return k.conn.Close()
}

// prompt shows a prompt the service asks for, and waits for it.
func (k *Keyring) prompt(p dbus.ObjectPath) (dbus.Variant, error) {
	if p == "/" || p == "" {
		return dbus.Variant{}, nil
	}
	ch := make(chan *dbus.Signal, 4)
	k.conn.Signal(ch)
	defer k.conn.RemoveSignal(ch)
	opt := []dbus.MatchOption{dbus.WithMatchObjectPath(p), dbus.WithMatchInterface(iface + "Prompt"), dbus.WithMatchMember("Completed")}
	if err := k.conn.AddMatchSignal(opt...); err != nil {
		return dbus.Variant{}, err
	}
	defer k.conn.RemoveMatchSignal(opt...)
	if err := k.conn.Object(service, p).Call(iface+"Prompt.Prompt", 0, "").Err; err != nil {
		return dbus.Variant{}, fmt.Errorf("secrets: %v", err)
	}
	timeout := time.After(promptWait)
	for {
		select {
		case s := <-ch:
			if s.Path != p || s.Name != iface+"Prompt.Completed" || len(s.Body) < 2 {
				continue
			}
			if dismissed, _ := s.Body[0].(bool); dismissed {
				return dbus.Variant{}, ErrDismissed
			}
			v, _ := s.Body[1].(dbus.Variant)
			return v, nil
		case <-timeout:
			k.conn.Object(service, p).Call(iface+"Prompt.Dismiss", 0)
			return dbus.Variant{}, ErrDismissed
		}
	}
}

// unlock unlocks paths (asking, if the service does).
func (k *Keyring) unlock(paths []dbus.ObjectPath) error {
	if len(paths) == 0 {
		return nil
	}
	var done []dbus.ObjectPath
	var p dbus.ObjectPath
	if err := k.conn.Object(service, servicePth).Call(iface+"Service.Unlock", 0, paths).Store(&done, &p); err != nil {
		return fmt.Errorf("secrets: %v", err)
	}
	_, err := k.prompt(p)
	return err
}

// paths are the items with attrs (unlocked).
func (k *Keyring) paths(attrs map[string]string) ([]dbus.ObjectPath, error) {
	var unlocked, locked []dbus.ObjectPath
	if err := k.conn.Object(service, servicePth).Call(iface+"Service.SearchItems", 0, attrs).Store(&unlocked, &locked); err != nil {
		return nil, fmt.Errorf("secrets: %v", err)
	}
	if len(locked) > 0 {
		if err := k.unlock(locked); err != nil {
			return nil, err
		}
		unlocked = append(unlocked, locked...)
	}
	return unlocked, nil
}

// Search is the items with (at least) attrs, their secrets read.
func (k *Keyring) Search(attrs map[string]string) ([]Item, error) {
	paths, err := k.paths(attrs)
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	var secrets map[dbus.ObjectPath]secret
	if err := k.conn.Object(service, servicePth).Call(iface+"Service.GetSecrets", 0, paths, k.session).Store(&secrets); err != nil {
		return nil, fmt.Errorf("secrets: %v", err)
	}
	var out []Item
	for _, p := range paths {
		s, ok := secrets[p]
		if !ok {
			continue
		}
		it := Item{Secret: s.Value}
		obj := k.conn.Object(service, p)
		if v, err := obj.GetProperty(iface + "Item.Label"); err == nil {
			it.Label, _ = v.Value().(string)
		}
		if v, err := obj.GetProperty(iface + "Item.Attributes"); err == nil {
			it.Attributes, _ = v.Value().(map[string]string)
		}
		out = append(out, it)
	}
	return out, nil
}

// Store keeps an item in the default collection, in place of one with
// the same attributes.
func (k *Keyring) Store(it Item) error {
	var coll dbus.ObjectPath
	if err := k.conn.Object(service, servicePth).Call(iface+"Service.ReadAlias", 0, "default").Store(&coll); err != nil {
		return fmt.Errorf("secrets: %v", err)
	}
	if coll == "/" || coll == "" {
		return errors.New("secrets: no default keyring")
	}
	if err := k.unlock([]dbus.ObjectPath{coll}); err != nil {
		return err
	}
	props := map[string]dbus.Variant{
		iface + "Item.Label":      dbus.MakeVariant(it.Label),
		iface + "Item.Attributes": dbus.MakeVariant(it.Attributes),
	}
	s := secret{Session: k.session, Value: it.Secret, ContentType: "text/plain"}
	var item, p dbus.ObjectPath
	if err := k.conn.Object(service, coll).Call(iface+"Collection.CreateItem", 0, props, s, true).Store(&item, &p); err != nil {
		return fmt.Errorf("secrets: %v", err)
	}
	_, err := k.prompt(p)
	return err
}

// Delete deletes the items with attrs.
func (k *Keyring) Delete(attrs map[string]string) error {
	paths, err := k.paths(attrs)
	if err != nil {
		return err
	}
	for _, path := range paths {
		var p dbus.ObjectPath
		if err := k.conn.Object(service, path).Call(iface+"Item.Delete", 0).Store(&p); err != nil {
			return fmt.Errorf("secrets: %v", err)
		}
		if _, err := k.prompt(p); err != nil {
			return err
		}
	}
	return nil
}
