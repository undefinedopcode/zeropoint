// Package markdown shows Markdown documents as zeropoint elements:
// CommonMark and GitHub's extensions (tables, task lists, strikethrough,
// autolinks), parsed by goldmark. It is its own package so apps that
// don't show Markdown don't carry the parser.
//
//	zp.Scroll(markdown.View(t, "readme", src, markdown.Options{
//		Syntax: highlight.For,
//		Image:  func(src string) *zp.ImageData { ... },
//	}))
//
// Links send zp.LinkClicked{ID: the view's id, URL: as written} for the
// app to follow (relative to the document, a web page, another file); a
// link to "#heading" scrolls to that heading itself.
package markdown

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	zp "github.com/undefinedopcode/zeropoint"
)

// Options are what a View needs from the app.
type Options struct {
	// Syntax colours a fenced code block by its language ("go", "sh");
	// highlight.For fits. nil, or a nil Syntax, shows the code plain.
	Syntax func(lang string) zp.Syntax
	// SyntaxColors are the code's colours (the theme's by default).
	SyntaxColors *zp.SyntaxColors
	// Image loads an image by its source as written (a path relative to
	// the document, a URL). nil, or a nil image, shows its alt text.
	Image func(src string) *zp.ImageData
}

// parsed caches documents' syntax trees by their text: a view is built
// again each time the app's view is, and parsing a long README each time
// would show.
var parsed struct {
	sync.Mutex
	m map[string]ast.Node
}

var md = goldmark.New(goldmark.WithExtensions(extension.GFM))

func parse(src []byte) ast.Node {
	parsed.Lock()
	defer parsed.Unlock()
	if doc, ok := parsed.m[string(src)]; ok {
		return doc
	}
	if parsed.m == nil || len(parsed.m) > 16 {
		parsed.m = map[string]ast.Node{}
	}
	doc := md.Parser().Parse(text.NewReader(src))
	parsed.m[string(src)] = doc
	return doc
}

// View is src shown: a column of its blocks, as wide as it's given (put
// it in a Scroll). Its headings are Anchors (GitHub's slugs: "Getting
// started" is #getting-started).
func View(t *zp.Theme, id, src string, o Options) *zp.El {
	b := &builder{t: t, id: id, o: o, src: []byte(src), slugs: map[string]int{}}
	col := zp.Col().Gap(14).Align(zp.Stretch).Shrink(0)
	b.blocks(col, parse(b.src))
	return col.ID(id).Class("markdown").SelectableText()
}

// builder turns a document's nodes into elements.
type builder struct {
	t      *zp.Theme
	id     string
	o      Options
	src    []byte
	slugs  map[string]int // headings' slugs so far, to number repeats
	n      int            // code blocks so far, for their copy buttons' IDs
	nd     int            // <details> so far, for their IDs
	inCode bool           // inside inline HTML's <kbd> or <code>
}

// blocks adds n's children, as blocks, to col.
func (b *builder) blocks(col *zp.El, n ast.Node) {
	b.seq(col, n.FirstChild(), false)
}

// seq adds blocks from k on to col, a <details>…</details> run of them
// as one Details. Inside one (inDetails) it stops at the HTML block that
// closes it, and returns that (nil: the end, never closed).
func (b *builder) seq(col *zp.El, k ast.Node, inDetails bool) ast.Node {
	for ; k != nil; k = k.NextSibling() {
		if h, ok := k.(*ast.HTMLBlock); ok {
			src := b.htmlSrc(h)
			if detailsTag.MatchString(src) {
				e, last := b.details(h, src)
				col.Kids(e)
				if k = last; k == nil {
					return nil
				}
				continue
			}
			if loc := detailsEnd.FindStringIndex(src); inDetails && loc != nil {
				if e := b.htmlText(src[:loc[0]]); e != nil {
					col.Kids(e)
				}
				return k
			}
		}
		if e := b.block(k); e != nil {
			col.Kids(e)
		}
	}
	return nil
}

var (
	detailsTag = regexp.MustCompile(`(?is)^\s*<details\b([^>]*)>`)
	detailsEnd = regexp.MustCompile(`(?is)</details\s*>`)
	summaryTag = regexp.MustCompile(`(?is)<summary\b[^>]*>(.*?)</summary\s*>`)
	openAttr   = regexp.MustCompile(`(?i)(^|\s)open(\s|=|$)`)
)

