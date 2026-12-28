package web

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// What <object> and <embed> show: pictures, SVG files (as big as those say),
// pages, and what's in an <object> when there's nothing else.
func TestObjectsAndEmbeds(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><style>body{font:16px/20px Arial}</style>
<object id=a data=a.svg>FB</object><object id=b data=a.svg style="width:50px">FB</object><embed id=c src=a.svg>
<object id=d data=p.html width=200 height=100>FB</object>
<object id=e data=gone.png width=70 height=70>FB</object><object id=f data=gone.html>FB</object>
<object id=g classid="clsid:1" width=70 height=70><embed id=h src=x.swf width=90 height=45></object>
<object id=i>FB</object><object id=j data=a.svg><embed id=k src=a.svg></object>
<script>ev=[];for(const x of document.querySelectorAll('object,embed'))for(const k of ['load','error'])x.addEventListener(k,()=>ev.push(x.id+k))</script>`,
		"https://e.com/a.svg":  `<svg xmlns="http://www.w3.org/2000/svg" width="80" viewBox="0 0 2 1"><rect width="2" height="1"/></svg>`,
		"https://e.com/p.html": `<!doctype html><p>page`,
	}, heads: map[string]http.Header{"https://e.com/a.svg": {"Content-Type": {"image/svg+xml"}}}}
	z := scripted(t, s, "https://e.com/")
	js := `[...document.querySelectorAll('object,embed')].map(x => x.id + (x.offsetWidth > 60 || x.id == 'b' ? x.offsetWidth + 'x' + x.offsetHeight : x.innerText)).join(' ')
+ ' ' + ev.sort().join(' ') + ' ' + a.contentDocument.documentElement.localName + ' ' + d.contentDocument.body.innerText + ' ' + e.contentDocument`
	want := "a80x40 b50x25 c80x40 d200x100 eFB fFB g90x17 h90x45 iFB j80x40 k aload bload cload dload eerror ferror jload svg page null"
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		if got = eval(t, z, js); got == want {
			return
		}
	}
	t.Errorf(" got %s\nwant %s", got, want)
}

// A frame shows a data: page, of an origin of its own; and what the page's
// policies (frame-src, object-src) refuse isn't asked for.
func TestDataFramesAndPolicies(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><script>got=[];bad=[];onmessage=e=>got.push(e.origin+' '+e.data);
document.addEventListener('securitypolicyviolation',e=>bad.push(e.effectiveDirective+' '+e.blockedURI))</script>
<iframe id=a src="data:text/html,<script>parent.postMessage('hi '+origin,'*')</script>"></iframe>
<iframe id=b src=/p.html></iframe><object id=c data=/q.html>FB</object><object id=d data=/q.png>FB</object>`,
		"https://e.com/p.html": `<!doctype html>`, "https://e.com/q.html": `<!doctype html>`, "https://e.com/q.png": ``,
	}, heads: map[string]http.Header{"https://e.com/": {"Content-Security-Policy": {"frame-src data:; object-src 'none'"}}}}
	z := scripted(t, s, "https://e.com/")
	js := `let sees = true; try { sees = !!a.contentWindow.document } catch (x) { sees = false }
got.join() + ' ' + bad.sort().join() + ' ' + c.innerText + d.innerText + ' ' + sees`
	js = "(() => {" + strings.Replace(js, "\ngot", "\nreturn got", 1) + "})()"
	want := "null hi null frame-src https://e.com/p.html,object-src https://e.com/q.html,object-src https://e.com/q.png FBFB false"
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		if got = eval(t, z, js); got == want {
			break
		}
	}
	if got != want {
		t.Errorf(" got %s\nwant %s", got, want)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.asked {
		if p := r.URL.Path; p == "/p.html" || p == "/q.html" || p == "/q.png" {
			t.Errorf("asked for %s", r.URL)
		}
	}
}
