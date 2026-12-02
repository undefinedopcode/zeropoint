package zeropoint

// SyntaxKind is what a span of source text is, as far as colouring goes.
type SyntaxKind uint8

const (
	SyntaxPlain SyntaxKind = iota
	SyntaxKeyword
	SyntaxType
	SyntaxFunction
	SyntaxConstant
	SyntaxString
	SyntaxNumber
	SyntaxComment
	SyntaxOperator
	SyntaxPunctuation
	SyntaxTag
	SyntaxAttribute
	SyntaxHeading
	SyntaxEmphasis
	SyntaxStrong
	SyntaxInserted
	SyntaxDeleted
	// SyntaxKinds is the number of kinds.
	SyntaxKinds
)

// SyntaxSpan is bytes Start..End of a line, of one kind.
type SyntaxSpan struct {
	Start, End int
	Kind       SyntaxKind
}

// Syntax highlights source text for a code editor (CodeEditor's Syntax):
// package highlight has one for most languages, on chroma's lexers.
type Syntax interface {
	// Highlight is the highlighting of lines (which have no "\n"). prev
	// is what it returned for an earlier version of them, or nil: for it
	// to reuse what an edit didn't change.
	Highlight(prev SyntaxDoc, lines []string) SyntaxDoc
}

// SyntaxDoc is a text's highlighting, worked out as lines are asked for.
type SyntaxDoc interface {
	// Line is line i's spans, in order (gaps are plain).
	Line(i int) []SyntaxSpan
}

// SyntaxColors are the colours of the kinds of source text: zero (as
// SyntaxPlain's is) for the element's own.
type SyntaxColors [SyntaxKinds]Color

// Syntax colours: for a dark background, and a light.
var (
	DarkSyntax = SyntaxColors{
		SyntaxKeyword:     RGB(187, 154, 247),
		SyntaxType:        RGB(42, 195, 222),
		SyntaxFunction:    RGB(122, 162, 247),
		SyntaxConstant:    RGB(255, 158, 100),
		SyntaxString:      RGB(158, 206, 106),
		SyntaxNumber:      RGB(255, 158, 100),
		SyntaxComment:     RGB(118, 126, 150),
		SyntaxOperator:    RGB(137, 221, 255),
		SyntaxPunctuation: RGB(154, 165, 206),
		SyntaxTag:         RGB(247, 118, 142),
		SyntaxAttribute:   RGB(224, 175, 104),
		SyntaxHeading:     RGB(122, 162, 247),
		SyntaxInserted:    RGB(158, 206, 106),
		SyntaxDeleted:     RGB(240, 113, 120),
	}
	LightSyntax = SyntaxColors{
		SyntaxKeyword:     RGB(152, 52, 168),
		SyntaxType:        RGB(0, 122, 150),
		SyntaxFunction:    RGB(40, 96, 206),
		SyntaxConstant:    RGB(176, 92, 0),
		SyntaxString:      RGB(52, 128, 48),
		SyntaxNumber:      RGB(176, 92, 0),
		SyntaxComment:     RGB(118, 124, 140),
		SyntaxOperator:    RGB(0, 112, 130),
		SyntaxPunctuation: RGB(84, 90, 108),
		SyntaxTag:         RGB(200, 44, 56),
		SyntaxAttribute:   RGB(150, 98, 10),
		SyntaxHeading:     RGB(40, 96, 206),
		SyntaxInserted:    RGB(52, 128, 48),
		SyntaxDeleted:     RGB(200, 44, 56),
	}
)

// Syntax is the theme's syntax colours: DarkSyntax or LightSyntax.
func (t *Theme) Syntax() SyntaxColors {
	if t.IsLight() {
		return LightSyntax
	}
	return DarkSyntax
}

// SchemeSyntax is syntax colours from a terminal colour scheme's palette,
// for code that matches the terminals: keywords magenta, types cyan,
// functions blue, strings green, numbers yellow, comments dimmed.
func SchemeSyntax(cs ColorScheme) SyntaxColors {
	p := cs.Palette
	dim := cs.Foreground.Mix(cs.Background, 0.45)
	return SyntaxColors{
		SyntaxKeyword:     p[5],
		SyntaxType:        p[6],
		SyntaxFunction:    p[4],
		SyntaxConstant:    p[3],
		SyntaxString:      p[2],
		SyntaxNumber:      p[3],
		SyntaxComment:     dim,
		SyntaxOperator:    p[6].Mix(cs.Foreground, 0.4),
		SyntaxPunctuation: cs.Foreground.Mix(cs.Background, 0.2),
		SyntaxTag:         p[1],
		SyntaxAttribute:   p[3],
		SyntaxHeading:     p[4],
		SyntaxInserted:    p[2],
		SyntaxDeleted:     p[1],
	}
}
