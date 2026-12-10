package zeropoint

import "testing"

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
