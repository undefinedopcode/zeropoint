package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// Reference tests (-ref) are pages that are to look as another page does,
// or not to. A child with a window draws both, 800 by 600, and compares
// their pixels; the result's one subtest says how it went.

// ref is a page a test is compared with: the same, or not.
type ref struct {
	URL   string
	Same  bool
	Fuzzy fuzz
}

// fuzz is how different the pictures may be: the most any channel of a
// pixel is, and how many pixels are; [least, most] of each.
type fuzz struct{ Diff, Pixels [2]int }

// refsOf reads a manifest entry's references and its fuzzy extra:
// [[key, [[least, most], [least, most]]]...], a key being null for every
// reference, or [test, reference, relation].
func refsOf(refs any, extras map[string]any) (out []ref) {
	list, _ := refs.([]any)
	for _, x := range list {
		p, _ := x.([]any)
		if len(p) != 2 {
			continue
		}
		u, _ := p[0].(string)
		r := ref{URL: "/" + strings.TrimPrefix(u, "/"), Same: p[1] == "=="}
		fz, _ := extras["fuzzy"].([]any)
		for _, f := range fz {
			kv, _ := f.([]any)
			if len(kv) != 2 {
				continue
			}
			if k, ok := kv[0].([]any); ok && (len(k) != 3 || k[1] != u) {
				continue
			}
			b, _ := json.Marshal(kv[1])
			var v [2][2]int
			if json.Unmarshal(b, &v) == nil {
				r.Fuzzy = fuzz{v[0], v[1]}
			}
		}
		out = append(out, r)
	}
	return out
}

// refRunner draws pages in a window for a child's tests.
type refRunner struct {
	app  *zp.App
	win  *zp.Window
	th   zp.Theme
	pics map[string]*image.RGBA // references drawn already
}

