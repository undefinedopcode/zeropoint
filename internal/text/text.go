// Package text shapes strings into positioned glyphs (HarfBuzz-quality
// shaping from go-text/typesetting, with per-rune fallback across the
// system's fonts) and rasterizes glyphs into a render.Atlas.
//
// Sizes are physical pixels. Each '\n' starts a paragraph; paragraphs wrap
// at Unicode line-break opportunities when given a width, and may be cut
// short with an ellipsis. Mixed-direction text is ordered for display by
// the Unicode bidi algorithm (runs in visual order on each line).
package text

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"
	"golang.org/x/image/math/fixed"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Style picks a face and size.
type Style struct {
	Family string // a family name or generic: "sans-serif", "monospace", ...
	Weight font.Weight
	Italic bool    // the family's italic (or oblique) face, if it has one
	Size   float32 // pixels
	// Tab lays tabs out to stops this many spaces apart, as code editors
	// do (0: a tab is shaped as a space).
	Tab int
	// Exact keeps monospaced faces' advances as the font has them, for
	// documents (otherwise they're rounded to whole pixels, as terminals
	// do).
	Exact bool
	// Features are OpenType features to shape with, as "tag value"
	// pairs, comma-separated ("liga 0,tnum 1"); "" for the font's own.
	Features string
	// Variations are a variable font's axes to set, as "tag value"
	// pairs, comma-separated ("wght 650"); others keep the face's.
	Variations string
	// OpticalSize sets a web font's opsz axis, if it has one and
	// Variations don't (0: leave it).
	OpticalSize float32
	// NoSynth says what's not to be synthesized when the family has no
	// face for it (NoSynthWeight, NoSynthStyle): otherwise the face it
	// has is emboldened or slanted.
	NoSynth uint8
	// Adjust sizes every font by one of its metrics (CSS's
	// font-size-adjust).
	Adjust Adjust
	// Dir shapes all of the text in one direction, whatever its
	// characters' own (a caller that has done the bidi algorithm).
	Dir Dir
	// Vert is how it stands in a vertical line (upright.go).
	Vert Vert
	// Before and After are characters the text is beside, 0 for none: its
	// letters join theirs (Arabic's).
	Before, After rune
}

// Dir is a direction to shape text in.
type Dir uint8

const (
	DirAuto Dir = iota // by the bidi algorithm
	DirLTR
	DirRTL
)

// Glyph is a shaped glyph, positioned relative to its line's baseline
// origin (y grows down).
type Glyph struct {
	Face    *font.Face
	ID      font.GID
	X, Y    float32
	Cluster int           // index of the first rune the glyph renders
	size    fixed.Int26_6 // its run's size (rich text's differ)

	pen, adv float32 // pen position and advance (X includes the offset)
	in       float32 // how far X is past where the glyph's room starts, for one that's placed in it
	turn     uint8   // in a vertical line (upright.go)
	squeeze  uint16  // how wide it's drawn, in 1024ths (0: as it is; combine.go)
}

// Size is what it was shaped at, in pixels to the em.
func (g Glyph) Size() float32 { return f26(g.size) }

// Start is where g's room on its line starts.
func (g Glyph) Start() float32 { return g.X - g.in }

// Nudge is g moved by d in its room.
func (g Glyph) Nudge(d float32) Glyph {
	g.X, g.in = g.X+d, g.in+d
	return g
}

// Shift is g moved, with its room.
func (g Glyph) Shift(dx, dy float32) Glyph {
	g.X, g.Y, g.pen = g.X+dx, g.Y+dy, g.pen+dx
	return g
}

// Advance is how far the glyph moves the pen.
func (g Glyph) Advance() float32 { return g.adv }

// Line is one shaped line.
type Line struct {
	Width           float32
	Ascent, Descent float32 // both positive
	Glyphs          []Glyph
	Runes           int    // number of runes in the line
	rtl             []bool // per rune: laid out right to left
	Truncated       bool   // ends in an ellipsis: text was cut
	carets          []float32
	trail           []float32 // composed lines': where each rune ends (rows.go)
	size            fixed.Int26_6
}

// Block is shaped text: lines stacked LineHeight apart.
type Block struct {
	Lines         []*Line
	Width, Height float32
	LineHeight    float32
	Ascent        float32 // of the first line, for baselines
	// Starts are where each line starts, in runes of the text (newlines
	// counted).
	Starts []int
	// Lead is the space above each line's text within LineHeight (Wrap's
	// Leading).
	Lead float32

	ends  []int // where parts were last cut
	parts []*Line
}

// familyMap is a font map for a list of families, at whichever weight
// and style it was last asked for: one per list, not per weight and
// style too, since each has its own copy of the system's font index and
// of the fonts it has loaded (a fallback font, loaded for each).
type familyMap struct {
	fm     *fontscan.FontMap
	fams   []string // its query's families
	aspect font.Aspect
}

type richBlock struct {
	b        *Block
	families []string // its runs'
}

type blockKey struct {
	s     string
	style Style
	wrap  Wrap
}

// Wrap controls line breaking. The zero value lays out each paragraph on
// one line.
type Wrap struct {
	// MaxWidth wraps lines to this width (0: no limit).
	MaxWidth float32
	// MaxLines keeps at most this many lines (0: no limit).
	MaxLines int
	// Ellipsis ends the last kept line with "…" when text was cut: by
	// MaxLines, or, with NoWrap, by MaxWidth.
	Ellipsis bool
	// NoWrap keeps each paragraph on one line even with a MaxWidth (which
	// then only matters for the ellipsis).
	NoWrap bool
	// Leading spaces lines this many times their height (0 or 1: as the
	// fonts say), the extra split above and below each.
	Leading float32
	// minContent breaks at every opportunity but never inside words: the
	// narrowest the text can be without overflowing a word.
	minContent bool
}

// MinContent lays out str as narrow as it goes without breaking words:
// its width is that of the longest word.
func (s *System) MinContent(str string, st Style) *Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shapeWrap(str, st, Wrap{MaxWidth: 0.01, minContent: true})
}

// MinContentRich is MinContent for rich text (ShapeRich).
func (s *System) MinContentRich(str string, runs []Run) *Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shapeRich(str, runs, Wrap{MaxWidth: 0.01, minContent: true})
}

type glyphKey struct {
	face *font.Face
	id   font.GID
	size fixed.Int26_6
	sub  uint8 // horizontal subpixel offset, in quarters
	// stroke is the width its outline is drawn in, in 64ths of a pixel
	// (0: it's filled).
	stroke fixed.Int26_6
	up     bool // it's turned back, for a vertical line
	// squeeze is how wide it is, in 1024ths (0: as it is).
	squeeze uint16
}

type glyphSlot struct {
	x, y, w, h int // in the atlas; w == 0 for blank glyphs
	left, top  int // bitmap offset from the pen position (top is up)
	color      bool
}

const subpixelSteps = 4

