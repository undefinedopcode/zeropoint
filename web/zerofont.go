package web

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-text/typesetting/font"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/woff"
)

// Web fonts: a page's @font-face rules. Once the page is styled, the faces
// of the families it uses (and whose unicode-range covers its text) are
// fetched, WOFF2, WOFF, TrueType or OpenType; text shows in the fallback
// fonts meanwhile and is laid out again as each arrives (font-display:
// optional and fallback give up on fonts that come after 100ms and 3s).
// A variable font's weight range gives a face per hundred, each its own
// instance. The faces are added to the text system under a name of the
// document's own, and taken away with it.

// Limits on what a page's fonts may take.
const (
	fontFileMax  = 12 << 20
	fontFilesMax = 48
)

var fontDocs atomic.Uint64 // names fonts per document

// fontSet is a document's web fonts (or a worker's): document.fonts.
type fontSet struct {
	// early: some have been added for a canvas since the page was laid out.
	early bool
	id    uint64

	mu    sync.Mutex
	faces []*webFace          // the sheets' rules', then those scripts added
	from  []*css.Decl         // the rules read, by their first declaration (see rules)
	shown map[string]bool     // the families (normalized) some face of is in
	names map[fontLook]string // what's drawn in for a family (families) and look: the text system's families
	added []string            // the text system's families added, one for each way a face is drawn
	gen   int                 // goes up when faces come in or go
	ts    *text.System        // where they are
	files map[string]bool     // fetched for the page
	news  []*webFace          // whose state changed since scripts were told
	tell  func()              // tells them there's news (unlock does it)
	told  bool                // it has

	// needs is the document's: dueFonts is a face come, or one in use has gone or changed: the page is
	// to be laid out for it. stale: the text system's are to be added
	// anew. scan: faces the page's text takes are to be looked for, which
	// took scanCost last time, at scanned.
	needs    *needs
	stale    bool
	scan     bool
	scanCost time.Duration
	scanned  time.Time
}

type fontSrc struct {
	url     string
	local   string // an installed font's name, in place of url
	format  string
	undrawn bool // of a kind of font whose colours the engine doesn't draw
}

const (
	faceIdle = iota
	faceLoading
	faceReady // fetched, to add
	faceAdded
	faceLate // loaded, but not to show
	faceFailed
)

// webFace is an @font-face rule, or a FontFace a script made.
type webFace struct {
	family  string // normalized
	srcs    []fontSrc
	weight  [2]float32
	slope   [2]float32 // in degrees
	stretch [2]float32
	// Those that aren't said, which a variable font's own ranges are for.
	autoWeight, autoSlope, autoStretch bool
	// size-adjust (1: as it is) and the metrics' overrides.
	size                 float32
	ascent, descent, gap text.Override
	insts                map[string]string // the text system's family for each way it's drawn
	ranges               [][2]rune
	display              string

	descs  map[string]string // the descriptors given, as a FontFace shows them
	key    string            // the rule, as written
	script bool              // a script's, not a rule's
	in     bool              // in document.fonts
	under  bool              // a later face of the same family, weight, style and characters takes its place

	state     int
	font      *text.WebFont
	axes      []woff.Axis
	began, at time.Time // when it was asked for, and came
	put       bool      // a script put it in the set, its font come: it shows at once
	told      bool      // scripts have been told it's come: so it shows
}

// newFontSet reads a document's @font-face rules (those whose media
// match).
func newFontSet(n *needs, rules []style.FontFaceRule, env css.Env) *fontSet {
	fs := &fontSet{told: true, needs: n, id: fontDocs.Add(1)}
	fs.rules(rules, env)
	return fs
}

