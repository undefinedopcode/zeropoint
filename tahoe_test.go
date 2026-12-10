package zeropoint

import (
	"slices"
	"testing"
)

// Tahoe's controls are as macOS 26 draws them (measured in its AppKit):
// its own palette, faces a fill alone, regular controls rounded
// rectangles and large ones capsules, 16px check boxes, 54×24 switches
// with a pill knob, a 20×16 slider knob.
func TestTahoeControls(t *testing.T) {
	for _, dark := range []bool{false, true} {
		th := LookTahoe.Theme(dark)
		tt := &th
		if want := map[bool]Color{false: Hex("#ffffff"), true: Hex("#1e1e1e")}[dark]; th.Window != want {
			t.Errorf("dark %v: the window is %v, want %v", dark, th.Window, want)
		}
		b := Button(tt, "b", "Cancel")
		if b.style.Background != macControlFill(tt) || b.style.BorderColor != Transparent || len(b.style.Shadows) != 0 {
			t.Errorf("dark %v: a button's face %+v", dark, b.style)
		}
		if b.style.Radius[0] != 6 {
			t.Errorf("a regular button's radius is %v", b.style.Radius[0])
		}
		if r := Button(tt, "l", "Large").Large().style.Radius[0]; r != 14 {
			t.Errorf("a large button's radius is %v, want a capsule's", r)
		}
		if p := PrimaryButton(tt, "p", "OK"); p.style.BorderColor != Transparent || len(p.style.Shadows) != 0 {
			t.Errorf("the default button has an edge or shadow")
		}
	}
	th := LookTahoe.Theme(false)
	tt := &th
	box := macCheckBox(tt, false)
	if box.style.Width.v != 16 || box.style.Background != tt.Text.WithAlpha(0.1) {
		t.Errorf("an unchecked box: %vpx, %v", box.style.Width.v, box.style.Background)
	}
	track := switchTrack(tt, true, false)
	knob := track.kids[0]
	if track.style.Width.v != 54 || track.style.Height.v != 24 || knob.style.Width.v != 32 || knob.style.Height.v != 20 {
		t.Errorf("the switch is %v×%v, its knob %v×%v", track.style.Width.v, track.style.Height.v, knob.style.Width.v, knob.style.Height.v)
	}
	if m := macM(tt); m.knobW != 20 || m.knobH != 16 {
		t.Errorf("the slider's knob is %v×%v", m.knobW, m.knobH)
	}
	// Sequoia's stay as they were.
	sq := LookMac.Theme(false)
	if s := switchTrack(&sq, true, false); s.style.Width.v != 38 {
		t.Errorf("Sequoia's switch changed: %v", s.style.Width.v)
	}
	if b := Button(&sq, "b", "B"); b.style.Background != white {
		t.Errorf("Sequoia's button face changed")
	}
}

func TestHelpButton(t *testing.T) {
	for _, l := range []Look{LookZeropoint, LookTahoe} {
		th := l.Theme(false)
		b := HelpButton(&th, "help")
		if b.style.Width.v != b.style.Height.v || b.style.Radius[0] != b.style.Width.v/2 {
			t.Errorf("%v: the help button isn't round: %v×%v r %v", l, b.style.Width.v, b.style.Height.v, b.style.Radius[0])
		}
	}
}

// Tahoe's toolbars are 52px, their items on glass and 36 tall, as
// AppKit's (26.7): an icon button a 37 by 36 capsule, a push button a
// capsule, a group one capsule of 36px slots with lines between; a
// sidebar toggle in the sidebar stays a plain icon.
func TestTahoeToolbar(t *testing.T) {
	th := LookTahoe.Theme(false)
	tt := &th
	if h := tt.ToolbarHeight(); h != 52 {
		t.Errorf("Tahoe's toolbar is %v tall", h)
	}
	if sq := LookMac.Theme(false); sq.ToolbarHeight() != sq.TitleHeight() {
		t.Errorf("Sequoia's toolbar isn't its title bar's height")
	}
	icon, btn := IconButton(tt, "i", IconPlus), Button(tt, "b", "Inbox")
	g1, g2 := IconButton(tt, "g1", IconPlus), IconButton(tt, "g2", IconMinus)
	group := ToolbarGroup(tt, g1, g2)
	bar := ContentToolbar(tt, Row(group, icon, btn))
	if bar.style.Height.v != 52 {
		t.Errorf("the toolbar is %v tall", bar.style.Height.v)
	}
	if icon.style.Background != macGlass(tt) || icon.style.Width.v != 37 || icon.style.Height.v != 36 || icon.style.Radius[0] != 18 {
		t.Errorf("the icon button isn't a glass capsule: %v×%v r %v", icon.style.Width.v, icon.style.Height.v, icon.style.Radius[0])
	}
	if group.style.Background != macGlass(tt) || group.style.Height.v != 36 || len(group.kids) != 3 {
		t.Errorf("the group: %v tall, %d kids", group.style.Height.v, len(group.kids))
	}
	if g1.style.Background == macGlass(tt) || g1.style.Width.v+g1.style.Margin.Left+g1.style.Margin.Right != 36 || g1.style.Height.v != 28 {
		t.Errorf("a group's button: %v×%v, margins %v", g1.style.Width.v, g1.style.Height.v, g1.style.Margin)
	}
	if btn.style.Background != macGlass(tt) || btn.style.Height.v != 36 {
		t.Errorf("the push button isn't a glass capsule")
	}
	if tog := SidebarToggle(tt, "sb", true); tog.style.Background == tt.Pressed {
		t.Errorf("Tahoe's sidebar toggle shows a pressed background")
	}
}

