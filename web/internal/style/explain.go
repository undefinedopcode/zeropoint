package style

import (
	"net/url"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// What styles an element, for devtools: the rules that match it and
// which of their declarations count.

// Explained is a rule that matches an element (or its style attribute, or
// what its attributes say), with its declarations.
type Explained struct {
	Selector string // the selector that matched ("": the element's own)
	Kind     string // "rule", "style" (its style attribute), "attributes" or "hidden" (by a filter list)
	Origin   Origin
	Source   string   // the sheet's URL (the page's, for a <style>)
	Under    []string // the @media, @layer and @container it's in
	Decls    []ExplainedDecl
}

// ExplainedDecl is one of its declarations.
type ExplainedDecl struct {
	Name, Value string
	Important   bool
	Over        bool // another declaration has all it sets
	Inherits    bool // it's (partly) of a property that's inherited
	Refused     bool // the engine doesn't know the property, or its value
}

// Explain is what styles n (or its pseudo-element pseudo), what wins
// first.
func (st *Styler) Explain(n *dom.Node, pseudo string) []Explained {
	rules := map[*decl]*rule{}
	st.onRule = func(r *rule) {
		k := &r.decls[0]
		if have := rules[k]; have == nil || have.sel.Spec.Less(r.sel.Spec) {
			rules[k] = r
		}
	}
	es := slices.Clone(st.matched(n, pseudo))
	st.onRule = nil
	wins := map[string]int{}
	sets := make([][]string, len(es))
	for i, e := range es {
		names := []string{e.d.name}
		if !strings.HasPrefix(e.d.name, "--") {
			if e.d.ltr != nil {
				names = names[:0]
				for _, l := range e.d.ltr {
					names = append(names, l.name)
				}
			} else if l := longhandsOf(e.d.name, "ltr"); len(l) > 0 {
				names = l
			}
		}
		sets[i] = names
		for _, p := range names {
			wins[p] = i
		}
	}
	type key struct {
		rule   *decl
		inline bool
		hidden bool
	}
	at := map[key]int{}
	var out []Explained
	seen := map[*decl]map[string]int{} // a selector list's rule comes once for each that matches
	for i := len(es) - 1; i >= 0; i-- {
		e := es[i]
		k := key{rule: e.rule, inline: e.inline, hidden: e.origin == User && e.rule == nil}
		j, ok := at[k]
		if !ok {
			x := Explained{Kind: "attributes", Origin: e.origin}
			switch r := rules[e.rule]; {
			case r != nil:
				x.Kind, x.Selector = "rule", r.sel.String()
				if r.base != nil {
					x.Source = r.base.String()
				}
				for _, m := range r.media {
					x.Under = append(x.Under, "@media "+m.String())
				}
				if r.layer >= 0 && r.layer < len(st.layers) {
					x.Under = append(x.Under, "@layer "+st.layers[r.layer])
				}
				if r.container != nil {
					x.Under = append(x.Under, "@container")
				}
				if r.scope != nil {
					x.Under = append(x.Under, "@scope")
				}
				if r.starting {
					x.Under = append(x.Under, "@starting-style")
				}
			case e.inline:
				x.Kind = "style"
			case k.hidden:
				x.Kind = "hidden"
			}
			j = len(out)
			at[k] = j
			out = append(out, x)
		}
		d := ExplainedDecl{Name: e.d.name, Value: strings.TrimSpace(css.Serialize(e.d.value)), Important: e.d.important, Over: true}
		for _, p := range sets[i] {
			if wins[p] == i {
				d.Over = false
			}
			if pr := props[p]; pr != nil && pr.inherited {
				d.Inherits = true
			}
		}
		if strings.HasPrefix(d.Name, "--") {
			d.Inherits = true
		}
		if e.rule != nil {
			id := d.Name + ":" + d.Value
			if seen[e.rule] == nil {
				seen[e.rule] = map[string]int{}
			}
			if at, again := seen[e.rule][id]; again {
				if !d.Over {
					out[j].Decls[at].Over = false
				}
				continue
			}
			seen[e.rule][id] = len(out[j].Decls)
		}
		out[j].Decls = append(out[j].Decls, d)
	}
	for i := range out {
		slices.Reverse(out[i].Decls) // (as they're written)
	}
	refused := func(x *Explained, ds []css.Decl) {
		for _, d := range ds {
			if len(st.prepare([]css.Decl{d})) == 0 {
				x.Decls = append(x.Decls, ExplainedDecl{Name: d.Name, Value: strings.TrimSpace(css.Serialize(d.Value)), Important: d.Important, Refused: true})
			}
		}
	}
	for k, j := range at {
		if r := rules[k.rule]; r != nil && r.said != nil && r.origin == Author {
			refused(&out[j], r.said.Decls)
		} else if k.inline {
			refused(&out[j], css.ParseDecls(n.InlineStyle()))
		}
	}
	for _, x := range st.idle {
		if x.tree != dom.ShadowRootOf(n) || !st.mediaMatch(&rule{media: x.said.Media}) {
			continue
		}
		for _, sel := range x.said.Selectors {
			if sel.Pseudo == pseudo && sel.Matches(n) {
				r := Explained{Kind: "rule", Selector: sel.String(), Origin: Author}
				if x.base != nil {
					r.Source = x.base.String()
				}
				for _, m := range x.said.Media {
					r.Under = append(r.Under, "@media "+m.String())
				}
				refused(&r, x.said.Decls)
				out = append(out, r)
				break
			}
		}
	}
	return out
}

// idleRule is a rule with no declarations the engine knows.
type idleRule struct {
	said *css.StyleRule
	base *url.URL
	tree *dom.Node
}

// RefusedDecl is a declaration the engine doesn't take, how many of the
// page's rules have it, and some of those ("selector  sheet").
type RefusedDecl struct {
	Decl  string   `json:"decl"`
	Count int      `json:"count"`
	Where []string `json:"where,omitempty"`
}

// Refused are the declarations in the page's sheets that the engine
// doesn't take, the most frequent first: but for those meant for other
// browsers (-moz-, -ms- and such, and the old hacks for IE).
func (st *Styler) Refused() []RefusedDecl {
	var out []RefusedDecl
	at, seen := map[string]int{}, map[*css.StyleRule]bool{}
	add := func(sr *css.StyleRule, base *url.URL) {
		if sr == nil || seen[sr] {
			return
		}
		seen[sr] = true
		for _, d := range sr.Decls {
			v := strings.TrimSpace(css.Serialize(d.Value))
			if othersDecl(d.Name, v) || len(st.prepare([]css.Decl{d})) > 0 {
				continue
			}
			s := d.Name + ": " + v
			i, ok := at[s]
			if !ok {
				i = len(out)
				at[s] = i
				out = append(out, RefusedDecl{Decl: s})
			}
			out[i].Count++
			if len(out[i].Where) < 3 && len(sr.Selectors) > 0 {
				w := sr.Selectors[0].String()
				if base != nil {
					w += "  " + base.String()
				}
				out[i].Where = append(out[i].Where, w)
			}
		}
	}
	for _, r := range st.rules {
		if r.origin == Author {
			add(r.said, r.base)
		}
	}
	for _, r := range st.idle {
		add(r.said, r.base)
	}
	slices.SortStableFunc(out, func(a, b RefusedDecl) int { return b.Count - a.Count })
	return out
}

// othersDecl says whether a declaration is for another engine alone.
func othersDecl(name, value string) bool {
	for _, p := range []string{"-moz-", "-ms-", "-o-", "-khtml-", "mso-", "-webkit-box-flex-wrap", "-webkit-overflow-scrolling", "-webkit-list-item"} {
		if strings.HasPrefix(name, p) || strings.Contains(value, p) {
			return true
		}
	}
	return strings.ContainsAny(name, "*_") || strings.Contains(value, "progid:") || strings.HasPrefix(value, "alpha(opacity") || strings.HasSuffix(value, "\\9") || strings.Contains(value, "expression(")
}