// rules makes the set's faces those of the document's @font-face rules
// (whose media match) as they are now, and what scripts added; faces
// whose rules are as they were stay as they are.
func (fs *fontSet) rules(rules []style.FontFaceRule, env css.Env) {
	fs.mu.Lock()
	defer fs.unlock()
	var from []*css.Decl
	var now []style.FontFaceRule
	for _, r := range rules {
		ok := len(r.Decls) > 0
		for _, m := range r.Media {
			ok = ok && m.Matches(env)
		}
		if ok {
			from, now = append(from, &r.Decls[0]), append(now, r)
		}
	}
	if slices.Equal(from, fs.from) {
		return // (the same rules, of the same sheets)
	}
	fs.from = from
	had := map[string][]*webFace{}
	var scripts []*webFace
	for _, f := range fs.faces {
		if f.script {
			scripts = append(scripts, f)
		} else {
			had[f.key] = append(had[f.key], f)
		}
	}
	fs.faces = nil
	for _, r := range now {
		f := parseFontFace(r)
		if f == nil {
			continue
		}
		if h := had[f.key]; len(h) > 0 {
			f, had[f.key] = h[0], h[1:]
		} else {
			f.in, fs.scan = true, true
		}
		fs.faces = append(fs.faces, f)
	}
	fs.faces = append(fs.faces, scripts...)
	last := map[string]bool{}
	for i := len(fs.faces) - 1; i >= 0; i-- {
		f := fs.faces[i]
		k := fmt.Sprint(f.family, "\x00", f.weight, f.slope, f.stretch, f.rangeKey())
		if under := last[k]; under != f.under {
			f.under = under
			if f.state == faceAdded {
				fs.stale = true
			}
			fs.needs.add(dueFonts)
		}
		last[k] = true
	}
	for _, h := range had {
		for _, f := range h {
			fs.gone(f)
		}
	}
}

// gone is a face taken out of the set (fs.mu held).
func (fs *fontSet) gone(f *webFace) {
	f.in = false
	if f.state == faceAdded {
		fs.stale = true
		fs.needs.add(dueFonts)
	}
}

func newWebFace() *webFace {
	return &webFace{weight: [2]float32{400, 400}, stretch: [2]float32{100, 100}, autoWeight: true, autoSlope: true, autoStretch: true, size: 1, display: "auto", descs: map[string]string{}}
}

// parseFontFace reads an @font-face rule's descriptors (nil: no family or
// source).
func parseFontFace(r style.FontFaceRule) *webFace {
	f := newWebFace()
	src := false
	var key strings.Builder
	for _, d := range r.Decls {
		v := css.TrimWS(d.Value)
		key.WriteString(d.Name + ":" + css.Serialize(v) + ";")
		if d.Name == "src" {
			srcs, _ := parseFontSrc(v, r.Base)
			if drawn := slices.DeleteFunc(slices.Clone(srcs), func(s fontSrc) bool { return s.undrawn }); len(drawn) > 0 {
				srcs = drawn // (one it does draw, if there is one)
			}
			if len(srcs) > 0 {
				f.srcs, src = srcs, true
			}
		} else {
			f.set(d.Name, v)
		}
	}
	if f.family == "" || !src {
		return nil
	}
	f.key = key.String() + f.srcKey()
	return f
}

func trimWS(ts []css.Token) []css.Token {
	var out []css.Token
	for _, t := range ts {
		if t.Kind != css.Whitespace {
			out = append(out, t)
		}
	}
	return out
}

// parseFontSrc reads src: url(…) format(…) tech(…), local(…), …, each on
// its own: one that's wrong, or asks for what the engine hasn't, is left
// out. text is what's left as Chrome writes it.
func parseFontSrc(ts []css.Token, base *url.URL) (srcs []fontSrc, text string) {
	var texts []string
	for _, p := range css.SplitTop(ts, css.Comma) {
		s, t, ok := oneFontSrc(css.TrimWS(p))
		if !ok {
			continue
		}
		if s.url != "" && base != nil {
			if u, err := refURL(base, s.url); err == nil {
				s.url = u.String()
			}
		}
		srcs, texts = append(srcs, s), append(texts, t)
	}
	return srcs, strings.Join(texts, ", ")
}

func init() {
	style.FontSrcText = func(v []css.Token) (string, bool) {
		srcs, t := parseFontSrc(v, nil)
		return t, len(srcs) > 0
	}
}

