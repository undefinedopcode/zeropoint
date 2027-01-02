package web

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"
	"time"
)

// lateImages is a site whose images come 50ms after they're asked for.
type lateImages struct{ *site }

func (s lateImages) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if r.URL.Path == "/i.png" {
		time.Sleep(50 * time.Millisecond)
	}
	return s.site.Fetch(ctx, r)
}

// An image that comes while a script runs isn't there for it, nor in the
// layouts it forces, till the script's done.
func TestImagesComeBetweenTasks(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 40, 30)))
	s := &site{pages: map[string]string{
		"https://e.com/i.png": b.String(),
		"https://e.com/": `<!doctype html><body style="margin:0"><div id=d></div><script>
var seen = [], look = () => { const i = document.querySelector("img"); d.style.paddingTop = seen.length + 1 + "px";
  seen.push([i.offsetWidth, i.offsetHeight, i.naturalWidth, i.complete].join()) };
var spin = ms => { const t = performance.now() + ms; while (performance.now() < t); };
var go = () => { d.innerHTML = "<img src=i.png>"; setTimeout(() => { look(); spin(200); look(); Promise.resolve().then(look) }, 0);
  d.firstChild.onload = () => { look(); window.over = 1 } };
</script>`}}
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) { o.Fetcher = lateImages{s} })
	eval(t, z, `go(); 0`)
	for range 100 {
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		if eval(t, z, `String(window.over)`) == "1" {
			break
		}
	}
	eval(t, z, `look(); 0`)
	v := eval(t, z, `String(seen[0] == seen[1] && seen[1] == seen[2]) + " " + seen.slice(3).join(" ")`)
	if want := "true 40,30,40,true 40,30,40,true"; v != want {
		t.Errorf("%s, want %s (all: %s)", v, want, eval(t, z, `seen.join(" ")`))
	}
}
