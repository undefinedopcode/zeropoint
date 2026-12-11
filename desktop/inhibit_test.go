//go:build !darwin

package desktop

import (
	"os"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeNotifications is a notification server that only inhibits.
type fakeNotifications struct {
	mu      sync.Mutex
	calls   []string
	cookies uint32
}

func (f *fakeNotifications) Inhibit(entry, reason string, hints map[string]dbus.Variant) (uint32, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cookies++
	f.calls = append(f.calls, "Inhibit "+entry+": "+reason)
	return f.cookies, nil
}

func (f *fakeNotifications) UnInhibit(cookie uint32) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "UnInhibit")
	return nil
}

func (f *fakeNotifications) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// asSession makes the bus at addr the session bus, for the test.
func asSession(t *testing.T, addr string) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	busOnce, bus, busErr = sync.Once{}, nil, nil
	t.Cleanup(func() {
		if bus != nil {
			bus.Close()
		}
		busOnce, bus, busErr = sync.Once{}, nil, nil
	})
}

func TestInhibitNotifications(t *testing.T) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		t.Skip("runs on a bus of its own: unset DBUS_SESSION_BUS_ADDRESS")
	}
	addr := privateBus(t)
	asSession(t, addr)
	srv := connect(t, addr)
	fake := &fakeNotifications{}
	if err := srv.Export(fake, notifyPath, notifyName); err != nil {
		t.Fatal(err)
	}
	if reply, err := srv.RequestName(notifyName, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("name: %v %v", reply, err)
	}
	release, err := InhibitNotifications("zerotask", "Focusing on the report")
	if err != nil {
		t.Fatal(err)
	}
	release()
	release() // once
	deadline := time.Now().Add(2 * time.Second)
	for len(fake.seen()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := fake.seen()
	if len(got) != 2 || got[0] != "Inhibit zerotask: Focusing on the report" || got[1] != "UnInhibit" {
		t.Fatalf("calls %q", got)
	}
}
