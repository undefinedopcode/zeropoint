package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A scrollbar's thumb shows on the background behind it: dark on light,
// light on dark (GitHub's dark #0d1117), the page's own colour if it
// gives one.
func TestBarLookContrasts(t *testing.T) {
	white := style.Color{R: 1, G: 1, B: 1, A: 1}
	dark := style.Color{R: 0x0d / 255.0, G: 0x11 / 255.0, B: 0x17 / 255.0, A: 1}
	if _, c := BarLook(nil, false, white); c.R != 0 || c.A < 0.3 {
		t.Errorf("on white: %+v, want a dark thumb", c)
	}
	_, c := BarLook(nil, false, dark)
	if c.R != 1 || c.A < 0.3 {
		t.Errorf("on %+v: %+v, want a light thumb", dark, c)
	}
	if _, h := BarLook(nil, true, dark); h.A <= c.A {
		t.Errorf("hot thumb %+v isn't stronger than %+v", h, c)
	}
	s := &style.Style{}
	s.ScrollbarColor.Set = true
	s.ScrollbarColor.Thumb = style.Color{R: 1, A: 1}
	if _, c := BarLook(s, true, dark); c.R != 1 || c.G != 0 {
		t.Errorf("scrollbar-color: %+v, want red", c)
	}
}
