package zeropoint

import (
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/portal"
)

// fakeHotKeySys binds hot keys itself, as macOS's display does.
type fakeHotKeySys struct {
	fakeSys
	keys  map[int]string
	press map[int]func()
}

func (f *fakeHotKeySys) RegisterHotKey(id int, keys string, pressed func()) bool {
	if keys == "Ctrl+Taken" {
		return false
	}
	f.keys[id], f.press[id] = keys, pressed
	return true
}
func (f *fakeHotKeySys) UnregisterHotKey(id int) { delete(f.keys, id); delete(f.press, id) }

type boundCall struct {
	b   []GlobalShortcut
	err error
}

func wait[T any](t *testing.T, ch chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("no %s", what)
	}
	var z T
	return z
}

func TestGlobalShortcutsHotKeys(t *testing.T) {
	sys := &fakeHotKeySys{keys: map[int]string{}, press: map[int]func(){}}
	a := &App{sys: sys}
	pressed, bound := make(chan string, 1), make(chan boundCall, 1)
	g := a.BindGlobalShortcuts(GlobalShortcutOptions{AppID: "zptest",
		Shortcuts: []GlobalShortcut{{ID: "capture", Description: "Capture", Keys: "Ctrl+Alt+Space"}, {ID: "other", Keys: "Ctrl+Taken"}},
		Pressed:   func(id, tok string) { pressed <- id + tok },
		Bound:     func(b []GlobalShortcut, err error) { bound <- boundCall{b, err} }})
	runPosted(a)
	got := wait(t, bound, "binding")
	if got.err != ErrShortcutTaken || len(got.b) != 1 || got.b[0].ID != "capture" || got.b[0].Keys != "⌥⌘Space" {
		t.Fatalf("bound %+v, %v", got.b, got.err)
	}
	if len(sys.keys) != 1 {
		t.Fatalf("keys %v", sys.keys)
	}
	for _, f := range sys.press {
		f()
	}
	if id := wait(t, pressed, "press"); id != "capture" {
		t.Fatalf("pressed %q", id)
	}
	g.Close()
	runPosted(a)
	if len(sys.keys) != 0 {
		t.Fatalf("still bound: %v", sys.keys)
	}
}

func TestGlobalShortcutsPortal(t *testing.T) {
	p := portal.StartFake(t)
	a := &App{sys: &fakeSys{}}
	bound := make(chan boundCall, 2)
	opts := GlobalShortcutOptions{AppID: "zptest",
		Shortcuts: []GlobalShortcut{{ID: "capture", Description: "Capture", Keys: "Ctrl+Alt+Space"}},
		Bound:     func(b []GlobalShortcut, err error) { bound <- boundCall{b, err} }}
	g := a.BindGlobalShortcuts(opts)
	got := wait(t, bound, "binding")
	if got.err != nil || len(got.b) != 1 || got.b[0].Keys != "Bound CTRL+ALT+space" {
		t.Fatalf("bound %+v, %v", got.b, got.err)
	}
	g.Close()

	// A later run: the desktop has them already, so no asking again.
	p.Lock()
	p.Have, p.Binds = []portal.Shortcut{{ID: "capture", Description: "Capture", Trigger: "Meta+C"}}, 0
	p.Unlock()
	g = a.BindGlobalShortcuts(opts)
	defer g.Close()
	got = wait(t, bound, "binding again")
	p.Lock()
	binds := p.Binds
	p.Unlock()
	if got.err != nil || len(got.b) != 1 || got.b[0].Keys != "Meta+C" || binds != 0 {
		t.Fatalf("again: %+v, %v, %d binds", got.b, got.err, binds)
	}
}
