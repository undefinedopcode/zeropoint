package css

import (
	"strings"
)

// Sheet is a parsed style sheet: its style rules flattened (nesting and
// conditional blocks resolved into each rule's conditions), and the other
// at-rules the engine uses.
type Sheet struct {
	// Implicit says it has an @scope without a start: its owner's parent.
	Implicit bool
	// Properties are the @property rules, in order.
	Properties []Property
	Rules      []*StyleRule
	Imports    []Import
	FontFaces  []FontFace
	Pages      []PageRule
	Keyframes  []Keyframes
	// Functions are the @function rules, in order.
	Functions []CustomFunction
	// PositionTry are the @position-try rules, in order.
	PositionTry []PositionTry
	// CounterStyles are the @counter-style rules, in order.
	CounterStyles []CounterStyle
	// FeatureValues are the @font-feature-values rules, in order.
	FeatureValues []FeatureValues
	// Layers are layer names in the order they were first named, which
	// orders them in the cascade.
	Layers []string
	// Named are where layers are named, in order: under conditions that
	// don't hold, one isn't made.
	Named []LayerName
}

// LayerName is a place naming a layer (its index in Sheet.Layers).
type LayerName struct {
	Layer int
	Media []MediaList
}

// Decl is a declaration: a property and its value's tokens.
type Decl struct {
	Name      string // lower case, except custom properties (--name) as written
	Value     []Token
	Important bool
}

// StyleRule is a style rule: its selectors, declarations, and the
// conditions it's under.
type StyleRule struct {
	Selectors []*Complex
	Decls     []Decl
	// Media are the media query lists of the @media blocks it's in; all
	// must match. Container are the @container rules it's in: all must
	// hold for an element.
	Media     []MediaList
	Container [][]ContainerQuery
	// Scope is the @scope it's in (nil: none).
	Scope *Scope
	// Starting says it's in @starting-style.
	Starting bool
	// Layer is its cascade layer's index in Sheet.Layers, or -1 for none.
	Layer int
}

// Import is an @import.
type Import struct {
	URL   string
	Media MediaList
	Layer string
	// After is how many of Sheet.Named come before it.
	After int
	// Cond are the conditions of where it was (an @import is only valid
	// at the top, so none, but kept for symmetry).
}

// FontFace is an @font-face rule's descriptors.
type FontFace struct {
	Decls []Decl
	Media []MediaList
	Layer int
}

// PageRule is an @page rule: which pages it's for ("" all of them), and
// what it says of them.
type PageRule struct {
	Selector string
	Decls    []Decl
	Media    []MediaList
}

// Keyframes is an @keyframes rule.
type Keyframes struct {
	Name   string
	Frames []Keyframe
	Media  []MediaList
	Layer  int
}

// PositionTry is an @position-try rule: a position option's name, and
// the declarations it puts in place of the element's (only the
// properties it may set).
type PositionTry struct {
	Name  string
	Decls []Decl
	Media []MediaList
	Layer int
}

// CounterStyle is an @counter-style rule: its name and descriptors.
type CounterStyle struct {
	Name  string
	Decls []Decl
	Media []MediaList
	Layer int
}

// counterStyleName says whether ts can name an @counter-style.
func counterStyleName(ts []Token) bool {
	if len(ts) != 1 || ts[0].Kind != Ident {
		return false
	}
	switch strings.ToLower(ts[0].Value) {
	case "none", "default", "initial", "inherit", "unset", "revert", "revert-layer",
		"decimal", "disc", "square", "circle", "disclosure-open", "disclosure-closed":
		return false
	}
	return true
}

// PositionTryProp says whether an @position-try rule takes property
// name: insets, margins, sizes, self-alignment, position-anchor and
// position-area.
func PositionTryProp(name string) bool {
	switch name {
	case "position-anchor", "position-area", "inset", "inset-block", "inset-inline",
		"top", "right", "bottom", "left", "margin", "margin-block", "margin-inline",
		"width", "height", "min-width", "min-height", "max-width", "max-height",
		"block-size", "inline-size", "min-block-size", "min-inline-size", "max-block-size", "max-inline-size",
		"align-self", "justify-self", "place-self":
		return true
	}
	for _, p := range []string{"inset-", "margin-"} {
		if strings.HasPrefix(name, p) {
			switch strings.TrimPrefix(name, p) {
			case "top", "right", "bottom", "left", "block-start", "block-end", "inline-start", "inline-end":
				return true
			}
		}
	}
	return false
}

