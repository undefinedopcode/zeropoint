package style

import (
	"encoding/binary"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// Origin is where a style sheet comes from.
type Origin uint8

const (
	UA Origin = iota
	User
	Author
)

// decl is a declaration checked when its sheet was added: valid, or
// (with var()) to be checked when it's used.
type decl struct {
	name      string
	value     []css.Token
	important bool
	// pending marks a value with var() or env(), checked after
	// substitution.
	pending bool
	// ltr is the declaration's longhands for left-to-right text (nil if
	// pending); logical says they depend on the direction.
	ltr     []longhand
	logical bool
	// perEl: its value goes by the element itself (perElement).
	perEl bool
	refs  refs // the custom properties a pending one reads
}

// rule is one selector of a style rule, with its declarations.
type rule struct {
	// multi: it's indexed under several keys; tried is the last lookup it
	// was tried in, so that it's tried once.
	multi     bool
	tried     uint64
	sel       *css.Complex
	decls     []decl
	said      *css.StyleRule // what it's from, for Explain
	origin    Origin
	layer     int // index into Styler.layers, or -1
	order     int
	media     []css.MediaList
	container [][]css.ContainerQuery
	scope     *css.Scope
	implicit  *dom.Node // the scoping root of an @scope that names none
	starting  bool      // @starting-style's
	base      *url.URL
	tree      *dom.Node // the shadow tree it's from (nil: the document)
	active    bool
	// anc are hashes of what its selector's ancestors must have (the
	// ancestor filter's).
	anc []uint32
}

// Styler computes the styles of a document's elements.
type Styler struct {
	scheme string // the colour schemes the document's made for (scheme.go)
	// docBase resolves URLs in style attributes.
	docBase *url.URL

	cont containers
	// owner is what the sheet being added belongs to (an element, or a
	// tree's root for those it adopted).
	owner *dom.Node
	// starts: there are @starting-style rules; starting: they apply now.
	starts, starting bool
	regs             registry
	// attrsRead are the attributes attr() has read (lower case), sibRead
	// that sibling-index() or sibling-count() was: what goes by them.
	attrsRead map[string]bool
	// treeFrames are the shadow trees' @keyframes, and docFrames the
	// document's (Keyframes has any tree's).
	treeFrames map[*dom.Node]map[string]css.Keyframes
	docFrames  map[string]css.Keyframes
	// fns are the custom functions, by the tree they're defined in.
	fns     map[*dom.Node]map[string]*fnRule
	sibRead bool
	regRoot *Customs
	// forced are the custom properties of the element being computed, if
	// not its cascade's (it animates some).
	forced     *Customs
	forcedSize float32
	forcing    bool
	// pseudoName is the pseudo-element being computed (compute).
	pseudoName string
	// ImportOK, if set, says whether an @import may load (a page's
	// policies').
	ImportOK func(u string) bool
	// SheetFrom, if set, is where the sheet asked for at u came from in the
	// end (redirected): what's in it is by that.
	SheetFrom func(u *url.URL) *url.URL

	env    css.Env
	envSet bool
	// moved: the viewport has another size since the last Compute, and
	// flipped are the rules it turned on or off.
	moved   bool
	flipped []*rule
	// saw is what the style being computed has gone by, while seeing;
	// sawLoose what else went by it, and apart styles kept elsewhere, by
	// their elements (saw.go).
	seeing        bool
	saw, sawLoose sight
	apart         map[*dom.Node]sight
	seesView      func() // sees(sawView), made once
	rules         []*rule
	byKey         map[string][]*rule
	pseudo        map[string]map[string][]*rule
	// scopes are shadow trees' rules (and the document's ::part() and
	// ::slotted() ones, under nil).
	scopes map[*dom.Node]*scopeRules
	parsed map[string]*css.Sheet // sheets by text (Reuse keeps them)
	// loaded are the document's sheets LoadDocument took in, in order
	// (Restyles compares them).
	loaded []loadedSheet
	// imported are the sheets they imported.
	imported []sheetText
	// prepared are rules' checked declarations, by their declarations
	// (a sheet's rules, the same in the Stylers a page's sheets
	// changing makes one after another).
	prepared map[declsKey][]decl
	kfm      map[*dom.Node]kfMatch // (kfMatched's)
	// sheetSets are shadow trees' sheets' rules, made once and shared by
	// the trees that use them (a page's components use the same few).
	sheetSets map[sheetKey]*ruleSet
	layers    []string
	layerIdx  map[string]int
	layerOrd  []int
	conds     [][]css.MediaList // of at-rules other than style rules (EnvMoves)
	sheetSeq  int
	// defined are the layers of the at-rules that define names
	// (@keyframes, @property), by both.
	defined map[string]int
	order   int

	// Keyframes and FontFaces are the sheets' at-rules, for animation
	// and font loading.
	Keyframes map[string]css.Keyframes
	FontFaces []FontFaceRule
	// featureValues are the @font-feature-values rules' names, by family
	// (in lower case) and kind.
	featureValues map[string]map[string][]css.FeatureValue
	// Pages are the @page rules, for printing.
	Pages []css.PageRule
	// tries are the @position-try rules by name (the one that wins: the
	// later layer, unlayered last, then the later rule).
	tries map[string]*tryRule
	// docCounters are the document's @counter-style rules, counterStyles
	// the styles made of them and the browser's, as they're asked for.
	docCounters   map[string]*css.CounterStyle
	counterStyles map[counterKey]*CounterStyle

	// Metrics measures a font, for the units that are of it (ch, ex…);
	// nil, or not ok, uses estimates. MetricsUsed says it was asked: what
	// was styled depends on the fonts there are.
	Metrics func(f *Font) (FontUnits, bool)
	// MetricsUsed is for those asked but for an element's own style, which
	// says so itself (Style.measured).
	MetricsUsed bool
	// noting: styles being computed are elements', kept on them;
	// measuring is the one being, to note what it measures.
	noting    bool
	measuring *Style
	// Ahead, if set, is a sheet's text parsed ahead (ParseAhead), or nil.
	Ahead func(src string) *Ahead

	// rootFont and rootLH are the root element's font and line height.
	rootFont Font
	rootLH   LineHeight

	initial *Style
	rootFS  float32
	// rootZoom is the root's effective zoom (its font size has it).
	rootZoom float32
	quirks   bool
	body     *dom.Node // the <body> styled last, in quirks mode
	html     bool      // HTML documents\' own UA rules are in
	// stale is set when the rules changed: everything restyles.
	stale bool
	// Restyled counts elements styled, for tests of invalidation.
	Restyled int
	// Track keeps the elements restyled (when they had a style before) in
	// Changes, for the engine to work out what to lay out or paint again.
	Track bool
	// Reflowed are the elements taken out of the flow, or put back in it, by
	// their styles since they were last taken from here.
	Reflowed   []*dom.Node
	Changes    []Change
	trySeq     uint64 // counts the lookups in an index (rule.tried)
	customMemo map[string]customEntry
	// declMemo is the same by the declarations themselves (declKey), which
	// is quick to ask; declBuf is where its keys are made.
	declMemo   map[string]declEntry
	declBuf    []byte
	customDiff customDiffs // Compute's customsDiff answers
	filter     ancFilter
	shared     map[shareKey][]shareItem
	ebuf       []entry
	pt         *dom.PseudoElement // what matched matches for, if it has a node
	ptn        *dom.Node          // that node, if its states matter (matchedPseudo)
	depth      int                // the walk's
	// OnStyle, if set, is told of each element styled: its style before
	// (nil the first time) and after (for transitions and animations).
	OnStyle func(n *dom.Node, old, new *Computed)
	// InMotion, if set, says whether n is animated: its styles are kept
	// elsewhere too.
	InMotion func(n *dom.Node) bool

	// Hider, if set, says what the user has hidden (ads).
	Hider Hider

	idle   []idleRule  // rules none of whose declarations are known, for Explain
	onRule func(*rule) // told of each rule matched, for Explain

	within *within
	// withinFor is the rule count within was worked out for.
	withinFor int
	inv       *invIndex       // what changes can restyle (invalidate.go)
	invFor    int             // the rule count inv was worked out for
	only      map[string]bool // the properties the next compute takes (nil: all)
}

// Change is an element restyled: its computed style before and after.
type Change struct {
	Node     *dom.Node
	Old, New *Computed
	// Props, if set, are the only (longhand) properties Old and New may
	// differ in, their pseudo-elements' styles being the same (an
	// animation's step): what's to be done is worked out from them.
	Props []string
}

// FontFaceRule is an @font-face rule, with its sheet's address for its
// src URLs.
type FontFaceRule struct {
	css.FontFace
	Base *url.URL
	rank int
}

// Computed is an element's computed style, with its pseudo-elements'.
type Computed struct {
	*Style
	// Before, After and Marker are the generated boxes' styles, nil for
	// none.
	Before, After, Marker *Style
	// Check is a base-appearance option's ::checkmark, and Icon a
	// base-appearance select's ::picker-icon.
	Check, Icon *Style
	// Letter and Line are a block container's ::first-letter's and
	// ::first-line's, if they have rules.
	Letter, Line *Style
	// Backdrop is that of the ::backdrop under it, in the top layer.
	Backdrop *Style
	// Extras are its scroll markers' and buttons' (nil: none).
	Extras *Extras
	el     *dom.Node
	st     *Styler
	lazy   map[string]*Style
	// inlaid, if its style attribute's few values were put over a style
	// made without (inlined), are that and the style they made.
	inlaid [2]*Style
}

// generated are the styles of the boxes c's element generates (nil for
// those it doesn't).
func (c *Computed) generated() [8]*Style {
	return [...]*Style{c.Before, c.After, c.Marker, c.Check, c.Icon, c.Letter, c.Line, c.Backdrop}
}

// With is a Computed of style s with c's generated boxes.
func (c *Computed) With(s *Style) *Computed {
	return &Computed{Style: s, Before: c.Before, After: c.After, Marker: c.Marker, Check: c.Check, Icon: c.Icon, Letter: c.Letter, Line: c.Line, Backdrop: c.Backdrop, Extras: c.Extras, el: c.el, st: c.st}
}

// New is a Styler with the UA style sheet.
func New(env css.Env) *Styler {
	s := &Styler{env: env, envSet: true, byKey: map[string][]*rule{}, pseudo: map[string]map[string][]*rule{},
		layerIdx: map[string]int{}, Keyframes: map[string]css.Keyframes{}}
	in := *initialOnce()
	s.initial = &in
	s.AddSheet(uaSheet(), UA, nil, "")
	s.AddSheet(svgOnce(), UA, nil, "")
	s.AddSheet(mathOnce(), UA, nil, "")
	return s
}

// initialStyle is every property at its initial value, with the root's
// font.
func initialStyle() *Style {
	s := &Style{}
	c := &computer{s: s, parent: s, u: units{em: 16, rem: 16, vw: 0, vh: 0, ch: 8, ex: 8, lh: 19.2, rlh: 19.2}}
	s.Font = Font{Families: []string{"serif"}, Size: 16, Weight: 400, Style: "normal", Stretch: 100, kw: 1}
	s.Color = RGB8(0, 0, 0)
	c.cc.current = s.Color
	for _, p := range props {
		if p.name == "font-size" || p.name == "font-family" {
			continue
		}
		p.apply(c, p.initial)
		if b, ok := currentColorBit[p.name]; ok && p.inherited && kw(p.initial) == "currentcolor" {
			s.currentColors |= 1 << b // (what the root inherits)
		}
	}
	s.SVG, s.SVGOwn, s.SVGSized = nil, nil, 0 // (what's set: nothing is)
	c.s.TransformNone = false                 // (nothing said so)
	return s
}

// Env is the environment media queries and viewport units use.
func (st *Styler) Env() css.Env { return st.env }

// SetEnv changes the environment; the next Compute restyles what it
// affects (everything, simply).
func (st *Styler) SetEnv(env css.Env) {
	if env == st.env {
		return
	}
	if onlySize(env, st.env) {
		st.moved = true
	} else {
		st.stale = true
	}
	st.env = env
	for _, r := range st.rules {
		if len(r.media) == 0 {
			continue
		}
		if on := st.mediaMatch(r); on != r.active {
			r.active = on
			st.flipped = append(st.flipped, r)
		}
	}
}

func (st *Styler) mediaMatch(r *rule) bool {
	for _, m := range r.media {
		if !m.Matches(st.env) {
			return false
		}
	}
	return true
}

// layer is a layer name's index, adding it at the end if new.
func (st *Styler) layer(name string) int {
	if i, ok := st.layerIdx[name]; ok {
		return i
	}
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		st.layer(name[:i]) // (what it's in, named with it)
	}
	st.layerIdx[name] = len(st.layers)
	st.layers = append(st.layers, name)
	st.layerOrd = nil
	return len(st.layers) - 1
}

