package web

// The Sanitizer API's work on trees (zscript_sanitizer.js has Sanitizer
// and its configurations): markup parsed, what its sanitizer refuses
// taken out, and the rest put where it goes. It works on the engine's
// own tree, where a page's names for things (<input name=attributes>)
// have no say.

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// scriptSanitizer is the API's script.
//
//go:embed zscript_sanitizer.js
var scriptSanitizer string

// sanitizeName is an element's or attribute's name, as a sanitizer has it.
type sanitizeName struct{ ns, name string }

type nameSet map[sanitizeName]bool

func (s *nameSet) UnmarshalJSON(b []byte) error {
	var l [][2]string
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	*s = nameSet{}
	for _, x := range l {
		(*s)[sanitizeName{x[0], x[1]}] = true
	}
	return nil
}

// sanitizeConfig is a configuration (canonical, valid): each kind either
// lists what's kept, or (nil) Remove… what isn't.
type sanitizeConfig struct {
	Elements []struct {
		NS, Name          string
		Attrs, NoAttrs    nameSet
		HasAttrs, HasNone bool
	}
	KeepElements  bool
	Remove        nameSet
	Unwrap        nameSet
	Attrs         nameSet
	KeepAttrs     bool
	RemoveAttrs   nameSet
	PIs           []string
	KeepPIs       bool
	RemovePIs     []string
	Comments      bool
	Data          bool // data-* attributes, with KeepAttrs
	JavascriptURL bool

	elems map[sanitizeName]int
	// plain are templates that came out of an element unwrapped: no
	// shadow roots of what they're in now
	plain map[*dom.Node]bool
}

func parseSanitizeConfig(s string) *sanitizeConfig {
	c := &sanitizeConfig{}
	if json.Unmarshal([]byte(s), c) != nil {
		// (can't be; keep nothing)
		return &sanitizeConfig{KeepElements: true, KeepAttrs: true, KeepPIs: true}
	}
	c.elems = map[sanitizeName]int{}
	for i, e := range c.Elements {
		c.elems[sanitizeName{e.NS, e.Name}] = i
	}
	return c
}