func oneFontSrc(p []css.Token) (s fontSrc, text string, ok bool) {
	str := func(v string) string { return css.Serialize([]css.Token{{Kind: css.String, Value: v}}) }
	if len(p) == 0 {
		return s, "", false
	}
	mods := ""
	// next is the function p starts with, its arguments, and takes it off.
	next := func() (string, []css.Token) {
		if len(p) == 0 || p[0].Kind != css.Function {
			return "", nil
		}
		name := strings.ToLower(p[0].Value)
		in, end := css.Block(p, 0)
		p = css.TrimWS(p[end:])
		return name, css.TrimWS(in)
	}
	if p[0].Kind == css.URL {
		s.url, p = p[0].Value, css.TrimWS(p[1:])
	} else {
		name, in := next()
		switch {
		case name == "local" && len(p) == 0 && len(in) == 1 && in[0].Kind == css.String:
			s.local = in[0].Value
		case name == "local" && len(p) == 0 && len(in) > 0:
			var ws []string
			for _, t := range in {
				if t.Kind == css.Ident {
					ws = append(ws, t.Value)
				} else if t.Kind != css.Whitespace {
					return s, "", false
				}
			}
			if len(ws) == 1 && fontWide[strings.ToLower(ws[0])] && !style.Generic(strings.ToLower(ws[0])) {
				return s, "", false
			}
			s.local = strings.Join(ws, " ")
		case name == "url":
			var fine bool
			if s.url, mods, fine = css.URLArgs(in); !fine {
				return s, "", false
			}
		default:
			return s, "", false
		}
		if s.local != "" {
			return s, "local(" + str(s.local) + ")", true
		}
	}
	text = "url(" + str(s.url) + mods + ")"
	if len(p) == 0 {
		return s, text, readableFont(s)
	}
	name, in := next()
	if name == "format" {
		if len(in) != 1 || in[0].Kind != css.String && in[0].Kind != css.Ident {
			return s, "", false
		}
		s.format = strings.ToLower(in[0].Value)
		if !readableFont(s) || in[0].Kind == css.Ident && strings.HasSuffix(s.format, "-variations") {
			return s, "", false
		}
		text += " format(" + str(in[0].Value) + ")"
		if len(p) == 0 {
			return s, text, true
		}
		name, in = next()
	}
	if name != "tech" || len(p) > 0 {
		return s, "", false
	}
	var techs []string
	for _, t := range css.SplitTop(in, css.Comma) {
		t = css.TrimWS(t)
		if len(t) != 1 || t[0].Kind != css.Ident || !fontTechs[strings.ToLower(t[0].Value)] {
			return s, "", false
		}
		k := strings.ToLower(t[0].Value)
		s.undrawn = s.undrawn || strings.HasPrefix(k, "color-colr")
		techs = append(techs, k)
	}
	return s, text + " tech(" + strings.Join(techs, ", ") + ")", true
}

// fontTechs are what a source may say its font needs that the engine has.
var fontTechs = map[string]bool{"features-opentype": true, "features-aat": true, "color-colrv0": true, "color-colrv1": true,
	"color-sbix": true, "color-cbdt": true, "variations": true, "palettes": true, "variations-avarv2": true}

// readableFont says whether a source's format, or its address, is a font
// the engine reads.
func readableFont(s fontSrc) bool {
	switch strings.TrimSuffix(s.format, "-variations") {
	case "woff2", "woff", "truetype", "opentype", "collection":
		return true
	case "":
		p := strings.ToLower(s.url)
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p = p[:i]
		}
		return !strings.HasSuffix(p, ".eot") && !strings.HasSuffix(p, ".svg") && !strings.HasPrefix(p, "data:image")
	}
	return false
}

// parseURange reads U+41, U+0-7F, U+4??.
func parseURange(s string) (lo, hi rune, ok bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if !strings.HasPrefix(s, "U+") {
		return 0, 0, false
	}
	s = s[2:]
	a, b, isRange := strings.Cut(s, "-")
	if strings.Contains(a, "?") {
		l, e1 := strconv.ParseUint(strings.ReplaceAll(a, "?", "0"), 16, 32)
		h, e2 := strconv.ParseUint(strings.ReplaceAll(a, "?", "F"), 16, 32)
		return rune(l), rune(h), e1 == nil && e2 == nil
	}
	l, err := strconv.ParseUint(a, 16, 32)
	if err != nil {
		return 0, 0, false
	}
	h := l
	if isRange {
		if h, err = strconv.ParseUint(b, 16, 32); err != nil {
			return 0, 0, false
		}
	}
	if h < l || h > 0x10ffff {
		return 0, 0, false
	}
	return rune(l), rune(h), true
}