// System caches font maps, shaped blocks and rasterized glyphs.
type System struct {
	Atlas render.Atlas

	// mu is held by each of the methods: a web page lays out and draws
	// on its own thread, with the window's text system. The renderer
	// holds it (Lock) while it reads the atlas.
	mu      sync.Mutex
	inks    map[inkKey]inkEdges // glyphs' outlines, flattened (ink.go)
	strokes strokeRasterizer

	maps      map[string]*familyMap // by family list
	shaper    shaping.HarfbuzzShaper
	segmenter shaping.Segmenter
	wrapper   shaping.LineWrapper
	blocks    map[blockKey]*Block
	// blocksOld is the blocks before blocks last filled up: what's used
	// again comes back, the rest goes at the next.
	blocksOld map[blockKey]*Block
	rich      map[string]richBlock // ShapeRich's
	glyphs    map[glyphKey]glyphSlot
	masks     map[maskKey]glyphSlot
	pack      shelfPacker
	full      bool
	mono      map[*font.Font]bool
	locs      map[*font.Font]fontscan.Location
	feats     map[string][]shaping.FontFeature // Features parsed
	varied    map[variedKey]*font.Face         // faces at Variations
	synth     map[synthKey]*font.Face          // faces drawn emboldened or slanted (synth.go)
	synthOf   map[*font.Face]uint8             // and how
	instances map[*font.Font][]font.Variation  // added variable faces' axes
	metrics   map[Style]Metrics
	maths     map[Style]*MathFont       // (math.go)
	tables    map[*font.Font]fontTables // fonttables.go
	said      map[*font.Font]said       // webfont.go
	ems       map[metricKey]float32     // fonts' metrics (webfont.go)
	halts     map[*font.Font]bool       // punct.go
	lang      language.Language

	rasterizer Rasterizer
	outlines   Rasterizer // what draws the glyphs rasterizer can't

	added  map[string][]addedFace // AddFont's, by normalized family
	addedN int
	sysUI  int8 // the system UI font (macOS): 0 not yet loaded, 1 loaded, -1 none

	emojiFM *fontscan.FontMap
	faces   *fontscan.FaceCache // the system faces the font maps have loaded
	noEmoji bool
	fonts   emojiFontmap // reused per paragraph
}

type quietLogger struct{}

func (quietLogger) Printf(string, ...any) {}

// New makes a text system with an atlas of size x size texels, drawing
// glyphs with r (nil for the built-in grayscale rasterizer).
func New(size int, r Rasterizer) *System {
	if r == nil {
		r = &VectorRasterizer{}
	}
	s := &System{
		maps:       map[string]*familyMap{},
		blocks:     map[blockKey]*Block{},
		rich:       map[string]richBlock{},
		glyphs:     map[glyphKey]glyphSlot{},
		masks:      map[maskKey]glyphSlot{},
		mono:       map[*font.Font]bool{},
		locs:       map[*font.Font]fontscan.Location{},
		feats:      map[string][]shaping.FontFeature{},
		varied:     map[variedKey]*font.Face{},
		instances:  map[*font.Font][]font.Variation{},
		metrics:    map[Style]Metrics{},
		lang:       language.DefaultLanguage(),
		rasterizer: r,
		outlines:   fallbackFor(r),
		faces:      fontscan.NewFaceCache(),
	}
	s.Atlas = render.Atlas{W: size, H: size, Pix: make([]byte, size*size*4), Subpixel: r.Subpixel()}
	s.pack = shelfPacker{w: size, h: size}
	return s
}

func (s *System) fontMap(family string, weight font.Weight, italic bool) (*fontscan.FontMap, error) {
	style := font.StyleNormal
	if italic {
		style = font.StyleItalic
	}
	aspect := font.Aspect{Style: style, Weight: weight}
	if m := s.maps[family]; m != nil {
		if m.aspect != aspect { // (its answers for each aspect are cached)
			m.aspect = aspect
			m.fm.SetQuery(fontscan.Query{Families: m.fams, Aspect: aspect})
		}
		return m.fm, nil
	}
	fm := fontscan.NewFontMap(quietLogger{})
	fm.SetRuneCacheSize(16384) // (for each of the aspects it's asked for)
	fm.ShareFaces(s.faces)
	// The first call scans the system's fonts (cached on disk after that).
	if err := fm.UseSystemFonts(""); err != nil {
		return nil, err
	}
	fams := []string{family}
	if strings.Contains(family, ",") {
		fams = strings.Split(family, ",")
	}
	fams = s.systemFamilies(fams)
	s.addFaces(fm, fams)
	m := &familyMap{fm: fm, fams: append(append(fams, fontscan.SansSerif), systemFallbacks...), aspect: aspect}
	fm.SetQuery(fontscan.Query{Families: m.fams, Aspect: aspect})
	s.maps[family] = m
	return fm, nil
}

// monospace reports (and caches) whether a face is fixed-pitch
// (fixedPitch).
func (s *System) monospace(f *font.Face) bool {
	m, ok := s.mono[f.Font]
	if !ok {
		m = fixedPitch(f)
		s.mono[f.Font] = m
	}
	return m
}

// Warm loads the font maps for the given families ahead of first use.
func (s *System) Warm(families ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range families {
		if _, err := s.fontMap(f, font.WeightNormal, false); err != nil {
			return err
		}
	}
	return nil
}

// Shape lays out str with each paragraph on one line (cached until the
// cache fills).
func (s *System) Shape(str string, st Style) *Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shapeWrap(str, st, Wrap{})
}

// ShapeWrap lays out str with line wrapping and truncation.
func (s *System) ShapeWrap(str string, st Style, w Wrap) *Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shapeWrap(str, st, w)
}

func (s *System) shapeWrap(str string, st Style, w Wrap) *Block {
	if st.Weight == 0 {
		st.Weight = font.WeightNormal
	}
	if st.Family == "" {
		st.Family = fontscan.SansSerif
	}
	k := blockKey{str, st, w}
	if b := s.blocks[k]; b != nil {
		return b
	}
	if b := s.blocksOld[k]; b != nil {
		s.blocks[k] = b
		return b
	}
	if len(s.blocks) > 16384 {
		s.blocksOld, s.blocks = s.blocks, map[blockKey]*Block{}
	}
	b := &Block{}
	paras := strings.Split(str, "\n")
	start := 0 // the paragraph's first rune in str
	for i, para := range paras {
		left := 0
		if w.MaxLines > 0 {
			left = w.MaxLines - len(b.Lines)
			if left <= 0 {
				break
			}
		}
		at := start
		for _, l := range s.shapeParagraph(para, st, w, left, i < len(paras)-1) {
			b.Lines, b.Starts = append(b.Lines, l), append(b.Starts, at)
			at += l.Runes
		}
		start += utf8.RuneCountInString(para) + 1
	}
	for _, l := range b.Lines {
		b.Width = max(b.Width, l.Width)
		b.LineHeight = max(b.LineHeight, l.Ascent+l.Descent)
	}
	b.LineHeight = float32(math.Ceil(float64(b.LineHeight)))
	if w.Leading > 1 {
		nat := b.LineHeight
		b.LineHeight = float32(math.Ceil(float64(nat * w.Leading)))
		b.Lead = float32(math.Floor(float64((b.LineHeight - nat) / 2)))
	}
	b.Height = b.LineHeight * float32(len(b.Lines))
	b.Ascent = b.Lines[0].Ascent
	s.blocks[k] = b
	return b
}

