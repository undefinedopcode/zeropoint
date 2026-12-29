package web

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"

	zp "github.com/undefinedopcode/zeropoint"
)

// Basic is a stand-in engine: a page's text, headings, lists,
// preformatted text and links, in plain type on white, with no styles,
// pictures or scripts. It proves the API (loading, history, painting,
// links, events) until zeropoint's own engine replaces it.
type Basic struct {
	fetch Fetcher

	mu      sync.Mutex
	wake    func()
	hist    *History
	gen     int // the load in flight (or last)
	cancel  context.CancelFunc
	loading bool
	prog    float32
	doc     *basicDoc
	err     string
	effects []zp.WebEffect

	// UI thread only.
	w, h, scale float32
	lay         *basicLayout
	measure     map[measureKey]float32
	scrollY     float32
	hover       string // the link under the pointer
	pressed     string // the link pressed
	cursor      zp.Cursor
}

// BasicOptions configure a Basic engine.
type BasicOptions struct {
	Fetcher Fetcher // nil: a NetFetcher
}

// NewBasic is a Basic engine showing nothing yet.
func NewBasic(o BasicOptions) *Basic {
	f := o.Fetcher
	if f == nil {
		f = &NetFetcher{}
	}
	return &Basic{fetch: f, hist: NewHistory(), measure: map[measureKey]float32{}}
}

var _ Engine = (*Basic)(nil)

// basicDoc is a parsed page.
type basicDoc struct {
	url    *url.URL // its address (after redirects)
	base   *url.URL // what its links resolve against
	title  string
	blocks []basicBlock
}

type blockKind uint8

const (
	blockPara blockKind = iota
	blockHeading
	blockPre
	blockItem
	blockQuote
	blockRule
)

type basicBlock struct {
	kind  blockKind
	level int // a heading's (1-6); a list item's or quote's depth
	runs  []basicRun
}

type basicRun struct {
	text string
	href string // a link's, resolved
	bold bool
	code bool
}

// ------------------------------------------------------------ loading --

func (b *Basic) Load(loc string) {
	u, err := ParseLocation(loc)
	if err != nil {
		b.fail(loc, err)
		return
	}
	b.mu.Lock()
	b.hist.Push(u.String())
	b.mu.Unlock()
	b.start(u, "")
}

func (b *Basic) LoadHTML(src, base string) {
	u, err := url.Parse(base)
	if err != nil || base == "" {
		u = &url.URL{Scheme: "about", Opaque: "blank"}
	}
	b.mu.Lock()
	b.hist.Push(u.String())
	b.mu.Unlock()
	b.start(u, src)
}

func (b *Basic) Back() {
	b.mu.Lock()
	e := b.hist.Back()
	b.mu.Unlock()
	if e != nil {
		b.reload(e.URL)
	}
}

func (b *Basic) Forward() {
	b.mu.Lock()
	e := b.hist.Forward()
	b.mu.Unlock()
	if e != nil {
		b.reload(e.URL)
	}
}

func (b *Basic) Reload() {
	b.mu.Lock()
	e, ok := b.hist.Current()
	b.mu.Unlock()
	if ok {
		b.reload(e.URL)
	}
}

func (b *Basic) reload(s string) {
	if u, err := url.Parse(s); err == nil {
		b.start(u, "")
	}
}

func (b *Basic) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	b.loading = false
	b.notify()
}

func (b *Basic) Close() { b.Stop() }

