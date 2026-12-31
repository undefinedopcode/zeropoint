package web

// Text fragments: addresses that point at words in a page
// (page#:~:text=some%20words), which are shown and marked as
// ::target-text says; and the page's :target.

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/norm"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

const directiveMark = ":~:"

// cutDirective parts an address's fragment directive from it: what's after
// ":~:" in its fragment, which is the browser's, not the page's to see.
func cutDirective(link string) (rest, directive string) {
	base, frag, ok := strings.Cut(link, "#")
	if !ok {
		return link, ""
	}
	frag, directive, ok = strings.Cut(frag, directiveMark)
	if !ok {
		return link, ""
	}
	if frag == "" {
		return base, directive
	}
	return base + "#" + frag, directive
}

// parseLink is url.Parse for an address that may have a stray % in its
// fragment (#100%), as they may.
func parseLink(link string) (*url.URL, error) {
	u, err := url.Parse(link)
	if err == nil {
		return u, nil
	}
	base, frag, ok := strings.Cut(link, "#")
	if !ok {
		return nil, err
	}
	hex := func(i int) bool { return i < len(frag) && strings.IndexByte("0123456789abcdefABCDEF", frag[i]) >= 0 }
	var sb strings.Builder
	for i := range len(frag) {
		if sb.WriteByte(frag[i]); frag[i] == '%' && !(hex(i+1) && hex(i+2)) {
			sb.WriteString("25")
		}
	}
	return url.Parse(base + "#" + sb.String())
}

// cutDirectiveURL is cutDirective for u.
func cutDirectiveURL(u *url.URL) (*url.URL, string) {
	if u == nil || !strings.Contains(u.Fragment, directiveMark) {
		return u, ""
	}
	c := *u
	frag, dir, ok := strings.Cut(u.EscapedFragment(), directiveMark)
	if !ok {
		return u, ""
	}
	c.RawFragment = ""
	if c.Fragment, _ = url.PathUnescape(frag); c.EscapedFragment() != frag {
		c.RawFragment = frag
	}
	return &c, dir
}

// textDirective is one text= of a fragment directive, folded: the words
// (to those of end, if it has one) between prefix and suffix.
type textDirective struct{ prefix, start, end, suffix []rune }

// textDirectives are those of a fragment directive.
func textDirectives(directive string) (out []textDirective) {
	for _, part := range strings.Split(directive, "&") {
		v, ok := strings.CutPrefix(part, "text=")
		if !ok {
			continue
		}
		terms := strings.Split(v, ",")
		var d textDirective
		if t, ok := strings.CutSuffix(terms[0], "-"); ok && len(terms) > 1 {
			d.prefix = directiveTerm(t)
			if terms = terms[1:]; d.prefix == nil {
				continue
			}
		}
		if t, ok := strings.CutPrefix(terms[len(terms)-1], "-"); ok && len(terms) > 1 {
			d.suffix = directiveTerm(t)
			if terms = terms[:len(terms)-1]; d.suffix == nil {
				continue
			}
		}
		if len(terms) > 2 {
			continue
		}
		if d.start = directiveTerm(terms[0]); d.start == nil {
			continue
		}
		if len(terms) == 2 {
			if d.end = directiveTerm(terms[1]); d.end == nil {
				continue
			}
		}
		out = append(out, d)
	}
	return out
}

// directiveTerm is a term as it's looked for, nil if it isn't one.
func directiveTerm(t string) []rune {
	if t == "" || strings.Contains(t, "-") { // (one in it is written %2D)
		return nil
	}
	s, err := url.PathUnescape(t)
	if err != nil || !utf8.ValidString(s) {
		return nil
	}
	var out []rune
	for _, r := range s {
		out = append(out, foldRune(r)...)
	}
	return out
}

