package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// A control's in the colour scheme of where it is, whatever the app's.
func TestControlsTakeTheirScheme(t *testing.T) {
	light, dark := zp.LightTheme, zp.DarkTheme
	light.Accent, light.FontSize, light.Font = zp.Hex("#ff8800"), 17, "Inter"
	for _, c := range []struct {
		t    *zp.Theme
		dark bool
	}{{&light, false}, {&light, true}, {&dark, false}, {&dark, true}} {
		s := inScheme(c.t, c.dark)
		if s.IsLight() == c.dark || s.Accent != c.t.Accent || s.FontSize != c.t.FontSize || s.Font != c.t.Font || s.Look != c.t.Look {
			t.Errorf("light app %v, dark %v: light %v, accent %v, font %s %v", c.t.IsLight(), c.dark, s.IsLight(), s.Accent, s.Font, s.FontSize)
		}
		if c.t.IsLight() != c.dark && s != c.t {
			t.Error("a theme already in the scheme isn't kept")
		}
	}
	if light.Window != zp.LightTheme.Window || zp.DarkTheme.FontSize == 17 {
		t.Error("the app's theme written through")
	}
}