func f26(v fixed.Int26_6) float32 { return float32(v) / 64 }

// Run is a run of rich text in one Style: from the previous Run's End (or
// the start) to its own, counted in runes.
type Run struct {
	End   int
	Style Style
}

// ShapeRich shapes str in runs of styles, wrapped as one text (each "\n"
// starts a paragraph). Glyph clusters count runes of str, the newlines
// left out as in ShapeWrap.
func (s *System) ShapeRich(str string, runs []Run, w Wrap) *Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shapeRich(str, runs, w)
}

func (s *System) shapeRich(str string, runs []Run, w Wrap) *Block {
	if len(runs) == 0 {
		return s.shapeWrap(str, Style{}, w)
	}
	var key strings.Builder
	key.WriteString(str)
	for _, r := range runs {
		fmt.Fprintf(&key, "\x00%d %v", r.End, r.Style)
	}
	fmt.Fprintf(&key, "\x00%v", w)
	k := key.String()
	if r := s.rich[k]; r.b != nil {
		return r.b
	}
	if len(s.rich) > 2048 {
		clear(s.rich)
	}
	b := &Block{}
	runes := []rune(str)
	start := 0 // the paragraph's first rune in str
	paras := strings.Split(str, "\n")
	for i, para := range paras {
		n := utf8.RuneCountInString(para)
		var pr []Run // runs within the paragraph, from its start
		for _, r := range runs {
			if r.End > start {
				pr = append(pr, Run{End: min(r.End, start+n) - start, Style: r.Style})
				if r.End >= start+n {
					break
				}
			}
		}
		if len(pr) == 0 {
			pr = []Run{{End: n, Style: runs[len(runs)-1].Style}}
		}
		left := 0
		if w.MaxLines > 0 {
			if left = w.MaxLines - len(b.Lines); left <= 0 {
				break
			}
		}
		at := start
		for _, l := range s.shapeRuns(runes[start:start+n], pr, w, left, i < len(paras)-1) {
			b.Lines, b.Starts = append(b.Lines, l), append(b.Starts, at)
			at += l.Runes
		}
		start += n + 1
	}
	for _, l := range b.Lines {
		b.Width = max(b.Width, l.Width)
		b.LineHeight = max(b.LineHeight, l.Ascent+l.Descent)
	}
	b.LineHeight = float32(math.Ceil(float64(b.LineHeight)))
	if w.Leading > 1 {
		nat := b.LineHeight
		b.LineHeight = float32(math.Ceil(float64(nat * w.Leading)))
		b.Lead = float32(math.Floor(float64((b.LineHeight - nat) / 2)))
	}
	b.Height = b.LineHeight * float32(len(b.Lines))
	b.Ascent = b.Lines[0].Ascent
	r := richBlock{b: b}
	for _, run := range runs {
		if !slices.Contains(r.families, run.Style.Family) {
			r.families = append(r.families, run.Style.Family)
		}
	}
	s.rich[k] = r
	return b
}

// shapeParagraph shapes one paragraph into lines. linesLeft (if not 0)
// is how many lines it may use; more says other paragraphs follow it.
func (s *System) shapeParagraph(str string, st Style, w Wrap, linesLeft int, more bool) []*Line {
	runes := []rune(str)
	return s.shapeRuns(runes, []Run{{End: len(runes), Style: st}}, w, linesLeft, more)
}