// details is a <details> starting at the HTML block start (its text
// src): its <summary> the header, the blocks to its </details> the body,
// open at first if it says open. It returns the last block it took.
func (b *builder) details(start *ast.HTMLBlock, src string) (*zp.El, ast.Node) {
	m := detailsTag.FindStringSubmatchIndex(src)
	open := openAttr.MatchString(src[m[2]:m[3]])
	rest := src[m[1]:]
	summary := "Details"
	if s := summaryTag.FindStringSubmatchIndex(rest); s != nil {
		if t := strings.Join(strings.Fields(tags.ReplaceAllString(rest[s[2]:s[3]], " ")), " "); t != "" {
			summary = t
		}
		rest = rest[:s[0]] + rest[s[1]:]
	}
	id := fmt.Sprintf("%s.details.%d", b.id, b.nd)
	b.nd++
	body := zp.Col().Gap(14).Align(zp.Stretch)
	var last ast.Node = start
	if loc := detailsEnd.FindStringIndex(rest); loc != nil { // all in one block
		rest = rest[:loc[0]]
		if e := b.htmlText(rest); e != nil {
			body.Kids(e)
		}
	} else {
		if e := b.htmlText(rest); e != nil {
			body.Kids(e)
		}
		last = b.seq(body, start.NextSibling(), true)
	}
	return zp.Details(b.t, id, open, b.para([]zp.Span{{Text: summary}}), body), last
}

// headingSizes scale headings' text, h1 to h6.
var headingSizes = [6]float32{2, 1.5, 1.25, 1, 0.875, 0.85}

func (b *builder) block(n ast.Node) *zp.El {
	t := b.t
	switch n := n.(type) {
	case *ast.Heading:
		spans := b.inlines(n, zp.Span{Bold: true})
		h := b.para(spans).Size(t.FontSize * headingSizes[min(n.Level, 6)-1]).LineHeight(1.25).
			Anchor(b.slug(plain(spans)))
		if n.Level <= 2 { // a rule under, as GitHub draws them
			return zp.Col(h, zp.Col().H(zp.Px(1)).Bg(t.Border)).Gap(6).Margin(10, 0, 0, 0)
		}
		return h.Margin(6, 0, 0, 0)
	case *ast.Paragraph, *ast.TextBlock:
		return b.paragraph(n)
	case *ast.FencedCodeBlock:
		return b.code(n, string(n.Language(b.src)))
	case *ast.CodeBlock:
		return b.code(n, "")
	case *ast.Blockquote:
		col := zp.Col().Gap(10).Grow(1).Shrink(1).MinW(zp.Px(0)).Fg(t.TextDim)
		b.blocks(col, n)
		return zp.Row(zp.Col().W(zp.Px(3)).Radius(1.5).Bg(t.Border).Shrink(0), col).Gap(12).Align(zp.Stretch)
	case *ast.List:
		return b.list(n, 0)
	case *ast.ThematicBreak:
		return zp.Col().H(zp.Px(2)).Bg(t.Border).Radius(1).Margin(6, 0)
	case *ast.HTMLBlock:
		return b.html(n)
	case *east.Table:
		return b.table(n)
	}
	return nil
}

// para is a paragraph of spans.
func (b *builder) para(spans []zp.Span) *zp.El {
	return zp.RichText(b.t, b.id, spans...).LineHeight(1.5)
}

// paragraph is a paragraph's text, and its images: alone, or in a row of
// them (a README's badges), else between its text.
func (b *builder) paragraph(n ast.Node) *zp.El {
	var parts []*zp.El
	var spans []zp.Span
	flush := func() {
		if len(spans) > 0 && strings.TrimSpace(plain(spans)) != "" {
			parts = append(parts, b.para(spans))
		}
		spans = nil
	}
	images := 0
	var walk func(n ast.Node, link string)
	walk = func(n ast.Node, link string) {
		for k := n.FirstChild(); k != nil; k = k.NextSibling() {
			switch k := k.(type) {
			case *ast.Image:
				flush()
				parts = append(parts, b.image(string(k.Destination), plainText(k, b.src), link))
				images++
			case *ast.Link:
				if hasImage(k) {
					walk(k, string(k.Destination))
					continue
				}
				spans = append(spans, b.inline(k, zp.Span{})...)
			default:
				spans = append(spans, b.inline(k, zp.Span{})...)
			}
		}
	}
	walk(n, "")
	b.inCode = false // a tag left open ends with its paragraph
	flush()
	switch {
	case len(parts) == 1:
		return parts[0]
	case images > 0 && images == len(parts): // a row of images
		return zp.Row(parts...).Wrap().Gap(4).Align(zp.Center)
	}
	return zp.Col(parts...).Gap(8).Align(zp.Start)
}