// rangeKey is a face's unicode ranges as a key.
func (f *webFace) rangeKey() string {
	var b strings.Builder
	for _, r := range f.ranges {
		b.WriteString(strconv.Itoa(int(r[0])) + "-" + strconv.Itoa(int(r[1])) + ",")
	}
	return b.String()
}

// covers says whether a face's ranges take any of the runes.
func (f *webFace) covers(runes *runeSet) bool {
	if len(f.ranges) == 0 {
		return true
	}
	for _, rg := range f.ranges {
		if runes.in(rg[0], rg[1]) {
			return true
		}
	}
	return false
}

// firstText is what n's text begins with, about as much as is given: its
// ::first-letter or ::first-line is of that.
func firstText(n *dom.Node, most int) (s string) {
	n.Walk(func(x *dom.Node) bool {
		if x.Type == dom.TextNode && len(s) < most {
			t := strings.TrimSpace(x.Data)
			s += t[:min(len(t), most)]
		}
		return len(s) < most
	})
	return s
}

// startFonts fetches the faces the document's text takes that aren't yet,
// once it's styled and laid out (UI thread). Looking again and again
// takes a small part of the time at most: put off, it's done by a later
// frame (now: not put off).
func (z *Zero) startFonts(d *zeroDoc, now bool) {
	fs := d.fonts
	if fs == nil {
		return
	}
	fs.mu.Lock()
	defer fs.unlock()
	fs.scan = false
	if !slices.ContainsFunc(fs.faces, func(f *webFace) bool { return f.state == faceIdle }) {
		return
	}
	if wait := 20*fs.scanCost - time.Since(fs.scanned); wait > 0 && !now {
		fs.scan = true
		z.waits.after(wait, z.restyled)
		return
	}
	t := time.Now()
	runes := map[fontLook]*runeSet{}
	var looks []fontLook // (in the order they come)
	of := map[*style.Style]*runeSet{}
	at := func(s *style.Style) *runeSet {
		rs := of[s]
		if rs == nil {
			l := lookOf(s.Font)
			if rs = runes[l]; rs == nil {
				rs = &runeSet{}
				runes[l] = rs
				looks = append(looks, l)
			}
			of[s] = rs
		}
		return rs
	}
	d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		switch n.Type {
		case dom.ElementNode:
			c := style.Of(n)
			if c == nil {
				return true
			}
			if c.Display.Kind == style.DisplayNone {
				return false
			}
			switch n.Atom {
			case atom.Input, atom.Textarea, atom.Select, atom.Button:
				at(c.Style).add(asciiText + n.Attr("value") + n.Attr("placeholder")) // (what's typed in it)
			}
			for _, p := range append(c.Extras.Made(), c.Before, c.After, c.Marker, c.Check, c.Icon) {
				if p == nil {
					continue
				}
				for _, it := range p.Content {
					if at(p).add(it.Text); it.Kind != "text" {
						at(p).add(asciiText)
					}
				}
			}
			if c.Letter != nil {
				at(c.Letter).add(firstText(n, 32))
			}
			if c.Line != nil {
				at(c.Line).add(firstText(n, 512))
			}
		case dom.TextNode:
			if strings.Trim(n.Data, " \t\n\r\f") == "" { // (a no-break space is text)
				return true
			}
			p := n.Parent
			if p != nil && p.Type != dom.ElementNode {
				p = p.HostParent()
			}
			if p != nil {
				if c := style.Of(p); c != nil {
					at(c.Style).add(n.Data)
				}
			}
		}
		return true
	})
	var want []*webFace
	for _, l := range looks {
		if !runes[l].empty() {
			want = append(want, fs.matching(l, runes[l])...)
		}
	}
	fs.load(z, d.url, want, false)
	fs.scanned, fs.scanCost = time.Now(), time.Since(t)
}

// asciiText is the characters most text is of.
const asciiText = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 .,-"