// start loads u (or, with src, shows src as u) in the background.
func (b *Basic) start(u *url.URL, src string) {
	b.mu.Lock()
	if b.cancel != nil {
		b.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.gen++
	gen := b.gen
	b.cancel, b.loading, b.prog, b.err = cancel, true, 0.1, ""
	b.notify()
	b.mu.Unlock()

	go func() {
		defer cancel()
		var doc *basicDoc
		var err error
		if src != "" || u.Scheme == "about" {
			doc, err = parseBasic(strings.NewReader(src), u, "")
		} else {
			doc, err = b.get(ctx, u)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if gen != b.gen {
			return // another load took over
		}
		b.loading, b.prog, b.cancel = false, 1, nil
		if err != nil {
			if ctx.Err() != nil {
				b.notify()
				return
			}
			b.err = err.Error()
			b.doc = &basicDoc{url: u, base: u, title: "Can't load the page",
				blocks: []basicBlock{{kind: blockHeading, level: 1, runs: []basicRun{{text: "Can't load the page"}}},
					{runs: []basicRun{{text: u.String()}}}, {runs: []basicRun{{text: err.Error()}}}}}
			b.effects = append(b.effects, zp.WebLoaded{URL: u.String(), Err: err.Error()})
		} else {
			b.doc = doc
			if doc.url.String() != u.String() {
				b.hist.Replace(doc.url.String())
			}
			b.effects = append(b.effects, zp.WebNavigated{URL: doc.url.String()},
				zp.WebTitleChanged{Title: doc.title}, zp.WebLoaded{URL: doc.url.String()})
		}
		if e, ok := b.hist.Current(); ok {
			e.Title = b.doc.title
		}
		b.lay = nil
		b.notify()
	}()
}

// get fetches and parses u.
func (b *Basic) get(ctx context.Context, u *url.URL) (*basicDoc, error) {
	r, err := b.fetch.Fetch(ctx, &Request{URL: u})
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.Status >= 400 {
		return nil, fmt.Errorf("the server said %d", r.Status)
	}
	b.mu.Lock()
	b.prog = 0.5
	b.notify()
	b.mu.Unlock()
	body := io.LimitReader(r.Body, MaxBody)
	if !strings.Contains(r.ContentType, "html") && r.ContentType != "" {
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(r.ContentType, "text/") {
			return nil, fmt.Errorf("can't show %s", r.ContentType)
		}
		return &basicDoc{url: r.URL, base: r.URL, title: pathBase(r.URL),
			blocks: []basicBlock{{kind: blockPre, runs: []basicRun{{text: string(data), code: true}}}}}, nil
	}
	return parseBasic(body, r.URL, r.ContentType+"; charset="+r.Charset)
}

func pathBase(u *url.URL) string {
	p := strings.TrimSuffix(u.Path, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return u.Host
	}
	return p
}

// fail shows an address that couldn't be understood.
func (b *Basic) fail(loc string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.err = err.Error()
	b.effects = append(b.effects, zp.WebLoaded{URL: loc, Err: err.Error()})
	b.notify()
}

func (b *Basic) notify() {
	if b.wake != nil {
		b.wake()
	}
}

// ------------------------------------------------------------ parsing --

// parseBasic reads a page into blocks of runs.
func parseBasic(r io.Reader, u *url.URL, contentType string) (*basicDoc, error) {
	rd, err := charset.NewReader(r, contentType)
	if err != nil {
		rd = r
	}
	root, err := html.Parse(rd)
	if err != nil {
		return nil, err
	}
	d := &basicDoc{url: u, base: u}
	p := &basicParser{doc: d}
	p.walk(root, basicRun{}, 0)
	p.flush()
	if d.title == "" {
		d.title = pathBase(u)
	}
	return d, nil
}

type basicParser struct {
	doc   *basicDoc
	cur   basicBlock
	pre   bool
	space bool // the last text ended in space (collapse what follows)
}

func (p *basicParser) flush() {
	runs := p.cur.runs
	// Trim the block's trailing space.
	for len(runs) > 0 {
		last := &runs[len(runs)-1]
		last.text = strings.TrimRight(last.text, " ")
		if last.text != "" {
			break
		}
		runs = runs[:len(runs)-1]
	}
	if len(runs) > 0 || p.cur.kind == blockRule {
		p.cur.runs = runs
		p.doc.blocks = append(p.doc.blocks, p.cur)
	}
	p.cur = basicBlock{kind: blockPara, level: p.cur.level}
	if p.cur.kind != blockItem && p.cur.kind != blockQuote {
		p.cur.level = 0
	}
	p.space = true
}

func (p *basicParser) start(kind blockKind, level int) {
	p.flush()
	p.cur = basicBlock{kind: kind, level: level}
}

func (p *basicParser) text(s string, st basicRun) {
	if !p.pre {
		var sb strings.Builder
		for _, f := range strings.FieldsFunc(s, isSpace) {
			if sb.Len() > 0 || !p.space {
				if startsSpace(s) || sb.Len() > 0 {
					sb.WriteByte(' ')
				}
			}
			sb.WriteString(f)
		}
		out := sb.String()
		if out == "" {
			if s != "" && !p.space {
				p.space = true
				st.text = " "
				p.cur.runs = append(p.cur.runs, st)
			}
			return
		}
		if endsSpace(s) {
			out += " "
		}
		p.space = endsSpace(s)
		s = out
	}
	st.text = s
	p.cur.runs = append(p.cur.runs, st)
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }
func startsSpace(s string) bool {
	return s != "" && isSpace(rune(s[0]))
}
func endsSpace(s string) bool { return s != "" && isSpace(rune(s[len(s)-1])) }

func (p *basicParser) walk(n *html.Node, st basicRun, depth int) {
	switch n.Type {
	case html.TextNode:
		p.text(n.Data, st)
		return
	case html.ElementNode:
	case html.DocumentNode:
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			p.walk(k, st, depth)
		}
		return
	default:
		return
	}
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Template, atom.Svg, atom.Head, atom.Iframe, atom.Object:
		if n.DataAtom == atom.Head {
			for k := n.FirstChild; k != nil; k = k.NextSibling {
				switch k.DataAtom {
				case atom.Title:
					p.doc.title = strings.Join(strings.Fields(textOf(k)), " ")
				case atom.Base:
					if h := attr(k, "href"); h != "" {
						if bu, err := p.doc.url.Parse(h); err == nil {
							p.doc.base = bu
						}
					}
				}
			}
		}
		return
	case atom.Title:
		p.doc.title = strings.Join(strings.Fields(textOf(n)), " ")
		return
	case atom.Br:
		p.cur.runs = append(p.cur.runs, basicRun{text: "\n"})
		p.space = true
		return
	case atom.Hr:
		p.start(blockRule, 0)
		p.flush()
		return
	case atom.Img:
		if alt := strings.TrimSpace(attr(n, "alt")); alt != "" {
			p.text("["+alt+"]", st)
		}
		return
	case atom.Input, atom.Select, atom.Textarea, atom.Button:
		if v := attr(n, "value"); v != "" && n.DataAtom == atom.Input {
			p.text("["+v+"]", st)
			return
		}
	}

	block, kind, level := false, blockPara, p.cur.level
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		block, kind, level = true, blockHeading, int(n.Data[1]-'0')
	case atom.Pre:
		block, kind = true, blockPre
	case atom.Li, atom.Dt, atom.Dd:
		block, kind, level = true, blockItem, depth
	case atom.Blockquote:
		block, kind, level = true, blockQuote, 1
	case atom.P, atom.Div, atom.Section, atom.Article, atom.Header, atom.Footer, atom.Nav, atom.Main,
		atom.Aside, atom.Table, atom.Tr, atom.Form, atom.Fieldset, atom.Figure, atom.Figcaption,
		atom.Ul, atom.Ol, atom.Dl, atom.Center, atom.Address, atom.Details, atom.Summary, atom.Caption:
		block = true
	}
	switch n.DataAtom {
	case atom.A:
		if h := attr(n, "href"); h != "" {
			if u, err := refURL(p.doc.base, h); err == nil {
				st.href = u.String()
			}
		}
	case atom.B, atom.Strong, atom.Th:
		st.bold = true
	case atom.Code, atom.Kbd, atom.Samp, atom.Tt:
		st.code = true
	case atom.Td:
		p.text(" ", basicRun{})
	}
	if kind == blockHeading {
		st.bold = true
	}
	if block {
		p.start(kind, level)
	}
	pre := p.pre
	if kind == blockPre {
		p.pre, st.code = true, true
	}
	d := depth
	if n.DataAtom == atom.Ul || n.DataAtom == atom.Ol {
		d++
	}
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		p.walk(k, st, d)
	}
	p.pre = pre
	if block {
		p.flush()
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	var sb strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			f(k)
		}
	}
	f(n)
	return sb.String()
}

