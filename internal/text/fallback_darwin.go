package text

import (
	"bytes"
	"os"
	"slices"
	"strings"

	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
)

// systemFallbacks are the families tried for a character none of the
// asked-for ones (nor sans-serif's stand-ins) has, before giving up.
// fontscan's stand-ins come from fontconfig's tables, which name Linux's
// symbol fonts (DejaVu, Noto); on macOS its sans-serif is Verdana and
// the like, and without these the symbols programs print in a terminal
// (Claude Code's ⏵, ❯ and ✻, say) come out as boxes. In order: Menlo for
// a terminal's own, then Apple's symbol fonts, then the CJK ones (and
// Arial Unicode, which has most else, but not ⏵).
var systemFallbacks = []string{
	"Menlo", "Apple Symbols", "STIX Two Math", "Zapf Dingbats",
	"Hiragino Sans", "PingFang SC", "Apple SD Gothic Neo", "Arial Unicode MS",
}

// systemUI is the family the system's UI font is added as.
const systemUI = "system-ui"

// systemFamilies puts the system's UI font (San Francisco, the menu
// bar's) before sans-serif and in place of system-ui: fontscan's
// sans-serif on macOS is Verdana, as fontconfig's tables have it.
func (s *System) systemFamilies(fams []string) []string {
	var out []string
	for _, f := range fams {
		switch strings.ToLower(strings.TrimSpace(f)) {
		case "sans-serif", "system-ui", "-apple-system":
			if s.loadSystemUI() && !slices.Contains(out, systemUI) {
				out = append(out, systemUI)
			}
			if !strings.EqualFold(strings.TrimSpace(f), "sans-serif") {
				continue
			}
		}
		out = append(out, f)
	}
	return out
}

// systemUIFiles are San Francisco's files: upright and italic, each a
// variable font with a weight axis.
var systemUIFiles = []struct {
	path   string
	italic bool
}{
	{"/System/Library/Fonts/SFNS.ttf", false},
	{"/System/Library/Fonts/SFNSItalic.ttf", true},
}

// loadSystemUI adds San Francisco as systemUI, at each weight from 100
// to 900, the first time it's asked for; false if it isn't there.
func (s *System) loadSystemUI() bool {
	if s.sysUI == 0 {
		s.sysUI = -1
		for _, f := range systemUIFiles {
			b, err := os.ReadFile(f.path)
			if err != nil {
				continue
			}
			if wf, err := ParseFont(b); err == nil {
				s.addFont(systemUI, wf, weightFaces(b, f.italic))
				s.sysUI = 1
			}
		}
	}
	return s.sysUI == 1
}

// weightFaces are a variable font's faces at weights 100…900 (just the
// one if it has no weight axis).
func weightFaces(sfnt []byte, italic bool) []FontFace {
	base := FontFace{Weight: 400, Italic: italic}
	ld, err := ot.NewLoader(bytes.NewReader(sfnt))
	if err != nil {
		return []FontFace{base}
	}
	raw, err := ld.RawTable(ot.MustNewTag("fvar"))
	if err != nil {
		return []FontFace{base}
	}
	fv, _, err := tables.ParseFvar(raw)
	if err != nil {
		return []FontFace{base}
	}
	var order []string
	var defs []float32
	var wght *tables.VariationAxisRecord
	for i, a := range fv.FvarRecords.Axis {
		order = append(order, a.Tag.String())
		defs = append(defs, a.Default)
		if a.Tag == ot.MustNewTag("wght") {
			wght = &fv.FvarRecords.Axis[i]
		}
	}
	if wght == nil {
		return []FontFace{base}
	}
	var out []FontFace
	for w := float32(100); w <= 900; w += 100 {
		f := base
		f.Weight = w
		f.Axes = map[string]float32{"wght": min(max(w, wght.Minimum), wght.Maximum)}
		f.AxisOrder, f.Defaults = order, defs
		out = append(out, f)
	}
	return out
}
