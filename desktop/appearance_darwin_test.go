package desktop

import "testing"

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
