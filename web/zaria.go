package web

// What a page's elements are to assistive technology: their roles (ARIA's,
// and HTML's by HTML-AAM) and names (accname), as Chrome computes them.
// ztree in zariatree.go gives the window's screen reader the whole page by
// these.

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// ariaRoles are the roles an element's role attribute can give it, and what
// each is called ("": itself). Abstract ones aren't for pages.
var ariaRoles = func() map[string]string {
	m := map[string]string{"img": "image", "presentation": "none", "directory": "list"}
	for _, r := range strings.Fields(`alert alertdialog application article banner blockquote button caption cell checkbox
		code columnheader combobox complementary contentinfo definition deletion dialog document emphasis feed figure form
		generic grid gridcell group heading image insertion link list listbox listitem log main mark marquee math menu menubar
		menuitem menuitemcheckbox menuitemradio meter navigation none note option paragraph progressbar radio radiogroup
		region row rowgroup rowheader scrollbar search searchbox sectionfooter sectionheader separator slider spinbutton
		status strong subscript suggestion superscript switch tab table tablist tabpanel term textbox time timer toolbar
		tooltip tree treegrid treeitem`) {
		m[r] = r
	}
	return m
}()

func roleSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, r := range strings.Fields(s) {
		m[r] = true
	}
	return m
}

var (
	// named by what's in them, if by nothing else.
	contentNamed = roleSet(`button cell checkbox columnheader gridcell heading link menuitem menuitemcheckbox menuitemradio
		option radio row rowheader switch tab term tooltip treeitem`)
	// a title isn't these's name, only more about them.
	titleless = roleSet(`caption code deletion emphasis generic insertion mark none paragraph strong subscript superscript time`)
	// aria attributes any element may have: one of them, and an element
	// can't be made out to be nothing (role=none).
	globalAria = strings.Fields(`atomic braillelabel brailleroledescription busy controls current describedby description
		details dropeffect flowto grabbed keyshortcuts label labelledby live owns relevant roledescription`)
)

// ariaTree works out roles and names in one page, as it's laid out now.
// (The page's thread.)
type ariaTree struct {
	z     *Zero
	made  map[*dom.Node][2]*layout.Box // the ::before and ::after of what has them
	marks map[*dom.Node]*layout.Box    // list items' markers
	roles map[*dom.Node]string
	hid   map[*dom.Node]bool
	owner map[*dom.Node]*dom.Node // what aria-owns moves, by what it's moved
}

// newAria brings the page up to date, and looks at it.
func (z *Zero) newAria() *ariaTree {
	z.scriptLayout()
	t := &ariaTree{z: z, made: map[*dom.Node][2]*layout.Box{}, marks: map[*dom.Node]*layout.Box{}, roles: map[*dom.Node]string{}, hid: map[*dom.Node]bool{}}
	if z.page != nil && z.page.Root != nil {
		t.findMade(z.page.Root)
	}
	if z.cur != nil {
		z.cur.dom.Root.WalkShadow(func(n *dom.Node) bool {
			if n.Type != dom.ElementNode {
				return true
			}
			for _, x := range ariaRefs(n, "owns") {
				if t.owner[x] == nil && x != n && !x.Contains(n) && !kept(n) && drawnIn(x) {
					if t.owner == nil {
						t.owner = map[*dom.Node]*dom.Node{}
					}
					t.owner[x] = n
				}
			}
			return true
		})
	}
	return t
}

// kept says whether n is kept from assistive technology, or not drawn.
func kept(n *dom.Node) bool {
	for x := n; x != nil && x.Type == dom.ElementNode; x = dom.FlatParent(x) {
		if gone(x) {
			return true
		}
	}
	return false
}

// drawnIn says whether what x is in is drawn (x itself may not be).
func drawnIn(x *dom.Node) bool {
	for p := dom.FlatParentElement(x); p != nil; p = dom.FlatParentElement(p) {
		if c := style.Of(p); c == nil || c.Display.Kind == style.DisplayNone {
			return false
		}
	}
	return true
}

