package web

import (
	"testing"
	"time"
)

// <meta name=color-scheme> is the page's scheme where color-scheme is
// normal: its system colours, controls and the canvas under it.
func TestMetaColorScheme(t *testing.T) {
	for _, dark := range []bool{false, true} {
		z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><meta name=color-scheme content="light,dark"><meta id=m name=color-scheme content=dark><body>x`}}, "https://e.com/", func(o *ZeroOptions) { o.Dark = dark })
		z.Settle(testText, 800, 600, time.Second)
		for _, c := range []struct {
			do          string
			light, dark bool // is it dark, by what the person prefers
		}{
			{`0`, true, true},
			{`m.content = "light dark"`, false, true},
			{`m.content = "light"`, false, false},
			{`m.content = "dark"`, true, true},
			{`m.removeAttribute("name")`, false, false},
			{`m.name = "color-scheme"; m.remove()`, false, false},
			{`document.body.innerHTML = "<meta name=color-scheme content=dark>"`, true, true},
			{`document.documentElement.style.colorScheme = "light dark"`, false, true},
		} {
			eval(t, z, c.do+`; 0`)
			want := c.light
			if dark {
				want = c.dark
			}
			if got := eval(t, z, `getComputedStyle(document.documentElement).color == "rgb(255, 255, 255)"`) == "true"; got != want {
				t.Errorf("prefers dark %v, %s: dark text %v", dark, c.do, !got)
			}
			z.Settle(testText, 800, 600, time.Second)
			if got := z.page.Base().R < 0.5; got != want {
				t.Errorf("prefers dark %v, %s: a dark canvas: %v", dark, c.do, got)
			}
		}
	}
}