// ------------------------------------------------------------- layout --

// The page's look: plain type on white, as a browser's with no styles.
var (
	basicBg   = zp.RGB(255, 255, 255)
	basicText = zp.RGB(0x1a, 0x1a, 0x1a)
	basicLink = zp.RGB(0x1a, 0x0d, 0xab)
	basicDim  = zp.RGB(0x55, 0x55, 0x55)
	basicRule = zp.RGB(0xdd, 0xdd, 0xdd)
)

const (
	basicMargin = 16
	basicMaxW   = 860 // a readable measure
)

var headingSizes = [7]float32{0, 30, 24, 20, 17, 15, 14}

type basicLayout struct {
	width  float32
	height float32
	items  []basicItem
}

// basicItem is a piece of text placed, or a rule.
type basicItem struct {
	x, y, w, h float32
	text       string
	st         zp.TextStyle
	href       string
	rule       bool
	underline  bool
}

type measureKey struct {
	s    string
	st   zp.TextStyle
	font string
}

func (b *Basic) measureText(p *zp.Painter, s string, st zp.TextStyle) float32 {
	k := measureKey{s: s, st: st}
	if w, ok := b.measure[k]; ok {
		return w
	}
	w, _ := p.MeasureText(s, st)
	if len(b.measure) > 20000 {
		clear(b.measure)
	}
	b.measure[k] = w
	return w
}