func hasImage(n ast.Node) bool {
	for k := n.FirstChild(); k != nil; k = k.NextSibling() {
		if _, ok := k.(*ast.Image); ok {
			return true
		}
	}
	return false
}

// image is an image, or its alt text if it doesn't load; a link's, it
// follows the link.
func (b *builder) image(src, alt, link string) *zp.El {
	var e *zp.El
	if b.o.Image != nil {
		if img := b.o.Image(src); img != nil {
			w, _ := img.Size()
			e = zp.Image(img).MaxW(zp.Pct(100)).W(zp.Px(float32(w))).Shrink(1)
		}
	}
	if e == nil {
		if alt == "" {
			alt = src
		}
		e = zp.RichText(b.t, "", zp.Span{Text: "🖼 " + alt, Italic: true}).Fg(b.t.TextDim)
	}
	if link != "" {
		e.LinkURL(link).ID(b.id)
	}
	return e.Tooltip(alt)
}

// inlines are n's children as spans, in style st.
func (b *builder) inlines(n ast.Node, st zp.Span) []zp.Span {
	var out []zp.Span
	for k := n.FirstChild(); k != nil; k = k.NextSibling() {
		out = append(out, b.inline(k, st)...)
	}
	return out
}

func (b *builder) inline(n ast.Node, st zp.Span) []zp.Span {
	st.Code = st.Code || b.inCode
	with := func(s string) []zp.Span { st.Text = s; return []zp.Span{st} }
	switch n := n.(type) {
	case *ast.Text:
		s := string(n.Segment.Value(b.src))
		switch {
		case n.HardLineBreak():
			s += "\n"
		case n.SoftLineBreak():
			s += " "
		}
		return with(s)
	case *ast.String:
		return with(string(n.Value))
	case *ast.CodeSpan:
		st.Code = true
		return with(plainText(n, b.src))
	case *ast.Emphasis:
		if n.Level >= 2 {
			st.Bold = true
		} else {
			st.Italic = true
		}
		return b.inlines(n, st)
	case *east.Strikethrough:
		st.Strike = true
		return b.inlines(n, st)
	case *ast.Link:
		st.Link = string(n.Destination)
		return b.inlines(n, st)
	case *ast.AutoLink:
		st.Link = string(n.URL(b.src))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(st.Link, "mailto:") {
			st.Link = "mailto:" + st.Link
		}
		return with(string(n.Label(b.src)))
	case *ast.Image: // in a heading or a table: its alt text
		st.Italic = true
		return with(plainText(n, b.src))
	case *east.TaskCheckBox:
		if n.IsChecked {
			return with("☑ ")
		}
		return with("☐ ")
	case *ast.RawHTML:
		return b.rawHTML(n, st)
	}
	return b.inlines(n, st)
}

// rawHTML is inline HTML: <br> breaks the line, <kbd> and <code> make
// what follows code till they close, and other tags are left out (their
// text stays).
func (b *builder) rawHTML(n *ast.RawHTML, st zp.Span) []zp.Span {
	var sb strings.Builder
	for i := 0; i < n.Segments.Len(); i++ {
		s := n.Segments.At(i)
		sb.Write(s.Value(b.src))
	}
	tag := strings.ToLower(sb.String())
	switch {
	case strings.HasPrefix(tag, "<br"):
		st.Text = "\n"
		return []zp.Span{st}
	case strings.HasPrefix(tag, "<kbd"), strings.HasPrefix(tag, "<code"):
		b.inCode = true
	case strings.HasPrefix(tag, "</kbd"), strings.HasPrefix(tag, "</code"):
		b.inCode = false
	}
	return nil
}

// plain is spans' text.
func plain(spans []zp.Span) string {
	var sb strings.Builder
	for _, s := range spans {
		sb.WriteString(s.Text)
	}
	return sb.String()
}