// Keyframe is one of a @keyframes rule's blocks: at Offsets (0 to 1), and
// at Named ones, along a view timeline.
type Keyframe struct {
	Offsets []float64
	Named   []NamedOffset
	Decls   []Decl
}

// NamedOffset is At (0 to 1) through a view timeline's range Range
// (entry…).
type NamedOffset struct {
	Range string
	At    float64
}

// Options are what parsing a sheet needs to know.
type Options struct {
	// Supports answers @supports (prop: value) conditions; nil supports
	// everything.
	Supports func(prop string, value []Token) bool
	// OwnCounters lets @counter-style define decimal, disc and the like,
	// which only the browser's sheet may.
	OwnCounters bool
}

// Parse parses a style sheet.
func Parse(src string, o Options) *Sheet {
	p := &parser{sheet: &Sheet{}, opt: o, layerIdx: map[string]int{}}
	ts := Tokenize(src)
	p.rules(ts, ctx{layer: -1}, true)
	return p.sheet
}

// ParseDecls parses a declaration list: a style attribute.
func ParseDecls(src string) []Decl {
	p := &parser{sheet: &Sheet{}, layerIdx: map[string]int{}}
	decls, _ := p.block(Tokenize(src), ctx{layer: -1}, nil)
	return decls
}

// ParseDescriptors is ParseDecls for an at-rule's descriptors, among them
// unicode ranges.
func ParseDescriptors(src string) []Decl {
	p := &parser{sheet: &Sheet{}, layerIdx: map[string]int{}}
	decls, _ := p.block(TrimWS(Tokenize("{" + src))[1:], ctx{layer: -1}, nil)
	return decls
}

type parser struct {
	// ns is the sheet's default namespace for type selectors ("" none).
	ns       string            // the sheet's default namespace
	nss      map[string]string // and those with a prefix
	sheet    *Sheet
	opt      Options
	layerIdx map[string]int
	anon     int
	// imported: an @import has been; begun: a rule has that none may follow.
	// ruled: a rule has that no @namespace may.
	imported, begun, ruled bool
}

// ctx is where rules are: under which conditions, layer and parent
// selectors (for nesting).
type ctx struct {
	media     []MediaList
	container [][]ContainerQuery
	scope     *Scope
	starting  bool
	layer     int
	layerName string
	parent    []*Complex
	// depth is how many blocks in (rules nested, or in at-rules).
	depth int
}

// maxNesting is how deep blocks go: those deeper are left out (only a
// page out to break things nests that far).
const maxNesting = 128

func (c ctx) withMedia(m MediaList) ctx {
	c.media = append(c.media[:len(c.media):len(c.media)], m)
	return c
}

func (p *parser) layer(name string, media []MediaList) int {
	i := p.layerOf(name)
	p.sheet.Named = append(p.sheet.Named, LayerName{Layer: i, Media: media})
	return i
}

func (p *parser) layerOf(name string) int {
	if i, ok := p.layerIdx[name]; ok {
		return i
	}
	p.layerIdx[name] = len(p.sheet.Layers)
	p.sheet.Layers = append(p.sheet.Layers, name)
	return len(p.sheet.Layers) - 1
}

// rules consumes a list of rules.
func (p *parser) rules(ts []Token, c ctx, top bool) {
	for i := 0; i < len(ts); {
		t := ts[i]
		switch {
		case t.Kind == Whitespace || top && (t.Kind == CDO || t.Kind == CDC):
			i++
		case t.Kind == AtKeyword:
			i = p.atRule(ts, i, c)
		default:
			i = p.qualified(ts, i, c)
		}
	}
}

// prelude finds a rule's prelude from i: up to a top-level { (returns
// its index) or ; (block -1).
func prelude(ts []Token, i int) (end int, isBlock bool) {
	depth := 0
	for j := i; j < len(ts); j++ {
		switch ts[j].Kind {
		case Function, LParen, LBracket:
			depth++
		case RParen, RBracket, RBrace:
			depth = max(0, depth-1)
		case LBrace:
			if depth == 0 {
				return j, true
			}
			depth++
		case Semicolon:
			if depth == 0 {
				return j, false
			}
		}
	}
	return len(ts), false
}

