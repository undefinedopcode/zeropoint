package css

import (
	"errors"
	"regexp"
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
	// for the part element to match, or a pseudo-element with states of its
	// own (dom.IsCarousel), for its node to; nil without any.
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

// buttonSides are what ::scroll-button() takes, but for *.
var buttonSides = []string{"up", "down", "left", "right", "block-start", "block-end", "inline-start", "inline-end"}

// Given says whether there's an argument.
func (a *PTArg) Given() bool { return a.Any || a.Name != "" }

// Matches says whether the argument selects pseudo-element p.
func (a *PTArg) Matches(p *dom.PseudoElement) bool {
	if !a.Given() {
		return true // (::view-transition, which has none)
	}
	if p == nil || !a.Any && a.Name != p.Arg && a.Name != p.Also || a.Only && !p.Only {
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
	Raw string // as written, if that's otherwise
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
	Name  string // id, class, attribute name (lower case), pseudo-class name
	Raw   string // an attribute's name as written, if that's otherwise
	Op    string // attribute operator: "" (present), = ~= |= ^= $= *=
	Value string
	// CaseI and CaseS are the i and s flags.
	CaseI, CaseS bool
	// AnyNS: the attribute's in any namespace, or none ([*|name]).
	AnyNS bool
	// NS is the namespace it's in, with a prefix the sheet declares.
	NS string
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
	return parseList(ts, false, &selEnv{})
}

// selEnv is where a selector stands.
type selEnv struct {
	parent []*Complex        // the rule's it's nested in
	ns     map[string]string // the namespace prefixes declared
	anyNS  bool              // any prefix is taken (the sheet isn't known)
	inHas  bool              // in :has()'s arguments
	one    bool              // only compounds will do: in :host()'s arguments
	strict bool              // nothing's forgiven: @supports selector() asks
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
	return parseList(ts, true, &selEnv{parent: parent})
}

// ParseSelectorString parses a selector list from text, as scripts
// give one (querySelector, matches): with no namespaces declared, a
// prefix other than * or none (svg|rect, [xlink|href]) is an error, or
// in a function's arguments (:is()'s forgiving list) matches nothing.
func ParseSelectorString(s string) ([]*Complex, error) {
	return ParseSelectors(TrimWS(Tokenize(s)))
}

// ValidRuleSelector says whether s can be a style rule's selector (in a
// nested rule, if nested) of a sheet with namespace prefixes (nil: any):
// whether CSSOM's insertRule takes it.
func ValidRuleSelector(s string, nested bool, prefixes []string) bool {
	ts := TrimWS(Tokenize(s))
	if tooDeep(ts) {
		return false
	}
	env := &selEnv{anyNS: prefixes == nil}
	if prefixes != nil {
		env.ns = map[string]string{}
		for _, p := range prefixes {
			env.ns[p] = p
		}
	}
	if nested {
		env.parent = []*Complex{{Compounds: []Compound{{Any: true}}}}
	}
	_, err := parseList(ts, nested, env)
	return err == nil
}

// SupportsSelector says whether @supports selector(ts) holds: it's one
// selector, with nothing in it that's unknown.
func SupportsSelector(ts []Token) bool {
	if tooDeep(ts) {
		return false
	}
	sels, err := parseList(ts, false, &selEnv{strict: true})
	return err == nil && len(sels) == 1
}

// webkitParts are the ::-webkit- pseudo-elements browsers have (in rules,
// any name will do).
var webkitParts = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`calendar-picker-indicator color-swatch color-swatch-wrapper date-and-time-value datetime-edit
		datetime-edit-ampm-field datetime-edit-day-field datetime-edit-fields-wrapper datetime-edit-hour-field datetime-edit-millisecond-field
		datetime-edit-minute-field datetime-edit-month-field datetime-edit-second-field datetime-edit-text datetime-edit-week-field
		datetime-edit-year-field file-upload-button inner-spin-button input-placeholder media-controls media-text-track-container
		media-text-track-display meter-bar meter-even-less-good-value meter-inner-element meter-optimum-value meter-suboptimum-value
		progress-bar progress-inner-element progress-value resizer scrollbar scrollbar-button scrollbar-corner scrollbar-thumb scrollbar-track
		scrollbar-track-piece search-cancel-button slider-container slider-runnable-track slider-thumb
		textfield-decoration-container`) {
		webkitParts["-webkit-"+n] = true
	}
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
	return strings.HasPrefix(name, "-webkit-") || strings.HasPrefix(name, "-zp-")
}