// plainText is n's text, styles dropped.
func plainText(n ast.Node, src []byte) string {
	var sb strings.Builder
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		for k := n.FirstChild(); k != nil; k = k.NextSibling() {
			switch k := k.(type) {
			case *ast.Text:
				sb.Write(k.Segment.Value(src))
				if k.SoftLineBreak() || k.HardLineBreak() {
					sb.WriteByte(' ')
				}
			case *ast.String:
				sb.Write(k.Value)
			default:
				walk(k)
			}
		}
	}
	walk(n)
	return sb.String()
}

// slug is a heading's anchor, as GitHub makes them: lower case, spaces
// to hyphens, punctuation dropped, repeats numbered.
func (b *builder) slug(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			sb.WriteRune(r)
		case r == ' ':
			sb.WriteByte('-')
		}
	}
	slug := sb.String()
	if k := b.slugs[slug]; k > 0 {
		b.slugs[slug] = k + 1
		return slug + "-" + strconv.Itoa(k)
	}
	b.slugs[slug] = 1
	return slug
}

// code is a code block: its lines coloured by lang, on a tinted ground,
// scrolling sideways, with a copy button.
func (b *builder) code(n ast.Node, lang string) *zp.El {
	t := b.t
	var lines []string
	ls := n.Lines()
	for i := 0; i < ls.Len(); i++ {
		s := ls.At(i)
		lines = append(lines, expandTabs(strings.TrimRight(string(s.Value(b.src)), "\n")))
	}
	src := strings.Join(lines, "\n")
	var spans []zp.Span
	var syn zp.Syntax
	if b.o.Syntax != nil && strings.TrimSpace(lang) != "" {
		syn = b.o.Syntax(strings.Fields(lang)[0])
	}
	if syn != nil {
		colors := t.Syntax()
		if b.o.SyntaxColors != nil {
			colors = *b.o.SyntaxColors
		}
		doc := syn.Highlight(nil, lines)
		for i, line := range lines {
			at := 0
			for _, s := range doc.Line(i) {
				if s.Start > at {
					spans = append(spans, zp.Span{Text: line[at:s.Start]})
				}
				spans = append(spans, zp.Span{Text: line[s.Start:s.End], Color: colors[s.Kind]})
				at = s.End
			}
			rest := line[at:]
			if i < len(lines)-1 {
				rest += "\n"
			}
			spans = append(spans, zp.Span{Text: rest})
		}
	} else {
		spans = []zp.Span{{Text: src}}
	}
	body := zp.RichText(t, b.id, spans...).Mono().NoWrap().Size(t.FontSize * 0.9).LineHeight(1.4)
	b.n++
	copy := zp.IconButton(t, b.id+".copy."+strconv.Itoa(b.n), zp.IconCopy).CopyOnClick(src).
		Tooltip("Copy").Self(zp.Start).Opacity(0).Transition(t.Transition).
		GroupHover(func(s *zp.Style) { s.Opacity = 1 })
	return zp.Stack(
		zp.Scroll(zp.Col(body).Padding(12, 14)).ScrollAxes(true, false),
		zp.Row(zp.Spacer(), copy).Padding(6),
	).HoverGroup().Radius(t.ControlRadius).Bg(t.Text.WithAlpha(0.05)).Clip().Class("markdown-code")
}

// listBullets mark unordered lists' items, by depth.
var listBullets = []string{"•", "◦", "▪"}

func (b *builder) list(n *ast.List, depth int) *zp.El {
	t := b.t
	gap := float32(6)
	if !n.IsTight {
		gap = 12
	}
	col := zp.Col().Gap(gap)
	num := n.Start
	for k := n.FirstChild(); k != nil; k = k.NextSibling() {
		item := zp.Col().Gap(gap).Grow(1).Shrink(1).MinW(zp.Px(0))
		for c := k.FirstChild(); c != nil; c = c.NextSibling() {
			if l, ok := c.(*ast.List); ok {
				item.Kids(b.list(l, depth+1))
			} else if e := b.block(c); e != nil {
				item.Kids(e)
			}
		}
		var mark *zp.El
		switch {
		case taskItem(k):
			mark = zp.Text("") // the check box leads its text
		case n.IsOrdered():
			mark = zp.Text(strconv.Itoa(num) + ".").Fg(t.TextDim)
			num++
		default:
			mark = zp.Text(listBullets[depth%len(listBullets)]).Fg(t.TextDim)
		}
		col.Kids(zp.Row(mark.W(zp.Px(22)).Shrink(0).LineHeight(1.5), item).Align(zp.Start))
	}
	return col.Padding(0, 0, 0, 4)
}