func (p *parser) qualified(ts []Token, i int, c ctx) int {
	end, isBlock := prelude(ts, i)
	if !isBlock {
		return end + 1 // a stray declaration at the top: skipped
	}
	body, next := Block(ts, end)
	sels := p.selectors(TrimWS(ts[i:end]), c)
	if sels == nil {
		return next // an invalid selector drops the rule
	}
	p.begun = true
	p.ruled = true
	rc := c
	rc.parent = sels
	if rc.depth++; rc.depth > maxNesting {
		return next
	}
	decls, nested := p.block(body, rc, nil)
	if len(decls) > 0 {
		p.sheet.Rules = append(p.sheet.Rules, &StyleRule{Selectors: sels, Decls: decls, Media: c.media, Container: c.container, Scope: c.scope, Starting: c.starting, Layer: c.layer})
	}
	for _, n := range nested {
		n()
	}
	return next
}

// selectors parses a rule's selector list; nested in another rule, its
// selectors are relative to the parent's (& stands for them).
func (p *parser) selectors(pre []Token, c ctx) []*Complex {
	var sels []*Complex
	var err error
	if tooDeep(pre) {
		return nil
	}
	sels, err = parseList(pre, c.parent != nil, &selEnv{parent: c.parent, ns: p.nss})
	if err != nil {
		return nil
	}
	if p.ns != "" {
		setNS(sels, p.ns, true)
	}
	return sels
}

// block consumes a declaration block: declarations, and nested rules
// (returned as functions to run after the block's own rule is added, so
// rules keep their order).
func (p *parser) block(ts []Token, c ctx, _ any) ([]Decl, []func()) {
	var decls []Decl
	var nested []func()
	var run *StyleRule // the declarations since the last nested rule
	for i := 0; i < len(ts); {
		t := ts[i]
		switch t.Kind {
		case Whitespace, Semicolon:
			i++
			continue
		case AtKeyword:
			start := i
			run = nil
			end, isBlock := prelude(ts, i)
			next := min(end+1, len(ts)) // cut off at the end: to it
			if isBlock {
				_, next = Block(ts, end)
			}
			nc := c
			nested = append(nested, func() { p.atRule(ts[:next], start, nc) })
			i = next
			continue
		}
		end, isBlock := prelude(ts, i)
		if isBlock && strings.HasPrefix(ts[i].Value, "--") {
			// (a custom property's value may have a {} in it)
			if e := declEnd(ts, i); e > 0 {
				end, isBlock = e, false
			}
		}
		if isBlock {
			// A nested style rule.
			run = nil
			start := i
			_, next := Block(ts, end)
			nc := c
			if c.parent != nil {
				nested = append(nested, func() { p.qualified(ts[:next], start, nc) })
			}
			i = next
			continue
		}
		if d, ok := declaration(ts[i:end]); ok {
			switch {
			case len(nested) == 0 || c.parent == nil:
				decls = append(decls, d)
			case run != nil:
				run.Decls = append(run.Decls, d)
			default:
				// After a nested rule, declarations come after it.
				r := &StyleRule{Selectors: c.parent, Decls: []Decl{d}, Media: c.media, Container: c.container, Scope: c.scope, Starting: c.starting, Layer: c.layer}
				run = r
				nested = append(nested, func() { p.sheet.Rules = append(p.sheet.Rules, r) })
			}
		}
		i = end + 1
	}
	return decls, nested
}

// declaration parses name: value [!important].
func declaration(ts []Token) (Decl, bool) {
	ts = TrimWS(ts)
	if len(ts) < 2 || ts[0].Kind != Ident {
		return Decl{}, false
	}
	name := ts[0].Value
	j := 1
	for j < len(ts) && ts[j].Kind == Whitespace {
		j++
	}
	if j >= len(ts) || ts[j].Kind != Colon {
		return Decl{}, false
	}
	value := ts[j+1:]
	custom := strings.HasPrefix(name, "--")
	if !custom {
		name = strings.ToLower(name)
	}
	d := Decl{Name: name}
	// !important at the end.
	v := TrimWS(value)
	if n := len(v); n >= 2 && v[n-1].IsIdent("important") {
		k := n - 2
		for k >= 0 && v[k].Kind == Whitespace {
			k--
		}
		if k >= 0 && v[k].Is('!') {
			d.Important = true
			v = TrimWS(v[:k])
		}
	}
	if !custom && len(v) == 0 {
		return Decl{}, false
	}
	// Custom properties keep their tokens as written. The value is a
	// copy: a slice of the sheet's tokens would keep all of them (with
	// the selectors, names and spaces between) for as long as the sheet.
	d.Value = append([]Token(nil), v...)
	return d, true
}

