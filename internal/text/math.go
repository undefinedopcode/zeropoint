package text

import (
	"cmp"
	"encoding/binary"
	"math"
	"strings"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/harfbuzz"
	"github.com/go-text/typesetting/language"
	"golang.org/x/image/math/fixed"
)

// MathConst is one of the measures formulas are laid out with: an entry of
// a MATH table's MathConstants, in its order.
type MathConst int

const (
	MathLeading MathConst = iota
	AxisHeight
	AccentBaseHeight
	FlattenedAccentBaseHeight
	SubscriptShiftDown
	SubscriptTopMax
	SubscriptBaselineDropMin
	SuperscriptShiftUp
	SuperscriptShiftUpCramped
	SuperscriptBottomMin
	SuperscriptBaselineDropMax
	SubSuperscriptGapMin
	SuperscriptBottomMaxWithSubscript
	SpaceAfterScript
	UpperLimitGapMin
	UpperLimitBaselineRiseMin
	LowerLimitGapMin
	LowerLimitBaselineDropMin
	StackTopShiftUp
	StackTopDisplayStyleShiftUp
	StackBottomShiftDown
	StackBottomDisplayStyleShiftDown
	StackGapMin
	StackDisplayStyleGapMin
	StretchStackTopShiftUp
	StretchStackBottomShiftDown
	StretchStackGapAboveMin
	StretchStackGapBelowMin
	FractionNumeratorShiftUp
	FractionNumeratorDisplayStyleShiftUp
	FractionDenominatorShiftDown
	FractionDenominatorDisplayStyleShiftDown
	FractionNumeratorGapMin
	FractionNumDisplayStyleGapMin
	FractionRuleThickness
	FractionDenominatorGapMin
	FractionDenomDisplayStyleGapMin
	SkewedFractionHorizontalGap
	SkewedFractionVerticalGap
	OverbarVerticalGap
	OverbarRuleThickness
	OverbarExtraAscender
	UnderbarVerticalGap
	UnderbarRuleThickness
	UnderbarExtraDescender
	RadicalVerticalGap
	RadicalDisplayStyleVerticalGap
	RadicalRuleThickness
	RadicalExtraAscender
	RadicalKernBeforeDegree
	RadicalKernAfterDegree
	mathConsts
)

// MathFont is a style's primary face as formulas use it, at its size.
type MathFont struct {
	// Has says whether the font has a MATH table.
	Has bool
	// Consts are its constants, in pixels (MathML Core's fallbacks, if it
	// has no table).
	Consts [mathConsts]float32
	// ScriptScale and ScriptScriptScale are how much smaller scripts are,
	// and scripts' scripts.
	ScriptScale, ScriptScriptScale float32
	// DisplayMin is how tall large operators are, at least, in display
	// style.
	DisplayMin float32
	// DegreeRaise is how far up a radical its index's bottom is, of its
	// height.
	DegreeRaise float32

	face  *font.Face
	size  float32
	scale float32
	t     mathTable
}

// mathTable is a MATH table's bytes; its readers give nothing for what
// isn't there.
type mathTable []byte

func (t mathTable) u16(at int) int {
	if at < 0 || at+2 > len(t) {
		return 0
	}
	return int(binary.BigEndian.Uint16(t[at:]))
}

func (t mathTable) i16(at int) float32 { return float32(int16(t.u16(at))) }

// under is where the table whose offset (from from) is at at starts, or 0.
func (t mathTable) under(from, at int) int {
	if o := t.u16(at); o > 0 && from+o < len(t) {
		return from + o
	}
	return 0
}

// covered is where glyph g comes in the coverage table at at, or -1.
func (t mathTable) covered(at int, g font.GID) int {
	if at == 0 {
		return -1
	}
	id, n := int(g), t.u16(at+2)
	switch t.u16(at) {
	case 1:
		lo, hi := 0, n
		for lo < hi {
			mid := (lo + hi) / 2
			switch v := t.u16(at + 4 + 2*mid); {
			case v == id:
				return mid
			case v < id:
				lo = mid + 1
			default:
				hi = mid
			}
		}
	case 2:
		for i := range n {
			r := at + 4 + 6*i
			if a, b := t.u16(r), t.u16(r+2); id >= a && id <= b {
				return t.u16(r+4) + id - a
			}
		}
	}
	return -1
}