// sanitize takes what c refuses out of n (just parsed: a template's
// content is still its children, and its shadow roots are templates).
func (e *scriptEnv) sanitize(n *dom.Node, c *sanitizeConfig) {
	gone := false
	for k := n.FirstChild; k != nil; {
		next := k.Next
		switch k.Type {
		case dom.CommentNode:
			if !c.Comments {
				n.RemoveChild(k)
				gone = true
			}
		case dom.ProcessingInstructionNode:
			if in := contains(c.PIs, k.Tag); c.KeepPIs && !in || !c.KeepPIs && contains(c.RemovePIs, k.Tag) {
				n.RemoveChild(k)
				gone = true
			}
		case dom.ElementNode:
			name := sanitizeName{k.NamespaceURI(), k.Tag}
			if c.Unwrap[name] {
				e.sanitize(k, c)
				for x := k.FirstChild; x != nil; x = k.FirstChild {
					k.RemoveChild(x)
					n.InsertBefore(x, k)
					if x.Is(atom.Template) && x.Namespace == "" {
						if c.plain == nil {
							c.plain = map[*dom.Node]bool{}
						}
						c.plain[x] = true
					}
				}
				n.RemoveChild(k)
				gone = true
				break
			}
			i, listed := c.elems[name]
			if c.KeepElements && !listed || !c.KeepElements && c.Remove[name] {
				n.RemoveChild(k)
				gone = true
				break
			}
			if !listed {
				i = -1
			}
			e.sanitizeAttrs(k, c, i)
			if r := k.Shadow(); r != nil {
				e.sanitize(r, c)
			}
			e.sanitize(k, c)
			if f := k.Content(); f != nil {
				e.sanitize(f, c)
			}
		}
		k = next
	}
	if !gone {
		return
	}
	// Text that what's gone was between is one, as if it had never been.
	for k := n.FirstChild; k != nil; k = k.Next {
		for k.Type == dom.TextNode && k.Next != nil && k.Next.Type == dom.TextNode {
			x := k.Next
			k.Data += x.Data
			n.RemoveChild(x)
		}
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func attrLocal(a *dom.Attr) string {
	if a.NS != "" {
		if _, l, ok := strings.Cut(a.Name, ":"); ok {
			return l
		}
	}
	return a.Name
}

func (e *scriptEnv) sanitizeAttrs(n *dom.Node, c *sanitizeConfig, i int) {
	for k := len(n.Attrs) - 1; k >= 0; k-- {
		a := &n.Attrs[k]
		name := sanitizeName{a.NS, attrLocal(a)}
		drop := false
		var own, none nameSet
		hasOwn := false
		if i >= 0 {
			own, none, hasOwn = c.Elements[i].Attrs, c.Elements[i].NoAttrs, c.Elements[i].HasAttrs
		}
		switch {
		case none[name]:
			drop = true
		case c.KeepAttrs:
			drop = !c.Attrs[name] && !own[name] && !(c.Data && a.NS == "" && strings.HasPrefix(name.name, "data-"))
		default:
			drop = hasOwn && !own[name] || c.RemoveAttrs[name]
		}
		if !drop && !c.JavascriptURL {
			drop = scriptNavigates(n, name, a.Value)
		}
		if drop {
			if name == (sanitizeName{"", "is"}) {
				n.DropIsValue()
			}
			n.RemoveAttrAt(k)
		}
	}
}

// scriptNavigates says whether an attribute of n's could navigate to a
// javascript: URL: it's one, or an SVG animation of what may be.
func scriptNavigates(n *dom.Node, a sanitizeName, value string) bool {
	plain := a.ns == ""
	href := a.name == "href" && (plain || a.ns == dom.NSXLink)
	switch n.Namespace {
	case "":
		switch {
		case !plain:
			return false
		case a.name == "href" && (n.Tag == "a" || n.Tag == "area" || n.Tag == "base"),
			a.name == "action" && n.Tag == "form",
			a.name == "formaction" && (n.Tag == "button" || n.Tag == "input"),
			a.name == "src" && (n.Tag == "iframe" || n.Tag == "frame"),
			a.name == "data" && n.Tag == "object":
			return javascriptURL(value)
		}
	case "svg":
		switch n.Tag {
		case "a":
			return href && javascriptURL(value)
		case "animate", "animateTransform", "set":
			return plain && strings.EqualFold(a.name, "attributeName") && hrefName(value)
		}
	case "math":
		return href && javascriptURL(value)
	}
	return false
}

// hrefName says whether s names an href, by whatever prefix.
func hrefName(s string) bool {
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[i+1:]
	}
	return s == "href"
}

// javascriptURL says whether a browser would parse s as a javascript:
// URL.
func javascriptURL(s string) bool {
	s = strings.TrimLeftFunc(s, func(r rune) bool { return r <= ' ' })
	s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
	return len(s) >= 11 && strings.EqualFold(s[:11], "javascript:")
}

// htmlInto parses markup and puts it in n ("set", "append", "prepend"),
// or by it ("before", "after", "replace"), without what conf (JSON, ""
// for none) refuses. Its scripts don't run unless run.
func (e *scriptEnv) htmlInto(n *dom.Node, where, markup, conf string, run bool) {
	if e.agent.ceOn {
		defer e.react()() // (custom elements hear of it once all of it's done)
	}
	d := e.docOf(n)
	at, _, ctx, name, _ := e.streamPlace(n, where)
	if name != "" && name != "NotSupportedError" {
		return
	}
	root := ctx
	if n.IsShadowRoot() || at.IsShadowRoot() {
		root = at
	}
	var f *dom.Node
	if conf != "" {
		f = d.SanitizedFragment(asElement(ctx), markup, root, e.keeping(conf))
	} else if strings.Contains(markup, "<?") && strings.Contains(dom.LowerASCII(markup), "shadowrootmode") {
		// (with shadow roots made as it goes: such isn't a patch)
		f = d.SanitizedFragment(asElement(ctx), markup, root, func(*dom.Node) (keep, unwrap bool) { return true, false })
	} else {
		f = d.ParseFragment(asElement(ctx), markup, root)
		d.Declarative(f, nil)
	}
	if !e.inTemplate(n) && !n.Is(atom.Template) {
		e.imgStart(f)
	}
	if run {
		f.Unstart(markup)
		e.envOf(n).trustWritten([]*dom.Node{f})
	}
	var kids []*dom.Node
	for k := f.FirstChild; k != nil; k = k.Next {
		kids = append(kids, k)
	}
	switch where {
	case "set":
		for at.FirstChild != nil {
			at.RemoveChild(at.FirstChild)
		}
		at.InsertBefore(f, nil)
	case "append":
		at.InsertBefore(f, nil)
	case "prepend":
		at.InsertBefore(f, at.FirstChild)
	case "before":
		at.InsertBefore(f, n)
	case "after":
		at.InsertBefore(f, n.Next)
	case "replace":
		next := n.Next
		at.RemoveChild(n)
		at.InsertBefore(f, next)
	}
	if run {
		for _, k := range kids {
			e.inserted(k)
		}
	} else {
		for _, k := range kids {
			k.WalkShadow(func(x *dom.Node) bool {
				if (x.Is(atom.Link) || x.IsStyle()) && x.Connected() {
					e.envOf(x).linkSheet(x)
				}
				return !x.Is(atom.Template)
			})
		}
	}
	if d == e.d.dom {
		for _, k := range kids {
			e.upgradeAll(k)
		}
	}
}

// keeping is what conf has go in as it's parsed.
func (e *scriptEnv) keeping(conf string) func(*dom.Node) (keep, unwrap bool) {
	c := parseSanitizeConfig(conf)
	return func(n *dom.Node) (bool, bool) { return e.keeps(n, c) }
}

// sanitizeDoc attaches the declarative shadow roots of a document just
// parsed, and takes what conf refuses out of it.
func (e *scriptEnv) sanitizeDoc(n *dom.Node, conf string) {
	if n == nil {
		return
	}
	var plain map[*dom.Node]bool
	if conf != "" {
		c := parseSanitizeConfig(conf)
		e.sanitize(n, c)
		plain = c.plain
	}
	e.docOf(n).Declarative(n, plain)
}
