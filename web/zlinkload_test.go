package web

import "testing"

// A stylesheet <link> whose href or rel is set after it's in the document
// loads its sheet and fires load (Google's lazily loaded sidebar waits for
// that event before it shows, and stayed empty), as does a new href.
func TestLinkLoadLateHref(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{
		"https://e.com/":      `<!doctype html><p id=p>x</p><script>var log = [];</script>`,
		"https://e.com/a.css": `#p { color: rgb(9, 8, 7) }`,
		"https://e.com/b.css": `#p { text-indent: 5px }`,
		"https://e.com/c.css": `#p { letter-spacing: 3px }`,
	}), Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://e.com/")
	if !z.WaitLoaded(2e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2e9)
	eval(t, z, `function mk(name, steps) { var l = document.createElement("link");
  l.onload = function () { log.push(name + " load"); }; l.onerror = function () { log.push(name + " error"); }; steps(l); }
mk("href after", function (l) { l.rel = "stylesheet"; document.head.appendChild(l); l.href = "a.css"; });
mk("rel after", function (l) { l.href = "b.css"; document.head.appendChild(l); l.rel = "stylesheet"; });
mk("setAttribute", function (l) { l.setAttribute("rel", "stylesheet"); document.head.appendChild(l); l.setAttribute("href", "c.css"); });`)
	waitJS(t, z, "log.length == 3")
	if got := eval(t, z, `log.sort().join()`); got != "href after load,rel after load,setAttribute load" {
		t.Errorf("events: %s", got)
	}
	z.Settle(testText, 800, 600, 2e9)
	if got := eval(t, z, `var s = getComputedStyle(document.getElementById("p")); [s.color, s.textIndent, s.letterSpacing].join()`); got != "rgb(9, 8, 7),5px,3px" {
		t.Errorf("sheets not applied: %s", got)
	}
}