// foldRune is r as text is compared: without its case, accents or
// variants.
func foldRune(r rune) []rune {
	switch r {
	case '\u2018', '\u2019', '\u201a', '\u201b':
		return []rune{'\''}
	case '\u201c', '\u201d', '\u201e', '\u201f':
		return []rune{'"'}
	case '\u00df', '\u1e9e':
		return []rune{'s', 's'}
	case '\u00ad':
		return nil
	}
	if unicode.IsSpace(r) {
		return []rune{' '}
	}
	if r < utf8.RuneSelf {
		return []rune{unicode.ToLower(r)}
	}
	var out []rune
	for _, x := range norm.NFKD.String(strings.ToLower(string(r))) {
		if !unicode.Is(unicode.Mn, x) || x == '\u3099' || x == '\u309a' { // (kana's voicing marks tell them apart)
			out = append(out, unicode.ToLower(x))
		}
	}
	return out
}

// shownText is a page's text as a reader sees it, folded, a '\n' between
// blocks: each rune with where it's from.
type shownText struct {
	r    []rune
	at   []textAt
	word []bool // rune i goes on the word i-1 is in
}

type textAt struct {
	n        *dom.Node
	off, end int // UTF-16
}

// readText collects the text shown under root.
func readText(root *dom.Node) *shownText {
	p := &shownText{}
	var last rune // as written, before folding
	soft := false // a soft hyphen since
	hard := 0     // how far a no-break space came last
	add := func(r []rune, at textAt, raw rune) {
		joined := !soft && joinsWord(last, raw)
		for i, x := range r {
			p.r, p.at, p.word = append(p.r, x), append(p.at, at), append(p.word, i > 0 || joined)
		}
		last, soft = raw, false
	}
	brk := func() {
		for len(p.r) > hard && p.r[len(p.r)-1] == ' ' {
			p.r, p.at, p.word = p.r[:len(p.r)-1], p.at[:len(p.at)-1], p.word[:len(p.word)-1]
		}
		if len(p.r) > 0 && p.r[len(p.r)-1] != '\n' {
			add([]rune{'\n'}, textAt{}, '\n')
		}
	}
	var walk func(n *dom.Node, s *style.Style)
	walk = func(n *dom.Node, s *style.Style) {
		if n.Type == dom.TextNode {
			if s == nil || s.Hidden() {
				return
			}
			off := 0
			for _, r := range n.Data {
				at := textAt{n, off, off + 1}
				if r > 0xffff {
					at.end++
				}
				off = at.end
				if r == '\u00ad' {
					soft = true
				} else if f := foldRune(r); len(f) == 1 && f[0] == ' ' {
					if len(p.r) > 0 && p.r[len(p.r)-1] != ' ' && p.r[len(p.r)-1] != '\n' {
						add(f, at, ' ')
					}
					if r == '\u00a0' {
						hard = len(p.r)
					}
				} else if len(f) > 0 {
					add(f, at, r)
				} else if len(p.at) > 0 && p.at[len(p.at)-1].n == n { // (an accent, on the letter before)
					p.at[len(p.at)-1].end = at.end
				}
			}
			return
		}
		if n.Type == dom.ElementNode {
			switch n.Atom {
			case atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Iframe, atom.Object, atom.Embed, atom.Video, atom.Audio,
				atom.Canvas, atom.Select, atom.Input, atom.Textarea, atom.Img, atom.Svg:
				return
			case atom.Br:
				brk()
				return
			}
			c := style.Of(n)
			if c == nil || c.Display.Kind == style.DisplayNone {
				return
			}
			s = c.Style
			if k := s.Display.Kind; k != style.DisplayContents && k != style.DisplayInline {
				brk()
				defer brk()
			}
		}
		dom.FlatChildren(n, func(k *dom.Node) { walk(k, s) })
	}
	walk(root, nil)
	return p
}

// joinsWord says whether b goes on with the word a ends.
func joinsWord(a, b rune) bool {
	word := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_' || r == '\'' || r == '\u2019'
	}
	if a == 0 || !word(a) || !word(b) {
		return false
	}
	apart := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
	}
	return !apart(a) && !apart(b)
}

