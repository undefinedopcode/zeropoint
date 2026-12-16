package secrets

import (
	"bufio"
	"fmt"
	"maps"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"
)

// privateBus starts a bus of the test's own (never the desktop's) and
// gives its address.
func privateBus(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1", "--address=unix:path="+t.TempDir()+"/bus")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(line)
}

func connect(t *testing.T, addr string) *dbus.Conn {
	t.Helper()
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// fakeService is a Secret Service, as much as the package uses: items
// in one collection, those named "locked" locked until a prompt
// (answered at once, or dismissed) unlocks them.
type fakeService struct {
	conn    *dbus.Conn
	mu      sync.Mutex
	items   map[dbus.ObjectPath]*fakeItem
	n       int
	dismiss bool
	prompts int
}

type fakeItem struct {
	label  string
	attrs  map[string]string
	value  []byte
	locked bool
}

const coll = dbus.ObjectPath("/org/freedesktop/secrets/collection/login")

func (s *fakeService) OpenSession(alg string, in dbus.Variant) (dbus.Variant, dbus.ObjectPath, *dbus.Error) {
	if alg != "plain" {
		return dbus.Variant{}, "", dbus.MakeFailedError(fmt.Errorf("not supported"))
	}
	return dbus.MakeVariant(""), "/org/freedesktop/secrets/session/1", nil
}

func (s *fakeService) SearchItems(attrs map[string]string) ([]dbus.ObjectPath, []dbus.ObjectPath, *dbus.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlocked, locked := []dbus.ObjectPath{}, []dbus.ObjectPath{}
	for p, it := range s.items {
		ok := true
		for k, v := range attrs {
			ok = ok && it.attrs[k] == v
		}
		if !ok {
			continue
		}
		if it.locked {
			locked = append(locked, p)
		} else {
			unlocked = append(unlocked, p)
		}
	}
	return unlocked, locked, nil
}

func (s *fakeService) Unlock(objs []dbus.ObjectPath) ([]dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var need bool
	for _, p := range objs {
		if it := s.items[p]; it != nil && it.locked {
			need = true
		}
	}
	if !need {
		return objs, "/", nil
	}
	s.prompts++
	pp := dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/secrets/prompt/%d", s.prompts))
	s.conn.Export(&fakePrompt{s: s, path: pp, objs: objs}, pp, "org.freedesktop.Secret.Prompt")
	return []dbus.ObjectPath{}, pp, nil
}

func (s *fakeService) GetSecrets(items []dbus.ObjectPath, session dbus.ObjectPath) (map[dbus.ObjectPath]secret, *dbus.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[dbus.ObjectPath]secret{}
	for _, p := range items {
		if it := s.items[p]; it != nil && !it.locked {
			out[p] = secret{Session: session, Parameters: []byte{}, Value: it.value, ContentType: "text/plain"}
		}
	}
	return out, nil
}

func (s *fakeService) ReadAlias(name string) (dbus.ObjectPath, *dbus.Error) {
	if name == "default" {
		return coll, nil
	}
	return "/", nil
}

type fakePrompt struct {
	s    *fakeService
	path dbus.ObjectPath
	objs []dbus.ObjectPath
}

func (p *fakePrompt) Prompt(window string) *dbus.Error {
	p.s.mu.Lock()
	dismiss := p.s.dismiss
	if !dismiss {
		for _, o := range p.objs {
			if it := p.s.items[o]; it != nil {
				it.locked = false
			}
		}
	}
	p.s.mu.Unlock()
	go p.s.conn.Emit(p.path, "org.freedesktop.Secret.Prompt.Completed", dismiss, dbus.MakeVariant(p.objs))
	return nil
}

type fakeColl struct{ s *fakeService }

func (c *fakeColl) CreateItem(props map[string]dbus.Variant, sec secret, replace bool) (dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	s := c.s
	s.mu.Lock()
	defer s.mu.Unlock()
	label, _ := props["org.freedesktop.Secret.Item.Label"].Value().(string)
	attrs, _ := props["org.freedesktop.Secret.Item.Attributes"].Value().(map[string]string)
	if replace {
		for p, it := range s.items {
			if maps.Equal(it.attrs, attrs) {
				it.label, it.value = label, sec.Value
				return p, "/", nil
			}
		}
	}
	s.n++
	p := dbus.ObjectPath(fmt.Sprintf("%s/%d", coll, s.n))
	s.items[p] = &fakeItem{label: label, attrs: attrs, value: sec.Value}
	s.conn.Export(&fakeItemObj{s: s, path: p}, p, "org.freedesktop.Secret.Item")
	s.conn.Export(&fakeItemObj{s: s, path: p}, p, "org.freedesktop.DBus.Properties")
	return p, "/", nil
}

type fakeItemObj struct {
	s    *fakeService
	path dbus.ObjectPath
}

func (o *fakeItemObj) Delete() (dbus.ObjectPath, *dbus.Error) {
	o.s.mu.Lock()
	delete(o.s.items, o.path)
	o.s.mu.Unlock()
	return "/", nil
}

func (o *fakeItemObj) Get(ifc, name string) (dbus.Variant, *dbus.Error) {
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	it := o.s.items[o.path]
	if it == nil {
		return dbus.Variant{}, dbus.MakeFailedError(fmt.Errorf("gone"))
	}
	switch name {
	case "Label":
		return dbus.MakeVariant(it.label), nil
	case "Attributes":
		return dbus.MakeVariant(it.attrs), nil
	}
	return dbus.Variant{}, dbus.MakeFailedError(fmt.Errorf("no %s", name))
}

func startFake(t *testing.T, addr string) *fakeService {
	c := connect(t, addr)
	t.Cleanup(func() { c.Close() })
	s := &fakeService{conn: c, items: map[dbus.ObjectPath]*fakeItem{}}
	c.Export(s, "/org/freedesktop/secrets", "org.freedesktop.Secret.Service")
	c.Export(&fakeColl{s: s}, coll, "org.freedesktop.Secret.Collection")
	if r, err := c.RequestName("org.freedesktop.secrets", 0); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("name: %v %v", r, err)
	}
	return s
}

