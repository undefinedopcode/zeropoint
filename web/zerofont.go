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
	id uint64

	mu     sync.Mutex
	faces  []*webFace        // the sheets' rules', then those scripts added
	from   []*css.Decl       // the rules read, by their first declaration (see rules)
	names  map[string]string // CSS family (normalized) → the text system's, once a face is in (a list)
	added  []string          // the text system's families added
	groups map[string]int    // family and unicode ranges → the text system's family for them
	files  int               // fetched for the page
	news   []*webFace        // whose state changed since scripts were told
	tell   func()            // tells them there's news (unlock does it)
	told   bool              // it has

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
	url    string
	local  string // an installed font's name, in place of url
	format string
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
	italic  bool
	stretch float32
	ranges  [][2]rune
	display string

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
}

// newFontSet reads a document's @font-face rules (those whose media
// match).
func newFontSet(n *needs, rules []style.FontFaceRule, env css.Env) *fontSet {
	fs := &fontSet{told: true, needs: n, id: fontDocs.Add(1), names: map[string]string{}}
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
		k := fmt.Sprint(f.family, "\x00", f.weight, f.italic, f.stretch, f.rangeKey())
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
	return &webFace{weight: [2]float32{400, 400}, stretch: 100, display: "auto", descs: map[string]string{}}
}