// A Shell in Tahoe shows its subtitle under the title.
func TestTahoeSubtitle(t *testing.T) {
	th := LookTahoe.Theme(false)
	h := newHarness(t, Shell(&th, Nav{ID: "nav"}, ShellOpts{Title: "Music", Subtitle: "14 songs"}, Col()).W(Px(900)).H(Px(500)))
	found := false
	h.w.tree.walk(func(n *node) bool {
		if n.el.text == "14 songs" && n.abs.W > 0 {
			found = true
		}
		return !found
	})
	if !found {
		t.Error("no subtitle")
	}
}

// In Tahoe's toolbar, icon buttons side by side share one capsule, as
// AppKit's do; a ToolbarSpace parts them, and one alone is its own. A
// button's own colour (a toggle's accent) stays.
func TestTahoeToolbarRuns(t *testing.T) {
	th := LookTahoe.Theme(true)
	tt := &th
	a, b := IconButton(tt, "a", IconPlus), IconButton(tt, "b", IconMinus).Fg(tt.Accent)
	c, d := IconButton(tt, "c", IconPlus), IconButton(tt, "d", IconPlus)
	row := Row(a, b, ToolbarSpace(tt), c, Text("x"), d)
	ContentToolbar(tt, row)
	if len(row.kids) != 5 || !slices.Contains(row.kids[0].classes, "toolbar-platter") || len(row.kids[0].kids) != 2 {
		t.Fatalf("kids %d, first %v", len(row.kids), row.kids[0].classes)
	}
	if row.style.Gap != 8 {
		t.Errorf("gap %v", row.style.Gap)
	}
	if a.style.Background == macGlass(tt) || a.style.Foreground != tt.Text || b.style.Foreground != tt.Accent {
		t.Errorf("in the capsule: a's fill %v, a's fg %v, b's fg %v", a.style.Background, a.style.Foreground, b.style.Foreground)
	}
	for _, k := range []*El{c, d} {
		if k.style.Background != macGlass(tt) || k.style.Width.v != 37 {
			t.Errorf("a lone button isn't its own capsule: %v", k.style.Width.v)
		}
	}
	// Done twice (an El shown again), it's the same.
	ContentToolbar(tt, row)
	if len(row.kids) != 5 || len(row.kids[0].kids) != 2 {
		t.Fatalf("again: %d kids", len(row.kids))
	}
}

// Short of room, a shared capsule leaves its buttons out by their
// Collapse, and goes when they all have.
func TestTahoeToolbarRunCollapse(t *testing.T) {
	th := LookTahoe.Theme(true)
	tt := &th
	view := func(w float32) *El {
		btns := []*El{IconButton(tt, "a", IconPlus).Collapse(2), IconButton(tt, "b", IconPlus).Collapse(3), IconButton(tt, "c", IconPlus).Collapse(2)}
		return Col(ContentToolbar(tt, Row(Text("Title").Shrink(0), btns[0], btns[1], btns[2]).Grow(1))).W(Px(w))
	}
	h := newHarness(t, view(600))
	var platter *node
	shown := func() (out []string) {
		if platter != nil && platter.gone() {
			return nil
		}
		for _, id := range []string{"a", "b", "c"} {
			if n := h.node(id); n != nil && !n.gone() && n.abs.W > 0 {
				out = append(out, id)
			}
		}
		return out
	}
	if got := shown(); len(got) != 3 {
		t.Fatalf("wide: %v", got)
	}
	h.w.tree.walk(func(n *node) bool {
		if slices.Contains(n.el.classes, "toolbar-platter") {
			platter = n
		}
		return platter == nil
	})
	if platter == nil || platter.abs.H != 36 {
		t.Fatal("no 36px capsule")
	}
	full := platter.abs.W
	h.show(view(140))
	h.frame()
	got := shown()
	if len(got) == 0 || len(got) == 3 || got[0] != "b" && len(got) == 1 {
		t.Fatalf("narrow: %v (capsule %v of %v)", got, platter.abs.W, full)
	}
	if len(got) == 1 && got[0] != "b" {
		t.Errorf("the higher Collapse went first: %v", got)
	}
	h.show(view(60))
	h.frame()
	if got := shown(); len(got) != 0 || !platter.gone() {
		t.Errorf("very narrow: %v, capsule %v wide", got, platter.abs.W)
	}
}