func runStyle(blk basicBlock, r basicRun) zp.TextStyle {
	st := zp.TextStyle{Color: basicText, Size: 16, Bold: r.bold}
	switch blk.kind {
	case blockHeading:
		st.Size = headingSizes[min(max(blk.level, 1), 6)]
	case blockQuote:
		st.Color = basicDim
	}
	if r.code {
		st.Font, st.Size = "monospace", 14
	}
	if r.href != "" {
		st.Color = basicLink
	}
	return st
}

// layout places the page's text at width w.
func (b *Basic) layout(p *zp.Painter, doc *basicDoc, w float32) *basicLayout {
	l := &basicLayout{width: w}
	inner := min(w-2*basicMargin, basicMaxW)
	left := max(basicMargin, (w-inner)/2)
	y := float32(basicMargin)
	for _, blk := range doc.blocks {
		if blk.kind == blockRule {
			l.items = append(l.items, basicItem{x: left, y: y + 8, w: inner, h: 1, rule: true})
			y += 17
			continue
		}
		indent := float32(0)
		switch blk.kind {
		case blockItem:
			indent = 24 * float32(max(blk.level, 1))
		case blockQuote:
			indent = 24
		}
		x0 := left + indent
		maxX := left + inner
		if blk.kind == blockHeading {
			y += 6
		}
		lineH := float32(0)
		for _, r := range blk.runs {
			lineH = max(lineH, runStyle(blk, r).Size*1.45)
		}
		if blk.kind == blockItem {
			l.items = append(l.items, basicItem{x: x0 - 14, y: y, text: "•", st: zp.TextStyle{Color: basicDim, Size: 16}})
		}
		x := x0
		newline := func() {
			x = x0
			y += lineH
		}
		for _, r := range blk.runs {
			st := runStyle(blk, r)
			if r.text == "\n" {
				newline()
				continue
			}
			if blk.kind == blockPre {
				for i, ln := range strings.Split(r.text, "\n") {
					if i > 0 {
						newline()
					}
					if ln == "" {
						continue
					}
					ln = strings.ReplaceAll(ln, "\t", "    ")
					tw := b.measureText(p, ln, st)
					l.items = append(l.items, basicItem{x: x, y: y, w: tw, h: lineH, text: ln, st: st})
					x += tw
				}
				continue
			}
			space := b.measureText(p, " ", st)
			words := strings.Split(r.text, " ")
			for i, wd := range words {
				if i > 0 {
					if x > x0 {
						x += space
					}
				}
				if wd == "" {
					continue
				}
				tw := b.measureText(p, wd, st)
				if x+tw > maxX && x > x0 {
					newline()
				}
				l.items = append(l.items, basicItem{x: x, y: y, w: tw, h: lineH, text: wd, st: st, href: r.href, underline: r.href != ""})
				x += tw
			}
		}
		y += lineH
		switch blk.kind {
		case blockHeading:
			y += 8
		case blockItem:
			y += 2
		default:
			y += 10
		}
	}
	l.height = y + basicMargin
	return l
}

// ------------------------------------------------- zp.WebContent ------

func (b *Basic) Notify(wake func()) {
	b.mu.Lock()
	b.wake = wake
	b.mu.Unlock()
}

func (b *Basic) Update(s *zp.WebState) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e, ok := b.hist.Current(); ok {
		s.URL = e.URL
	}
	s.Title = ""
	if b.doc != nil {
		s.Title = b.doc.title
	}
	s.Loading, s.Progress = b.loading, b.prog
	s.CanBack, s.CanForward = b.hist.CanBack(), b.hist.CanForward()
	s.Cursor = b.cursor
	s.Effects = append(s.Effects, b.effects...)
	b.effects = b.effects[:0]
}

func (b *Basic) Resize(w, h, scale float32) {
	if w != b.w {
		b.lay = nil
	}
	b.w, b.h, b.scale = w, h, scale
}

func (b *Basic) Paint(p *zp.Painter) {
	w, h := p.Size()
	p.Rect(0, 0, w, h, basicBg)
	b.mu.Lock()
	doc := b.doc
	b.mu.Unlock()
	if doc == nil {
		return
	}
	if b.lay == nil || b.lay.width != w {
		b.lay = b.layout(p, doc, w)
	}
	b.scrollY = max(0, min(b.scrollY, b.lay.height-h))
	sy := b.scrollY
	for _, it := range b.lay.items {
		y := it.y - sy
		if y+it.h < 0 || y > h {
			continue
		}
		if it.rule {
			p.Rect(it.x, y, it.w, 1, basicRule)
			continue
		}
		p.Text(it.x, y, it.text, it.st)
		if it.underline && it.href == b.hover {
			p.Rect(it.x, y+it.st.Size*1.2, it.w, 1, it.st.Color)
		}
	}
	if b.lay.height > h { // where the view is in the page
		th := max(24, h*h/b.lay.height)
		ty := (h - th) * sy / (b.lay.height - h)
		p.Box(w-6, ty+2, 4, th-4, zp.BoxStyle{Fill: zp.RGBA(0, 0, 0, 0.35), Radius: [4]float32{2, 2, 2, 2}})
	}
}

