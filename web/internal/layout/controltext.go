package layout

import (
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"

	"golang.org/x/net/html/atom"
)

// What a closed <select> and an input button show: a line of text in the
// element's own style, and the select's arrow.

// labelLine is a control's label laid out, kept with its box.
type labelLine struct {
	text  string
	w     float32
	style *style.Style
	line  *Line
}

// labelLine lays text out on one line in b's style, in w.
func (l *Layout) labelLine(b *Box, text string, w float32) *Line {
	s := *b.Style
	s.WhiteSpaceCollapse, s.TextWrap = "preserve", "nowrap"
	s.TextIndent = style.Length{}
	root := &Box{Kind: Block, Style: &s, lang: b.lang}
	child := &Box{Kind: Text, Style: &s, Text: text, Anonymous: true, Parent: root}
	if !s.TextDecoration.None() {
		child.Deco = []Deco{decoOf(&s, s.Font.Size)}
	}
	root.Children = []*Box{child}
	if ls := l.lines(l.ifcOf(root, false), w, -1, nil, 0, 0); len(ls) > 0 {
		return ls[0]
	}
	return nil
}

// labelWidth is how wide text is as b's label.
func (l *Layout) labelWidth(b *Box, text string) float32 {
	s := b.Style
	if text == "" || s.LetterSpacing == 0 && s.WordSpacing == 0 && (s.TextTransform == "" || s.TextTransform == "none") {
		return l.measure(text, s)
	}
	if ln := l.labelLine(b, text, 1e6); ln != nil {
		w := float32(0)
		for i := range ln.Frags {
			w += ln.Frags[i].W
		}
		return w
	}
	return 0
}

// OptionRow is how high a list box styled s has its options.
func OptionRow(ts *text.System, s *style.Style, web func(style.Font, string) string) float32 {
	if ts == nil {
		return 1.2*s.Font.Size + 1
	}
	return (&Layout{Text: ts, WebFont: web}).optionRow(s)
}

// controlLabel paints text on one line in b's style, in x, y, w, h (what
// doesn't fit is cut off), aligned as its text-align says.
func (pt *painter) controlLabel(b *Box, text string, x, y, w, h float32) {
	if text == "" || w <= 0 || h <= 0 || pt.t.Text == nil {
		return
	}
	r := b.Replaced
	if c := r.line; c == nil || c.text != text || c.w != w || c.style != b.Style {
		l := &Layout{Text: pt.t.Text, WebFont: pt.pg.webFont, intrinsic: map[widthKey][2]float32{}, heights: map[hkey]float32{}}
		r.line = &labelLine{text, w, b.Style, l.labelLine(b, text, w)}
	}
	ln := r.line.line
	if ln == nil {
		return
	}
	pt.pushClip(b.X+b.B[3], b.Y+b.B[0], b.W-b.B[1]-b.B[3], b.H-b.B[0]-b.B[2])
	dx, dy := pt.dx, pt.dy
	pt.dx, pt.dy = dx+x+ln.X, dy+y+(h-ln.H)/2-ln.Y
	for i := range ln.Frags {
		if f := &ln.Frags[i]; f.Kind == FragText && !f.hidden {
			pt.text(f)
		}
	}
	pt.dx, pt.dy = dx, dy
	pt.popClip()
}

// selectFace paints what a closed select shows: the option that's chosen,
// and unless the page draws its own (appearance: none), the arrow.
func (pt *painter) selectFace(b *Box, x, y, w, h float32) {
	s := b.Style
	text, _, _ := strings.Cut(b.Replaced.Label, "\x00")
	if b.Node != nil && b.Node.Is(atom.Select) {
		text = ""
		if o := dom.SelectedOption(b.Node); o != nil {
			text = optionLabel(o)
		}
	}
	rtl := s.Direction == "rtl"
	if s.Appearance == "none" {
		pt.controlLabel(b, text, x, y, w, h)
		return
	}
	lead, trail := float32(4), float32(16)
	if rtl {
		lead, trail = trail, lead
	}
	pt.controlLabel(b, text, x+lead, y, w-lead-trail, h)
	at := b.X + b.W - b.B[1] - 7.5
	if rtl {
		at = b.X + b.B[3] + 7.5
	}
	cy := b.Y + b.B[0] + (b.H-b.B[0]-b.B[2])/2
	at, cy = at+pt.dx, cy+pt.dy
	pt.p.Polyline([]float32{at - 4, cy - 2, at, cy + 2, at + 4, cy - 2}, 2, zc(s.Color))
}

// nativeButton says whether b is a push button with the browser's own
// look: the page has given it neither a background nor a border.
func nativeButton(b *Box) bool {
	s := b.Style
	if b.Node != nil && strings.HasPrefix(b.Pseudo, "scroll-button(") {
		return !s.AuthorBox && s.Appearance != "none"
	}
	if b.Node == nil || b.Anonymous || b.Pseudo != "" || s.AuthorBox || s.Appearance == "none" {
		return false
	}
	return dom.IsPushButton(b.Node)
}

// drawButton paints such a button's box.
func (pt *painter) drawButton(b *Box, x, y, w, h float32) {
	s := b.Style
	bg, line := s.Background.Color, style.RGB8(118, 118, 118)
	if luma := 0.3*s.Color.R + 0.6*s.Color.G + 0.1*s.Color.B; luma > 0.6 { // (dark)
		line = style.RGB8(107, 107, 107)
	}
	if p := b.Node.PartNamed(b.Pseudo); p != nil && p.Pseudo.Off || p == nil && b.Node.HasAttr("disabled") {
		line.A = 0.3
	}
	pt.p.Box(x+pt.dx, y+pt.dy, w, h, zp.BoxStyle{Fill: zc(bg), Border: zc(line), BorderWidth: 1, Radius: [4]float32{3, 3, 3, 3}})
}
