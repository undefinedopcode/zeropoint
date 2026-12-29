package web

import (
	"testing"
	"time"
)

// Back scrolls to where the page was, both ways, once popstate has been
// told and what it did is laid out, unless the page says it scrolls itself.
func TestScrollRestoration(t *testing.T) {
	long := `<!doctype html><body style="margin:0"><div id=a style="width:3000px;height:3000px"></div><script>var log = []; onpopstate = () => log.push("pop " + scrollY); onhashchange = () => log.push("hash " + scrollY)</script>`
	z := scripted(t, &site{all: long}, "https://e.com/1")
	rest := func() {
		for i := 0; i < 4; i++ {
			z.Settle(testText, 800, 600, 100*time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
	}
	at := `scrollX + "," + scrollY + " " + history.scrollRestoration`
	for _, c := range [][2]string{
		{`scrollTo(70, 900); history.pushState(1, "", "#b"); scrollTo(0, 100); history.back()`, "70,900 auto"},
		{`log.join()`, "pop 100,hash 900"},
		// A view swapped in as it's told: laid out first.
		{`history.pushState(1, "", "#c"); a.style.height = "10px"; onpopstate = () => a.style.height = "3000px"; history.back()`, "70,900 auto"},
		{`history.scrollRestoration = "manual"; history.pushState(1, "", "#d"); scrollTo(0, 50); history.back()`, "0,50 manual"},
		{`history.scrollRestoration = "bad"; history.scrollRestoration`, "manual"},
		{`location.href = "/2"`, "0,0 auto"},
		{`scrollTo(20, 400); location.href = "/3"`, "0,0 auto"},
		{`history.back()`, "20,400 auto"},
		{`history.back()`, "0,0 manual"},
	} {
		v := eval(t, z, c[0])
		rest()
		if c[0][0] != 'l' || c[0][1] != 'o' || c[0][2] != 'g' {
			if c[1] != "manual" {
				v = eval(t, z, at)
			}
		}
		if v != c[1] {
			t.Errorf("%s: %s, want %s", c[0], v, c[1])
		}
	}
}
