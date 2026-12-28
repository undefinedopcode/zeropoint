package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const har = `{"log":{"entries":[
{"startedDateTime":"2026-12-28T10:00:00.000Z","time":120,"_resourceType":"document","request":{"method":"GET","url":"https://a.test/"},"response":{"status":200,"content":{"size":2048,"mimeType":"text/html","text":"<p>hi"}}},
{"startedDateTime":"2026-12-28T10:00:00.200Z","time":900,"_resourceType":"script","request":{"method":"GET","url":"https://a.test/app.js?v=1"},"response":{"status":404,"content":{"size":10,"mimeType":"text/html"}}},
{"startedDateTime":"2026-12-28T10:00:00.300Z","time":1,"_resourceType":"script","_blocked":true,"request":{"method":"GET","url":"https://ads.test/x.js"},"response":{"status":0,"content":{}}}]}}`

const chrome = `{"log":{"entries":[
{"startedDateTime":"2026-12-28T10:00:00.000Z","time":80,"request":{"method":"GET","url":"https://a.test/"},"response":{"status":200,"content":{"mimeType":"text/html"}}},
{"startedDateTime":"2026-12-28T10:00:00.100Z","time":80,"request":{"method":"GET","url":"https://a.test/app.js?v=2"},"response":{"status":200,"content":{"mimeType":"text/javascript"}}},
{"startedDateTime":"2026-12-28T10:00:00.200Z","time":80,"request":{"method":"GET","url":"https://a.test/more.css"},"response":{"status":200,"content":{"mimeType":"text/css"}}}]}}`

func TestTrace(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, s := range map[string]string{
		"trace.json":    `{"app":"zeroweb","engine":"zeropoint 1","url":"https://a.test/","title":"A \u001b[31mpage","scripts":true}`,
		"console.jsonl": `{"level":"error","text":"failed after 12 ms"}` + "\n" + `{"level":"error","text":"failed after 15 ms"}` + "\n" + `{"level":"log","text":"fine"}` + "\n",
		"css.json":      `[{"decl":"made-up: 1","count":3,"where":[".a  https://a.test/s.css"]}]`,
		"network.har":   har,
		"storage.json":  `[{"Kind":"cookies","Of":"https://a.test","Count":7}]`,
		"performance.json": `{"tookMs":900,"traceEvents":[{"name":"task","ph":"X","ts":1000,"dur":300000,"tid":1},
{"name":"forced layout","ph":"X","ts":2000,"dur":7000,"tid":1,"args":{"what":"https://a.test/app.js:3:9"}}],"functions":[{"name":"churn","at":"https://a.test/app.js:1","selfMs":250,"totalMs":290}]}`,
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(s))
	}
	zw.Close()
	z, h := filepath.Join(dir, "t.zip"), filepath.Join(dir, "chrome.har")
	os.WriteFile(z, b.Bytes(), 0o600)
	os.WriteFile(h, []byte(chrome), 0o600)
	out := func(args ...string) string {
		t.Helper()
		var b bytes.Buffer
		if err := run(&b, args); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	s := out(z, h)
	for _, want := range []string{"A [31mpage", "Errors in the console: 2", "2× failed after 12 ms", "3× made-up: 1", "1 blocked, 1 failed", "ads.test",
		"300 ms  at 1 ms     task", "1×  https://a.test/app.js:3:9", "churn", "7 in cookies", "Only in chrome.har: 1", "more.css", "Only in t.zip: 1", "404, not 200  GET https://a.test/app.js"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "\x1b") {
		t.Error("an escape gets to the terminal")
	}
	if s := out("-body", "a.test/", z); s != "<p>hi" {
		t.Errorf("body %q", s)
	}
	if n := strings.Count(out("-requests", h), "\n"); n != 3 {
		t.Errorf("%d requests listed", n)
	}
	if err := run(&b, []string{filepath.Join(dir, "none.zip")}); err == nil {
		t.Error("no error for no file")
	}
}
