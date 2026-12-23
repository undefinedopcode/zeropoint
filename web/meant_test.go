package web

import (
	"strings"
	"testing"
)

// A calculation a script sets reads back to six digits, but isn't laid
// out as that.
func TestSetCalcExact(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://w.test/": "<div style='width:1200px'><div id=a></div></div>"}}, "https://w.test/")
	got := eval(t, z, `a.style.width = 'calc(100% / 6)';
		a.style.color = 'color-mix(in hsl, hsl(120 50% 50%), hsl(none 20% 20%))';
		a.style.width + ' ' + a.getBoundingClientRect().width + ' ' + getComputedStyle(a).color`)
	if want := "calc(16.6667%) 200 color(srgb 0.2275 0.4725 0.2275)"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// A script's new style sheet doesn't keep what it changes with it from
// transitioning.
func TestTransitionWithNewSheet(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://w.test/": "<style>div{opacity:1;transition:opacity 10s -5s linear}</style><div id=a></div>"}}, "https://w.test/")
	got := eval(t, z, `getComputedStyle(a).opacity;
		var s = document.createElement('style'); s.textContent = '.x { opacity: 0 }'; document.head.append(s);
		a.className = 'x'; getComputedStyle(a).opacity`)
	if !strings.HasPrefix(got, "0.49") && got != "0.5" {
		t.Errorf("halfway: %s", got)
	}
}