// taskItem reports whether a list item starts with a task's check box.
func taskItem(item ast.Node) bool {
	if p := item.FirstChild(); p != nil {
		_, ok := p.FirstChild().(*east.TaskCheckBox)
		return ok
	}
	return false
}

// table is a GitHub table: a header row, lines between rows, columns
// aligned as the separator row says; wider than the view, it scrolls.
func (b *builder) table(n *east.Table) *zp.El {
	t := b.t
	cols := len(n.Alignments)
	tracks := make([]zp.Track, cols)
	for i := range tracks {
		tracks[i] = zp.TrackAuto
	}
	grid := zp.Grid(tracks)
	row := 0
	for r := n.FirstChild(); r != nil; r = r.NextSibling() {
		_, head := r.(*east.TableHeader)
		i := 0
		for c := r.FirstChild(); c != nil; c = c.NextSibling() {
			st := zp.Span{Bold: head}
			cell := zp.Row(b.para(b.inlines(c, st))).Padding(6, 12).Align(zp.Center)
			if i < cols {
				switch n.Alignments[i] {
				case east.AlignRight:
					cell.Justify(zp.End)
				case east.AlignCenter:
					cell.Justify(zp.Center)
				}
			}
			if head {
				cell.Bg(t.Text.WithAlpha(0.04))
			} else if row%2 == 0 {
				cell.Bg(t.Text.WithAlpha(0.025))
			}
			cell.Border(0.5, t.Border)
			grid.Kids(cell)
			i++
		}
		for ; i < cols; i++ { // a short row
			grid.Kids(zp.Col().Border(0.5, t.Border))
		}
		if !head {
			row++
		}
	}
	return zp.Scroll(zp.Col(grid.Border(0.5, t.Border).Radius(t.ControlRadius).Clip()).Align(zp.Start)).
		ScrollAxes(true, false)
}

var imgTag = regexp.MustCompile(`(?is)<img\b[^>]*?\bsrc\s*=\s*["']([^"']+)["'][^>]*>`)
var altAttr = regexp.MustCompile(`(?is)\balt\s*=\s*["']([^"']*)["']`)
var tags = regexp.MustCompile(`(?s)<!--.*?-->|<[^>]+>`)

// html is an HTML block: its images (READMEs' centred logos) and its
// text without the tags; comments and empty blocks show nothing.
func (b *builder) html(n *ast.HTMLBlock) *zp.El {
	return b.htmlText(b.htmlSrc(n))
}

// htmlSrc is an HTML block's text.
func (b *builder) htmlSrc(n *ast.HTMLBlock) string {
	var sb strings.Builder
	ls := n.Lines()
	for i := 0; i < ls.Len(); i++ {
		s := ls.At(i)
		sb.Write(s.Value(b.src))
	}
	if n.HasClosure() {
		sb.Write(n.ClosureLine.Value(b.src))
	}
	return sb.String()
}

// htmlText is HTML shown: its images, and its text without the tags.
func (b *builder) htmlText(src string) *zp.El {
	var parts []*zp.El
	for _, m := range imgTag.FindAllStringSubmatch(src, -1) {
		alt := ""
		if a := altAttr.FindStringSubmatch(m[0]); a != nil {
			alt = a[1]
		}
		parts = append(parts, b.image(m[1], alt, ""))
	}
	if s := strings.Join(strings.Fields(tags.ReplaceAllString(src, " ")), " "); s != "" {
		parts = append(parts, b.para([]zp.Span{{Text: s}}))
	}
	if len(parts) == 0 {
		return nil
	}
	row := zp.Row(parts...).Wrap().Gap(6).Align(zp.Center)
	if strings.Contains(strings.ToLower(src), `align="center"`) {
		row.Justify(zp.Center)
	}
	return row
}

// expandTabs turns a line's tabs into spaces, to stops 4 apart.
func expandTabs(s string) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	var sb strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := 4 - col%4
			sb.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		sb.WriteRune(r)
		col++
	}
	return sb.String()
}