// pseudoStates says pseudo-element name may have pseudo-classes: those of
// a user's doings with it.
func pseudoStates(name string) bool {
	switch name {
	case "file-selector-button", "details-content", "scroll-marker", "scroll-marker-group", "scroll-button", "picker", "selection":
		return true
	}
	return strings.HasPrefix(name, "-webkit-")
}

// subPseudo says pseudo-element name may be one of a ::part()'s or a
// ::slotted()'s.
func subPseudo(name string, part bool) bool {
	switch name {
	case "first-line", "first-letter":
		return part
	case "before", "after", "marker", "placeholder", "selection", "file-selector-button", "backdrop", "details-content":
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

func parseList(ts []Token, relative bool, env *selEnv) ([]*Complex, error) {
	var out []*Complex
	for _, part := range SplitTop(ts, Comma) {
		part = TrimWS(part)
		if len(part) == 0 {
			return nil, errSel
		}
		c, err := parseComplex(part, relative, env)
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
	ts []Token
	i  int
	*selEnv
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

func parseComplex(ts []Token, relative bool, env *selEnv) (*Complex, error) {
	p, parent := &selParser{ts: ts, selEnv: env}, env.parent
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
			if !knownPseudoElement(pseudo) || p.strict && strings.HasPrefix(pseudo, "-webkit-") && !webkitParts[pseudo] {
				return nil, errSel // (::example: one no browser knows)
			}
			switch pseudo {
			case "slotted":
				list, err := parseList(p.pseudoArgs, false, &selEnv{ns: p.ns, anyNS: p.anyNS, strict: p.strict})
				if err != nil || !oneCompound(list) {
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
			if pseudo == "scroll-button" {
				a := TrimWS(p.pseudoArgs)
				if !p.pseudoFn || len(a) != 1 {
					return nil, errSel
				}
				if c.PT.Any = a[0].Is('*'); !c.PT.Any {
					if c.PT.Name = strings.ToLower(a[0].Value); a[0].Kind != Ident || !slices.Contains(buttonSides, c.PT.Name) {
						return nil, errSel
					}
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
			if r := p.ts[p.i:]; pseudo == "selection" && len(r) == 2 && r[0].Kind == Colon && r[1].IsIdent("window-inactive") {
				last := &c.Compounds[len(c.Compounds)-1]
				last.Simple = append(last.Simple, Simple{Kind: SelPseudo, Name: "window-inactive"})
				p.i += 2
			}
			if HighlightPseudo(pseudo) && p.i < len(p.ts) {
				return nil, errSel // (nothing follows one)
			}
			if n := len(p.ts); (pseudo == "part" || pseudo == "slotted") && n-p.i > 2 && p.ts[n-3].Kind == Colon && p.ts[n-2].Kind == Colon && p.ts[n-1].Kind == Ident {
				if c.Sub = strings.ToLower(p.ts[n-1].Value); !subPseudo(c.Sub, pseudo == "part") {
					return nil, errSel
				}
				p.ts = p.ts[:n-3]
			}
			if pseudo == "part" && p.i < len(p.ts) {
				// ::part() takes pseudo-classes, of the part element.
				list, err := parseList(p.ts[p.i:], false, &selEnv{})
				if err != nil || len(list) != 1 || len(list[0].Compounds) != 1 || list[0].Pseudo != "" {
					return nil, errSel
				}
				for _, sm := range list[0].Compounds[0].Simple {
					if sm.Kind != SelPseudo || structural(sm.Name) {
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
			if r := p.ts[p.i:]; (pseudo == "before" || pseudo == "after") && len(r) == 3 && r[0].Kind == Colon && r[1].Kind == Colon && r[2].IsIdent("marker") {
				c.Pseudo += "::marker"
				p.i = len(p.ts)
			}
			if r := p.ts[p.i:]; pseudo == "column" && len(r) > 2 && r[0].Kind == Colon && r[1].Kind == Colon && r[2].IsIdent("scroll-marker") {
				p.i += 3
				pseudo = "scroll-marker"
				c.Pseudo = "column::scroll-marker"
			}
			if p.i < len(p.ts) {
				// Some have pseudo-classes, of the user's doings with
				// them: taken as those of the element they're of.
				if !pseudoStates(pseudo) {
					return nil, errSel
				}
				list, err := parseList(p.ts[p.i:], false, &selEnv{})
				if err != nil || len(list) != 1 || len(list[0].Compounds) != 1 || list[0].Pseudo != "" || list[0].Compounds[0].Tag != "" || list[0].Compounds[0].Any {
					return nil, errSel
				}
				last := &c.Compounds[len(c.Compounds)-1]
				own := strings.HasPrefix(pseudo, "scroll-") // (it has states of its own)
				for _, sm := range list[0].Compounds[0].Simple {
					if sm.Kind != SelPseudo || structural(sm.Name) {
						return nil, errSel
					}
					if !own {
						last.Simple = append(last.Simple, sm)
					}
				}
				if own {
					c.PartState = &list[0].Compounds[0]
				}
				p.i = len(p.ts)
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
		if p.one {
			return nil, errSel
		}
		c.Combinators = append(c.Combinators, comb)
	}
	if relative && parent != nil && !p.inHas && !p.nested && (c.Lead != 0 || !isScopeSelf(parent) || !usesScope(c)) {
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
	name := func() error { // (after a prefix)
		cp.Prefixed = true
		p.i++
		switch x := p.peek(); {
		case x.Kind == Ident:
			cp.named(x.Value)
		case !x.Is('*'):
			return errSel
		}
		p.i++
		return nil
	}
	var err error
	switch t := p.peek(); {
	case t.Kind == Ident:
		p.i++
		if n := p.peek(); n.Is('|') {
			if cp.NS, err = p.namespace(t.Value); err == nil {
				err = name()
			}
		} else {
			cp.named(t.Value)
		}
	case t.Is('*'):
		p.i++
		if n := p.peek(); n.Is('|') {
			err = name()
		} else {
			cp.Any = true
		}
	case t.Is('|'):
		cp.NS = dom.NoNS // |name: in no namespace
		err = name()
	}
	if err != nil {
		return cp, "", err
	}
	pseudo := ""
	for p.i < len(p.ts) {
		t := p.ts[p.i]
		switch {
		case t.Kind == Hash:
			if p.i++; !t.ID {
				return cp, "", errSel
			}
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
			s, err := p.attr(TrimWS(inner))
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

// named gives cp its type.
func (cp *Compound) named(s string) {
	if cp.Tag = dom.LowerASCII(s); cp.Tag != s {
		cp.Raw = s
	}
}

// namespace is the namespace prefix is declared as.
func (p *selParser) namespace(prefix string) (string, error) {
	if ns, ok := p.ns[prefix]; ok {
		return ns, nil
	}
	if p.anyNS {
		return "", nil
	}
	return "", errSel
}

// structural says pseudo-class name is of an element's place in its tree:
// no pseudo-element has it.
func structural(name string) bool {
	switch name {
	case "root", "empty", "scope", "has", "host", "host-context":
		return true
	}
	return strings.HasPrefix(name, "nth-") || strings.HasSuffix(name, "-child") || strings.HasSuffix(name, "-of-type")
}

// oneCompound says list is one compound selector, of an element.
func oneCompound(list []*Complex) bool {
	return len(list) == 1 && len(list[0].Compounds) == 1 && list[0].Pseudo == ""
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
	"modal": true, "fullscreen": true, "picture-in-picture": true, "playing": true, "paused": true, "open": true,
	"user-invalid": true, "user-valid": true, "-webkit-any-link": true, "host": true, "active-view-transition": true,
	"target-current": true, "target-before": true, "target-after": true,
	"seeking": true, "buffering": true, "stalled": true, "muted": true, "volume-locked": true,
	// Those that never match here: they're of things we haven't.
	"-webkit-full-screen": true, "current": true, "past": true, "future": true, "horizontal": true, "vertical": true,
	"decrement": true, "increment": true, "start": true, "end": true, "double-button": true, "single-button": true, "no-button": true,
	"corner-present": true, "window-inactive": true,
	"xr-overlay": true, "-webkit-drag": true, "-webkit-autofill-selected": true,
	// (the user agent's sheet's: a select, or its picker, with
	// appearance: base-select, and what's in one)
	"-zp-base-select": true, "-zp-base-picker": true, "-zp-in-base-picker": true, "-zp-list-box": true, "-zp-top-leaving": true,
}

func (p *selParser) pseudoFunc(name string, args []Token) (Simple, error) {
	name = strings.ToLower(name)
	s := Simple{Kind: SelPseudo, Name: name}
	in := *p.selEnv
	switch name {
	case "not", "is", "where", "-webkit-any":
		if name == "-webkit-any" {
			s.Name = "is"
		}
		// :is() and :where() forgive invalid selectors in their lists.
		var list []*Complex
		for _, t := range args {
			p.nested = p.nested || t.Is('&') && p.parent != nil
		}
		for _, part := range SplitTop(args, Comma) {
			part = TrimWS(part)
			c, err := parseComplex(part, false, &in)
			if err == nil && (c.Pseudo != "" || name == "-webkit-any" && len(c.Compounds) > 1) {
				err = errSel // (no pseudo-elements in these)
			}
			if err != nil {
				if name == "not" || name == "-webkit-any" || p.strict {
					return s, err
				}
				continue
			}
			list = append(list, c)
		}
		if len(list) == 0 && (name == "not" || name == "-webkit-any" || p.strict) {
			return s, errSel
		}
		s.Args = list
	case "has":
		if p.inHas {
			return s, errSel
		}
		for _, t := range args {
			p.nested = p.nested || t.Is('&') && p.parent != nil
		}
		list, err := parseList(args, true, &selEnv{parent: p.parent, ns: p.ns, anyNS: p.anyNS, inHas: true, strict: p.strict})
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
				if anb, of = TrimWS(args[:i]), TrimWS(args[i+1:]); len(of) == 0 || strings.HasSuffix(name, "of-type") {
					return s, errSel
				}
				break
			}
		}
		a, b, err := parseANB(anb)
		if err != nil {
			return s, err
		}
		s.A, s.B = a, b
		if of != nil {
			list, err := parseList(of, false, &in)
			if err != nil {
				return s, err
			}
			s.Args = list
		}
	case "lang":
		if args = TrimWS(args); len(args) != 1 || args[0].Kind != Ident {
			return s, errSel
		}
		s.Lang = []string{args[0].Value}
	case "dir":
		if len(args) != 1 || args[0].Kind != Ident {
			return s, errSel
		}
		s.Value = strings.ToLower(args[0].Value)
	case "host", "host-context":
		list, err := parseList(args, false, &selEnv{ns: p.ns, anyNS: p.anyNS, inHas: p.inHas, one: true, strict: p.strict})
		if err != nil || !oneCompound(list) {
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

var anbForm = regexp.MustCompile(`^(?:([+-]?\d+)|([+-]?\d*)n(?: ?([+-]) ?(\d+))?)$`)

// parseANB parses An+B (odd, even, 3, 2n+1, -n + 3…).
func parseANB(ts []Token) (int, int, error) {
	var sb strings.Builder
	for _, t := range ts {
		switch {
		case t.Kind == Whitespace:
			sb.WriteByte(' ')
		case t.Kind == Number || t.Kind == Dimension:
			if !t.Int {
				return 0, 0, errSel
			}
			if t.Sign {
				sb.WriteByte('+')
			}
			sb.WriteString(strconv.FormatFloat(t.Num, 'f', 0, 64) + t.Unit)
		case t.Kind == Ident:
			sb.WriteString(t.Value)
		case t.Is('+') || t.Is('-'):
			sb.WriteString(t.Value)
		default:
			return 0, 0, errSel
		}
	}
	s := strings.ToLower(sb.String())
	switch s {
	case "odd":
		return 2, 1, nil
	case "even":
		return 2, 0, nil
	}
	m := anbForm.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, errSel
	}
	// (Beyond an int's: the most there is.)
	num := func(s string) int {
		v, _ := strconv.ParseInt(s, 10, 32)
		return int(v)
	}
	if m[1] != "" {
		return 0, num(m[1]), nil
	}
	a, b := 1, 0
	switch m[2] {
	case "", "+":
	case "-":
		a = -1
	default:
		a = num(m[2])
	}
	if m[4] != "" {
		b = num(m[3] + m[4])
	}
	return a, b, nil
}

func (p *selParser) attr(ts []Token) (Simple, error) {
	s := Simple{Kind: SelAttr}
	if len(ts) == 0 {
		return s, errSel
	}
	i := 0
	// A namespace prefix: [ns|attr], [*|attr], [|attr].
	if len(ts) > 1 && ts[1].Is('|') && (ts[0].Kind == Ident || ts[0].Is('*')) && !(len(ts) > 2 && ts[2].Is('=')) {
		if i, s.AnyNS = 2, ts[0].Is('*'); !s.AnyNS {
			ns, err := p.namespace(ts[0].Value)
			if err != nil {
				return s, err
			}
			s.NS, s.AnyNS = ns, ns == ""
		}
	} else if ts[0].Is('|') {
		i = 1
	}
	if i >= len(ts) || ts[i].Kind != Ident {
		return s, errSel
	}
	if s.Name = dom.LowerASCII(ts[i].Value); s.Name != ts[i].Value {
		s.Raw = ts[i].Value
	}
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
		if len(TrimWS(ts[i+1:])) > 0 {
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
	if c.PartState != nil && c.Pseudo != "part" {
		for _, s := range c.PartState.Simple {
			sp = sp.add(s.specificity())
		}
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
	case "host", "host-context":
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
	return matchRel(c, i, e, scope, scope, host)
}

// matchRel is matchFrom, a relative selector's being of anchor.
func matchRel(c *Complex, i int, e, scope, anchor *dom.Node, host bool) bool {
	if !c.Compounds[i].matches(e, scope, host) {
		return false
	}
	if i == 0 {
		if anchor == nil || c.Lead == 0 {
			return true
		}
		return related(c.Lead, anchor, e)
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
		return p != nil && matchRel(c, i-1, p, scope, anchor, h)
	case ' ':
		for p, h := up(e); p != nil && p != e; p, h = up(p) {
			if anchor != nil && p == anchor && c.Lead != 0 {
				break // a relative selector stays below its anchor
			}
			if matchRel(c, i-1, p, scope, anchor, h) {
				return true
			}
			if h {
				break
			}
		}
		return false
	case '+':
		s := e.PrevElement()
		return s != nil && matchRel(c, i-1, s, scope, anchor, false)
	case '~':
		for s := e.PrevElement(); s != nil; s = s.PrevElement() {
			if matchRel(c, i-1, s, scope, anchor, false) {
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
		return e.Parent == anchor || e.Parent != nil && e.Parent.IsShadowRoot() && e.Parent.Host() == anchor
	case ' ':
		for p := e.Parent; p != nil; p = p.Parent {
			if p == anchor {
				return true
			}
			if p.IsShadowRoot() {
				return p.Host() == anchor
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
		return cp.ofHost(e, scope) == yes
	}
	if !cp.TagMayMatch(e) {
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
// document that's a scoping root.
func featureless(e *dom.Node, s *Simple, scope *dom.Node) bool {
	if scope != e || s.Kind != SelPseudo {
		return false
	}
	switch s.Name {
	case "scope":
		return true
	case "is", "where":
		for _, c := range s.Args {
			if len(c.Compounds) == 1 && c.Compounds[0].matches(e, scope, false) {
				return true
			}
		}
	}
	return false
}

// verdict is whether a shadow host, seen from inside its tree, is what a
// selector says: neither, of what can't be asked of it there. It has no
// name, class or place: only :host and its kin know it, and :not() of
// something else doesn't make it so.
type verdict int8

const (
	no verdict = iota
	neither
	yes
)

func (cp *Compound) ofHost(e, scope *dom.Node) verdict {
	if cp.Tag != "" || cp.Any || cp.Prefixed || len(cp.Simple) == 0 {
		return neither
	}
	if cp.NS != "" { // (it's as if * were written, unless there's :host)
		for i := range cp.Simple {
			if n := cp.Simple[i].Name; cp.Simple[i].Kind != SelPseudo || n != "host" && n != "host-context" {
				return neither
			}
		}
	}
	v := yes
	for i := range cp.Simple {
		v = min(v, cp.Simple[i].ofHost(e, scope))
	}
	return v
}

func (s *Simple) ofHost(e, scope *dom.Node) verdict {
	is := func(ok bool) verdict {
		if ok {
			return yes
		}
		return no
	}
	if s.Kind != SelPseudo {
		return neither
	}
	switch s.Name {
	case "scope":
		if scope == e {
			return yes
		}
	case "host", "host-context":
		return is(hostMatches(e, s))
	case "has":
		return is(hasMatch(e, s.Args, scope, true))
	case "is", "where", "not":
		v := no
		if len(s.Args) == 0 {
			break
		}
		for _, c := range s.Args {
			if len(c.Compounds) > 1 {
				v = max(v, neither)
			} else {
				v = max(v, c.Compounds[0].ofHost(e, scope))
			}
		}
		if s.Name == "not" {
			return yes - v
		}
		return v
	}
	return neither
}

// KnowsHost says whether the compound may match a shadow host seen from
// inside its tree.
func (cp *Compound) KnowsHost() bool {
	if cp.Tag != "" || cp.Any || cp.Prefixed {
		return false
	}
	for i := range cp.Simple {
		s := &cp.Simple[i]
		if s.Kind != SelPseudo {
			continue
		}
		switch s.Name {
		case "host", "host-context":
			return true
		case "is", "where", "not":
			for _, c := range s.Args {
				if len(c.Compounds) == 1 && c.Compounds[0].KnowsHost() {
					return true
				}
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
		id := e.ID()
		return id == s.Name || id != "" && len(id) == len(s.Name) && inQuirks(e) && dom.LowerASCII(id) == dom.LowerASCII(s.Name)
	case SelClass:
		if e.HasClass(s.Name) {
			return true
		}
		if inQuirks(e) {
			for _, c := range e.Classes() {
				if len(c) == len(s.Name) && dom.LowerASCII(c) == dom.LowerASCII(s.Name) {
					return true
				}
			}
		}
		return false
	case SelAttr:
		return attrMatches(e, s)
	}
	return pseudoMatches(e, s, scope)
}

func attrMatches(e *dom.Node, s *Simple) bool {
	name, fold := s.Name, false
	if e.Namespace != "" || s.Raw != "" && !inHTML(e) {
		if d := e.Doc(); d != nil && d.IsXML {
			if s.Raw != "" {
				name = s.Raw
			}
		} else {
			fold = true // (viewBox, which the parser gave its capitals)
		}
	}
	if s.AnyNS || s.NS != "" && s.NS != dom.NoNS {
		for i := range e.Attrs {
			a := &e.Attrs[i]
			local := a.Name
			if a.NS != "" {
				local = local[strings.IndexByte(local, ':')+1:]
			}
			if (local == name || fold && dom.LowerASCII(local) == name) && (s.AnyNS || namespaceName(a.NS) == s.NS) && attrIs(e, s, a.Value, a.NS != "") {
				return true
			}
		}
		return false
	}
	if e.HasAttr(name) {
		return attrIs(e, s, e.Attr(name), false)
	}
	if fold {
		for i := range e.Attrs {
			if a := &e.Attrs[i]; a.NS == "" && dom.LowerASCII(a.Name) == name {
				return attrIs(e, s, a.Value, false)
			}
		}
	}
	return false
}

// inQuirks says whether e's document is in quirks mode: ids and classes
// are matched without regard to case.
func inQuirks(e *dom.Node) bool {
	d := e.Doc()
	return d != nil && d.Quirks
}

// inHTML says whether e is an HTML element of an HTML document: its
// attributes are asked after without regard to case.
func inHTML(e *dom.Node) bool {
	d := e.Doc()
	return e.Namespace == "" && (d == nil || !d.IsXML)
}

// AttrFlips says whether e's attribute s is of (an attribute selector)
// going from old to value may have it match where it didn't, or not where
// it did. Either's "" for an attribute that isn't there, too.
func (s *Simple) AttrFlips(e *dom.Node, old, value string) bool {
	if s.Op == "" || s.Value == "" {
		return old == "" || value == ""
	}
	return attrIs(e, s, old, false) != attrIs(e, s, value, false)
}

// attrIs says whether an attribute's value v is as s has it; ns: it's in a
// namespace.
func attrIs(e *dom.Node, s *Simple, v string, ns bool) bool {
	if s.Op == "" {
		return true
	}
	want := s.Value
	if s.CaseI || !s.CaseS && !ns && caseInsensitiveAttr[s.Name] && inHTML(e) {
		v, want = dom.LowerASCII(v), dom.LowerASCII(want)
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
	"accept": true, "accept-charset": true, "align": true, "alink": true, "axis": true, "bgcolor": true, "charset": true,
	"checked": true, "clear": true, "codetype": true, "color": true, "compact": true, "declare": true, "defer": true, "dir": true,
	"direction": true, "disabled": true, "enctype": true, "face": true, "frame": true, "hreflang": true, "http-equiv": true,
	"lang": true, "language": true, "link": true, "media": true, "method": true, "multiple": true, "nohref": true, "noresize": true,
	"noshade": true, "nowrap": true, "readonly": true, "rel": true, "rev": true, "rules": true, "scope": true, "scrolling": true,
	"selected": true, "shape": true, "target": true, "text": true, "type": true, "valign": true, "valuetype": true, "vlink": true,
}

func isMedia(e *dom.Node) bool { return e.Namespace == "" && (e.Is(atom.Video) || e.Is(atom.Audio)) }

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
		return hasMatch(e, s.Args, scope, false)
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
	case "link", "any-link", "-webkit-any-link":
		return e.IsLink() && (s.Name != "link" || e.State&dom.Visited == 0)
	case "visited":
		return false // never: what a user visited isn't a page's business
	case "hover":
		return e.State&dom.Hover != 0
	case "active":
		return e.State&dom.Active != 0
	case "focus", "-moz-focusring":
		return e.State&dom.Focus != 0 || e.HostsFocus()
	case "focus-visible":
		return e.State&dom.FocusVisible != 0
	case "focus-within":
		found := false
		if d := e.Doc(); d != nil && d.FocusPart != nil {
			if e.Pseudo != nil && e.Pseudo.Name == "scroll-marker-group" {
				return e.Pseudo.Of == d.FocusPartIn && d.FocusPart.Pseudo.Name == "scroll-marker"
			}
			for x := d.FocusPartIn; x != nil; x = dom.FlatParentElement(x) {
				if x == e {
					return true
				}
			}
		}
		e.WalkShadow(func(x *dom.Node) bool {
			if found || x != e && x.State&dom.InTop != 0 {
				return false // (what's in the top layer isn't in what's under it)
			}
			found = x.State&dom.Focus != 0
			return !found
		})
		return found
	case "target":
		return e.State&dom.Target != 0
	case "target-current":
		return e.State&dom.TargetCurrent != 0
	case "target-before":
		return e.State&dom.TargetBefore != 0
	case "target-after":
		return e.State&dom.TargetAfter != 0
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
			f := e.FormOwner()
			return f != nil && f.RootOf().Find(func(x *dom.Node) bool { return submits(x) && x.FormOwner() == f }) == e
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
			f := e.FormOwner()
			return e.RootOf().Find(func(x *dom.Node) bool {
				return x.Is(atom.Input) && inputType(x) == "radio" && x.Attr("name") == e.Attr("name") && checked(x) && x.FormOwner() == f
			}) == nil
		}
		return false
	case "disabled":
		return dom.Disabled(e) || e.Pseudo != nil && e.Pseudo.Off
	case "enabled":
		return e.Pseudo != nil && e.Pseudo.Name == "scroll-button" && !e.Pseudo.Off || dom.IsFormControl(e) && !dom.Disabled(e)
	case "required":
		return (e.Is(atom.Input) || e.Is(atom.Select) || e.Is(atom.Textarea)) && e.HasAttr("required")
	case "optional":
		return (e.Is(atom.Input) || e.Is(atom.Select) || e.Is(atom.Textarea)) && !e.HasAttr("required")
	case "placeholder-shown":
		return textField(e) && e.HasAttr("placeholder") && fieldText(e) == ""
	case "read-write":
		return textField(e) && !e.HasAttr("readonly") && !dom.Disabled(e) || editable(e)
	case "read-only":
		return !(textField(e) && !e.HasAttr("readonly") && !dom.Disabled(e) || editable(e))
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
	case "playing":
		return isMedia(e) && e.State&dom.Playing != 0
	case "paused":
		return isMedia(e) && e.State&dom.Playing == 0
	case "seeking":
		return e.State&dom.Seeking != 0
	case "buffering":
		return e.State&dom.Buffering != 0
	case "muted":
		return isMedia(e) && (e.State&dom.Muted != 0 || e.State&dom.MediaTold == 0 && e.HasAttr("muted"))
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
	case "lang":
		lang := e.Lang(false)
		for _, l := range s.Lang {
			if langMatches(lang, l) {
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

// langMatches says whether language tag lang is want or one of its own
// (en-GB of en): Chrome's :lang() takes one name, without RFC 4647's
// wildcards.
func langMatches(lang, want string) bool {
	n := len(want)
	return n > 0 && want[0] != '*' && len(lang) >= n && dom.LowerASCII(lang[:n]) == dom.LowerASCII(want) && (len(lang) == n || lang[n] == '-')
}

// checked says whether a box is checked, or an option selected.
func checked(e *dom.Node) bool {
	switch {
	case e.Is(atom.Input):
		t := inputType(e)
		return (t == "checkbox" || t == "radio") && e.IsChecked()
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

// fieldText is what text control e holds: typed, or a script's, or else
// what its markup gives it.
func fieldText(e *dom.Node) string {
	if d := e.Doc(); d != nil && d.FieldText != nil {
		if s, ok := d.FieldText(e); ok {
			return s
		}
	}
	if e.Is(atom.Textarea) {
		return e.TextContent()
	}
	return e.Attr("value")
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
			if s.Tag == e.Tag && s.Namespace == e.Namespace {
				i++
			}
		}
		return i
	}
	for s := e.PrevElement(); s != nil; s = s.PrevElement() {
		if s.Tag == e.Tag && s.Namespace == e.Namespace {
			i++
		}
	}
	return i
}

// hasMatch says whether some element related to e as a relative selector
// says matches it; host: e's a shadow host, seen from inside its tree,
// which is what's below it.
func hasMatch(e *dom.Node, rel []*Complex, scope *dom.Node, host bool) bool {
	in := e
	if host {
		if in = e.Shadow(); in == nil {
			return false
		}
	}
	for _, c := range rel {
		var cands []*dom.Node
		switch c.Lead {
		case '>', ' ':
			for k := in.FirstChild; k != nil; k = k.Next {
				k.Walk(func(x *dom.Node) bool {
					if x.Type == dom.ElementNode {
						cands = append(cands, x)
					}
					return true
				})
			}
		case '+', '~':
			if host {
				break
			}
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
			if matchRel(c, len(c.Compounds)-1, x, scope, e, false) {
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
		case s.Kind == SelAttr && !s.AnyNS && (s.NS == "" || s.NS == dom.NoNS):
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
				case "hover", "active", "focus", "focus-visible", "focus-within", "checked", "indeterminate", "target", "target-current", "target-before", "target-after", "has", "fullscreen", "picture-in-picture", "popover-open", "interest-source", "interest-target", "modal", "open", "active-view-transition", "active-view-transition-type":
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
			if s.NS != "" && s.NS != dom.NoNS {
				sb.WriteString(s.NS + "|") // (told apart, by whoever goes by this)
			}
			if s.Raw != "" {
				sb.WriteString(s.Raw)
			} else {
				sb.WriteString(s.Name)
			}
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
				sm := &cp.Simple[j]
				setNS(sm.Args, ns, strings.HasPrefix(sm.Name, "host"))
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
	if !cp.TagMayMatch(e) || !cp.InNS(e) {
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

// InNS says whether e is in the namespace the compound is for, if it's
// for one.
func (cp *Compound) InNS(e *dom.Node) bool { return cp.NS == "" || cp.NS == elementNS(e) }

// TagMayMatch says whether e's type allows the compound to match it.
func (cp *Compound) TagMayMatch(e *dom.Node) bool {
	if cp.Tag == "" || cp.Tag == "*" {
		return true
	}
	if e.Tag == cp.Tag && cp.Raw == "" {
		return true
	}
	// In HTML documents case is nothing, but to an HTML element with
	// capitals (a script's making).
	if d := e.Doc(); d != nil && d.IsXML {
		return cp.Raw != "" && e.Tag == cp.Raw
	}
	return e.Tag == cp.Tag || e.Namespace != "" && dom.LowerASCII(e.Tag) == cp.Tag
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
		if bad == nil && e.Is(atom.Form) {
			for _, x := range e.FormOwns() {
				if c, ok, _ := d.Validity(x); c && !ok {
					return !want
				}
			}
		}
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