func (t *ariaTree) findMade(b *layout.Box) {
	if b.Node != nil && b.Pseudo == "marker" {
		if t.marks[b.Node] == nil {
			t.marks[b.Node] = b
		}
		return
	}
	if b.Node != nil && (b.Pseudo == "before" || b.Pseudo == "after") {
		p, i := t.made[b.Node], 0
		if b.Pseudo == "after" {
			i = 1
		}
		if p[i] == nil {
			p[i] = b
			t.made[b.Node] = p
		}
		return
	}
	for _, k := range b.Children {
		t.findMade(k)
	}
}

// aria is n's aria-name: said by its attribute, or its ElementInternals.
func ariaAttr(n *dom.Node, name string) string {
	if n.HasAttr("aria-" + name) {
		return n.Attr("aria-" + name)
	}
	return n.AriaDefault(name)
}

func ariaTrue(n *dom.Node, name string) bool { return strings.EqualFold(ariaAttr(n, name), "true") }

// refs are the elements n's aria-name names.
func ariaRefs(n *dom.Node, name string) []*dom.Node {
	if n.HasAttr("aria-"+name) || n.AriaElements(name) != nil {
		if xs := n.AriaElements(name); xs != nil && n.Attr("aria-"+name) == "" {
			out := make([]*dom.Node, 0, len(xs))
			for _, x := range xs {
				if x = x.RefTarget(); x != nil {
					out = append(out, x)
				}
			}
			return out
		}
		var out []*dom.Node
		for _, id := range dom.ASCIIFields(n.Attr("aria-" + name)) {
			if x := byIDNear(n, id); x != nil {
				out = append(out, x)
			}
		}
		return out
	}
	return n.AriaElements("=" + name)
}

// byIDNear is the element with an id in n's own tree.
func byIDNear(n *dom.Node, id string) *dom.Node {
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	return root.Find(func(x *dom.Node) bool { return x.Type == dom.ElementNode && x.ID() == id }).RefTarget()
}

// gone says whether x itself isn't rendered or is kept from assistive
// technology (what's in it can be otherwise only by visibility).
func gone(x *dom.Node) bool {
	if x.Type != dom.ElementNode {
		return false
	}
	if ariaTrue(x, "hidden") && !x.Is(atom.Body) && !x.Is(atom.Html) {
		return true
	}
	if x.Is(atom.Area) || x.Is(atom.Option) || x.Is(atom.Optgroup) {
		return x.HasAttr("hidden") // (drawn by their image, or list)
	}
	c := style.Of(x)
	return c == nil || c.Display.Kind == style.DisplayNone
}

func unseen(x *dom.Node) bool {
	c := style.Of(x)
	return c != nil && c.Visibility != "visible" && c.Visibility != ""
}

// hidden says whether n isn't there for assistive technology.
func (t *ariaTree) hidden(n *dom.Node) bool {
	if n.Is(atom.Area) {
		im := n.AreaImage()
		return gone(n) || im == nil || t.hidden(im)
	}
	return unseen(n) || t.within(n)
}

// within is hidden, but for visibility (which is each element's own).
func (t *ariaTree) within(n *dom.Node) bool {
	if h, ok := t.hid[n]; ok {
		return h
	}
	h := gone(n) || n.HasAttr("inert")
	if o := t.owner[n]; !h && o != nil {
		h = t.within(o)
	} else if p := dom.FlatParent(n); !h && p != nil {
		h = t.within(p) || p.Type == dom.ElementNode && skipsIn(p)
	} else if !h && p == nil && n.Type == dom.ElementNode && n.Parent != nil && n.Parent.Type != dom.DocumentNode {
		h = true // (in no slot)
	}
	t.hid[n] = h
	return h
}

