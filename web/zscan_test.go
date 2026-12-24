package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// scanServer serves page a piece at a time, each when it's let, and
// counts what's asked for.
type scanServer struct {
	*httptest.Server
	more chan bool
	mu   sync.Mutex
	got  map[string]int
	hdr  map[string]http.Header
}

func newScanServer(t *testing.T, csp string, pieces ...string) *scanServer {
	s := &scanServer{more: make(chan bool), got: map[string]int{}, hdr: map[string]http.Header{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.got[r.URL.Path]++
		s.hdr[r.URL.Path] = r.Header
		s.mu.Unlock()
		if r.URL.Path != "/" {
			ct := "text/css"
			switch {
			case strings.HasSuffix(r.URL.Path, ".js"):
				ct = "text/javascript"
			case strings.HasSuffix(r.URL.Path, ".png"):
				ct = "image/png"
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Cache-Control", "no-store")
			if ct == "text/javascript" {
				fmt.Fprintf(w, "window.ran = (window.ran || '') + ' %s'", r.URL.Path[1:])
			}
			return
		}
		w.Header().Set("Content-Type", "text/html")
		if csp != "" {
			w.Header().Set("Content-Security-Policy", csp)
		}
		for i, p := range pieces {
			if i > 0 {
				<-s.more
			}
			io.WriteString(w, p)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *scanServer) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var l []string
	for k, n := range s.got {
		if k != "/" && k != "/favicon.ico" {
			l = append(l, fmt.Sprintf("%s:%d", k[1:], n))
		}
	}
	slices.Sort(l)
	return l
}

func (s *scanServer) wait(t *testing.T, want string) {
	t.Helper()
	got := ""
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if got = strings.Join(s.asked(), " "); got == want {
			return
		}
	}
	t.Fatalf("asked for %s\nwant %s", got, want)
}

// What a page needs is asked for as its HTML arrives, once.
func TestPreloadScan(t *testing.T) {
	s := newScanServer(t, "", `<!doctype html><head><base href="/d/"><meta name=referrer content=no-referrer>
<link rel=stylesheet href=a.css><script src="a.js"></script><script defer src=/defer.js></script><script type=module src=/mod.js></script>
<script type=text/template src=no1.js></script><script nomodule src=no2.js></script><link rel=preload as=script href=/pre.js>
<!-- <script src=no3.js></script> --><noscript><link rel=stylesheet href=no4.css></noscript>
<template><script src=no5.js></script></template><script>var s = "<script src=no6.js>";</script><scr`,
		`ipt src=/cut.js></script></head><body><img src=/i.png><img loading=lazy src=no7.png><script>/* <img src=no8.png>`,
		` */</script><script src=/end.js></script><script src=/pre.js></script>`)
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	t.Cleanup(z.Close)
	z.Load(s.URL + "/")
	first := "d/a.css:1 d/a.js:1 defer.js:1 mod.js:1 pre.js:1"
	s.wait(t, first)
	s.more <- true
	s.wait(t, "cut.js:1 "+first[:strings.Index(first, "mod.js")]+"i.png:1 mod.js:1 pre.js:1")
	s.more <- true
	if !z.WaitLoaded(3 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, time.Second)
	waitJS(t, z, `document.readyState === "complete"`)
	if got := eval(t, z, `ran`); got != " d/a.js cut.js end.js pre.js defer.js mod.js" {
		t.Errorf("ran%s", got)
	}
	z.Settle(testText, 800, 600, 200*time.Millisecond)
	s.wait(t, "cut.js:1 d/a.css:1 d/a.js:1 d/no7.png:1 defer.js:1 end.js:1 i.png:1 mod.js:1 pre.js:1")
	for p, h := range s.hdr {
		if p != "/" && p != "/favicon.ico" && p != "/d/a.css" && h.Get("Referer") != "" {
			t.Errorf("%s: Referer %q", p, h.Get("Referer"))
		}
	}
	if got := eval(t, z, `performance.getEntriesByType("resource").filter(e => /cut|i.png|a.css/.test(e.name)).map(e => e.name.split("/").pop() + ":" + e.initiatorType + ":" + e.renderBlockingStatus).sort().join()`); got != "a.css:link:blocking,cut.js:script:blocking,i.png:img:non-blocking" {
		t.Errorf("entries: %s", got)
	}
}

// What the page's policy refuses isn't asked for.
func TestPreloadScanCSP(t *testing.T) {
	s := newScanServer(t, "script-src 'nonce-x'; img-src 'none'", `<!doctype html><script src=no.js></script><script nonce=x src=yes.js></script><img src=no.png><link rel=stylesheet href=s.css>`, `<p>x`)
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	t.Cleanup(z.Close)
	z.Load(s.URL + "/")
	s.wait(t, "s.css:1 yes.js:1")
	time.Sleep(20 * time.Millisecond)
	s.wait(t, "s.css:1 yes.js:1")
	s.more <- true
}

// Those waiting for a turn at a host have it by how urgent they are.
func TestHostTurns(t *testing.T) {
	f := &NetFetcher{PerHost: 1}
	ctx := context.Background()
	first, _ := f.slot(ctx, "h", prioLow)
	var mu sync.Mutex
	var got []string
	var wg sync.WaitGroup
	wait := func(name string, p priority) {
		f.mu.Lock()
		n := len(f.hosts["h"].waiting)
		f.mu.Unlock()
		wg.Go(func() {
			done, _ := f.slot(ctx, "h", p)
			mu.Lock()
			got = append(got, name)
			mu.Unlock()
			done()
			done() // (once is enough)
		})
		for {
			f.mu.Lock()
			m := len(f.hosts["h"].waiting)
			f.mu.Unlock()
			if m > n {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait("img1", prioLow)
	wait("img2", prioLow)
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.slot(gone, "h", prioHighest); err == nil {
		t.Error("a turn for one that's gone")
	}
	wait("css", prioHighest)
	wait("js", prioHigh)
	first()
	wg.Wait()
	if s := strings.Join(got, " "); s != "css js img1 img2" {
		t.Errorf("turns: %s", s)
	}
	if g := f.hosts["h"]; g.busy != 0 || len(g.waiting) != 0 {
		t.Errorf("left: %d busy, %d waiting", g.busy, len(g.waiting))
	}
}

// Priorities are Chrome 159's (recorded over HTTP/2).
func TestPriorityHeader(t *testing.T) {
	for _, c := range []struct {
		r    Request
		want string
	}{
		{Request{Dest: "document"}, "u=0, i"}, {Request{Dest: "iframe"}, "u=0, i"}, {Request{Dest: "style"}, "u=0"},
		{Request{Dest: "font"}, "u=0"}, {Request{Dest: "font", preload: true}, "u=1"}, {Request{Dest: "script"}, "u=1"},
		{Request{Dest: "script", prio: scriptPriority(true, false, "")}, ""}, {Request{Dest: "script", prio: scriptPriority(true, false, "high")}, "u=1"},
		{Request{Dest: "script", prio: scriptPriority(false, true, "")}, "u=2"}, {Request{Dest: "script", prio: scriptPriority(false, false, "low")}, "u=1"},
		{Request{Dest: "image"}, "i"}, {Request{Dest: "image", by: "-"}, "u=1, i"}, {Request{Dest: "image", prio: fetchPriority("high", prioLow)}, "u=1, i"},
		{Request{}, "u=1, i"}, {Request{prio: fetchPriority("low", prioHigh)}, "i"}, {Request{by: "beacon"}, "u=4, i"}, {Request{Dest: "worker"}, "u=4, i"},
		{Request{Dest: "video"}, "i"}, {Request{Dest: "style", prio: prioLowest}, "u=4"}, {Request{Dest: "style", prio: fetchPriority("low", prioHighest)}, "u=1"},
		{Request{Header: http.Header{"Sec-Purpose": {"prefetch"}}}, "u=4, i"},
	} {
		if got := c.r.priorityHeader(); got != c.want {
			t.Errorf("%s by %q prio %d: %q, want %q", c.r.Dest, c.r.by, c.r.prio, got, c.want)
		}
	}
}