// layerOrder is where each layer comes: those in a layer before it
// (its own rules are stronger), in the order they were named.
func (st *Styler) layerOrder() []int {
	if st.layerOrd != nil {
		return st.layerOrd
	}
	kids := map[string][]int{}
	for i, name := range st.layers {
		up := ""
		if j := strings.LastIndexByte(name, '.'); j > 0 {
			up = name[:j]
		}
		kids[up] = append(kids[up], i)
	}
	ord, n := make([]int, len(st.layers)), 0
	var walk func(up string)
	walk = func(up string) {
		for _, i := range kids[up] {
			walk(st.layers[i])
			ord[i] = n
			n++
		}
	}
	walk("")
	st.layerOrd = ord
	return ord
}

// ruleSet is rules indexed for matching: by key, by pseudo-element,
// and those for a shadow tree's host (:host), for what's in its slots
// (::slotted()), and for parts of shadow trees in it (::part()).
type ruleSet struct {
	byKey   map[string][]*rule
	pseudo  map[string]map[string][]*rule
	host    []*rule
	slotted []*rule
	parts   []*rule
	n       int // (a sheet's: its rules, orders 0 to n-1)
	// counters are a shadow tree's sheet's @counter-style rules.
	counters map[string]*css.CounterStyle
}

var anyKey = []string{""}

// eachKeyed calls f with the rules in byKey that n may match: those of
// any element, and by its tag, its ID, its classes and its attributes.
// One that's under several of them comes more than once (rule.multi).
func eachKeyed(n *dom.Node, byKey map[string][]*rule, f func(rs []*rule)) {
	if len(byKey) == 0 {
		return
	}
	g := func(rs []*rule) {
		if len(rs) > 0 {
			f(rs)
		}
	}
	g(byKey[""])
	g(byKey[dom.LowerASCII(n.Tag)]) // (linearGradient: as selectors have it)
	quirks := false
	if d := n.Doc(); d != nil {
		quirks = d.Quirks
	}
	if id := n.ID(); id != "" {
		if quirks {
			id = dom.LowerASCII(id)
		}
		g(byKey["#"+id])
	}
	for _, c := range n.Classes() {
		if quirks {
			c = dom.LowerASCII(c)
		}
		g(byKey["."+c])
	}
	for i := range n.Attrs {
		g(byKey["["+dom.LowerASCII(n.Attrs[i].Name)])
	}
}

func newRuleSet() *ruleSet {
	return &ruleSet{byKey: map[string][]*rule{}, pseudo: map[string]map[string][]*rule{}}
}

// scopeRules are a tree's rules beyond the document's index: a shadow
// tree's sheets' (and, under nil, the document's ::part() rules).
type scopeRules struct {
	ruleSet
	sheets []scopedSheet
	from   []sheetKey // what sheets are, for Restyles
}

// scopedSheet is a sheet's shared rules in one tree: their orders there
// are base and on.
type scopedSheet struct {
	set  *ruleSet
	base int
}

type sheetKey struct {
	sh       *css.Sheet
	base     string
	implicit *dom.Node
}

func (st *Styler) scopeOf(scope *dom.Node) *scopeRules {
	if st.scopes == nil {
		st.scopes = map[*dom.Node]*scopeRules{}
	}
	sr := st.scopes[scope]
	if sr == nil {
		sr = &scopeRules{ruleSet: *newRuleSet()}
		if scope == nil {
			sr.byKey, sr.pseudo = st.byKey, st.pseudo
		}
		st.scopes[scope] = sr
	}
	return sr
}

// each calls fn with the tree's rule sets: its own, base 0 (their
// orders are the Styler's), and its sheets'.
func (sc *scopeRules) each(fn func(set *ruleSet, base int)) {
	fn(&sc.ruleSet, 0)
	for _, ss := range sc.sheets {
		fn(ss.set, ss.base)
	}
}

// forHost says whether c's subject may be a featureless :host, and
// whether it can be nothing else (its last compound has :host, :host() or
// :host-context()).
func forHost(c *css.Complex) (may, only bool) {
	cp := &c.Compounds[len(c.Compounds)-1]
	if !cp.KnowsHost() {
		return false, false
	}
	for _, s := range cp.Simple {
		if s.Kind == css.SelPseudo && (s.Name == "host" || s.Name == "host-context") {
			return true, true
		}
	}
	return true, false
}

// AddScopedSheet adds a shadow tree's sheet (its <style>s and <link>s,
// adoptedStyleSheets): its rules apply in that tree, and to its host and
// slotted elements through :host and ::slotted().
func (st *Styler) AddScopedSheet(sh *css.Sheet, base *url.URL, scope *dom.Node) {
	st.addSheet(sh, Author, base, "", scope)
}

// AddSheet adds a style sheet's rules after those already added. base
// resolves its URLs; layer puts it all in a cascade layer (an @import
// with layer()).
func (st *Styler) AddSheet(sh *css.Sheet, origin Origin, base *url.URL, layer string) {
	st.addSheet(sh, origin, base, layer, nil)
}

func (st *Styler) addSheet(sh *css.Sheet, origin Origin, base *url.URL, layer string, scope *dom.Node) {
	if scope == nil {
		set := &ruleSet{byKey: st.byKey, pseudo: st.pseudo}
		st.build(sh, origin, base, layer, nil, set, func() int { st.order++; return st.order })
		if len(set.parts) > 0 {
			sc := st.scopeOf(nil)
			sc.parts = append(sc.parts, set.parts...)
		}
		st.stale = true
		return
	}
	// A shadow tree's: the sheet's rules made once, for every tree that
	// uses it, each tree's orders for them a block of its own.
	k := sheetKey{sh: sh}
	if base != nil {
		k.base = base.String()
	}
	if sh.Implicit {
		k.implicit = st.implicitRoot(scope)
	}
	set := st.sheetSets[k]
	if set == nil {
		set = newRuleSet()
		st.build(sh, origin, base, layer, scope, set, func() int { set.n++; return set.n - 1 })
		if st.sheetSets == nil {
			st.sheetSets = map[sheetKey]*ruleSet{}
		}
		st.sheetSets[k] = set
	}
	sc := st.scopeOf(scope)
	sc.sheets = append(sc.sheets, scopedSheet{set: set, base: st.order + 1})
	sc.from = append(sc.from, k)
	st.order += set.n
	st.stale = true
}

// EnvMoves says whether env changes more than which rules apply: which
// @keyframes, @property or @font-face rules count, or the layers' order.
func (st *Styler) EnvMoves(env css.Env) bool {
	if env == st.env {
		return false
	}
	for _, m := range st.conds {
		for _, q := range m {
			if q.Matches(env) != q.Matches(st.env) {
				return true
			}
		}
	}
	return false
}

// build adds sh's rules to st.rules and indexes them in set, each's
// order from next. (A shadow tree's sheet is scoped: its ::slotted()
// and :host rules are kept apart.)
func (st *Styler) build(sh *css.Sheet, origin Origin, base *url.URL, layer string, scope *dom.Node, set *ruleSet, next func() int) {
	scoped := scope != nil
	st.sheetSeq++
	anon := "\x00anon" + strconv.Itoa(st.sheetSeq) + "-" // (each sheet's own)
	full := func(name string) string {
		name = strings.ReplaceAll(name, "\x00anon", anon)
		switch {
		case layer == "":
			return name
		case name == "":
			return layer
		}
		return layer + "." + name
	}
	holds := func(media []css.MediaList) bool {
		for _, m := range media {
			if !m.Matches(st.env) {
				return false
			}
		}
		return true
	}
	// layerAt is a rule's layer (its index in the sheet's).
	layerAt := func(i int) int {
		if i >= 0 {
			return st.layer(full(sh.Layers[i]))
		} else if layer != "" {
			return st.layer(layer)
		}
		return -1
	}
	cond := func(m []css.MediaList) {
		if len(m) > 0 {
			st.conds = append(st.conds, m)
		}
	}
	for _, x := range sh.Named {
		cond(x.Media)
	}
	for _, x := range sh.Properties {
		cond(x.Media)
	}
	for _, x := range sh.Keyframes {
		cond(x.Media)
	}
	for _, x := range sh.Functions {
		cond(x.Media)
	}
	for _, x := range sh.FontFaces {
		cond(x.Media)
	}
	for _, x := range sh.Pages {
		cond(x.Media)
	}
	if layer != "" {
		st.layer(layer)
	}
	for _, l := range sh.Named {
		if holds(l.Media) {
			st.layer(full(sh.Layers[l.Layer]))
		}
	}
	for _, sr := range sh.Rules {
		var decls []decl
		if origin == UA {
			decls = st.prepareOwn(sr)
		} else {
			decls = st.prepareRule(sr)
		}
		if len(decls) == 0 {
			if origin == Author && len(sr.Decls) > 0 {
				st.idle = append(st.idle, idleRule{sr, base, scope})
			}
			continue
		}
		li := -1
		if holds(sr.Media) {
			li = layerAt(sr.Layer)
		}
		for _, q := range sr.Container {
			st.asksOf(q)
		}
		for _, sel := range sr.Selectors {
			r := &rule{sel: sel, decls: decls, said: sr, origin: origin, layer: li, order: next(), media: sr.Media,
				container: sr.Container, scope: sr.Scope, starting: sr.Starting, base: base, tree: scope}
			if r.scope != nil && sh.Implicit {
				r.implicit = st.implicitRoot(scope)
			}
			st.starts = st.starts || r.starting
			r.active = st.mediaMatch(r)
			r.anc = ancestors(sel)
			host, only := forHost(sel)
			st.rules = append(st.rules, r)
			switch {
			case sel.Pseudo == "slotted":
				if scoped {
					set.slotted = append(set.slotted, r)
				}
				continue
			case sel.Pseudo == "part":
				set.parts = append(set.parts, r)
				continue
			case scoped && only:
				set.host = append(set.host, r)
				continue
			case scoped && (host || r.scope != nil):
				set.host = append(set.host, r) // (the host can be its scoping root)
			}
			m := set.byKey
			if sel.Pseudo != "" {
				if (strings.HasPrefix(sel.Pseudo, "scroll-") || strings.HasPrefix(sel.Pseudo, "column")) && origin != UA {
					CarouselSaid.Store(true)
				}
				if m = set.pseudo[sel.Pseudo]; m == nil {
					m = map[string][]*rule{}
					set.pseudo[sel.Pseudo] = m
				}
			}
			keys := sel.Keys()
			if len(keys) == 0 {
				keys = anyKey
			}
			r.multi = len(keys) > 1
			for _, key := range keys {
				if st.quirks && (key[:min(1, len(key))] == "#" || key[:min(1, len(key))] == ".") {
					key = dom.LowerASCII(key) // (they match in any case)
				}
				m[key] = append(m[key], r)
			}
		}
	}
	// Of at-rules defining one name, the last in the strongest layer
	// counts.
	wins := func(kind, name string, li int) bool {
		k := kind + name
		if old, ok := st.defined[k]; ok && st.layerRank(li, false, false) < st.layerRank(old, false, false) {
			return false
		}
		if st.defined == nil {
			st.defined = map[string]int{}
		}
		st.defined[k] = li
		return true
	}
	for _, p := range sh.Properties {
		if holds(p.Media) {
			if r, ok := propertyRule(p); ok && wins("@property ", p.Name, layerAt(p.Layer)) {
				st.addReg(p.Name, r)
			}
		}
	}
	for _, f := range sh.Functions {
		if holds(f.Media) {
			st.addFn(f, scope, func(name string) bool {
				return wins(fmt.Sprintf("@function %p ", scope), name, layerAt(f.Layer))
			})
		}
	}
	for _, k := range sh.Keyframes {
		if holds(k.Media) && wins(fmt.Sprintf("@keyframes %p ", scope), k.Name, layerAt(k.Layer)) {
			k.Media, k.Layer = nil, 0
			st.Keyframes[k.Name] = k
			if scope != nil {
				if st.treeFrames == nil {
					st.treeFrames = map[*dom.Node]map[string]css.Keyframes{}
				}
				if st.treeFrames[scope] == nil {
					st.treeFrames[scope] = map[string]css.Keyframes{}
				}
				st.treeFrames[scope][k.Name] = k
			} else {
				if st.docFrames == nil {
					st.docFrames = map[string]css.Keyframes{}
				}
				st.docFrames[k.Name] = k
			}
		}
	}
	for _, f := range sh.FeatureValues {
		if holds(f.Media) {
			st.addFeatureValues(f)
		}
	}
	for i := range sh.CounterStyles {
		r := &sh.CounterStyles[i]
		name := counterName(r.Name)
		if !holds(r.Media) || !wins(fmt.Sprintf("@counter-style %p ", scope), name, layerAt(r.Layer)) {
			continue
		}
		in := &st.docCounters
		if scoped {
			in = &set.counters
		}
		if *in == nil {
			*in = map[string]*css.CounterStyle{}
		}
		(*in)[name] = r
	}
	for _, pt := range sh.PositionTry {
		ok := true
		for _, m := range pt.Media {
			ok = ok && m.Matches(st.env)
		}
		if !ok {
			continue
		}
		li := layerAt(pt.Layer)
		if st.tries == nil {
			st.tries = map[string]*tryRule{}
		}
		r := &tryRule{decls: st.prepare(pt.Decls), layer: li, order: next()}
		if old := st.tries[pt.Name]; old == nil || st.layerRank(r.layer, false, false) >= st.layerRank(old.layer, false, false) {
			st.tries[pt.Name] = r
		}
	}
	for _, f := range sh.FontFaces {
		if holds(f.Media) {
			st.FontFaces = append(st.FontFaces, FontFaceRule{f, base, layerAt(f.Layer)})
		}
	}
	for _, p := range sh.Pages {
		if holds(p.Media) {
			st.Pages = append(st.Pages, p)
		}
	}
}