// Math is st's primary face (the one Metrics measures) for formulas.
func (s *System) Math(st Style) *MathFont {
	base := s.Metrics(st)
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Weight = cmp.Or(st.Weight, font.WeightNormal)
	st.Family = cmp.Or(st.Family, fontscan.SansSerif)
	st.Tab, st.Vert = 0, VertNone
	if m, ok := s.maths[st]; ok {
		return m
	}
	m := &MathFont{size: st.Size, ScriptScale: 0.71, ScriptScriptScale: 0.5041, DegreeRaise: 38. / 64}
	var ft fontTables
	if fm, err := s.fontMap(st.Family, st.Weight, st.Italic); err == nil {
		if m.face = s.primary(st.Family, fm); m.face != nil {
			m.size = st.Size * s.sizeOf(m.face, st.Adjust)
			m.scale = m.size / float32(m.face.Upem())
			ft, _ = s.fontTables(m.face.Font, fm.FontLocation(m.face.Font))
		}
	}
	m.defaults(base, ft)
	m.t = ft.math
	if c := m.t.under(0, 4); len(m.t) > 10 && c > 0 {
		m.Has = true
		if v := m.t.i16(c); v > 0 {
			m.ScriptScale = v / 100
		}
		if v := m.t.i16(c + 2); v > 0 {
			m.ScriptScriptScale = v / 100
		}
		m.DisplayMin = float32(m.t.u16(c+6)) * m.scale
		for i := range m.Consts {
			m.Consts[i] = m.t.i16(c+8+4*i) * m.scale
		}
		// (in 64ths, as Chrome has it)
		m.DegreeRaise = float32(math.Floor(float64(m.t.i16(c+8+4*int(mathConsts)))*64/100)) / 64
	}
	if s.maths == nil {
		s.maths = map[Style]*MathFont{}
	}
	s.maths[st] = m
	return m
}

// defaults gives m MathML Core's constants for a font that has none (5.1).
func (m *MathFont) defaults(base Metrics, ft fontTables) {
	rule, ex := base.UnderlineThickness, base.XHeight
	c := &m.Consts
	c[AxisHeight], c[AccentBaseHeight], c[SubscriptBaselineDropMin] = ex/2, ex/2, ex/2
	// (Chrome's shifts are by the height of x, not OS/2's offsets)
	c[SubscriptShiftDown], c[SuperscriptShiftUp] = ex/2, ex
	c[SuperscriptShiftUpCramped], c[SuperscriptBaselineDropMax] = ex, ex/2
	c[SubscriptTopMax], c[SuperscriptBottomMaxWithSubscript] = ex*4/5, ex*4/5
	c[SuperscriptBottomMin] = ex / 4
	c[SubSuperscriptGapMin] = 4 * rule
	c[SpaceAfterScript] = m.size / 5 // (Chrome's: the spec has a 24th)
	c[StackGapMin], c[StackDisplayStyleGapMin] = 3*rule, 7*rule
	for _, i := range []MathConst{FractionNumeratorGapMin, FractionDenominatorGapMin, FractionRuleThickness,
		OverbarExtraAscender, UnderbarExtraDescender, RadicalRuleThickness, RadicalExtraAscender} {
		c[i] = rule
	}
	for _, i := range []MathConst{FractionNumDisplayStyleGapMin, FractionDenomDisplayStyleGapMin, OverbarVerticalGap, UnderbarVerticalGap} {
		c[i] = 3 * rule
	}
	c[RadicalVerticalGap] = rule * 5 / 4
	c[RadicalDisplayStyleVerticalGap] = rule + ex/4
	c[RadicalKernBeforeDegree], c[RadicalKernAfterDegree] = m.size*5/18, -m.size*10/18
}

// Stretched is a character drawn stretched: its glyphs, from its left on
// its baseline, and their box.
type Stretched struct {
	Glyphs      []Glyph
	W, Up, Down float32
	Italic      float32 // its italic correction
}

// glyphOf is the glyph for r, as it is in text going right to left if rtl.
func (m *MathFont) glyphOf(r rune, rtl bool) (font.GID, bool) {
	if m.face == nil {
		return 0, false
	}
	if rtl {
		b := harfbuzz.NewBuffer()
		b.Props.Direction, b.Props.Script = harfbuzz.RightToLeft, language.Common
		b.AddRunes([]rune{r}, 0, 1)
		b.Shape(harfbuzz.NewFont(m.face), nil)
		if len(b.Info) == 1 && b.Info[0].Glyph != 0 {
			return b.Info[0].Glyph, true
		}
		return 0, false
	}
	return m.face.NominalGlyph(r)
}

