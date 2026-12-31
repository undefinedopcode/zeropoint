package web

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The pictures styles have are fetched as their boxes are laid out, seen or
// not, and the window's load waits for them, as in Chrome.
func TestStylePictures(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	in := onePage(`<!doctype html><style>
#a { margin-top: 5000px; background: url(far.png), url(two.png) }
#b { display: none; background: url(none.png) }
#c { border-image: url(border.png) 1; visibility: hidden; mask-image: url(mask.png) }
#d::before { content: ""; background: url(before.png) }
#e::before { background: url(nocontent.png) }
#f:hover { background: url(hover.png) }
#g { display: list-item; list-style-image: url(list.png) }
</style><div id=a>a</div><div id=b>b</div><div id=c>c</div><div id=d>d</div><div id=e>e</div><div id=f>f</div><div id=g>g</div>
<script>var at = 0, t0 = performance.now(); addEventListener("load", () => at = performance.now() - t0);</script>`)
	slow := FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		if s, ok := strings.CutSuffix(r.URL.Path, ".png"); ok {
			mu.Lock()
			asked = append(asked, s[1:])
			mu.Unlock()
			time.Sleep(150 * time.Millisecond)
		}
		return in.Fetch(ctx, r)
	})
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": "first"}}, "https://e.com/", func(o *ZeroOptions) {
		first := o.Fetcher
		o.Fetcher = FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
			if r.URL.RawQuery == "" && r.URL.Path == "/" {
				return first.Fetch(ctx, r)
			}
			return slow(ctx, r)
		})
	}) // (shown, so the next page's laid out when it asks)
	in.all = in.pages["https://e.com/"]
	z.Load("https://e.com/?2")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2*time.Second)
	till(t, z, `at ? "x" : ""`)
	if got := eval(t, z, "at >= 140"); got != "true" {
		t.Errorf("the load didn't wait: %s ms", eval(t, z, "at"))
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(asked)
	if got := strings.Join(slices.Compact(asked), " "); got != "before border far list mask two" {
		t.Errorf("asked for %s", got)
	}
}
