package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Tab at the page's end is the window's, and from the window it's back at
// the page's start.
func TestTabOut(t *testing.T) {
	w := openThreadWindow(t, onePage(`<button id=a>a</button><iframe srcdoc="<button id=b onfocus='parent.document.title=id'>b</button>"></iframe><input id=c>
<script>addEventListener("focusin", e => document.title = e.target.id); onload = () => document.title = "up"</script>`))
	w.z.Load("https://e.com/")
	title := func(s string) {
		t.Helper()
		w.until(t, 5*time.Second, s, func() bool { return w.state.Title == s })
	}
	title("up")
	out := func(back bool) {
		t.Helper()
		w.until(t, 5*time.Second, "out", func() bool {
			for _, e := range w.state.Effects {
				if o, ok := e.(zp.WebTabbedOut); ok {
					w.state.Effects = nil
					return o.Back == back
				}
			}
			return false
		})
	}
	tab := func(m zp.Mods) { w.z.Key(zp.WebKey{Key: zp.KeyTab, Mods: m, Pressed: true}) }
	w.z.TabIn(false)
	title("a")
	tab(0)
	title("b")
	tab(0)
	title("c")
	tab(0)
	out(false)
	w.z.TabIn(true)
	tab(zp.ModShift)
	title("b")
	tab(zp.ModShift)
	title("a")
	tab(zp.ModShift)
	out(true)
}
