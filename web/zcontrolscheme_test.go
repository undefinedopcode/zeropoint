package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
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

// Fields are in the page's scheme, or the app's where its colour shows.
func TestFieldSchemes(t *testing.T) {
	light, dark := zp.LightTheme, zp.DarkTheme
	for _, c := range []struct {
		body, css string
		app       *zp.Theme
		themed    bool
		dark      bool
	}{
		{"", "", &light, false, false}, {"", "", &dark, false, false},
		{"", "color-scheme:dark", &light, false, true}, {"", "color-scheme:dark", &dark, false, true},
		{"", "", &dark, true, true}, {"", "", &light, true, false},
		{"background:#fff", "", &dark, true, false}, {"background:#222", "", &light, true, false},
		{"", "color-scheme:light", &dark, true, false}, {"", "color-scheme:dark", &light, true, true},
	} {
		z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><body style="` + c.body + `"><div style="` + c.css + `"><input id=a></div>`}}, "https://e.com/")
		if c.themed {
			z.SetTheme(c.app)
		}
		z.Settle(testText, 400, 300, time.Second)
		z.relayout()
		z.page.Theme = z.theme // (as painting sets it)
		if got := darkAt(c.app, z.page, style.Of(z.cur.dom.ByID("a"))); got != c.dark {
			t.Errorf("body %q, %q, app light %v, themed %v: dark %v", c.body, c.css, c.app.IsLight(), c.themed, got)
		}
	}
}
