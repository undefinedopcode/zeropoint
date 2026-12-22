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

// fontSet is a document's web fonts.
type fontSet struct {
	id    uint64
	faces []*webFace

	mu      sync.Mutex
	started bool
	shown   time.Time
	names   map[string]string // CSS family (normalized) → the text system's, once a face is in (a list)
	added   []string          // the text system's families added
	groups  map[string]int    // family and unicode ranges → the text system's family for them
}

type fontSrc struct {
	url    string
	format string
}

const (
	faceIdle = iota
	faceLoading
	faceReady // fetched, to add
	faceAdded
	faceFailed
)

// webFace is an @font-face rule.
type webFace struct {
	family  string // normalized
	srcs    []fontSrc
	weight  [2]float32
	italic  bool
	stretch float32
	ranges  [][2]rune
	display string

	state int
	sfnt  []byte
	axes  []woff.Axis
	at    time.Time // when it came
	// shared: its file is counted, and fetched, with another face's.
	shared bool
}

// newFontSet reads a document's @font-face rules (those whose media
// match).
func newFontSet(rules []style.FontFaceRule, env css.Env) *fontSet {
	fs := &fontSet{id: fontDocs.Add(1), names: map[string]string{}}
	for _, r := range rules {
		ok := true
		for _, m := range r.Media {
			ok = ok && m.Matches(env)
		}
		if f := parseFontFace(r); ok && f != nil {
			fs.faces = append(fs.faces, f)
		}
	}
	return fs
}

