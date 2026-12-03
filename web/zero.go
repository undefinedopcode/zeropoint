package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"html"
	_ "image/gif"  // decoders for <img>
	_ "image/jpeg" //
	_ "image/png"  //
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/bmp"  //
	_ "golang.org/x/image/webp" //
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Zero is zeropoint's own engine, in pure Go: pages styled by their CSS,
// laid out (blocks and lines, floats, positioning, flexbox, grids,
// tables) and painted, with the interaction the package doc describes.
// It doesn't run scripts yet.
type Zero struct {
	fetch   Fetcher
	dark    bool
	theme   *layout.Theme
	uiTheme *zp.Theme // the app's, for what the engine draws itself
	// Paints counted, and the time they took (for benchmarks).
	paints    int64
	paintTime time.Duration
	followFn  func(string) bool

	mu      sync.Mutex
	wake    func()
	hist    *History
	gen     int
	cancel  context.CancelFunc
	loading bool
	prog    float32
	doc     *zeroDoc
	effects []zp.WebEffect
	images  map[string]*zeroImage
	imgGen  int // counts images arriving: they change the layout
	// paintGen counts what changes the picture but not the layout
	// (images arriving); animating says an animated image was painted, at
	// now, since animStart.
	paintGen  int
	animating bool
	now       time.Time
	animStart time.Time

	// UI thread only.
	w, h, scale float32
	cur         *zeroDoc // the document laid out
	page        *layout.Page
	laidW       float32
	laidH       float32
	laidImg     int
	scrollY     float32
	scrolls     map[*dom.Node][2]float32 // the page's scroll containers'
	px, py      float32                  // the pointer, in the view
	hover       string
	pressed     string
	hoverEl     *dom.Node // under the pointer (:hover)
	activeEl    *dom.Node // pressed (:active)
	focusEl     *dom.Node // with the focus
	form        *zform    // the document's form fields
	sel         selState
	findQ       string // what Find marks
	finding     bool   // the find bar is open
	menuLink    string // the link the context menu was opened on
	menuID      string // its items' IDs' prefix
	cursor      zp.Cursor
	pending     string // a #fragment to scroll to once laid out
}

// ZeroOptions configure a Zero engine.
type ZeroOptions struct {
	Fetcher Fetcher // nil: a NetFetcher
	// Dark tells pages the app is dark (prefers-color-scheme).
	Dark bool
	// Theme, if set, colours what pages leave to the browser: their
	// background when they set none, and text in the browser's default
	// colours where it would be hard to read on the theme's background.
	Theme *zp.Theme
	// Follow decides whether a link clicked loads in the view (true), or
	// is handed to the app as a WebOpenRequested (false). nil follows
	// http, https and file links. Anchors in the page are always
	// followed.
	Follow func(url string) bool
}

// NewZero is a Zero engine showing nothing yet.
func NewZero(o ZeroOptions) *Zero {
	f := o.Fetcher
	if f == nil {
		f = &NetFetcher{}
	}
	z := &Zero{fetch: f, dark: o.Dark, followFn: o.Follow, hist: NewHistory(), images: map[string]*zeroImage{}}
	z.SetTheme(o.Theme)
	return z
}

var _ Engine = (*Zero)(nil)

type zeroDoc struct {
	url    *url.URL
	base   *url.URL
	title  string
	dom    *dom.Document
	styler *style.Styler
}

// ------------------------------------------------------------ loading --

func (z *Zero) Load(loc string) {
	u, err := ParseLocation(loc)
	if err != nil {
		z.failed(&url.URL{Scheme: "about", Opaque: "blank"}, err)
		return
	}
	z.mu.Lock()
	z.hist.Push(u.String())
	z.mu.Unlock()
	z.start(u, "", false)
}

func (z *Zero) LoadHTML(src, base string) {
	u, err := url.Parse(base)
	if err != nil || base == "" {
		u = &url.URL{Scheme: "about", Opaque: "blank"}
	}
	z.mu.Lock()
	z.hist.Push(u.String())
	z.mu.Unlock()
	z.start(u, src, true)
}