func (p *parser) atRule(ts []Token, i int, c ctx) int {
	name := ts[i].Value
	end, isBlock := prelude(ts, i+1)
	pre := TrimWS(ts[i+1 : end])
	var body []Token
	next := end + 1
	if isBlock {
		body, next = Block(ts, end)
	}
	switch name {
	case "layer":
		p.begun = p.begun || isBlock || p.imported
		p.ruled = p.ruled || isBlock
	case "namespace":
		p.begun = true
	case "media", "supports", "container", "scope", "starting-style", "property", "font-face", "position-try", "function", "keyframes", "-webkit-keyframes",
		"page", "counter-style", "font-feature-values", "font-palette-values", "view-transition":
		p.begun = p.begun || isBlock
		p.ruled = p.ruled || isBlock
	}
	switch name {
	case "namespace":
		// @namespace [prefix] url
		prefix := ""
		if len(pre) > 0 && pre[0].Kind == Ident {
			prefix, pre = pre[0].Value, TrimWS(pre[1:])
		}
		ns, ok := "", len(pre) == 1 && (pre[0].Kind == String || pre[0].Kind == URL)
		if ok {
			ns = pre[0].Value
		} else if len(pre) > 0 && pre[0].Kind == Function && strings.EqualFold(pre[0].Value, "url") {
			arg, _ := Block(pre, 0)
			for _, a := range arg {
				if a.Kind == String {
					ns, ok = a.Value, true
				}
			}
		}
		switch {
		case !ok || isBlock || p.ruled || c.depth > 0 || c.parent != nil: // (it's only for the top of a sheet)
		case prefix == "":
			p.ns = namespaceName(ns)
		default:
			if p.nss == nil {
				p.nss = map[string]string{}
			}
			p.nss[prefix] = namespaceName(ns)
		}
	case "media":
		if isBlock {
			p.rulesOrBlock(body, c.withMedia(ParseMediaList(pre)))
		}
	case "supports":
		if isBlock && p.supports(pre) {
			p.rulesOrBlock(body, c)
		}
	case "container":
		if qs, ok := parseContainer(pre); ok && isBlock {
			nc := c
			nc.container = append(c.container[:len(c.container):len(c.container)], qs)
			p.rulesOrBlock(body, nc)
		}
	case "layer":
		if !isBlock {
			for _, part := range SplitTop(pre, Comma) {
				if n, ok := layerNameOK(part); ok {
					p.layer(c.qualify(n), c.media)
				}
			}
			break
		}
		lname, ok := layerNameOK(pre)
		if !ok && len(pre) > 0 {
			break
		}
		if lname == "" {
			p.anon++
			lname = "\x00anon" + string(rune('0'+p.anon%10)) + strings.Repeat("_", p.anon/10)
		}
		nc := c
		nc.layerName = c.qualify(lname)
		nc.layer = p.layer(nc.layerName, c.media)
		p.rulesOrBlock(body, nc)
	case "scope":
		if isBlock {
			if s, ok := parseScope(pre, c.parent, c.scope); ok {
				p.sheet.Implicit = p.sheet.Implicit || s.Start == nil
				nc := c
				nc.scope, nc.parent = s, scopeSelf
				p.rulesOrBlock(body, nc)
			}
		}
	case "starting-style":
		if isBlock && len(TrimWS(pre)) == 0 {
			nc := c
			nc.starting = true
			p.rulesOrBlock(body, nc)
		}
	case "property":
		if isBlock && (c.parent == nil || isScopeSelf(c.parent)) && len(pre) == 1 && pre[0].Kind == Ident && len(pre[0].Value) > 2 && strings.HasPrefix(pre[0].Value, "--") {
			p.sheet.Properties = append(p.sheet.Properties, property(pre[0].Value, body, c.media, c.layer))
		}
	case "function":
		if isBlock && (c.parent == nil || isScopeSelf(c.parent)) && len(pre) > 0 {
			p.sheet.Functions = append(p.sheet.Functions, CustomFunction{Prelude: pre, Body: p.functionBody(body, ctx{layer: -1}), Media: c.media, Layer: c.layer})
		}
	case "document", "-moz-document":
		if isBlock {
			p.rulesOrBlock(body, c)
		}
	case "import":
		if len(pre) == 0 || c.parent != nil || isBlock || p.begun {
			break
		}
		p.imported = true
		imp := Import{After: len(p.sheet.Named)}
		after := 1
		switch pre[0].Kind {
		case String, URL:
			imp.URL = pre[0].Value
		case Function:
			arg, n := Block(pre, 0)
			after = n
			if pre[0].Value == "url" {
				for _, a := range arg {
					if a.Kind == String {
						imp.URL = a.Value
					}
				}
			}
		}
		rest := TrimWS(pre[after:])
		if len(rest) > 0 && (rest[0].IsIdent("layer") || rest[0].Kind == Function && rest[0].Value == "layer") {
			if rest[0].Kind == Function {
				arg, n := Block(rest, 0)
				imp.Layer = layerName(arg)
				rest = TrimWS(rest[n:])
			} else {
				imp.Layer = "\x00import"
				rest = TrimWS(rest[1:])
			}
		}
		if len(rest) > 0 && rest[0].Kind == Function && rest[0].Value == "supports" {
			arg, n := Block(rest, 0)
			cond := TrimWS(arg)
			if len(cond) > 1 && cond[0].Kind == Ident && !cond[0].IsIdent("not") {
				cond = append(append([]Token{{Kind: LParen}}, cond...), Token{Kind: RParen}) // (a declaration)
			}
			if !p.supports(cond) {
				break
			}
			rest = TrimWS(rest[n:])
		}
		imp.Media = ParseMediaList(rest)
		if imp.URL != "" {
			p.sheet.Imports = append(p.sheet.Imports, imp)
		}
	case "font-face":
		if isBlock {
			decls, _ := p.block(body, ctx{layer: -1}, nil)
			p.sheet.FontFaces = append(p.sheet.FontFaces, FontFace{Decls: decls, Media: c.media, Layer: c.layer})
		}
	case "page":
		if isBlock && c.parent == nil {
			decls, _ := p.block(body, ctx{layer: -1}, nil)
			p.sheet.Pages = append(p.sheet.Pages, PageRule{Selector: strings.ToLower(strings.TrimSpace(Serialize(pre))), Decls: decls, Media: c.media})
		}
	case "position-try":
		if isBlock && len(pre) == 1 && pre[0].Kind == Ident && strings.HasPrefix(pre[0].Value, "--") {
			decls, _ := p.block(body, ctx{layer: -1}, nil)
			var kept []Decl
			for _, d := range decls {
				if !d.Important && PositionTryProp(d.Name) {
					kept = append(kept, d)
				}
			}
			p.sheet.PositionTry = append(p.sheet.PositionTry, PositionTry{Name: pre[0].Value, Decls: kept, Media: c.media, Layer: c.layer})
		}
	case "counter-style":
		if isBlock && (counterStyleName(pre) || p.opt.OwnCounters && len(pre) == 1) {
			decls, _ := p.block(body, ctx{layer: -1}, nil)
			p.sheet.CounterStyles = append(p.sheet.CounterStyles, CounterStyle{Name: pre[0].Value, Decls: decls, Media: c.media, Layer: c.layer})
		}
	case "font-feature-values":
		if isBlock {
			if f, ok := featureValues(pre, body); ok {
				f.Media, f.Layer = c.media, c.layer
				p.sheet.FeatureValues = append(p.sheet.FeatureValues, f)
			}
		}
	case "keyframes", "-webkit-keyframes", "-moz-keyframes":
		if isBlock && keyframesName(TrimWS(pre)) {
			k := p.keyframes(pre[0].Value, body)
			k.Media, k.Layer = c.media, c.layer
			p.sheet.Keyframes = append(p.sheet.Keyframes, k)
		}
	}
	return next
}

