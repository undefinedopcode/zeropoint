package web

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Files a page downloads are saved where the app says, and the page
// stays: a response of a type the engine doesn't show, one its server
// says to save, and a link with a download attribute (to a data: URL).
func TestDownloads(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	var got []*Download
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><title>Home</title>
			<a id=d download="notes.txt" href="data:text/plain,hello%20there">notes</a>
			<a id=p download href="data:text/plain,clicked" style="position:absolute;left:0;top:100px;width:100px;height:30px;display:block">click</a>`,
		"https://e.com/files/archive.zip": "PK\x03\x04zip",
		"https://e.com/report":            "<p>a report",
		"https://e.com/skip.zip":          "PK",
	}, heads: map[string]http.Header{
		"https://e.com/files/archive.zip": {"Content-Type": {"application/zip"}},
		"https://e.com/report":            {"Content-Disposition": {`attachment; filename="report final.html"`}},
		"https://e.com/skip.zip":          {"Content-Type": {"application/zip"}},
	}}
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) {
		o.Download = func(d *Download) string {
			mu.Lock()
			got = append(got, d)
			mu.Unlock()
			if d.Name == "skip.zip" {
				return ""
			}
			return filepath.Join(dir, d.Name)
		}
	})
	wait := func(n int) *Download {
		t.Helper()
		end := time.Now().Add(3 * time.Second)
		for time.Now().Before(end) {
			mu.Lock()
			if len(got) >= n {
				d := got[n-1]
				mu.Unlock()
				if done, _ := d.State(); done {
					return d
				}
			} else {
				mu.Unlock()
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("no download %d", n)
		return nil
	}
	saved := func(name, want string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != want {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
	stayed := func() {
		t.Helper()
		time.Sleep(50 * time.Millisecond)
		if st := z.Status(); st.URL != "https://e.com/" || st.Loading || st.CanBack {
			t.Errorf("the page didn't stay: %+v", st)
		}
	}

	z.Load("https://e.com/files/archive.zip")
	d := wait(1)
	if _, err := d.State(); err != nil || d.Name != "archive.zip" || d.Type != "application/zip" || d.Received() != 7 {
		t.Errorf("zip: %+v %v", d, err)
	}
	saved("archive.zip", "PK\x03\x04zip")
	stayed()

	z.Load("https://e.com/report")
	if d = wait(2); d.Name != "report final.html" {
		t.Errorf("attachment named %q", d.Name)
	}
	saved("report final.html", "<p>a report")
	stayed()

	eval(t, z, `document.getElementById('d').click()`)
	if d = wait(3); d.Name != "notes.txt" {
		t.Errorf("download attribute's name %q", d.Name)
	}
	saved("notes.txt", "hello there")
	stayed()

	// clicked, as a person would (no name given: "download", typed)
	for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
		z.doPointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: 20, Y: 110, Time: time.Now()})
	}
	if d = wait(4); d.Name != "download.txt" {
		t.Errorf("clicked download named %q", d.Name)
	}
	saved("download.txt", "clicked")
	stayed()

	z.Load("https://e.com/skip.zip")
	if _, err := wait(5).State(); err != errCancelled {
		t.Errorf("declined download: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skip.zip")); err == nil {
		t.Error("a declined download was saved")
	}
	stayed()
	if es, _ := os.ReadDir(dir); len(es) != 4 {
		t.Errorf("%d files (a .part left?)", len(es))
	}
}

// A frame's downloads are the app's too, unless it's sandboxed; what an
// <object> can't show is none.
func TestFrameDownloads(t *testing.T) {
	var mu sync.Mutex
	var got []string
	zip := http.Header{"Content-Type": {"application/zip"}}
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><iframe id=a src=a.html></iframe><iframe id=b src=b.html sandbox="allow-scripts allow-same-origin"></iframe>
			<iframe src=c.zip></iframe><iframe src=d.zip sandbox></iframe><object data=o.zip></object>`,
		"https://e.com/a.html": `<a id=l download=a.txt href="data:text/plain,a">a</a>`,
		"https://e.com/b.html": `<a id=l download=b.txt href="data:text/plain,b">b</a>`,
		"https://e.com/c.zip":  "PK", "https://e.com/d.zip": "PK", "https://e.com/o.zip": "PK",
	}, heads: map[string]http.Header{"https://e.com/c.zip": zip, "https://e.com/d.zip": zip, "https://e.com/o.zip": zip}}
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) {
		o.Download = func(d *Download) string {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, d.Name)
			return ""
		}
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	eval(t, z, `for (const f of [a, b]) f.contentDocument.getElementById("l").click()`)
	z.Settle(testText, 800, 600, 300*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(got)
	if fmt.Sprint(got) != "[a.txt c.zip]" {
		t.Errorf("downloaded %v", got)
	}
	if at := eval(t, z, `[a.contentWindow.location.href, document.readyState]+""`); at != "https://e.com/a.html,complete" {
		t.Errorf("left at %s", at)
	}
}

func TestFileName(t *testing.T) {
	for _, c := range []struct{ cd, given, u, ct, want string }{
		{`attachment; filename*=UTF-8''na%C3%AFve.txt`, "", "https://e.com/x", "", "naïve.txt"},
		{"", "../../etc/passwd", "https://e.com/x", "", "_.._etc_passwd"},
		{"", "", "https://e.com/a/b%20c.pdf", "", "b c.pdf"},
		{"", "", "https://e.com/", "application/zip", "download.zip"},
		{"", "", "blob:https://e.com/1234", "", "download"},
	} {
		h := http.Header{}
		if c.cd != "" {
			h.Set("Content-Disposition", c.cd)
		}
		u, _ := url.Parse(c.u)
		if got := fileName(h, c.given, u, c.ct); got != c.want {
			t.Errorf("%q %q %q: %q, want %q", c.cd, c.given, c.u, got, c.want)
		}
	}
}