// shapeRuns shapes a paragraph whose runes are in runs of styles (ending
// at each Run's End), wrapped as one.
func (s *System) shapeRuns(runes []rune, styles []Run, w Wrap, linesLeft int, more bool) []*Line {
	st := styles[0].Style
	st.Weight = cmp.Or(st.Weight, font.WeightNormal)
	st.Family = cmp.Or(st.Family, fontscan.SansSerif)
	size := fixed.Int26_6(st.Size*64 + 0.5)
	if _, err := s.fontMap(st.Family, st.Weight, st.Italic); err != nil {
		return []*Line{{size: size}}
	}
	fm := &s.fonts
	fm.emoji = s.emojiMap()
	str := string(runes)
	runes = slices.Clone(runes)
	empty := len(runes) == 0
	if empty {
		runes = []rune{' '} // for the metrics
	}
	// Tabs are shaped as spaces (fonts draw a tab as a box, if at all),
	// then widened to their stops as lines are built.
	var tabs []bool
	if strings.ContainsRune(str, '\t') {
		tabs = make([]bool, len(runes))
		for i, r := range runes {
			if r == '\t' {
				runes[i], tabs[i] = ' ', st.Tab > 0
			}
		}
	}
	// Paragraph separators are spaces too: the segmenter gives no runs for
	// what's after one, which the line wrapper can't do without.
	for i, r := range runes {
		switch r {
		case '\n', '\r', 0x1c, 0x1d, 0x1e, 0x85, 0x2029:
			runes[i] = ' '
		}
	}
	var outs []shaping.Output
	fm.prepare(runes)
	var split []shaping.Input
	var turns []uint8   // how each rune stands, in a vertical line
	var above []float32 // and how far its line's centre is above its style's baseline
	from := 0
	for _, r := range styles {
		end := min(r.End, len(runes))
		if end <= from && !empty {
			continue
		}
		rs := r.Style
		rs.Weight = cmp.Or(rs.Weight, font.WeightNormal)
		rs.Family = cmp.Or(rs.Family, fontscan.SansSerif)
		tfm, err := s.fontMap(rs.Family, rs.Weight, rs.Italic)
		if err != nil {
			continue
		}
		fm.text, fm.last = tfm, nil
		fm.letters = func(r rune, f *font.Face) *font.Face { return s.letterFace(rs.Family, r, f) }
		in := shaping.Input{
			Text: runes, RunStart: from, RunEnd: max(end, from), Direction: di.DirectionLTR,
			Size: st.sizeIn(rs.Size), Language: s.lang, FontFeatures: s.features(rs.Features),
		}
		if empty {
			in.RunStart, in.RunEnd = 0, len(runes)
		}
		runs := fm.respace(remark(s.segmenter.Split(in, fm), runes), runes)
		if rs.Vert != VertNone {
			runs = stand(runs, runes, rs.Vert)
		}
		switch rs.Dir {
		case DirLTR:
			for i := range runs {
				if !upright(runs[i]) {
					runs[i].Direction = di.DirectionLTR
				}
			}
		case DirRTL:
			for i := range runs {
				if !upright(runs[i]) {
					runs[i].Direction = di.DirectionRTL
				}
			}
		}
		if rs.Vert != VertNone {
			if turns == nil {
				turns, above = make([]uint8, len(runes)), make([]float32, len(runes))
			}
			var centre float32
			if own := s.primary(rs.Family, tfm); own != nil {
				centre = s.centre(own, rs.Size*s.sizeOf(own, rs.Adjust))
			}
			for _, r := range runs {
				t := turnSide
				if upright(r) {
					t = turnUp
				}
				for i := r.RunStart; i < r.RunEnd; i++ {
					turns[i], above[i] = t, centre
				}
			}
		}
		for i := range runs {
			if f := runs[i].Face; f != nil {
				if k := s.sizeOf(f, rs.Adjust); k != 1 {
					runs[i].Size = st.sizeIn(rs.Size * k)
				}
			}
			runs[i].FontFeatures = cjkFeatures(runs[i].Script, runs[i].FontFeatures)
		}
		if rs.Variations != "" || rs.OpticalSize > 0 {
			for i := range runs {
				runs[i].Face = s.vary(runs[i].Face, rs.Variations, rs.OpticalSize)
			}
		}
		if rs.Weight >= 600 || rs.Italic {
			for i := range runs {
				runs[i].Face = s.synthesized(runs[i].Face, rs)
			}
		}
		split = append(split, runs...)
		from = end
		if empty {
			break
		}
	}
	for _, run := range split {
		if run.Face == nil {
			continue
		}
		if _, ok := s.locs[run.Face.Font]; !ok {
			s.locs[run.Face.Font] = fm.FontLocation(run.Face.Font)
		}
		// go-text shapes at whole pixel sizes (it rounds up): exact text
		// at a fractional size is shaped large and scaled down. (And at
		// any: letters' widths are then known to more than a 64th of a
		// pixel, which in a line of them adds up.)
		want := run.Size
		if st.Exact {
			run.Size = fixed.I(int(run.Face.Upem())) // (so that none's rounded)
		}
		out := s.shapeBeside(run, st.Before, st.After)
		if st.Exact {
			scaleOutput(&out, want)
		}
		if upright(run) {
			s.layDown(&out)
		}
		// Monospaced faces get whole-pixel advances, as in terminals: every
		// glyph then sits at the same subpixel phase, so identical stems
		// render identically and columns stay on a pixel grid.
		if !st.Exact && s.monospace(run.Face) {
			for i, g := range out.Glyphs {
				if g.XAdvance > 0 {
					// Advance too: it's what the line wrapper measures.
					out.Glyphs[i].XAdvance = max(64, (g.XAdvance+32)&^63)
					out.Glyphs[i].Advance = out.Glyphs[i].XAdvance
				}
			}
			out.RecomputeAdvance()
		}
		outs = append(outs, out)
	}
	if empty || len(outs) == 0 {
		l := &Line{size: size}
		for _, o := range outs {
			l.Ascent = max(l.Ascent, f26(o.LineBounds.Ascent))
			l.Descent = max(l.Descent, -f26(o.LineBounds.Descent))
		}
		l.carets = []float32{0}
		return []*Line{l}
	}

	cfg := shaping.WrapConfig{Direction: di.DirectionLTR}
	maxW := fixed.Int26_6(math.MaxInt32 >> 1)
	wraps := w.MaxWidth > 0 && !w.NoWrap
	if wraps {
		maxW = fixed.Int26_6(w.MaxWidth * 64)
	} else {
		// Unwrapped text (inputs, labels) keeps its trailing spaces: a caret
		// after them must move.
		cfg.DisableTrailingWhitespaceTrim = true
	}
	if w.minContent {
		cfg.BreakPolicy = shaping.Never
	}
	if w.Ellipsis {
		switch {
		case w.NoWrap && w.MaxWidth > 0:
			cfg.TruncateAfterLines = 1
			maxW = fixed.Int26_6(w.MaxWidth * 64)
			cfg.BreakPolicy = shaping.Always // cut mid-word, as text-overflow does
		case linesLeft > 0:
			cfg.TruncateAfterLines = linesLeft
		}
		if cfg.TruncateAfterLines > 0 {
			cfg.TextContinues = more
			cfg.Truncator = s.truncator(outs[len(outs)-1].Face, size)
		}
	}
	if !wraps && !w.minContent && cfg.TruncateAfterLines == 0 && oneLine(outs, runes) {
		return []*Line{s.buildLine(outs, runes, 0, len(runes), size, cfg.Truncator, tabs, turns, above, st.Tab, st.Dir, st.Exact)}
	}
	s.wrapper.Prepare(cfg, runes, shaping.NewSliceIterator(outs))
	var lines []*Line
	start := 0
	for linesLeft == 0 || len(lines) < linesLeft {
		wl, done := s.wrapper.WrapNextLineF(maxW)
		if len(wl.Line) == 0 && done {
			break
		}
		// A cut line holds the runes up to where the cut began.
		end := min(wl.NextLine-wl.Truncated, len(runes))
		lines = append(lines, s.buildLine(wl.Line, runes, start, max(end, start), size, cfg.Truncator, tabs, turns, above, st.Tab, st.Dir, st.Exact))
		start = wl.NextLine
		if done || wl.Truncated > 0 {
			break
		}
	}
	if len(lines) == 0 {
		lines = append(lines, &Line{size: size, carets: []float32{0}})
	}
	return lines
}

// oneLine says whether the shaped runs outs are all of runes, in order, with
// nothing in them that ends a line: unwrapped, they're a line as they are.
// (The wrapper looks at each place a line may break, and at all before it
// each time: a long paragraph takes it longer than the shaping.)
func oneLine(outs []shaping.Output, runes []rune) bool {
	at := 0
	for _, o := range outs {
		if o.Runes.Offset != at || o.Runes.Count == 0 {
			return false
		}
		at += o.Runes.Count
	}
	return at == len(runes) && !slices.ContainsFunc(runes, func(r rune) bool { return r == 0x0b || r == 0x0c || r == 0x2028 })
}

// sizeIn is a size in 64ths of a pixel; exact text's is cut down to one, as
// Chrome's is.
func (st *Style) sizeIn(size float32) fixed.Int26_6 {
	if st.Exact {
		return fixed.Int26_6(size*64 + 1e-3)
	}
	return fixed.Int26_6(size*64 + 0.5)
}

// scaleOutput scales a shaped run to another size. Its glyphs' Width, which
// nothing goes by, is then their advance as it is, not in 64ths: a float32's
// bits (exactAdvance).
func scaleOutput(o *shaping.Output, to fixed.Int26_6) {
	from := float64(o.Size)
	k := float64(to) / from
	sc := func(v fixed.Int26_6) fixed.Int26_6 { return fixed.Int26_6(math.Round(float64(v) * k)) }
	for i := range o.Glyphs {
		g := &o.Glyphs[i]
		g.Width, g.Height = fixed.Int26_6(math.Float32bits(float32(float64(g.XAdvance)*k/64))), sc(g.Height)
		g.XBearing, g.YBearing = sc(g.XBearing), sc(g.YBearing)
		g.XAdvance, g.YAdvance, g.Advance = sc(g.XAdvance), sc(g.YAdvance), sc(g.Advance)
		g.XOffset, g.YOffset = sc(g.XOffset), sc(g.YOffset)
	}
	o.Advance = 0 // (shaped large, a long run's may have been too much for it)
	for i := range o.Glyphs {
		o.Advance += o.Glyphs[i].Advance
	}
	o.LineBounds = shaping.Bounds{Ascent: sc(o.LineBounds.Ascent), Descent: sc(o.LineBounds.Descent), Gap: sc(o.LineBounds.Gap)}
	o.GlyphBounds = shaping.Bounds{Ascent: sc(o.GlyphBounds.Ascent), Descent: sc(o.GlyphBounds.Descent), Gap: sc(o.GlyphBounds.Gap)}
	o.Size = to
}