// skipsIn says whether what's in n isn't rendered (content-visibility).
func skipsIn(n *dom.Node) bool {
	c := style.Of(n)
	return c != nil && c.ContentVisibility == "hidden" && c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayContents
}

// --------------------------------------------------------------- roles --

// role is what n is: "none" if it's nothing, or not there.
func (t *ariaTree) role(n *dom.Node) string {
	if t.hidden(n) {
		return "none"
	}
	return t.roleOf(n)
}

// roleOf is n's role, wherever it is.
func (t *ariaTree) roleOf(n *dom.Node) string {
	if r, ok := t.roles[n]; ok {
		return r
	}
	t.roles[n] = "generic" // (if it comes to ask of itself)
	r := t.findRole(n)
	t.roles[n] = r
	return r
}

func (t *ariaTree) findRole(n *dom.Node) string {
	said := t.saidRole(n)
	if said == "none" && t.isSomething(n) {
		said = ""
	}
	if said != "" {
		return said
	}
	return t.native(n)
}

// saidRole is the first role n's role attribute has that's one ("": none).
func (t *ariaTree) saidRole(n *dom.Node) string {
	v := n.Attr("role")
	if !n.HasAttr("role") {
		v = n.AriaDefault("role")
	}
	for _, w := range dom.ASCIIFields(v) {
		r := ariaRoles[dom.LowerASCII(w)]
		if r == "" || (r == "region" || r == "form") && t.said(n) == "" {
			continue // (those two only with a name)
		}
		return r
	}
	return ""
}

// isSomething says whether n can't be nothing: it can have the focus, or
// has something said of it.
func (t *ariaTree) isSomething(n *dom.Node) bool {
	if ok, _ := focusable(n); ok {
		return true
	}
	for _, a := range globalAria {
		if v := strings.TrimSpace(n.Attr("aria-" + a)); v != "" {
			return true
		}
	}
	return false
}

// said is a name n's given by aria-labelledby, aria-label or title.
func (t *ariaTree) said(n *dom.Node) string {
	if s := t.labelledBy(n, map[*dom.Node]bool{}); s != "" {
		return s
	}
	if s := strings.TrimSpace(ariaAttr(n, "label")); s != "" {
		return s
	}
	return strings.TrimSpace(n.Attr("title"))
}

// plain says whether what n is part of (a list, a table) is said to be
// nothing (role=none): then so is n.
func (t *ariaTree) plain(n *dom.Node, of ...atom.Atom) bool {
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		for _, a := range of {
			if p.Is(a) {
				return t.saidRole(p) == "none" && !t.isSomething(p)
			}
		}
	}
	return false
}

// sectioned says whether n is in one of HTML's sections (or main).
func (t *ariaTree) sectioned(n *dom.Node, main bool) bool {
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		switch {
		case p.Is(atom.Article), p.Is(atom.Aside), p.Is(atom.Nav), p.Is(atom.Section):
			return true
		case main && p.Is(atom.Main):
			return true
		}
		switch t.saidRole(p) {
		case "article", "complementary", "navigation", "region":
			return true
		case "main":
			if main {
				return true
			}
		}
	}
	return false
}

var nativeRoles = map[string]string{
	"address": "group", "article": "article", "blockquote": "blockquote", "button": "button", "caption": "caption",
	"code": "code", "datalist": "listbox", "dd": "definition", "del": "deletion", "details": "group", "dfn": "term",
	"dialog": "dialog", "dir": "list", "dt": "term", "em": "emphasis", "fieldset": "group", "figure": "figure",
	"h1": "heading", "h2": "heading", "h3": "heading", "h4": "heading", "h5": "heading", "h6": "heading", "hgroup": "group",
	"hr": "separator", "ins": "insertion", "main": "main", "mark": "mark", "math": "math", "menu": "list", "meter": "meter",
	"nav": "navigation", "ol": "list", "optgroup": "group", "option": "option", "output": "status", "p": "paragraph",
	"progress": "progressbar", "s": "deletion", "search": "search", "strong": "strong", "sub": "subscript",
	"sup": "superscript", "textarea": "textbox", "tfoot": "rowgroup", "thead": "rowgroup", "time": "time", "ul": "list",
	// (nothing by themselves)
	"b": "none", "bdi": "none", "bdo": "none", "body": "none", "br": "none", "cite": "none", "data": "none", "html": "document",
	"i": "none", "kbd": "none", "q": "none", "rp": "none", "rt": "none", "samp": "none", "small": "none", "span": "none",
	"tbody": "none", "u": "none", "var": "none", "wbr": "none", "label": "none", "picture": "none", "source": "none",
}