// lookOf is what faces are matched by of a font.
func lookOf(f style.Font) fontLook {
	l := fontLook{weight: cmp.Or(f.Weight, 400), slope: f.Slope(), stretch: cmp.Or(f.Stretch, 100)}
	fams := make([]string, 0, len(f.Families))
	for _, n := range f.Families {
		if !style.Generic(n) {
			fams = append(fams, font.NormalizeFamily(strings.Trim(n, `"`)))
		}
	}
	l.families = strings.Join(fams, "\n")
	return l
}

// drawn fetches the faces text a canvas draws in font f takes.
func (fs *fontSet) drawn(z *Zero, ref *url.URL, f style.Font, text string) {
	fs.mu.Lock()
	defer fs.unlock()
	if !slices.ContainsFunc(fs.faces, func(f *webFace) bool { return f.state == faceIdle }) {
		return
	}
	var rs runeSet
	rs.add(text)
	fs.load(z, ref, fs.matching(lookOf(f), &rs), false)
}

// load fetches those of faces that aren't yet: a file once for those that
// share it (a variable font's weights). A page may have only so many,
// unless a script asks for them (asked). fs.mu is held.
func (fs *fontSet) load(z *Zero, ref *url.URL, faces []*webFace, asked bool) {
	var files [][]*webFace
	at := map[string]int{}
	for _, f := range faces {
		if f.state != faceIdle {
			continue
		}
		key := f.srcKey()
		i, ok := at[key]
		if !ok {
			if len(fs.files) >= fontFilesMax && !asked && !fs.files[key] {
				continue
			}
			if fs.files == nil {
				fs.files = map[string]bool{}
			}
			fs.files[key] = true
			i = len(files)
			at[key] = i
			files = append(files, nil)
		}
		files[i] = append(files[i], f)
		f.began = time.Now()
		fs.turn(f, faceLoading)
	}
	for _, faces := range files {
		go z.fetchFont(fs, ref, faces)
	}
}

// turn is a face's state changed, which scripts are told (fs.mu held).
func (fs *fontSet) turn(f *webFace, state int) {
	f.state = state
	fs.news = append(fs.news, f)
	fs.told = false
}

// unlock lets go of fs.mu, and then tells scripts of any news: what does
// that takes the page's lock, which a paint holds as it asks for a font
// (an SVG's text).
func (fs *fontSet) unlock() {
	tell := fs.tell
	if fs.told || tell == nil {
		tell = nil
	}
	fs.told = true
	fs.mu.Unlock()
	if tell != nil {
		tell()
	}
}

// loading says whether any of the set's faces is being fetched.
func (fs *fontSet) loading() bool {
	fs.mu.Lock()
	defer fs.unlock()
	return slices.ContainsFunc(fs.faces, func(f *webFace) bool { return f.state == faceLoading })
}

// srcKey is where a face is loaded from, as a key.
func (f *webFace) srcKey() string {
	var b strings.Builder
	for _, s := range f.srcs {
		if s.local != "" {
			b.WriteString("local " + s.local)
		}
		b.WriteString(s.url + "\n")
	}
	return b.String()
}

// fetchFont fetches the file of faces (trying their sources in turn).
func (z *Zero) fetchFont(fs *fontSet, ref *url.URL, faces []*webFace) {
	pol := z.pagePol()
	// Not the navigation's context: that ends when the page has loaded.
	ctx, cancel := context.WithTimeout(context.Background(), loadLimit)
	defer cancel()
	var sfnt []byte
	var font *text.WebFont
	for _, s := range faces[0].srcs {
		if s.local != "" {
			if sfnt = text.LocalFont(s.local); sfnt != nil {
				if font = readFont(sfnt); font != nil {
					break
				}
			}
			continue
		}
		b, err := fetchFontFile(ctx, z.fetch, s.url, ref, pol)
		if err != nil {
			continue
		}
		if sfnt, err = woff.Decode(b); err == nil {
			if font = readFont(sfnt); font != nil {
				break
			}
		}
	}
	var axes []woff.Axis
	if font != nil {
		axes = woff.Axes(sfnt)
	}
	fs.mu.Lock()
	for _, f := range faces {
		if font == nil {
			fs.turn(f, faceFailed)
		} else {
			fs.came(f, font, axes)
		}
	}
	fs.unlock()
	if font != nil {
		z.restyled() // a frame, to add it
	}
}