// edge says whether a word may begin or end before rune i.
func (p *shownText) edge(i int) bool {
	if i <= 0 || i >= len(p.r) {
		return true
	}
	digit := func(k int) bool { return k >= 0 && k < len(p.r) && p.r[k] >= '0' && p.r[k] <= '9' }
	quote := func(k int) bool { return p.r[k] == '\'' }
	letter := func(k int) bool { return k >= 0 && k < len(p.r) && unicode.IsLetter(p.r[k]) }
	switch {
	case quote(i): // (don't is a word; 'quoted' is quoted)
		return !letter(i-1) || !letter(i+1)
	case quote(i - 1):
		return !letter(i-2) || !letter(i)
	case p.r[i] == '.' || p.r[i] == ',':
		return !digit(i-1) || !digit(i+1)
	case p.r[i-1] == '.' || p.r[i-1] == ',':
		return !digit(i-2) || !digit(i)
	}
	return !p.word[i]
}

// find is the first place from from on that term is at (-1: none), its
// start and its end at words' if so asked.
func (p *shownText) find(term []rune, from int, start, end bool) int {
	for i := from; i+len(term) <= len(p.r); i++ {
		if p.is(term, i) && (!start || p.edge(i)) && (!end || p.edge(i+len(term))) {
			return i
		}
	}
	return -1
}

func (p *shownText) is(term []rune, i int) bool {
	if i+len(term) > len(p.r) {
		return false
	}
	for k, r := range term {
		if p.r[i+k] != r {
			return false
		}
	}
	return true
}

// skip is i past the space there.
func (p *shownText) skip(i int) int {
	for i < len(p.r) && (p.r[i] == ' ' || p.r[i] == '\n') {
		i++
	}
	return i
}

// match is the first text d points at, its runes from to to.
func (p *shownText) match(d textDirective) (from, to int, ok bool) {
	// followed says whether d's suffix comes next after i.
	followed := func(i int) bool {
		if d.suffix == nil {
			return true
		}
		i = p.skip(i)
		return p.is(d.suffix, i) && p.edge(i+len(d.suffix))
	}
	// (what a suffix goes on from needn't end a word)
	whole := d.suffix == nil
	for at := 0; ; {
		i := 0
		if d.prefix != nil {
			k := p.find(d.prefix, at, true, false)
			if k < 0 {
				return 0, 0, false
			}
			at = k + 1
			if i = p.skip(k + len(d.prefix)); !p.is(d.start, i) || (whole || d.end != nil) && !p.edge(i+len(d.start)) {
				continue
			}
		} else {
			if i = p.find(d.start, at, true, whole || d.end != nil); i < 0 {
				return 0, 0, false
			}
			at = i + 1
		}
		if d.end == nil {
			if end := i + len(d.start); followed(end) {
				return i, end, true
			}
			continue
		}
		for k := i + len(d.start); ; k++ {
			if k = p.find(d.end, k, true, whole); k < 0 {
				return 0, 0, false // (nor is there after any later start)
			}
			if end := k + len(d.end); followed(end) {
				return i, end, true
			}
		}
	}
}

// textTarget is what a page's address points at in it.
type textTarget struct {
	// frag is its fragment, whose element is the :target (el), if none of
	// directive's text is found, once the page has come.
	frag, directive string
	el              *dom.Node
	// ranges are the text marked (gen counts their changes), and show the
	// one to scroll to when the page is next laid out.
	ranges []*dom.Range
	gen    int
	show   *dom.Range
	// may: the address may be of text without the user having done
	// anything in the page: once, for one they came to.
	may bool
	// from is where Tab goes on from, with nothing focused: what was gone
	// to, or clicked.
	from *dom.Node
}

// setTarget makes n the page's :target (nil: none).
func (z *Zero) setTarget(n *dom.Node) {
	if old := z.target.el; old != n {
		z.setState(old, dom.Target, false)
		z.setState(n, dom.Target, true)
		z.target.el = n
	}
}

// atStart is how what a fragment's of is shown.
var atStart = layout.Aim{Block: "start", Inline: "nearest"}

// fragmentElement is the element a fragment (as it's in the address) is
// of, or nil: as it is, else decoded.
func fragmentElement(d *zeroDoc, frag string) *dom.Node {
	if frag == "" || d == nil || d.dom == nil {
		return nil
	}
	ids := []string{frag, decodeFragment(frag)}
	if ids[0] == ids[1] {
		ids = ids[:1]
	}
	for _, id := range ids {
		if n := d.dom.ByID(id); n != nil {
			return n
		}
		if n := d.dom.Root.Find(func(x *dom.Node) bool { return x.Is(atom.A) && x.Attr("name") == id }); n != nil {
			return n
		}
	}
	return nil
}

