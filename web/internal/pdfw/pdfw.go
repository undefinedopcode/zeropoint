// Package pdfw writes PDFs of what's painted: display lists (with their
// text as glyphs, render.List.Vector) as pages of vector shapes, text
// that can be selected and searched, and images.
package pdfw

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/go-text/typesetting/font"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// Part is a list drawn on a page: its top left at X, Y points from the
// page's, K points to one of its pixels, clipped to W×H points.
type Part struct {
	List          *render.List
	X, Y, W, H, K float64
}

// Link is a link over part of a page, in points from its top left.
type Link struct {
	X, Y, W, H float64
	URL        string
}

// Doc is a document being written.
type Doc struct {
	Title string
	Made  time.Time

	objs   [][]byte // object n is objs[n-1]
	pages  []int
	res    int // the resources all pages share
	fonts  map[*font.Face]*fontOf
	inUse  []*fontOf
	gs     map[string]string // graphics states by their dictionaries
	gsList []string
	xobjs  []int
	images map[imageKey]string
}

type imageKey struct {
	src  *render.ImageSource
	rect render.Rect
}

// New starts a document.
func New(title string) *Doc {
	d := &Doc{Title: title, Made: time.Now(), fonts: map[*font.Face]*fontOf{}, gs: map[string]string{}, images: map[imageKey]string{}}
	d.obj() // the catalog
	d.obj() // the pages
	d.res = d.obj()
	return d
}

func (d *Doc) obj() int {
	d.objs = append(d.objs, nil)
	return len(d.objs)
}

func (d *Doc) set(n int, s string) { d.objs[n-1] = []byte(s) }

// stream sets object n to data (deflated), dict being what's said of it.
func (d *Doc) stream(n int, dict string, data []byte) {
	var b bytes.Buffer
	if !strings.Contains(dict, "/Filter") {
		z, _ := zlib.NewWriterLevel(&b, zlib.DefaultCompression)
		z.Write(data)
		z.Close()
		data, dict = append([]byte(nil), b.Bytes()...), dict+"/Filter/FlateDecode"
		b.Reset()
	}
	fmt.Fprintf(&b, "<<%s/Length %d>>stream\n", dict, len(data))
	b.Write(data)
	b.WriteString("\nendstream")
	d.objs[n-1] = b.Bytes()
}

