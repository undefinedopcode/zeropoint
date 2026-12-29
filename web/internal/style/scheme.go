package style

import (
	"slices"
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// parseScheme reads a color-scheme value: normal, or the schemes, by name,
// with only at either end.
func parseScheme(v []css.Token) (string, bool) {
	var parts []string
	only := 0
	for _, t := range v {
		switch {
		case t.Kind == css.Whitespace:
			continue
		case t.Kind != css.Ident:
			return "", false
		}
		p := t.Value
		if l := strings.ToLower(p); l == "light" || l == "dark" || l == "only" || l == "normal" {
			p = l
		}
		if p == "only" {
			only++
		}
		parts = append(parts, p)
	}
	switch {
	case len(parts) == 0, only > 1, only == 1 && (len(parts) == 1 || parts[0] != "only" && parts[len(parts)-1] != "only"),
		len(parts) > 1 && slices.Contains(parts, "normal"):
		return "", false
	}
	return strings.Join(parts, " "), true
}

// PageScheme is the colour schemes doc says it's made for: its first <meta
// name=color-scheme> with a value that's one ("": it doesn't say).
func PageScheme(doc *dom.Document) string {
	if doc == nil || doc.Root == nil {
		return ""
	}
	scheme, found := "", false
	doc.Root.Walk(func(n *dom.Node) bool {
		if found {
			return false
		}
		if n.Is(atom.Meta) && n.Namespace == "" && strings.EqualFold(n.Attr("name"), "color-scheme") {
			scheme, found = parseScheme(css.Tokenize(n.Attr("content")))
		}
		return true
	})
	return scheme
}

// Scheme is what the document said (PageScheme) as st was made.
func (st *Styler) Scheme() string { return st.scheme }

// dark says whether color-scheme value s makes system colours dark, with
// the user's preference; a normal one is the page's.
func (st *Styler) dark(s string) bool {
	if s == "" || s == "normal" {
		s = st.scheme
	}
	return usedDark(s, st.env.Dark)
}