// scratch is a computer for checking values: what it computes is thrown
// away.
func (st *Styler) scratch() *computer {
	s := *st.initial
	return st.scratchIn(&s)
}

func (st *Styler) scratchIn(s *Style) *computer {
	return &computer{s: s, parent: st.initial, u: units{em: 16, rem: 16, vw: 8, vh: 6, ch: 8, ex: 8, lh: 19.2, rlh: 19.2}}
}

// scratches are styles for checking values in, used again: a page that moves
// things checks a few for each at every frame.
var scratches = sync.Pool{New: func() any { return &Style{} }}

// checker is scratch, in a style that's given back with done.
func (st *Styler) checker() (c *computer, done func()) {
	s := scratches.Get().(*Style)
	*s = *st.initial
	return st.scratchIn(s), func() {
		*s = Style{} // (holding on to nothing)
		scratches.Put(s)
	}
}

type declsKey struct {
	first *css.Decl
	n     int
}

// uaPrepared are the declarations of our own sheets' rules, prepared: the
// same in every page, and there's a Styler for each change of one's sheets.
var uaPrepared sync.Map // declsKey to []decl

func (st *Styler) prepareOwn(sr *css.StyleRule) []decl {
	if len(sr.Decls) == 0 {
		return nil
	}
	k := declsKey{&sr.Decls[0], len(sr.Decls)}
	if ds, ok := uaPrepared.Load(k); ok {
		return ds.([]decl)
	}
	ds := st.prepare(sr.Decls)
	uaPrepared.Store(k, ds)
	return ds
}

// prepareRule is prepare for a rule's declarations, made once.
func (st *Styler) prepareRule(sr *css.StyleRule) []decl {
	if len(sr.Decls) == 0 {
		return nil
	}
	k := declsKey{&sr.Decls[0], len(sr.Decls)}
	if ds, ok := st.prepared[k]; ok {
		return ds
	}
	ds := st.prepare(sr.Decls)
	if st.prepared == nil {
		st.prepared = map[declsKey][]decl{}
	}
	st.prepared[k] = ds
	return ds
}

// prepare checks declarations, dropping those that aren't valid.
func (st *Styler) prepare(in []css.Decl) []decl {
	var out []decl
	c, done := st.checker()
	defer done()
	if st.quirks {
		c.body = &st.initial.Color
	}
	for _, d := range in {
		if strings.HasPrefix(d.Name, "--") {
			out = append(out, decl{name: d.Name, value: d.Value, important: d.Important, perEl: perElement(d.Value)})
			continue
		}
		d.Value = meant.exact(d.Name, d.Value)
		if hasSubst(d.Value) || d.Name != "content" && hasAttrFn(d.Value) {
			if d.Name != "all" && expand(d.Name, css.Tokenize("initial"), "ltr") == nil {
				continue // not a property we know
			}
			if !fnsOK(d.Value) {
				continue
			}
			out = append(out, decl{name: d.Name, value: d.Value, important: d.Important, pending: true, perEl: perElement(d.Value), refs: refsIn(d.Value)})
			continue
		}
		if st.quirks {
			d.Value = quirked(d.Name, d.Value)
		}
		d.Value = nameRandom(d.Name, d.Value)
		ls, ok := st.check(c, d.Name, d.Value, "ltr")
		if !ok {
			continue
		}
		out = append(out, decl{name: d.Name, value: d.Value, important: d.Important, ltr: ls, logical: isLogical(d.Name), perEl: hasRandom(d.Value)})
	}
	return out
}

// check expands a declaration and tests each longhand's value.
func (st *Styler) check(c *computer, name string, v []css.Token, dir string) ([]longhand, bool) {
	if name == "all" {
		k := kw(v)
		if !isWide(k) {
			return nil, false
		}
		var ls []longhand
		for n := range props {
			if n != "direction" {
				ls = append(ls, longhand{n, v})
			}
		}
		sort.Slice(ls, func(i, j int) bool { return ls[i].name < ls[j].name })
		return ls, true
	}
	ls := expand(name, v, dir)
	if ls == nil {
		return nil, false
	}
	for _, l := range ls {
		if isWide(kw(l.value)) {
			continue
		}
		if !props[l.name].apply(c, l.value) {
			return nil, false
		}
	}
	return ls, true
}

func isLogical(name string) bool {
	return strings.Contains(name, "inline") || strings.Contains(name, "block") ||
		strings.Contains(name, "-start") || strings.Contains(name, "-end") && !strings.HasPrefix(name, "grid")
}