// decodeFragment is a fragment percent-decoded, as UTF-8.
func decodeFragment(frag string) string {
	b := make([]byte, 0, len(frag))
	for i := 0; i < len(frag); i++ {
		if frag[i] == '%' && i+2 < len(frag) {
			if v, err := strconv.ParseUint(frag[i+1:i+3], 16, 8); err == nil {
				b = append(b, byte(v))
				i += 2
				continue
			}
		}
		b = append(b, frag[i])
	}
	var sb strings.Builder
	for _, r := range string(b) { // (each stray byte a U+FFFD)
		sb.WriteRune(r)
	}
	return sb.String()
}

// targetStyled brings the :target up to date, as d's to be styled: it may
// just have been parsed.
func (z *Zero) targetStyled(d *zeroDoc) {
	if t := &z.target; d == z.cur && t.frag != "" && (t.el == nil || !t.el.Connected()) && t.ranges == nil {
		if n := fragmentElement(d, t.frag); n != t.el {
			z.setTarget(n)
		}
	}
}

// findTarget looks for the text the address points at, and marks it; it
// reports whether there's any.
func (z *Zero) findTarget() bool {
	t := &z.target
	ds := textDirectives(t.directive)
	t.directive = ""
	if len(ds) == 0 || z.cur == nil || z.cur.dom == nil {
		return false
	}
	p := readText(z.cur.dom.Root)
	var found []*dom.Range
	for _, d := range ds {
		if a, b, ok := p.match(d); ok {
			from, to := p.at[a], p.at[b-1]
			found = append(found, &dom.Range{SC: from.n, SO: from.off, EC: to.n, EO: to.end})
		}
	}
	if found == nil {
		return false
	}
	t.ranges = found
	t.gen++
	r := found[0]
	z.setTarget(commonElement(r.SC.ParentElement(), r.EC.ParentElement()))
	return true
}

// openFor opens what r is hidden in: a closed <details>, what's hidden
// till it's found. It reports whether it did.
func (z *Zero) openFor(r *dom.Range) (did bool) {
	e := z.scriptsOn()
	for x := r.SC; x != nil; x = dom.FlatParent(x) {
		if x.Type != dom.ElementNode || x.Namespace != "" {
			continue
		}
		if strings.EqualFold(x.Attr("hidden"), "until-found") {
			did = true
			if e == nil {
				x.RemoveAttr("hidden")
				continue
			}
			e.post(func() {
				e.fire(x, &jsEvent{typ: "beforematch", kind: "Event", bubbles: true, trusted: true})
				x.RemoveAttr("hidden")
			})
		}
		if x.Is(atom.Details) && !x.HasAttr("open") {
			if s := x.Find(func(k *dom.Node) bool { return k.Is(atom.Summary) }); s != nil && s.Parent == x && flatIn(s, r.SC) {
				continue
			}
			did = true
			if e == nil {
				x.SetAttr("open", "")
				continue
			}
			e.post(func() { x.SetAttr("open", "") })
		}
	}
	return did
}

// flatIn says whether x is n, or in it as it's shown.
func flatIn(n, x *dom.Node) bool {
	for ; x != nil; x = dom.FlatParent(x) {
		if x == n {
			return true
		}
	}
	return false
}

// arrive puts the page, just laid out, where show says n is to be seen;
// Tab goes on from there.
func (z *Zero) arrive(n *dom.Node, show func(at [2]float32) ([2]float32, [4]float32, bool), aim layout.Aim) bool {
	at := [2]float32{z.scrollX, z.scrollY}
	to, area, ok := show(at)
	if !ok {
		return false
	}
	z.target.from = n
	z.page.Scroll = z.scrolls
	z.scrollX, z.scrollY = max(-z.page.Left, min(to[0], z.maxX())), to[1]
	z.fromRight = z.maxX() - z.scrollX
	if z.host != nil {
		to = [2]float32{z.scrollX, z.scrollY}
		z.post(func() { z.frameToShow(to, area, aim) }) // (it may be laying us out)
	}
	return true
}