// num writes a number, no longer than it need be.
func num(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

func nums(vs ...float64) string {
	ss := make([]string, len(vs))
	for i, v := range vs {
		ss[i] = num(v)
	}
	return strings.Join(ss, " ")
}

// pdfString is s as a string of the document's (UTF-16).
func pdfString(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return b.String()
}

// AddPage adds a page w×h points.
func (d *Doc) AddPage(w, h float64, parts []Part, links []Link) {
	var all bytes.Buffer
	for _, p := range parts {
		fmt.Fprintf(&all, "q %s re W n %s cm\n", nums(p.X, h-p.Y-p.H, p.W, p.H), nums(p.K, 0, 0, -p.K, p.X, h-p.Y))
		c := &canvas{d: d, l: p.List}
		c.run(0, len(p.List.Batches))
		c.done()
		all.Write(c.b.Bytes())
		all.WriteString("Q\n")
	}
	content, page := d.obj(), d.obj()
	d.stream(content, "", all.Bytes())
	annots := ""
	for _, l := range links {
		n := d.obj()
		d.set(n, fmt.Sprintf("<</Type/Annot/Subtype/Link/Border[0 0 0]/Rect[%s]/A<</S/URI/URI(%s)>>>>",
			nums(l.X, h-l.Y-l.H, l.X+l.W, h-l.Y), uriEscape(l.URL)))
		annots += fmt.Sprintf("%d 0 R ", n)
	}
	if annots != "" {
		annots = "/Annots[" + annots + "]"
	}
	d.set(page, fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 %s]/Resources %d 0 R/Contents %d 0 R%s>>", nums(w, h), d.res, content, annots))
	d.pages = append(d.pages, page)
}

func uriEscape(u string) string {
	var b strings.Builder
	for i := range len(u) {
		switch c := u[i]; {
		case c <= ' ' || c >= 0x7f:
			fmt.Fprintf(&b, "%%%02X", c)
		case c == '(' || c == ')' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Bytes is the document, finished.
func (d *Doc) Bytes() []byte {
	var res strings.Builder
	res.WriteString("<</ProcSet[/PDF/Text/ImageB/ImageC]/Font<<")
	for i, f := range d.inUse {
		fmt.Fprintf(&res, "/F%d %d 0 R", i, d.writeFont(i, f))
	}
	res.WriteString(">>/XObject<<")
	for i, n := range d.xobjs {
		fmt.Fprintf(&res, "/X%d %d 0 R", i, n)
	}
	res.WriteString(">>/ExtGState<<")
	for i, g := range d.gsList {
		fmt.Fprintf(&res, "/G%d<<%s>>", i, g)
	}
	res.WriteString(">>>>")
	d.set(d.res, res.String())
	kids := ""
	for _, p := range d.pages {
		kids += fmt.Sprintf("%d 0 R ", p)
	}
	d.set(1, "<</Type/Catalog/Pages 2 0 R/ViewerPreferences<</DisplayDocTitle true>>>>")
	d.set(2, fmt.Sprintf("<</Type/Pages/Count %d/Kids[%s]>>", len(d.pages), kids))
	info := d.obj()
	d.set(info, fmt.Sprintf("<</Title %s/Producer(zeropoint)/CreationDate(D:%s)>>", pdfString(d.Title), d.Made.UTC().Format("20060102150405Z")))

	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	at := make([]int, len(d.objs))
	for i, o := range d.objs {
		at[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n", i+1)
		b.Write(o)
		b.WriteString("\nendobj\n")
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(d.objs)+1)
	for _, a := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", a)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root 1 0 R/Info %d 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(d.objs)+1, info, xref)
	return b.Bytes()
}

// ---------------------------------------------------------------- fonts --

// fontOf is a font's glyphs shown so far; each has a number for each
// thing it's shown for (a hyphen that's text and one that isn't).
type fontOf struct {
	n      int
	face   *font.Face
	glyphs []*cffGlyph
	texts  []string
	ids    map[glyphText]int
	runes  map[font.GID]rune
}

type glyphText struct {
	id   font.GID
	text string
}

const mostGlyphs = 60000 // in one font

func (d *Doc) fontFor(face *font.Face) *fontOf {
	f := d.fonts[face]
	if f == nil || len(f.glyphs) > mostGlyphs {
		f = &fontOf{n: len(d.inUse), face: face, glyphs: []*cffGlyph{{}}, texts: []string{""}, ids: map[glyphText]int{}, runes: map[font.GID]rune{}}
		if face.Cmap != nil {
			for it := face.Cmap.Iter(); it.Next(); {
				r, g := it.Char()
				if o, ok := f.runes[g]; !ok || r < o && r != 0xad && r >= 0x20 {
					f.runes[g] = r
				}
			}
		}
		d.fonts[face] = f
		d.inUse = append(d.inUse, f)
	}
	return f
}

// glyph is the number v has in f.
func (f *fontOf) glyph(v *render.VecGlyph) int {
	id := font.GID(v.ID)
	k := glyphText{id, v.Text}
	if n, ok := f.ids[k]; ok {
		return n
	}
	upem := float64(max(1, f.face.Upem()))
	g := &cffGlyph{k: 1000 / upem, width: float64(f.face.HorizontalAdvance(id)) * 1000 / upem}
	if o, ok := f.face.GlyphData(id).(font.GlyphOutline); ok {
		g.segs = o.Segments
	}
	t := v.Text
	if t == "" {
		if r, ok := f.runes[id]; ok {
			t = string(r)
		}
	}
	n := len(f.glyphs)
	f.glyphs, f.texts = append(f.glyphs, g), append(f.texts, t)
	f.ids[k] = n
	return n
}

func (d *Doc) writeFont(i int, f *fontOf) int {
	name := strings.Map(func(r rune) rune {
		if r > ' ' && r < 0x7f && !strings.ContainsRune("()<>[]{}/%#", r) {
			return r
		}
		return -1
	}, f.face.Describe().Family)
	if name == "" {
		name = "Font"
	}
	tag := []byte("AAAAAA")
	for j, n := 5, i; j >= 0; j, n = j-1, n/26 {
		tag[j] += byte(n % 26)
	}
	name = string(tag) + "+" + name
	data, bb := cffFont(name, f.glyphs)
	file, desc, cid, uni, top := d.obj(), d.obj(), d.obj(), d.obj(), d.obj()
	d.stream(file, "/Subtype/CIDFontType0C", data)
	d.set(desc, fmt.Sprintf("<</Type/FontDescriptor/FontName/%s/Flags 4/FontBBox[%d %d %d %d]/ItalicAngle 0/Ascent %d/Descent %d/CapHeight %d/StemV 80/FontFile3 %d 0 R>>",
		name, bb[0], bb[1], bb[2], bb[3], bb[3], bb[1], bb[3], file))
	var w strings.Builder
	for _, g := range f.glyphs {
		w.WriteString(num(g.width))
		w.WriteByte(' ')
	}
	d.set(cid, fmt.Sprintf("<</Type/Font/Subtype/CIDFontType0/BaseFont/%s/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>/FontDescriptor %d 0 R/DW 1000/W[0[%s]]>>", name, desc, w.String()))
	var m strings.Builder
	m.WriteString("/CIDInit/ProcSet findresource begin 12 dict begin begincmap/CIDSystemInfo<</Registry(Adobe)/Ordering(UCS)/Supplement 0>>def/CMapName/Adobe-Identity-UCS def/CMapType 2 def\n1 begincodespacerange<0000><FFFF>endcodespacerange\n")
	var lines []string
	for n, t := range f.texts {
		if t != "" {
			l := fmt.Sprintf("<%04X><", n)
			for _, u := range utf16.Encode([]rune(t)) {
				l += fmt.Sprintf("%04X", u)
			}
			lines = append(lines, l+">\n")
		}
	}
	for len(lines) > 0 {
		k := min(100, len(lines))
		fmt.Fprintf(&m, "%d beginbfchar\n%sendbfchar\n", k, strings.Join(lines[:k], ""))
		lines = lines[k:]
	}
	m.WriteString("endcmap CMapName currentdict/CMap defineresource pop end end")
	d.stream(uni, "", []byte(m.String()))
	d.set(top, fmt.Sprintf("<</Type/Font/Subtype/Type0/BaseFont/%s/Encoding/Identity-H/DescendantFonts[%d 0 R]/ToUnicode %d 0 R>>", name, cid, uni))
	return top
}

// ------------------------------------------------------------- drawing --

// canvas is content being written: a page's part, or a group's.
type canvas struct {
	d *Doc
	l *render.List
	b bytes.Buffer

	open    bool // in a q with clip
	clip    render.Clip
	alpha   float64 // what's set, in it
	fill    [3]float32
	hasFill bool
	colors  []func(r, g, b, a float32) (float32, float32, float32, float32)

	inText bool
	font   int
	mat    [4]float64
	size   float64
	y, pen float64
	mode   int
	tj     bytes.Buffer // the glyphs being shown
	hex    bool         // in <> of it
}

func (c *canvas) done() {
	c.endText()
	if c.open {
		c.b.WriteString("Q\n")
		c.open = false
	}
}

const farAway = 1e6

// state has what's drawn next clipped by cl, at an opacity.
func (c *canvas) state(cl render.Clip, alpha float64) {
	if !c.open || c.clip != cl {
		c.done()
		c.b.WriteString("q ")
		c.open, c.clip, c.alpha, c.hasFill = true, cl, 1, false
		if r := cl.Rect; r.X > -farAway || r.Y > -farAway || r.X+r.W < farAway || r.Y+r.H < farAway {
			x0, y0 := max(-farAway, float64(r.X)), max(-farAway, float64(r.Y))
			x1, y1 := min(farAway, float64(r.X+r.W)), min(farAway, float64(r.Y+r.H))
			c.b.WriteString(rrect(x0, y0, max(0, x1-x0), max(0, y1-y0), render.Radii{cl.At(0), cl.At(1), cl.At(2), cl.At(3)}))
			c.b.WriteString("W n\n")
		}
	}
	alpha = math.Round(max(0, min(1, alpha))*1000) / 1000
	if alpha != c.alpha {
		c.endText()
		c.b.WriteString(c.d.gstate(fmt.Sprintf("/ca %s/CA %s", num(alpha), num(alpha))))
		c.alpha = alpha
	}
}

func (d *Doc) gstate(dict string) string {
	n, ok := d.gs[dict]
	if !ok {
		n = fmt.Sprintf("/G%d gs\n", len(d.gsList))
		d.gs[dict], d.gsList = n, append(d.gsList, dict)
	}
	return n
}

func (c *canvas) color(k render.Color) render.Color {
	for i := len(c.colors) - 1; i >= 0; i-- {
		k.R, k.G, k.B, k.A = c.colors[i](k.R, k.G, k.B, k.A)
	}
	return k
}

func (c *canvas) setFill(k render.Color) {
	v := [3]float32{k.R, k.G, k.B}
	if c.hasFill && c.fill == v {
		return
	}
	c.endText()
	s := nums(float64(k.R), float64(k.G), float64(k.B))
	c.b.WriteString(s + " rg " + s + " RG\n")
	c.fill, c.hasFill = v, true
}

// rrect is the path of a rectangle with round corners.
func rrect(x, y, w, h float64, r render.Radii) string {
	if r == (render.Radii{}) {
		return nums(x, y, w, h) + " re "
	}
	most := min(w, h) / 2
	var q [4]float64
	for i := range r {
		q[i] = max(0, min(most, float64(r[i])))
	}
	const k = 0.4477152 // (1 - the control points' part of a quarter circle)
	return nums(x+q[0], y) + " m " + nums(x+w-q[1], y) + " l " +
		nums(x+w-q[1]*k, y, x+w, y+q[1]*k, x+w, y+q[1]) + " c " + nums(x+w, y+h-q[2]) + " l " +
		nums(x+w, y+h-q[2]*k, x+w-q[2]*k, y+h, x+w-q[2], y+h) + " c " + nums(x+q[3], y+h) + " l " +
		nums(x+q[3]*k, y+h, x, y+h-q[3]*k, x, y+h-q[3]) + " c " + nums(x, y+q[0]) + " l " +
		nums(x, y+q[0]*k, x+q[0]*k, y, x+q[0], y) + " c h "
}

// run draws the list's batches from i to end.
func (c *canvas) run(i, end int) {
	l := c.l
	for ; i < end; i++ {
		b := l.Batches[i]
		switch b.Kind {
		case render.KindQuad:
			for j := b.Start; j < b.End; j++ {
				c.quad(&l.Quads[j])
			}
		case render.KindShadow:
			for j := b.Start; j < b.End; j++ {
				c.shadow(&l.Shadows[j])
			}
		case render.KindGlyph:
			for j := b.Start; j < b.End; j++ {
				if g := &l.Glyphs[j]; g.Vec != nil {
					c.glyph(g)
				}
			}
		case render.KindImage:
			for j := b.Start; j < b.End; j++ {
				c.image(&l.Images[j])
			}
		case render.KindLayerBegin:
			e, depth := i+1, 1
			for ; e < end; e++ {
				switch l.Batches[e].Kind {
				case render.KindLayerBegin:
					depth++
				case render.KindLayerEnd:
					depth--
				}
				if depth == 0 {
					break
				}
			}
			c.layer(&l.Layers[b.Start], i+1, e)
			i = e
		}
	}
}

func (c *canvas) quad(q *render.Quad) {
	op, k := float64(q.Opacity), c.color
	if q.Segment {
		f := k(q.Fill)
		c.state(q.Clip, op*float64(f.A))
		c.setFill(f)
		c.endText()
		c.b.WriteString("1 J " + num(float64(q.BorderWidth)) + " w " + nums(float64(q.Radii[0]), float64(q.Radii[1])) + " m " +
			nums(float64(q.Radii[2]), float64(q.Radii[3])) + " l S\n")
		return
	}
	x, y, w, h := float64(q.Rect.X), float64(q.Rect.Y), float64(q.Rect.W), float64(q.Rect.H)
	if w <= 0 || h <= 0 {
		return
	}
	if f := k(q.Fill); f.A > 0 {
		c.state(q.Clip, op*float64(f.A))
		c.setFill(f)
		c.endText()
		c.b.WriteString(rrect(x, y, w, h, q.Radii) + "f\n")
	}
	if f, bw := k(q.Border), float64(q.BorderWidth); bw > 0 && f.A > 0 {
		c.state(q.Clip, op*float64(f.A))
		c.setFill(f)
		c.endText()
		in := q.Radii
		for i := range in {
			in[i] = max(0, in[i]-q.BorderWidth)
		}
		c.b.WriteString(rrect(x, y, w, h, q.Radii))
		if w > 2*bw && h > 2*bw {
			c.b.WriteString(rrect(x+bw, y+bw, w-2*bw, h-2*bw, in))
		}
		c.b.WriteString("f*\n")
	}
}

// glyph shows a glyph, on from the last one if it can.
func (c *canvas) glyph(g *render.Glyph) {
	v := g.Vec
	face, ok := v.Face.(*font.Face)
	if !ok {
		return
	}
	if r, cl := g.Rect, g.Clip.Rect; min(r.Y+r.H, cl.Y+cl.H)-max(r.Y, cl.Y) < r.H*0.12 || min(r.X+r.H, cl.X+cl.W)-max(r.X-r.H, cl.X) <= 0 {
		return // (clipped away: it isn't to be found, or copied, either)
	}
	k := c.color(g.Color)
	mode, op := 0, float64(g.Opacity*k.A)
	size := float64(g.Rect.H)
	switch {
	case k.A == 0:
		mode, op = 3, 1 // (there to be selected)
	case v.Stroke > 0:
		mode = 1
	case v.Bold:
		mode = 2
	}
	c.state(g.Clip, op)
	if mode != 3 {
		c.setFill(k)
	}
	f := c.d.fontFor(face)
	n := f.glyph(v)
	// (the page's y goes down, a glyph's up)
	m := [4]float64{float64(v.Squeeze), 0, 0, -1}
	if v.Slant {
		m[2] = text.SlantBy
	}
	if v.Up {
		m = [4]float64{0, -m[0], -1, -m[2]}
	}
	x, y := float64(g.Rect.X), float64(g.Rect.Y+g.Rect.H)
	if !c.inText || c.font != f.n || c.size != size || c.mat != m || c.mode != mode || math.Abs(c.y-y) > 0.001 || v.Up || math.Abs(x-c.pen) > 20*size {
		c.showText()
		if !c.inText {
			c.b.WriteString("BT ")
			c.inText, c.font, c.mode = true, -1, 0
		}
		if c.font != f.n || c.size != size {
			fmt.Fprintf(&c.b, "/F%d %s Tf ", f.n, num(size))
		}
		if c.mode != mode || mode == 1 || mode == 2 {
			fmt.Fprintf(&c.b, "%d Tr ", mode)
		}
		switch mode {
		case 1:
			c.b.WriteString("1 j " + num(float64(v.Stroke)) + " w ")
		case 2:
			c.b.WriteString("1 j " + num(float64(text.BoldBy(float32(size)))) + " w ")
		}
		c.b.WriteString(nums(m[0], m[1], m[2], m[3], x, y) + " Tm ")
		c.font, c.size, c.mat, c.mode, c.y, c.pen = f.n, size, m, mode, y, x
	}
	if d := (c.pen - x) / size / m0(m) * 1000; math.Abs(d) > 0.5 {
		if c.hex {
			c.tj.WriteString(">")
			c.hex = false
		}
		c.tj.WriteString(num(d))
		c.pen = x
	}
	if !c.hex {
		c.tj.WriteString("<")
		c.hex = true
	}
	fmt.Fprintf(&c.tj, "%04X", n)
	c.pen += f.glyphs[n].width / 1000 * size * m0(m)
}

// m0 is how much a text matrix stretches along the line.
func m0(m [4]float64) float64 {
	if m[0] > 0 {
		return m[0]
	}
	return 1
}

func (c *canvas) showText() {
	if c.tj.Len() == 0 {
		return
	}
	c.b.WriteByte('[')
	c.b.Write(c.tj.Bytes())
	if c.hex {
		c.b.WriteByte('>')
	}
	c.b.WriteString("]TJ\n")
	c.tj.Reset()
	c.hex = false
}

func (c *canvas) endText() {
	c.showText()
	if c.inText {
		c.b.WriteString("ET\n")
		if c.mode != 0 {
			c.b.WriteString("0 Tr\n")
		}
		c.inText = false
	}
}

// --------------------------------------------------------------- layers --

// form makes a transparency group of what's been drawn in g.
func (d *Doc) form(content []byte) string {
	n := d.obj()
	d.stream(n, fmt.Sprintf("/Type/XObject/Subtype/Form/BBox[%d %d %d %d]/Group<</S/Transparency/I true/CS/DeviceRGB>>/Resources %d 0 R",
		-int(farAway), -int(farAway), int(farAway), int(farAway), d.res), content)
	return d.xobj(n)
}

func (d *Doc) xobj(n int) string {
	d.xobjs = append(d.xobjs, n)
	return fmt.Sprintf("/X%d", len(d.xobjs)-1)
}

// masked is a graphics state that keeps what's drawn only where a group
// is.
func (d *Doc) masked(form string) string {
	i, _ := strconv.Atoi(form[2:])
	return d.gstate(fmt.Sprintf("/SMask<</S/Alpha/G %d 0 R>>", d.xobjs[i]))
}

var blends = map[render.Blend]string{
	render.BlendMultiply: "Multiply", render.BlendScreen: "Screen", render.BlendOverlay: "Overlay",
	render.BlendDarken: "Darken", render.BlendLighten: "Lighten", render.BlendColorDodge: "ColorDodge",
	render.BlendColorBurn: "ColorBurn", render.BlendHardLight: "HardLight", render.BlendSoftLight: "SoftLight",
	render.BlendDifference: "Difference", render.BlendExclusion: "Exclusion", render.BlendHue: "Hue",
	render.BlendSaturation: "Saturation", render.BlendColor: "Color", render.BlendLuminosity: "Luminosity",
}

func (c *canvas) layer(y *render.Layer, i, end int) {
	if y.Opacity <= 0 && !y.In {
		return
	}
	g := &canvas{d: c.d, l: c.l, colors: c.colors}
	if y.Saturation != 1 || y.Brightness != 1 {
		s, br := y.Saturation, y.Brightness
		g.colors = append(g.colors[:len(g.colors):len(g.colors)], func(r, gr, b, a float32) (float32, float32, float32, float32) {
			lum := 0.2126*r + 0.7152*gr + 0.0722*b
			f := func(v float32) float32 { return max(0, min(1, (lum+(v-lum)*s)*br)) }
			return f(r), f(gr), f(b), a
		})
	}
	if m := y.Colors; m != (render.ColorMatrix{}) {
		g.colors = append(g.colors[:len(g.colors):len(g.colors)], func(r, gr, b, a float32) (float32, float32, float32, float32) {
			var o [4]float32
			for k := range o {
				w := m[5*k : 5*k+5]
				o[k] = max(0, min(1, w[0]*r+w[1]*gr+w[2]*b+w[3]*a+w[4]))
			}
			return o[0], o[1], o[2], o[3]
		})
	}
	g.run(i, end)
	g.done()
	if g.b.Len() == 0 && !y.In {
		return
	}
	cl := y.Clip
	if cl == (render.Clip{}) {
		cl.Rect = render.Rect{X: -farAway, Y: -farAway, W: 2 * farAway, H: 2 * farAway}
	}
	if y.In {
		// What's in this group so far, where the layer is.
		c.done()
		was := c.d.form(append([]byte(nil), c.b.Bytes()...))
		c.b.Reset()
		c.b.WriteString("q " + c.d.masked(c.d.form(g.b.Bytes())) + was + " Do Q\n")
		return
	}
	plain := y.Blend == render.BlendNormal && len(y.Mask) == 0 && y.Opacity >= 1
	body := g.b.Bytes()
	if !plain {
		body = []byte(c.d.form(body) + " Do\n")
	}
	c.done()
	c.state(cl, 1)
	c.b.WriteString("q ")
	if t := y.Transform; t != [6]float32{} {
		if p := y.Persp; p != [3]float32{} { // (no perspective: as it is at its middle)
			cx, cy := y.Rect.X+y.Rect.W/2, y.Rect.Y+y.Rect.H/2
			if w := p[0]*cx + p[1]*cy + p[2]; w > 0 {
				for i := range t {
					t[i] /= w
				}
			}
		}
		c.b.WriteString(nums6(t) + " cm ")
	}
	if !plain {
		gs := fmt.Sprintf("/ca %s/CA %s", num(float64(y.Opacity)), num(float64(y.Opacity)))
		if n := blends[y.Blend]; n != "" {
			gs += "/BM/" + n
		}
		c.b.WriteString(c.d.gstate(gs))
	}
	if len(y.Mask) > 0 {
		m := &canvas{d: c.d, l: c.l}
		for i := range y.Mask {
			im := y.Mask[i]
			im.Opacity = 1
			if im.Clip == (render.Clip{}) {
				im.Clip.Rect = render.Rect{X: -farAway, Y: -farAway, W: 2 * farAway, H: 2 * farAway}
			}
			m.image(&im)
		}
		m.done()
		c.b.WriteString(c.d.masked(c.d.form(m.b.Bytes())))
	}
	c.b.Write(body)
	c.b.WriteString("Q\n")
}

// nums6 is a matrix, finely enough for what's turned about a far point.
func nums6(t [6]float32) string {
	ss := make([]string, 6)
	for i, v := range t {
		ss[i] = strconv.FormatFloat(float64(v), 'f', 6, 64)
	}
	return strings.Join(ss, " ")
}

// --------------------------------------------------------------- images --

func (c *canvas) image(im *render.Image) {
	r := im.Rect
	if r.W <= 0 || r.H <= 0 || im.Opacity <= 0 || len(im.Src.Pix) < 4*im.Src.W*im.Src.H {
		return
	}
	src := im.SrcRect
	if src.W <= 0 || src.H <= 0 {
		src = render.Rect{W: float32(im.Src.W), H: float32(im.Src.H)}
	}
	tiled := im.Tile.W > 0 && im.Tile.H > 0
	at := r
	if tiled {
		at = im.Tile
	}
	nx, ny := 1, 1
	if tiled {
		// (small tiles are joined into larger ones: fewer to draw, and no
		// seams between them)
		if im.RepeatX && at.W < r.W {
			nx = max(1, min(256, int(math.Ceil(float64(min(r.W, 512)/at.W)))))
		}
		if im.RepeatY && at.H < r.H {
			ny = max(1, min(256, int(math.Ceil(float64(min(r.H, 512)/at.H)))))
		}
		for nx*ny*int(src.W)*int(src.H) > 4<<20 && nx*ny > 1 {
			nx, ny = max(1, nx/2), max(1, ny/2)
		}
	}
	name := c.pixels(im.Src, src, nx, ny)
	if name == "" {
		return
	}
	c.state(im.Clip, float64(im.Opacity))
	c.endText()
	c.b.WriteString("q ")
	if tiled || im.Radii != (render.Radii{}) {
		c.b.WriteString(rrect(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), im.Radii) + "W n ")
	}
	put := func(x, y, w, h float32) {
		c.b.WriteString("q " + nums(float64(w), 0, 0, -float64(h), float64(x), float64(y+h)) + " cm " + name + " Do Q\n")
	}
	if !tiled {
		put(r.X, r.Y, r.W, r.H)
	} else {
		w, h := at.W*float32(nx), at.H*float32(ny)
		x0, x1, y0, y1 := at.X, at.X+1e-3, at.Y, at.Y+1e-3
		if im.RepeatX {
			x0 -= w * float32(math.Ceil(float64((at.X-r.X)/w)))
			x1 = r.X + r.W
		}
		if im.RepeatY {
			y0 -= h * float32(math.Ceil(float64((at.Y-r.Y)/h)))
			y1 = r.Y + r.H
		}
		n := 0
		for i := 0; y0+float32(i)*h < y1; i++ {
			for j := 0; x0+float32(j)*w < x1 && n < 20000; j++ {
				put(x0+float32(j)*w, y0+float32(i)*h, w, h)
				n++
			}
		}
	}
	c.b.WriteString("Q\n")
}

// pixels is part r of src, nx by ny times over, as an image.
func (c *canvas) pixels(src *render.ImageSource, r render.Rect, nx, ny int) string {
	key := imageKey{src, r}
	keep := nx*ny == 1 && len(c.colors) == 0
	if n, ok := c.d.images[key]; ok && keep {
		return n
	}
	x0, y0 := max(0, int(math.Round(float64(r.X)))), max(0, int(math.Round(float64(r.Y))))
	x1, y1 := min(src.W, max(x0+1, int(math.Round(float64(r.X+r.W))))), min(src.H, max(y0+1, int(math.Round(float64(r.Y+r.H)))))
	w, h := x1-x0, y1-y0
	if w <= 0 || h <= 0 {
		return ""
	}
	W, H := w*nx, h*ny
	rgb, al, clear := make([]byte, 3*W*H), make([]byte, W*H), false
	for y := range H {
		row := src.Pix[4*((y0+y%h)*src.W+x0):]
		for x := range W {
			p := row[4*(x%w):]
			R, G, B, A := p[0], p[1], p[2], p[3]
			if A != 255 {
				if A == 0 {
					R, G, B = 0, 0, 0
				} else {
					un := func(v byte) byte { return byte(min(255, (int(v)*255+int(A)/2)/int(A))) }
					R, G, B = un(R), un(G), un(B)
				}
			}
			if len(c.colors) > 0 {
				k := c.color(render.Color{R: float32(R) / 255, G: float32(G) / 255, B: float32(B) / 255, A: float32(A) / 255})
				R, G, B, A = byte(k.R*255+0.5), byte(k.G*255+0.5), byte(k.B*255+0.5), byte(k.A*255+0.5)
			}
			i := y*W + x
			rgb[3*i], rgb[3*i+1], rgb[3*i+2], al[i] = R, G, B, A
			clear = clear || A != 255
		}
	}
	n := c.d.picture(W, H, rgb, al, clear)
	if keep {
		c.d.images[key] = n
	}
	return n
}

// picture adds an image, its colours as a JPEG where that's much smaller
// (a photograph).
func (d *Doc) picture(w, h int, rgb, al []byte, clear bool) string {
	n := d.obj()
	dict := fmt.Sprintf("/Type/XObject/Subtype/Image/Width %d/Height %d/BitsPerComponent 8/ColorSpace/DeviceRGB", w, h)
	if clear {
		m := d.obj()
		d.stream(m, fmt.Sprintf("/Type/XObject/Subtype/Image/Width %d/Height %d/BitsPerComponent 8/ColorSpace/DeviceGray", w, h), al)
		dict += fmt.Sprintf("/SMask %d 0 R", m)
	}
	d.stream(n, dict, rgb)
	if !clear && w*h > 4096 && len(d.objs[n-1]) > w*h/2 {
		var b bytes.Buffer
		if jpeg.Encode(&b, rgbImage{w, h, rgb}, &jpeg.Options{Quality: 92}) == nil && b.Len() < len(d.objs[n-1])*2/3 {
			d.stream(n, dict+"/Filter/DCTDecode", b.Bytes())
		}
	}
	return d.xobj(n)
}

type rgbImage struct {
	w, h int
	pix  []byte
}

func (m rgbImage) ColorModel() color.Model { return color.RGBAModel }
func (m rgbImage) Bounds() image.Rectangle { return image.Rect(0, 0, m.w, m.h) }
func (m rgbImage) At(x, y int) color.Color {
	p := m.pix[3*(y*m.w+x):]
	return color.RGBA{p[0], p[1], p[2], 255}
}

// -------------------------------------------------------------- shadows --

// shadow draws a blurred rectangle as a small picture stretched over it:
// it's smooth, so it needs no more.
func (c *canvas) shadow(s *render.Shadow) {
	k := c.color(s.Color)
	b := s.Bounds()
	if k.A <= 0 || s.Opacity <= 0 || b.W <= 0 || b.H <= 0 {
		return
	}
	c.state(s.Clip, float64(s.Opacity*k.A))
	c.endText()
	c.b.WriteString("q ")
	if s.Inset {
		c.b.WriteString(rrect(float64(s.Box.X), float64(s.Box.Y), float64(s.Box.W), float64(s.Box.H), s.BoxCorners.Radii()) + "W n ")
	} else if s.Box.W > 0 {
		// (all but the box)
		c.b.WriteString(nums(-farAway, -farAway, 2*farAway, 2*farAway) + " re " +
			rrect(float64(s.Box.X), float64(s.Box.Y), float64(s.Box.W), float64(s.Box.H), s.BoxCorners.Radii()) + "W* n ")
	}
	if s.Sigma < 0.3 && !s.Inset {
		c.setFill(k)
		c.b.WriteString(rrect(float64(s.Rect.X), float64(s.Rect.Y), float64(s.Rect.W), float64(s.Rect.H), s.Corners.Radii()) + "f Q\n")
		c.hasFill = false
		return
	}
	cell := max(1, s.Sigma/3, b.W/800, b.H/800)
	w, h := int(math.Ceil(float64(b.W/cell))), int(math.Ceil(float64(b.H/cell)))
	al := blurred(s, b, cell, w, h)
	rgb := make([]byte, 3*w*h)
	for i := 0; i < len(rgb); i += 3 {
		rgb[i], rgb[i+1], rgb[i+2] = byte(k.R*255+0.5), byte(k.G*255+0.5), byte(k.B*255+0.5)
	}
	n := c.d.picture(w, h, rgb, al, true)
	c.b.WriteString(nums(float64(cell)*float64(w), 0, 0, -float64(cell)*float64(h), float64(b.X), float64(b.Y)+float64(cell)*float64(h)) + " cm " + n + " Do Q\n")
}

// blurred is how much of a shadow there is in each cell of box b.
func blurred(s *render.Shadow, b render.Rect, cell float32, w, h int) []byte {
	r := s.Rect
	cov := make([]float32, w*h)
	for y := range h {
		for x := range w {
			// How far the cell's middle is from the rounded rectangle.
			px, py := b.X+(float32(x)+0.5)*cell, b.Y+(float32(y)+0.5)*cell
			edge := [4]float32{px - r.X, r.X + r.W - px, py - r.Y, r.Y + r.H - py} // left, right, top, bottom
			in := min(edge[0], edge[1], edge[2], edge[3])
			for i, c := range s.Corners {
				// (a corner's an ellipse's quarter)
				dx, dy := c[0]-edge[[4]int{0, 1, 1, 0}[i]], c[1]-edge[[4]int{2, 2, 3, 3}[i]]
				if c[0] > 0 && c[1] > 0 && dx > 0 && dy > 0 {
					k := float32(math.Hypot(float64(dx/c[0]), float64(dy/c[1])))
					in = min(in, k*(1-k)/float32(math.Hypot(float64(dx/(c[0]*c[0])), float64(dy/(c[1]*c[1])))))
				}
			}
			cov[y*w+x] = max(0, min(1, in/cell+0.5))
		}
	}
	if sg := float64(s.Sigma / cell); sg > 0.2 {
		n := int(math.Ceil(3 * sg))
		ker, sum := make([]float32, 2*n+1), float32(0)
		for i := range ker {
			ker[i] = float32(math.Exp(-float64((i-n)*(i-n)) / (2 * sg * sg)))
			sum += ker[i]
		}
		pass := func(in []float32, count, step, lines, across int) []float32 {
			out := make([]float32, len(in))
			for l := range lines {
				for i := range count {
					var v float32
					for j, kv := range ker {
						// (past the edge it's as at the edge: an inset
						// shadow's box is no wider than its picture)
						at := max(0, min(count-1, i+j-n))
						v += kv * in[l*across+at*step]
					}
					out[l*across+i*step] = v / sum
				}
			}
			return out
		}
		cov = pass(cov, w, 1, h, w)
		cov = pass(cov, h, w, w, 1)
	}
	al := make([]byte, w*h)
	for i, v := range cov {
		if s.Inset {
			v = 1 - v
		}
		al[i] = byte(max(0, min(1, v))*255 + 0.5)
	}
	return al
}
