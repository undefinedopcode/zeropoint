package css

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Scope is an @scope rule: its rules style what's in a scoping root (an
// element Start matches, or the sheet's own place) but not in a limit.
type Scope struct {
	Up *Scope // the @scope it's in
	// Start are the scoping roots' selectors (nil: none given), End the
	// limits'.
	Start, End []*Complex
	relative   bool // Start has :scope in it
}

// scopeSelf is what & is right in an @scope: :where(:scope).
var scopeSelf = []*Complex{{Compounds: []Compound{{Simple: []Simple{{Kind: SelPseudo, Name: "scope"}}}}}}

func isScopeSelf(cs []*Complex) bool { return len(cs) == 1 && cs[0] == scopeSelf[0] }

// usesScope says whether c has :scope in it.
func usesScope(c *Complex) bool {
	for i := range c.Compounds {
		for _, s := range c.Compounds[i].Simple {
			if s.Kind == SelPseudo && s.Name == "scope" {
				return true
			}
			for _, a := range s.Args {
				if usesScope(a) {
					return true
				}
			}
		}
	}
	return false
}

// parseScope reads @scope's prelude: [(start)] [to (end)].
func parseScope(ts []Token, parent []*Complex, up *Scope) (*Scope, bool) {
	s := &Scope{Up: up}
	ts = TrimWS(ts)
	if len(ts) > 0 && ts[0].Kind == LParen {
		in, next := Block(ts, 0)
		cs, err := parseList(TrimWS(in), false, &selEnv{parent: parent})
		if err != nil || len(cs) == 0 {
			return nil, false
		}
		for _, c := range cs {
			if c.Pseudo != "" {
				return nil, false
			}
		}
		s.Start = cs
		for _, c := range cs {
			s.relative = s.relative || usesScope(c)
		}
		ts = TrimWS(ts[next:])
	}
	if len(ts) > 0 && ts[0].IsIdent("to") {
		ts = TrimWS(ts[1:])
		if len(ts) == 0 || ts[0].Kind != LParen {
			return nil, false
		}
		in, next := Block(ts, 0)
		cs, err := parseList(TrimWS(in), true, &selEnv{parent: scopeSelf})
		if err != nil || len(cs) == 0 || slices.ContainsFunc(cs, func(c *Complex) bool { return c.Pseudo != "" }) {
			return nil, false
		}
		s.End = cs
		ts = TrimWS(ts[next:])
	}
	return s, len(ts) == 0
}

// Matches says whether c matches e in s, and how many generations up e's
// scoping root is (the nearest that will do). implicit is the scoping
// root of an @scope without a start (nil: the document's root).
func (s *Scope) Matches(c *Complex, e, implicit *dom.Node) (hops int, ok bool) {
	return s.roots(e, implicit, func(root *dom.Node) bool {
		return matchFrom(c, len(c.Compounds)-1, e, root, false)
	})
}

// roots finds e's nearest scoping root that f takes.
func (s *Scope) roots(e, implicit *dom.Node, f func(root *dom.Node) bool) (int, bool) {
	hops := 0
	host := false
	for r := e; r != nil; hops++ {
		if s.isRoot(r, implicit, host) && !s.limited(e, r) && f(r) {
			return hops, true
		}
		if host {
			break
		}
		if p := r.ParentElement(); p != nil {
			r = p
		} else if r.Parent != nil && r.Parent.IsShadowRoot() {
			r, host = r.Parent.Host(), true
		} else if implicit != nil && r.Parent == implicit && implicit.Type == dom.DocumentNode {
			r = implicit
		} else {
			break
		}
	}
	return 0, false
}

func (s *Scope) isRoot(r, implicit *dom.Node, host bool) bool {
	is := func(up *dom.Node) bool {
		if s.Start == nil {
			if implicit != nil {
				return r == implicit
			}
			return !host && r.Parent != nil && r.Parent.Type == dom.DocumentNode
		}
		if r.Type == dom.DocumentNode {
			return false
		}
		for _, c := range s.Start {
			if matchFrom(c, len(c.Compounds)-1, r, up, host) {
				return true
			}
		}
		return false
	}
	if s.Up == nil {
		return is(nil)
	}
	if !s.relative && !is(nil) {
		return false // (without going through what's above)
	}
	_, ok := s.Up.roots(r, implicit, is)
	return ok
}

// limited says whether e is at or under a limit of scoping root r.
func (s *Scope) limited(e, r *dom.Node) bool {
	if s.End == nil {
		return false
	}
	for x := e; x != nil; x = x.ParentElement() {
		for _, c := range s.End {
			if matchFrom(c, len(c.Compounds)-1, x, r, false) {
				return true
			}
		}
		if x == r {
			break
		}
	}
	return false
}

// Each calls f with the selectors of s and those it's in.
func (s *Scope) Each(f func(*Complex)) {
	for ; s != nil; s = s.Up {
		for _, c := range s.Start {
			f(c)
		}
		for _, c := range s.End {
			f(c)
		}
	}
}

