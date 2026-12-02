package platform

import "testing"

func TestPlainLabel(t *testing.T) {
	for in, want := range map[string]string{
		"&File": "File", "Save && &Quit": "Save & Quit", "Plain": "Plain", "End&": "End",
	} {
		if got := PlainLabel(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestKeyEquivalent(t *testing.T) {
	for _, c := range []struct {
		chord string
		key   string
		mods  uint32
	}{
		{"Ctrl+Shift+T", "t", ModCtrl | ModShift},
		{"Ctrl++", "+", ModCtrl},
		{"Ctrl+Plus", "+", ModCtrl},
		{"F5", "", 0},
		{"Alt+F12", "", ModAlt},
		{"Super+Space", " ", ModSuper},
		{"Ctrl+←", "", ModCtrl},
		{"Ctrl+Enter", "\r", ModCtrl},
		{"Del", "", 0},
		{"Ctrl+,", ",", ModCtrl},
		{"", "", 0},
		{"Ctrl+Hyper", "", 0},
	} {
		if k, m := KeyEquivalent(c.chord); k != c.key || m != c.mods {
			t.Errorf("%q: %q %b, want %q %b", c.chord, k, m, c.key, c.mods)
		}
	}
}
