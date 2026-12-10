package zeropoint

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// a11yNative is a window that something is asking about.
type a11yNative struct {
	fakeNative
	sets  int
	nodes []platform.A11yNode
	focus uint32
}

func (f *a11yNative) A11yWanted() bool { return true }
func (f *a11yNative) SetA11y(nodes []platform.A11yNode, focus uint32) {
	f.sets++
	f.nodes, f.focus = nodes, focus
}

// a11yFind is the node labelled label, with role r.
func a11yFind(t *testing.T, nodes []platform.A11yNode, r platform.A11yRole, label string) platform.A11yNode {
	t.Helper()
	for _, n := range nodes {
		if n.Role == r && n.Label == label {
			return n
		}
	}
	t.Fatalf("no %d %q in %+v", r, label, nodes)
	return platform.A11yNode{}
}

func a11yUI(checked bool, text string, sel string) *El {
	t := &DarkTheme
	return Col(
		Text("Settings").Heading(1),
		Row(Button(t, "ok", "OK"), IconButton(t, "add", IconPlus).Tooltip("Add")),
		Checkbox(t, "wrap", "Wrap lines", checked),
		Switch(t, "sound", "Sound", true),
		TextInput(t, "name", text).Placeholder("Name"),
		Slider(t, "vol", 0.25, 0, 1, 0.05),
		Select(t, "size", Opts("Small", "Large"), "Large"),
		ListView(t, "files", sel, Row(Text("a.txt")).Key("a"), Row(Text("b.txt")).Key("b")).H(Px(100)),
		ProgressBar(t, 0.5),
		Col(Text("decoration")).Role(RoleHidden),
	).Padding(10).Gap(6)
}

func TestA11yTree(t *testing.T) {
	h := newHarness(t, a11yUI(true, "Ann", "b"))
	nodes, _ := h.w.buildA11y()

	a11yFind(t, nodes, platform.A11yHeading, "Settings")
	ok := a11yFind(t, nodes, platform.A11yButton, "OK")
	if ok.Actions&(1<<platform.A11yPress) == 0 || ok.W <= 0 || ok.H <= 0 {
		t.Errorf("OK: %+v", ok)
	}
	a11yFind(t, nodes, platform.A11yButton, "Add") // its tooltip
	if c := a11yFind(t, nodes, platform.A11yCheckbox, "Wrap lines"); c.State&platform.A11yChecked == 0 {
		t.Errorf("checkbox not checked: %+v", c)
	}
	if s := a11yFind(t, nodes, platform.A11ySwitch, "Sound"); s.State&platform.A11yChecked == 0 {
		t.Errorf("switch: %+v", s)
	}
	if f := a11yFind(t, nodes, platform.A11yTextField, "Name"); f.Value != "Ann" || f.State&platform.A11yEditable == 0 {
		t.Errorf("field: %+v", f)
	}
	var slider, sel, prog, list platform.A11yNode
	for _, n := range nodes {
		switch n.Role {
		case platform.A11ySlider:
			slider = n
		case platform.A11yPopUpButton:
			sel = n
		case platform.A11yProgress:
			prog = n
		case platform.A11yList:
			list = n
		case platform.A11yText:
			if n.Label == "decoration" || n.Label == "a.txt" {
				t.Errorf("text shown on its own: %+v", n)
			}
		}
	}
	if !slider.HasNum || slider.Num != 0.25 || slider.Max != 1 {
		t.Errorf("slider: %+v", slider)
	}
	if sel.Value != "Large" {
		t.Errorf("select: %+v", sel)
	}
	if !prog.HasNum || prog.Num != 0.5 {
		t.Errorf("progress: %+v", prog)
	}
	b := a11yFind(t, nodes, platform.A11yListItem, "b.txt")
	if b.State&platform.A11ySelected == 0 || a11yFind(t, nodes, platform.A11yListItem, "a.txt").State&platform.A11ySelected != 0 {
		t.Errorf("list selection: %+v", nodes)
	}
	// The items are in the list (through its scroll area).
	in := false
	for p := b.Parent; p >= 0; p = nodes[p].Parent {
		in = in || nodes[p].ID == list.ID
	}
	if !in {
		t.Errorf("item not in its list: %+v", nodes)
	}
	// Parents come first; IDs are unique and stay.
	seen := map[uint32]bool{}
	for i, n := range nodes {
		if n.Parent >= i || n.ID == 0 || seen[n.ID] {
			t.Fatalf("node %d: %+v", i, n)
		}
		seen[n.ID] = true
	}
	h.show(a11yUI(false, "Ann", "b"))
	again, _ := h.w.buildA11y()
	if c := a11yFind(t, again, platform.A11yCheckbox, "Wrap lines"); c.ID != a11yFind(t, nodes, platform.A11yCheckbox, "Wrap lines").ID || c.State&platform.A11yChecked != 0 {
		t.Errorf("checkbox after: %+v", c)
	}
}

