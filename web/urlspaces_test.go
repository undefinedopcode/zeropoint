package web

import (
	"slices"
	"testing"
	"time"
)

// What a page's addresses have in their queries goes escaped, whatever
// asks for them, and so the page a link opens has it.
func TestAddressesEscaped(t *testing.T) {
	s := onePage(`<!doctype html><base href="/b/"><link rel=stylesheet href="css?a b'c">
		<body><img src="img?a b'c"><iframe src="frame?a b'c"></iframe><svg><image href="svg?a b'c"/></svg><a id=a href="/link?a b'c">x</a>`)
	s.pages["https://e.com/link?a%20b%27c"] = `<p>there</p>`
	z := scripted(t, s, "https://e.com/")
	asked := func() (out []string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, r := range s.asked {
			out = append(out, r.URL.String())
		}
		return out
	}
	for end := time.Now().Add(3 * time.Second); len(asked()) < 5 && time.Now().Before(end); {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	for _, k := range []string{"css", "img", "frame", "svg"} {
		if want := "https://e.com/b/" + k + "?a%20b%27c"; !slices.Contains(asked(), want) {
			t.Errorf("%s: %q", k, asked())
		}
	}
	eval(t, z, `a.click()`)
	waitJS(t, z, `document.body.innerText.indexOf("there") >= 0`)
	if got := eval(t, z, `location.search`); got != "?a%20b%27c" {
		t.Errorf("the page's: %s", got)
	}
}