func (m *MathFont) advance(g font.GID) float32 { return m.face.HorizontalAdvance(g) * m.scale }

// box is how far glyph g's ink goes up and down, in whole pixels.
func (m *MathFont) box(g font.GID) (up, down float32) {
	_, y0, _, y1, _ := inkBox(m.face, g, m.size)
	return -y0, y1
}

// construction is where the ways to stretch g are, or 0.
func (m *MathFont) construction(g font.GID, down bool) int {
	v := m.t.under(0, 8)
	if v == 0 {
		return 0
	}
	cov, first := v+2, v+10
	if !down {
		cov, first = v+4, v+10+2*m.t.u16(v+6)
	}
	i := m.t.covered(m.t.under(v, cov), g)
	if n := m.t.u16(v + 6 + map[bool]int{true: 0, false: 2}[down]); i < 0 || i >= n {
		return 0
	}
	return m.t.under(v, first+2*i)
}

// part is a piece of a glyph assembly.
type part struct {
	g                font.GID
	start, end, full float32
	extends          bool
}

// assembly is what the assembly of construction c is put together from
// (nil: nothing that can grow).
func (m *MathFont) assembly(c int) (ps []part, overlap, italic float32) {
	a := m.t.under(c, c)
	if c == 0 || a == 0 {
		return nil, 0, 0
	}
	overlap = float32(m.t.u16(m.t.under(0, 8))) * m.scale
	italic = m.t.i16(a) * m.scale
	var grows float32
	for i := range m.t.u16(a + 4) {
		p := a + 6 + 10*i
		q := part{font.GID(m.t.u16(p)), float32(m.t.u16(p+2)) * m.scale, float32(m.t.u16(p+4)) * m.scale, float32(m.t.u16(p+6)) * m.scale, m.t.u16(p+8)&1 != 0}
		if q.extends {
			grows += q.full - overlap
		}
		ps = append(ps, q)
	}
	if grows <= 0 {
		return nil, 0, 0
	}
	return ps, overlap, italic
}

// Italic is glyph g's italic correction.
func (m *MathFont) Italic(g font.GID) float32 {
	info := m.t.under(0, 6)
	if info == 0 {
		return 0
	}
	t := m.t.under(info, info)
	if t == 0 {
		return 0
	}
	if i := m.t.covered(m.t.under(t, t), g); i >= 0 && i < m.t.u16(t+2) {
		return m.t.i16(t+4+4*i) * m.scale
	}
	return 0
}

// one is glyph g by itself.
func (m *MathFont) one(g font.GID) Stretched {
	up, down := m.box(g)
	return Stretched{Glyphs: []Glyph{m.put(g, 0, 0)}, W: m.advance(g), Up: up, Down: down, Italic: m.Italic(g)}
}

func (m *MathFont) put(g font.GID, x, y float32) Glyph {
	return Glyph{Face: m.face, ID: g, X: x, Y: y, size: fixed.Int26_6(m.size*64 + 0.5), pen: x, adv: m.advance(g)}
}

// CanStretch says whether the font has ways to stretch r, down or across.
func (m *MathFont) CanStretch(r rune, rtl, down bool) bool {
	g, ok := m.glyphOf(r, rtl)
	return ok && m.construction(g, down) != 0
}

// Base is r by itself.
func (m *MathFont) Base(r rune, rtl bool) (Stretched, bool) {
	g, ok := m.glyphOf(r, rtl)
	if !ok {
		return Stretched{}, false
	}
	return m.one(g), true
}

// Stretch is r stretched, down or across, to be at least size (or as
// large as the font has it); false if the font can't.
func (m *MathFont) Stretch(r rune, rtl, down bool, size float32) (Stretched, bool) {
	g, ok := m.glyphOf(r, rtl)
	if !ok {
		return Stretched{}, false
	}
	c := m.construction(g, down)
	if c == 0 {
		return Stretched{}, false
	}
	size -= 1. / 64
	length := func(v Stretched) float32 {
		if down {
			return v.Up + v.Down
		}
		return v.W
	}
	last := m.one(g)
	if length(last) >= size {
		return last, true
	}
	for i := range min(m.t.u16(c+2), maxVariants) {
		at := c + 4 + 4*i
		last = m.one(font.GID(m.t.u16(at)))
		// (by its ink in whole pixels, as Chrome has it)
		if length(last) >= size {
			return last, true
		}
	}
	size += 1. / 64
	ps, overlap, italic := m.assembly(c)
	if ps == nil {
		return last, true
	}
	return m.assemble(ps, overlap, italic, size, down), true
}