// came is a face's font come (fs.mu held).
func (fs *fontSet) came(f *webFace, font *text.WebFont, axes []woff.Axis) {
	f.font, f.axes, f.at = font, axes, time.Now()
	fs.turn(f, faceReady)
	if f.in {
		fs.needs.add(dueFonts)
	}
}

func fetchFontFile(ctx context.Context, f Fetcher, src string, ref *url.URL, pol *pagePolicy) ([]byte, error) {
	u, err := url.Parse(src)
	if err != nil {
		return nil, err
	}
	if !pol.lets("font-src", u) {
		return nil, errPolicy
	}
	if u.Scheme == "data" {
		return dataURL(src)
	}
	r, err := f.Fetch(ctx, &Request{URL: u, Referrer: ref, Dest: "font", Mode: "cors", Anonymous: ref != nil && !sameOrigin(u, ref), Header: http.Header{"Accept": {"font/woff2,font/woff,*/*;q=0.5"}}, refuse: pol.hop("font-src", u)})
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.Status >= 400 {
		return nil, errStatus(r.Status)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, fontFileMax+1))
	if err != nil {
		return nil, err
	}
	if len(b) > fontFileMax {
		return nil, errStatus(413)
	}
	return b, nil
}

type errStatus int

func (e errStatus) Error() string { return "status " + strconv.Itoa(int(e)) }

// addFonts adds the faces that have come to the text system; it reports
// whether any were (the page must be laid out again). UI thread.
func (z *Zero) addFonts(d *zeroDoc, ts *text.System) bool {
	fs := d.fonts
	if fs == nil || ts == nil {
		return false
	}
	fs.mu.Lock()
	defer fs.unlock()
	if !fs.needs.take(dueFonts) {
		return false
	}
	early := fs.early
	fs.early = false
	// A font that's come while a script runs waits till it's done: what
	// it measures doesn't change under it.
	since := int64(0)
	if z.js != nil {
		since = z.js.agent.since.Load()
	}
	added := early
	if fs.stale {
		fs.stale, added = false, true
		fs.drop(ts)
	}
	for _, f := range fs.faces {
		if f.state != faceReady || f.under {
			continue
		}
		if since != 0 && !f.put && !f.told && f.at.UnixNano() > since {
			fs.needs.add(dueFonts)
			continue
		}
		late := f.at.Sub(f.began)
		if f.display == "optional" && late > 100*time.Millisecond || f.display == "fallback" && late > 3*time.Second {
			f.state = faceLate // to swap in
			continue
		}
		f.state = faceAdded
		if fs.shown == nil {
			fs.shown = map[string]bool{}
		}
		fs.shown[f.family], fs.ts = true, ts
		clear(fs.names)
		fs.gen++
		added = true
	}
	return added
}

// addFontsEarly is addFonts for what a canvas draws or measures, before the
// page is laid out with them.
func (z *Zero) addFontsEarly(d *zeroDoc, ts *text.System) {
	fs := d.fonts
	fs.mu.Lock()
	ready := fs.needs.has(dueFonts) && slices.ContainsFunc(fs.faces, func(f *webFace) bool { return f.state == faceReady })
	fs.unlock()
	if !ready || !z.addFonts(d, ts) {
		return
	}
	fs.mu.Lock()
	fs.early = true
	fs.needs.add(dueFonts)
	fs.unlock()
	z.restyled()
}