// qualify makes a layer name full inside the layer c is in.
func (c ctx) qualify(name string) string {
	if c.layerName == "" {
		return name
	}
	return c.layerName + "." + name
}

// KeyframesName is the name an @keyframes rule's prelude gives it.
func KeyframesName(prelude string) (string, bool) {
	ts := TrimWS(Tokenize(prelude))
	if !keyframesName(ts) {
		return "", false
	}
	return ts[0].Value, true
}

// KeyframeProp says whether a keyframe may set property name: any but the
// animation's own, but for what's said for each.
func KeyframeProp(name string) bool {
	switch name = strings.TrimPrefix(strings.ToLower(name), "-webkit-"); name {
	case "animation-timing-function", "animation-composition", "animation-timeline":
		return true
	}
	return !strings.HasPrefix(name, "animation")
}

// keyframesName says whether ts can name an @keyframes: a string, or an
// identifier that isn't a keyword everything has.
func keyframesName(ts []Token) bool {
	if len(ts) != 1 || ts[0].Value == "" {
		return false
	}
	switch strings.ToLower(ts[0].Value) {
	case "none", "default", "initial", "inherit", "unset", "revert", "revert-layer":
		return ts[0].Kind == String
	}
	return ts[0].Kind == String || ts[0].Kind == Ident
}