// UsesState says whether s goes by elements' interactive states.
func (s *Scope) UsesState() bool {
	uses := false
	s.Each(func(c *Complex) { uses = uses || c.UsesState() })
	return uses
}

// MatchesHost is Matches for a shadow host, seen from inside its tree.
func (s *Scope) MatchesHost(c *Complex, e, implicit *dom.Node) (hops int, ok bool) {
	return 0, s.isRoot(e, implicit, true) && matchFrom(c, len(c.Compounds)-1, e, e, true)
}

// Property is an @property rule (nil: the descriptor not given).
type Property struct {
	Name                      string
	Syntax, Inherits, Initial []Token
	Media                     []MediaList
	Layer                     int
}

func property(name string, body []Token, media []MediaList, layer int) Property {
	p := Property{Name: name, Media: media, Layer: layer}
	for _, part := range SplitTop(body, Semicolon) {
		part = TrimWS(part)
		if len(part) == 0 || part[0].Kind != Ident {
			continue
		}
		i := 1
		for i < len(part) && part[i].Kind == Whitespace {
			i++
		}
		if i >= len(part) || part[i].Kind != Colon {
			continue
		}
		v := append([]Token{}, TrimWS(part[i+1:])...)
		switch {
		case part[0].IsIdent("syntax"):
			p.Syntax = v
		case part[0].IsIdent("inherits"):
			p.Inherits = v
		case part[0].IsIdent("initial-value"):
			p.Initial = v
		}
	}
	return p
}

// RuleOK says whether an at-rule's prelude can be its: @scope's, or a
// @layer's (block: with a block, one name or none; else some names).
func RuleOK(rule, prelude string) bool {
	ts := TrimWS(Tokenize(prelude))
	switch rule {
	case "scope":
		_, ok := parseScope(ts, nil, nil)
		return ok
	case "layer-block":
		_, ok := layerNameOK(ts)
		return ok || len(ts) == 0
	case "layer":
		for _, part := range SplitTop(ts, Comma) {
			if _, ok := layerNameOK(part); !ok {
				return false
			}
		}
		return len(ts) > 0
	}
	return true
}

// ImportParts are an @import's: its layer ("" anonymous) and supports()
// condition (nil: none), and its media.
type ImportParts struct {
	URL             string
	Layer, Supports *string
	Media           string
}

// ImportText reads an @import's prelude.
func ImportText(prelude string) (p ImportParts, ok bool) {
	ts := TrimWS(Tokenize(prelude))
	if len(ts) == 0 {
		return p, false
	}
	after := 1
	switch ts[0].Kind {
	case String, URL:
		p.URL = ts[0].Value
	case Function:
		arg, n := Block(ts, 0)
		arg = TrimWS(arg)
		if ts[0].Value != "url" || len(arg) == 0 || arg[0].Kind != String {
			return p, false
		}
		p.URL, after = arg[0].Value, n
	default:
		return p, false
	}
	ts = TrimWS(ts[after:])
	if len(ts) > 0 && ts[0].IsIdent("layer") {
		p.Layer, ts = new(string), TrimWS(ts[1:])
	} else if len(ts) > 0 && ts[0].Kind == Function && ts[0].Value == "layer" {
		arg, n := Block(ts, 0)
		if name, ok := layerNameOK(arg); ok {
			p.Layer, ts = &name, TrimWS(ts[n:])
		}
	}
	if len(ts) > 0 && ts[0].Kind == Function && ts[0].Value == "supports" {
		arg, n := Block(ts, 0)
		s := strings.TrimSpace(Serialize(arg))
		if s == "" {
			return p, false
		}
		p.Supports, ts = &s, TrimWS(ts[n:])
	}
	if len(ts) > 0 {
		var qs []string
		for _, q := range SplitTop(ts, Comma) {
			if mediaOK(q) {
				qs = append(qs, ConditionText(Serialize(TrimWS(q)), true))
			} else {
				qs = append(qs, "not all")
			}
		}
		p.Media = strings.Join(qs, ", ")
	}
	return p, true
}

// mediaOK says whether ts starts as a media query list does.
func mediaOK(ts []Token) bool {
	for _, q := range SplitTop(ts, Comma) {
		q = TrimWS(q)
		if len(q) == 0 {
			return false
		}
		word := false // (after a type or a condition: and, or)
		for i := 0; i < len(q); i++ {
			switch t := q[i]; {
			case t.Kind == Whitespace:
			case t.Kind == Ident && (t.IsIdent("not") || t.IsIdent("only")) && i == 0:
			case t.Kind == Ident && (t.IsIdent("and") || t.IsIdent("or")) && word:
				word = false
			case t.Kind == Ident && !word:
				if t.IsIdent("layer") {
					return false
				}
				word = true
			case (t.Kind == LParen || t.Kind == Function) && !word:
				_, next := Block(q, i)
				if t.Kind == Function && t.Value == "layer" {
					return false
				}
				i, word = next-1, true
			default:
				return false
			}
		}
	}
	return true
}