// exactAdvance is the advance of a glyph of a scaled run.
func exactAdvance(g *shaping.Glyph) float32 { return math.Float32frombits(uint32(g.Width)) }

// truncator is the shaped "…" a cut line ends with.
func (s *System) truncator(face *font.Face, size fixed.Int26_6) shaping.Output {
	r := []rune{'…'}
	return s.shaper.Shape(shaping.Input{
		Text: r, RunEnd: 1, Direction: di.DirectionLTR, Face: face, Size: size, Language: s.lang,
	})
}

// buildLine turns a wrapped line (shaped runs over runes start..end of the
// paragraph) into a Line, placing runs in their visual order.
//
// tabs marks the runes that were tabs, to be widened to the next stop of
// tab spaces (the space's advance each).
func (s *System) buildLine(wl shaping.Line, para []rune, start, end int, size fixed.Int26_6, trunc shaping.Output, tabs []bool, turns []uint8, above []float32, tab int, dir Dir, exact bool) *Line {
	l := &Line{size: size, Runes: end - start}
	order := visualOrder(wl, para, trunc, dir)
	var pen float32
	l.rtl = make([]bool, l.Runes)
	for _, i := range order {
		o := wl[i]
		if o.Direction.Progression() == di.TowardTopLeft {
			for r := o.Runes.Offset; r < o.Runes.Offset+o.Runes.Count; r++ {
				if r >= start && r < end {
					l.rtl[r-start] = true
				}
			}
		}
		l.Ascent = max(l.Ascent, f26(o.LineBounds.Ascent))
		l.Descent = max(l.Descent, -f26(o.LineBounds.Descent))
		isTrunc := len(o.Glyphs) > 0 && len(trunc.Glyphs) > 0 && &o.Glyphs[0] == &trunc.Glyphs[0]
		inText := !isTrunc
		if isTrunc {
			l.Truncated = true
		}
		turn, down := turnNone, float32(0)
		if turns != nil && inText && o.Runes.Offset < len(turns) {
			// (fonts fallen back to go by the style's own font's baseline:
			// what's upright in them isn't quite in the middle)
			turn, down = turns[o.Runes.Offset], above[o.Runes.Offset]
			if turn == turnUp {
				down -= s.centre(o.Face, f26(o.Size))
			}
		}
		for _, g := range o.Glyphs {
			cluster := -1
			if inText {
				cluster = g.ClusterIndex - start
			}
			adv := f26(g.XAdvance)
			if exact && !isTrunc && turn != turnUp {
				adv = exactAdvance(&g)
			}
			if ci := g.ClusterIndex; inText && ci < len(tabs) && tabs[ci] && adv > 0 {
				stop := adv * float32(tab) // the space's advance, tab times
				adv = (float32(math.Floor(float64(pen/stop+1e-3)))+1)*stop - pen
			}
			in := float32(0)
			if turn == turnUp {
				in = f26(g.XOffset)
			}
			l.Glyphs = append(l.Glyphs, Glyph{
				Face: o.Face, ID: g.GlyphID,
				X: pen + f26(g.XOffset), Y: down - f26(g.YOffset), turn: turn,
				Cluster: cluster, size: o.Size,
				pen: pen, adv: adv, in: in,
			})
			pen += adv
		}
	}
	l.Width = pen
	l.carets = carets(l)
	return l
}

// visualOrder puts a line's runs (shaped in logical order) in display
// order, by the Unicode bidi algorithm's reordering (rule L2) over run
// levels: 0 for left-to-right text, 1 for right-to-left runs, and 2 for
// numbers that follow right-to-left text (rules W2/W7 and I1: "مرحبا 123"
// shows as "123 مرحبا" in a left-to-right paragraph). go-text resolves
// directions but not the numbers' embedding, so this redoes the levels.
func visualOrder(wl shaping.Line, para []rune, trunc shaping.Output, dir Dir) []int {
	n := len(wl)
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	isTrunc := func(o *shaping.Output) bool {
		return len(o.Glyphs) > 0 && len(trunc.Glyphs) > 0 && &o.Glyphs[0] == &trunc.Glyphs[0]
	}
	// Logical order (the ellipsis last).
	slices.SortStableFunc(idx, func(a, b int) int {
		ta, tb := isTrunc(&wl[a]), isTrunc(&wl[b])
		if ta != tb {
			if ta {
				return 1
			}
			return -1
		}
		return wl[a].Runes.Offset - wl[b].Runes.Offset
	})
	level := make([]int, n)
	afterRTL := false // the last strong run was right to left
	for k, i := range idx {
		o := &wl[i]
		if isTrunc(o) {
			continue
		}
		if o.Direction.Progression() == di.TowardTopLeft {
			level[k], afterRTL = 1, true
			continue
		}
		if afterRTL && dir == DirAuto && numeric(para, o.Runes.Offset, o.Runes.Count) {
			level[k] = 2
			continue
		}
		if strong(para, o.Runes.Offset, o.Runes.Count) {
			afterRTL = false
		}
	}
	// L2: from the highest level down, reverse every run of runs at that
	// level or above.
	top := slices.Max(append(level, 0))
	for lv := top; lv >= 1; lv-- {
		for k := 0; k < n; {
			if level[k] < lv {
				k++
				continue
			}
			j := k
			for j < n && level[j] >= lv {
				j++
			}
			slices.Reverse(idx[k:j])
			slices.Reverse(level[k:j])
			k = j
		}
	}
	return idx
}

// numeric reports whether runes [off, off+n) are a number (digits and
// the separators within numbers, with spaces around).
func numeric(para []rune, off, n int) bool {
	digits := false
	for _, r := range para[max(0, off):min(len(para), off+n)] {
		switch {
		case unicode.IsDigit(r):
			digits = true
		case strings.ContainsRune(" .,:/%+-\u00a0", r):
		default:
			return false
		}
	}
	return digits
}