// linkAt is the link at (x, y) in the view, or "".
func (b *Basic) linkAt(x, y float32) string {
	if b.lay == nil {
		return ""
	}
	y += b.scrollY
	for _, it := range b.lay.items {
		if it.href != "" && x >= it.x && x < it.x+it.w && y >= it.y && y < it.y+it.h {
			return it.href
		}
	}
	return ""
}

func (b *Basic) Pointer(e zp.WebPointer) {
	link := ""
	if e.Action != zp.WebLeave {
		link = b.linkAt(e.X, e.Y)
	}
	b.mu.Lock()
	if link != b.hover {
		b.hover = link
		b.effects = append(b.effects, zp.WebLinkHovered{URL: link})
	}
	b.cursor = zp.CursorDefault
	if link != "" {
		b.cursor = zp.CursorPointer
	}
	b.mu.Unlock()
	switch e.Action {
	case zp.WebPress:
		b.pressed = link
	case zp.WebRelease:
		if link != "" && link == b.pressed {
			b.follow(link, e.Button == zp.ButtonMiddle || e.Mods&zp.ModCtrl != 0)
		}
		b.pressed = ""
	}
}

// follow follows a link: here, or (newWindow, or a scheme the engine
// doesn't load) by asking the app.
func (b *Basic) follow(link string, newWindow bool) {
	u, err := url.Parse(link)
	if err != nil {
		return
	}
	switch {
	case newWindow || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "file"):
		b.mu.Lock()
		b.effects = append(b.effects, zp.WebOpenRequested{URL: link, NewWindow: newWindow})
		b.notify()
		b.mu.Unlock()
	default:
		b.mu.Lock()
		if e, ok := b.hist.Current(); ok {
			e.ScrollY = b.scrollY
			cur, _ := url.Parse(e.URL)
			if cur != nil && u.Fragment != "" && sameDoc(cur, u) {
				b.mu.Unlock()
				return // an anchor in the page: not yet
			}
		}
		b.hist.Push(link)
		b.mu.Unlock()
		b.scrollY = 0
		b.start(u, "")
	}
}

func sameDoc(a, b *url.URL) bool {
	x, y := *a, *b
	x.Fragment, y.Fragment = "", ""
	return x.String() == y.String()
}

func (b *Basic) Wheel(dx, dy float32, mods zp.Mods) bool {
	return b.scrollTo(b.scrollY + dy)
}

// scrollTo scrolls to y, kept in the page; it reports whether it moved.
func (b *Basic) scrollTo(y float32) bool {
	if b.lay == nil {
		return false
	}
	y = max(0, min(y, b.lay.height-b.h))
	if y == b.scrollY {
		return false
	}
	b.scrollY = y
	return true
}

func (b *Basic) Key(e zp.WebKey) bool {
	if !e.Pressed || e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 {
		return false
	}
	page := max(40, b.h-40)
	switch e.Key {
	case zp.KeyDown:
		b.scrollTo(b.scrollY + 40)
	case zp.KeyUp:
		b.scrollTo(b.scrollY - 40)
	case zp.KeyPageDown, zp.Key(' '):
		if e.Mods&zp.ModShift != 0 {
			b.scrollTo(b.scrollY - page)
		} else {
			b.scrollTo(b.scrollY + page)
		}
	case zp.KeyPageUp:
		b.scrollTo(b.scrollY - page)
	case zp.KeyHome:
		b.scrollTo(0)
	case zp.KeyEnd:
		if b.lay != nil {
			b.scrollTo(b.lay.height)
		}
	default:
		return false
	}
	return true
}

func (b *Basic) Focus(focused bool) {}

// waitLoaded waits until no load is in flight (for tests and tools).
func (b *Basic) waitLoaded(d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		b.mu.Lock()
		l := b.loading
		b.mu.Unlock()
		if !l {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// WaitLoaded waits up to d for loading to finish; it reports whether it
// did.
func (b *Basic) WaitLoaded(d time.Duration) bool { return b.waitLoaded(d) }
