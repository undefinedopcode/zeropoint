package web

import (
	"testing"
	"time"
)

// javascript: URLs in frames, links and forms, as Chrome 159 has them:
// what comes to a string is the window's page, in a window of its own.
func TestJSURLs(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/p": `<p>page<form id=m action="javascript:parent.L.push('form'+(1?2:3))"></form>`,
		"https://e.com/": `<!doctype html><body><script>L=[];onload=()=>L.push('LOAD');var o=f=>L.push('load '+f.id+' '+f.contentWindow.location.pathname+' '+f.contentDocument.body.textContent)</script>
<iframe id=a onload=o(this) src=" JavaScript:'50%25 %C3%A9 5%2'"></iframe>
<iframe id=b onload=o(this) src="javascript:void(0)"></iframe>
<iframe id=c onload=o(this) src="javascript:parent.L.push('no')" sandbox></iframe>
<iframe id=d onload=o(this) src=/p></iframe>
<script>st=()=>{const r=L.join()+' h'+history.length;L=[];return r}</script>`}}, "https://e.com/")
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `L.pop()+' '+L.splice(0).filter(x=>!/ c/.test(x)).sort().join()`); got != "LOAD load a blank 50% é 5%2,load b blank ,load d /p page" {
		t.Errorf("at first: %s", got)
	}
	for _, c := range [][2]string{
		{`d.src="javascript:parent.L.push('ran')";L.push('after')`, "after,ran h1"},
		{`d.contentWindow.keep=5;d.contentWindow.location.href="javascript:'new<script>parent.L.push(typeof keep)<\/script>'"`, "undefined,load d /p newparent.L.push(typeof keep) h1"},
		{`d.src='/p'`, "load d /p page h1"},
		{`d.contentDocument.getElementById('m').submit();L.push('sent')`, "sent,form2 h1"},
	} {
		eval(t, z, c[0]+";0")
		z.Settle(testText, 800, 600, 2*time.Second)
		if got := eval(t, z, `st()`); got != c[1] {
			t.Errorf("%s: %s\nwant %s", c[0], got, c[1])
		}
	}
}