func hasSubst(v []css.Token) bool {
	for i, t := range v {
		if t.Kind == css.Function && substFn(v, i) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------ priority --

// entry is a matched declaration and its place in the cascade.
type entry struct {
	d      *decl
	origin Origin
	// rank orders origin and importance; inline marks a style attribute;
	// layer orders layers within the origin.
	rank int
	// ctx orders tree contexts: for normal declarations a shadow tree's
	// (:host, ::slotted()) lose to the element's own tree's, which lose
	// to an outer tree's (::part()); important ones the reverse.
	ctx    int
	inline bool
	layer  int
	spec   css.Specificity
	order  int
	base   *url.URL
	tree   *dom.Node // the shadow tree it's from (nil: the document)
	hops   int       // to its @scope's root (unscoped: none)
	rule   *decl     // its rule's first
	start  bool      // @starting-style's
	state  bool      // from a rule that asks for interactive state (:hover…)
	// own marks a declaration of the element's own (style attribute,
	// presentational hint): its style isn't shared.
	own bool
}

func (st *Styler) rank(origin Origin, important bool) int {
	if important {
		return 6 - int(origin) // important UA highest
	}
	return int(origin)
}

// layerRank orders a rule's layer: normal declarations in later layers
// win, and unlayered ones beat all; important ones the reverse.
func (st *Styler) layerRank(layer int, important bool, hint bool) int {
	n := len(st.layers)
	switch {
	case hint:
		if important {
			return n + 2
		}
		return 0
	case layer < 0:
		if important {
			return 0
		}
		return n + 1
	case important:
		return n - st.layerOrder()[layer]
	}
	return st.layerOrder()[layer] + 1
}

func less(a, b *entry) bool {
	if a.rank != b.rank {
		return a.rank < b.rank
	}
	if a.ctx != b.ctx {
		return a.ctx < b.ctx
	}
	if a.inline != b.inline {
		return b.inline
	}
	if a.layer != b.layer {
		return a.layer < b.layer
	}
	if a.spec != b.spec {
		return a.spec.Less(b.spec)
	}
	if a.hops != b.hops {
		return a.hops > b.hops // (the nearer scoping root wins)
	}
	return a.order < b.order
}

// matched collects the declarations that apply to n (or its
// pseudo-element), in cascade order, lowest first.
// The entries are in a buffer the next call reuses: done with them first.
func (st *Styler) matched(n *dom.Node, pseudo string) []entry {
	if n.Pseudo != nil && pseudo != "" { // (one of its own)
		return st.matched(n.Pseudo.Of, n.Pseudo.Name+"::"+pseudo)
	}
	if n.Pseudo != nil {
		return st.matchedPseudo(n)
	}
	out := st.ebuf[:0]
	defer func() { st.ebuf = out[:0] }()
	emit := func(r *rule, ctx, base, hops int) {
		if r.starting && !st.starting || r.sel.PT.Given() && !r.sel.PT.Matches(st.pt) || r.sel.PartState != nil && r.sel.Pseudo == pseudo && (st.ptn == nil || !r.sel.PartState.Matches(st.ptn)) || r.container != nil && !st.inContainer(n, r.container) {
			return
		}
		if st.onRule != nil && len(r.decls) > 0 {
			st.onRule(r)
		}
		for i := range r.decls {
			d := &r.decls[i]
			c := ctx
			if d.important {
				c = 2 - ctx
			}
			out = append(out, entry{d: d, origin: r.origin, rank: st.rank(r.origin, d.important), ctx: c,
				layer: st.layerRank(r.layer, d.important, false), spec: r.sel.Spec, order: base + r.order, base: r.base, tree: r.tree,
				state: r.sel.UsesState() || r.scope.UsesState(), hops: hops, start: r.starting, rule: &r.decls[0]})
		}
	}
	// tried says whether r has been, under another of its keys.
	tried := func(r *rule) bool {
		was := r.multi && r.tried == st.trySeq
		r.tried = st.trySeq
		return was
	}
	add := func(rs []*rule, base int) {
		for _, r := range rs {
			if !r.active || !r.mayMatch(&st.filter) || tried(r) {
				continue
			}
			if hops, ok := r.matches(n); ok {
				emit(r, 1, base, hops)
			}
		}
	}
	// The UA's and user's rules apply in every tree.
	addUA := func(rs []*rule) {
		for _, r := range rs {
			if r.origin == Author || !r.active || tried(r) || !r.sel.Matches(n) {
				continue
			}
			emit(r, 1, 0, unscoped)
		}
	}
	// Shadow trees: rules from n's own tree, then those that reach into
	// or out of it.
	own := dom.ShadowRootOf(n)
	if own != nil || len(st.scopes) > 0 {
		st.crossScope(n, pseudo, own, emit)
	}
	addIndex := func(byKey map[string][]*rule, pindex map[string]map[string][]*rule, base int) {
		if pseudo != "" {
			byKey = pindex[pseudo] // nil maps read as empty
		}
		st.trySeq++ // (a sheet that's in a tree twice counts twice)
		eachKeyed(n, byKey, func(rs []*rule) { add(rs, base) })
	}
	if own == nil {
		addIndex(st.byKey, st.pseudo, 0)
	} else {
		ua := st.byKey
		if pseudo != "" {
			ua = st.pseudo[pseudo]
		}
		st.trySeq++
		eachKeyed(n, ua, addUA)
		if sc := st.scopes[own]; sc != nil {
			sc.each(func(set *ruleSet, base int) { addIndex(set.byKey, set.pseudo, base) })
		}
	}
	if pseudo == "" {
		if st.Hider != nil && st.hidden(n, own != nil) {
			out = append(out, entry{d: hideDecl(), origin: User, rank: st.rank(User, true), ctx: 1, layer: st.layerRank(-1, true, false), hops: unscoped})
		}
		for _, d := range hints(n, st.env) {
			for _, cd := range st.prepare([]css.Decl{d}) {
				cd := cd
				out = append(out, entry{d: &cd, origin: Author, rank: st.rank(Author, false), ctx: 1, base: st.docBase, layer: st.layerRank(0, false, true), tree: own, own: true, hops: unscoped})
			}
		}
		if src := n.InlineStyle(); src != "" {
			for _, cd := range st.prepare(css.ParseDecls(src)) {
				cd := cd
				out = append(out, entry{d: &cd, origin: Author, rank: st.rank(Author, cd.important), ctx: 1, inline: true, base: st.docBase,
					layer: st.layerRank(-1, cd.important, false), tree: own, own: true, hops: unscoped})
			}
		}
		if n.Anim != nil {
			for _, p := range n.Anim.Props {
				for _, cd := range st.prepare([]css.Decl{{Name: p.Name, Value: css.TrimWS(css.Tokenize(p.Value))}}) {
					cd := cd
					out = append(out, entry{d: &cd, origin: Author, rank: st.rank(Author, false), ctx: 1, inline: true, base: st.docBase,
						layer: st.layerRank(-1, false, false), tree: own, own: true, hops: unscoped})
				}
			}
		}
	}
	sortEntries(out)
	return out
}

// sortEntries puts es in the cascade's order, those equal as they are.
func sortEntries(es []entry) {
	// (Few, and mostly in order: put in one by one.)
	for i := 1; i < len(es); i++ {
		if !less(&es[i], &es[i-1]) {
			continue
		}
		if len(es) > 64 {
			slices.SortStableFunc(es, func(a, b entry) int {
				switch {
				case less(&a, &b):
					return -1
				case less(&b, &a):
					return 1
				}
				return 0
			})
			return
		}
		e := es[i]
		j, _ := slices.BinarySearchFunc(es[:i], &e, func(x entry, e *entry) int {
			if less(e, &x) {
				return 1
			}
			return -1
		})
		copy(es[j+1:i+1], es[j:i])
		es[j] = e
	}
}

// crossScope adds the rules from other trees than n's own that match n:
// its shadow tree's :host rules, ::slotted() from the slots it's in, and
// ::part() from the trees its parts are exported to.
func (st *Styler) crossScope(n *dom.Node, pseudo string, own *dom.Node, emit func(r *rule, ctx, base, hops int)) {
	if r := n.Shadow(); r != nil {
		if sc := st.scopes[r]; sc != nil {
			sc.each(func(set *ruleSet, base int) {
				for _, ru := range set.host {
					if !ru.active || ru.sel.Pseudo != pseudo {
						continue
					}
					if ru.scope != nil {
						if hops, ok := ru.scope.MatchesHost(ru.sel, n, ru.implicit); ok {
							emit(ru, 0, base, hops)
						}
					} else if ru.sel.MatchesHost(n) {
						emit(ru, 0, base, unscoped)
					}
				}
			})
		}
	}
	// ::slotted() matches the flattened slottables: a slot assigned to
	// another slot isn't one (what's assigned to it is).
	for x := n; !dom.IsSlot(n); {
		slot := dom.AssignedSlot(x)
		if slot == nil {
			break
		}
		if sc := st.scopes[dom.ShadowRootOf(slot)]; sc != nil {
			sc.each(func(set *ruleSet, base int) {
				for _, ru := range set.slotted {
					if hops, ok := ru.matches(slot); ok && ru.active && ru.sel.Sub == pseudo && css.MatchesAny(ru.sel.PseudoArgs, n) {
						emit(ru, 0, base, hops)
					}
				}
			})
		}
		x = slot
	}
	if own == nil || !n.HasAttr("part") {
		return
	}
	names := strings.Fields(n.Attr("part"))
	for r := own; r != nil && len(names) > 0; {
		host := r.Host()
		outer := dom.ShadowRootOf(host)
		if sc := st.scopes[outer]; sc != nil {
			sc.each(func(set *ruleSet, base int) {
				for _, ru := range set.parts {
					if !ru.active || ru.sel.Sub != pseudo || !hasAll(names, ru.sel.Parts) || ru.sel.PartState != nil && !ru.sel.PartState.Matches(n) {
						continue
					}
					if hops, ok := ru.matches(host); ok {
						emit(ru, 2, base, hops)
					}
				}
			})
		}
		names = exported(host, names)
		r = outer
	}
}

func hasAll(have, want []string) bool {
	for _, w := range want {
		found := false
		for _, h := range have {
			if h == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// exported maps part names through a host's exportparts ("a, b: c"): the
// names they go by outside it.
func exported(host *dom.Node, names []string) []string {
	ep := host.Attr("exportparts")
	if ep == "" {
		return nil
	}
	var out []string
	for _, item := range strings.Split(ep, ",") {
		in, as, ok := strings.Cut(item, ":")
		in, as = strings.TrimSpace(in), strings.TrimSpace(as)
		if !ok {
			as = in
		}
		for _, n := range names {
			if n == in && as != "" {
				out = append(out, as)
			}
		}
	}
	return out
}

// ------------------------------------------------------------- compute --

// Compute brings the document's computed styles up to date: those of
// elements whose style is marked dirty, and of what inherits from a
// style that changed.
func (st *Styler) Compute(doc *dom.Document) {
	root := doc.DocumentElement()
	if st.moved && !st.stale && root != nil && !st.viewMoved(doc) {
		st.stale = true
	}
	st.moved, st.flipped = false, nil
	if st.quirks {
		if b := doc.Body(); b != st.body {
			st.body, st.stale = b, st.stale || st.body != nil // (tables have its colour)
		}
	}
	force := st.stale
	st.stale = false
	if root == nil {
		return
	}
	st.filter = ancFilter{on: true}
	clear(st.shared)
	st.customDiff = customDiffs{}
	defer func() { st.customDiff = nil }()
	st.walk(root, st.initial, nil, force, refs{})
	st.filter.on = false
	doc.Root.Dirty &^= dom.ChildStyleDirty
}

// walk is Compute for n and what's in it; moved are the custom properties
// it inherits that have changed, if its parent's style is otherwise as it
// was to it.
func (st *Styler) walk(n *dom.Node, parent *Style, parentEl *Computed, force bool, moved refs) {
	if n.Type != dom.ElementNode {
		n.Dirty &^= dom.StyleDirty | dom.ChildStyleDirty
		return
	}
	old, _ := n.Style.(*Computed)
	changed, inherit := false, false
	if moved != (refs{}) && !force && old != nil && n.Dirty&dom.StyleDirty == 0 && !st.handed(n, old, parent, moved) {
		n.Dirty |= dom.StyleDirty
	}
	sel := baseOf(n)
	if force || old == nil || n.Dirty&dom.StyleDirty != 0 {
		was := dom.State(0)
		if sel != nil {
			was = sel.State
		}
		c := st.computeElement(n, parent, parentEl)
		if sel != nil {
			if st.pickered(n, sel) || (was^sel.State)&dom.BasePicker != 0 {
				force = true // (what's in it is styled otherwise)
			}
		} else if dom.IsDetails(n) {
			dom.SetDetailsContent(n)
			dom.Inner(n).Dirty |= dom.StyleDirty // (its rules are the element's)
			n.Dirty |= dom.ChildStyleDirty
		}
		// Unchanged custom properties keep their map: what inherits it
		// then sees the same one (and its memo hits).
		if old == nil {
			changed = true
		} else {
			diff := customsDiff(old.Custom, c.Custom, st.customDiff)
			if len(diff) == 0 && c.Custom != nil {
				c.Custom = old.Custom
			}
			if old.Style.refs == allRefs {
				moved = refs{} // (it sets some: what it had is in old)
			}
			moved = moved.with(refsNamed(diff))
			// (style() queries ask about containers' own)
			changed = moved != (refs{}) && st.cont.style || !inheritedSame(&old.Inherited, &c.Inherited) || old.Display != c.Display
		}
		// What it is as a container bears on anything below.
		if old != nil && st.UsesContainers() && (old.ContainerType != c.ContainerType ||
			old.SaidValue("container-name") != c.SaidValue("container-name") || st.cont.style && old.Custom != c.Custom ||
			st.cont.fonts && c.ContainerType != "" && c.ContainerType != "normal" && (old.LineHeight != c.LineHeight || !inheritedSame(&old.Inherited, &c.Inherited))) {
			force = true
		}
		// The root's font size and line height are what rem and rlh are of,
		// anywhere below: new ones restyle them all, not only where inherited
		// values change.
		if old != nil && n.Parent != nil && n.Parent.Type == dom.DocumentNode && (old.Font.Size != c.Font.Size || old.LineHeight != c.LineHeight) {
			force = true
		}
		if st.quirks && old != nil && old.Color != c.Color && n.Is(atom.Body) {
			force = true // (the tables in it have its colour)
		}
		if st.Track && old != nil {
			st.Changes = append(st.Changes, Change{Node: n, Old: old, New: c})
		}
		if st.OnStyle != nil {
			st.OnStyle(n, old, c)
		}
		if old != nil && old.OutOfFlow() != c.OutOfFlow() && old.Display.Kind != DisplayNone && c.Display.Kind != DisplayNone {
			st.Reflowed = append(st.Reflowed, n)
		}
		inherit = old != nil && !changed
		n.Style = c
		n.MarkBox()
		old = c
	}
	n.Dirty &^= dom.StyleDirty
	if p := dom.Inner(n); p != nil {
		p.Dirty |= n.Dirty & dom.ChildStyleDirty // (marks go by the tree)
	}
	if n.Parent != nil && n.Parent.Type == dom.DocumentNode {
		// What rem is of below, restyled now or not (a Styler made anew
		// for a sheet added hasn't styled the root itself).
		st.rootFS, st.rootFont, st.rootLH = old.Font.Size, old.Font, old.LineHeight
		st.rootZoom = old.EffectiveZoom()
	}
	if st.depth >= dom.MaxDepth {
		// Deeper than any page goes (a script's doing): what's in it
		// isn't styled, so isn't shown (nor laid out, recursing).
		n.Dirty &^= dom.ChildStyleDirty
		return
	}
	if inherit && !force {
		// What its children have by the inherit keyword.
		dom.FlatChildren(n, func(k *dom.Node) {
			if c := Of(k); c != nil && c.Style.saw&inheritsOwn != 0 {
				k.Dirty |= dom.StyleDirty
				n.Dirty |= dom.ChildStyleDirty
			}
		})
	}
	if changed || force || moved != (refs{}) || n.Dirty&dom.ChildStyleDirty != 0 {
		st.depth++
		defer func() { st.depth-- }()
		st.filter.push(n, 1)
		defer st.filter.push(n, -1)
		// Blockification goes by the box's parent: through display:
		// contents (a slot's, say) to what's above it.
		lp := old
		if old.Display.Kind == DisplayContents {
			lp = parentEl
		}
		dom.FlatChildren(n, func(k *dom.Node) {
			if changed && k.Type == dom.ElementNode {
				k.Dirty |= dom.StyleDirty
			}
			st.walk(k, old.Style, lp, force, moved)
		})
	}
	n.Dirty &^= dom.ChildStyleDirty
}

// Of is n's computed style (after Compute), or nil.
func Of(n *dom.Node) *Computed {
	c, _ := n.Style.(*Computed)
	return c
}

// ComputeOne computes n's style on its own (its ancestors already
// computed): for getComputedStyle on a detached or dirty node.
func (st *Styler) ComputeOne(n *dom.Node) *Computed {
	parent := st.initial
	var pc *Computed
	p := dom.FlatParentElement(n)
	if p == nil {
		p = n.ParentElement()
	}
	if p != nil {
		if pc = Of(p); pc == nil {
			pc = st.ComputeOne(p)
		}
		parent = pc.Style
	}
	// The box's parent, for blockification: through display: contents.
	lp := pc
	for q := p; lp != nil && lp.Display.Kind == DisplayContents; {
		if q = dom.FlatParentElement(q); q == nil {
			lp = nil
		} else if lp = Of(q); lp == nil {
			lp = st.ComputeOne(q)
		}
	}
	return st.computeElement(n, parent, lp)
}

func (st *Styler) computeElement(n *dom.Node, parent *Style, parentEl *Computed) *Computed {
	st.Restyled++
	defer st.note(true)()
	var c *Computed
	defer st.seesFor(func(saw sight) { c.Style.saw |= saw })()
	root := n.Parent != nil && n.Parent.Type == dom.DocumentNode
	es := st.matched(n, "")
	s, base := st.inlined(n, es, parent, parentEl, root)
	if s == nil {
		s = st.ruled(n, es, parent, parentEl, root)
	}
	if s.PositionTryFallbacks != "none" && s.PositionTries == nil && st.tries != nil {
		back := st.note(false)
		st.positionTries(n, es, parent, root, s)
		back()
	}
	c = &Computed{Style: s, el: n, st: st}
	if base != nil {
		c.inlaid = [2]*Style{base, s}
	}
	if st.based(n, s) || n.State&dom.TopLeaving != 0 && !lingers(n, s) {
		return st.computeElement(n, parent, parentEl)
	}
	if s.Display.Kind != DisplayNone && (n.Pseudo == nil || dom.IsDetailsContent(n)) {
		c.Before = st.pseudoStyle(n, "before", s)
		c.After = st.pseudoStyle(n, "after", s)
		if hasLetter(s) && !s.Display.Math {
			c.Letter, c.Line = st.pseudoStyle(n, "first-letter", s), st.pseudoStyle(n, "first-line", s)
		}
		if s.Display.ListItem {
			c.Marker = st.pseudoStyle(n, "marker", s)
			if c.Marker == nil {
				c.Marker = st.compute(n, nil, s, false)
				c.Marker.TextTransform = "none"
				st.fixMarker(c.Marker, s)
			}
		}
		if n.Is(atom.Select) && n.State&dom.BaseSelect != 0 && !dom.ListBox(n) {
			c.Icon = st.pseudoStyle(n, "picker-icon", s)
		}
		if n.Is(atom.Option) && inBasePicker(n) {
			c.Check = st.pseudoStyle(n, "checkmark", s)
		}
		if n.State&dom.InTop != 0 {
			c.Backdrop = st.pseudoStyle(n, "backdrop", s)
		}
		if CarouselSaid.Load() {
			c.Extras = st.extras(n, s, root)
		}
	}
	for _, p := range c.generated() {
		if p != nil {
			s.refs = s.refs.with(p.refs)
		}
	}
	for _, p := range c.Extras.Made() {
		s.refs = s.refs.with(p.refs)
	}
	if n.Parent != nil && n.Parent.Type == dom.DocumentNode {
		st.rootFS, st.rootFont, st.rootLH = s.Font.Size, s.Font, s.LineHeight
		st.rootZoom = s.EffectiveZoom()
	}
	return c
}

// ruled is the style es give n: one made before for another they give the
// same, if there is.
func (st *Styler) ruled(n *dom.Node, es []entry, parent *Style, parentEl *Computed, root bool) *Style {
	s := st.sharedStyle(n, es, parent, root)
	if s == nil {
		s = st.compute(n, es, parent, root)
		// Blockify the children of flex and grid containers.
		if parentEl != nil && blockifies(parentEl.Display) {
			s.Display = s.Display.blockify()
		}
		if parentEl != nil {
			crossways(s, parentEl.Style)
			if k := s.Display.Kind; s.Display.TableInternal() && k != DisplayTableCell && k != DisplayTableCaption {
				s.WritingMode = parentEl.Style.WritingMode // (they have none of their own)
			}
		}
		if s.Display.Kind == DisplayRubyText && (parentEl == nil || parentEl.Display.Kind != DisplayRuby) {
			s.Display.Kind = DisplayInline
		}
		if !attrContent(n, s) { // (its own attribute's text)
			st.share(n, es, parent, root, s)
		}
	}
	return s
}

// lingers says whether n, leaving the top layer, stays there a while,
// styled s: its overlay transitions. It's TopLeaving no longer if not.
func lingers(n *dom.Node, s *Style) bool {
	on := false
	for _, t := range s.Transitions() {
		if t.Property == "overlay" {
			on = t.Discrete && t.Duration+t.Delay > 0
		}
	}
	if !on {
		n.State &^= dom.TopLeaving
	}
	return on
}

// note sets noting, till what it returns is called.
func (st *Styler) note(on bool) (back func()) {
	was := st.noting
	st.noting = on
	return func() { st.noting = was }
}

// attrContent puts n's attributes' text for the attr()s in s's content; it
// says whether there were any.
func attrContent(n *dom.Node, s *Style) bool {
	any := false
	for i, it := range s.Content {
		if it.Kind == "attr" {
			if !any {
				s.Content, any = append([]ContentItem(nil), s.Content...), true
			}
			s.Content[i] = ContentItem{Kind: "text", Text: n.Attr(it.Name)}
		}
	}
	own := false
	for i, it := range s.AltItems {
		if it.Kind == "attr" {
			if !own {
				s.AltItems, own, any = append([]ContentItem(nil), s.AltItems...), true, true
			}
			s.AltItems[i] = ContentItem{Kind: "text", Text: n.Attr(it.Name)}
		}
	}
	return any
}

// pseudoStyle is a pseudo-element's style, nil if no rules make one
// (before and after need content).
func (st *Styler) pseudoStyle(n *dom.Node, name string, el *Style) *Style {
	defer st.originIn(el)()
	es := st.matched(n, name)
	if len(es) == 0 {
		return nil
	}
	if name == "marker" {
		// (a list's items have mostly the one style, and so have their markers)
		st.pseudoName = name
		s := st.sharedStyle(n, es, el, false)
		if st.pseudoName = ""; s != nil {
			return s
		}
	}
	s := st.computePseudo(n, name, es, el)
	itemized(s, el, name)
	switch name {
	case "before", "after", "checkmark", "picker-icon":
		if s.Content == nil || s.Display.Kind == DisplayNone {
			// (it goes by its custom properties all the same: they may
			// give it content yet)
			el.refs = el.refs.with(s.refs)
			return nil
		}
		attrContent(n, s)
	case "marker":
		if st.fixMarker(s, el); s.Content == nil && len(s.AltItems) == 0 {
			st.pseudoName = name
			st.share(n, es, el, false, s)
			st.pseudoName = ""
		}
	case "placeholder": // (these aren't for it to say)
		s.WritingMode, s.Direction, s.TextOrientation = el.WritingMode, el.Direction, el.TextOrientation
	}
	return s
}

// itemized blockifies s, pseudo-element name's of an element styled el,
// where it's a flex or grid container's item.
func itemized(s, el *Style, name string) {
	switch name {
	case "before", "after", "checkmark", "picker-icon":
		crossways(s, el)
		if blockifies(el.Display) {
			s.Display = s.Display.blockify()
		}
	}
}

// crossways makes an inline box, styled s, with another writing mode than
// the box it's in, styled in, an inline block.
func crossways(s, in *Style) {
	if s.Display.Kind == DisplayInline && s.WritingMode != in.WritingMode {
		s.Display.Kind = DisplayInlineBlock
	}
}

// blockifies says whether a box with display d makes its children blocks,
// items: a flex or grid container, but for -webkit-box, whose inline
// children stay so (together, they're an item).
func blockifies(d Display) bool {
	switch d.Kind {
	case DisplayFlex, DisplayInlineFlex, DisplayGrid, DisplayInlineGrid:
		return !d.WebkitBox
	}
	return d.Math
}

// FlexOrGrid says whether what's styled s is a flex or grid container.
func FlexOrGrid(s *Style) bool {
	switch s.Display.Kind {
	case DisplayFlex, DisplayInlineFlex, DisplayGrid, DisplayInlineGrid:
		return true
	}
	return false
}

// fixMarker has s, a marker's style, say what markers have whatever's said:
// one outside its item, styled el, keeps its spaces and its line.
func (st *Styler) fixMarker(s, el *Style) {
	if el.ListStylePosition != "inside" {
		s.WhiteSpaceCollapse, s.TextWrap = "preserve", "nowrap"
	}
	s.TextIndent, s.IndentHangs, s.IndentEach = Length{}, false, false
	s.Display = Display{Kind: DisplayInline}
	s.Position = "static"
	s.Float = "none"
}

// Pseudo is the style of another pseudo-element (first-line,
// first-letter, placeholder, selection), nil if no rules style it.
func (c *Computed) Pseudo(name string) *Style {
	if c.lazy == nil {
		c.lazy = map[string]*Style{}
	}
	if s, ok := c.lazy[name]; ok {
		return s
	}
	back, seen := c.st.note(true), c.st.seesFor(func(saw sight) { c.Style.saw |= saw })
	s := c.st.pseudoStyle(c.el, name, c.Style)
	seen()
	back()
	c.lazy[name] = s
	return s
}

// winner is the value a longhand ends up with.
type winner struct {
	value []css.Token
	base  *url.URL
	prev  *winner // what it won over, for revert and revert-layer
	layer layerID
	tree  *dom.Node // its rule's (a shadow root; nil: the document's)
	ua    bool
	state bool // from a rule that asks for interactive state
}

// layerID is the cascade layer a declaration is in: its important
// declarations' too.
type layerID struct {
	origin Origin
	ctx    int
	layer  int
	inline bool
	rule   *decl // the rule it's of (its first declaration)
}

func (st *Styler) layerOf(e *entry) layerID {
	id := layerID{e.origin, e.ctx, e.layer, e.inline, e.rule}
	if e.d.important {
		id.ctx, id.layer = 2-e.ctx, len(st.layers)+1-e.layer
	}
	return id
}

// reverting says whether keyword k takes a property back to what it was
// before a rule, layer or origin.
func reverting(k string) bool { return k == "revert" || k == "revert-layer" || k == "revert-rule" }

// reverted says whether revert (or revert-layer) in a declaration of
// layer from takes away one in layer id too.
func (from layerID) reverted(id layerID, k string) bool {
	if k == "revert" {
		return id.origin >= from.origin
	}
	if k == "revert-layer" {
		id.rule = from.rule
	}
	return id == from
}

func (st *Styler) compute(n *dom.Node, es []entry, parent *Style, root bool) *Style {
	s := &Style{Inherited: parent.Inherited, Reset: st.initial.Reset}
	only, pseudo := st.only, st.pseudoName
	st.only, st.pseudoName = nil, ""
	was := st.measuring
	if st.measuring = nil; st.noting {
		st.measuring = s
	}
	defer func() { st.measuring = was }()
	s.Custom = st.customParent(parent.Custom).inherited()
	s.refs = refsOf(es)

	// Custom properties first: other values use them.
	fontCycle := false // the font size goes by one that goes by it
	var own map[string][]css.Token
	var reverts []int
	up := st.customParent(parent.Custom)
	key := st.declKey(es, up)
	known, kept := st.declMemo[string(key)]
	if kept {
		s.Custom = known.m
	}
	for i := range es {
		if len(key) == 0 || kept {
			break
		}
		d := es[i].d
		if !strings.HasPrefix(d.name, "--") {
			continue
		}
		if own == nil {
			own = map[string][]css.Token{}
		}
		own[d.name] = d.value
		if k := kw(d.value); reverting(k) {
			reverts = append(reverts, i)
		}
	}
	for _, i := range reverts {
		// (one that won: the value of what it takes the property back to)
		name := es[i].d.name
		v := own[name]
		if k := kw(v); !reverting(k) {
			continue
		}
		j := len(es)
		v, j = st.revertTo(es, name, v, j)
		if j < 0 {
			delete(own, name) // (unset: the parent's)
		} else {
			own[name] = v
		}
	}
	var env *customEnv
	if own != nil {
		env = &customEnv{st: st, n: n, es: es, parent: parent, root: root}
		env.sx = st.substFor(env)
		if st.fns != nil && env.sx != nil {
			for i := range es {
				if d := es[i].d; strings.HasPrefix(d.name, "--") && (env.trees != nil || es[i].tree != env.sx.tree) {
					if env.trees == nil {
						env.trees = map[string]*dom.Node{}
						for _, e := range es[:i] {
							env.trees[e.d.name] = env.sx.tree
						}
					}
					env.trees[d.name] = es[i].tree
				}
			}
		}
		s.Custom = st.customsOnce(own, up, env)
		fontCycle = env.cycle
		if st.fns == nil && len(reverts) == 0 && !env.used && !env.cycle && (env.sx == nil || !env.sx.used) {
			if st.declMemo == nil || len(st.declMemo) > 4096 {
				st.declMemo = map[string]declEntry{}
			}
			e := declEntry{m: s.Custom, parent: up}
			for i := range es {
				if d := es[i].d; strings.HasPrefix(d.name, "--") {
					e.keep = append(e.keep, d)
				}
			}
			st.declMemo[string(st.declKey(es, up))] = e
		}
	}
	if st.forcing {
		s.Custom = st.forced
	}

	// Direction and writing mode, for logical properties.
	dir := parent.Direction
	for i := len(es) - 1; i >= 0; i-- {
		if d := es[i].d; d.name == "direction" {
			if k := kw(d.value); k == "ltr" || k == "rtl" {
				dir = k
			}
			break
		}
	}
	wm := writingMode(es, parent)
	if wm != "" && wm != "horizontal-tb" {
		dir += "/" + wm // (logical properties map by it too)
	}

	var sx *substCtx // (made when a value needs it)

	// The winning value of each longhand.
	win := map[string]*winner{}
	set := func(name string, v []css.Token, e *entry) {
		win[name] = &winner{value: v, base: e.base, prev: win[name], layer: st.layerOf(e), tree: e.tree, ua: e.origin == UA, state: e.state}
	}
	unset := css.Tokenize("unset")
	for i := range es {
		e := &es[i]
		d := e.d
		if strings.HasPrefix(d.name, "--") {
			continue
		}
		ls := d.ltr
		if d.pending {
			if sx == nil {
				if env == nil {
					env = &customEnv{st: st, n: n, es: es, parent: parent, root: root}
				}
				env.lookup = s.Custom.Get
				sx = st.substFor(env)
			}
			sx.env.prop, sx.tree, sx.env.fontAt = d.name, e.tree, 0
			if d.name == "font-size" || d.name == "font" {
				sx.env.fontAt = 1
			}
			v, ok := substitute(d.value, s.Custom, sx, 0)
			if !ok || tainted(v) && fetchesTaint(v) {
				for _, name := range longhandsOf(d.name, dir) {
					set(name, unset, e)
				}
				continue
			}
			c := st.scratch()
			if st.quirks {
				v = quirked(d.name, v)
			}
			v = nameRandom(d.name, v)
			if ls, ok = st.check(c, d.name, v, dir); !ok {
				for _, name := range longhandsOf(d.name, dir) {
					set(name, unset, e)
				}
				continue
			}
		} else if d.logical && dir != "ltr" {
			ls = expand(d.name, d.value, dir)
		}
		for _, l := range ls {
			if only != nil && !only[l.name] {
				continue
			}
			set(l.name, l.value, e)
		}
	}

	if fontCycle && win["font-size"] != nil {
		win["font-size"] = &winner{value: unset}
	}

	c := &computer{s: s, parent: parent, root: root}
	if st.quirks && n.Is(atom.Table) {
		c.body = st.bodyColor(n)
	}
	c.u = units{scale: float64(st.env.Scale), em: float64(parent.Font.Size), fu: st.fontUnits(&parent.Font, root), rem: float64(st.rootSize(root)), vw: st.env.Width / 100, vh: st.env.Height / 100, seesView: st.viewSeer()}
	c.u.el, c.u.upright = n, wm != "" && wm != "horizontal-tb"
	c.u.cq = func() (float64, float64) { return st.containerUnits(n) }
	// lh and rlh in font-size and line-height are the parent's (the
	// initial values', for the root).
	st.lines(&c.u, parent.LineHeight, parent.Font.Size, root)
	c.cc = colorCtx{current: parent.Color, dark: st.env.Dark, u: &c.u}

	s.currentColors = parent.currentColors & inheritedCurrentColors()
	apply := func(name string) {
		w := win[name]
		if w == nil {
			return
		}
		p := props[name]
		v := w.value
		k := kw(v)
		defer s.noteCurrentColor(name, k, p, parent)
		c.base = w.base
		for reverting(k) {
			from := w.layer
			for w = w.prev; w != nil && from.reverted(w.layer, k); {
				w = w.prev
			}
			if w == nil {
				k = "unset"
				break
			}
			v, c.base = w.value, w.base
			k = kw(v)
		}
		if !s.AuthorBox && w != nil && boxProp(name) {
			for a := w; a != nil && !s.AuthorBox; a = a.prev { // (in any state but :hover and such)
				s.AuthorBox = !a.ua && !a.state && !reverting(kw(a.value))
			}
		}
		if w != nil && !w.ua && !isWide(k) {
			switch name { // (names, to its rule's tree)
			case "list-style-type":
				c.listIn = &w.tree
			case "content":
				c.contentIn = &w.tree
			}
		}
		switch {
		case k == "inherit" || k == "unset" && p.inherited:
			if c.rezoom(name, parent) {
				if !p.inherited {
					st.sees(inheritsOwn)
				}
				break // (its lengths zoomed as this is, not as the parent is)
			}
			if !p.inherited {
				st.sees(inheritsOwn)
				if CurrentColorIn(parent, name) { // (its own, then)
					p.apply(c, []css.Token{{Kind: css.Ident, Value: "currentcolor"}})
					break
				}
				if !c.inheritLayers(name, parent) {
					p.copy(s, parent)
				}
			}
			// Inherited properties already are.
		case k == "initial" || k == "unset":
			p.apply(c, p.initial)
		default:
			if !p.apply(c, v) {
				// Invalid after substitution: unset.
				if !p.inherited {
					p.apply(c, p.initial)
				}
			}
		}
	}

	// Zoom, fonts and colour first: other units are relative to them. A
	// font size is the parent's zoom's, then zoomed by the element's own.
	pz := parent.EffectiveZoom()
	c.u.zoom = float64(pz)
	for _, name := range []string{"zoom", "direction", "writing-mode", "color-scheme", "font-family", "math-depth"} {
		apply(name)
	}
	if win["font-size"] != nil {
		apply("font-size")
	} else if parent.Font.kw > 0 {
		// A keyword size scales with the family's medium (monospace).
		s.Font.Size = parent.Font.kw * medium(s.Font.Families) * pz
	}
	if s.Font.Size < 0 {
		s.Font.Size = 0
	}
	z := s.EffectiveZoom()
	if own := z / pz; own != 1 {
		s.Font.Size *= own
		if win["line-height"] == nil && s.LineHeight.Kind == LinePx {
			s.LineHeight.V *= own
		}
	}
	if st.forcing {
		s.Font.Size = st.forcedSize
	}
	c.u.zoom = float64(z)
	if z != 1 {
		for _, name := range zoomInitial {
			if win[name] == nil {
				props[name].apply(c, props[name].initial)
			}
		}
	}
	if z != pz {
		for _, name := range zoomInherited {
			if win[name] == nil {
				c.rezoom(name, parent)
			}
		}
	}
	c.u.em = float64(s.Font.Size)
	if root {
		c.u.rem = c.u.em
	} else if rz := st.rootZoom; rz > 0 && rz != z {
		c.u.rem *= float64(z / rz) // (the root's size unzoomed, zoomed as this is)
	}
	for _, name := range []string{"font-weight", "font-style", "font-stretch", "font-variant-caps", "line-height"} {
		apply(name)
	}
	c.cc.dark = st.dark(s.ColorScheme)
	s.Dark = c.cc.dark
	c.cc.accent = parent.AccentColor
	first := win["color"] != nil && win["accent-color"] != nil && strings.HasPrefix(kw(win["color"].value), "accentcolor")
	if first {
		apply("accent-color") // (the colour's by it)
		c.cc.accent = s.AccentColor
	}
	apply("color")
	c.cc.current = s.Color
	if !first {
		apply("accent-color")
		c.cc.accent = s.AccentColor
	}
	st.lines(&c.u, s.LineHeight, s.Font.Size, root)
	c.u.fu = st.fontUnits(&s.Font, root)

	// The rest, in a fixed order: display before what depends on it,
	// background-image before its placement.
	names := make([]string, 0, len(win))
	for name := range win {
		if !early[name] {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int { return orderOf(a) - orderOf(b) })
	for _, name := range names {
		apply(name)
	}
	// Colours whose initial value is currentcolor, left unset: the
	// initial style's are the root's colour, not this element's.
	for _, name := range currentColorProps {
		if win[name] == nil {
			props[name].apply(c, props[name].initial)
			s.currentColors |= 1 << currentColorBit[name]
		}
	}
	// (and a shadow's, inherited)
	s.BoxShadow, s.TextShadow = ownShadows(s.BoxShadow, s.Color), ownShadows(s.TextShadow, s.Color)
	if s.TextAlign == "-internal-center" && parent != nil && parent.TextAlign != "start" {
		s.TextAlign = parent.TextAlign // (a <th>'s: centred where nothing says otherwise)
	}
	if s.TextAlign == "-webkit-match-parent" {
		s.TextAlign = parent.TextAlign
		// (the parent's start and end are its own)
		switch rtl := parent.Direction == "rtl"; {
		case s.TextAlign == "start" && !rtl || s.TextAlign == "end" && rtl:
			s.TextAlign = "left"
		case s.TextAlign == "start" || s.TextAlign == "end":
			s.TextAlign = "right"
		}
	}
	if s.LetterPct != (Length{}) {
		s.LetterSpacing = s.LetterPct.Resolve(s.Font.Size)
	}
	if s.WordPct != (Length{}) {
		s.WordSpacing = s.WordPct.Resolve(s.Font.Size)
	}
	// (in the top layer: display: contents is a block)
	if n != nil && s.Appearance != "none" && s.LineHeight.Kind != LineNormal {
		// (with the browser's own look, its own height)
		if n.Is(atom.Select) && !dom.ListBox(n) && n.State&dom.BaseSelect == 0 || !s.AuthorBox && dom.IsPushButton(n) {
			s.LineHeight = LineHeight{}
		}
	}
	if top := pseudo == "" && !root && len(es) > 0 && n.State&dom.InTop != 0; top || pseudo == "backdrop" {
		if top && n.State&dom.InTop != dom.TopLeaving {
			s.Overlay = "auto"
		}
		if s.Position != "fixed" {
			s.Position = "absolute"
		}
		if s.Display.Kind == DisplayContents {
			s.Display.Kind = DisplayBlock
		}
	}
	if s.Display.Math && (n == nil || n.Namespace != "math" || pseudo != "") {
		// (only MathML's elements are laid out as formulas)
		s.Display.Math = false
	}
	if n != nil && pseudo == "" {
		ownDisplay(n, s)
	}
	st.fixup(s, root || n != nil && n.State&dom.Fullscreen != 0 && s.Display.Kind == DisplayContents)
	if s.Font.Named = ""; strings.Contains(s.Font.Alternates, "(") {
		s.Font.Named = st.namedFeatures(&s.Font)
	}
	s.Grid = c.grid()
	c.paintValues()
	st.countersIn(c, n, s, parent)
	return s
}

var early = map[string]bool{"zoom": true, "direction": true, "writing-mode": true, "color-scheme": true, "font-family": true,
	"font-size": true, "font-weight": true, "font-style": true, "font-stretch": true, "font-variant-caps": true,
	"line-height": true, "color": true, "accent-color": true, "math-depth": true}

var currentColorProps = []string{"border-top-color", "border-right-color", "border-bottom-color", "border-left-color",
	"outline-color", "text-decoration-color"}

var orderRank = map[string]int{"display": -5, "position": -4, "float": -3, "background-image": -2, "mask-image": -2, "background-color": -1}

func orderOf(name string) int {
	if r, ok := orderRank[name]; ok {
		return r
	}
	return 0
}

func (st *Styler) rootSize(root bool) float32 {
	if root || st.rootFS == 0 {
		return 16
	}
	return st.rootFS
}

// FontUnits are a font's measures at its size, in px: the advance of
// "0", its x- and cap-height, the advance of an ideograph, and its normal
// line height.
type FontUnits struct {
	Ch, Ex, Cap, Ic, Normal float32
	// Script and ScriptScript are how much smaller than it scripts in
	// formulas are, and theirs (0: as MathML Core has them).
	Script, ScriptScript float32
}

func (st *Styler) metrics(f *Font) FontUnits {
	if st.Metrics != nil {
		if st.measuring != nil {
			st.measuring.measured = true
		} else {
			st.MetricsUsed = true
		}
		if u, ok := st.Metrics(f); ok {
			return u
		}
	}
	ch := f.Size * 0.5
	for _, fam := range f.Families {
		if fam == "monospace" || fam == "ui-monospace" || strings.Contains(strings.ToLower(fam), "mono") ||
			strings.Contains(strings.ToLower(fam), "courier") || strings.Contains(strings.ToLower(fam), "consol") {
			ch = f.Size * 0.6
		}
		break
	}
	return FontUnits{Ch: ch, Ex: f.Size * 0.5, Cap: f.Size * 0.7, Ic: f.Size, Normal: f.Size * 1.2}
}

// fontUnits is a units' font: f's (own), or the root's, measured when
// it's first asked for.
func (st *Styler) fontUnits(f *Font, root bool) func(ofRoot bool) FontUnits {
	var got [2]*FontUnits
	return func(ofRoot bool) FontUnits {
		i, g := 0, f
		if ofRoot && !root {
			i = 1
			if g = &st.rootFont; g.Size == 0 {
				g = &st.initial.Font
			}
		}
		if got[i] == nil {
			u := st.metrics(g)
			got[i] = &u
		}
		return *got[i]
	}
}

// lines sets u's line heights: lh's (with a font size of em), and the
// root's (root: the same).
func (st *Styler) lines(u *units, lh LineHeight, em float32, root bool) {
	u.lh, u.lhNormal = float64(lh.Px(em)), lh.Kind == LineNormal
	u.rlh, u.rlhNormal = u.lh, u.lhNormal
	if !root {
		r := st.rootLH
		if st.rootFS == 0 {
			r = st.initial.LineHeight
		}
		u.rlh, u.rlhNormal = float64(r.Px(st.rootSize(false))), r.Kind == LineNormal
	}
}

// fixup applies the rules between properties: borders of no style have
// no width, absolutely positioned boxes don't float, floats and the root
// are blocks, overflow pairs make sense.
func (st *Styler) fixup(s *Style, root bool) {
	for i := range s.Border {
		if s.Border[i].Style == "none" || s.Border[i].Style == "hidden" {
			if w := s.Border[i].Width; w > 0 {
				s.Border[i].Unused = w
			}
			s.Border[i].Width = 0
		}
	}
	if s.Position == "-webkit-sticky" {
		s.Position = "sticky"
	}
	// A vertical -webkit-box with a line clamp is a block container
	// (and to scripts), as Blink has it.
	if d := s.Display; d.WebkitBox && s.LineClamp > 0 && s.Box.vertical() {
		if d.Kind == DisplayInlineFlex {
			s.Display.Kind = DisplayInlineBlock
		} else if d.Kind == DisplayFlex {
			s.Display.Kind = DisplayFlowRoot
		}
	}
	if s.OutOfFlow() {
		s.Float = "none"
	}
	if s.Display.Kind != DisplayNone && (s.Float != "none" || s.OutOfFlow() || root) {
		if root && s.Display.Kind == DisplayContents {
			s.Display.Kind = DisplayBlock
		}
		s.WasInline = s.OutOfFlow() && s.Display.InlineLevel()
		s.Display = s.Display.blockify()
	}
	// visible/clip beside scroll/auto/hidden becomes auto/hidden (clip
	// computes as clip, though: OverflowClip remembers it).
	if k := s.Display.Kind; k == DisplayTable || k == DisplayInlineTable { // (tables don't scroll)
		for _, o := range []*string{&s.OverflowX, &s.OverflowY} {
			if *o == "scroll" || *o == "auto" {
				*o = "visible"
			}
		}
	}
	sc := func(o string) bool { return o == "scroll" || o == "auto" || o == "hidden" }
	if sc(s.OverflowX) || sc(s.OverflowY) {
		for i, o := range []*string{&s.OverflowX, &s.OverflowY} {
			switch *o {
			case "visible":
				*o = "auto"
			case "clip":
				*o = "hidden"
				s.OverflowClip |= 1 << i
			}
		}
	}
	// -webkit-center and the like also align child blocks (legacy
	// <center> and align=center): layout reads them; -moz- names are the
	// same thing.
	switch s.TextAlign {
	case "-moz-left":
		s.TextAlign = "-webkit-left"
	case "-moz-right":
		s.TextAlign = "-webkit-right"
	case "-moz-center":
		s.TextAlign = "-webkit-center"
	case "-internal-center":
		s.TextAlign = "center"
	}
}

// longhandsOf names the longhands a declaration sets.
func longhandsOf(name, dir string) []string {
	if a, ok := aliases[name]; ok {
		name = a
	}
	if name == "all" {
		var out []string
		for n := range props {
			if n != "direction" {
				out = append(out, n)
			}
		}
		return out
	}
	if _, ok := props[name]; ok {
		return []string{name}
	}
	if sh, ok := shorthands[name]; ok {
		return sh.longhands(dir)
	}
	var out []string
	for _, l := range expand(name, css.Tokenize("initial"), dir) {
		out = append(out, l.name)
	}
	return out
}

// ------------------------------------------------------------ var() --

// revertTo is what v, a revert keyword name has from the last of its
// declarations before es[j], takes it back to, and where that is (-1:
// nowhere).
func (st *Styler) revertTo(es []entry, name string, v []css.Token, j int) ([]css.Token, int) {
	for j--; j >= 0 && es[j].d.name != name; j-- {
	}
	for k := kw(v); j >= 0 && reverting(k); k = kw(v) {
		from := st.layerOf(&es[j])
		for j--; j >= 0 && (es[j].d.name != name || from.reverted(st.layerOf(&es[j]), k)); j-- {
		}
		if j < 0 {
			break
		}
		v = es[j].d.value
	}
	return v, j
}

// customs computes custom properties: the parent's, with the element's
// own, var() substituted. A cycle or a missing reference without a
// fallback makes a property invalid (absent).
type customEntry struct {
	m, parent *Customs
	keep      [][]css.Token
}

// declEntry is what some declarations of custom properties come to over
// a parent's. It holds what its key has the addresses of, so they aren't
// reused.
type declEntry struct {
	m, parent *Customs
	keep      []*decl
}

// declKey is declMemo's key for es over parent: the declarations of
// custom properties in it, in order. It's empty if there are none, and
// good till the next is made.
func (st *Styler) declKey(es []entry, parent *Customs) []byte {
	key := st.declBuf[:0]
	for i := range es {
		if d := es[i].d; strings.HasPrefix(d.name, "--") {
			if len(key) == 0 {
				key = binary.NativeEndian.AppendUint64(key, uint64(uintptr(unsafe.Pointer(parent))))
			}
			key = binary.NativeEndian.AppendUint64(key, uint64(uintptr(unsafe.Pointer(d))))
		}
	}
	st.declBuf = key
	return key
}

// customsOnce is customs, kept: the same declarations over the same
// parent's give the same map, so a restyle that changes nothing leaves
// them the same (and comparing them is quick).
func (st *Styler) customsOnce(own map[string][]css.Token, parent *Customs, env *customEnv) *Customs {
	names := make([]string, 0, len(own))
	for k := range own {
		names = append(names, k)
	}
	sort.Strings(names)
	key := make([]byte, 0, 16+len(names)*24)
	key = strconv.AppendUint(key, uint64(reflect.ValueOf(parent).Pointer()), 16)
	for _, k := range names {
		v := own[k]
		key = append(key, 0)
		key = append(key, k...)
		key = append(key, 0)
		key = strconv.AppendUint(key, uint64(reflect.ValueOf(v).Pointer()), 16)
		key = append(key, ':')
		key = strconv.AppendInt(key, int64(len(v)), 10)
	}
	if e, ok := st.customMemo[string(key)]; ok {
		return e.m
	}
	// The entry holds what its key has the addresses of (the values, and
	// the parent's map, itself an entry's), so they aren't reused.
	keep := make([][]css.Token, 0, len(own))
	for _, v := range own {
		keep = append(keep, v)
	}
	m := st.customs(own, parent, env)
	if env.used || env.sx != nil && env.sx.used {
		return m // (by the element's font too, or its attributes)
	}
	if st.customMemo == nil || len(st.customMemo) > 4096 {
		st.customMemo = map[string]customEntry{}
	}
	st.customMemo[string(key)] = customEntry{m, parent, keep}
	return m
}

func (st *Styler) customs(own map[string][]css.Token, parent *Customs, env *customEnv) *Customs {
	reg := parent.registered()
	up := parent.inherited() // what's inherited, without being asked for
	out := &Customs{parent: up, own: make(map[string][]css.Token, len(own)), reg: reg}
	if up != nil {
		out.depth = up.depth + 1
	}
	// local are its registered properties that don't inherit.
	local := map[string][]css.Token{}
	set := func(k string, v []css.Token) {
		if r := reg[k]; r != nil && !r.inherits {
			local[k] = v
		} else {
			out.own[k] = v
		}
	}
	get := func(k string) ([]css.Token, bool) {
		if v, ok := local[k]; ok {
			return v, true
		}
		return out.Get(k)
	}
	gone := func(k string) {
		if out.gone == nil {
			out.gone = map[string]bool{}
		}
		out.gone[k] = true
	}
	// CSS-wide keywords first.
	done := map[string]bool{}
	for k, v := range own {
		r := reg[k]
		switch kw(v) {
		case "initial":
			switch {
			case r == nil || r.inherits && !r.has:
				gone(k)
			case r.inherits:
				out.own[k] = r.initial
			}
			done[k] = true
		case "inherit":
			if r != nil && !r.inherits {
				if pv, ok := parent.Get(k); ok {
					local[k] = pv
				}
			}
			done[k] = true
		case "unset", "revert", "revert-layer", "revert-rule":
			done[k] = true // the parent's, or the initial one
		}
	}
	state := map[string]uint8{} // 1 resolving, 2 done
	sx := env.sx
	if sx == nil {
		sx = &substCtx{}
	}
	g := &sx.g
	var resolve func(name string) ([]css.Token, bool)
	resolve = func(name string) ([]css.Token, bool) {
		v, mine := own[name]
		if !mine || done[name] {
			return get(name)
		}
		switch state[name] {
		case 1:
			// A cycle: all those in it are invalid.
			g.cycle(name)
			return nil, false
		case 2:
			g.again(name)
			return get(name)
		}
		state[name] = 1
		g.push(name)
		if st.fns != nil {
			tree, frame := sx.tree, sx.frame
			defer func() { sx.tree, sx.frame = tree, frame }()
			sx.frame = nil
			if sx.tree = env.trees[name]; env.trees == nil {
				sx.tree = st.treeOf(env.n)
			}
		}
		rg := reg[name]
		r, ok := substituteWith(v, func(ref string) ([]css.Token, bool) { return resolve(ref) }, env.sx, 0)
		for j := len(env.es); ok && reverting(kw(r)) && hasSubst(v) && env.es != nil; {
			// (as if it were written: back to what it was before)
			var to []css.Token
			if to, j = st.revertTo(env.es, name, r, j); j < 0 {
				break
			}
			v = to
			if env.trees != nil {
				sx.tree = env.es[j].tree
			}
			r, ok = substituteWith(v, func(ref string) ([]css.Token, bool) { return resolve(ref) }, env.sx, 0)
		}
		ok = ok && !g.cyclic[name]
		if ok && isWide(kw(r)) && hasSubstCustom(v) {
			// (a keyword once substituted: as if it were written)
			g.pop()
			state[name] = 2
			if k := kw(r); k == "initial" && (rg == nil || rg.inherits) {
				if rg == nil || !rg.has {
					gone(name)
					return nil, false
				}
				out.own[name] = rg.initial
			} else if k == "inherit" && rg != nil && !rg.inherits {
				if pv, ok := parent.Get(name); ok {
					local[name] = pv
				}
			}
			return get(name)
		}
		if ok && rg != nil && rg.syntax != nil {
			env.lookup = resolve
			t := tainted(r)
			if ok = !t || !fetchesTaint(r); ok {
				r, ok = rg.compute(nameRandom(name, r), env)
			}
			if t {
				r = taint(r)
			}
			ok = ok && !g.cyclic[name] // (its font size goes by it)
		}
		state[name] = 2
		g.pop()
		if !ok {
			if rg == nil || rg.syntax == nil && !rg.has {
				gone(name)
				return nil, false
			}
			return get(name) // (as unset)
		}
		set(name, r)
		return r, true
	}
	for name := range own {
		resolve(name)
	}
	// What it sets to what its parent has isn't its own: elements in each
	// other a rule matches all of (*, say) share what the first has, and
	// what's in them finds what's kept for that.
	for k, v := range out.own {
		if pv, ok := up.Get(k); ok && slices.Equal(v, pv) {
			delete(out.own, k)
		}
	}
	for k := range out.gone {
		if _, ok := up.Get(k); !ok {
			delete(out.gone, k)
		}
	}
	if len(out.own) == 0 && len(out.gone) == 0 {
		out = up // nothing of its own
	} else if out.depth >= customsFlatten {
		out = out.flat()
	}
	if len(local) > 0 {
		out = &Customs{parent: out, own: local, local: true, reg: reg}
	}
	return out
}

// substitute replaces var() and env() in v from custom.
func substitute(v []css.Token, custom *Customs, sx *substCtx, depth int) ([]css.Token, bool) {
	return substituteWith(v, custom.Get, sx, depth)
}

// maxSubstituted is how many tokens a value may become: values that each
// have the last one twice double every time.
const maxSubstituted = 1 << 17

// substituteWith replaces var() and env() in v, var()'s from lookup; and
// with sx (an element's), if(), typed attr() and the sibling functions.
func substituteWith(v []css.Token, lookup func(string) ([]css.Token, bool), sx *substCtx, depth int) ([]css.Token, bool) {
	if depth > 32 {
		return nil, false
	}
	if !hasSubst(v) && (sx == nil || !hasAttrFn(v)) {
		return v, true
	}
	var out []css.Token
	for i := 0; i < len(v); i++ {
		if len(out) > maxSubstituted {
			return nil, false
		}
		t := v[i]
		if t.Kind != css.Function {
			out = append(out, t)
			continue
		}
		inner, next := css.Block(v, i)
		switch t.Value {
		case "var", "env":
			args := css.SplitTop(inner, css.Comma)
			name := css.TrimWS(args[0])
			var fallback []css.Token
			hasFallback := len(args) > 1
			if hasFallback {
				// The fallback is everything after the first comma.
				for j, x := range inner {
					if x.Kind == css.Comma {
						fallback = css.TrimWS(inner[j+1:])
						break
					}
				}
			}
			if len(name) != 1 || name[0].Kind != css.Ident {
				return nil, false
			}
			var val []css.Token
			var ok bool
			if t.Value == "var" {
				val, ok = lookup(name[0].Value)
			} else {
				val, ok = envValue(name[0].Value)
			}
			if ok {
				val, ok = substituteWith(val, lookup, sx, depth+1)
			}
			if !ok {
				if !hasFallback {
					return nil, false
				}
				val, ok = substituteWith(fallback, lookup, sx, depth+1)
				if !ok {
					return nil, false
				}
			}
			out = append(out, val...)
		default:
			if sx != nil {
				if val, handled, ok := sx.call(t.Value, inner, lookup, depth); handled {
					if !ok {
						return nil, false
					}
					out = append(out, val...)
					break
				}
			}
			sub, ok := substituteWith(inner, lookup, sx, depth+1)
			if !ok {
				return nil, false
			}
			out = append(out, t)
			out = append(out, sub...)
			out = append(out, css.Token{Kind: css.RParen})
		}
		i = next - 1
	}
	return out, true
}

func hasSubstDeep(v []css.Token) bool { return hasSubstCustom(v) }

// hasSubstCustom is hasSubst for a custom property's value, where any
// attr() is substituted.
func hasSubstCustom(v []css.Token) bool { return hasSubst(v) || hasAttrFn(v) }

// envValue answers env(): no safe-area insets on a desktop.
func envValue(name string) ([]css.Token, bool) {
	switch strings.ToLower(name) {
	case "safe-area-inset-top", "safe-area-inset-right", "safe-area-inset-bottom", "safe-area-inset-left",
		"keyboard-inset-top", "keyboard-inset-right", "keyboard-inset-bottom", "keyboard-inset-left",
		"keyboard-inset-width", "keyboard-inset-height", "titlebar-area-x", "titlebar-area-y":
		return css.Tokenize("0px"), true
	}
	return nil, false
}

// usedDark says whether a color-scheme value, with the user's
// preference, makes system colours dark.
func usedDark(scheme string, prefersDark bool) bool {
	f := strings.Fields(scheme)
	return slices.Contains(f, "dark") && (prefersDark || !slices.Contains(f, "light"))
}

// UsedDark says whether c's element is in the dark colour scheme.
func (c *Computed) UsedDark() bool {
	return c.st != nil && c.st.dark(c.ColorScheme)
}

// boxProp says whether a longhand styles a control's box (AuthorBox).
func boxProp(name string) bool {
	return strings.HasPrefix(name, "background") || strings.HasPrefix(name, "border-") &&
		!strings.HasPrefix(name, "border-collapse") && !strings.HasPrefix(name, "border-spacing")
}

// FramesFor are KeyframesFor's, ready to animate n.
func (st *Styler) FramesFor(n *dom.Node, name string, made map[FramesKey]*Frames) (*Frames, bool) {
	k, tree, ok := st.KeyframesFor(n, name)
	if !ok {
		return nil, false
	}
	key := FramesKey{tree, name}
	f := made[key]
	if f == nil {
		f = st.Frames(k)
		f.tree = tree
		made[key] = f
	}
	return f, true
}

// FramesKey is which @keyframes: in tree, of a name.
type FramesKey struct {
	tree *dom.Node
	name string
}

// HasFunctions says whether custom functions are defined.
func (st *Styler) HasFunctions() bool { return st.fns != nil }

// KeyframesFor are the @keyframes name is for n: its tree's, or those of
// the nearest tree it's in; or else its own shadow tree's (whose :host
// may have animated it). tree is where they're from.
func (st *Styler) KeyframesFor(n *dom.Node, name string) (k css.Keyframes, tree *dom.Node, ok bool) {
	if st.treeFrames == nil || n == nil {
		k, ok = st.Keyframes[name]
		return k, nil, ok
	}
	for t := dom.ShadowRootOf(n); t != nil; t = dom.ShadowRootOf(t.Host()) {
		if k, ok = st.treeFrames[t][name]; ok {
			return k, t, true
		}
		if t.Host() == nil {
			break
		}
	}
	if k, ok = st.docFrames[name]; ok {
		return k, nil, true
	}
	if t := n.Shadow(); t != nil {
		if k, ok = st.treeFrames[t][name]; ok {
			return k, t, true
		}
	}
	k, ok = st.Keyframes[name]
	return k, nil, ok
}

// writingMode is the writing mode es give, over parent.
func writingMode(es []entry, parent *Style) string {
	wm := parent.WritingMode
	for i := len(es) - 1; i >= 0; i-- {
		if d := es[i].d; d.name == "writing-mode" || d.name == "-webkit-writing-mode" {
			switch k := kw(d.value); k {
			case "horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
				wm = k
			case "initial":
				wm = "horizontal-tb"
			case "tb", "tb-rl":
				wm = "vertical-rl"
			case "lr", "lr-tb", "rl", "rl-tb":
				wm = "horizontal-tb"
			}
			break
		}
	}
	return wm
}