// parseFontFace reads an @font-face rule's descriptors (nil: no family or
// nothing to load).
func parseFontFace(r style.FontFaceRule) *webFace {
	f := &webFace{weight: [2]float32{400, 400}, stretch: 100, display: "auto"}
	for _, d := range r.Decls {
		v := trimWS(d.Value)
		switch d.Name {
		case "font-family":
			var parts []string
			for _, t := range v {
				if t.Kind == css.String || t.Kind == css.Ident {
					parts = append(parts, t.Value)
				}
			}
			f.family = font.NormalizeFamily(strings.Join(parts, " "))
		case "src":
			f.srcs = parseFontSrc(v, r.Base)
		case "font-weight":
			var ws []float32
			for _, t := range v {
				switch {
				case t.Kind == css.Number:
					ws = append(ws, float32(t.Num))
				case t.Kind == css.Ident && strings.EqualFold(t.Value, "bold"):
					ws = append(ws, 700)
				case t.Kind == css.Ident && strings.EqualFold(t.Value, "normal"):
					ws = append(ws, 400)
				}
			}
			if len(ws) == 1 {
				f.weight = [2]float32{ws[0], ws[0]}
			} else if len(ws) >= 2 {
				f.weight = [2]float32{min(ws[0], ws[1]), max(ws[0], ws[1])}
			}
		case "font-style":
			for _, t := range v {
				if t.Kind == css.Ident && (strings.EqualFold(t.Value, "italic") || strings.EqualFold(t.Value, "oblique")) {
					f.italic = true
				}
			}
		case "font-stretch":
			for _, t := range v {
				if t.Kind == css.Percentage {
					f.stretch = float32(t.Num)
					break
				}
				if t.Kind == css.Ident {
					if p, ok := stretches[strings.ToLower(t.Value)]; ok {
						f.stretch = p
						break
					}
				}
			}
		case "unicode-range":
			for _, t := range v {
				if t.Kind == css.URange {
					if lo, hi, ok := parseURange(t.Value); ok {
						f.ranges = append(f.ranges, [2]rune{lo, hi})
					}
				}
			}
		case "font-display":
			if len(v) > 0 && v[0].Kind == css.Ident {
				f.display = strings.ToLower(v[0].Value)
			}
		}
	}
	if f.family == "" || len(f.srcs) == 0 {
		return nil
	}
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

// parseFontSrc reads src: url(…) format(…), …; local() and formats the
// engine can't read are left out.
func parseFontSrc(ts []css.Token, base *url.URL) []fontSrc {
	var out []fontSrc
	var cur fontSrc
	inFormat, inURL, skip := false, false, false
	flush := func() {
		if cur.url != "" && !skip && readableFont(cur) {
			if base != nil {
				if u, err := base.Parse(cur.url); err == nil {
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
			skip = true
		case t.Kind == css.Function && strings.EqualFold(t.Value, "tech"):
			skip = true // color fonts and the like: not yet
		case t.Kind == css.RParen:
			inFormat, inURL = false, false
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
func (f *webFace) covers(runes map[rune]bool) bool {
	if len(f.ranges) == 0 {
		return true
	}
	for r := range runes {
		for _, rg := range f.ranges {
			if r >= rg[0] && r <= rg[1] {
				return true
			}
		}
	}
	return false
}

// start begins fetching the faces the document uses, once it's styled
// (UI thread).
func (z *Zero) startFonts(d *zeroDoc) {
	fs := d.fonts
	if fs == nil || len(fs.faces) == 0 {
		return
	}
	fs.mu.Lock()
	if fs.started {
		fs.mu.Unlock()
		return
	}
	fs.started = true
	if fs.shown.IsZero() {
		fs.shown = time.Now()
	}
	fs.mu.Unlock()
	used := map[string]bool{}
	type look struct {
		family string
		weight float32
		italic bool
	}
	looks := map[look]bool{} // (how text of the page looks)
	runes := map[rune]bool{}
	d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		switch n.Type {
		case dom.ElementNode:
			if c := style.Of(n); c != nil {
				for _, f := range c.Font.Families {
					fam := font.NormalizeFamily(f)
					used[fam] = true
					looks[look{fam, float32(c.Font.Weight), c.Font.Style == "italic" || c.Font.Style == "oblique"}] = true
				}
				if c.Display.Kind == style.DisplayNone {
					return false
				}
			}
		case dom.TextNode:
			for _, r := range n.Data {
				if len(runes) < 4096 {
					runes[r] = true
				}
			}
		}
		return true
	})
	// A file is fetched once for the faces that share it (a variable
	// font's weights). Those of a weight and style the page's text has
	// come first, if there are more files than it may have.
	var files [][]*webFace
	at := map[string]int{}
	n := 0
	for _, f := range fs.faces {
		if f.state != faceIdle {
			if !f.shared {
				n++
			}
			continue
		}
		if !used[f.family] || !f.covers(runes) {
			continue
		}
		key := f.srcKey()
		i, ok := at[key]
		if !ok {
			i = len(files)
			at[key] = i
			files = append(files, nil)
		}
		files[i] = append(files[i], f)
	}
	wanted := func(fs []*webFace) bool {
		return slices.ContainsFunc(fs, func(f *webFace) bool {
			for l := range looks {
				if l.family == f.family && l.italic == f.italic && l.weight >= f.weight[0] && l.weight <= f.weight[1] {
					return true
				}
			}
			return false
		})
	}
	first := map[*webFace]bool{}
	for _, fs := range files {
		first[fs[0]] = wanted(fs)
	}
	slices.SortStableFunc(files, func(a, b []*webFace) int {
		switch x, y := first[a[0]], first[b[0]]; {
		case x == y:
			return 0
		case x:
			return -1
		}
		return 1
	})
	for _, faces := range files {
		if n >= fontFilesMax {
			break
		}
		n++
		for i, f := range faces {
			f.state, f.shared = faceLoading, i > 0
		}
		go z.fetchFont(d, faces)
	}
}

// srcKey is where a face is loaded from, as a key.
func (f *webFace) srcKey() string {
	var b strings.Builder
	for _, s := range f.srcs {
		b.WriteString(s.url + "\n")
	}
	return b.String()
}

// ruleKey is what makes a face's rule one of its own.
func (f *webFace) ruleKey() string {
	return fmt.Sprint(f.family, "\n", f.weight, f.italic, f.stretch, f.ranges, "\n", f.srcKey())
}

// fetchFont fetches the file of faces (trying their sources in turn).
func (z *Zero) fetchFont(d *zeroDoc, faces []*webFace) {
	// Not the navigation's context: that ends when the page has loaded.
	ctx, cancel := context.WithTimeout(context.Background(), loadLimit)
	defer cancel()
	var sfnt []byte
	for _, s := range faces[0].srcs {
		b, err := fetchFontFile(ctx, z.fetch, s.url, d.url)
		if err != nil {
			continue
		}
		if sfnt, err = woff.Decode(b); err == nil {
			break
		}
	}
	fs := d.fonts
	fs.mu.Lock()
	for _, f := range faces {
		if sfnt == nil {
			f.state = faceFailed
		} else {
			f.state, f.sfnt, f.axes, f.at = faceReady, sfnt, woff.Axes(sfnt), time.Now()
		}
	}
	fs.mu.Unlock()
	if sfnt != nil {
		z.restyleLate(d) // a frame, to add it
	}
}

func fetchFontFile(ctx context.Context, f Fetcher, src string, ref *url.URL) ([]byte, error) {
	u, err := url.Parse(src)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "data" {
		return dataURL(src)
	}
	r, err := f.Fetch(ctx, &Request{URL: u, Referrer: ref, Dest: "font", Mode: "cors", Header: http.Header{"Accept": {"font/woff2,font/woff,*/*;q=0.5"}}})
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
	defer fs.mu.Unlock()
	added := false
	for _, f := range fs.faces {
		if f.state != faceReady {
			continue
		}
		late := f.at.Sub(fs.shown)
		if f.display == "optional" && late > 100*time.Millisecond || f.display == "fallback" && late > 3*time.Second {
			f.state, f.sfnt = faceFailed, nil // came too late to swap in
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
		if err := ts.AddFont(name, f.sfnt, f.textFaces()); err != nil {
			f.state = faceFailed
			continue
		}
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
	if fs == nil {
		return ""
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.names[font.NormalizeFamily(family)]
}

// dropFonts takes a document's fonts out of the text system (it's no
// longer shown); they're added again if it is.
func (z *Zero) dropFonts(d *zeroDoc, ts *text.System) {
	fs := d.fonts
	if fs == nil || ts == nil {
		return
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for _, n := range fs.added {
		ts.RemoveFont(n)
	}
	fs.added = nil
	clear(fs.names)
	for _, f := range fs.faces {
		if f.state == faceAdded {
			f.state, f.at = faceReady, fs.shown
		}
	}
}

// mergeFonts takes the @font-face rules of sheets that came late (UI
// thread): new faces join, and are fetched if the page is already.
func (z *Zero) mergeFonts(d *zeroDoc, env css.Env) {
	if d.fonts == nil {
		return
	}
	fresh := newFontSet(d.styler.FontFaces, env)
	fs := d.fonts
	fs.mu.Lock()
	have := map[string]bool{}
	for _, f := range fs.faces {
		have[f.ruleKey()] = true
	}
	grew := false
	for _, f := range fresh.faces {
		if !have[f.ruleKey()] {
			fs.faces = append(fs.faces, f)
			grew = true
		}
	}
	restart := grew && fs.started
	fs.started = false
	fs.mu.Unlock()
	if !restart {
		return
	}
	// Fetch the new ones the page uses (startFonts skips those started).
	z.startFonts(d)
}