// native is what n is by its element.
func (t *ariaTree) native(n *dom.Node) string {
	switch n.Namespace {
	case "":
	case "svg":
		switch {
		case n.Tag == "svg":
			return "image"
		case n.IsLink():
			return "link"
		case t.svgTitle(n) != "" || t.said(n) != "":
			if n.Tag == "g" {
				return "group"
			}
			return "image"
		}
		return "none"
	case "math":
		if n.Tag == "math" {
			return "math"
		}
		return "none"
	}
	switch n.Atom {
	case atom.A:
		if n.HasAttr("href") {
			return "link"
		}
		return "none"
	case atom.Area:
		if n.HasAttr("href") {
			return "link"
		}
		return "none"
	case atom.Aside:
		if t.sectioned(n, false) && !n.HasAttr("title") && t.said(n) == "" {
			return "generic"
		}
		return "complementary"
	case atom.Footer, atom.Header:
		in, top := "sectionfooter", "contentinfo"
		if n.Is(atom.Header) {
			in, top = "sectionheader", "banner"
		}
		if t.sectioned(n, true) {
			return in
		}
		return top
	case atom.Section:
		if n.HasAttr("title") || t.said(n) != "" {
			return "region"
		}
		return "generic"
	case atom.Form:
		if n.HasAttr("title") || t.said(n) != "" {
			return "form"
		}
		return "generic"
	case atom.Img:
		if alt, ok := attrValue(n, "alt"); ok && alt == "" && !n.HasAttr("aria-label") && t.said(n) == "" {
			return "none" // (it's decoration)
		}
		return "image"
	case atom.Input:
		return inputRole(n)
	case atom.Select:
		if selectSize(n) > 1 || n.HasAttr("multiple") {
			return "listbox"
		}
		return "combobox"
	case atom.Li:
		if t.plain(n, atom.Ul, atom.Ol, atom.Menu, atom.Dir) {
			return "none"
		}
		return "listitem"
	case atom.Summary:
		p := n.Parent
		if p != nil && p.Is(atom.Details) {
			if p.Find(func(x *dom.Node) bool { return x.Parent == p && x.Is(atom.Summary) }) == n {
				return "button"
			}
			return "none"
		}
		return "generic"
	case atom.Table:
		return "table"
	case atom.Thead, atom.Tfoot:
		if t.plain(n, atom.Table) {
			return "none"
		}
		return "rowgroup"
	case atom.Tr:
		if t.plain(n, atom.Table) {
			return "none"
		}
		return "row"
	case atom.Td:
		if t.plain(n, atom.Table) {
			return "generic"
		}
		switch r := t.tableRole(n); r {
		case "grid", "treegrid":
			return "gridcell"
		}
		return "cell"
	case atom.Th:
		if t.plain(n, atom.Table) {
			return "generic"
		}
		return headerRole(n)
	case atom.Video:
		return "video"
	case atom.Audio:
		return "audio"
	case atom.Iframe, atom.Frame:
		return "iframe"
	case atom.Canvas:
		return "canvas"
	}
	if r := nativeRoles[n.Tag]; r != "" {
		return r
	}
	if popped := n.HasAttr("autofocus") || n.HasAttr("draggable") || n.HasAttr("popover"); popped && n.Is(atom.Div) && !n.HasAttr("role") {
		return "group"
	}
	return "generic"
}

