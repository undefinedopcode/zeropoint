package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ZEROPOINT_WEB_SAVE keeps the bodies of a page's fetches and XHRs that
// match, with their heads.
func TestSaveBodies(t *testing.T) {
	dir := t.TempDir()
	saveDir, saveMatch = dir, "/async/"
	t.Cleanup(func() { saveDir, saveMatch = "", "" })
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{
		"https://e.com/":            `<!doctype html><script>var n = 0;</script>`,
		"https://e.com/async/a?x=1": `fetched`,
		"https://e.com/async/b":     `xhr'd`,
		"https://e.com/other":       `not kept`,
	}), Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://e.com/")
	if !z.WaitLoaded(2e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2e9)
	eval(t, z, `fetch("/async/a?x=1").then(r => r.text()).then(() => n++);
fetch("/other").then(r => r.text()).then(() => n++);
var x = new XMLHttpRequest(); x.open("GET", "/async/b"); x.onload = () => n++; x.send();`)
	waitJS(t, z, "n == 3")
	got := map[string]string{}
	fs, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range fs {
		b, _ := os.ReadFile(f)
		got[filepath.Base(f)[5:]] = string(b)
	}
	if len(got) != 4 || got["e.com_async_a.body"] != "fetched" || got["e.com_async_b.body"] != "xhr'd" ||
		!strings.HasPrefix(got["e.com_async_a.head"], "GET https://e.com/async/a?x=1\nvia fetch\n") || !strings.Contains(got["e.com_async_b.head"], "\nvia xhr\n") || !strings.Contains(got["e.com_async_a.head"], "\n200 ") {
		t.Errorf("saved: %q", got)
	}
}
