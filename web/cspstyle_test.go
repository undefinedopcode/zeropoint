package web

import (
	"net/http"
	"testing"
)

// style-src keeps out the styles it doesn't allow: the page's, those
// scripts put in and those imported; what's set through CSSOM stays. (Chrome's answers.)
func TestStyleSrc(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><link rel=stylesheet href=ok.css><link rel=stylesheet href=//other.test/no.css>
<script nonce=n>var log = []; addEventListener('securitypolicyviolation', function (e) { log.push(e.effectiveDirective + ' ' + e.blockedURI); });
addEventListener('error', function (e) { log.push('error ' + e.target.id); }, true);</script>
<style nonce=n>#a { width: 10px } @import "x"; </style><style id=s1>#a { width: 20px }</style><style nonce=n>@import "//other.test/imp.css"; #b { height: 7px }</style>
<div id=a style="height: 30px"></div><div id=b></div><div id=c></div><div id=d></div><script nonce=n>
var o = [], w = function (n) { return n.offsetWidth + 'x' + n.offsetHeight; };
document.documentElement.style.display = 'block';
[a, b, c, d].forEach(function (n) { n.style.position = 'absolute'; });
o.push(w(a), w(b), w(c), w(d), a.style.height + '.', a.getAttribute('style'));
b.setAttribute('style', 'width: 50px'); o.push(w(b)); b.style.width = '60px'; o.push(w(b), b.getAttribute('style'));
var k = b.cloneNode(); document.body.append(k); o.push(w(k));
var h = document.createElement('div'); h.innerHTML = '<p style="width: 5px">'; document.body.append(h); o.push(h.firstChild.offsetWidth !== 5);
var st = document.createElement('style'); st.id = 's2'; st.textContent = '#a { width: 99px }'; document.head.append(st); o.push(w(a), st.sheet === null);
var end = ''; setTimeout(function () { end = o.join('|'); }, 50);</script>`,
		"https://e.com/ok.css":       "#c { width: 11px; height: 12px }",
		"https://other.test/no.css":  "#d { width: 13px }",
		"https://other.test/imp.css": "#d { height: 14px }",
	}, heads: map[string]http.Header{"https://e.com/": {"Content-Security-Policy": {"style-src 'self' 'nonce-n'"}}}}
	z := scripted(t, s, "https://e.com/")
	want := "10x0|0x7|11x12|0x0|.|position: absolute;|0x7|60x7|position: absolute; width: 60px;|60x7|true|10x0|true"
	if got := till(t, z, "end"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	want = "error |error |error s1|error s2|style-src-attr inline|style-src-attr inline|style-src-attr inline|style-src-elem https://other.test/imp.css|" +
		"style-src-elem https://other.test/no.css|style-src-elem inline|style-src-elem inline"
	if got := eval(t, z, `log.sort().join('|')`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
