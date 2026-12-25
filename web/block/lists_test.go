package block

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLists(t *testing.T) {
	dir := t.TempDir()
	x := List{Key: "a", Name: "A", URL: "https://lists.test/a.txt"}
	req := &Request{URL: at("https://ads.net/a.js"), Page: at("https://www.news.org/"), Type: Script}
	const v1 = "[Adblock Plus 2.0]\n! Last modified: 25 Dec 2026 21:22 UTC\n! Expires: 2 days\n||ads.net^\n"
	var asked atomic.Int64
	var answer atomic.Value
	answer.Store(v1)
	open := func() *Lists {
		l := NewLists(dir)
		l.get = func(_ context.Context, u, since string) (io.ReadCloser, error) {
			asked.Add(1)
			switch a := answer.Load().(string); {
			case a == "":
				return nil, errors.New("no network")
			case a == "same" && since == "Fri, 25 Dec 2026 21:22:00 GMT":
				return nil, errUnchanged
			default:
				return io.NopCloser(strings.NewReader(a)), nil
			}
		}
		t.Cleanup(l.Close)
		return l
	}
	until := func(what string, f func() bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); !f(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("never %s", what)
			}
		}
	}
	l := open()
	if l.Check(req).Block {
		t.Error("blocked with no lists")
	}
	l.Use(x)
	until("fetched", func() bool { s := l.Status(); return s.Rules == 1 && !s.Busy && !s.Updated.IsZero() })
	if !l.Check(req).Block {
		t.Error("not blocked")
	}
	l.SiteOff([]string{"news.org"})
	if l.Check(req).Block || l.Hide(req.Page, nil) != nil {
		t.Error("blocked on a site it's off for")
	}
	l.SiteOff(nil)
	l.Use()
	if l.Check(req).Block {
		t.Error("blocked when off")
	}

	// Another run: at once, from the folder, not fetched.
	asked.Store(0)
	l = open()
	l.Use(x)
	if !l.Check(req).Block {
		t.Error("the first request of a run wasn't blocked")
	}
	time.Sleep(20 * time.Millisecond)
	if asked.Load() != 0 {
		t.Error("fetched a list that's new")
	}

	// Old: fetched again; what isn't a list, or fails, leaves the one there is.
	for _, a := range []string{"<html>Sign in to the hotel's network", "", "same", v1 + "||more.net^\n"} {
		answer.Store(a)
		asked.Store(0)
		l.Update()
		until("asked again", func() bool { s := l.Status(); return asked.Load() == 1 && !s.Busy && s.Rules > 0 })
		if !l.Check(req).Block {
			t.Errorf("%q: not blocked any more", a)
		}
		bad := a == "" || a[0] == '<'
		if err := l.Status().Err; (err != nil) != bad {
			t.Errorf("%q: %v", a, err)
		}
		st, _ := os.Stat(l.file(x))
		if old := time.Since(st.ModTime()) > time.Hour; old != bad {
			t.Errorf("%q: old %v", a, old)
		}
	}
	if n := l.Status().Rules; n != 2 {
		t.Errorf("%d rules", n)
	}
}
