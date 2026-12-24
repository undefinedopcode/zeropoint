package web

import (
	"strings"
	"testing"
	"time"
)

// A panic on a page's goroutine ends that page, not the program: it says
// so, what was posted after goes on, and it can be loaded again.
func TestPageCrash(t *testing.T) {
	w := openThreadWindow(t, onePage(`<title>fine</title><p>hello<script>addEventListener("pagehide", () => { window.hid = 1 })</script>`))
	w.z.Load("https://e.com/")
	loaded := func() bool { return w.state.Title == "fine" }
	w.until(t, 3*time.Second, "loaded", loaded)
	for range 2 {
		ran := make(chan bool, 1)
		w.z.post(func() {
			w.z.post(func() { ran <- true })
			var p *Zero
			p.scrollY++ // (a bug)
		})
		w.until(t, 3*time.Second, "says it crashed", func() bool { return w.state.Title == "This page crashed" && len(w.l.Glyphs) > 20 })
		select {
		case <-ran:
		case <-time.After(time.Second):
			t.Fatal("what was posted after it was lost")
		}
		if u := w.state.URL; !strings.HasPrefix(u, "https://") {
			t.Errorf("address %q", u)
		}
		w.z.Reload()
		w.until(t, 3*time.Second, "loaded again", loaded)
	}
	// (again, by another way)
	w.z.post(func() { panic("while drawing") })
	w.until(t, 3*time.Second, "says it crashed", func() bool { return w.state.Title == "This page crashed" })
}
