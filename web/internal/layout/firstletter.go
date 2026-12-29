package layout

import (
	"reflect"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/go-text/typesetting/segmenter"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// ::first-letter: the builder makes a box of its own of the first letter
// of a block container's text, wherever in it that is (builder.letter has
// whose it's to find).

// lettersIn says whether what n, in flow and styled s, is in may have its
// first letter in it.
func lettersIn(n *dom.Node, s *style.Style) bool {
	if n.Is(atom.Br) || n.Is(atom.Img) || n.Is(atom.Input) || n.Is(atom.Button) || n.Is(atom.Select) || n.Is(atom.Textarea) {
		return false
	}
	switch s.Display.Kind {
	case style.DisplayInline, style.DisplayContents, style.DisplayBlock, style.DisplayListItem, style.DisplayFlowRoot,
		style.DisplayRuby, style.DisplayNone:
		return true
	}
	return false
}

// text is t, a text box of element n's, with the first letter that's
// looked for in a box of its own.
func (b *builder) text(n *dom.Node, t *Box) []*Box {
	if b.line != nil && !collapsible([]*Box{t}) {
		b.begin()
	}
	if b.lone != nil && !collapsible([]*Box{t}) {
		b.lone = nil
	}
	c := b.letter
	if c == nil {
		return []*Box{t}
	}
	from, to, ok := firstLetter(t.Text, t.Style)
	if !ok {
		return []*Box{t}
	}
	b.letter = nil
	if from == to {
		return []*Box{t}
	}
	s := c.LetterIn(t.Style)
	l := &Box{Kind: Inline, Node: n, Style: s, Pseudo: "first-letter", Anonymous: true}
	deco := t.Deco
	if s.Float != "none" {
		l.Kind, deco = Block, nil
	}
	l.setInitial(s, t.Style.Direction)
	if !s.TextDecoration.None() {
		deco = append(deco[:len(deco):len(deco)], decoOf(s, s.Font.Size))
	}
	part := func(from, to int) *Box {
		p := *t
		p.Text, p.at = t.Text[from:to], t.at+utf16Len(t.Text[:from])
		return &p
	}
	in := part(from, to)
	in.Style, in.Deco, in.Parent = s, deco, l
	l.Children = []*Box{in}
	if to == len(t.Text) && strings.IndexFunc(t.Text[from:], func(r rune) bool { return !unicode.IsPunct(r) && !isSpace(r) }) < 0 {
		b.lone, b.loneText = l, t
	}
	if b.keep != nil {
		b.keep.letters = true
	}
	var out []*Box
	if from > 0 {
		out = append(out, part(0, from))
	}
	out = append(out, l)
	if to < len(t.Text) {
		out = append(out, part(to, len(t.Text)))
	}
	return out
}

// unletter makes a first letter that was only punctuation, in a block
// without any other text, plain text again.
func (b *builder) unletter() {
	if l := b.lone; l != nil {
		in := l.Children[0]
		l.Kind, l.Pseudo, l.initial, l.Style = Inline, "", nil, style.Anonymous(b.loneText.Style, style.DisplayInline)
		in.Style, in.Deco = b.loneText.Style, b.loneText.Deco
		b.lone = nil
	}
}

func utf16Len(s string) (n int32) {
	for _, r := range s {
		n += int32(max(1, utf16.RuneLen(r)))
	}
	return n
}

// firstLetter is from where to where in s the first letter is, with the
// punctuation round it: none (from == to) if there's to be none; false
// if s is only white space, and it's still to come.
func firstLetter(s string, st *style.Style) (from, to int, ok bool) {
	i := 0
	next := func(i int) (rune, int) {
		for j, r := range s[i:] {
			if j > 0 {
				return []rune(s[i : i+j])[0], i + j
			}
			_ = r
		}
		return []rune(s[i:])[0], len(s)
	}
	for i < len(s) {
		r, n := next(i)
		if !isSpace(r) {
			break
		}
		if r == '\n' && st.PreservesBreaks() {
			return 0, 0, true // (an empty line's first)
		}
		i = n
	}
	if i == len(s) {
		return 0, 0, st.PreservesSpaces() && s != ""
	}
	from = i
	if st.PreservesSpaces() {
		from = 0
	}
	// What's before it: punctuation, and the spaces after that.
	marks := i
	for i < len(s) {
		r, n := next(i)
		if !unicode.IsPunct(r) && !(i > marks && (unicode.IsMark(r) || isSpace(r) || unicode.Is(unicode.Zs, r) && r != '\u3000')) {
			break
		}
		i = n
	}
	if i == len(s) {
		return from, i, true // (only punctuation: builder.unletter)
	}
	var seg segmenter.Segmenter
	rs := []rune(s[i:min(len(s), i+128)])
	seg.Init(rs)
	if g := seg.GraphemeIterator(); g.Next() {
		i += len(string(g.Grapheme().Text))
	}
	to = min(i, len(s))
	// What's after: punctuation that doesn't open anything, nor dashes,
	// and spaces between (not those between words).
	for i < len(s) {
		r, n := next(i)
		if unicode.IsPunct(r) && !unicode.In(r, unicode.Ps, unicode.Pd) || to == i && unicode.IsMark(r) {
			to = n
		} else if !unicode.Is(unicode.Zs, r) || r == ' ' || r == '\u00a0' || r == '\u3000' {
			break
		}
		i = n
	}
	return from, to, true
}

// begin has the first line of the block container it's in begin: it's the
// ::first-line that's looked for.
func (b *builder) begin() {
	if b.line != nil && b.lineIn != nil {
		b.lineIn.line = b.line
		if b.keep != nil {
			b.keep.letters = true
		}
	}
	b.line = nil
}

// letterIn says whether a first letter's box begins b's content.
func letterIn(b *Box) bool {
	for _, k := range b.Children {
		switch {
		case k.Pseudo == "first-letter":
			return true
		case k.Kind == Text && !collapsible([]*Box{k}):
			return false
		case (k.Kind == Inline || k.Kind == Block) && len(k.Children) > 0 && !outOfFlow(k):
			return letterIn(k)
		}
	}
	return false
}

// relettered says whether change c may change how a first letter or line
// is drawn (they aren't restyled in place).
func (pg *Page) relettered(c style.Change) bool {
	if c.Old.Letter != nil || c.New.Letter != nil || c.Old.Line != nil || c.New.Line != nil {
		if !reflect.DeepEqual(c.Old.Letter, c.New.Letter) || !reflect.DeepEqual(c.Old.Line, c.New.Line) {
			return true
		}
	}
	if pg.unlettered {
		return false
	}
	for _, b := range pg.styledBy(c.Node) {
		for ; b != nil && b.Kind == Inline; b = b.Parent {
			if b.Parent != nil && b.Parent.line != nil {
				return true // (it's drawn otherwise on that line)
			}
		}
	}
	if reflect.DeepEqual(&c.Old.Inherited, &c.New.Inherited) {
		return false
	}
	for _, b := range pg.styledBy(c.Node) {
		if b.Kind != Text && letterIn(b) {
			return true
		}
	}
	return false
}
