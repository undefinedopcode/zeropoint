package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// quickStalls makes stalls and retries quick, for a test.
func quickStalls(t *testing.T) {
	st, rw := stallTime, retryWait
	stallTime, retryWait = 300*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { stallTime, retryWait = st, rw })
}

// breakOff sends part of a body, then drops the connection.
func breakOff(w http.ResponseWriter, part string) {
	w.Header().Set("Content-Length", "100000")
	io.WriteString(w, part)
	w.(http.Flusher).Flush()
	c, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		c.Close()
	}
}

func fetchAll(t *testing.T, u, dest, method string) (string, error) {
	t.Helper()
	pu, _ := url.Parse(u)
	f := &NetFetcher{}
	r, err := f.Fetch(context.Background(), &Request{URL: pu, Dest: dest, Method: method})
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	return string(b), err
}

// A slow answer that keeps coming isn't cut off, however long it takes
// in all; one that stalls is, and is asked for again.
func TestFetchStallsNotSlowness(t *testing.T) {
	quickStalls(t)
	var stalls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow": // 1.5 s in all, a piece every 100 ms
			for i := range 15 {
				io.WriteString(w, strings.Repeat(string(rune('a'+i)), 10))
				w.(http.Flusher).Flush()
				time.Sleep(100 * time.Millisecond)
			}
		case "/stall":
			stalls.Add(1)
			io.WriteString(w, "start")
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}
	}))
	defer s.Close()
	got, err := fetchAll(t, s.URL+"/slow", "script", "")
	if err != nil || len(got) != 150 {
		t.Errorf("slow: %d bytes, %v; want 150", len(got), err)
	}
	t0 := time.Now()
	_, err = fetchAll(t, s.URL+"/stall", "script", "")
	if !errors.Is(err, errStalled) {
		t.Errorf("stalled: %v, want errStalled", err)
	}
	if d := time.Since(t0); d > 3*time.Second {
		t.Errorf("stalled: took %v", d)
	}
}

// A request that fails of the network is sent again (a GET), and a
// page whose HTML breaks off is loaded again, all of it shown.
func TestFetchRetriesBrokenOff(t *testing.T) {
	quickStalls(t)
	var gets, posts, pages atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/js":
			if gets.Add(1) == 1 {
				breakOff(w, "var x")
				return
			}
			io.WriteString(w, "var x = 1;")
		case "/post":
			posts.Add(1)
			breakOff(w, "half")
		case "/":
			n := pages.Add(1)
			w.Header().Set("Content-Type", "text/html")
			head := `<!doctype html><title>p</title><p>start</p>` + strings.Repeat("<p>filler</p>", 200)
			if n == 1 {
				breakOff(w, head)
				return
			}
			io.WriteString(w, head+`<p id=end>end</p>`)
		}
	}))
	defer s.Close()
	if got, err := fetchAll(t, s.URL+"/js", "script", ""); err != nil && got != "" {
		t.Errorf("js: %q, %v", got, err)
	}
	// (the break may come before the answer, retried by Fetch, or in the
	// body, which the reader sees)
	if got, _ := fetchAll(t, s.URL+"/js", "script", ""); got != "var x = 1;" {
		t.Errorf("js again: %q", got)
	}
	if _, err := fetchAll(t, s.URL+"/post", "", "POST"); err == nil {
		t.Errorf("post: no error")
	}
	if n := posts.Load(); n != 1 {
		t.Errorf("a POST sent %d times", n)
	}

	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	t.Cleanup(z.closeScripts)
	z.Load(s.URL + "/")
	if !z.WaitLoaded(5e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2e8)
	if got := eval(t, z, `document.getElementById("end") ? "whole" : "half"`); got != "whole" {
		t.Errorf("page: %s after %d loads", got, pages.Load())
	}
}

// limitConn writes at most n bytes of the response, then drops it.
type limitWriter struct {
	http.ResponseWriter
	n int
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if len(p) > w.n {
		p = p[:w.n]
	}
	k, err := w.ResponseWriter.Write(p)
	w.n -= k
	if w.n <= 0 {
		w.ResponseWriter.(http.Flusher).Flush()
		if c, _, err := w.ResponseWriter.(http.Hijacker).Hijack(); err == nil {
			c.Close()
		}
		return k, io.ErrClosedPipe
	}
	return k, err
}

// A big file over a connection that breaks every 20 KB comes whole:
// each try asks for the rest (a range), so gets further.
func TestFetchResumesRanges(t *testing.T) {
	quickStalls(t)
	data := []byte(strings.Repeat("0123456789abcdef", 200<<10/16))
	var tries, ranged atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries.Add(1)
		if r.Header.Get("Range") != "" {
			ranged.Add(1)
			if r.Header.Get("Accept-Encoding") != "identity" {
				t.Errorf("a range asked for with Accept-Encoding %q", r.Header.Get("Accept-Encoding"))
			}
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(&limitWriter{ResponseWriter: w, n: 20 << 10}, r, "f", time.Time{}, strings.NewReader(string(data)))
	}))
	defer s.Close()
	got, err := fetchAll(t, s.URL+"/f", "image", "")
	if err != nil || got != string(data) {
		t.Fatalf("got %d bytes of %d, %v (%d tries, %d ranged)", len(got), len(data), err, tries.Load(), ranged.Load())
	}
	if ranged.Load() < 5 {
		t.Errorf("%d tries, %d of them ranges", tries.Load(), ranged.Load())
	}
}

// A compressed body that breaks off is resumed with a range of the bytes
// themselves (asked for uncompressed), which follow on from those read.
func TestFetchResumesEncoded(t *testing.T) {
	quickStalls(t)
	rnd := make([]byte, 120<<10)
	rand.NewChaCha8([32]byte{1}).Read(rnd)
	mod := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var ranged atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Last-Modified", mod.Format(http.TimeFormat))
		lw := &limitWriter{ResponseWriter: w, n: 15 << 10}
		if r.Header.Get("Range") == "" && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			gz := gzip.NewWriter(lw)
			gz.Write(rnd)
			gz.Close()
			return
		}
		ranged.Add(1)
		http.ServeContent(lw, r, "f", mod, bytes.NewReader(rnd))
	}))
	defer s.Close()
	got, err := fetchAll(t, s.URL+"/f", "script", "")
	if err != nil || got != string(rnd) {
		t.Fatalf("got %d bytes of %d, %v (%d ranges)", len(got), len(rnd), err, ranged.Load())
	}
	if ranged.Load() < 3 {
		t.Errorf("%d ranges asked for", ranged.Load())
	}
}

// What a page asks for of a server that can't be reached fails at once;
// a page itself is asked for again.
func TestFetchUnreached(t *testing.T) {
	quickStalls(t)
	retryWait = 200 * time.Millisecond
	s := httptest.NewServer(nil)
	u := s.URL
	s.Close() // (refuses connections from now on)
	for dest, again := range map[string]bool{"empty": false, "image": false, "script": false, "iframe": false, "document": true} {
		at := time.Now()
		if _, err := fetchAll(t, u, dest, "GET"); err == nil {
			t.Errorf("%s: no error", dest)
		}
		if took := time.Since(at); (took >= retryWait) != again {
			t.Errorf("%s: took %v", dest, took)
		}
	}
	for _, e := range []error{syscall.ENETUNREACH, syscall.EHOSTUNREACH} {
		if !unreached(&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", e)}) {
			t.Errorf("%v isn't unreached", e)
		}
	}
}