func runRefChild() {
	app, err := zp.NewApp()
	if err != nil {
		log.Fatal(err)
	}
	r := &refRunner{app: app, th: zp.LookZeropoint.Theme(false), pics: map[string]*image.RGBA{}}
	r.win = app.NewWindow(zp.WindowOptions{Title: "wptrun", Width: 840, Height: 680, Theme: &r.th})
	go func() {
		defer app.Post(app.Quit)
		in := bufio.NewScanner(os.Stdin)
		in.Buffer(nil, 1<<20)
		enc := json.NewEncoder(os.Stdout)
		for in.Scan() {
			f := strings.SplitN(in.Text(), "\t", 3)
			var refs []ref
			if len(f) < 3 || json.Unmarshal([]byte(f[2]), &refs) != nil {
				enc.Encode(Result{Test: f[0], Status: "ERROR"})
				continue
			}
			enc.Encode(r.run(f[0], f[1] == "true", refs))
		}
	}()
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// run compares the page at u with refs: it's to be the same as one of
// those it's the same as, and as none of the others.
func (r *refRunner) run(u string, isLong bool, refs []ref) Result {
	start := time.Now()
	res := Result{Test: u, Status: "OK"}
	done := func(status, msg string) Result {
		res.Subtests = []Subtest{{Name: "looks right", Status: status, Message: msg}}
		res.Took = time.Since(start).Seconds()
		return res
	}
	got, err := r.draw(u, timeout(isLong))
	if err != nil {
		return done("TIMEOUT", err.Error())
	}
	var msgs []string
	want, some := false, false
	for _, x := range refs {
		pic := r.pics[x.URL]
		if pic == nil {
			if pic, err = r.draw(x.URL, timeout(isLong)); err != nil {
				return done("TIMEOUT", "the reference: "+err.Error())
			}
			if len(r.pics) >= 40 {
				clear(r.pics)
			}
			r.pics[x.URL] = pic
		}
		diff, n := compared(got, pic)
		same := n == 0 || diff <= x.Fuzzy.Diff[1] && n <= x.Fuzzy.Pixels[1]
		if same != x.Same && *shots != "" {
			savePic(u, "test", got)
			savePic(u, "ref", pic)
		}
		if !x.Same {
			if same {
				return done("FAIL", "the same as "+x.URL)
			}
			continue
		}
		want = true
		some = some || same
		msgs = append(msgs, fmt.Sprintf("%d pixels differ from %s, by %d at most", n, x.URL, diff))
	}
	if want && !some {
		return done("FAIL", strings.Join(msgs, "; "))
	}
	return done("PASS", "")
}

// compared is how a and b differ: the most any channel does, and in how
// many pixels.
func compared(a, b *image.RGBA) (diff, n int) {
	if a.Rect.Size() != b.Rect.Size() {
		return 255, a.Rect.Dx() * a.Rect.Dy()
	}
	for y := range a.Rect.Dy() {
		p, q := a.Pix[y*a.Stride:][:4*a.Rect.Dx()], b.Pix[y*b.Stride:][:4*a.Rect.Dx()]
		if string(p) == string(q) {
			continue
		}
		for x := 0; x < len(p); x += 4 {
			d := 0
			for c := range 4 {
				d = max(d, int(p[x+c])-int(q[x+c]), int(q[x+c])-int(p[x+c]))
			}
			if d > 0 {
				n++
				diff = max(diff, d)
			}
		}
	}
	return diff, n
}

func savePic(u, which string, pic image.Image) {
	name := filepath.Join(*shots, strings.ReplaceAll(strings.Trim(u, "/"), "/", "_")+"."+which+".png")
	if f, err := os.Create(name); err == nil {
		png.Encode(f, pic)
		f.Close()
	}
}

// draw loads the page at u and gives its picture, once it's still: its
// fonts and images there, reftest-wait gone, and two frames alike.
func (r *refRunner) draw(u string, lim time.Duration) (*image.RGBA, error) {
	z := web.NewZero(web.ZeroOptions{Fetcher: &web.NetFetcher{Cookies: web.NewCookieJar("")}, Scripts: true, Autoplay: true})
	do := func(f func()) {
		done := make(chan struct{})
		r.app.Post(func() { f(); close(done) })
		<-done
	}
	defer do(z.Close)
	end := time.Now().Add(lim)
	r.win.Show(zp.Col(zp.WebView(&r.th, "page", z).Key(u).W(zp.Px(800)).H(zp.Px(600)).Shrink(0)).Grow(1))
	at := *base
	if isHTTPS(u) {
		at = *httpsURL
	}
	if strings.HasSuffix(u, "about:blank") {
		at, u = "", "about:blank" // (a reference that's an empty page)
	}
	z.Load(at + u)
	for loaded := false; !loaded; {
		select {
		case ev, ok := <-r.win.Events():
			if !ok {
				return nil, fmt.Errorf("the window's closed")
			}
			_, loaded = ev.(zp.WebLoaded)
		case <-time.After(time.Until(end)):
			return nil, fmt.Errorf("it didn't load")
		}
	}
	const ready = `(function () {
		if (!window.__zpFonts) { window.__zpFonts = 1; document.fonts.ready.then(function () { window.__zpFonts = 2; }); }
		if (document.readyState !== "complete" || window.__zpFonts !== 2) return "";
		var root = document.documentElement, w = / (reftest|ref-test)-wait /.test(" " + (root.getAttribute("class") || "").replace(/\s+/g, " ") + " ");
		if (window.__zpFrames === undefined) {
			window.__zpFrames = 0;
			requestAnimationFrame(function () { requestAnimationFrame(function () {
				window.__zpFrames = 1;
				root.dispatchEvent(new Event("TestRendered", {bubbles: true}));
			}); });
		}
		return window.__zpFrames && !w ? "yes" : "";
	})()`
	for {
		var v string
		do(func() {
			if z.ImagesPending() == 0 && !z.Parsing() {
				v, _ = z.EvalScript(ready)
			}
		})
		if v == "yes" {
			break
		}
		if time.Now().After(end) {
			return nil, fmt.Errorf("it wasn't ready in time")
		}
		time.Sleep(15 * time.Millisecond)
	}
	var last *image.RGBA
	for range 10 { // (one that moves for ever is taken as it is)
		time.Sleep(40 * time.Millisecond)
		pic, err := r.capture()
		if err != nil {
			return nil, err
		}
		if last != nil {
			if _, n := compared(last, pic); n == 0 {
				return pic, nil
			}
		}
		last = pic
	}
	return last, nil
}

func (r *refRunner) capture() (*image.RGBA, error) {
	r.win.Capture("page")
	late := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-r.win.Events():
			if !ok {
				return nil, fmt.Errorf("the window's closed")
			}
			if c, ok := ev.(zp.Captured); ok {
				if c.Image == nil {
					return nil, fmt.Errorf("nothing was drawn")
				}
				return c.Image, nil
			}
		case <-late:
			return nil, fmt.Errorf("no picture came")
		}
	}
}
