package web

import (
	"io"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A page's scripts run where its parser is when it comes to their end:
// what follows them isn't there yet. The parser (dom.ParseStream) says
// what it does part by part, each to a script's end; the document begins
// with those up to the first script that holds the parser up, and the
// page's thread puts in the rest, a part after each such script has run
// (scriptEnv.runScripts).

// docFeed is what's still to go in a document.
type docFeed struct {
	build *dom.Builder

	mu    sync.Mutex
	rest  []*dom.Parsed
	ended bool   // no more comes
	wake  func() // the page's thread waits for more: tells it (nil: it doesn't)
	src   []byte // the page's text, as far as it's been read

	// How far scriptsAhead has looked: at the first looked of rest.
	looked int
	aheadState
}

// aheadState is what a look at what's to come goes by.
type aheadState struct {
	stop  bool               // what's further on isn't to be asked for yet
	inert map[*dom.Node]bool // templates, and what's in them
}

// push adds p to what's to go in.
func (f *docFeed) push(p *dom.Parsed) {
	f.mu.Lock()
	f.rest = append(f.rest, p)
	wake := f.wake
	f.wake = nil
	f.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// end says that was all.
func (f *docFeed) end() {
	f.mu.Lock()
	f.ended = true
	wake := f.wake
	f.wake = nil
	f.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// reader is r, what it reads kept.
func (f *docFeed) reader(r io.Reader) io.Reader { return &keptReader{r, f} }

type keptReader struct {
	r io.Reader
	f *docFeed
}

func (k *keptReader) Read(b []byte) (int, error) {
	n, err := k.r.Read(b)
	if n > 0 {
		f := k.f
		f.mu.Lock()
		f.src = append(f.src, b[:n]...)
		wake := f.wake
		f.wake = nil
		f.mu.Unlock()
		if wake != nil {
			wake()
		}
	}
	return n, err
}

// next takes the next part. Without one, wait says there will be, and
// wake's run once when there is (or it ends).
func (f *docFeed) next(wake func()) (p *dom.Parsed, wait bool) {
	if f == nil {
		return nil, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.rest) == 0 {
		if !f.ended {
			f.wake = wake
		}
		return nil, !f.ended
	}
	p = f.rest[0]
	f.rest[0] = nil
	f.rest = f.rest[1:]
	f.looked = max(f.looked-1, 0)
	return p, false
}

// parts is what's to go in, so far.
func (f *docFeed) parts() []*dom.Parsed {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rest[:len(f.rest):len(f.rest)]
}

// holdsParser says whether script n is one the parser waits for.
func holdsParser(n *dom.Node) bool {
	return n != nil && scriptKind(n) == scriptClassic && !(givesSrc(n) && (n.HasAttr("async") || n.HasAttr("defer")))
}

// parseFeed parses a page, up to the first script that holds the parser
// up; the rest is its feed (nil: that was all).
func parseFeed(rd io.Reader) (*dom.Document, *docFeed, error) {
	doc, b := dom.NewBuilder()
	f := &docFeed{build: b}
	held := false
	err := dom.ParseStream(f.reader(rd), true, func(p *dom.Parsed) {
		if held {
			f.rest = append(f.rest, p)
			return
		}
		b.Add(p)
		held = holdsParser(p.Script)
	})
	if err != nil {
		return nil, nil, err
	}
	f.ended = true
	if len(f.rest) == 0 && !held {
		f = nil // (a script at the end may write more)
	}
	return doc, f, nil
}

// scriptableURL says whether the scripts of a page at u run.
func scriptableURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https" ||
		u.Scheme == "file" || u.Scheme == "data" || u.Scheme == "blob" || u.Scheme == "about" && u.Opaque == "blank")
}

// ahead gives f the elements to come in parts, for what can be asked for
// before the parser's there: as far as one that changes what may be, or
// where from (a policy, a <base>).
func (st *aheadState) ahead(parts []*dom.Parsed, f func(p *dom.Parsed, n *dom.Node)) {
	if st.inert == nil {
		st.inert = map[*dom.Node]bool{}
	}
	for _, p := range parts {
		p.Elements(func(n, parent *dom.Node) {
			if isTemplate(parent) || st.inert[parent] || parent.Doc() != nil && parent.Doc().IsInert() {
				st.inert[n] = true
				return
			}
			st.stop = st.stop || n.Is(atom.Base) || n.Pragma("content-security-policy")
			if !st.stop {
				f(p, n)
			}
		})
	}
}

// isTemplate says whether what's parsed in n is a template's (not a shadow
// root's).
func isTemplate(n *dom.Node) bool {
	return n.Is(atom.Template) && n.Namespace == "" && !n.HasAttr("shadowrootmode")
}

// titleAhead is the title that's to come ("": none).
func (fd *docFeed) titleAhead() string {
	if fd == nil {
		return ""
	}
	t, found := "", false
	for _, p := range fd.parts() {
		p.Elements(func(n, _ *dom.Node) {
			if n.Is(atom.Title) && n.Namespace == "" && !found {
				t, found = strings.Join(dom.ASCIIFields(p.TextIn(n)), " "), true
			}
		})
	}
	return t
}

// asks begins getting the style sheets to come (l.prefetch's for them).
func (fd *docFeed) asks(l *sheetLoader, d *zeroDoc, env css.Env) {
	if fd == nil {
		return
	}
	inline := map[string]*sheetFetch{}
	new(aheadState).ahead(fd.parts(), func(p *dom.Parsed, n *dom.Node) {
		switch {
		case n.Tag == "style":
			if src := p.TextIn(n); len(src) >= longInline && inline[src] == nil {
				f := &sheetFetch{done: make(chan struct{}), src: src}
				inline[src] = f
				go func() {
					defer close(f.done)
					f.parse()
				}()
			}
		case isSheetLink(n) && d.base != nil:
			u, err := d.ref(strings.TrimSpace(n.Attr("href")))
			if err != nil {
				return
			}
			for _, c := range checkStyles(d.stylePolicies, n, d.url, d.base) {
				if c.elem && !c.ok {
					return
				}
			}
			if n.HasAttr("crossorigin") {
				l.asksCORS(u.String(), n.Attr("crossorigin"))
			}
			l.startLink(u.String(), l.sheetPriority(n.Attr("media"), n.Attr("fetchpriority"), false, env), n.Parent == nil || !n.Parent.Is(atom.Head), n.Attr("blocking"))
		}
	})
	l.mu.Lock()
	for src, f := range inline {
		if l.inline[src] == nil {
			l.inline[src] = f
		}
	}
	l.mu.Unlock()
}

// scriptsAhead begins getting the scripts to come that hold the parser up,
// or run when they're here: of what's come since it last did.
func (e *scriptEnv) scriptsAhead() {
	f := e.d.feed
	parts := f.parts()
	if f == nil || f.looked >= len(parts) { // (once e.pageWrite's apart, parts are only this)
		return
	}
	from := f.looked
	f.looked = len(parts)
	f.ahead(parts[from:], func(p *dom.Parsed, n *dom.Node) {
		if n.Is(atom.Link) {
			if rel := hintOf(dom.Keywords(n.Attr("rel"))); rel != "" {
				e.linkHint(n, rel, true) // (before the scripts that may be what it's for)
			}
		}
		k := scriptKind(n)
		if k == scriptImportMap && !e.z.ownScriptsOff.Load() {
			if e.mods.mapsLeft++; e.mods.mapsDone == nil {
				e.mods.mapsDone = make(chan struct{})
			}
		}
		if k != scriptNone && givesSrc(n) && strings.TrimSpace(scriptSrc(n)) == "" {
			return // (there's nothing to fetch)
		}
		if k == scriptModule && givesSrc(n) && !e.z.ownScriptsOff.Load() {
			if ok, _ := e.cspScript(n, e.resolveIf(scriptSrc(n)), "", true); ok {
				o := scriptOpts(n)
				o.maps = e.mods.mapsDone // (what it imports goes by them)
				go e.mods.graph(e.resolve(strings.TrimSpace(scriptSrc(n))), o)
			}
		}
		if k != scriptClassic || e.z.ownScriptsOff.Load() {
			return
		}
		src := strings.TrimSpace(scriptSrc(n))
		if ok, _ := e.cspScript(n, e.resolveIf(src), p.TextIn(n), true); !ok {
			return
		}
		var s *scriptSource
		if src != "" {
			s = e.classicSource(n)
		} else if text := p.TextIn(n); len(text) > parseAside {
			s = &scriptSource{n: n, fetchOpts: scriptOpts(n), src: text, at: p.At()}
			e.parseInlineAside(s)
		} else {
			return
		}
		if e.soon == nil {
			e.soon = map[*dom.Node]*scriptSource{}
		}
		e.soon[n] = s
	})
}

// parseOn has the parser go on, with p: to the end of the next script, or
// as far as the page has come.
func (e *scriptEnv) parseOn(p *dom.Parsed) {
	f := e.d.feed
	f.build.Live = true
	e.together(func() { f.build.Add(p) })
	for _, n := range f.build.Made {
		if n.Doc() == e.d.dom && n.Connected() && !n.IsScript() {
			e.met(n, true)
		}
	}
	if n := p.Script; n != nil && n.Connected() {
		if n.Doc() == e.d.dom {
			e.met(n, true) // (at its end tag)
		} else {
			// (what it's in was moved to another document: it runs in
			// neither, nor if it's moved back)
			e.ran[n], n.Started = true, true
		}
	}
	if p.Script != nil {
		e.parserAt = p.Script
	} else if k := len(f.build.Made); k > 0 {
		e.parserAt = f.build.Made[k-1]
	}
	clear(f.build.Made)
	e.renderFreed()
}

// fed is the end of the page's coming: what goes by all of it does now.
func (e *scriptEnv) fed() {
	z, d := e.z, e.d
	if !d.coming.Load() {
		return
	}
	d.coming.Store(false)
	if t := d.timing; t != nil && t.directive != "" || z.cur == d && z.target.directive != "" {
		d.needs.add(dueLayout) // (the text its address points at is looked for: placeScroll)
	}
	d.feed, e.soon, e.pageWrite = nil, nil, nil
	z.mu.Lock()
	icons := z.iconsOn && z.host == nil && z.doc == d
	if z.doc == d {
		z.scheduleRefresh(d)
	}
	z.mu.Unlock()
	if icons {
		go z.loadIcon(d, iconLinks(d))
	}
	e.parserAt = nil
	e.renderFreed()
	z.restyled()
}

// schemeSaid has the styles made again if n is a <meta>, and what it says
// changes the colour schemes the page is made for.
func (e *scriptEnv) schemeSaid(n *dom.Node) {
	if d := e.d; n.Is(atom.Meta) && n.Doc() == d.dom && d.styler != nil && !d.needs.has(dueSheets) && style.PageScheme(d.dom) != d.styler.Scheme() {
		d.needs.add(dueSheets)
		e.z.restyled()
	}
}

// headMet takes in what the parser put in that says something of the
// whole document.
func (e *scriptEnv) headMet(n *dom.Node) {
	if n.Namespace != "" {
		return
	}
	switch n.Atom {
	case atom.Base:
		e.d.base = style.DocumentBase(e.d.dom, e.d.ownBase())
	case atom.Meta:
		e.z.metaMet(e.d, n)
		e.schemeSaid(n)
		e.langSaid(n)
	case atom.Title:
		if t := e.d.dom.Title(); t != "" && t != e.d.title {
			e.z.scriptTitle(t)
		}
	}
}

// awaitSheets has runScripts go on once the style sheets the parser has
// come to are here, or have been waited for long enough: a script may ask
// what they make of the page.
func (e *scriptEnv) awaitSheets() {
	e.sheetsAwaited = true
	e.waits.after(time.Until(e.sheetsTill), func() { e.postAs(e.sheetsHere, true) })
}

func (e *scriptEnv) sheetsHere() {
	if e.sheetsAwaited && (e.sheetsBlocking == 0 || !time.Now().Before(e.sheetsTill)) {
		e.sheetsAwaited = false
		e.runScripts()
	}
}

// sheetBlocks notes that load, of a sheet the parser has just come to,
// holds up the scripts after it.
func (e *scriptEnv) sheetBlocks(load *linkLoad, n *dom.Node) {
	if load.blocks {
		return
	}
	if !e.meeting && !slices.ContainsFunc(e.scripts, func(s *scriptSource) bool { return s.link && s.n == n }) {
		return // (a script's doing; not if it only changed one the parser put in)
	}
	if m := strings.TrimSpace(n.Attr("media")); m != "" &&
		!css.ParseMediaList(css.Tokenize(m)).Matches(e.z.env(e.z.viewed.w, e.z.viewed.h, e.z.dark)) {
		return
	}
	if has(dom.Keywords(n.Attr("rel")), "alternate") {
		return
	}
	load.blocks = true
	e.sheetsBlocking++
	if h := e.d.dom.Head(); h != nil && h.Contains(n) { // (the body may have come with it)
		load.hides = true
		e.sheetsHiding++
	}
	e.sheetsTill = time.Now().Add(sheetWait)
}

// sheetCame ends that.
func (e *scriptEnv) sheetCame(load *linkLoad) {
	if load.blocks {
		load.blocks = false
		e.sheetsBlocking--
		if load.hides {
			load.hides = false
			if e.sheetsHiding--; e.sheetsHiding == 0 {
				e.z.restyled()
			}
		}
		e.sheetsHere()
	}
	e.renderFreed()
}

// holdsPicture says whether the page isn't to be shown yet: its parser is
// in its head still, or the style sheets there are coming. The one before
// it is till then (not for longer than its sheets may take). Once shown it
// stays so: sheets further on hold up only the scripts after them.
func (z *Zero) holdsPicture() bool {
	e := z.scriptsOn()
	if e == nil || e.pictured {
		return false
	}
	if (e.d.coming.Load() && e.d.dom.Body() == nil || e.sheetsHiding > 0 || e.sheetQueued()) && time.Since(e.begun) < sheetWait || e.renderHeld() {
		return true
	}
	e.pictured = true
	return false
}

// sheetQueued says whether the parser has come to a style sheet in the head
// that hasn't been asked for: the scripts before it are to run.
func (e *scriptEnv) sheetQueued() bool {
	for _, s := range e.scripts {
		if s.link && (s.n.IsStyle() || isSheetLink(s.n)) {
			if h := e.d.dom.Head(); h != nil && h.Contains(s.n) {
				return true
			}
		}
	}
	return false
}

// showsSomething says whether there's text or a picture in the page laid
// out (and it's to be shown).
func (z *Zero) showsSomething() bool {
	b := z.cur.dom.Body()
	if b == nil || z.holdsPicture() {
		return false
	}
	shows := false
	b.Walk(func(n *dom.Node) bool {
		p := n
		if n.Type == dom.TextNode && strings.TrimSpace(n.Data) != "" {
			p = n.Parent
		} else if !n.Is(atom.Img) {
			return !shows
		}
		if bx := z.page.BoxOf(p); bx != nil && !shows {
			_, _, w, h := bx.ContentBox()
			shows = w > 0 && h > 0
		}
		return !shows
	})
	return shows
}

// Parsing says the page's parser isn't through it yet: it waits for a
// script, say (safe from any goroutine).
func (z *Zero) Parsing() bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.doc != nil && z.doc.coming.Load()
}

// allIn says whether the page has been read to its end, and all of it's in
// the document.
func (f *docFeed) allIn() bool {
	if f == nil {
		return true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ended && len(f.rest) == 0
}
