package web

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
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

// pipedSite sends a page in parts, each when it's let.
type pipedSite struct {
	*site
	page *io.PipeReader
}

func (s *pipedSite) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if r.URL.Path == "/" {
		body := struct {
			io.Reader
			io.Closer
		}{s.page, s.page}
		context.AfterFunc(ctx, func() { s.page.CloseWithError(ctx.Err()) })
		return &Response{URL: r.URL, Status: 200, ContentType: "text/html", Charset: "utf-8", Header: http.Header{}, Body: body}, nil
	}
	return s.site.Fetch(ctx, r)
}

func pipedPage(t *testing.T, pages map[string]string) (*Zero, *io.PipeWriter) {
	pr, pw := io.Pipe()
	z := NewZero(ZeroOptions{Fetcher: &pipedSite{&site{pages: pages}, pr}, Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://v.test/")
	return z, pw
}

// turnTill has the page go on till js is true.
func turnTill(t *testing.T, z *Zero, js string) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Settle(testText, 800, 600, 10*time.Millisecond)
		if z.scriptsOn() != nil && eval(t, z, js) == "true" {
			return
		}
	}
	t.Fatalf("never: %s", js)
}

// A page's scripts run while the rest of it is on its way.
func TestScriptsWhileComing(t *testing.T) {
	z, pw := pipedPage(t, map[string]string{"https://v.test/a.js": "log.push('a')"})
	io.WriteString(pw, `<!doctype html><title>T</title><script>var log = ['first ' + document.readyState];
addEventListener('DOMContentLoaded', function () { log.push('dcl') }); addEventListener('load', function () { log.push('load') })</script><p id=p>One</p> `)
	turnTill(t, z, `log.length == 1 && !!document.getElementById('p')`)
	if s := zupdate(z); !s.Loading || s.Title != "T" {
		t.Errorf("while it comes: %+v", s)
	}
	io.WriteString(pw, `<script src=/a.js></script><script>log.push(document.querySelectorAll('p').length)</script><p>`)
	turnTill(t, z, `log.length == 3`)
	if got := eval(t, z, `document.readyState + performance.getEntriesByType('navigation')[0].responseEnd`); got != "loading0" {
		t.Errorf("still coming: %s", got)
	}
	io.WriteString(pw, `Two<script>log.push('last')</script>`)
	pw.Close()
	turnTill(t, z, `document.readyState == 'complete' && log.length == 6`)
	if got := eval(t, z, `log.join() + ' ' + (performance.getEntriesByType('navigation')[0].responseEnd > 0)`); got != "first loading,a,1,last,dcl,load true" {
		t.Errorf("ran %s", got)
	}
	if s := zupdate(z); s.Loading {
		t.Error("still loading")
	}
}

// Stopped, a page ends as far as it's come; one it's leaving for doesn't
// stop it till it's there.
func TestStopWhileComing(t *testing.T) {
	z, pw := pipedPage(t, map[string]string{"https://v.test/next": "<!doctype html><title>Next</title><p>next"})
	io.WriteString(pw, `<!doctype html><script>var n = 0; addEventListener('hashchange', function () { n++ })</script><p id=p>One</p> `)
	turnTill(t, z, `!!document.getElementById('p')`)
	eval(t, z, `location.hash = 'x'`)
	turnTill(t, z, `n == 1`) // (the same page, though it's coming)
	z.Stop()
	turnTill(t, z, `document.readyState == 'complete' && !!document.getElementById('p')`)
	if _, err := io.WriteString(pw, "more"); err == nil {
		t.Error("it's still being read")
	}
}