// tableRole is the role of the table n's in.
func (t *ariaTree) tableRole(n *dom.Node) string {
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		if p.Is(atom.Table) {
			return t.roleOf(p)
		}
	}
	return ""
}

func inputRole(n *dom.Node) string {
	listed := n.HasAttr("list")
	switch inputType(n) {
	case "button", "submit", "reset", "image", "file", "color":
		if inputType(n) == "color" {
			return "button" // (a well, which opens a picker)
		}
		return "button"
	case "checkbox":
		return "checkbox"
	case "radio":
		return "radio"
	case "range":
		return "slider"
	case "number":
		return "spinbutton"
	case "search":
		if listed {
			return "combobox"
		}
		return "searchbox"
	case "hidden":
		return "none"
	}
	if listed {
		return "combobox"
	}
	return "textbox"
}

func selectSize(n *dom.Node) int {
	v, _ := style.HTMLInteger(n.Attr("size"))
	return v
}

// headerRole is a <th>'s: of a column, or a row. One in the first row, or
// among only others, heads a column.
func headerRole(n *dom.Node) string {
	switch strings.ToLower(n.Attr("scope")) {
	case "row", "rowgroup":
		return "rowheader"
	case "col", "colgroup":
		return "columnheader"
	}
	tr := n.Parent
	if tr == nil || !tr.Is(atom.Tr) {
		return "columnheader"
	}
	if tr.Parent != nil && tr.Parent.Is(atom.Thead) {
		return "columnheader"
	}
	for c := tr.FirstChild; c != nil; c = c.Next {
		if c.Is(atom.Td) {
			return "rowheader"
		}
	}
	return "columnheader"
}

// --------------------------------------------------------------- names --

// naming is how text's being gathered for a name.
type naming struct {
	seen map[*dom.Node]bool
	all  bool // what's hidden too (it's in something hidden that's named)
	refs bool // by aria-labelledby: another isn't followed
	in   bool // it's part of another's name: a field gives what it holds
}

// name is what n is called.
func (t *ariaTree) name(n *dom.Node) string {
	if t.hidden(n) {
		return ""
	}
	s, _ := t.nameFrom(n)
	return s
}

// nameFrom is n's name, and whether it came from its title (which isn't
// then more to say of it).
func (t *ariaTree) nameFrom(n *dom.Node) (name string, title bool) {
	seen := map[*dom.Node]bool{}
	if s := t.labelledBy(n, seen); s != "" {
		return s, false
	}
	if s := squash(ariaAttr(n, "label")); s != "" {
		return s, false
	}
	r := t.roleOf(n)
	if s, ok := t.nativeName(n, naming{seen: seen}); ok && s != "" || emptyAlt(n) {
		return s, false
	}
	if contentNamed[r] && (r != "row" || t.rowNamed(n)) && !n.Is(atom.Input) && !n.Is(atom.Select) && !n.Is(atom.Textarea) && !n.Is(atom.Img) {
		seen[n] = true
		if s := squash(t.contents(n, naming{seen: seen, in: true})); s != "" {
			return s, false
		}
	}
	if !titleless[r] || n.Is(atom.Abbr) || n.Is(atom.Ruby) || n.Is(atom.Dl) {
		if s := squash(n.Attr("title")); s != "" {
			return s, true
		}
	}
	if s := lateName(n); s != "" {
		return s, false
	}
	return "", false
}

// emptyAlt says whether n is a picture said to be nothing (alt="").
func emptyAlt(n *dom.Node) bool {
	alt, ok := attrValue(n, "alt")
	return ok && alt == "" && (n.Is(atom.Img) || n.Is(atom.Area))
}