// layerNameOK is a layer's name, if ts is one: identifiers with dots
// between and nothing else.
func layerNameOK(ts []Token) (string, bool) {
	ts = TrimWS(ts)
	for i, t := range ts {
		if i%2 == 0 && t.Kind != Ident || i%2 == 1 && !t.Is('.') {
			return "", false
		}
	}
	return layerName(ts), len(ts)%2 == 1
}

func layerName(ts []Token) string {
	return strings.ReplaceAll(Serialize(TrimWS(ts)), " ", "")
}

// rulesOrBlock consumes a conditional block's contents: rules, or inside
// a style rule (nesting), declarations and rules.
func (p *parser) rulesOrBlock(body []Token, c ctx) {
	if c.depth++; c.depth > maxNesting {
		return
	}
	if c.parent == nil {
		p.rules(body, c, false)
		return
	}
	decls, nested := p.block(body, c, nil)
	if len(decls) > 0 {
		p.sheet.Rules = append(p.sheet.Rules, &StyleRule{Selectors: c.parent, Decls: decls, Media: c.media, Container: c.container, Scope: c.scope, Starting: c.starting, Layer: c.layer})
	}
	for _, n := range nested {
		n()
	}
}

func (p *parser) keyframes(name string, body []Token) Keyframes {
	k := Keyframes{Name: name}
	for i := 0; i < len(body); {
		if body[i].Kind == Whitespace {
			i++
			continue
		}
		end, isBlock := prelude(body, i)
		if !isBlock {
			i = end + 1
			continue
		}
		block, next := Block(body, end)
		var offs []float64
		var named []NamedOffset
		for _, part := range SplitTop(TrimWS(body[i:end]), Comma) {
			part = TrimWS(part)
			if len(part) >= 3 && part[0].Kind == Ident && part[1].Kind == Whitespace {
				if at := TrimWS(part[1:]); len(at) == 1 && at[0].Kind == Percentage {
					switch n := strings.ToLower(part[0].Value); n {
					case "cover", "contain", "entry", "exit", "entry-crossing", "exit-crossing", "scroll":
						named = append(named, NamedOffset{n, at[0].Num / 100})
					}
				}
				continue
			}
			if len(part) != 1 {
				continue
			}
			switch t := part[0]; {
			case t.IsIdent("from"):
				offs = append(offs, 0)
			case t.IsIdent("to"):
				offs = append(offs, 1)
			case t.Kind == Percentage:
				offs = append(offs, t.Num/100)
			}
		}
		decls, _ := p.block(block, ctx{layer: -1}, nil)
		if len(offs) > 0 || len(named) > 0 {
			k.Frames = append(k.Frames, Keyframe{Offsets: offs, Named: named, Decls: decls})
		}
		i = next
	}
	return k
}

// SupportsCondition evaluates an @supports condition given as text, as
// CSS.supports(cond) does: wrapped in parentheses if it doesn't parse
// as it is.
func SupportsCondition(cond string, o Options) bool {
	p := &parser{opt: o}
	ts := TrimWS(Tokenize(cond))
	if len(ts) > 0 && (ts[0].Kind == LParen || ts[0].IsIdent("not") || ts[0].Kind == Function) {
		return p.supports(ts)
	}
	return p.supports(append(append([]Token{{Kind: LParen}}, ts...), Token{Kind: RParen}))
}

// supports evaluates an @supports condition.
func (p *parser) supports(ts []Token) bool {
	return wellSaid(TrimWS(ts)) && p.supportsCond(ts)
}

// ConditionOK says whether cond can be an @supports rule's condition,
// whatever its answer.
func ConditionOK(cond string) bool { return wellSaid(TrimWS(Tokenize(cond))) }

