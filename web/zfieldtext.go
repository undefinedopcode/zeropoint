package web

import (
	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// textColor is what text styled s is drawn in.
func textColor(s *style.Style) style.Color {
	if s.FillColor != nil {
		return *s.FillColor
	}
	return s.Color
}

// typeset has e, text field f's control, lay its text out as the page
// would, in the element's own styles.
func (fm *zform) typeset(f *zfield, e *zp.El, dots bool) {
	c := style.Of(f.n)
	if c == nil || c.Standing != "" || fm.ts == nil { // (vertical ones are drawn as horizontal)
		return
	}
	w, lang, k := fm.built[f.n].CW-abs32(fm.spinOf(f).shape), layout.LangOf(f.n), fm.zoomed()
	var web func(style.Font, string) string
	fonts := 0
	if fs := fm.doc.fonts; fs != nil {
		web, fonts = fs.webFont, fs.count()
	}
	one := f.kind != fieldTextArea
	rows := func(s *style.Style, dots bool) (func(*text.System, string, bool, float32) []text.Row, uint64) {
		t := layout.NewFieldText(fm.ts, s, lang, w, one, dots, web, fonts)
		return func(ts *text.System, line string, first bool, scale float32) []text.Row {
			return t.Rows(ts, line, first, scale*k)
		}, t.Key()
	}
	p := fm.built[f.n]
	set := &zp.Typesetting{Bleed: [4]float32{p.CY - p.Y - c.Border[0].Width, 0, p.Y + p.H - p.CY - p.CH - c.Border[2].Width, 0}}
	if !one {
		set.Bleed[1], set.Bleed[3] = p.X+p.W-p.CX-p.CW-c.Border[1].Width, p.CX-p.X-c.Border[3].Width
	}
	for i, v := range set.Bleed {
		set.Bleed[i] = max(0, v) * k
	}
	key := [2]uint64{}
	set.Rows, key[0] = rows(c.Style, false)
	if one && dots {
		set.Rest, _ = rows(c.Style, true)
	}
	if f.placeholder != "" {
		s := c.Pseudo("placeholder")
		if s == nil {
			s = c.Style
		}
		set.Placeholder, key[1] = rows(s, one && dots)
		col := textColor(s)
		col.A *= s.Opacity
		set.PlaceholderColor = fgColor(col)
	}
	set.InOrder, set.RTL = true, c.Direction == "rtl"
	set.Caret, set.Steady = layout.CaretShape(c.Style), c.SaidValue("caret-animation") == "manual"
	if set.Caret != "bar" {
		set.CaretEnd = layout.FontUnits(fm.ts, c.Font, web).Ch * k
	}
	set.Key = struct {
		of [2]uint64
		k  float32
	}{key, k}
	e.Typeset(set)
}

// webFont is the page's fonts' names in the text system (nil: it has
// none).
func (fm *zform) webFont() func(style.Font, string) string {
	if fs := fm.doc.fonts; fs != nil {
		return fs.webFont
	}
	return nil
}

// count changes as faces of the page's fonts come in or go.
func (fs *fontSet) count() int {
	fs.mu.Lock()
	defer fs.unlock()
	return fs.gen
}