func (z *Zero) Back() {
	z.mu.Lock()
	e := z.hist.Back()
	z.mu.Unlock()
	if e != nil {
		z.reload(e.URL)
	}
}

func (z *Zero) Forward() {
	z.mu.Lock()
	e := z.hist.Forward()
	z.mu.Unlock()
	if e != nil {
		z.reload(e.URL)
	}
}

func (z *Zero) Reload() {
	z.mu.Lock()
	e, ok := z.hist.Current()
	z.mu.Unlock()
	if ok {
		z.reload(e.URL)
	}
}

func (z *Zero) reload(s string) {
	if u, err := url.Parse(s); err == nil {
		z.start(u, "", false)
	}
}

func (z *Zero) Stop() {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.cancel != nil {
		z.cancel()
		z.cancel = nil
	}
	z.loading = false
	z.notify()
}

func (z *Zero) Close() { z.Stop() }

func (z *Zero) notify() {
	if z.wake != nil {
		z.wake()
	}
}

// start loads u (or shows src as u) in the background: the page, then
// its style sheets.
func (z *Zero) start(u *url.URL, src string, given bool) { z.load(u, src, given, nil) }

// load is start, for a form's POST too (post, when not nil).
func (z *Zero) load(u *url.URL, src string, given bool, post *formPost) {
	z.mu.Lock()
	if z.cancel != nil {
		z.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	z.gen++
	gen := z.gen
	z.cancel, z.loading, z.prog = cancel, true, 0.1
	w, h, dark := z.w, z.h, z.dark
	z.notify()
	z.mu.Unlock()

	go func() {
		defer cancel()
		var d *zeroDoc
		var err error
		if given || u.Scheme == "about" {
			d, err = z.parse(ctx, strings.NewReader(src), u, "text/html", "", w, h, dark)
		} else {
			d, err = z.get(ctx, u, post, w, h, dark)
		}
		z.mu.Lock()
		defer z.mu.Unlock()
		if gen != z.gen {
			return
		}
		z.loading, z.prog, z.cancel = false, 1, nil
		if err != nil {
			if ctx.Err() != nil {
				z.notify()
				return
			}
			z.mu.Unlock()
			z.failed(u, err)
			z.mu.Lock()
			return
		}
		z.doc = d
		if d.url.String() != u.String() {
			z.hist.Replace(d.url.String())
		}
		if e, ok := z.hist.Current(); ok {
			e.Title = d.title
		}
		z.effects = append(z.effects, zp.WebNavigated{URL: d.url.String()},
			zp.WebTitleChanged{Title: d.title}, zp.WebLoaded{URL: d.url.String()})
		z.notify()
	}()
}

// failed shows why a page couldn't load.
func (z *Zero) failed(u *url.URL, err error) {
	src := fmt.Sprintf(`<!doctype html><title>Can't load the page</title><body style="font-family:sans-serif;margin:3em">
<h1 style="font-size:1.4em">Can't load the page</h1><p style="color:#555">%s</p><p>%s</p>`,
		html.EscapeString(u.String()), html.EscapeString(err.Error()))
	d, _ := z.parse(context.Background(), strings.NewReader(src), u, "text/html", "", z.w, z.h, z.dark)
	z.mu.Lock()
	defer z.mu.Unlock()
	z.doc = d
	z.loading = false
	z.effects = append(z.effects, zp.WebLoaded{URL: u.String(), Err: err.Error()})
	z.notify()
}

// get fetches and parses u.
func (z *Zero) get(ctx context.Context, u *url.URL, post *formPost, w, h float32, dark bool) (*zeroDoc, error) {
	req := &Request{URL: u}
	if post != nil {
		req.Method, req.Body = "POST", bytes.NewReader(post.body)
		req.Header = http.Header{"Content-Type": {post.ctype}}
		req.Referrer = post.from
	}
	r, err := z.fetch.Fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.Status >= 400 {
		return nil, fmt.Errorf("the server said %d", r.Status)
	}
	z.mu.Lock()
	z.prog = 0.4
	z.notify()
	z.mu.Unlock()
	return z.parse(ctx, io.LimitReader(r.Body, MaxBody), r.URL, r.ContentType, r.Charset, w, h, dark)
}

// parse reads a document (HTML; plain text and images are shown in one)
// and its style sheets.
func (z *Zero) parse(ctx context.Context, body io.Reader, u *url.URL, ctype, cs string, w, h float32, dark bool) (*zeroDoc, error) {
	switch {
	case strings.HasPrefix(ctype, "image/"):
		body = strings.NewReader(fmt.Sprintf(`<!doctype html><body style="margin:0"><img src="%s">`, html.EscapeString(u.String())))
	case ctype != "" && !strings.Contains(ctype, "html"):
		if !strings.HasPrefix(ctype, "text/") && !strings.Contains(ctype, "json") && !strings.Contains(ctype, "xml") {
			return nil, fmt.Errorf("can't show %s", ctype)
		}
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		body = strings.NewReader(`<!doctype html><pre style="word-wrap:break-word;white-space:pre-wrap">` +
			html.EscapeString(string(data)) + "</pre>")
	}
	rd, err := charset.NewReader(body, "text/html; charset="+cs)
	if err != nil {
		rd = body
	}
	doc, err := dom.Parse(rd)
	if err != nil {
		return nil, err
	}
	d := &zeroDoc{url: u, dom: doc}
	d.base = style.DocumentBase(doc, u)
	d.title = doc.Title()
	if d.title == "" {
		d.title = pathBase(u)
	}
	st := style.New(zeroEnv(w, h, dark))
	st.LoadDocument(doc, d.base, func(s string) (string, error) {
		su, err := url.Parse(s)
		if err != nil {
			return "", err
		}
		r, err := z.fetch.Fetch(ctx, &Request{URL: su, Referrer: u})
		if err != nil {
			return "", err
		}
		defer r.Body.Close()
		if r.Status >= 400 {
			return "", fmt.Errorf("status %d", r.Status)
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		return string(b), err
	})
	d.styler = st
	return d, nil
}

func zeroEnv(w, h float32, dark bool) css.Env {
	return css.Env{Width: float64(max(w, 1)), Height: float64(max(h, 1)), Scale: 1, Dark: dark}
}

// SetTheme sets the theme pages' unset colours come from (nil: the
// browser's, white and black).
func (z *Zero) SetTheme(t *zp.Theme) {
	var th *layout.Theme
	if t != nil {
		th = &layout.Theme{Canvas: styleColor(t.Window), Text: styleColor(t.Text), Link: styleColor(t.Accent)}
	}
	z.mu.Lock()
	z.theme, z.uiTheme = th, t
	z.mu.Unlock()
}

func styleColor(c zp.Color) style.Color { return style.Color{R: c.R, G: c.G, B: c.B, A: c.A} }

// SetDark tells pages whether the app is dark.
func (z *Zero) SetDark(dark bool) {
	z.mu.Lock()
	z.dark = dark
	z.mu.Unlock()
	z.laidW = -1
}

// ------------------------------------------------- zp.WebContent ------

func (z *Zero) Notify(wake func()) {
	z.mu.Lock()
	z.wake = wake
	z.mu.Unlock()
}

func (z *Zero) Update(s *zp.WebState) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if e, ok := z.hist.Current(); ok {
		s.URL = e.URL
	}
	s.Title = ""
	if z.doc != nil {
		s.Title = z.doc.title
	}
	s.Loading, s.Progress = z.loading, z.prog
	s.CanBack, s.CanForward = z.hist.CanBack(), z.hist.CanForward()
	s.Cursor = z.cursor
	if z.form != nil && z.form.focusReq != "" {
		s.FocusControl, z.form.focusReq = z.form.focusReq, ""
	}
	s.Effects = append(s.Effects, z.effects...)
	z.effects = z.effects[:0]
}

func (z *Zero) Resize(w, h, scale float32) {
	z.mu.Lock()
	z.w, z.h, z.scale = w, h, scale
	z.mu.Unlock()
}

// layout styles and lays out the document when it, the view's size or
// the images it shows have changed.
func (z *Zero) layout(p *zp.Painter) {
	w, h := p.Size()
	z.layoutIn(canvasx.Of(p).Text, w, h)
}

// layoutIn is layout, with a text system and the view's size.
func (z *Zero) layoutIn(ts *text.System, w, h float32) {
	z.mu.Lock()
	d, imgGen, dark := z.doc, z.imgGen, z.dark
	z.mu.Unlock()
	if d == nil {
		z.page = nil
		return
	}
	if d == z.cur && z.page != nil && w == z.laidW && h == z.laidH && imgGen == z.laidImg && z.restyle(d) {
		return
	}
	if d != z.cur {
		z.hoverEl, z.activeEl, z.focusEl = nil, nil, nil
		gen := uint64(0)
		if z.form != nil {
			gen = z.form.gen + 1 // the toolkit's controls go
		}
		z.form = parseForm(d)
		z.form.gen = gen
		z.scrollY = 0
		z.scrolls = map[*dom.Node][2]float32{}
		z.pending = d.url.Fragment
	}
	z.cur, z.laidW, z.laidH, z.laidImg = d, w, h, imgGen
	d.styler.SetEnv(zeroEnv(w, h, dark))
	d.styler.Compute(d.dom)
	base := d.base
	root := layout.Build(d.dom, func(s string) string {
		if base == nil {
			return s
		}
		if r, err := base.Parse(s); err == nil {
			return r.String()
		}
		return s
	})
	l := &layout.Layout{Text: ts, Images: z.image, Quirks: d.dom.Quirks}
	z.page = l.Run(root, w, h)
	z.page.Scroll = z.scrolls
	z.form.controlModes(z.page)
	z.form.gen++
	z.sel.dragging = false
	if z.findQ != "" {
		z.findMarks()
	}
	if z.pending != "" {
		if n := d.dom.ByID(z.pending); n != nil {
			if y, ok := z.page.Top(n); ok {
				z.scrollY = y
			}
		}
		z.pending = ""
	}
	z.scrollY = max(0, min(z.scrollY, z.page.Height-h))
}

func (z *Zero) Paint(p *zp.Painter) {
	z.layout(p)
	if z.page == nil {
		w, h := p.Size()
		p.Rect(0, 0, w, h, zp.RGB(255, 255, 255))
		return
	}
	z.now, z.animating = p.Now(), false
	if z.animStart.IsZero() {
		z.animStart = z.now
	}
	z.mu.Lock()
	z.page.Theme = z.theme
	z.mu.Unlock()
	t0 := time.Now()
	z.page.Paint(p, z.scrollY, zeroPaint{z})
	if z.form != nil && z.form.moved(z.page.Placed) {
		z.form.gen++
	}
	z.paints++
	z.paintTime += time.Since(t0)
	if z.animating {
		p.Animate()
	}
	_, h := p.Size()
	if z.page.Height > h { // where the view is in the page
		w := z.laidW
		th := max(24, h*h/z.page.Height)
		ty := (h - th) * z.scrollY / (z.page.Height - h)
		p.Box(w-6, ty+2, 4, th-4, zp.BoxStyle{Fill: zp.RGBA(0, 0, 0, 0.35), Radius: [4]float32{2, 2, 2, 2}})
	}
	z.paintStatus(p)
}

// linkAt is the link at (x, y) in the view, or "".
func (z *Zero) linkAt(x, y float32) string {
	if z.page == nil || z.cur == nil {
		return ""
	}
	n, _ := z.page.Hit(x, y, z.scrollY)
	for ; n != nil; n = n.ParentElement() {
		if (n.Is(atom.A) || n.Is(atom.Area)) && n.HasAttr("href") {
			return z.resolve(n.Attr("href"))
		}
	}
	return ""
}

// resolve is a link's address against the document's base, or "".
func (z *Zero) resolve(href string) string {
	href = strings.TrimSpace(href)
	if z.cur == nil || z.cur.base == nil {
		return href
	}
	if u, err := z.cur.base.Parse(href); err == nil {
		return u.String()
	}
	return ""
}

func (z *Zero) Pointer(e zp.WebPointer) {
	z.px, z.py = e.X, e.Y
	link := ""
	if e.Action != zp.WebLeave {
		link = z.linkAt(e.X, e.Y)
	}
	z.hoverAt(e.X, e.Y, e.Action == zp.WebLeave)
	z.mu.Lock()
	if link != z.hover {
		z.hover = link
		z.effects = append(z.effects, zp.WebLinkHovered{URL: link})
	}
	z.mu.Unlock()
	switch e.Action {
	case zp.WebMove:
		if e.Held && e.Button == zp.ButtonLeft {
			z.selectDrag(e.X, e.Y)
		}
	case zp.WebPress:
		z.pressed = link
		if e.Button == zp.ButtonLeft {
			if link == "" {
				z.selectPress(e.X, e.Y, e.Time)
			} else {
				z.setSelection(layout.TextRange{})
			}
			z.setChain(z.activeEl, z.hoverEl, dom.Active)
			z.activeEl = z.hoverEl
			f := focusIn(z.hoverEl)
			z.setFocus(f, false)
			if fl := z.fieldAt(f); fl != nil && z.page.Controls[f] != 0 {
				z.form.focusReq = fl.id // its control takes the focus
			}
		}
	case zp.WebRelease:
		z.sel.dragging = false
		pressed := z.activeEl
		if pressed != nil {
			z.setChain(z.activeEl, nil, dom.Active)
			z.activeEl = nil
			z.restyled()
		}
		if e.Button == zp.ButtonLeft && link == "" && pressed != nil && pressed == z.hoverEl {
			z.pageClick(pressed)
		}
		if link != "" && link == z.pressed {
			z.follow(link, e.Button == zp.ButtonMiddle || e.Mods&zp.ModCtrl != 0)
		}
		z.pressed = ""
	}
}

// follow follows a link: in the page for an anchor, here, or (a new
// window, or a scheme the engine doesn't load) by asking the app.
func (z *Zero) follow(link string, newWindow bool) {
	u, err := url.Parse(link)
	if err != nil {
		return
	}
	z.mu.Lock()
	if e, ok := z.hist.Current(); ok && !newWindow {
		if cur, _ := url.Parse(e.URL); cur != nil && sameDoc(cur, u) && u.Fragment != "" {
			e.ScrollY = z.scrollY
			z.hist.Push(link)
			z.effects = append(z.effects, zp.WebNavigated{URL: link})
			z.mu.Unlock()
			z.scrollToID(u.Fragment)
			return
		}
	}
	here := u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "file"
	if z.followFn != nil {
		here = z.followFn(link)
	}
	if newWindow || !here {
		z.effects = append(z.effects, zp.WebOpenRequested{URL: link, NewWindow: newWindow})
		z.notify()
		z.mu.Unlock()
		return
	}
	if e, ok := z.hist.Current(); ok {
		e.ScrollY = z.scrollY
	}
	z.hist.Push(link)
	z.mu.Unlock()
	z.start(u, "", false)
}

// scrollToID scrolls to the element with an id (or name).
func (z *Zero) scrollToID(id string) {
	if z.cur == nil || z.page == nil {
		return
	}
	n := z.cur.dom.ByID(id)
	if n == nil {
		n = z.cur.dom.Root.Find(func(x *dom.Node) bool { return x.Is(atom.A) && x.Attr("name") == id })
	}
	if n == nil {
		return
	}
	if y, ok := z.page.Top(n); ok {
		z.scrollTo(y)
	}
}

// Wheel scrolls the innermost scroll container under the pointer that
// can scroll that way, or else the page.
func (z *Zero) Wheel(dx, dy float32, mods zp.Mods) bool {
	if z.page != nil {
		if _, b := z.page.Hit(z.px, z.py, z.scrollY); b != nil && z.page.ScrollBy(b, dx, dy) {
			return true
		}
	}
	return z.scrollTo(z.scrollY + dy)
}

func (z *Zero) scrollTo(y float32) bool {
	if z.page == nil {
		return false
	}
	y = max(0, min(y, z.page.Height-z.laidH))
	if y == z.scrollY {
		return false
	}
	z.scrollY = y
	if z.finding && z.form != nil {
		z.form.gen++ // the find bar stays at the top
	}
	z.mu.Lock()
	wake := z.wake
	z.mu.Unlock()
	if wake != nil {
		wake() // a frame for it, however it was scrolled
	}
	return true
}

func (z *Zero) Key(e zp.WebKey) bool {
	if !e.Pressed {
		return false
	}
	if e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == zp.ModCtrl {
		switch e.Key {
		case zp.Key('a'), zp.Key('A'):
			z.SelectAll()
			return true
		case zp.Key('c'), zp.Key('C'):
			return z.copySelection()
		case zp.Key('f'), zp.Key('F'):
			z.openFind()
			return true
		case zp.Key('g'), zp.Key('G'):
			if z.finding {
				z.FindNext(false)
				z.form.gen++
				return true
			}
		}
		return false
	}
	if e.Key == zp.KeyF3 && z.finding {
		z.FindNext(e.Mods&zp.ModShift != 0)
		z.form.gen++
		return true
	}
	if e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 {
		return false
	}
	switch e.Key {
	case zp.KeyTab:
		return z.tab(e.Mods&zp.ModShift != 0)
	case zp.KeyEnter:
		if f := z.focusEl; f != nil && (f.Is(atom.A) || f.Is(atom.Area)) && f.HasAttr("href") {
			if link := z.resolve(f.Attr("href")); link != "" {
				z.follow(link, false)
				return true
			}
		}
		if f := z.focusEl; f != nil && z.fieldAt(f) != nil && z.pageClick(f) {
			return true
		}
	case zp.Key(' '):
		if f := z.focusEl; f != nil && z.fieldAt(f) != nil && z.pageClick(f) {
			return true
		}
	case zp.KeyEscape:
		if z.focusEl != nil {
			z.setFocus(nil, false)
			return true
		}
	}
	page := max(40, z.laidH-40)
	switch e.Key {
	case zp.KeyDown:
		z.scrollTo(z.scrollY + 40)
	case zp.KeyUp:
		z.scrollTo(z.scrollY - 40)
	case zp.KeyPageDown, zp.Key(' '):
		if e.Mods&zp.ModShift != 0 {
			z.scrollTo(z.scrollY - page)
		} else {
			z.scrollTo(z.scrollY + page)
		}
	case zp.KeyPageUp:
		z.scrollTo(z.scrollY - page)
	case zp.KeyHome:
		z.scrollTo(0)
	case zp.KeyEnd:
		if z.page != nil {
			z.scrollTo(z.page.Height)
		}
	default:
		return false
	}
	return true
}

func (z *Zero) Focus(focused bool) {}

// WaitLoaded waits up to d for the page (not its images) to load; it
// reports whether it did.
func (z *Zero) WaitLoaded(d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		z.mu.Lock()
		l := z.loading
		z.mu.Unlock()
		if !l {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// dataURL decodes a data: URL's bytes.
func dataURL(s string) ([]byte, error) {
	i := strings.IndexByte(s, ',')
	if i < 0 {
		return nil, fmt.Errorf("bad data URL")
	}
	meta, payload := s[5:i], s[i+1:]
	if strings.HasSuffix(meta, ";base64") {
		p, err := url.PathUnescape(payload)
		if err != nil {
			return nil, err
		}
		p = strings.Join(strings.Fields(p), "")
		if b, err := base64.StdEncoding.DecodeString(p); err == nil {
			return b, nil
		}
		return base64.RawStdEncoding.DecodeString(strings.TrimRight(p, "="))
	}
	p, err := url.PathUnescape(payload)
	return []byte(p), err
}

// Frames and Painted count the page's paints (for benchmarks: Zero draws
// a frame whenever it paints).
func (z *Zero) Frames() int64  { return z.paints }
func (z *Zero) Painted() int64 { return z.paints }

// PaintTime is how long the page's paints have taken in all.
func (z *Zero) PaintTime() time.Duration { return z.paintTime }
