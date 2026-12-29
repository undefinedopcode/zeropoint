package css

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Specificity is a selector's (ids, classes, types).
type Specificity [3]int

// Less orders specificities.
func (a Specificity) Less(b Specificity) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

func (a Specificity) add(b Specificity) Specificity {
	return Specificity{a[0] + b[0], a[1] + b[1], a[2] + b[2]}
}

func maxSpec(cs []*Complex) Specificity {
	var m Specificity
	for _, c := range cs {
		if m.Less(c.Spec) {
			m = c.Spec
		}
	}
	return m
}

// Complex is a complex selector: compound selectors joined by
// combinators, matched right to left.
type Complex struct {
	Compounds []Compound
	// Combinators[i] joins Compounds[i] and Compounds[i+1]: ' ' (a
	// descendant), '>' (a child), '+' (next sibling), '~' (a later
	// sibling).
	Combinators []byte
	// Lead is a relative selector's combinator to its anchor (in :has(),
	// and nested rules); 0 for none.
	Lead byte
	// Pseudo is the pseudo-element it selects ("before", "after",
	// "marker", "placeholder"…), or "".
	Pseudo string
	// PseudoArgs are ::slotted()'s compound selectors; Parts ::part()'s
	// names.
	PseudoArgs []*Complex
	Parts      []string
	// PartState is what pseudo-classes follow ::part() (::part(x):hover),
	// for the part element to match; nil without any.
	PartState *Compound
	// Sub is the pseudo-element of what ::part() or ::slotted() selects
	// (::part(x)::before), or "".
	Sub string
	// PT is a view transition pseudo-element's argument, or
	// ::highlight()'s.
	PT   PTArg
	Spec Specificity
}

// PTArg is ::view-transition-group()'s and the like's argument.
type PTArg struct {
	Any     bool // *, or only classes
	Name    string
	Classes []string
	Only    bool // it's followed by :only-child
	Current bool // ::search-text:current (never there)
}

// Given says whether there's an argument.
func (a *PTArg) Given() bool { return a.Any || a.Name != "" }

// Matches says whether the argument selects pseudo-element p.
func (a *PTArg) Matches(p *dom.PseudoElement) bool {
	if !a.Given() {
		return true // (::view-transition, which has none)
	}
	if p == nil || !a.Any && a.Name != p.Arg || a.Only && !p.Only {
		return false
	}
	for _, c := range a.Classes {
		if !slices.Contains(p.Classes, c) {
			return false
		}
	}
	return true
}

// ptPseudo says whether name is a view transition pseudo-element, and
// whether it takes an argument.
func ptPseudo(name string) (is, arg bool) {
	switch name {
	case "view-transition":
		return true, false
	case "view-transition-group", "view-transition-image-pair", "view-transition-old", "view-transition-new",
		"view-transition-group-children":
		return true, true
	}
	return false, false
}

// parsePT reads a view transition pseudo-element's argument.
func parsePT(ts []Token) (PTArg, error) {
	a := PTArg{Any: true}
	if len(ts) == 0 {
		return a, errSel
	}
	switch t := ts[0]; {
	case t.Is('*'):
		ts = ts[1:]
	case t.Kind == Ident:
		switch strings.ToLower(t.Value) {
		case "default", "initial", "inherit", "unset", "revert", "revert-layer", "revert-rule":
			return a, errSel
		}
		a.Any, a.Name, ts = false, t.Value, ts[1:]
	}
	for ; len(ts) > 0; ts = ts[2:] {
		if len(ts) < 2 || !ts[0].Is('.') || ts[1].Kind != Ident {
			return a, errSel
		}
		a.Classes = append(a.Classes, ts[1].Value)
	}
	return a, nil
}

// Compound is a compound selector: a type selector and simple selectors.
type Compound struct {
	Tag string // lower case; "" for any
	// Prefixed: its type selector says its namespace (*|a, |a).
	Prefixed bool
	// NS is the namespace a type selector is in, from the sheet's
	// @namespace default: "html", "svg", "math", or "" for any.
	NS string
	// Any is an unprefixed "*": in the sheet's default namespace, as a
	// type selector is.
	Any    bool
	Simple []Simple
}

// SimpleKind is a simple selector's kind.
type SimpleKind uint8

const (
	SelID SimpleKind = iota
	SelClass
	SelAttr
	SelPseudo // a pseudo-class
)

// Simple is a simple selector.
type Simple struct {
	Kind  SimpleKind
	Name  string // id, class, attribute name, pseudo-class name
	Op    string // attribute operator: "" (present), = ~= |= ^= $= *=
	Value string
	// CaseI and CaseS are the i and s flags.
	CaseI, CaseS bool
	// AnyNS: the attribute's in any namespace, or none ([*|name]).
	AnyNS bool
	// Args are :not(), :is(), :where(), :has() (relative) and the "of S"
	// of :nth-child() selectors; A and B :nth-*()'s An+B.
	Args []*Complex
	A, B int
	Lang []string
}

var errSel = errors.New("invalid selector")

// ParseSelectors parses a selector list.
func ParseSelectors(ts []Token) ([]*Complex, error) {
	if tooDeep(ts) {
		return nil, errSel
	}
	return parseList(ts, false, nil)
}

// tooDeep says whether a selector's functions nest further than any
// page needs (:is(:is(:is(…))) a hundred thousand deep).
func tooDeep(ts []Token) bool {
	d := 0
	for _, t := range ts {
		switch t.Kind {
		case Function, LParen:
			if d++; d > maxNesting {
				return true
			}
		case RParen:
			d--
		}
	}
	return false
}

// ParseNested parses a nested rule's selector list: relative to parent,
// & standing for it.
func ParseNested(ts []Token, parent []*Complex) ([]*Complex, error) {
	if tooDeep(ts) {
		return nil, errSel
	}
	return parseList(ts, true, parent)
}

// ParseSelectorString parses a selector list from text, as scripts
// give one (querySelector, matches): with no namespaces declared, a
// prefix other than * or none (svg|rect, [xlink|href]) is an error, or
// in a function's arguments (:is()'s forgiving list) matches nothing.
func ParseSelectorString(s string) ([]*Complex, error) {
	ts := TrimWS(Tokenize(s))
	if fixed, ok := undeclaredPrefixes(ts); !ok {
		return nil, errSel
	} else {
		ts = fixed
	}
	cs, err := ParseSelectors(ts)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if c.Pseudo != "" && !knownPseudoElement(c.Pseudo) {
			return nil, errSel // (::example: a selector no browser knows)
		}
	}
	return cs, nil
}

// laterPseudos are pseudo-classes browsers have that we don't know: a
// rule with one is a rule, matching nothing.
var laterPseudos = map[string]bool{"-webkit-full-screen": true, "current": true, "past": true, "future": true,
	"has-slotted": true, "seeking": true, "buffering": true, "stalled": true, "muted": true, "volume-locked": true, "horizontal": true,
	"vertical": true, "decrement": true, "increment": true, "start": true, "end": true, "double-button": true, "single-button": true,
	"no-button": true, "corner-present": true, "window-inactive": true, "target-current": true, "target-before": true, "target-after": true,
	"xr-overlay": true, "-webkit-drag": true,
	"-webkit-any-link": true, "-webkit-autofill-selected": true, "nth-col": true, "nth-last-col": true, "heading": true, "host-context": true}