// maxVariants is how many sizes of a character are looked at, as Chrome does.
const maxVariants = 20

// assemble puts parts together to be at least size long (MathML Core 5.3.1).
func (m *MathFont) assemble(ps []part, overlap, italic, size float32, down bool) Stretched {
	var ext, non float32
	var nExt, nNon int
	for _, p := range ps {
		if p.extends {
			ext += p.full
			nExt++
		} else {
			non += p.full
			nNon++
		}
	}
	times := 0
	if need := size - non + overlap*float32(nNon-1); need > 0 {
		grow := ext - overlap*float32(nExt)
		for times = int(need / grow); float32(times)*grow < need; {
			times++
		}
	}
	times = min(times, 1024)
	count := nNon + times*nExt
	length := func(o float32) float32 { return non + float32(times)*ext - o*float32(count-1) }
	o := float32(0)
	if count > 1 {
		// (Chrome's may overlap more than their connectors have room for,
		// to be as long as asked)
		o = max(overlap, (length(0)-size)/float32(count-1))
	}
	out := Stretched{Italic: italic}
	var at, left, right, over float32
	for i, p := range ps {
		n := 1
		if p.extends {
			n = times
		}
		up, dn := m.box(p.g)
		if down {
			// (as wide as their ink)
			x0, y0, x1, y1, _ := inkBox(m.face, p.g, m.size)
			if i == 0 {
				left, right, over = x0, x1, y1-y0-p.full
			}
			left, right = min(left, x0), max(right, x1)
		} else {
			if i == 0 {
				out.Up, out.Down = up, dn
			}
			out.Up, out.Down = max(out.Up, up), max(out.Down, dn)
		}
		for range n {
			if down {
				// (its ink's bottom at at)
				var y1 float32
				if e, ok := m.face.GlyphExtents(p.g); ok {
					y1 = -(e.YBearing + e.Height) * m.scale
				}
				out.Glyphs = append(out.Glyphs, m.put(p.g, 0, -at-y1))
			} else {
				out.Glyphs = append(out.Glyphs, m.put(p.g, at, 0))
			}
			at += p.full - o
		}
	}
	if down {
		out.Up, out.W = length(o)+max(0, over), right-left
	} else {
		out.W = length(o)
	}
	return out
}

// MaxWidth is the width r takes at most, stretched down.
func (m *MathFont) MaxWidth(r rune, rtl bool) float32 {
	g, ok := m.glyphOf(r, rtl)
	if !ok {
		return 0
	}
	w := m.advance(g)
	if c := m.construction(g, true); c != 0 {
		for i := range min(m.t.u16(c+2), maxVariants) {
			w = max(w, m.advance(font.GID(m.t.u16(c+4+4*i))))
		}
		ps, _, _ := m.assembly(c)
		for _, p := range ps {
			w = max(w, m.advance(p.g))
		}
	}
	return w
}

// mathLetters are the fonts for mathematical letters in text whose own
// haven't any: a serif one first, as browsers' fallback has it.
const mathLetters = "FreeSerif,STIX Two Math,STIXGeneral,Latin Modern Math,Cambria Math,Libertinus Math,Noto Sans Math"

// letterFace is the face for mathematical letter r in text in families,
// whose map found f for it.
func (s *System) letterFace(families string, r rune, f *font.Face) *font.Face {
	m := s.maps[families]
	if m == nil || f == nil {
		return f
	}
	if _, ok := f.NominalGlyph(r); ok {
		if s.said[f.Font].size > 0 {
			return f // (the page's own)
		}
		fam, _ := m.fm.FontMetadata(f.Font)
		for _, x := range strings.Split(families, ",") {
			if font.NormalizeFamily(x) == font.NormalizeFamily(fam) {
				return f
			}
		}
	}
	if lm, err := s.fontMap(mathLetters, font.WeightNormal, false); err == nil {
		if g := lm.ResolveFace(r); g != nil {
			if _, ok := g.NominalGlyph(r); ok {
				if s.locs != nil {
					if _, ok := s.locs[g.Font]; !ok {
						s.locs[g.Font] = lm.FontLocation(g.Font)
					}
				}
				return g
			}
		}
	}
	return f
}
