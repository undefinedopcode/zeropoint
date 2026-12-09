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