func TestA11yActions(t *testing.T) {
	h := newHarness(t, a11yUI(false, "", "a"))
	nat := &a11yNative{}
	h.w.native = nat
	h.w.syncA11y()
	if nat.sets != 1 {
		t.Fatalf("sent %d times", nat.sets)
	}
	h.w.syncA11y()
	if nat.sets != 1 {
		t.Errorf("sent again unchanged")
	}
	act := func(r platform.A11yRole, label string, a platform.A11yAction, v string, num float64) []Event {
		t.Helper()
		n := a11yFind(t, nat.nodes, r, label)
		h.w.handle(platform.A11yActionEvent{ID: n.ID, Action: a, Value: v, Num: num})
		h.frame()
		h.w.syncA11y()
		return h.events()
	}
	if ev := act(platform.A11yButton, "OK", platform.A11yPress, "", 0); !hasEvent(ev, Click{ID: "ok"}) {
		t.Errorf("press: %+v", ev)
	}
	if ev := act(platform.A11yCheckbox, "Wrap lines", platform.A11yPress, "", 0); !hasEvent(ev, Toggled{ID: "wrap", On: true}) {
		t.Errorf("toggle: %+v", ev)
	}
	if ev := act(platform.A11yTextField, "Name", platform.A11ySetValue, "Bob", 0); !hasEvent(ev, TextChanged{ID: "name", Text: "Bob"}) {
		t.Errorf("set text: %+v", ev)
	}
	var slider platform.A11yNode
	for _, n := range nat.nodes {
		if n.Role == platform.A11ySlider {
			slider = n
		}
	}
	h.w.handle(platform.A11yActionEvent{ID: slider.ID, Action: platform.A11yIncrement})
	if ev := h.events(); len(ev) == 0 || math.Abs(ev[len(ev)-1].(ValueChanged).Value-0.3) > 1e-9 {
		t.Errorf("increment: %+v", ev)
	}
	h.frame()
	h.w.syncA11y()
	if nat.focus != slider.ID {
		t.Errorf("focus %d, not the slider's %d", nat.focus, slider.ID)
	}
	if ev := act(platform.A11yListItem, "b.txt", platform.A11yPress, "", 0); !hasEvent(ev, Selected{ID: "files", Value: "b"}) {
		t.Errorf("list: %+v", ev)
	}
}

func hasEvent(evs []Event, want Event) bool {
	for _, e := range evs {
		switch w := want.(type) {
		case Click:
			if c, ok := e.(Click); ok && c.ID == w.ID {
				return true
			}
		default:
			if e == want {
				return true
			}
		}
	}
	return false
}

// A control with no name of its own takes the text before it in its row.
func TestA11yRowLabels(t *testing.T) {
	th := &DarkTheme
	field := func(label, help string, c *El) *El {
		return Row(Col(Text(label), Text(help)).Grow(1), c).Gap(8)
	}
	h := newHarness(t, Col(
		field("Font size", "Points, for new windows", Select(th, "size", Opts("12", "14"), "14")),
		field("Volume", "", Slider(th, "vol", 0.5, 0, 1, 0.1)),
		Row(Text("Wrap"), Button(th, "b", "Go"), Slider(th, "v2", 0.5, 0, 1, 0.1)), // the button's between
		SettingsView(th, &SettingsState{}, []SettingsPage{{Key: "p", Label: "P"}},
			[]Setting{{ID: "s.on", Page: "p", Label: "Bell", Description: "Ring it", Value: true}}),
	))
	nodes, _ := h.w.buildA11y()
	if s := a11yFind(t, nodes, platform.A11yPopUpButton, "Font size"); s.Desc != "Points, for new windows" {
		t.Errorf("select's description %q", s.Desc)
	}
	a11yFind(t, nodes, platform.A11ySlider, "Volume")
	for _, n := range nodes {
		if n.Role == platform.A11ySlider && n.Label == "Wrap" {
			t.Errorf("a slider took a label across a button")
		}
	}
	if s := a11yFind(t, nodes, platform.A11ySwitch, "Bell"); s.Desc != "Ring it" {
		t.Errorf("setting's description %q", s.Desc)
	}
}

func TestTipShortcut(t *testing.T) {
	for _, c := range [][3]string{
		{"Close tab (Ctrl+Shift+W)", "Close tab", "Ctrl+Shift+W"},
		{"Settings (⌘,)", "Settings", "⌘,"},
		{"Help (F1)", "Help", "F1"},
		{"Reset (to the default)", "Reset (to the default)", ""},
		{"Add", "Add", ""},
	} {
		if n, k := tipShortcut(c[0]); n != c[1] || k != c[2] {
			t.Errorf("%q: %q %q", c[0], n, k)
		}
	}
}

func TestA11yDialogName(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(Text("behind"), Modal(th, "m", true, Col(Text("Rename"), TextInput(th, "f", "x"), Button(th, "ok", "OK")))))
	nodes, _ := h.w.buildA11y()
	a11yFind(t, nodes, platform.A11yDialog, "Rename")
}
