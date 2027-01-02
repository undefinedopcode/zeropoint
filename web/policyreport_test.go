package web

import (
	"net/http"
	"testing"
	"time"
)

// A feature's allowlist is what's before its parameters: one that's told of
// somewhere (report-to) is allowed as it was.
func TestFeatureParameters(t *testing.T) {
	p := headerFeatures(http.Header{"Permissions-Policy": {`camera=(self);report-to=x, microphone=*;report-to="y", usb=(self "https://a.com;b");report-to=z, geolocation=()`},
		"Permissions-Policy-Report-Only": {"fullscreen=();report-to=w"}})
	for f, want := range map[string]string{"camera": "self x", "microphone": "* y", "usb": "self z", "geolocation": " "} {
		first := ""
		if l := p.lists[f]; len(l) > 0 {
			first = l[0]
		}
		if got := first + " " + p.ends[f]; got != want {
			t.Errorf("%s: %q, want %q", f, got, want)
		}
	}
	if l, ok := p.only["fullscreen"]; !ok || len(l) != 0 || p.onlyEnd["fullscreen"] != "w" || p.lists["fullscreen"] != nil {
		t.Errorf("report only: %v", p)
	}
}

// What's used against the policy is told of, once, with where; told of only,
// it goes ahead. A frame keeps what its iframe said when it was loaded, and a
// blob: page has its maker's policy.
func TestFeatureReports(t *testing.T) {
	const watch = `<script>var L=[];new ReportingObserver(rs=>rs.forEach(r=>L.push([r.type,r.body.featureId,r.body.disposition,r.body.lineNumber>0].join(" "))),{types:["permissions-policy-violation"],buffered:true}).observe();
function sync(){try{var x=new XMLHttpRequest;x.open("GET","/",false);x.send();L.push("sent")}catch(e){L.push(e.name)}}function wake(){navigator.wakeLock.request().catch(e=>L.push(e.name))}
var may=f=>document.featurePolicy.allowsFeature(f);onmessage=e=>e.source.postMessage(may("fullscreen")+" "+may("camera"),"*")</script>`
	s := &site{pages: map[string]string{
		"https://e.com/":  watch + `<iframe id=f allow="camera *" src="https://o.com/"></iframe>`,
		"https://o.com/":  watch,
		"https://e.com/r": watch,
	}, heads: map[string]http.Header{
		"https://e.com/":  {"Permissions-Policy": {"sync-xhr=(), screen-wake-lock=(), fullscreen=(self)"}},
		"https://e.com/r": {"Permissions-Policy-Report-Only": {"sync-xhr=()"}, "Permissions-Policy": {"fullscreen=()"}},
	}}
	z := scripted(t, s, "https://e.com/")
	wait := func(z *Zero, want string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			z.Settle(testText, 800, 600, 50*time.Millisecond)
			if eval(t, z, "L.join()") == want {
				return
			}
		}
		t.Fatalf("got %s, want %s", eval(t, z, "L.join()"), want)
	}
	eval(t, z, `sync();wake();1`)
	wait(z, "NetworkError,NotAllowedError,permissions-policy-violation sync-xhr enforce true,permissions-policy-violation screen-wake-lock enforce true")
	eval(t, z, `L.length=0;onmessage=e=>L.push(e.data);f.allow="camera 'none'";f.contentWindow.postMessage(1,"*");1`)
	wait(z, "false true")
	eval(t, z, `L.length=0;f.src=f.src;f.onload=()=>f.contentWindow.postMessage(1,"*");1`)
	wait(z, "false false")
	r := scripted(t, s, "https://e.com/r")
	eval(t, r, `sync();1`)
	wait(r, "sent,permissions-policy-violation sync-xhr report true")
	eval(t, r, `L.length=0;onmessage=e=>L.push(e.data);var b=document.createElement("iframe");b.onload=()=>b.contentWindow.postMessage(1,"*");b.src=URL.createObjectURL(new Blob(["<script>"+[...document.scripts].at(0).text+"<\/script>"],{type:"text/html"}));document.body.append(b);1`)
	wait(r, "false true")
}