// ValidRuleSelector says whether s can be a style rule's selector (in a
// nested rule, if nested): whether CSSOM's insertRule takes it.
func ValidRuleSelector(s string, nested bool) bool {
	ts := TrimWS(Tokenize(s))
	for i := 1; i < len(ts); i++ {
		if ts[i-1].Kind == Colon && (ts[i].Kind == Ident || ts[i].Kind == Function) && laterPseudos[strings.ToLower(ts[i].Value)] {
			return true
		}
	}
	var parent []*Complex
	if nested {
		parent = []*Complex{{Compounds: []Compound{{Any: true}}}}
	}
	cs, err := parseList(ts, nested, parent)
	if err != nil {
		return false
	}
	for _, c := range cs {
		if c.Pseudo != "" && !knownPseudoElement(c.Pseudo) && !strings.HasPrefix(c.Pseudo, "-") {
			return false
		}
	}
	return true
}

// takesArgs says pseudo-element name is written with arguments (::cue
// with or without).
func takesArgs(name string) bool {
	switch name {
	case "slotted", "part", "cue", "cue-region", "highlight", "picker", "scroll-button":
		return true
	}
	_, arg := ptPseudo(name)
	return arg
}

// HighlightPseudo says pseudo-element name is a highlight's.
func HighlightPseudo(name string) bool {
	switch name {
	case "selection", "highlight", "target-text", "search-text", "spelling-error", "grammar-error":
		return true
	}
	return false
}

// knownPseudoElement says name is a pseudo-element browsers have (or a
// -webkit- one, as Chrome takes many).
func knownPseudoElement(name string) bool {
	switch name {
	case "before", "after", "first-line", "first-letter", "marker", "placeholder", "selection", "backdrop",
		"file-selector-button", "slotted", "part", "cue", "cue-region", "grammar-error", "spelling-error",
		"target-text", "highlight", "details-content", "checkmark", "picker-icon", "picker", "scroll-marker",
		"scroll-marker-group", "scroll-button", "column", "search-text", "view-transition",
		"view-transition-group", "view-transition-image-pair", "view-transition-old", "view-transition-new",
		"view-transition-group-children":
		return true
	}
	if in, ok := strings.CutPrefix(name, "details-content::"); ok {
		return nestedPseudo(in)
	}
	return strings.HasPrefix(name, "-webkit-")
}

// subPseudo says pseudo-element name may be one of a ::part()'s or a
// ::slotted()'s.
func subPseudo(name string) bool {
	switch name {
	case "before", "after", "first-line", "first-letter", "marker", "placeholder", "selection", "file-selector-button", "backdrop", "details-content":
		return true
	}
	return strings.HasPrefix(name, "-webkit-")
}

// nestedPseudo says pseudo-element name may be one of a
// ::details-content.
func nestedPseudo(name string) bool {
	switch name {
	case "before", "after", "first-line", "first-letter", "marker", "details-content":
		return true
	}
	return false
}

// undeclaredPrefixes finds namespace prefixes in ts: false if one is
// outside any function; inside, its compound's name becomes one that
// matches nothing.
func undeclaredPrefixes(ts []Token) ([]Token, bool) {
	var out []Token
	var fns []string // the functions (and parentheses: "") the token is in
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		switch t.Kind {
		case Function:
			fns = append(fns, strings.ToLower(t.Value))
		case LParen:
			fns = append(fns, "")
		case RParen:
			if len(fns) > 0 {
				fns = fns[:len(fns)-1]
			}
		}
		prefixed := t.Kind == Ident && i+1 < len(ts) && ts[i+1].Is('|') && !(i+2 < len(ts) && ts[i+2].Is('=')) &&
			(i == 0 || !ts[i-1].Is('|'))
		if !prefixed {
			out = append(out, t)
			continue
		}
		// Only :is() and :where() forgive a selector that's no good.
		if len(fns) == 0 || fns[len(fns)-1] != "is" && fns[len(fns)-1] != "where" {
			return nil, false
		}
		// ns|name: the name of no element
		out = append(out, Token{Kind: Ident, Value: "-zp-undeclared-namespace"})
		i += 2 // (the | and the name after it)
	}
	return out, true
}

