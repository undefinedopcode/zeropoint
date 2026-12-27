package text

import (
	"encoding/binary"
	"os"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/fontscan"
)

// fontTables are measures the font package doesn't give, in font units:
// the average character's width (OS/2's xAvgCharWidth), and the width of
// the box round every glyph (head's). Browsers size text fields by them.
// ascent and descent are OS/2's typographic ones (descent positive).
type fontTables struct{ avg, width, ascent, descent float32 }

// readFontTables reads them from a font file's font at index.
func readFontTables(r ot.Resource, index int) (fontTables, bool) {
	lds, err := ot.NewLoaders(r)
	if err != nil || index >= len(lds) {
		return fontTables{}, false
	}
	os2, err1 := lds[index].RawTable(ot.MustNewTag("OS/2"))
	head, err2 := lds[index].RawTable(ot.MustNewTag("head"))
	if err1 != nil || err2 != nil || len(os2) < 4 || len(head) < 44 {
		return fontTables{}, false
	}
	i16 := func(b []byte) float32 { return float32(int16(binary.BigEndian.Uint16(b))) }
	t := fontTables{avg: i16(os2[2:]), width: i16(head[40:]) - i16(head[36:])}
	if len(os2) >= 72 {
		t.ascent, t.descent = i16(os2[68:]), -i16(os2[70:])
	}
	return t, true
}

// fontTables are f's, from where it was loaded.
func (s *System) fontTables(f *font.Font, at fontscan.Location) (fontTables, bool) {
	if t, ok := s.tables[f]; ok {
		return t, t.avg > 0
	}
	var t fontTables
	if at.File != "" {
		if r, err := os.Open(at.File); err == nil {
			t, _ = readFontTables(r, int(at.Index))
			r.Close()
		}
	}
	s.keepTables(f, t)
	return t, t.avg > 0
}

func (s *System) keepTables(f *font.Font, t fontTables) {
	if s.tables == nil {
		s.tables = map[*font.Font]fontTables{}
	}
	s.tables[f] = t
}
