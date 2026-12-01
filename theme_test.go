package zeropoint

import "testing"

// SetTheme: the window draws in the new theme, and its style sheet's
// variables are compiled again from it.
func TestSetTheme(t *testing.T) {
	ss, err := ParseStyleSheet(`.x { background: var(--accent); }`)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, Col(Col().ID("x").Class("x").W(Px(20)).H(Px(20))))
	h.w.setSheet(ss)
	h.frame()
	if bg := h.node("x").style.Background; bg != DarkTheme.Accent {
		t.Fatalf("before %v", bg)
	}
	lt := LightTheme
	h.w.SetTheme(&lt)
	lt.Accent = Hex("#ff0000") // a copy was taken
	h.w.sync()
	h.frame()
	if h.w.theme.Window != LightTheme.Window {
		t.Fatal("theme not taken")
	}
	if bg := h.node("x").style.Background; bg != LightTheme.Accent {
		t.Fatalf("after %v, want %v", bg, LightTheme.Accent)
	}
}

// The light theme's helpers go the other way from the dark's.
func TestThemeLightness(t *testing.T) {
	d, l := DarkTheme, LightTheme
	if d.IsLight() || !l.IsLight() {
		t.Fatal("lightness")
	}
	if d.Raise(d.Surface, 0.1).luminance() <= d.Surface.luminance() || l.Raise(l.Surface, 0.1).luminance() >= l.Surface.luminance() {
		t.Fatal("raise")
	}
	if d.Sunken().luminance() >= d.Window.luminance() || l.Sunken().luminance() <= l.Window.luminance() {
		t.Fatal("sunken")
	}
	for _, th := range []*Theme{&d, &l} {
		if c := th.Text.Contrast(th.Window); c < 7 {
			t.Errorf("text contrast %.1f", c)
		}
		if c := th.TextDim.Contrast(th.Surface); c < 3 {
			t.Errorf("dim contrast %.1f", c)
		}
	}
	// A terminal's background: darker than a dark window, lighter than
	// a light one.
	if d.TermBg().luminance() >= d.Window.luminance() || l.TermBg().luminance() <= l.Window.luminance() {
		t.Fatal("terminal background")
	}
	// A terminal takes the theme's monospace font and size.
	m := d
	m.Mono, m.MonoSize = "Hack", 15
	if e := Terminal(&m, "t", nil); e.style.Font != "Hack" || e.style.FontSize != 15 {
		t.Fatalf("terminal %q %v", e.style.Font, e.style.FontSize)
	}
}
