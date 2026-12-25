package web

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

// What's parsed after scripts have run is as it'd be without them: sheets
// scripts then edit, and containers.
func TestParsedAfter(t *testing.T) {
	for _, c := range []struct{ name, page, js, want string }{
		{"edited sheet", `<!doctype html><script src="/a.js"></script><body><div id=a></div><div id=b></div>
<style id=s>#b { width: 15px }</style>
<script>
var a = document.getElementById('a'); a.style.width = '10px'; a.style.width = ''; getComputedStyle(a).width;
var r = document.getElementById('s').sheet.cssRules[0].style; r.width = '25px';
out = getComputedStyle(document.getElementById('b')).width;
</script>`, `out`, "25px"},
		{"container", `<!doctype html><script src="/a.js"></script><body>
<div id=h><template shadowrootmode=open><style>div { width: 300px; container-type: inline-size }</style><div><slot></slot></div></template>
<div><div id=t></div></div>
<style>#t { color: red } @container (width = 300px) { #t { color: green } }</style></div>
<script>out = getComputedStyle(document.getElementById('t')).color</script>`, `out + ' ' + getComputedStyle(document.getElementById('t')).color`, "rgb(0, 128, 0) rgb(0, 128, 0)"},
		{"container units", `<!doctype html><script src="/a.js"></script><style>#c { container-type: size; width: 200px; height: 200px }</style><body>
<div id=c><div id=t></div></div>
<script>
var t = document.getElementById('t'), a = t.animate({top: ['20cqw', '40cqw']}, 10000); a.currentTime = 5000; a.pause();
out = getComputedStyle(t).top;
</script>`, `out`, "60px"},
	} {
		z := scripted(t, &site{pages: map[string]string{"https://v.test/": c.page, "https://v.test/a.js": "var out;"}}, "https://v.test/")
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// Scripts run where the parser is: what's after them isn't there, and
// what they do goes by that.
func TestParsedSoFar(t *testing.T) {
	const page = `<!doctype html><title>One</title>
<script>
var log = [];
new MutationObserver(function (rs) { rs.forEach(function (r) { r.addedNodes.forEach(function (n) { if (n.id) log.push('+' + n.id) }) }) }).observe(document, {childList: true, subtree: true});
customElements.define('x-a', class extends HTMLElement { connectedCallback() { log.push('x-a ' + this.childNodes.length + ' ' + this.getAttribute('k')) } });
log.push(document.body === null, document.scripts.length);
</script>
<script src="/gone.js" onerror="log.push('gone')"></script>
<link rel=stylesheet href="/s.css">
<body><p id=p1>1</p><x-a k=v><i></i></x-a>
<script>log.push(document.querySelectorAll('p').length, getComputedStyle(document.getElementById('p1')).color)</script>
<script>window.lib || document.write('<script src="/lib.js"><\/script><p id=w>w</p>')</script>
<script>log.push('lib ' + window.lib, document.getElementById('w').textContent, document.getElementById('p2'))</script>
<p id=p2>2</p>
<div id=host><template shadowrootmode=open><script>log.push('in shadow')</script></template></div>
<script defer src="/defer.js"></script>
<script type=module>log.push('module ' + document.readyState)</script>
<table><script>log.push('last ' + document.readyState)</script><p id=f>fostered</p><tr id=r><td>x</table><p id=p3>3</p>`
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": page, "https://v.test/lib.js": "window.lib = 1",
		"https://v.test/defer.js": "log.push('defer ' + !!document.getElementById('p3'))", "https://v.test/s.css": "p { color: rgb(1, 2, 3) }"}}, "https://v.test/")
	want := "true|1|gone|+p1|x-a 0 v|1|rgb(1, 2, 3)|+w|lib 1|w||+p2|+host|in shadow|last loading|+f|+r|+p3|defer true|module interactive"
	if got := eval(t, z, `log.map(function (x) { return x === null ? '' : x }).join('|')`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := eval(t, z, `document.getElementById('f').nextSibling.tagName + document.title + document.querySelector('table').innerText`); got != "TABLEOnex" {
		t.Errorf("made %s", got)
	}
}

// Text a script (or the parser after one) puts in doesn't have the
// window's load wait for frames that are there already.
func TestLoadAfterText(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><script>var at = 0</script><body><iframe src=/f.html></iframe> a
<script>document.body.append('text'); addEventListener('load', function () { at = performance.now() })</script> b`,
		"https://v.test/f.html": `<!doctype html><script>1</script>x`}}, "https://v.test/")
	waitJS(t, z, `at > 0`)
	if d, _ := strconv.ParseFloat(eval(t, z, `at`), 64); d > 1500 {
		t.Errorf("load came after %v ms", d)
	}
}

// A module is asked for before the parser's there, and what it imports
// goes by the import maps before it.
func TestModuleAhead(t *testing.T) {
	s := &site{pages: map[string]string{"https://v.test/": `<!doctype html><script src="/slow.js"></script>
<script type=importmap>{"imports": {"lib": "/lib.js"}}</script><script>out.push('mapped')</script>
<script type=module src="/m.js"></script>`,
		"https://v.test/slow.js": "var out = ['slow']", "https://v.test/m.js": "import x from 'lib'; out.push(x)", "https://v.test/lib.js": "export default 'lib'"}}
	held := &heldModule{site: s, ran: make(chan struct{})}
	z := NewZero(ZeroOptions{Fetcher: held, Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://v.test/")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2*time.Second)
	waitJS(t, z, `out.length == 3`)
	if got := eval(t, z, `out.join()`); got != "slow,mapped,lib" {
		t.Errorf("ran %s", got)
	}
}

// heldModule sends /slow.js once /m.js has been asked for.
type heldModule struct {
	*site
	ran chan struct{}
}

func (h *heldModule) Fetch(ctx context.Context, r *Request) (*Response, error) {
	switch r.URL.Path {
	case "/m.js":
		close(h.ran)
	case "/slow.js":
		select {
		case <-h.ran:
		case <-time.After(time.Second):
			return nil, errors.New("the module wasn't asked for")
		}
	}
	return h.site.Fetch(ctx, r)
}