func parseList(ts []Token, relative bool, parent []*Complex) ([]*Complex, error) {
	var out []*Complex
	for _, part := range SplitTop(ts, Comma) {
		part = TrimWS(part)
		if len(part) == 0 {
			return nil, errSel
		}
		c, err := parseComplex(part, relative, parent)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// nestSimple is & as a simple selector: the parent's selectors.
func nestSimple(parent []*Complex) Simple {
	if isScopeSelf(parent) {
		return Simple{Kind: SelPseudo, Name: "where", Args: parent}
	}
	return Simple{Kind: SelPseudo, Name: "is", Args: parent}
}

type selParser struct {
	ts     []Token
	i      int
	parent []*Complex
	nested bool // saw &
	// A functional pseudo-element's arguments (::slotted(), ::part()).
	pseudoArgs []Token
	pseudoFn   bool // it was given some
}

func (p *selParser) peek() Token {
	if p.i < len(p.ts) {
		return p.ts[p.i]
	}
	return Token{Kind: EOF}
}

func parseComplex(ts []Token, relative bool, parent []*Complex) (*Complex, error) {
	p := &selParser{ts: ts, parent: parent}
	c := &Complex{}
	// A leading combinator (relative selectors).
	if relative {
		if comb := p.combinator(); comb != 0 && comb != ' ' {
			c.Lead = comb
		}
	}
	for {
		p.skipWS()
		cp, pseudo, err := p.compound()
		if err != nil {
			return nil, err
		}
		c.Compounds = append(c.Compounds, cp)
		if pseudo != "" {
			c.Pseudo = pseudo
			switch pseudo {
			case "slotted":
				list, err := parseList(p.pseudoArgs, false, nil)
				if err != nil || len(list) == 0 {
					return nil, errSel
				}
				c.PseudoArgs = list
			case "part":
				for _, t := range p.pseudoArgs {
					switch {
					case t.Kind == Ident:
						c.Parts = append(c.Parts, t.Value)
					case t.Kind != Whitespace:
						return nil, errSel
					}
				}
				if len(c.Parts) == 0 {
					return nil, errSel
				}
			}
			if is, arg := ptPseudo(pseudo); is {
				if arg != p.pseudoFn {
					return nil, errSel
				}
				if arg {
					a, err := parsePT(p.pseudoArgs)
					if err != nil {
						return nil, err
					}
					if r := p.ts[p.i:]; len(r) >= 2 && r[0].Kind == Colon && r[1].Kind == Ident && strings.EqualFold(r[1].Value, "only-child") {
						a.Only = true
						p.i += 2
					}
					c.PT = a
				}
				p.skipWS()
				if p.i < len(p.ts) {
					return nil, errSel // (no other pseudo-class, nor anything after it)
				}
			}
			if pseudo == "highlight" {
				a := TrimWS(p.pseudoArgs)
				if !p.pseudoFn || len(a) != 1 {
					return nil, errSel
				}
				switch {
				case a[0].Is('*'):
					c.PT.Any = true
				case a[0].Kind == Ident:
					c.PT.Name = a[0].Value
				default:
					return nil, errSel
				}
			}
			if pseudo == "picker" {
				// Of a select, it's all there is; of its states only its
				// select's say anything.
				if a := TrimWS(p.pseudoArgs); !p.pseudoFn || len(a) != 1 || !a[0].IsIdent("select") {
					return nil, errSel
				}
				if r := p.ts[p.i:]; len(r) >= 2 && r[0].Kind == Colon && r[1].IsIdent("popover-open") {
					return nil, errSel
				}
			}
			if p.pseudoFn != takesArgs(pseudo) && knownPseudoElement(pseudo) && !strings.HasPrefix(pseudo, "-") {
				if p.pseudoFn || pseudo != "cue" && pseudo != "cue-region" {
					return nil, errSel
				}
			}
			p.skipWS()
			if r := p.ts[p.i:]; pseudo == "search-text" && len(r) == 2 && r[0].Kind == Colon && r[1].Kind == Ident && strings.EqualFold(r[1].Value, "current") {
				c.PT = PTArg{Name: "\x00current", Current: true}
				p.i += 2
			}
			if HighlightPseudo(pseudo) && p.i < len(p.ts) {
				return nil, errSel // (nothing follows one)
			}
			if n := len(p.ts); (pseudo == "part" || pseudo == "slotted") && n-p.i > 2 && p.ts[n-3].Kind == Colon && p.ts[n-2].Kind == Colon && p.ts[n-1].Kind == Ident {
				if c.Sub = strings.ToLower(p.ts[n-1].Value); !subPseudo(c.Sub) {
					return nil, errSel
				}
				p.ts = p.ts[:n-3]
			}
			if pseudo == "part" && p.i < len(p.ts) {
				// ::part() takes pseudo-classes, of the part element.
				list, err := parseList(p.ts[p.i:], false, nil)
				if err != nil || len(list) != 1 || len(list[0].Compounds) != 1 || list[0].Pseudo != "" {
					return nil, errSel
				}
				for _, sm := range list[0].Compounds[0].Simple {
					if sm.Kind != SelPseudo {
						return nil, errSel
					}
				}
				c.PartState = &list[0].Compounds[0]
				p.i = len(p.ts)
			}
			if r := p.ts[p.i:]; pseudo == "details-content" && len(r) > 1 && r[0].Kind == Colon && r[1].Kind == Colon {
				// It has pseudo-elements of its own.
				_, in, err := p.compound()
				if err != nil || p.pseudoFn || !nestedPseudo(in) {
					return nil, errSel
				}
				c.Pseudo += "::" + in
			}
			if p.i < len(p.ts) {
				// Only pseudo-classes may follow a pseudo-element; we
				// accept the common :hover form as part of it.
				for p.i < len(p.ts) && p.ts[p.i].Kind == Colon {
					p.i++
					if p.i < len(p.ts) {
						p.i++
					} else {
						return nil, errSel
					}
				}
				if p.i < len(p.ts) {
					return nil, errSel
				}
			}
			break
		}
		if p.i >= len(p.ts) {
			break
		}
		comb := p.combinator()
		if comb == 0 {
			return nil, errSel
		}
		if p.i >= len(p.ts) {
			return nil, errSel // a trailing combinator
		}
		c.Combinators = append(c.Combinators, comb)
	}
	if relative && parent != nil && !p.nested && (c.Lead != 0 || !isScopeSelf(parent) || !usesScope(c)) {
		// No &: relative to the parent, as a descendant (or by the
		// leading combinator).
		lead := c.Lead
		if lead == 0 {
			lead = ' '
		}
		c.Compounds = append([]Compound{{Simple: []Simple{nestSimple(parent)}}}, c.Compounds...)
		c.Combinators = append([]byte{lead}, c.Combinators...)
		c.Lead = 0
	}
	c.Spec = c.specificity()
	return c, nil
}

func (p *selParser) skipWS() {
	for p.i < len(p.ts) && p.ts[p.i].Kind == Whitespace {
		p.i++
	}
}

// combinator reads a combinator (whitespace is the descendant one).
func (p *selParser) combinator() byte {
	ws := false
	for p.i < len(p.ts) && p.ts[p.i].Kind == Whitespace {
		ws = true
		p.i++
	}
	if t := p.peek(); t.Kind == Delim && (t.Is('>') || t.Is('+') || t.Is('~')) {
		p.i++
		p.skipWS()
		return t.Value[0]
	}
	if ws {
		return ' '
	}
	return 0
}

func (p *selParser) compound() (Compound, string, error) {
	var cp Compound
	start := p.i
	// Type selector, with an optional namespace prefix.
	switch t := p.peek(); {
	case t.Kind == Ident:
		p.i++
		cp.Tag = strings.ToLower(t.Value)
		if n := p.peek(); n.Is('|') {
			p.i++
			cp.Prefixed = true
			if x := p.peek(); x.Kind == Ident {
				cp.Tag = strings.ToLower(x.Value)
				p.i++
			} else if x.Is('*') {
				cp.Tag = ""
				p.i++
			}
		}
	case t.Is('*'):
		p.i++
		if n := p.peek(); n.Is('|') {
			p.i++
			cp.Prefixed = true
			if x := p.peek(); x.Kind == Ident {
				cp.Tag = strings.ToLower(x.Value)
				p.i++
			} else if x.Is('*') {
				p.i++
			}
		} else {
			cp.Any = true
		}
	case t.Is('|'):
		p.i++
		cp.NS, cp.Prefixed = dom.NoNS, true // |name: in no namespace
		if x := p.peek(); x.Kind == Ident {
			cp.Tag = strings.ToLower(x.Value)
			p.i++
		} else if x.Is('*') {
			p.i++
		}
	}
	pseudo := ""
	for p.i < len(p.ts) {
		t := p.ts[p.i]
		switch {
		case t.Kind == Hash:
			p.i++
			cp.Simple = append(cp.Simple, Simple{Kind: SelID, Name: t.Value})
		case t.Is('.'):
			p.i++
			n := p.peek()
			if n.Kind != Ident {
				return cp, "", errSel
			}
			p.i++
			cp.Simple = append(cp.Simple, Simple{Kind: SelClass, Name: n.Value})
		case t.Is('&'):
			p.i++
			if p.parent == nil {
				// & outside nesting matches like :scope (the root).
				cp.Simple = append(cp.Simple, Simple{Kind: SelPseudo, Name: "root"})
			} else {
				cp.Simple = append(cp.Simple, nestSimple(p.parent))
				p.nested = true
			}
		case t.Kind == LBracket:
			inner, next := Block(p.ts, p.i)
			p.i = next
			s, err := parseAttr(TrimWS(inner))
			if err != nil {
				return cp, "", err
			}
			cp.Simple = append(cp.Simple, s)
		case t.Kind == Colon:
			p.i++
			n := p.peek()
			if n.Kind == Colon { // ::pseudo-element
				p.i++
				e := p.peek()
				p.i++
				switch e.Kind {
				case Ident:
					pseudo = strings.ToLower(e.Value)
				case Function:
					args, next := Block(p.ts, p.i-1)
					p.i = next
					pseudo = strings.ToLower(e.Value)
					p.pseudoArgs, p.pseudoFn = TrimWS(args), true
				default:
					return cp, "", errSel
				}
				return cp, pseudo, p.checkCompound(start)
			}
			switch n.Kind {
			case Ident:
				p.i++
				name := strings.ToLower(n.Value)
				switch name {
				case "before", "after", "first-line", "first-letter":
					return cp, name, p.checkCompound(start) // legacy one-colon pseudo-elements
				}
				if !knownPseudo[name] {
					return cp, "", errSel
				}
				cp.Simple = append(cp.Simple, Simple{Kind: SelPseudo, Name: name})
			case Function:
				args, next := Block(p.ts, p.i)
				p.i = next
				s, err := p.pseudoFunc(n.Value, TrimWS(args))
				if err != nil {
					return cp, "", err
				}
				cp.Simple = append(cp.Simple, s)
			default:
				return cp, "", errSel
			}
		default:
			return cp, "", p.checkCompound(start)
		}
	}
	return cp, pseudo, p.checkCompound(start)
}

func (p *selParser) checkCompound(start int) error {
	if p.i == start {
		return errSel
	}
	return nil
}

var knownPseudo = map[string]bool{
	"root": true, "empty": true, "first-child": true, "last-child": true, "only-child": true,
	"first-of-type": true, "last-of-type": true, "only-of-type": true, "link": true, "any-link": true,
	"visited": true, "hover": true, "active": true, "focus": true, "focus-visible": true, "focus-within": true,
	"checked": true, "disabled": true, "enabled": true, "required": true, "optional": true,
	"placeholder-shown": true, "read-only": true, "read-write": true, "target": true, "defined": true,
	"scope": true, "default": true, "indeterminate": true, "valid": true, "invalid": true,
	"in-range": true, "out-of-range": true, "autofill": true, "-webkit-autofill": true, "popover-open": true, "interest-source": true, "interest-target": true,
	"modal": true, "fullscreen": true, "picture-in-picture": true, "playing": true, "paused": true, "open": true, "closed": true,
	"user-invalid": true, "user-valid": true, "local-link": true, "target-within": true, "blank": true,
	"-moz-focusring": true, "-webkit-any-link": true, "-moz-any-link": true, "host": true,
	"active-view-transition": true,
	// (the user agent's sheet's: a select, or its picker, with
	// appearance: base-select, and what's in one)
	"-zp-base-select": true, "-zp-base-picker": true, "-zp-in-base-picker": true, "-zp-list-box": true, "-zp-top-leaving": true,
}

func (p *selParser) pseudoFunc(name string, args []Token) (Simple, error) {
	s := Simple{Kind: SelPseudo, Name: name}
	switch name {
	case "not", "is", "where", "matches", "-webkit-any", "-moz-any":
		if name != "not" && name != "where" {
			s.Name = "is"
		}
		// :is() and :where() forgive invalid selectors in their lists.
		var list []*Complex
		for _, t := range args {
			p.nested = p.nested || t.Is('&') && p.parent != nil
		}
		for _, part := range SplitTop(args, Comma) {
			part = TrimWS(part)
			c, err := parseComplex(part, false, p.parent)
			if err == nil && c.Pseudo != "" {
				err = errSel // (no pseudo-elements in these)
			}
			if err != nil {
				if name == "not" {
					return s, err
				}
				continue
			}
			list = append(list, c)
		}
		if len(list) == 0 && name == "not" {
			return s, errSel
		}
		s.Args = list
	case "has":
		list, err := parseList(args, true, nil)
		if err != nil {
			return s, err
		}
		for _, c := range list {
			if c.Pseudo != "" {
				return s, errSel
			}
			if c.Lead == 0 {
				c.Lead = ' '
			}
		}
		s.Args = list
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
		anb, of := args, []Token(nil)
		for i, t := range args {
			if t.IsIdent("of") {
				anb, of = TrimWS(args[:i]), TrimWS(args[i+1:])
				break
			}
		}
		a, b, err := parseANB(anb)
		if err != nil {
			return s, err
		}
		s.A, s.B = a, b
		if of != nil {
			list, err := parseList(of, false, p.parent)
			if err != nil {
				return s, err
			}
			s.Args = list
		}
	case "lang":
		for _, part := range SplitTop(args, Comma) {
			part = TrimWS(part)
			if len(part) == 1 && (part[0].Kind == Ident || part[0].Kind == String) {
				s.Lang = append(s.Lang, strings.ToLower(part[0].Value))
			}
		}
		if len(s.Lang) == 0 {
			return s, errSel
		}
	case "dir":
		if len(args) != 1 || args[0].Kind != Ident {
			return s, errSel
		}
		s.Value = strings.ToLower(args[0].Value)
	case "host", "host-context":
		list, err := parseList(args, false, nil)
		if err != nil || len(list) == 0 {
			return s, errSel
		}
		s.Args = list
	case "state":
		if len(args) != 1 || args[0].Kind != Ident {
			return s, errSel
		}
		s.Value = args[0].Value
	case "active-view-transition-type":
		// (types, comma-separated: kept as "a,b")
		var names []string
		for _, part := range SplitTop(args, Comma) {
			part = TrimWS(part)
			if len(part) != 1 || part[0].Kind != Ident {
				return s, errSel
			}
			names = append(names, part[0].Value)
		}
		if len(names) == 0 {
			return s, errSel
		}
		s.Value = strings.Join(names, ",")
	default:
		return s, errSel
	}
	return s, nil
}

// parseANB parses An+B (odd, even, 3, 2n+1, -n+3…).
func parseANB(ts []Token) (int, int, error) {
	var sb strings.Builder
	for _, t := range ts {
		if t.Kind != Whitespace {
			sb.WriteString(t.String())
		}
	}
	s := strings.ToLower(sb.String())
	switch s {
	case "odd":
		return 2, 1, nil
	case "even":
		return 2, 0, nil
	}
	i := strings.IndexByte(s, 'n')
	if i < 0 {
		b, err := strconv.Atoi(strings.TrimPrefix(s, "+"))
		if err != nil {
			return 0, 0, errSel
		}
		return 0, b, nil
	}
	as, bs := s[:i], s[i+1:]
	a := 1
	switch as {
	case "", "+":
	case "-":
		a = -1
	default:
		v, err := strconv.Atoi(as)
		if err != nil {
			return 0, 0, errSel
		}
		a = v
	}
	b := 0
	if bs != "" {
		v, err := strconv.Atoi(strings.TrimPrefix(bs, "+"))
		if err != nil {
			return 0, 0, errSel
		}
		b = v
	}
	return a, b, nil
}

func parseAttr(ts []Token) (Simple, error) {
	s := Simple{Kind: SelAttr}
	if len(ts) == 0 {
		return s, errSel
	}
	i := 0
	// A namespace prefix: [ns|attr], [*|attr], [|attr].
	if len(ts) > 1 && ts[1].Is('|') && (ts[0].Kind == Ident || ts[0].Is('*')) && !(len(ts) > 2 && ts[2].Is('=')) {
		i, s.AnyNS = 2, ts[0].Is('*')
	} else if ts[0].Is('|') {
		i = 1
	}
	if i >= len(ts) || ts[i].Kind != Ident {
		return s, errSel
	}
	s.Name = strings.ToLower(ts[i].Value)
	i++
	for i < len(ts) && ts[i].Kind == Whitespace {
		i++
	}
	if i >= len(ts) {
		return s, nil
	}
	switch t := ts[i]; {
	case t.Is('='):
		s.Op = "="
		i++
	case t.Kind == Delim && i+1 < len(ts) && ts[i+1].Is('=') && strings.Contains("~|^$*", t.Value):
		s.Op = t.Value + "="
		i += 2
	default:
		return s, errSel
	}
	for i < len(ts) && ts[i].Kind == Whitespace {
		i++
	}
	if i >= len(ts) || ts[i].Kind != Ident && ts[i].Kind != String {
		return s, errSel
	}
	s.Value = ts[i].Value
	i++
	for i < len(ts) && ts[i].Kind == Whitespace {
		i++
	}
	if i < len(ts) {
		if ts[i].IsIdent("i") {
			s.CaseI = true
		} else if ts[i].IsIdent("s") {
			s.CaseS = true
		} else {
			return s, errSel
		}
	}
	return s, nil
}

func (c *Complex) specificity() Specificity {
	var sp Specificity
	for _, cp := range c.Compounds {
		if cp.Tag != "" {
			sp[2]++
		}
		for _, s := range cp.Simple {
			sp = sp.add(s.specificity())
		}
	}
	if c.Pseudo != "" && (!c.PT.Any || len(c.PT.Classes) > 0) {
		sp[2] += 1 + strings.Count(c.Pseudo, "::")
	}
	if c.Sub != "" {
		sp[2]++
	}
	if c.PT.Only {
		sp[1]++
	}
	return sp
}

func (s Simple) specificity() Specificity {
	switch s.Kind {
	case SelID:
		return Specificity{1, 0, 0}
	case SelClass, SelAttr:
		return Specificity{0, 1, 0}
	}
	switch s.Name {
	case "where":
		return Specificity{}
	case "is", "not", "has":
		return maxSpec(s.Args)
	case "nth-child", "nth-last-child":
		return Specificity{0, 1, 0}.add(maxSpec(s.Args))
	}
	return Specificity{0, 1, 0}
}

// --------------------------------------------------------- matching --

// Matches says whether element e matches c (ignoring its pseudo-element).
func (c *Complex) Matches(e *dom.Node) bool {
	if e == nil || e.Type != dom.ElementNode {
		return false
	}
	return matchFrom(c, len(c.Compounds)-1, e, nil, false)
}

// MatchesHost says whether shadow host e matches c from inside its shadow
// tree, where it's featureless: only :host, :host() and :host-context()
// match it.
func (c *Complex) MatchesHost(e *dom.Node) bool {
	if e == nil || e.Type != dom.ElementNode {
		return false
	}
	return matchFrom(c, len(c.Compounds)-1, e, nil, true)
}

// MatchesAnyIn says whether e matches any of cs, :scope being scope (the
// element querySelector, matches or closest was called on; nil: :root).
func MatchesAnyIn(cs []*Complex, e, scope *dom.Node) bool {
	if e == nil || e.Type != dom.ElementNode {
		return false
	}
	if scope != nil && scope.Type != dom.ElementNode {
		scope = nil // a document's or fragment's: its root
	}
	for _, c := range cs {
		if c.Pseudo != "" {
			continue // a pseudo-element's: no element is one
		}
		if matchFrom(c, len(c.Compounds)-1, e, scope, false) {
			return true
		}
	}
	return false
}

// MatchesAny says whether e matches any of cs.
func MatchesAny(cs []*Complex, e *dom.Node) bool {
	for _, c := range cs {
		if c.Matches(e) {
			return true
		}
	}
	return false
}

// matchFrom matches compounds i and to its left, ending at e; a relative
// selector's leftmost must stand in its Lead relation to scope.
// host says e is a shadow host seen from inside its shadow tree
// (featureless).
func matchFrom(c *Complex, i int, e *dom.Node, scope *dom.Node, host bool) bool {
	if !c.Compounds[i].matches(e, scope, host) {
		return false
	}
	if i == 0 {
		if scope == nil || c.Lead == 0 {
			return true
		}
		return related(c.Lead, scope, e)
	}
	if host {
		return false // nothing's above or beside the host, in its tree
	}
	// up is e's parent element, or past the top of a shadow tree its host.
	up := func(x *dom.Node) (*dom.Node, bool) {
		if p := x.ParentElement(); p != nil {
			return p, false
		}
		if x.Parent != nil && x.Parent.IsShadowRoot() {
			return x.Parent.Host(), true
		}
		if scope != nil && x.Parent == scope && scope.Type == dom.DocumentNode {
			return scope, false
		}
		return nil, false
	}
	switch c.Combinators[i-1] {
	case '>':
		p, h := up(e)
		return p != nil && matchFrom(c, i-1, p, scope, h)
	case ' ':
		for p, h := up(e); p != nil && p != e; p, h = up(p) {
			if scope != nil && p == scope && c.Lead != 0 {
				break // a relative selector stays below its anchor
			}
			if matchFrom(c, i-1, p, scope, h) {
				return true
			}
			if h {
				break
			}
		}
		return false
	case '+':
		s := e.PrevElement()
		return s != nil && matchFrom(c, i-1, s, scope, false)
	case '~':
		for s := e.PrevElement(); s != nil; s = s.PrevElement() {
			if matchFrom(c, i-1, s, scope, false) {
				return true
			}
		}
	}
	return false
}

// related says whether e stands in relation comb to anchor.
func related(comb byte, anchor, e *dom.Node) bool {
	switch comb {
	case '>':
		return e.Parent == anchor
	case ' ':
		for p := e.Parent; p != nil; p = p.Parent {
			if p == anchor {
				return true
			}
		}
	case '+':
		return e.PrevElement() == anchor
	case '~':
		for s := e.PrevElement(); s != nil; s = s.PrevElement() {
			if s == anchor {
				return true
			}
		}
	}
	return false
}

func (cp *Compound) matches(e *dom.Node, scope *dom.Node, host bool) bool {
	if e.Type == dom.DocumentNode {
		// (the scoping root of an @scope with none, in a sheet the
		// document adopted: only :scope is it)
		if cp.Tag != "" || len(cp.Simple) == 0 {
			return false
		}
		for i := range cp.Simple {
			if !featureless(e, &cp.Simple[i], scope) {
				return false
			}
		}
		return true
	}
	if host {
		// Featureless: :host and its kin, and nothing else.
		if cp.Tag != "" || len(cp.Simple) == 0 {
			return false
		}
		for i := range cp.Simple {
			if !hostMatches(e, &cp.Simple[i]) && !featureless(e, &cp.Simple[i], scope) {
				return false
			}
		}
		return true
	}
	if cp.Tag != "" && !strings.EqualFold(e.Tag, cp.Tag) {
		return false
	}
	if cp.NS != "" && cp.NS != elementNS(e) {
		return false
	}
	for i := range cp.Simple {
		if !cp.Simple[i].matches(e, scope) {
			return false
		}
	}
	return true
}

// featureless matches :scope (and it in :is(), :where()) against e, a
// scoping root that has no name, class or place where it's seen from.
func featureless(e *dom.Node, s *Simple, scope *dom.Node) bool {
	if scope != e || s.Kind != SelPseudo {
		return false
	}
	switch s.Name {
	case "scope":
		return true
	case "is", "where":
		for _, c := range s.Args {
			if len(c.Compounds) == 1 && c.Compounds[0].matches(e, scope, e.Type != dom.DocumentNode) {
				return true
			}
		}
	}
	return false
}

// hostMatches matches :host, :host() and :host-context() against host e.
func hostMatches(e *dom.Node, s *Simple) bool {
	if s.Kind != SelPseudo {
		return false
	}
	switch s.Name {
	case "host":
		return s.Args == nil || MatchesAny(s.Args, e)
	case "host-context":
		for x := e; x != nil; x = x.HostParent() {
			if x.Type == dom.ElementNode && MatchesAny(s.Args, x) {
				return true
			}
		}
	}
	return false
}

func (s *Simple) matches(e *dom.Node, scope *dom.Node) bool {
	switch s.Kind {
	case SelID:
		return e.ID() == s.Name
	case SelClass:
		return e.HasClass(s.Name)
	case SelAttr:
		return attrMatches(e, s)
	}
	return pseudoMatches(e, s, scope)
}

func attrMatches(e *dom.Node, s *Simple) bool {
	if s.AnyNS {
		for i := range e.Attrs {
			a := &e.Attrs[i]
			local := a.Name
			if a.NS != "" {
				local = local[strings.IndexByte(local, ':')+1:]
			}
			if local == s.Name && attrIs(e, s, a.Value) {
				return true
			}
		}
		return false
	}
	return e.HasAttr(s.Name) && attrIs(e, s, e.Attr(s.Name))
}

// AttrFlips says whether e's attribute s is of (an attribute selector)
// going from old to value may have it match where it didn't, or not where
// it did. Either's "" for an attribute that isn't there, too.
func (s *Simple) AttrFlips(e *dom.Node, old, value string) bool {
	if s.Op == "" || s.Value == "" {
		return old == "" || value == ""
	}
	return attrIs(e, s, old) != attrIs(e, s, value)
}

// attrIs says whether an attribute's value v is as s has it.
func attrIs(e *dom.Node, s *Simple, v string) bool {
	if s.Op == "" {
		return true
	}
	want := s.Value
	if s.CaseI || !s.CaseS && caseInsensitiveAttr[s.Name] && e.Namespace == "" {
		v, want = strings.ToLower(v), strings.ToLower(want)
	}
	switch s.Op {
	case "=":
		return v == want
	case "~=":
		if want == "" {
			return false
		}
		for _, f := range dom.ASCIIFields(v) {
			if f == want {
				return true
			}
		}
		return false
	case "|=":
		return v == want || strings.HasPrefix(v, want+"-")
	case "^=":
		return want != "" && strings.HasPrefix(v, want)
	case "$=":
		return want != "" && strings.HasSuffix(v, want)
	case "*=":
		return want != "" && strings.Contains(v, want)
	}
	return false
}

// caseInsensitiveAttr are HTML attributes whose values match without
// regard to case.
var caseInsensitiveAttr = map[string]bool{
	"type": true, "lang": true, "dir": true, "align": true, "valign": true, "method": true, "rel": true,
	"charset": true, "media": true, "shape": true, "scope": true, "target": true, "nowrap": true,
	"checked": true, "disabled": true, "readonly": true, "multiple": true, "selected": true,
}

func isFormControl(e *dom.Node) bool {
	if e.Namespace != "" {
		return false
	}
	switch e.Atom {
	case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Optgroup, atom.Option, atom.Fieldset:
		return true
	}
	return e.State&dom.FormAssociated != 0
}

func disabled(e *dom.Node) bool {
	if !isFormControl(e) {
		return false
	}
	if e.HasAttr("disabled") {
		return true
	}
	if e.Atom == atom.Option {
		return dom.OptionDisabled(e) || dom.SelectDisabled(e)
	}
	// Inside a disabled fieldset (but not its first legend).
	if e.Atom == atom.Optgroup {
		return dom.SelectDisabled(e)
	}
	for c, p := e, e.ParentElement(); p != nil; c, p = p, p.ParentElement() {
		if p.Is(atom.Fieldset) && p.HasAttr("disabled") && !firstLegend(p, c) {
			return true
		}
	}
	return false
}

// firstLegend says whether c is fieldset p's first <legend>.
func firstLegend(p, c *dom.Node) bool {
	for k := p.FirstChild; k != nil; k = k.Next {
		if k.Is(atom.Legend) && k.Namespace == "" {
			return k == c
		}
	}
	return false
}

func inputType(e *dom.Node) string {
	t := strings.ToLower(e.Attr("type"))
	if t == "" {
		return "text"
	}
	return t
}

func textField(e *dom.Node) bool {
	if e.Is(atom.Textarea) {
		return true
	}
	if !e.Is(atom.Input) {
		return false
	}
	switch inputType(e) {
	case "text", "search", "url", "tel", "email", "password", "number", "date", "month", "week", "time", "datetime-local":
		return true
	}
	return false
}

func pseudoMatches(e *dom.Node, s *Simple, scope *dom.Node) bool {
	switch s.Name {
	case "is", "where":
		for _, c := range s.Args {
			if matchFrom(c, len(c.Compounds)-1, e, scope, false) {
				return true
			}
		}
		return false
	case "not":
		for _, c := range s.Args {
			if matchFrom(c, len(c.Compounds)-1, e, scope, false) {
				return false
			}
		}
		return true
	case "has":
		return hasMatch(e, s.Args)
	case "scope":
		if scope != nil {
			return e == scope
		}
		return e.Parent != nil && e.Parent.Type == dom.DocumentNode
	case "root":
		return e.Parent != nil && e.Parent.Type == dom.DocumentNode
	case "empty":
		for c := e.FirstChild; c != nil; c = c.Next {
			if c.Type == dom.ElementNode || c.Type == dom.TextNode && c.Data != "" {
				return false
			}
		}
		return true
	case "blank":
		for c := e.FirstChild; c != nil; c = c.Next {
			if c.Type == dom.ElementNode || c.Type == dom.TextNode && strings.TrimSpace(c.Data) != "" {
				return false
			}
		}
		return true
	case "first-child":
		return e.PrevElement() == nil
	case "last-child":
		return e.NextElement() == nil
	case "only-child":
		return e.PrevElement() == nil && e.NextElement() == nil
	case "first-of-type":
		return nthOfType(e, false) == 1
	case "last-of-type":
		return nthOfType(e, true) == 1
	case "only-of-type":
		return nthOfType(e, false) == 1 && nthOfType(e, true) == 1
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
		var idx int
		last := strings.Contains(s.Name, "last")
		if strings.HasSuffix(s.Name, "of-type") {
			idx = nthOfType(e, last)
		} else {
			if s.Args != nil && !MatchesAny(s.Args, e) {
				return false
			}
			idx = nthChild(e, last, s.Args)
		}
		return anbMatches(s.A, s.B, idx)
	case "link", "any-link", "-webkit-any-link", "-moz-any-link":
		return e.IsLink() && (s.Name != "link" || e.State&dom.Visited == 0)
	case "local-link":
		return false
	case "visited":
		return false // never: what a user visited isn't a page's business
	case "hover":
		return e.State&dom.Hover != 0
	case "active":
		return e.State&dom.Active != 0
	case "focus", "-moz-focusring":
		if r := e.Shadow(); r != nil && r.ShadowInfo().DelegatesFocus && e.State&dom.Focus == 0 {
			// (a host that delegates it has the focus what's in it does)
			in := false
			r.WalkShadow(func(x *dom.Node) bool { in = in || x.State&dom.Focus != 0; return !in })
			return in
		}
		return e.State&dom.Focus != 0
	case "focus-visible":
		return e.State&dom.FocusVisible != 0
	case "focus-within":
		found := false
		e.WalkShadow(func(x *dom.Node) bool {
			if found {
				return false
			}
			found = x.State&dom.Focus != 0
			return !found
		})
		return found
	case "target":
		return e.State&dom.Target != 0
	case "target-within":
		found := false
		e.Walk(func(x *dom.Node) bool {
			found = found || x.State&dom.Target != 0
			return !found
		})
		return found
	case "checked":
		return checked(e)
	case "default":
		// Boxes checked and options selected to begin with, and a form's
		// first submit button.
		switch {
		case e.Is(atom.Option):
			return e.HasAttr("selected")
		case e.Is(atom.Input) && (inputType(e) == "checkbox" || inputType(e) == "radio"):
			return e.HasAttr("checked")
		case submits(e):
			for f := e.Parent; f != nil; f = f.Parent {
				if f.Is(atom.Form) {
					return f.Find(submits) == e
				}
			}
		}
		return false
	case "indeterminate":
		switch {
		case e.Is(atom.Progress):
			return !e.HasAttr("value")
		case !e.Is(atom.Input):
		case inputType(e) == "checkbox":
			return e.State&dom.Indeterminate != 0
		case inputType(e) == "radio":
			// (none of its group is checked)
			if e.Attr("name") == "" {
				return !checked(e)
			}
			top := e
			for top.Parent != nil && !top.Is(atom.Form) {
				top = top.Parent
			}
			return top.Find(func(x *dom.Node) bool {
				return x.Is(atom.Input) && inputType(x) == "radio" && x.Attr("name") == e.Attr("name") && checked(x)
			}) == nil
		}
		return false
	case "disabled":
		return disabled(e)
	case "enabled":
		return isFormControl(e) && !disabled(e)
	case "required":
		return (e.Is(atom.Input) || e.Is(atom.Select) || e.Is(atom.Textarea)) && e.HasAttr("required")
	case "optional":
		return (e.Is(atom.Input) || e.Is(atom.Select) || e.Is(atom.Textarea)) && !e.HasAttr("required")
	case "placeholder-shown":
		return textField(e) && e.HasAttr("placeholder") && e.Attr("value") == "" && (e.Is(atom.Input) || e.TextContent() == "")
	case "read-write":
		return textField(e) && !e.HasAttr("readonly") && !disabled(e) || editable(e)
	case "read-only":
		return !(textField(e) && !e.HasAttr("readonly") && !disabled(e) || editable(e))
	case "defined":
		// Built-in elements are; custom ones once a script defines them.
		if e.Namespace != "" || e.State&dom.Custom != 0 {
			return true
		}
		_, is := e.IsValue()
		return !is && !dom.CustomName(e.Tag)
	case "valid", "invalid":
		return validMatch(e, s.Name == "valid")
	case "in-range", "out-of-range":
		d := e.Doc()
		if d == nil || d.Validity == nil {
			return s.Name == "in-range" // (no validation: everything's in range)
		}
		c, _, rng := d.Validity(e)
		return c && (rng == 1 && s.Name == "in-range" || rng == -1 && s.Name == "out-of-range")
	case "user-valid":
		return true
	case "fullscreen":
		return e.State&dom.Fullscreen != 0
	case "picture-in-picture":
		return e.State&dom.PictureInPicture != 0
	case "popover-open":
		return e.State&dom.PopoverOpen != 0
	case "interest-source":
		return e.State&dom.InterestSource != 0
	case "interest-target":
		return e.State&dom.InterestTarget != 0
	case "modal":
		return e.State&(dom.Modal|dom.Fullscreen) != 0
	case "active-view-transition":
		return e.State&dom.ActiveViewTransition != 0
	case "active-view-transition-type":
		if e.State&dom.ActiveViewTransition == 0 {
			return false
		}
		if d := e.Doc(); d != nil {
			for _, t := range strings.Split(s.Value, ",") {
				if slices.Contains(d.ViewTransitionTypes, t) {
					return true
				}
			}
		}
		return false
	case "state":
		return e.HasCustomState(s.Value)
	case "user-invalid", "autofill", "-webkit-autofill",
		"playing", "paused", "host", "host-context":
		return false
	case "open":
		if e.Is(atom.Select) {
			return e.State&dom.PickerOpen != 0
		}
		return (e.Is(atom.Details) || e.Is(atom.Dialog)) && e.HasAttr("open")
	case "-zp-top-leaving":
		return e.State&dom.TopLeaving != 0
	case "-zp-base-select":
		return e.State&dom.BaseSelect != 0
	case "-zp-base-picker":
		return e.State&dom.BasePicker != 0
	case "-zp-in-base-picker":
		for p := e.Parent; p != nil; p = p.Parent {
			if p.Is(atom.Select) {
				return p.State&dom.BasePicker != 0
			}
		}
		return false
	case "-zp-list-box":
		return e.Is(atom.Select) && dom.ListBox(e)
	case "closed":
		if e.Is(atom.Select) {
			return e.State&dom.PickerOpen == 0
		}
		return (e.Is(atom.Details) || e.Is(atom.Dialog)) && !e.HasAttr("open")
	case "lang":
		lang := e.Lang(false)
		for _, l := range s.Lang {
			if l == "*" || lang == l || strings.HasPrefix(lang, l+"-") {
				return true
			}
		}
		return false
	case "dir":
		dir := "ltr"
		for p := e; p != nil; {
			if d := OwnDir(p); d != "" {
				dir = d
				break
			}
			up := p.ParentElement()
			if up == nil {
				if r := dom.ShadowRootOf(p); r != nil {
					up = r.Host()
				}
			}
			p = up
		}
		return dir == s.Value
	}
	return false
}

// checked says whether a box is checked, or an option selected.
func checked(e *dom.Node) bool {
	if e.State&dom.CheckedSet != 0 {
		return e.State&dom.Checked != 0
	}
	switch {
	case e.Is(atom.Input):
		t := inputType(e)
		return (t == "checkbox" || t == "radio") && e.HasAttr("checked")
	case e.Is(atom.Option):
		return dom.Selected(e)
	}
	return false
}

// submits says whether e is a submit button.
func submits(e *dom.Node) bool {
	if e.Parent != nil && e.Parent.Is(atom.Select) && dom.SelectButton(e.Parent) == e {
		return false // (its select's face)
	}
	switch {
	case e.Is(atom.Input):
		return inputType(e) == "submit" || inputType(e) == "image"
	case e.Is(atom.Button):
		t := strings.ToLower(e.Attr("type"))
		return t != "button" && t != "reset"
	}
	return false
}

func anbMatches(a, b, idx int) bool {
	if a == 0 {
		return idx == b
	}
	n := idx - b
	return n%a == 0 && n/a >= 0
}

func nthChild(e *dom.Node, last bool, of []*Complex) int {
	i := 1
	if last {
		for s := e.NextElement(); s != nil; s = s.NextElement() {
			if of == nil || MatchesAny(of, s) {
				i++
			}
		}
		return i
	}
	for s := e.PrevElement(); s != nil; s = s.PrevElement() {
		if of == nil || MatchesAny(of, s) {
			i++
		}
	}
	return i
}

func nthOfType(e *dom.Node, last bool) int {
	i := 1
	if last {
		for s := e.NextElement(); s != nil; s = s.NextElement() {
			if s.Tag == e.Tag {
				i++
			}
		}
		return i
	}
	for s := e.PrevElement(); s != nil; s = s.PrevElement() {
		if s.Tag == e.Tag {
			i++
		}
	}
	return i
}

// hasMatch says whether some element related to e as a relative selector
// says matches it.
func hasMatch(e *dom.Node, rel []*Complex) bool {
	for _, c := range rel {
		var cands []*dom.Node
		switch c.Lead {
		case '>', ' ':
			for k := e.FirstChild; k != nil; k = k.Next {
				k.Walk(func(x *dom.Node) bool {
					if x.Type == dom.ElementNode {
						cands = append(cands, x)
					}
					return true
				})
			}
		case '+', '~':
			for s := e.NextElement(); s != nil; s = s.NextElement() {
				s.Walk(func(x *dom.Node) bool {
					if x.Type == dom.ElementNode {
						cands = append(cands, x)
					}
					return true
				})
				if c.Lead == '+' && len(c.Compounds) == 1 {
					break
				}
			}
		}
		for _, x := range cands {
			if matchFrom(c, len(c.Compounds)-1, x, e, false) {
				return true
			}
		}
	}
	return false
}

// Key is what an element must have to match c, for indexing rules: the
// rightmost compound's id ("#id"), a class (".c"), or tag; "" for any.
func (c *Complex) Key() string {
	cp := c.Compounds[len(c.Compounds)-1]
	for _, s := range cp.Simple {
		if s.Kind == SelID {
			return "#" + s.Name
		}
	}
	for _, s := range cp.Simple {
		if s.Kind == SelClass {
			return "." + s.Name
		}
	}
	return cp.Tag
}

// maxKeys is the most keys a selector's indexed by: one with more is
// tried on every element.
const maxKeys = 24

// Keys are what an element must have one of to match c, for indexing
// rules by: Key's, or where that's "" what the alternatives of an :is()
// or :where() must have, an attribute ("[name"), or a link's tags. None:
// any element may match.
func (c *Complex) Keys() []string {
	if k := c.Key(); k != "" {
		return []string{k}
	}
	cp := &c.Compounds[len(c.Compounds)-1]
	for i := range cp.Simple {
		s := &cp.Simple[i]
		if s.Kind != SelPseudo || s.Name != "is" && s.Name != "where" || len(s.Args) == 0 {
			continue
		}
		var keys []string
		for _, a := range s.Args {
			ks := a.Keys()
			if len(ks) == 0 {
				keys = nil
				break
			}
			for _, k := range ks {
				if !slices.Contains(keys, k) {
					keys = append(keys, k)
				}
			}
		}
		if len(keys) > 0 && len(keys) <= maxKeys {
			return keys
		}
	}
	for i := range cp.Simple {
		switch s := &cp.Simple[i]; {
		case s.Kind == SelAttr && !s.AnyNS:
			return []string{"[" + s.Name}
		case s.Kind == SelPseudo && (s.Name == "link" || s.Name == "visited" || s.Name == "any-link" || s.Name == "-webkit-any-link"):
			return []string{"a", "area"}
		}
	}
	return nil
}

// UsesState says whether matching c may depend on interactive state
// (:hover…), or :has() (a change below), for invalidation.
func (c *Complex) UsesState() bool {
	cps := c.Compounds
	if c.PartState != nil {
		cps = append(cps[:len(cps):len(cps)], *c.PartState)
	}
	for _, cp := range cps {
		for _, s := range cp.Simple {
			if s.Kind == SelPseudo {
				switch s.Name {
				case "hover", "active", "focus", "focus-visible", "focus-within", "checked", "indeterminate", "target", "has", "fullscreen", "picture-in-picture", "popover-open", "interest-source", "interest-target", "modal", "open", "active-view-transition", "active-view-transition-type":
					return true
				}
				for _, a := range s.Args {
					if a.UsesState() {
						return true
					}
				}
			}
		}
	}
	return false
}

// String writes the selector back as CSS (& written as :is()).
func (c *Complex) String() string {
	var sb strings.Builder
	if c.Lead != 0 && c.Lead != ' ' {
		sb.WriteString(string(c.Lead) + " ")
	}
	for i, cp := range c.Compounds {
		if i > 0 {
			if comb := c.Combinators[i-1]; comb == ' ' {
				sb.WriteByte(' ')
			} else {
				sb.WriteString(" " + string(comb) + " ")
			}
		}
		if c.Pseudo != "" && i == len(c.Compounds)-1 && cp.Any && len(cp.Simple) == 0 {
			break // (*::before is ::before)
		}
		sb.WriteString(cp.String())
	}
	if c.Pseudo != "" {
		sb.WriteString("::" + c.Pseudo)
		if a := c.PT; a.Current {
			sb.WriteString(":current")
		} else if a.Given() {
			sb.WriteByte('(')
			if !a.Any {
				sb.WriteString(Token{Kind: Ident, Value: a.Name}.String())
			} else if len(a.Classes) == 0 {
				sb.WriteByte('*')
			}
			for _, cl := range a.Classes {
				sb.WriteString("." + Token{Kind: Ident, Value: cl}.String())
			}
			sb.WriteByte(')')
			if a.Only {
				sb.WriteString(":only-child")
			}
		}
	}
	if c.Sub != "" {
		sb.WriteString("::" + c.Sub)
	}
	return sb.String()
}

func (cp Compound) String() string {
	var sb strings.Builder
	sb.WriteString(cp.Tag)
	for _, s := range cp.Simple {
		switch s.Kind {
		case SelID:
			sb.WriteString("#" + s.Name)
		case SelClass:
			sb.WriteString("." + s.Name)
		case SelAttr:
			sb.WriteString("[")
			if s.AnyNS {
				sb.WriteString("*|")
			}
			sb.WriteString(s.Name)
			if s.Op != "" {
				sb.WriteString(s.Op + Quote(s.Value))
				if s.CaseI {
					sb.WriteString(" i")
				}
			}
			sb.WriteString("]")
		case SelPseudo:
			sb.WriteString(":" + s.Name)
			switch {
			case s.Args != nil || s.Name == "is" || s.Name == "not" || s.Name == "where" || s.Name == "has":
				var parts []string
				for _, a := range s.Args {
					parts = append(parts, a.String())
				}
				if strings.HasPrefix(s.Name, "nth") {
					sb.WriteString("(" + strconv.Itoa(s.A) + "n+" + strconv.Itoa(s.B) + " of " + strings.Join(parts, ", ") + ")")
				} else {
					sb.WriteString("(" + strings.Join(parts, ", ") + ")")
				}
			case strings.HasPrefix(s.Name, "nth"):
				sb.WriteString("(" + strconv.Itoa(s.A) + "n+" + strconv.Itoa(s.B) + ")")
			case s.Lang != nil:
				sb.WriteString("(" + strings.Join(s.Lang, ", ") + ")")
			case s.Name == "dir":
				sb.WriteString("(" + s.Value + ")")
			}
		}
	}
	if sb.Len() == 0 {
		return "*"
	}
	return sb.String()
}

func elementNS(e *dom.Node) string {
	if e.Namespace == "" {
		return "html"
	}
	return e.Namespace
}

// setNS puts the selectors of cs in a namespace (a sheet's @namespace
// default): those of elements by type, and at the top those with no type
// at all, which are of any element in it.
func setNS(cs []*Complex, ns string, top bool) {
	for _, c := range cs {
		for i := range c.Compounds {
			cp := &c.Compounds[i]
			if !cp.Prefixed && (cp.Tag != "" || cp.Any || top) {
				cp.NS = ns
			}
			for j := range cp.Simple {
				setNS(cp.Simple[j].Args, ns, false)
			}
		}
	}
}

// namespaceName maps a namespace URL to the short names dom uses.
func namespaceName(url string) string {
	switch url {
	case "http://www.w3.org/1999/xhtml":
		return "html"
	case "http://www.w3.org/2000/svg":
		return "svg"
	case "http://www.w3.org/1998/Math/MathML":
		return "math"
	}
	if url == "" {
		return dom.NoNS
	}
	return url
}

// MayMatch says whether e could match the compound whatever its state
// and position: its type, ids, classes and attributes match, and its
// pseudo-classes are taken as matching.
func (cp *Compound) MayMatch(e *dom.Node) bool {
	if e == nil || e.Type != dom.ElementNode {
		return false
	}
	if cp.Tag != "" && cp.Tag != "*" && !strings.EqualFold(e.Tag, cp.Tag) {
		return false
	}
	for i := range cp.Simple {
		s := &cp.Simple[i]
		if s.Kind != SelPseudo {
			if !s.matches(e, nil) {
				return false
			}
			continue
		}
		switch s.Name {
		case "is", "where", "matches", "-webkit-any", "-moz-any":
			// e is the subject of one of them.
			ok := false
			for _, a := range s.Args {
				if len(a.Compounds) > 0 && a.Compounds[len(a.Compounds)-1].MayMatch(e) {
					ok = true
					break
				}
			}
			if !ok {
				return false
			}
		}
	}
	return true
}

// TagMayMatch says whether e's type allows the compound to match it.
func (cp *Compound) TagMayMatch(e *dom.Node) bool {
	return cp.Tag == "" || cp.Tag == "*" || strings.EqualFold(e.Tag, cp.Tag)
}

// Matches says whether element e matches the compound alone.
func (cp *Compound) Matches(e *dom.Node) bool {
	return e != nil && e.Type == dom.ElementNode && cp.matches(e, nil, false)
}

// validMatch says whether e matches :valid (want true) or :invalid: a
// candidate for constraint validation that is (isn't) valid, or a form
// or fieldset none of whose (some of whose) controls is invalid.
func validMatch(e *dom.Node, want bool) bool {
	d := e.Doc()
	if d == nil || d.Validity == nil {
		return want // (no validation: everything's valid)
	}
	if e.Namespace == "" && (e.Is(atom.Form) || e.Is(atom.Fieldset)) {
		bad := e.Find(func(x *dom.Node) bool {
			if x == e || x.Type != dom.ElementNode {
				return false
			}
			c, ok, _ := d.Validity(x)
			return c && !ok
		})
		return (bad == nil) == want
	}
	c, ok, _ := d.Validity(e)
	return c && ok == want
}

// Editable says whether e is editable content.
func Editable(e *dom.Node) bool { return editable(e) }

// editable says whether e is editable content: its nearest ancestor (or
// itself) with a contenteditable attribute says so ("", "true",
// "plaintext-only"; "false" says not).
func editable(e *dom.Node) bool {
	for p := e; p != nil && p.Type == dom.ElementNode; p = p.Parent {
		if p.HasAttr("contenteditable") {
			v := p.Attr("contenteditable")
			switch strings.ToLower(v) {
			case "", "true", "plaintext-only":
				return true
			case "false":
				return false
			}
		}
	}
	return false
}