// rowNamed says whether row n is one that's picked, and so is named by
// what's in it: a grid's.
func (t *ariaTree) rowNamed(n *dom.Node) bool {
	if ok, _ := focusable(n); ok {
		return true
	}
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		switch t.roleOf(p) {
		case "grid", "treegrid":
			return true
		case "table":
			return false
		}
	}
	return false
}

// lateName is a field's name with nothing better: what shows in it empty,
// or what a button says by itself.
func lateName(n *dom.Node) string {
	if n.Is(atom.Input) {
		switch inputType(n) {
		case "submit", "image":
			return "Submit"
		case "reset":
			return "Reset"
		case "file":
			return "Choose file"
		case "text", "search", "tel", "url", "email", "password", "number":
			if s := squash(n.Attr("placeholder")); s != "" {
				return s
			}
		}
	}
	if n.Is(atom.Textarea) {
		if s := squash(n.Attr("placeholder")); s != "" {
			return s
		}
	}
	return squash(ariaAttr(n, "placeholder"))
}

// labelledBy is what the elements n's aria-labelledby names say.
func (t *ariaTree) labelledBy(n *dom.Node, seen map[*dom.Node]bool) string {
	xs := ariaRefs(n, "labelledby")
	if xs == nil {
		xs = ariaRefs(n, "labeledby") // (misspelt so: Chrome has it too)
	}
	var out []string
	for _, x := range xs {
		c := naming{seen: seen, refs: true, all: t.hidden(x)}
		if x == n {
			delete(seen, x) // (it names itself, as "Delete" and what)
		}
		if s := squash(t.textOf(x, c)); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " ")
}

// textOf is what x adds to a name it's part of.
func (t *ariaTree) textOf(x *dom.Node, c naming) string {
	if c.seen[x] {
		return ""
	}
	c.seen[x] = true
	if dom.IsSlot(x) {
		return t.contents(x, c) // (it isn't anything itself)
	}
	if !c.refs {
		if s := t.labelledBy(x, c.seen); s != "" {
			return s
		}
	}
	r := t.roleOf(x)
	if c.in {
		if s, ok := t.holds(x, r, c); ok {
			return s
		}
	}
	if s := squash(ariaAttr(x, "label")); s != "" {
		return s
	}
	c.in = true
	if s, ok := t.nativeName(x, c); ok && s != "" {
		return s
	}
	if x.Is(atom.Input) || x.Is(atom.Img) || x.Is(atom.Textarea) || x.Is(atom.Select) {
		if s := squash(x.Attr("title")); s != "" {
			return s
		}
		return lateName(x)
	}
	s := t.contents(x, c)
	if squash(s) == "" && (!titleless[r] || r == "none" || r == "generic") {
		if title := squash(x.Attr("title")); title != "" {
			return title
		}
	}
	return s
}

// holds is what field x (of role r) holds: what it adds to a name it's in
// the middle of. ok is false if x isn't one that does.
func (t *ariaTree) holds(x *dom.Node, r string, c naming) (string, bool) {
	switch r {
	case "textbox", "searchbox":
		if x.Is(atom.Input) || x.Is(atom.Textarea) {
			return t.value(x), true
		}
		return t.contents(x, c), true
	case "combobox", "listbox":
		if x.Is(atom.Select) {
			var out []string
			for _, o := range options(x) {
				if dom.Selected(o) {
					out = append(out, optionLabel(o))
				}
			}
			return strings.Join(out, " "), true
		}
		if x.Is(atom.Input) {
			return t.value(x), true
		}
		var out []string
		x.Walk(func(o *dom.Node) bool {
			if o != x && o.Type == dom.ElementNode && t.roleOf(o) == "option" && ariaTrue(o, "selected") {
				out = append(out, squash(t.contents(o, c)))
			}
			return true
		})
		if len(out) == 0 && r == "combobox" {
			return t.contents(x, c), true
		}
		return strings.Join(out, " "), true
	case "slider", "spinbutton", "scrollbar", "progressbar", "meter":
		if s := ariaAttr(x, "valuetext"); s != "" {
			return s, true
		}
		if s := ariaAttr(x, "valuenow"); s != "" {
			return s, true
		}
		if x.Is(atom.Input) {
			return t.value(x), true
		}
		return "", r != "progressbar" && r != "meter"
	}
	return "", false
}