// parseFontFace reads an @font-face rule's descriptors (nil: no family or
// source).
func parseFontFace(r style.FontFaceRule) *webFace {
	f := newWebFace()
	src := false
	var key strings.Builder
	for _, d := range r.Decls {
		v := trimWS(d.Value)
		key.WriteString(d.Name + ":" + css.Serialize(v) + ";")
		if d.Name == "src" {
			f.srcs, src = parseFontSrc(v, r.Base), len(v) > 0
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

var stretches = map[string]float32{"ultra-condensed": 50, "extra-condensed": 62.5, "condensed": 75,
	"semi-condensed": 87.5, "normal": 100, "semi-expanded": 112.5, "expanded": 125, "extra-expanded": 150,
	"ultra-expanded": 200}

func trimWS(ts []css.Token) []css.Token {
	var out []css.Token
	for _, t := range ts {
		if t.Kind != css.Whitespace {
			out = append(out, t)
		}
	}
	return out
}

// parseFontSrc reads src: url(…) format(…), local(…), …; formats the
// engine can't read are left out.
func parseFontSrc(ts []css.Token, base *url.URL) []fontSrc {
	var out []fontSrc
	var cur fontSrc
	inFormat, inURL, inLocal, skip := false, false, false, false
	flush := func() {
		if cur.local != "" {
			out = append(out, fontSrc{local: cur.local})
		}
		if cur.url != "" && !skip && readableFont(cur) {
			if base != nil {
				if u, err := refURL(base, cur.url); err == nil {
					cur.url = u.String()
				}
			}
			out = append(out, cur)
		}
		cur, skip = fontSrc{}, false
	}
	for _, t := range ts {
		switch {
		case t.Kind == css.Comma && !inFormat && !inURL:
			flush()
		case t.Kind == css.URL:
			cur.url = t.Value
		case t.Kind == css.Function && strings.EqualFold(t.Value, "url"):
			inURL = true
		case t.Kind == css.Function && strings.EqualFold(t.Value, "format"):
			inFormat = true
		case t.Kind == css.Function && strings.EqualFold(t.Value, "local"):
			inLocal = true
		case inLocal && (t.Kind == css.String || t.Kind == css.Ident):
			// (a name that isn't quoted is its words)
			cur.local = strings.TrimSpace(cur.local + " " + t.Value)
		case t.Kind == css.Function && strings.EqualFold(t.Value, "tech"):
			skip = true // color fonts and the like: not yet
		case t.Kind == css.RParen:
			inFormat, inURL, inLocal = false, false, false
		case t.Kind == css.String && inURL:
			cur.url = t.Value
		case (t.Kind == css.String || t.Kind == css.Ident) && inFormat && cur.format == "":
			cur.format = strings.ToLower(t.Value)
		}
	}
	flush()
	return out
}

// readableFont says whether a source is a font the engine reads.
func readableFont(s fontSrc) bool {
	switch strings.TrimSuffix(s.format, "-variations") {
	case "woff2", "woff", "truetype", "opentype":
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
			for _, p := range []*style.Style{c.Before, c.After, c.Marker, c.Check, c.Icon} {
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
	l := fontLook{weight: float32(cmp.Or(f.Weight, 400)), italic: f.Style == "italic" || strings.HasPrefix(f.Style, "oblique"), stretch: cmp.Or(f.Stretch, 100)}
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
			if fs.files >= fontFilesMax && !asked {
				continue
			}
			fs.files++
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
	// A font that's come while a script runs waits till it's done: what
	// it measures doesn't change under it.
	since := int64(0)
	if z.js != nil {
		since = z.js.agent.since.Load()
	}
	added := false
	if fs.stale {
		fs.stale, added = false, true
		fs.drop(ts)
	}
	for _, f := range fs.faces {
		if f.state != faceReady || f.under {
			continue
		}
		if since != 0 && !f.put && f.at.UnixNano() > since {
			fs.needs.add(dueFonts)
			continue
		}
		late := f.at.Sub(f.began)
		if f.display == "optional" && late > 100*time.Millisecond || f.display == "fallback" && late > 3*time.Second {
			f.state = faceLate // to swap in
			continue
		}
		// The text system takes one face of a family for a weight and
		// style, whatever its characters: so faces of a family that split
		// it by unicode-range (latin, cyrillic, …) are a family each.
		key := f.family + "\x00" + f.rangeKey()
		g, ok := fs.groups[key]
		if !ok {
			if fs.groups == nil {
				fs.groups = map[string]int{}
			}
			g = len(fs.groups)
			fs.groups[key] = g
		}
		name := "zpwf" + strconv.FormatUint(fs.id, 10) + "-" + strconv.Itoa(g) + "-" + f.family
		ts.AddFont(name, f.font, f.textFaces())
		f.state = faceAdded
		if !slices.Contains(fs.added, name) {
			fs.added = append(fs.added, name)
			if n := fs.names[f.family]; n != "" {
				fs.names[f.family] = n + "," + name
			} else {
				fs.names[f.family] = name
			}
		}
		added = true
	}
	return added
}

// textFaces are the faces the text system gets for an @font-face rule.
func (f *webFace) textFaces() []text.FontFace {
	base := text.FontFace{Weight: f.weight[0], Italic: f.italic, Stretch: f.stretch, Ranges: f.ranges}
	// A variable font's axes are set as the rule says: Google Fonts gives
	// one file for every weight, in a rule each.
	var wght, wdth *woff.Axis
	var order []string
	var defs []float32
	for i, a := range f.axes {
		order = append(order, a.Tag)
		defs = append(defs, a.Default)
		switch a.Tag {
		case "wght":
			wght = &f.axes[i]
		case "wdth":
			wdth = &f.axes[i]
		}
	}
	face := func(w float32) text.FontFace {
		ff := base
		ff.Weight = w
		at := map[string]float32{}
		if wght != nil {
			at["wght"] = min(max(w, wght.Min), wght.Max)
		}
		if wdth != nil {
			at["wdth"] = min(max(cmp.Or(f.stretch, 100), wdth.Min), wdth.Max)
		}
		if len(at) > 0 {
			ff.Axes, ff.AxisOrder, ff.Defaults = at, order, defs
		}
		return ff
	}
	if f.weight[0] == f.weight[1] {
		return []text.FontFace{face(f.weight[0])}
	}
	var out []text.FontFace
	for w := float32(math.Ceil(float64(f.weight[0])/100) * 100); w <= f.weight[1]; w += 100 {
		out = append(out, face(w))
	}
	if len(out) == 0 {
		out = []text.FontFace{face(f.weight[0])}
	}
	return out
}

// webFont is the text system's family for a CSS one, if the page has
// fonts of it in (layout.Layout.WebFont).
func (fs *fontSet) webFont(family string) string {
	if fs == nil || style.Generic(family) {
		return ""
	}
	fs.mu.Lock()
	defer fs.unlock()
	return fs.names[font.NormalizeFamily(strings.Trim(family, `"`))]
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
	clear(fs.names)
	for _, f := range fs.faces {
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