// wellSaid says whether ts has a condition's form at its top: one thing in
// parentheses (or a function), or not and one, or several joined by and,
// or by or.
func wellSaid(ts []Token) bool {
	if len(ts) > 0 && ts[0].IsIdent("not") {
		ts = TrimWS(ts[1:])
		return len(ts) > 0 && !ts[0].IsIdent("not") && wellSaid(ts) && oneThing(ts)
	}
	op := ""
	for first := true; ; first = false {
		if len(ts) == 0 || ts[0].Kind != LParen && ts[0].Kind != Function {
			return false
		}
		_, next := Block(ts, 0)
		if ts = TrimWS(ts[next:]); len(ts) == 0 {
			return true
		}
		o := strings.ToLower(ts[0].Value)
		if ts[0].Kind != Ident || o != "and" && o != "or" || !first && o != op {
			return false
		}
		op, ts = o, TrimWS(ts[1:])
	}
}

func oneThing(ts []Token) bool {
	_, next := Block(ts, 0)
	return len(TrimWS(ts[next:])) == 0
}

func (p *parser) supportsCond(ts []Token) bool {
	ts = TrimWS(ts)
	if len(ts) == 0 {
		return false
	}
	if ts[0].IsIdent("not") {
		return !p.supportsCond(ts[1:])
	}
	// Split at top-level "and" / "or".
	var parts [][]Token
	var ops []string
	start, depth := 0, 0
	for i, t := range ts {
		switch t.Kind {
		case Function, LParen, LBracket:
			depth++
		case RParen, RBracket:
			depth--
		case Ident:
			if depth == 0 && (t.IsIdent("and") || t.IsIdent("or")) {
				parts = append(parts, ts[start:i])
				ops = append(ops, strings.ToLower(t.Value))
				start = i + 1
			}
		}
	}
	parts = append(parts, ts[start:])
	if len(parts) > 1 {
		v := p.supportsCond(parts[0])
		for i, op := range ops {
			if op == "and" {
				v = v && p.supportsCond(parts[i+1])
			} else {
				v = v || p.supportsCond(parts[i+1])
			}
		}
		return v
	}
	t := ts[0]
	switch {
	case t.Kind == LParen:
		inner, _ := Block(ts, 0)
		inner = TrimWS(inner)
		if len(inner) > 0 && (inner[0].Kind == LParen || inner[0].Kind == Function || inner[0].IsIdent("not")) {
			return p.supportsCond(inner)
		}
		d, ok := declaration(inner)
		if !ok {
			return false
		}
		if p.opt.Supports == nil {
			return true
		}
		return p.opt.Supports(d.Name, d.Value)
	case t.Kind == Function && t.Value == "selector":
		inner, _ := Block(ts, 0)
		return SupportsSelector(TrimWS(inner))
	case t.Kind == Function && t.Value == "font-format":
		// The formats the engine reads.
		inner, _ := Block(ts, 0)
		inner = TrimWS(inner)
		if len(inner) != 1 || inner[0].Kind != Ident {
			return false
		}
		switch strings.ToLower(inner[0].Value) {
		case "woff2", "woff", "truetype", "opentype", "collection":
			return true
		}
		return false
	case t.Kind == Function && t.Value == "font-tech":
		// The font technologies it renders (colour bitmaps, not COLR).
		inner, _ := Block(ts, 0)
		inner = TrimWS(inner)
		if len(inner) != 1 || inner[0].Kind != Ident {
			return false
		}
		switch strings.ToLower(inner[0].Value) {
		case "features-opentype", "features-aat", "variations", "color-cbdt", "color-sbix":
			return true
		}
		return false
	case t.Kind == Function && t.Value == "named-feature":
		inner, _ := Block(ts, 0)
		inner = TrimWS(inner)
		return len(inner) == 1 && inner[0].Kind == Ident && strings.EqualFold(inner[0].Value, "single-axis-scroll-container")
	case t.Kind == Function && t.Value == "at-rule":
		// The at-rules it takes.
		inner, _ := Block(ts, 0)
		inner = TrimWS(inner)
		if len(inner) != 1 || inner[0].Kind != AtKeyword {
			return false
		}
		switch strings.ToLower(inner[0].Value) {
		case "media", "supports", "container", "layer", "scope", "starting-style", "import", "font-face",
			"keyframes", "-webkit-keyframes", "namespace", "page", "property", "counter-style", "font-palette-values",
			"font-feature-values", "position-try", "view-transition", "function":
			return true
		}
		return false
	}
	return false
}
