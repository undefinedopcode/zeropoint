package atspi

import (
	"bufio"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// privateBus starts a bus of the test's own, as the accessibility bus.
func privateBus(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip("no dbus-daemon:", err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(addr)
}

type recorder struct {
	mu  sync.Mutex
	got []platform.A11yActionEvent
}

func (r *recorder) act(w *Win, e platform.A11yActionEvent) {
	r.mu.Lock()
	r.got = append(r.got, e)
	r.mu.Unlock()
}

func (r *recorder) last() platform.A11yActionEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.got) == 0 {
		return platform.A11yActionEvent{}
	}
	return r.got[len(r.got)-1]
}

func testNodes(checked bool, text string) []platform.A11yNode {
	var st uint32
	if checked {
		st = platform.A11yChecked
	}
	return []platform.A11yNode{
		{ID: 1, Parent: -1, Role: platform.A11yButton, Label: "OK", Actions: 1 << platform.A11yPress,
			State: platform.A11yFocusable, X: 10, Y: 10, W: 50, H: 20},
		{ID: 2, Parent: -1, Role: platform.A11yGroup, X: 10, Y: 40, W: 200, H: 100},
		{ID: 3, Parent: 1, Role: platform.A11yCheckbox, Label: "Wrap", State: st, Actions: 1 << platform.A11yPress, X: 10, Y: 40, W: 80, H: 20},
		{ID: 4, Parent: 1, Role: platform.A11yTextField, Label: "Name", Value: text, SelStart: len(text),
			State: platform.A11yEditable | platform.A11yFocusable, Actions: 1 << platform.A11ySetValue, X: 10, Y: 70, W: 120, H: 24},
		{ID: 5, Parent: -1, Role: platform.A11ySlider, Label: "Volume", HasNum: true, Num: 0.25, Max: 1,
			Actions: 1<<platform.A11yIncrement | 1<<platform.A11yDecrement | 1<<platform.A11ySetValue},
	}
}