// Items are stored (one with the same attributes replaced), found by
// attributes with their secrets and labels (a locked one once a prompt
// unlocks it; not, if it's dismissed) and deleted. A bus with no
// Secret Service is ErrNone.
func TestKeyring(t *testing.T) {
	addr := privateBus(t)
	if _, err := OpenOn(connect(t, addr)); err != ErrNone {
		t.Fatalf("no service: %v", err)
	}
	fake := startFake(t, addr)
	k, err := OpenOn(connect(t, addr))
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	a := map[string]string{"xdg:schema": "test", "site": "a", "user": "u1"}
	b := map[string]string{"xdg:schema": "test", "site": "a", "user": "u2"}
	c := map[string]string{"xdg:schema": "test", "site": "c"}
	for _, it := range []Item{{"A1", a, []byte("one")}, {"B", b, []byte("two")}, {"A2", a, []byte("one, again")}, {"C", c, []byte("three")}} {
		if err := k.Store(it); err != nil {
			t.Fatal(err)
		}
	}
	got, err := k.Search(map[string]string{"xdg:schema": "test", "site": "a"})
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, it := range got {
		seen = append(seen, it.Label+"="+string(it.Secret)+"/"+it.Attributes["user"])
	}
	if strings.Join(sorted(seen), ",") != "A2=one, again/u1,B=two/u2" {
		t.Errorf("found %v", seen)
	}
	// (locked: a prompt unlocks it; dismissed, it's an error)
	fake.mu.Lock()
	for _, it := range fake.items {
		it.locked = it.attrs["site"] == "c"
	}
	fake.dismiss = true
	fake.mu.Unlock()
	if _, err := k.Search(c); err != ErrDismissed {
		t.Errorf("dismissed: %v", err)
	}
	fake.mu.Lock()
	fake.dismiss = false
	fake.mu.Unlock()
	if got, err := k.Search(c); err != nil || len(got) != 1 || string(got[0].Secret) != "three" {
		t.Errorf("unlocked: %v %v", got, err)
	}
	if err := k.Delete(b); err != nil {
		t.Fatal(err)
	}
	if got, _ := k.Search(map[string]string{"site": "a"}); len(got) != 1 || got[0].Label != "A2" {
		t.Errorf("after delete: %v", got)
	}
}

func sorted(s []string) []string {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
	return s
}
