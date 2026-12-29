package web

import (
	"net/http"
	"testing"
)

// Scripts and sheets are read in the encoding their response, their
// element or their page gives; what isn't a script by its type isn't run.
func TestScriptEncodings(t *testing.T) {
	js := func(ct string) http.Header { return http.Header{"Content-Type": {ct}} }
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><meta charset=windows-1252><link rel=stylesheet href=a.css><p id=a><script>var log = []</script>
			<script src=a.js></script><script src=b.js></script><script src=c.js charset=utf-8></script><script src=bom.js></script><script src=img.js></script><script src=ns.js></script><script src=bad.js></script>`,
		"https://e.com/a.css": "#a { font-family: \"\xe9\" }",
		"https://e.com/a.js":  "log.push('a\xe9\x80')", "https://e.com/b.js": "log.push('bé')", "https://e.com/c.js": "log.push('cé')",
		"https://e.com/bom.js": "\xef\xbb\xbflog.push('dé')", "https://e.com/img.js": "log.push('img')", "https://e.com/ns.js": "log.push('ns')",
		"https://e.com/bad.js": "log.push('e\xe9')",
	}, heads: map[string]http.Header{"https://e.com/": js("text/html"), "https://e.com/b.js": js("text/javascript;charset=utf-8"),
		"https://e.com/bad.js": js("text/javascript;charset=utf-8"), "https://e.com/a.css": js("text/css"),
		"https://e.com/img.js": js("image/png"), "https://e.com/ns.js": {"X-Content-Type-Options": {"nosniff"}, "Content-Type": {"text/plain"}}}}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `log.length >= 5`)
	if got, want := eval(t, z, `log.join() + getComputedStyle(a).fontFamily`), "aé€,bé,cé,dé,e\ufffdé"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHeaderType(t *testing.T) {
	for _, c := range []struct {
		vs     []string
		mt, cs string
	}{
		{[]string{"text/html; charset=x", "text/html"}, "text/html", "x"},
		{[]string{"text/html; charset=x, text/plain"}, "text/plain", ""},
		{[]string{`text/html;";,", x/y`}, "x/y", ""},
		{[]string{"text/html", "", "*/*", "rubbish"}, "text/html", ""},
		{[]string{"*/*"}, "", ""}, {nil, "", ""},
	} {
		if mt, cs := headerType(http.Header{"Content-Type": c.vs}); mt != c.mt || cs != c.cs {
			t.Errorf("%q: %q %q", c.vs, mt, cs)
		}
	}
}