// strong reports whether runes [off, off+n) hold a letter (a strong
// left-to-right character, in a left-to-right run).
func strong(para []rune, off, n int) bool {
	for _, r := range para[max(0, off):min(len(para), off+n)] {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// carets finds the x position of the caret before each rune (and after
// the last): the leading edge of the rune's cluster, which is its left
// edge in left-to-right text and its right edge in right-to-left text.
// The position after the last rune is that rune's trailing edge. Runes
// inside a multi-rune cluster (a ligature, a combining sequence) share the
// cluster's position.
func carets(l *Line) []float32 {
	n := l.Runes
	c := make([]float32, n+1)
	if n == 0 {
		return c
	}
	type extent struct {
		l, r float32
		ok   bool
	}
	ext := make([]extent, n)
	for _, g := range l.Glyphs {
		if g.Cluster < 0 || g.Cluster >= n {
			continue // the ellipsis
		}
		x0, x1 := g.pen, g.pen+g.adv
		e := &ext[g.Cluster]
		if !e.ok {
			*e = extent{x0, x1, true}
		} else {
			e.l, e.r = min(e.l, x0), max(e.r, x1)
		}
	}
	owner := make([]int, n) // the cluster each rune belongs to
	last := -1
	for i := range n {
		if ext[i].ok {
			last = i
		}
		owner[i] = max(last, 0)
	}
	edge := func(i int, leading bool) float32 {
		e := ext[owner[i]]
		if l.rtl[i] == leading {
			return e.r
		}
		return e.l
	}
	for i := range n {
		c[i] = edge(i, true)
	}
	c[n] = edge(n-1, false)
	return c
}

// RTL reports whether rune i is laid out right to left.
func (l *Line) RTL(i int) bool {
	if len(l.rtl) == 0 {
		return false
	}
	return l.rtl[max(0, min(i, len(l.rtl)-1))]
}

// Spans are the x intervals covering runes a..b (logical order): one in
// single-direction text, several when the range crosses a change of
// direction. Sorted left to right.
func (l *Line) Spans(a, b int) [][2]float32 {
	var out [][2]float32
	if b <= a {
		return nil
	}
	// Each rune's cluster extent: between its caret and the next caret
	// position along its direction.
	for i := max(0, a); i < min(b, l.Runes); i++ {
		x0, x1 := l.carets[i], l.carets[i+1]
		if l.trail != nil || i+1 < l.Runes && l.RTL(i) != l.RTL(i+1) {
			// The next caret is in another run: use this rune's trailing
			// edge instead.
			x1 = l.trailing(i)
		}
		if x1 < x0 {
			x0, x1 = x1, x0
		}
		if x1 > x0 {
			out = append(out, [2]float32{x0, x1})
		}
	}
	slices.SortFunc(out, func(p, q [2]float32) int {
		switch {
		case p[0] < q[0]:
			return -1
		case p[0] > q[0]:
			return 1
		}
		return 0
	})
	merged := out[:0]
	for _, s := range out {
		if k := len(merged); k > 0 && s[0] <= merged[k-1][1]+0.01 {
			merged[k-1][1] = max(merged[k-1][1], s[1])
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

// trailing is the x of rune i's trailing edge: where its cluster ends in
// its direction.
func (l *Line) trailing(i int) float32 {
	if l.trail != nil {
		return l.trail[i]
	}
	owner := i
	for owner > 0 && !l.hasGlyph(owner) {
		owner-- // inside a ligature: the cluster starts earlier
	}
	lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, g := range l.Glyphs {
		if g.Cluster == owner {
			lo, hi = min(lo, g.pen), max(hi, g.pen+g.adv)
		}
	}
	if lo > hi {
		return l.carets[i]
	}
	if l.RTL(i) {
		return lo
	}
	return hi
}

func (l *Line) hasGlyph(i int) bool {
	for _, g := range l.Glyphs {
		if g.Cluster == i {
			return true
		}
	}
	return false
}

// CaretX is the x offset of the caret before rune i.
func (l *Line) CaretX(i int) float32 {
	return l.carets[max(0, min(i, len(l.carets)-1))]
}

// RuneAt is the caret position (0..Runes) nearest to x.
func (l *Line) RuneAt(x float32) int {
	best, bestD := 0, float32(math.Inf(1))
	for i, cx := range l.carets {
		if d := float32(math.Abs(float64(cx - x))); d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

// BeginFrame must be called before a frame's Draw calls: if the atlas
// filled up during the last frame, it is cleared here and repacked as
// glyphs are drawn.
func (s *System) BeginFrame() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.full {
		return
	}
	s.full = false
	clear(s.Atlas.Pix)
	clear(s.glyphs)
	clear(s.masks)
	s.pack = shelfPacker{w: s.Atlas.W, h: s.Atlas.H}
	s.Atlas.Generation++
	s.Atlas.MarkAll()
}

// Overflowed reports whether glyphs were dropped this frame because the
// atlas filled; the caller should draw another frame (after BeginFrame
// repacks the atlas).
func (s *System) Overflowed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.full
}

// Draw adds b's glyphs to l with the top left of the block at (x, y).
func (s *System) Draw(l *render.List, b *Block, x, y float32, c render.Color, opacity float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, line := range b.Lines {
		s.drawLine(l, line, x, y+b.Lead+float32(i)*b.LineHeight, nil, c, opacity)
	}
}

// DrawLine adds a line's glyphs to l with its top left at (x, y), each in
// color(its cluster: the rune it starts at) if color isn't nil, else in c.
// An ellipsis (cluster -1) is in c.
func (s *System) DrawLine(l *render.List, line *Line, x, y float32, color func(cluster int) render.Color, c render.Color, opacity float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drawLine(l, line, x, y, color, c, opacity)
}

func (s *System) drawLine(l *render.List, line *Line, x, y float32, color func(cluster int) render.Color, c render.Color, opacity float32) {
	baseline := float32(math.Round(float64(y + line.Ascent)))
	row := render.Rect{X: x, Y: baseline - line.Ascent, W: line.Width, H: line.Ascent + line.Descent}
	if l.Clipped(row) {
		return
	}
	if l.Vector {
		for i, g := range line.Glyphs {
			if g.size == 0 {
				g.size = line.size
			}
			gc := c
			if color != nil && g.Cluster >= 0 {
				gc = color(g.Cluster)
			}
			s.addVec(l, line.Glyphs, i, g, x+g.X, y+line.Ascent+g.Y, f26(g.size), 0, gc, opacity)
		}
		return
	}
	for _, g := range line.Glyphs {
		ix, gy, sub := spot(g.turn, x+g.X, baseline, g.Y)
		gs := line.size
		if g.size != 0 {
			gs = g.size
		}
		slot, ok := s.glyph(glyphKey{face: g.Face, id: g.ID, size: gs, sub: sub, up: g.turn == turnUp, squeeze: g.squeeze})
		if !ok || slot.w == 0 {
			continue
		}
		gc := c
		if color != nil && g.Cluster >= 0 {
			gc = color(g.Cluster)
		}
		if slot.color {
			gc = render.Color{R: 1, G: 1, B: 1, A: 1} // its own colours
		}
		l.AddGlyph(render.Glyph{
			Rect:    render.Rect{X: float32(ix + slot.left), Y: gy - float32(slot.top), W: float32(slot.w), H: float32(slot.h)},
			UV:      [4]float32{float32(slot.x), float32(slot.y), float32(slot.w), float32(slot.h)},
			Color:   gc,
			Opacity: opacity,
			Colored: slot.color,
		})
	}
}

// DrawGlyphs adds glyphs (from Lines shaped at 1/scale of the size they're
// drawn at, with X moved as the caller likes) to l, each at x+X*scale on
// the baseline y, in c.
func (s *System) DrawGlyphs(l *render.List, gs []Glyph, x, y, scale float32, c render.Color, opacity float32) {
	s.drawGlyphs(l, gs, x, y, scale, 0, c, opacity)
}

// StrokeGlyphs is DrawGlyphs for the glyphs' outlines, drawn as lines
// width wide (before scale).
func (s *System) StrokeGlyphs(l *render.List, gs []Glyph, x, y, scale, width float32, c render.Color, opacity float32) {
	if w := fixed.Int26_6(width*scale*64 + 0.5); w > 0 {
		s.drawGlyphs(l, gs, x, y, scale, w, c, opacity)
	}
}

func (s *System) drawGlyphs(l *render.List, gs []Glyph, x, y, scale float32, stroke fixed.Int26_6, c render.Color, opacity float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.Vector {
		for i, g := range gs {
			s.addVec(l, gs, i, g, x+g.X*scale, y+g.Y*scale, f26(g.size)*scale, f26(stroke), c, opacity)
		}
		return
	}
	for _, g := range gs {
		ix, gy, sub := spot(g.turn, x+g.X*scale, y, g.Y*scale)
		size := fixed.Int26_6(float32(g.size)*scale + 0.5)
		slot, ok := s.glyph(glyphKey{face: g.Face, id: g.ID, size: size, sub: sub, stroke: stroke, up: g.turn == turnUp, squeeze: g.squeeze})
		if !ok || slot.w == 0 {
			continue
		}
		gc := c
		if slot.color {
			gc = render.Color{R: 1, G: 1, B: 1, A: 1}
		}
		r := render.Rect{X: float32(ix + slot.left), Y: gy - float32(slot.top), W: float32(slot.w), H: float32(slot.h)}
		if l.Clipped(r) {
			continue
		}
		l.AddGlyph(render.Glyph{
			Rect:    r,
			UV:      [4]float32{float32(slot.x), float32(slot.y), float32(slot.w), float32(slot.h)},
			Color:   gc,
			Opacity: opacity,
			Colored: slot.color,
		})
	}
}

// Metrics are a style's first available face's measurements, in pixels:
// what CSS lays lines out with.
type Metrics struct {
	Ascent, Descent, Gap float32 // Descent positive
	XHeight, CapHeight   float32
	Zero                 float32 // the advance of "0"
	Space                float32 // the advance of " "
	Avg, Max             float32 // the average character's width, and the widest's (0: not known)
	UnderlinePos         float32 // below the baseline: positive
	UnderlineThickness   float32
	StrikePos            float32 // above the baseline: positive
	StrikeThickness      float32
	// EmAscent and EmDescent are the em box's: what the font's design has
	// above and below the baseline, scaled to the size between them.
	EmAscent, EmDescent float32
}

// Metrics measures st's primary face: the first of its families that has
// a Latin "x" (or what sans-serif gives).
func (s *System) Metrics(st Style) Metrics {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Weight = cmp.Or(st.Weight, font.WeightNormal)
	st.Family = cmp.Or(st.Family, fontscan.SansSerif)
	st.Tab, st.Vert = 0, VertNone
	if m, ok := s.metrics[st]; ok {
		return m
	}
	var m Metrics
	own := false
	fm, err := s.fontMap(st.Family, st.Weight, st.Italic)
	if err == nil {
		if face := s.primary(st.Family, fm); face != nil {
			size := st.Size * s.sizeOf(face, st.Adjust)
			scale := size / float32(face.Upem())
			if a, d, g, ok := s.extents(face, size); ok {
				m.Ascent, m.Descent, m.Gap = a, d, g
				own = true
			}
			m.XHeight = face.LineMetric(font.XHeight) * scale
			m.CapHeight = face.LineMetric(font.CapHeight) * scale
			tall := func(r rune) float32 { // (what a font that doesn't say is gone by)
				if g, ok := face.NominalGlyph(r); ok {
					if ext, ok := face.GlyphExtents(g); ok {
						return ext.YBearing * scale
					}
				}
				return 0
			}
			if m.XHeight <= 0 {
				m.XHeight = tall('x')
			}
			if m.CapHeight <= 0 {
				m.CapHeight = tall('H')
			}
			// (0 may be in another face: one with only some characters)
			if zero := cmp.Or(fm.ResolveFace('0'), face); zero != nil {
				if g, ok := zero.NominalGlyph('0'); ok {
					m.Zero = zero.HorizontalAdvance(g) * st.Size * s.sizeOf(zero, st.Adjust) / float32(zero.Upem())
				}
			}
			if g, ok := face.NominalGlyph(' '); ok {
				m.Space = face.HorizontalAdvance(g) * scale
			}
			if t, ok := s.fontTables(face.Font, fm.FontLocation(face.Font)); ok {
				m.Avg, m.Max = t.avg*scale, t.width*scale
				if h := t.ascent + t.descent; t.ascent > 0 && t.descent >= 0 {
					m.EmAscent, m.EmDescent = t.ascent*size/h, t.descent*size/h
				}
			}
			m.UnderlinePos = -face.LineMetric(font.UnderlinePosition) * scale
			m.UnderlineThickness = face.LineMetric(font.UnderlineThickness) * scale
			m.StrikePos = face.LineMetric(font.StrikethroughPosition) * scale
			m.StrikeThickness = face.LineMetric(font.StrikethroughThickness) * scale
		}
	}
	if !own && m.Ascent == 0 && m.Descent == 0 {
		m.Ascent, m.Descent = st.Size*0.9, st.Size*0.25
	}
	if h := m.Ascent + m.Descent; m.EmAscent == 0 && h > 0 {
		m.EmAscent, m.EmDescent = m.Ascent*st.Size/h, m.Descent*st.Size/h
	}
	if m.XHeight <= 0 {
		m.XHeight = st.Size / 2
	}
	if m.Zero <= 0 {
		m.Zero = st.Size / 2
	}
	if m.UnderlineThickness <= 0 {
		m.UnderlineThickness = max(1, st.Size/14)
	}
	if m.StrikeThickness <= 0 {
		m.StrikeThickness = m.UnderlineThickness
	}
	if m.StrikePos <= 0 {
		m.StrikePos = m.XHeight / 2
	}
	if m.UnderlinePos <= 0 {
		m.UnderlinePos = m.Descent / 2
	}
	s.metrics[st] = m
	return m
}

// FaceBox is what a face has above and below the baseline at size pixels
// to the em, and between lines, as Metrics has them of a style's first.
func (s *System) FaceBox(f *font.Face, size float32) (ascent, descent, gap float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.faceBox(f, size)
}

func (s *System) faceBox(f *font.Face, size float32) (ascent, descent, gap float32) {
	if a, d, g, ok := s.extents(f, size); ok {
		return a, d, g
	}
	return size * 0.9, size * 0.25, 0
}

// FaceEm is how much of f's em box is above the baseline and below it, at
// size pixels, as Metrics has it of a style's first.
func (s *System) FaceEm(f *font.Face, size float32) (up, down float32) {
	s.mu.Lock()
	t, ok := s.fontTables(f.Font, s.locs[f.Font])
	s.mu.Unlock()
	if h := t.ascent + t.descent; ok && t.ascent > 0 && t.descent >= 0 {
		return t.ascent * size / h, t.descent * size / h
	}
	a, d, _ := s.FaceBox(f, size)
	if a+d <= 0 {
		return size, 0
	}
	return a * size / (a + d), d * size / (a + d)
}

// maskKey identifies a coverage mask (an icon at a pixel size).
type maskKey struct {
	id   any
	w, h int
}

// DrawMask adds a w×h coverage mask at (x, y), tinted c. The mask is
// cached in the atlas under (id, w, h); draw makes it (one byte per pixel)
// the first time.
func (s *System) DrawMask(l *render.List, id any, x, y float32, w, h int, draw func() []byte, c render.Color, opacity float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w <= 0 || h <= 0 || l.Clipped(render.Rect{X: x, Y: y, W: float32(w), H: float32(h)}) {
		return
	}
	k := maskKey{id, w, h}
	slot, ok := s.masks[k]
	if !ok {
		if s.full {
			return
		}
		ax, ay, fits := s.place(w+1, h+1)
		if !fits {
			return
		}
		a := &s.Atlas
		rgba := GrayToRGBA(draw(), nil)
		for yy := range h {
			copy(a.Pix[((ay+yy)*a.W+ax)*4:], rgba[yy*w*4:(yy+1)*w*4])
		}
		a.MarkDirty(render.Rect{X: float32(ax), Y: float32(ay), W: float32(w), H: float32(h)})
		slot = glyphSlot{x: ax, y: ay, w: w, h: h}
		s.masks[k] = slot
	}
	l.AddGlyph(render.Glyph{
		Rect:    render.Rect{X: x, Y: y, W: float32(w), H: float32(h)},
		UV:      [4]float32{float32(slot.x), float32(slot.y), float32(w), float32(h)},
		Color:   c,
		Opacity: opacity,
	})
}

func (s *System) glyph(k glyphKey) (glyphSlot, bool) {
	if slot, ok := s.glyphs[k]; ok {
		return slot, true
	}
	if s.full {
		return glyphSlot{}, false
	}
	slot, ok := s.rasterize(k)
	if !ok {
		return glyphSlot{}, false
	}
	s.glyphs[k] = slot
	return slot, true
}

// rasterize renders a glyph and packs it into the atlas.
func (s *System) rasterize(k glyphKey) (glyphSlot, bool) {
	bm, ok := s.bitmap(k)
	if !ok {
		return glyphSlot{}, true // blank, or a kind of glyph we can't draw yet
	}
	if k.squeeze > 0 {
		bm = squeezed(bm, k.squeeze)
	}
	if k.up {
		bm = turned(bm)
	}
	return s.pack1(bm)
}

// bitmap is glyph k's (false: it has none), as it stands.
func (s *System) bitmap(k glyphKey) (Bitmap, bool) {
	if k.stroke > 0 {
		if _, ok := colorGlyph(k.face, k.id, f26(k.size)); ok {
			return Bitmap{}, false
		}
		return s.strokes.rasterize(k.face, k.id, f26(k.size), float32(k.sub)/subpixelSteps, f26(k.stroke), s.synthOf[k.face])
	}
	if bm, ok := colorGlyph(k.face, k.id, f26(k.size)); ok {
		return bm, true
	}
	bm, ok := s.rasterizer.Rasterize(GlyphRequest{
		Face: k.face, Location: s.locs[k.face.Font], ID: k.id,
		Size: f26(k.size), SubX: float32(k.sub) / subpixelSteps,
	})
	if !ok && s.rasterizer != s.outlines {
		bm, ok = s.outlines.Rasterize(GlyphRequest{Face: k.face, ID: k.id, Size: f26(k.size), SubX: float32(k.sub) / subpixelSteps})
	}
	if !ok || bm.W <= 0 || bm.H <= 0 {
		return Bitmap{}, false
	}
	if kind := s.synthOf[k.face]; kind != 0 && !bm.Color {
		bm = synthesize(bm, kind, f26(k.size))
	}
	return bm, true
}

// atlasGrows is how many times as high as it was made the atlas may
// become before it's cleared.
const atlasGrows = 4

// place finds room for w x h in the atlas, making it higher if there's
// none: what's in it stays where it is, so what's been drawn is still
// right. If it's as high as it may be, it's full (BeginFrame clears it),
// unless nothing so big would ever fit.
func (s *System) place(w, h int) (x, y int, ok bool) {
	a := &s.Atlas
	for {
		if x, y, ok = s.pack.alloc(w, h); ok {
			return x, y, true
		}
		if w > a.W || h > a.W*atlasGrows {
			return 0, 0, false
		}
		if a.H >= a.W*atlasGrows {
			s.full = true
			return 0, 0, false
		}
		a.H *= 2
		s.pack.h = a.H
		pix := make([]byte, a.W*a.H*4)
		copy(pix, a.Pix)
		a.Pix = pix // (the renderer uploads all of it: its size changed)
	}
}

// pack1 copies a bitmap into the atlas.
func (s *System) pack1(bm Bitmap) (glyphSlot, bool) {
	ax, ay, fits := s.place(bm.W+1, bm.H+1) // 1px gutter
	if !fits {
		return glyphSlot{}, !s.full // (too big for any atlas: not drawn)
	}
	a := &s.Atlas
	row := bm.W * 4
	for y := range bm.H {
		copy(a.Pix[((ay+y)*a.W+ax)*4:], bm.Pix[y*row:(y+1)*row])
	}
	a.MarkDirty(render.Rect{X: float32(ax), Y: float32(ay), W: float32(bm.W), H: float32(bm.H)})
	return glyphSlot{x: ax, y: ay, w: bm.W, h: bm.H, left: bm.Left, top: bm.Top, color: bm.Color}, true
}

// shelfPacker packs rectangles in rows ("shelves") of similar height.
type shelfPacker struct {
	w, h    int
	shelves []shelf
	nextY   int
}

type shelf struct{ y, h, x int }

func (p *shelfPacker) alloc(w, h int) (int, int, bool) {
	if w > p.w {
		return 0, 0, false
	}
	for i := range p.shelves {
		s := &p.shelves[i]
		if h <= s.h && h*4 >= s.h*3 && s.x+w <= p.w {
			x := s.x
			s.x += w
			return x, s.y, true
		}
	}
	if p.nextY+h > p.h {
		return 0, 0, false
	}
	p.shelves = append(p.shelves, shelf{y: p.nextY, h: h, x: w})
	p.nextY += h
	return 0, p.nextY - h, true
}

// Lock holds off the other goroutines using s (a web page's, laying out
// on its own thread) while the atlas is read: a renderer uploading it.
func (s *System) Lock() { s.mu.Lock() }

// Unlock lets them go on.
func (s *System) Unlock() { s.mu.Unlock() }

// TryLock locks it if no one has it.
func (s *System) TryLock() bool { return s.mu.TryLock() }

// AtlasGeneration is the atlas's Generation, read safely from any
// goroutine: when it changes, glyphs placed before are gone.
func (s *System) AtlasGeneration() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Atlas.Generation
}