// webFont is the text system's families a CSS one of font f is drawn in,
// if the page has a face for it in (layout.Layout.WebFont). As in Chrome,
// one that's still to come isn't stood in for by the family's others.
func (fs *fontSet) webFont(f style.Font, family string) string {
	if fs == nil || style.Generic(family) {
		return ""
	}
	fs.mu.Lock()
	defer fs.unlock()
	if len(fs.shown) == 0 {
		return ""
	}
	fam := font.NormalizeFamily(strings.Trim(family, `"`))
	if !fs.shown[fam] {
		return ""
	}
	l := fontLook{families: fam, weight: cmp.Or(f.Weight, 400), slope: f.Slope(), stretch: cmp.Or(f.Stretch, 100)}
	if n, ok := fs.names[l]; ok {
		return n
	}
	var names []string
	for _, f := range slices.Backward(fs.best(fam, l)) { // (of two with a character, the later rule's)
		if f.state == faceAdded && !f.under {
			names = append(names, fs.instance(f, l))
		}
	}
	if fs.names == nil {
		fs.names = map[fontLook]string{}
	}
	fs.names[l] = strings.Join(names, ",")
	return fs.names[l]
}

// instancesMost is how many ways one variable font is drawn exactly as
// asked: past them (a weight that's animated) it's in steps.
const instancesMost = 100

// instance is the text system's family for face f as a font of look l
// has it: a variable font's axes are set for it (fs.mu held).
func (fs *fontSet) instance(f *webFace, l fontLook) string {
	ff := text.FontFace{Weight: f.weight[1], Italic: f.slope[1] != 0, Stretch: f.stretch[1], Ranges: f.ranges,
		Size: max(f.size, 1e-4), Ascent: f.ascent, Descent: f.descent, Gap: f.gap}
	at := map[string]float32{}
	key := ""
	for _, a := range f.axes {
		ff.AxisOrder = append(ff.AxisOrder, a.Tag)
		ff.Defaults = append(ff.Defaults, a.Default)
		var v, step float32
		var r [2]float32
		auto := false
		switch a.Tag {
		case "wght":
			v, r, auto, step = l.weight, f.weight, f.autoWeight, 25
			if auto {
				ff.Weight = a.Max
			}
		case "wdth":
			v, r, auto, step = l.stretch, f.stretch, f.autoStretch, 5
		case "slnt":
			v, r, auto, step = -l.slope, [2]float32{-f.slope[1], -f.slope[0]}, f.autoSlope, 2
			if auto {
				ff.Italic = a.Min < 0
			}
		default:
			continue
		}
		if len(f.insts) >= instancesMost {
			v = float32(math.Round(float64(v/step))) * step
		}
		if !auto {
			v = min(max(v, r[0]), r[1])
		}
		at[a.Tag] = min(max(v, a.Min), a.Max)
		key += fmt.Sprint(a.Tag, at[a.Tag], " ")
	}
	if n, ok := f.insts[key]; ok {
		return n
	}
	if len(at) > 0 {
		ff.Axes = at
	} else {
		ff.AxisOrder, ff.Defaults = nil, nil
	}
	name := "zpwf" + strconv.FormatUint(fs.id, 10) + "-" + strconv.Itoa(len(fs.added)) + "-" + strconv.Itoa(fs.gen) + "-" + strings.ReplaceAll(f.family, ",", " ")
	fs.ts.AddFont(name, f.font, []text.FontFace{ff})
	if f.insts == nil {
		f.insts = map[string]string{}
	}
	f.insts[key] = name
	fs.added = append(fs.added, name)
	return name
}

// dropFonts takes a document's fonts out of the text system (it's no
// longer shown); they're added again if it is.
func (z *Zero) dropFonts(d *zeroDoc, ts *text.System) {
	fs := d.fonts
	if fs == nil || ts == nil {
		return
	}
	fs.mu.Lock()
	defer fs.unlock()
	fs.drop(ts)
}

// drop takes the faces added out of the text system, to be added again
// (fs.mu held).
func (fs *fontSet) drop(ts *text.System) {
	for _, n := range fs.added {
		ts.RemoveFont(n)
	}
	fs.added = nil
	fs.gen++
	clear(fs.names)
	clear(fs.shown)
	for _, f := range fs.faces {
		clear(f.insts)
		if f.state == faceAdded {
			f.state, f.at = faceReady, f.began
			fs.needs.add(dueFonts)
		}
	}
}

// mergeFonts takes the @font-face rules of sheets that came late, or that
// scripts changed (UI thread).
func (z *Zero) mergeFonts(d *zeroDoc, env css.Env) {
	if d.fonts != nil {
		d.fonts.rules(d.styler.FontFaces, env)
	}
}
