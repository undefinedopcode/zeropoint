package web

import (
	"net/http"
	"testing"
	"time"
)

// What an entry tells of a resource: its MIME type as one of those known,
// its coding, what asked for it, and that a server's 304 is from the cache.
func TestResourceKinds(t *testing.T) {
	for in, want := range map[string]string{"": "", "TEXT/PLAIN;x=y": "text/plain", "application/x-javascript": "text/javascript", "text/json": "application/json",
		"foo/x+json": "application/json", "image/svg+xml": "image/svg+xml", "application/rss+xml": "application/xml", "image/x+xml": "", "text/x+xml": "text/x+xml",
		"text/csv": "", "text/foo": "text/foo", "image/jpg": "image/jpg", "image/tiff": "", "font/woff2": "", "application/pdf": "", "video/webm": "video/webm"} {
		if got := minimalType(in); got != want {
			t.Errorf("%q is told as %q, not %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"": "", "gzip": "gzip", "identity": "@unknown", "x-gzip": "@unknown", "gzip,": "multiple", "gzip,br": "multiple"} {
		if got := contentCoding(in); got != want {
			t.Errorf("the coding %q is told as %q, not %q", in, got, want)
		}
	}
	r := &resource{validated: true, body: 7, wire: 0, start: time.Now(), end: time.Now(), told: true, status: 200}
	if o := r.entry(func(time.Time) float64 { return 1 }); o["deliveryType"] != "cache" || o["transferSize"] != 300 || o["encodedBodySize"] != int64(7) {
		t.Errorf("a revalidated one is %v", o)
	}
	s := onePage(`<!DOCTYPE html><body background="/body.png"><input type=image src="/input.png"><img src="/img.png">
<video poster="/poster.png"></video><svg><image href="/image.png" width=9 height=9 /></svg><object data="/object.png" type="image/png"></object>`)
	s.heads = map[string]http.Header{}
	for _, n := range []string{"body", "input", "img", "poster", "image", "object"} {
		s.pages["https://e.com/"+n+".png"] = pngOfSize(4, 4)
		s.heads["https://e.com/"+n+".png"] = http.Header{"Content-Type": {"image/png"}}
	}
	z := scripted(t, s, "https://e.com/")
	till(t, z, `performance.getEntriesByType("resource").length >= 6 ? "yes" : ""`)
	if got, want := eval(t, z, `performance.getEntriesByType("resource").map(e => e.name.slice(14) + " " + e.initiatorType + " " + e.contentType).sort().join()`),
		"body.png body image/png,image.png image image/png,img.png img image/png,input.png input image/png,object.png object image/png,poster.png video image/png"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