// goFocus gives the focus to n, gone to by its fragment, if it takes it,
// and has Tab go on from there.
func (z *Zero) goFocus(n *dom.Node) {
	z.target.from = n
	if ok, _ := focusable(n); ok {
		z.scriptFocus(n)
	} else {
		z.setFocus(nil, false)
	}
}

// tabFrom is the place in the tab order (-1: before it all) after which
// Tab goes on, with nothing focused; back: what Shift+Tab goes back from.
func (z *Zero) tabFrom(order []*dom.Node, back bool) int {
	from := z.target.from
	if from == nil || !from.Connected() {
		if back {
			return len(order)
		}
		return -1
	}
	for i, n := range order {
		if dom.IsCarousel(n) {
			n = n.Pseudo.Of
		}
		if from.Precedes(n) {
			if back {
				return i
			}
			return i - 1
		}
	}
	if back {
		return len(order)
	}
	return len(order) - 1
}

// mayPointAtText says whether an address gone to from from (nil: by the
// user, not a page) may be of text in the page there, u, which the page
// it's gone from could learn of by what it does: not one its opener can
// watch, or in another site's page.
func (z *Zero) mayPointAtText(u, from *url.URL, user bool) bool {
	switch {
	case from == nil:
		return true
	case !user && !z.target.may:
		return false
	case sameOrigin(u, from):
		return true
	}
	return z.host == nil && len(z.groupTops()) == 1
}

// placeTarget scrolls to the text the address points at, once the page
// has come and is laid out; it reports whether there's any.
func (z *Zero) placeTarget() bool {
	t := &z.target
	if t.show == nil && t.directive != "" {
		may := t.may
		t.may = false
		if !may {
			t.directive = ""
			return false
		}
		if !z.findTarget() {
			return false
		}
		t.show = t.ranges[0]
		if z.openFor(t.show) {
			z.restyled()
			return true // (when it's laid out open)
		}
	}
	if t.show == nil {
		return false
	}
	r := t.show
	to := r.EO
	if r.EC != r.SC {
		to = 1 << 30
	}
	mid := layout.Aim{Block: "center", Inline: "center"}
	ok := z.arrive(r.SC, func(at [2]float32) ([2]float32, [4]float32, bool) {
		return z.page.TextIntoView(r.SC, r.SO, to, mid, at)
	}, mid)
	if ok || !t.show.SC.Connected() {
		t.show = nil
	}
	return true
}

// goToFragment goes to a fragment of the page shown, or the text a
// fragment directive points at.
func (z *Zero) goToFragment(id, directive string) {
	t := &z.target
	t.frag, t.directive, t.show = id, "", nil
	if t.ranges != nil {
		t.ranges = nil
		t.gen++
		z.restyled()
	}
	if directive != "" && (t.may || z.activated()) {
		t.directive, t.may = directive, true
	}
	if z.cur == nil || z.page == nil || z.cur.partial || z.cur.coming.Load() {
		n := fragmentElement(z.cur, id)
		z.setTarget(n)
		z.pending = id // (as it comes)
		z.scrollToID(id)
		if n != nil {
			z.goFocus(n)
		}
		return
	}
	if t.directive != "" {
		z.scriptLayout()
		if z.page != nil && t.directive != "" {
			z.setFocus(nil, false)
			if z.placeTarget() {
				z.scrolled()
				z.restyled()
				return
			}
		} else if t.ranges != nil { // (laying it out did it)
			z.restyled()
			return
		}
	}
	n := fragmentElement(z.cur, id)
	z.setTarget(n)
	z.restyled()
	z.scrollToID(id)
	if n != nil {
		z.goFocus(n)
	}
}

// backToFragment marks what the address points at, for one gone back to
// in the page shown.
func (z *Zero) backToFragment(id, directive string) {
	t := &z.target
	t.frag, t.directive, t.show, t.ranges = id, directive, nil, nil
	t.gen++
	if directive == "" || !z.findTarget() {
		z.setTarget(fragmentElement(z.cur, id))
	}
	z.restyled()
}
