package web

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"
)

func pngOfSize(w, h int) string {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)))
	return buf.String()
}

// An <img> shows (and fetches) what its srcset and sizes pick, not its
// src, and is as big as that image's density says.
func TestImgSrcset(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<body style="margin:0">
<img id="a" src="big.png" srcset="small.png 200w, big.png 2400w" sizes="100px">
<img id="b" src="one.png" srcset="two.png 2x">`,
		"https://e.com/small.png": pngOfSize(200, 100),
		"https://e.com/big.png":   pngOfSize(2400, 1200),
		"https://e.com/one.png":   pngOfSize(30, 30),
		"https://e.com/two.png":   pngOfSize(60, 60),
	}}
	z := scripted(t, s, "https://e.com/")
	for end := time.Now().Add(2 * time.Second); z.ImagesPending() > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	z.Settle(testText, 800, 600, 2*time.Second)
	for src, want := range map[string]string{
		`a.currentSrc`:                           "https://e.com/small.png",
		`a.naturalWidth + "x" + a.naturalHeight`: "100x50",
		`a.getBoundingClientRect().width`:        "100",
		`b.currentSrc`:                           "https://e.com/one.png",
		`b.getBoundingClientRect().width`:        "30",
	} {
		if got := eval(t, z, src); got != want {
			t.Errorf("%s = %q, want %q", src, got, want)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.asked {
		if u := r.URL.String(); strings.HasSuffix(u, "big.png") || strings.HasSuffix(u, "two.png") {
			t.Errorf("fetched %s, which isn't shown", u)
		}
	}
}