// A page that breaks off goes on from where it was.
func TestBrokenOffWhileComing(t *testing.T) {
	const page = `<!doctype html><script>var n = 0</script><p id=a>One</p><script>n++</script> <p id=b>Two</p><script>n++</script>`
	defer func(d time.Duration) { retryWait = d }(retryWait)
	retryWait = 50 * time.Millisecond
	tries := 0
	z := NewZero(ZeroOptions{Scripts: true, Fetcher: FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		var body io.Reader = strings.NewReader(page)
		if tries++; tries == 1 {
			body = io.MultiReader(strings.NewReader(page[:75]), iotest.ErrReader(io.ErrUnexpectedEOF))
		}
		return &Response{URL: r.URL, Status: 200, ContentType: "text/html", Charset: "utf-8", Header: http.Header{}, Body: io.NopCloser(body)}, nil
	})})
	t.Cleanup(z.Close)
	z.Load("https://v.test/")
	turnTill(t, z, `document.readyState == 'complete'`)
	if got := eval(t, z, `n + ' ' + document.querySelectorAll('p').length + document.scripts.length`); got != "2 23" || tries != 2 {
		t.Errorf("made %s in %d tries", got, tries)
	}
}

// An empty hash is the page's own: it isn't loaded again for it.
func TestEmptyHash(t *testing.T) {
	s := &site{pages: map[string]string{"https://v.test/": `<!doctype html><script>var log = [];
onhashchange = function () { log.push(location.href) }; location.hash = ''; log.push(location.href)</script><p>x`}}
	z := scripted(t, s, "https://v.test/")
	eval(t, z, `location.hash = 'a'`)
	turnTill(t, z, `log.length == 2`)
	eval(t, z, `location.hash = ''`)
	turnTill(t, z, `log.length == 3`)
	// (Chrome's last ends in #, which our addresses don't keep)
	if got := eval(t, z, `log.join()`); got != "https://v.test/,https://v.test/#a,https://v.test/" {
		t.Errorf("went %s", got)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.asked[1:] {
		if r.URL.Path == "/" {
			t.Error("the page was loaded again")
		}
	}
}

// The timeline's first paint is of something to see.
func TestShowsSomething(t *testing.T) {
	for page, want := range map[string]bool{"<p>text</p>": true, "<div style='height:9px'></div> ": false, "<p style='display:none'>text</p>": false} {
		z := scripted(t, &site{pages: map[string]string{"https://v.test/": "<!doctype html><body>" + page}}, "https://v.test/")
		if got := z.showsSomething(); got != want {
			t.Errorf("%s: %v", page, got)
		}
	}
}

// heldSheet sends /s.css once it's let.
type heldSheet struct {
	*site
	let chan struct{}
}

func (h *heldSheet) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if r.URL.Path == "/s.css" {
		select {
		case <-h.let:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return h.site.Fetch(ctx, r)
}

// A page is shown once its head's style sheets are here; one in its body
// holds up only the scripts after it.
func TestShownBeforeBodySheets(t *testing.T) {
	const link = `<link rel=stylesheet href=/s.css>`
	for _, c := range []struct {
		name, page string
		shown      bool
	}{
		{"head", `<!doctype html><script>1</script>` + link + `<body><p>text</p><script>var ran = 1</script>`, false},
		{"body", `<!doctype html><script>1</script><body><p>text</p>` + link + `<script>var ran = 1</script>`, true},
	} {
		h := &heldSheet{&site{pages: map[string]string{"https://v.test/": c.page, "https://v.test/s.css": "p { color: red }"}}, make(chan struct{})}
		z := NewZero(ZeroOptions{Fetcher: h, Scripts: true})
		t.Cleanup(z.Close)
		z.Load("https://v.test/")
		turnTill(t, z, `!!document.querySelector('p')`)
		if got := !z.holdsPicture(); got != c.shown {
			t.Errorf("%s: shown %v", c.name, got)
		}
		if got := eval(t, z, `typeof ran`); got != "undefined" {
			t.Errorf("%s: the script after it ran", c.name)
		}
		close(h.let)
		turnTill(t, z, `typeof ran == 'number'`)
		if z.holdsPicture() {
			t.Errorf("%s: still held", c.name)
		}
	}
}
