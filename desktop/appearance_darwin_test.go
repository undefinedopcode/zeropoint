package desktop

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// AppKit resolves the system's colors in either appearance: the window
// white or #1e1e1e, labels opaque over it and darker or lighter.
func TestMacSystemColors(t *testing.T) {
	for _, dark := range []bool{false, true} {
		c := macSystemColors(dark)
		if c.window.A != 1 || c.label.A != 1 || c.separator.A != 1 {
			t.Fatalf("dark %v: %+v", dark, c)
		}
		light := c.window.R > 0.9
		if light == dark {
			t.Errorf("dark %v: the window is %+v", dark, c.window)
		}
		if (c.label.R < c.window.R) != !dark {
			t.Errorf("dark %v: the label %+v doesn't stand out from the window %+v", dark, c.label, c.window)
		}
	}
}

// A Mac's default theme is its version's look in its colors.
func TestMacAppTheme(t *testing.T) {
	a, err := ReadAppearance()
	if err != nil {
		t.Fatal(err)
	}
	th := a.AppTheme()
	if th.Look != zp.PlatformLook() || th.IsLight() == a.Dark() {
		t.Errorf("look %v (want %v), light %v, dark %v", th.Look, zp.PlatformLook(), th.IsLight(), a.Dark())
	}
}