// value is what field n holds now.
func (t *ariaTree) value(n *dom.Node) string {
	if inputType(n) == "password" && n.Is(atom.Input) {
		return ""
	}
	if f := t.z.fieldAt(n); f != nil {
		return t.z.fieldText(f)
	}
	if n.Is(atom.Textarea) {
		return n.TextContent()
	}
	return n.Attr("value")
}

// nativeName is the name HTML has for n (its label, its caption); ok is
// false if it has no way to.
func (t *ariaTree) nativeName(n *dom.Node, c naming) (string, bool) {
	if n.Namespace == "svg" {
		if s := t.svgTitle(n); s != "" {
			return s, true
		}
		return "", false
	}
	if n.Namespace != "" {
		return "", false
	}
	if n.Is(atom.Input) {
		switch inputType(n) {
		case "button", "submit", "reset":
			if v := squash(n.Attr("value")); v != "" {
				if s := t.labels(n, c); s != "" {
					return s, true
				}
				return v, true
			}
		case "image":
			if s := t.labels(n, c); s != "" {
				return s, true
			}
			if s := squash(n.Attr("alt")); s != "" {
				return s, true
			}
			return squash(n.Attr("value")), true
		case "hidden":
			return "", false
		}
	}
	if labelable(n) {
		if s := t.labels(n, c); s != "" || !n.Is(atom.Button) {
			return s, true
		}
		return "", false
	}
	switch n.Atom {
	case atom.Img, atom.Area:
		return squash(n.Attr("alt")), true
	case atom.Fieldset:
		return t.childName(n, atom.Legend, true, c), true
	case atom.Table:
		if s := t.childName(n, atom.Caption, false, c); s != "" {
			return s, true
		}
		return squash(n.Attr("summary")), true
	case atom.Optgroup:
		if s := squash(n.Attr("label")); s != "" {
			return s, true
		}
		return t.childName(n, atom.Legend, true, c), true
	case atom.Option:
		return squash(optionLabel(n)), true
	case atom.Html:
		if d := n.Doc(); d != nil {
			if x := n.Find(func(x *dom.Node) bool { return x.Is(atom.Title) }); x != nil {
				return squash(x.TextContent()), true
			}
		}
	}
	return "", false
}

// childName is what n's first child a says (first: whether it's shown or
// not; else the first that's shown).
func (t *ariaTree) childName(n *dom.Node, a atom.Atom, first bool, c naming) string {
	for x := n.FirstChild; x != nil; x = x.Next {
		if !x.Is(a) {
			continue
		}
		if !c.all && t.hidden(x) {
			if first {
				return ""
			}
			continue
		}
		return squash(t.textOf(x, c))
	}
	return ""
}

// labels are what n's <label>s say.
func (t *ariaTree) labels(n *dom.Node, c naming) string {
	c.seen[n] = true
	c.in = true
	var out []string
	for _, l := range labelsOf(n) {
		if !c.all && t.hidden(l) {
			continue
		}
		if s := squash(t.textOf(l, c)); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " ")
}

func (t *ariaTree) svgTitle(n *dom.Node) string {
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.IsSVG("title") {
			return squash(c.TextContent())
		}
	}
	return ""
}

// contents is the text in n for a name: its generated text, its text, and
// what's in it, those apart that are drawn apart.
func (t *ariaTree) contents(n *dom.Node, c naming) string {
	var b strings.Builder
	made := t.made[n]
	s, alt := madeText(made[0])
	if b.WriteString(s); alt {
		b.WriteByte(' ')
	}
	t.gather(&b, n, c)
	if s, alt = madeText(made[1]); alt {
		b.WriteByte(' ')
	}
	b.WriteString(s)
	return b.String()
}