func TestBridge(t *testing.T) {
	addr := privateBus(t)
	rec := &recorder{}
	b, err := OpenAt(addr, "testapp", rec.act)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	w := b.NewWindow("Window")
	w.Set(testNodes(false, "Ann"), 0)

	c, err := dbus.Dial(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Auth(nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Hello(); err != nil {
		t.Fatal(err)
	}
	if err := c.AddMatchSignal(dbus.WithMatchInterface(evObject)); err != nil {
		t.Fatal(err)
	}
	sigs := make(chan *dbus.Signal, 64)
	c.Signal(sigs)

	obj := func(r Ref) dbus.BusObject { return c.Object(b.name, r.Path) }
	call := func(r Ref, method string, out any, args ...any) {
		t.Helper()
		if err := obj(r).Call(method, 0, args...).Store(out); err != nil {
			t.Fatalf("%s on %s: %v", method, r.Path, err)
		}
	}
	prop := func(r Ref, iface, name string) any {
		t.Helper()
		v, err := obj(r).GetProperty(iface + "." + name)
		if err != nil {
			t.Fatalf("%s.%s on %s: %v", iface, name, r.Path, err)
		}
		return v.Value()
	}
	root := Ref{b.name, rootPath}
	var kids []Ref
	call(root, ifAccessible+".GetChildren", &kids)
	if len(kids) != 1 || prop(kids[0], ifAccessible, "Name") != "Window" {
		t.Fatalf("root's children %v", kids)
	}
	var role uint32
	call(kids[0], ifAccessible+".GetRole", &role)
	if role != roleFrame {
		t.Errorf("frame role %d", role)
	}
	frame := kids[0]
	call(frame, ifAccessible+".GetChildren", &kids)
	if len(kids) != 3 {
		t.Fatalf("frame's children %v", kids)
	}
	ok, group, slider := kids[0], kids[1], kids[2]
	call(ok, ifAccessible+".GetRole", &role)
	if role != rolePushButton || prop(ok, ifAccessible, "Name") != "OK" {
		t.Errorf("OK: role %d", role)
	}
	if p := prop(ok, ifAccessible, "Parent").([]any); dbus.ObjectPath(p[1].(dbus.ObjectPath)) != frame.Path {
		t.Errorf("OK's parent %v", p)
	}
	var ifaces []string
	call(ok, ifAccessible+".GetInterfaces", &ifaces)
	if !slices.Contains(ifaces, ifAction) || slices.Contains(ifaces, ifText) {
		t.Errorf("OK's interfaces %v", ifaces)
	}
	var name string
	call(ok, ifAction+".GetName", &name, int32(0))
	var done bool
	call(ok, ifAction+".DoAction", &done, int32(0))
	if name != "click" || !done || rec.last() != (platform.A11yActionEvent{ID: 1, Action: platform.A11yPress}) {
		t.Errorf("click: %q %v %+v", name, done, rec.last())
	}

	call(group, ifAccessible+".GetChildren", &kids)
	if len(kids) != 2 {
		t.Fatalf("group's children %v", kids)
	}
	check, field := kids[0], kids[1]
	var states []uint32
	call(check, ifAccessible+".GetState", &states)
	has := func(st uint) bool { return (uint64(states[0])|uint64(states[1])<<32)&(1<<st) != 0 }
	if has(stateChecked) || !has(stateCheckable) || !has(stateEnabled) {
		t.Errorf("checkbox states %x", states)
	}
	var s string
	call(field, ifText+".GetText", &s, int32(0), int32(-1))
	if s != "Ann" || prop(field, ifText, "CaretOffset") != int32(3) {
		t.Errorf("text %q", s)
	}
	var idx int32
	call(field, ifAccessible+".GetIndexInParent", &idx)
	if idx != 1 {
		t.Errorf("index %d", idx)
	}
	call(field, ifEditable+".SetTextContents", &done, "Bob")
	if e := rec.last(); e.Action != platform.A11ySetValue || e.Value != "Bob" || e.ID != 4 {
		t.Errorf("set text: %+v", e)
	}
	if v := prop(slider, ifValue, "CurrentValue"); v != 0.25 {
		t.Errorf("slider value %v", v)
	}
	if err := obj(slider).SetProperty(ifValue+".CurrentValue", dbus.MakeVariant(0.5)); err != nil {
		t.Fatal(err)
	}
	if e := rec.last(); e.Action != platform.A11ySetValue || e.Num != 0.5 {
		t.Errorf("set value: %+v", e)
	}
	var at Ref
	call(frame, ifComponent+".GetAccessibleAtPoint", &at, int32(20), int32(75), uint32(coordWindow))
	if at.Path != field.Path {
		t.Errorf("at the field: %v", at)
	}

	// Changes are announced: checked, typed, the focus.
	for len(sigs) > 0 {
		<-sigs
	}
	w.Set(testNodes(true, "Anne"), 4)
	want := map[string]bool{"StateChanged checked": false, "TextChanged insert": false, "StateChanged focused": false}
	timeout := time.After(2 * time.Second)
	for slices.Contains(mapValues(want), false) {
		select {
		case sg := <-sigs:
			k := strings.TrimPrefix(sg.Name, evObject+".") + " " + sg.Body[0].(string)
			if _, ok := want[k]; ok {
				want[k] = true
			}
		case <-timeout:
			t.Fatalf("events seen: %v", want)
		}
	}
}

func mapValues(m map[string]bool) []bool {
	var out []bool
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func TestSpan(t *testing.T) {
	s := []rune("one two\nthree four")
	for _, c := range []struct {
		off, g, a, b int
	}{
		{1, 0, 1, 2}, {1, 1, 0, 4}, {5, 1, 4, 7}, {9, 3, 8, 18}, {2, 3, 0, 8},
	} {
		if a, b := span(s, c.off, c.g); a != c.a || b != c.b {
			t.Errorf("span(%d, %d) = %d, %d; want %d, %d", c.off, c.g, a, b, c.a, c.b)
		}
	}
}
