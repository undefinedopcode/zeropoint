package text

// systemFallbacks are the families tried for a character none of the
// asked-for ones (nor sans-serif's stand-ins) has, before giving up.
// fontscan's stand-ins come from fontconfig's tables, which name Linux's
// symbol fonts (DejaVu, Noto); on macOS its sans-serif is Helvetica and
// the like, and without these the symbols programs print in a terminal
// (Claude Code's ⏵, ❯ and ✻, say) come out as boxes. In order: Menlo for
// a terminal's own, then Apple's symbol fonts, then the CJK ones (and
// Arial Unicode, which has most else, but not ⏵).
var systemFallbacks = []string{
	"Menlo", "Apple Symbols", "STIX Two Math", "Zapf Dingbats",
	"Hiragino Sans", "PingFang SC", "Apple SD Gothic Neo", "Arial Unicode MS",
}
