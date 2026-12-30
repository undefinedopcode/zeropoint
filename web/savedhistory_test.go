package web

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// unloaded is an engine that's shown nothing yet.
func unloaded(t *testing.T, s *site) *Zero {
	z := NewZero(ZeroOptions{Fetcher: s, Scripts: true})
	t.Cleanup(z.Close)
	return z
}

// A history kept is another engine's: its page where it was scrolled, and
// Back and Forward to the others.
func TestSavedHistory(t *testing.T) {
	long := `<!doctype html><title>Long</title><body style="margin:0"><div style="height:3000px"></div>`
	pages := &site{all: long}
	rest := func(z *Zero) {
		end := time.Now().Add(5 * time.Second)
		for i := 0; i < 4 || z.Status().Loading && time.Now().Before(end); i++ {
			z.Settle(testText, 800, 600, 100*time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
	}
	z := scripted(t, pages, "https://e.com/1")
	for _, s := range []string{`scrollTo(0, 900)`, `location.href = "/2"`, `scrollTo(0, 400); history.pushState({a: 1}, "", "/2b")`, `scrollTo(0, 500)`, `location.href = "/3"`, `scrollTo(0, 70)`} {
		z.hist.joint.touch()
		eval(t, z, s)
		rest(z)
	}
	z.Back()
	rest(z)
	show := func(l []SavedPage, at int) string {
		var s []string
		for i, p := range l {
			w := fmt.Sprintf("%s@%v", strings.TrimPrefix(p.URL, "https://e.com/"), p.Y)
			if i == at {
				w = "[" + w + "]"
			}
			s = append(s, w)
		}
		return strings.Join(s, " ")
	}
	l, at := z.SavedHistory()
	if got := show(l, at); got != "1@900 2@400 [2b@500] 3@70" {
		t.Fatal(got)
	}

	y := unloaded(t, pages)
	y.RestoreHistory(l, at)
	rest(y)
	is := func(want string) {
		t.Helper()
		if got := eval(t, y, `location.pathname + " " + scrollY + " " + history.length + " " + history.state`); got != want {
			t.Errorf("at %s, want %s", got, want)
		}
	}
	is("/2b 500 4 null")
	if l, at := y.SavedHistory(); show(l, at) != "1@900 2@400 [2b@500] 3@70" {
		t.Error("kept again:", show(l, at))
	}
	s := y.Status()
	if !s.CanBack || !s.CanForward {
		t.Errorf("%+v", s)
	}
	y.Back()
	rest(y)
	is("/2 400 4 null")
	y.Back()
	rest(y)
	is("/1 900 4 null")
	if y.Status().CanBack {
		t.Error("something before the first")
	}
	y.Forward()
	rest(y)
	y.Forward()
	rest(y)
	y.Forward()
	rest(y)
	is("/3 70 4 null")
	y.Back()
	rest(y)
	eval(t, y, `location.href = "/4"`)
	rest(y)
	is("/4 0 4 null") // (what was forward is gone)
}

func TestSavedHistoryMost(t *testing.T) {
	z := unloaded(t, &site{all: "x"})
	if l, at := z.SavedHistory(); len(l) != 0 || at != 0 {
		t.Errorf("nowhere yet: %v at %d", l, at)
	}
	var l []SavedPage
	for i := range 80 {
		l = append(l, SavedPage{URL: fmt.Sprintf("https://e.com/%d", i)})
	}
	for _, c := range []struct {
		at          int
		first, want string
	}{{79, "30", "79"}, {10, "0", "10"}, {40, "0", "40"}, {60, "11", "60"}} {
		z := unloaded(t, &site{all: "x"})
		z.RestoreHistory(l, c.at)
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		got, at := z.SavedHistory()
		if len(got) != 50 || got[0].URL != "https://e.com/"+c.first || got[at].URL != "https://e.com/"+c.want {
			t.Errorf("at %d: %d pages from %s, at %s", c.at, len(got), got[0].URL, got[at].URL)
		}
	}
}

// A page restored that can't be loaded yet keeps where it was scrolled,
// and is there once it's reloaded.
func TestSavedHistoryFails(t *testing.T) {
	s := &site{pages: map[string]string{}}
	z := unloaded(t, s)
	l := []SavedPage{{URL: "https://e.com/a"}, {URL: "https://e.com/b", Y: 700}}
	z.RestoreHistory(l, 1)
	rest := func() {
		end := time.Now().Add(5 * time.Second)
		for i := 0; i < 4 || z.Status().Loading && time.Now().Before(end); i++ {
			z.Settle(testText, 800, 600, 100*time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
	}
	rest()
	if got, at := z.SavedHistory(); len(got) != 2 || at != 1 || got[1].Y != 700 {
		t.Fatalf("%+v at %d", got, at)
	}
	s.pages["https://e.com/b"] = `<!doctype html><body style="margin:0"><div style="height:3000px">`
	z.Reload()
	rest()
	if got := eval(t, z, `scrollY + " " + history.length`); got != "700 2" {
		t.Error(got)
	}
	eval(t, z, `scrollTo(0, 90)`)
	rest()
	if got, _ := z.SavedHistory(); got[1].Y != 90 {
		t.Errorf("%+v", got)
	}
}

// The same of an engine with a goroutine of its own, asked meanwhile.
func TestSavedHistoryThreaded(t *testing.T) {
	long := `<!doctype html><title>Long</title><body style="margin:0"><div style="height:3000px"></div><script>setInterval(() => scrollBy(0, 1), 1)</script>`
	w := openThreadWindow(t, &site{all: long})
	w.z.RestoreHistory([]SavedPage{{URL: "https://e.com/1", Y: 100}, {URL: "https://e.com/2", Y: 1500}}, 1)
	y := float32(1500)
	w.until(t, 5*time.Second, "scrolled on", func() bool {
		l, at := w.z.SavedHistory()
		if len(l) != 2 || at != 1 || l[0].Y != 100 || l[1].Y < y {
			t.Fatalf("%+v at %d, after %v", l, at, y)
		}
		y = l[1].Y
		return y > 1520
	})
	w.z.Back()
	w.until(t, 5*time.Second, "back", func() bool { l, at := w.z.SavedHistory(); return at == 0 && l[0].Y > 110 && l[1].Y >= y })
}
