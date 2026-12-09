package desktop

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

func TestDark(t *testing.T) {
	light := Palette{Window: zp.Hex("#eff0f1"), Button: zp.Hex("#fcfcfc"), View: zp.Hex("#ffffff"), Titlebar: zp.Hex("#dee0e2"),
		Text: zp.Hex("#232629"), TextDim: zp.Hex("#707d8a")}
	for _, c := range []struct {
		name string
		a    Appearance
		want bool
	}{
		{"unread", Appearance{}, true},
		{"says dark", Appearance{Scheme: Dark}, true},
		{"says light", Appearance{Scheme: Light}, false},
		{"no preference, a light scheme", Appearance{Palette: light}, false},
	} {
		if got := c.a.Dark(); got != c.want {
			t.Errorf("%s: dark %v", c.name, got)
		}
	}
}

func TestAppTheme(t *testing.T) {
	g := Appearance{Desktop: "GNOME", Scheme: Light, Font: Font{Family: "Cantarell", Points: 11}}.AppTheme()
	if g.Look != zp.LookGnome || !g.IsLight() || g.Font != "Cantarell" {
		t.Errorf("GNOME, light: look %v, light %v, font %q", g.Look, g.IsLight(), g.Font)
	}
	if d := (Appearance{Desktop: "GNOME", Scheme: Dark}).AppTheme(); d.IsLight() {
		t.Error("GNOME, dark: light")
	}
	u := Appearance{}.AppTheme()
	if u.Look != zp.LookZeropoint || u.IsLight() {
		t.Errorf("unread: look %v, light %v", u.Look, u.IsLight())
	}
	pink := zp.Hex("#ff2d55")
	if a := (Appearance{Accent: pink}).AppTheme(); a.Accent != pink {
		t.Errorf("accent %v", a.Accent)
	}
}
