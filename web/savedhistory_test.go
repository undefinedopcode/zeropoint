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
		for range 4 {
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