func (t *ariaTree) gather(b *strings.Builder, n *dom.Node, c naming) {
	if skipsIn(n) && !c.all {
		return
	}
	moved := false // (what aria-owns brings comes last)
	add := func(x *dom.Node) {
		if o := t.owner[x]; o != nil && (o != n || !moved) {
			return // (it's there instead)
		}
		switch x.Type {
		case dom.TextNode:
			if !c.all && (unseen(n) || t.within(n)) {
				return
			}
			b.WriteString(t.transformed(x, n, b))
		case dom.ElementNode:
			if x.IsScript() || x.IsStyle() || x.Is(atom.Template) || x.Is(atom.Noscript) {
				return
			}
			if !c.all && (gone(x) || x.HasAttr("inert")) {
				return
			}
			if x.Is(atom.Br) {
				b.WriteByte('\n')
				return
			}
			s := ""
			if c.all || !unseen(x) {
				s = t.textOf(x, c)
			} else {
				s = t.contents(x, c) // (what's in it may show)
			}
			if apartIn(x) {
				b.WriteByte(' ')
				b.WriteString(s)
				b.WriteByte(' ')
			} else {
				b.WriteString(s)
			}
		}
	}
	dom.FlatChildren(n, add)
	moved = true
	for _, x := range ariaRefs(n, "owns") {
		if t.owner[x] == n {
			b.WriteByte(' ')
			add(x)
		}
	}
}

// transformed is text x, in n, as it's shown.
func (t *ariaTree) transformed(x, n *dom.Node, b *strings.Builder) string {
	c := style.Of(n)
	if c == nil || c.TextTransform == "none" || c.TextTransform == "" {
		return x.Data
	}
	before := ' '
	if s := b.String(); s != "" {
		before = rune(s[len(s)-1])
	}
	return transformText(x.Data, n, c.TextTransform, before)
}

// apartIn says whether x's text is apart from what's beside it.
func apartIn(x *dom.Node) bool {
	c := style.Of(x)
	if c == nil {
		return false
	}
	switch c.Display.Kind {
	case style.DisplayInline, style.DisplayContents, style.DisplayRuby, style.DisplayRubyText, style.DisplayNone:
		return false
	}
	return !x.Is(atom.Img)
}

// madeText is what generated box b says: its alternative text, if its
// content has any (which is apart from what's beside it).
func madeText(b *layout.Box) (s string, alt bool) {
	if b == nil || b.Style != nil && b.Style.Visibility != "visible" && b.Style.Visibility != "" {
		return "", false
	}
	if s = b.Alt; s != "" {
		return s, true
	}
	if b.Style == nil || b.Style.ContentAlt == "" {
		var sb strings.Builder
		var walk func(b *layout.Box)
		walk = func(b *layout.Box) {
			sb.WriteString(b.Text)
			for _, k := range b.Children {
				walk(k)
			}
		}
		walk(b)
		s = sb.String()
	}
	if b.Kind != layout.Inline {
		return " " + s + " ", false
	}
	return s, false
}

// squash is s with its white space as it shows: each run one space, none
// at the ends.
func squash(s string) string { return strings.Join(dom.ASCIIFields(s), " ") }

// ElementAria is what the page's element that script expression src gives
// is to assistive technology: its role and name. (For tests.)
func (z *Zero) ElementAria(src string) (role, name string, ok bool) {
	e := z.scriptsOn()
	if e == nil {
		return "", "", false
	}
	var n *dom.Node
	e.guard("aria", func() error {
		v, err := e.vm.RunScript("", src)
		if err == nil {
			n = e.nodeOf(v)
		}
		return err
	})
	if n == nil || n.Type != dom.ElementNode {
		return "", "", false
	}
	if o := e.envOf(n); o != nil && o.z != nil {
		z = o.z
	}
	t := z.newAria()
	return t.role(n), t.name(n), true
}
