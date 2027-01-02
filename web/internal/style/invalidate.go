package style

import (
	"golang.org/x/net/html/atom"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Invalidation: what a change to the tree can restyle, worked out from
// the rules' selectors (the Styler is the document's dom.Invalidator).
// The changed element's own style is always recomputed (hints and the
// style attribute need that anyway); the index says what else: its
// subtree, its siblings, or its ancestors (:has()), by which attributes,
// classes and ids selectors read where, and which use positions.

// reach is what else a change restyles.
type reach uint8

const (
	rDesc  reach = 1 << iota // the subtree (shadow trees too)
	rLater                   // later siblings, and their subtrees
	rSibs                    // every sibling, and their subtrees
	rHas                     // the :has() anchors: ancestors and earlier siblings matching anchor (the rest of the reach is theirs)
	rAll                     // everything
)

// dep is a compound that reads what changed, and what its matching
// differently reaches.
type dep struct {
	cp     *css.Compound // matched against the changed element (its type must fit)
	subj   *css.Compound // the rule's subject: of what r reaches, only what may match it (nil: all)
	anchor *css.Compound // rHas: the compound with the :has()
	r      reach
	sib    bool // rHas: the :has() looks at siblings (+ or ~ first), so anchors may be earlier siblings
	child  bool // rHas: the :has() looks only at children (> and one compound): the anchor is the parent
	// args are the compounds in the :has()'s argument, for a child
	// coming or going: unless any (structural) does, it changes the
	// anchor's match only if something in it may match one of them.
	args       []*css.Compound
	adj        bool // + in it: what's next to where the child was or is
	pos        bool // positions in it: p's children
	empty      bool // :empty in it: p
	within     bool // it's of what's in the element with the attribute
	structural bool // nested :has(): anything
	outside    bool // :is(.a .b) and the like in it: .a may be out of the anchor, so the anchor is anywhere
}

// posDep is a compound that siblings matching it differently (another
// sibling coming or going before or after them) reaches.
type posDep struct {
	cp   *css.Compound
	r    reach         // besides the sibling's own style
	subj *css.Compound // as dep's
	// limit is how many of the nearest siblings (of those counted) can
	// change, 0 any: 1 for +, :first-child…, n+1 for :nth-child(n).
	limit int
	of    bool // only siblings of the same type as what came or went count (:nth-of-type()…)
	// left is ~'s left compound: only a sibling that may match it, come
	// or gone, changes what ~ joins (a page's <style>s and <script>s
	// coming and going among its content don't).
	left *css.Compound
	// par is the siblings' parent's compound (ul > li:first-child), if
	// there is one: in a parent that can't match it, nothing changes.
	par *css.Compound
}

type invIndex struct {
	attrs   map[string][]dep    // by attribute name: [attr] and the pseudo-classes reading it
	classes map[string][]dep    // by lower-cased class
	ids     map[string][]dep    // by lower-cased id
	states  map[dom.State][]dep // by interactive state (:hover, :focus…)
	quiet   bool                // (indexing a compound in one whose states are noted: inSame)
	host    bool                // (in :host()'s argument)
	later   []posDep            // + and ~, :first-child, :nth-child()…: later siblings'
	earlier []posDep            // :last-child, :nth-last-child()…: earlier siblings'
	has     []dep               // :has() anchors (a child added or removed below or beside them)
	empty   []dep               // :empty (only those reaching more than the element)
	par     *css.Compound       // (the compound of the parent of what the one being indexed is of)
	subj    *css.Compound       // (the subject of the rule being indexed)
}

// pseudoAttrs are the attributes pseudo-classes read (css's
// pseudoMatches), and whether a change reaches descendants (an ancestor's
// disabled, lang or dir is theirs too).
var pseudoAttrs = map[string]struct {
	attrs []string
	desc  bool
}{
	"checked":           {[]string{"checked", "selected", "type"}, false},
	"default":           {[]string{"checked", "selected"}, false},
	"disabled":          {[]string{"disabled"}, true},
	"enabled":           {[]string{"disabled"}, true},
	"required":          {[]string{"required"}, false},
	"optional":          {[]string{"required"}, false},
	"placeholder-shown": {[]string{"placeholder", "value", "type"}, false},
	"read-write":        {[]string{"readonly", "contenteditable", "disabled", "type"}, true},
	"read-only":         {[]string{"readonly", "contenteditable", "disabled", "type"}, true},
	"link":              {[]string{"href", "xlink:href"}, false},
	"any-link":          {[]string{"href", "xlink:href"}, false},
	"-webkit-any-link":  {[]string{"href", "xlink:href"}, false},
	"open":              {[]string{"open"}, false},
	"valid":             {validAttrs, true},
	"invalid":           {validAttrs, true},
	"in-range":          {validAttrs, true},
	"out-of-range":      {validAttrs, true},
	"-zp-list-box":      {[]string{"multiple", "size"}, false},
	"lang":              {[]string{"lang", "xml:lang"}, true},
	"dir":               {[]string{"dir"}, true},
}

// validAttrs are the attributes a control's validity reads (a
// fieldset's disabled, its controls'; a form's :valid, its controls').
var validAttrs = []string{"required", "pattern", "min", "max", "step", "type", "value", "minlength", "maxlength",
	"disabled", "readonly", "multiple", "checked", "selected"}

// Positional pseudo-classes: which siblings' coming and going changes
// them.
var forward = map[string]bool{"first-child": true, "only-child": true, "nth-child": true,
	"first-of-type": true, "only-of-type": true, "nth-of-type": true}
var backward = map[string]bool{"last-child": true, "only-child": true, "nth-last-child": true,
	"last-of-type": true, "only-of-type": true, "nth-last-of-type": true}

// index is the invalidation index, built again when rules are added.
func (st *Styler) index() *invIndex {
	if st.inv != nil && st.invFor == len(st.rules) {
		return st.inv
	}
	ix := &invIndex{attrs: map[string][]dep{}, classes: map[string][]dep{}, ids: map[string][]dep{}, states: map[dom.State][]dep{}}
	for _, r := range st.rules {
		ix.subj = subjectOf(r.sel)
		ix.note(r.sel, 0, false)
		for _, c := range r.scoping() {
			ix.note(c, 0, false)
		}
	}
	st.inv, st.invFor = ix, len(st.rules)
	return ix
}

// subjectOf is the compound of c that what a change to an element
// matching c's other compounds can restyle must match: its subject's
// (whatever the change, only an element matching that can match c
// differently). Nil where what c styles is in another tree: ::part()'s
// and ::slotted()'s, and :host's.
func subjectOf(c *css.Complex) *css.Compound {
	if c.Pseudo == "part" || c.Pseudo == "slotted" || len(c.Compounds) == 0 {
		return nil
	}
	cp := &c.Compounds[len(c.Compounds)-1]
	if cp.KnowsHost() {
		return nil
	}
	return cp
}

// combReach is what a change to an element matching a compound before a
// combinator reaches: its descendants (' ', >) or later siblings (+, ~).
func combReach(comb byte) reach {
	if comb == '+' || comb == '~' {
		return rLater
	}
	return rDesc
}

// note indexes c's compounds, c's subject being reached by ctx (0: the
// element itself); flat says the whole of c is reached by ctx (inside
// :has() or :nth-child(of S), where its compounds' order doesn't place
// them).
func (ix *invIndex) note(c *css.Complex, ctx reach, flat bool) {
	last, outer := len(c.Compounds)-1, ix.par
	defer func() { ix.par = outer }()
	for i := range c.Compounds {
		cp := &c.Compounds[i]
		switch {
		case flat:
			ix.par = nil
		case i == 0:
			if last > 0 {
				ix.par = nil // (else it's of the element it's in the :is() or :not() of)
			}
		case c.Combinators[i-1] == '>':
			ix.par = &c.Compounds[i-1]
		case c.Combinators[i-1] != '+' && c.Combinators[i-1] != '~': // (siblings have the one)
			ix.par = nil
		}
		r := ctx
		switch {
		case i == last && c.Pseudo == "part":
			r |= rDesc // its parts are in its shadow tree
		case i == last && c.Pseudo == "slotted":
			r = rAll // the slot's: what's assigned to it isn't under it
		case i < last && flat:
			r = ctx | rAll
		case i < last:
			r = combReach(c.Combinators[i])
		}
		ix.compound(cp, r)
		// What + and ~ join: another sibling between changes it.
		if i < last && (c.Combinators[i] == '+' || c.Combinators[i] == '~') {
			nr := ctx
			if i+1 < last {
				nr = combReach(c.Combinators[i+1])
			}
			pd := posDep{cp: &c.Compounds[i+1], r: nr, subj: ix.subj}
			if c.Combinators[i] == '+' {
				pd.limit = 1 // (any sibling between parts them)
			} else {
				pd.left = cp
			}
			ix.later = append(ix.later, pd)
		}
	}
	ix.par = nil
	for _, a := range c.PseudoArgs {
		ix.note(a, ctx, flat) // ::slotted()'s: the slotted element's own
	}
	if c.PartState != nil && c.Pseudo == "part" {
		q := ix.quiet
		if !q {
			ix.state(c.PartState, dep{cp: c.PartState, r: ctx}) // (the part's own)
		}
		ix.quiet = true
		ix.compound(c.PartState, ctx|rDesc)
		ix.quiet = q
	}
}

// compound indexes what cp reads, a change to which reaches r.
func (ix *invIndex) compound(cp *css.Compound, r reach) {
	add := func(m map[string][]dep, k string, d dep) { m[k] = append(m[k], d) }
	if !ix.quiet {
		ix.state(cp, dep{cp: cp, subj: ix.subj, r: r})
	}
	for si := range cp.Simple {
		s := &cp.Simple[si]
		switch s.Kind {
		case css.SelID:
			if r != 0 {
				add(ix.ids, strings.ToLower(s.Name), dep{cp: cp, subj: ix.subj, r: r})
			}
		case css.SelClass:
			if r != 0 {
				add(ix.classes, strings.ToLower(s.Name), dep{cp: cp, subj: ix.subj, r: r})
			}
		case css.SelAttr:
			if r != 0 {
				add(ix.attrs, s.Name, dep{cp: cp, subj: ix.subj, r: r})
			}
		case css.SelPseudo:
			switch name := s.Name; {
			case name == "has":
				hr := rHas | r // the anchors', and what they reach
				sib, child := false, true
				for _, a := range s.Args {
					sib = sib || a.Lead == '+' || a.Lead == '~'
					child = child && a.Lead == '>' && len(a.Compounds) == 1
				}
				if ix.host || isHost(cp) {
					hr = rAll // (it's outside the tree of what's in it)
				}
				hd := dep{anchor: cp, subj: ix.subj, r: hr, sib: sib, child: child}
				q := ix.quiet
				ix.quiet = false // (theirs aren't the compound's own)
				for _, a := range s.Args {
					ix.noteHas(a, cp, hr, sib, child)
					hd.collect(a)
				}
				ix.quiet = q
				ix.has = append(ix.has, hd)
			case name == "host-context":
				for _, a := range s.Args {
					ix.note(a, r|rDesc, true) // the host or an ancestor
				}
			case len(s.Args) > 0 && (name == "nth-child" || name == "nth-last-child"):
				for _, a := range s.Args {
					ix.note(a, r|rSibs, true) // "of S": siblings count them
				}
			case len(s.Args) > 0:
				// :is(), :where(), :not(), :host(): where the compound is.
				q, h := ix.quiet, ix.host
				ix.host = h || strings.HasPrefix(name, "host")
				for _, a := range s.Args {
					ix.quiet = q || inSame(s, a)
					ix.note(a, r, false)
				}
				ix.quiet, ix.host = q, h
			}
			if pa, ok := pseudoAttrs[s.Name]; ok {
				pr := r
				if pa.desc {
					pr |= rDesc
				}
				if pr != 0 {
					for _, a := range pa.attrs {
						add(ix.attrs, a, dep{cp: cp, subj: ix.subj, r: pr})
						if pa.desc && cp.Tag != "" {
							// (what it's an attribute of needn't be a cp:
							// an optgroup's, for option:disabled)
							add(ix.attrs, a, dep{subj: ix.subj, r: rDesc})
						}
					}
				}
			}
			if forward[s.Name] || backward[s.Name] {
				pd := posDep{cp: cp, r: r, subj: ix.subj, par: ix.par, of: strings.HasSuffix(s.Name, "of-type")}
				switch {
				case !strings.HasPrefix(s.Name, "nth-"):
					pd.limit = 1 // first, last, only
				case s.A == 0 && len(s.Args) == 0 && s.B >= 0:
					pd.limit = s.B + 1
				}
				if forward[s.Name] {
					ix.later = append(ix.later, pd)
				}
				if backward[s.Name] {
					ix.earlier = append(ix.earlier, pd)
				}
			}
			if s.Name == "empty" && r != 0 {
				ix.empty = append(ix.empty, dep{cp: cp, subj: ix.subj, r: r})
			}
		}
	}
}

// isHost says whether cp is the shadow host's (:host, :host(…)).
func isHost(cp *css.Compound) bool { return cp.KnowsHost() }

// inSame says whether a, an argument of s, is one compound, of the
// element s is of itself: its states are then noted with the compound s
// is in, which fewer elements match (.x:is(:hover, :focus)).
func inSame(s *css.Simple, a *css.Complex) bool {
	switch s.Name {
	case "is", "where", "not":
		return len(a.Compounds) == 1 && a.Pseudo == ""
	}
	return false
}

// state notes d by the states cp asks for.
func (ix *invIndex) state(cp *css.Compound, d dep) {
	var in func(cp *css.Compound)
	seen := dom.State(0)
	in = func(cp *css.Compound) {
		for i := range cp.Simple {
			s := &cp.Simple[i]
			if s.Kind != css.SelPseudo {
				continue
			}
			if f, ok := stateNames[s.Name]; ok && seen&f == 0 {
				seen |= f
				ix.states[f] = append(ix.states[f], d)
			}
			for _, a := range s.Args {
				if inSame(s, a) {
					in(&a.Compounds[0])
				}
			}
		}
	}
	in(cp)
}

// noteHas indexes a :has() argument: whatever in it changes reaches the
// anchors (hr: rHas, or rAll).
func (ix *invIndex) noteHas(c *css.Complex, anchor *css.Compound, hr reach, sib, child bool) {
	for i := range c.Compounds {
		cp := &c.Compounds[i]
		ix.hasCompound(cp, anchor, hr, sib, child)
	}
}

func (ix *invIndex) hasCompound(cp *css.Compound, anchor *css.Compound, hr reach, sib, child bool) {
	add := func(m map[string][]dep, k string) {
		m[k] = append(m[k], dep{cp: cp, subj: ix.subj, anchor: anchor, r: hr, sib: sib, child: child})
	}
	if !ix.quiet {
		ix.state(cp, dep{cp: cp, subj: ix.subj, anchor: anchor, r: hr, sib: sib, child: child})
	}
	for si := range cp.Simple {
		s := &cp.Simple[si]
		switch s.Kind {
		case css.SelID:
			add(ix.ids, strings.ToLower(s.Name))
		case css.SelClass:
			add(ix.classes, strings.ToLower(s.Name))
		case css.SelAttr:
			add(ix.attrs, s.Name)
		case css.SelPseudo:
			if pa, ok := pseudoAttrs[s.Name]; ok {
				for _, a := range pa.attrs {
					add(ix.attrs, a)
					if pa.desc && cp.Tag != "" {
						ix.attrs[a] = append(ix.attrs[a], dep{subj: ix.subj, r: rAll, within: true})
					}
				}
			}
			q := ix.quiet
			for _, a := range s.Args {
				ix.quiet = q || inSame(s, a)
				if n := len(a.Compounds) - 1; n > 0 {
					// (.x:has(.y:is(.a .b)): .a may be out of .x: any)
					for i := range a.Compounds[:n] {
						ix.hasCompound(&a.Compounds[i], anchor, rAll, sib, false)
					}
					ix.hasCompound(&a.Compounds[n], anchor, hr, sib, false)
					continue
				}
				ix.noteHas(a, anchor, hr, sib, false) // nested: anywhere below
			}
			ix.quiet = q
		}
	}
}

// apply marks what r reaches from e (e's own style is marked); for rHas,
// the anchors matching anchor (earlier siblings too with sib).
func (st *Styler) apply(e *dom.Node, r reach, subj, anchor *css.Compound, flags ...bool) {
	// What's reached: all of a subtree, or (a rule's subject known) only
	// what in it may match that: a class on a page's container doesn't
	// restyle all that's in it, only what its rules style.
	mark := func(x *dom.Node) {
		if subj == nil {
			x.MarkStyle(true)
			return
		}
		x.WalkShadow(func(y *dom.Node) bool {
			if y.Type == dom.ElementNode && subj.MayMatch(y) {
				y.MarkStyle(false)
			}
			return true
		})
	}
	if r&rAll == 0 && r&rHas != 0 {
		st.anchors(e.Parent, e.Prev, anchor, r&^rHas, subj, len(flags) > 0 && flags[0], len(flags) > 1 && flags[1])
		return
	}
	if r&rAll != 0 {
		if d := e.Doc(); d != nil && d.Root != nil {
			mark(d.Root)
		}
		return
	}
	if r&rDesc != 0 {
		e.MarkStyle(false)
		for k := e.FirstChild; k != nil; k = k.Next {
			mark(k)
		}
		if subj == nil {
			e.MarkStyle(true) // (shadow trees and slots too)
		} else if sr := e.Shadow(); sr != nil {
			mark(sr)
		}
	}
	if r&rLater != 0 {
		for s := e.Next; s != nil; s = s.Next {
			if s.Type == dom.ElementNode {
				mark(s)
			}
		}
	}
	if r&rSibs != 0 && e.Parent != nil {
		for s := e.Parent.FirstChild; s != nil; s = s.Next {
			if s.Type == dom.ElementNode && s != e {
				mark(s)
			}
		}
	}
}

// anchors marks the elements a :has() could be on whose argument
// something at a place in p's children (after prev) is: p, its ancestors
// (in its tree), and the earlier siblings of each and of that place;
// those that may match anchor, with what else r reaches from them.
func (st *Styler) anchors(p, prev *dom.Node, anchor *css.Compound, r reach, subj *css.Compound, sib, child bool) {
	mark := func(x *dom.Node) {
		if x.Type == dom.ElementNode && anchor.MayMatch(x) {
			x.MarkStyle(false)
			if r != 0 {
				st.apply(x, r, subj, nil)
			}
		}
	}
	if child && !sib {
		if p != nil {
			mark(p)
		}
		return
	}
	if !sib {
		for x := p; x != nil && x.Type == dom.ElementNode; x = x.Parent {
			mark(x)
		}
		return
	}
	for s := prev; s != nil; s = s.Prev {
		mark(s)
	}
	for x := p; x != nil && x.Type == dom.ElementNode; x = x.Parent {
		mark(x)
		for s := x.Prev; s != nil; s = s.Prev {
			mark(s)
		}
	}
}

// AttrChanged marks what n's attribute name changing can restyle.
func (st *Styler) AttrChanged(n *dom.Node, name, old, value string) {
	ix := st.index()
	use := func(ds []dep) {
		for _, d := range ds {
			if d.cp != nil && !d.cp.TagMayMatch(n) {
				continue
			}
			st.apply(n, d.r, d.subj, d.anchor, d.sib, d.child)
		}
	}
	if st.Hider != nil && (name == "class" || name == "id" || name == "href") {
		st.hiderAttr(n, name, old, value)
	}
	// (attributes that style other elements)
	switch {
	case tableAttrs[name] && n.Is(atom.Table):
		n.MarkStyle(true)
	case (name == "width" || name == "height") && n.Is(atom.Source) && n.Parent != nil && n.Parent.Is(atom.Picture):
		for k := n.Next; k != nil; k = k.Next {
			if k.Is(atom.Img) {
				k.MarkStyle(false)
			}
		}
	}
	switch name {
	case "lang", "xml:lang":
		langChanged(n)
	case "class":
		was := map[string]bool{}
		for _, c := range strings.Fields(old) {
			was[strings.ToLower(c)] = true
		}
		now := map[string]bool{}
		for _, c := range strings.Fields(value) {
			now[strings.ToLower(c)] = true
		}
		for c := range was {
			if !now[c] {
				use(ix.classes[c])
			}
		}
		for c := range now {
			if !was[c] {
				use(ix.classes[c])
			}
		}
	case "id":
		use(ix.ids[strings.ToLower(old)])
		use(ix.ids[strings.ToLower(value)])
	}
	var flip []dep
	name = dom.LowerASCII(name)
	for _, d := range ix.attrs[name] {
		if d.within && n.FirstElement() == nil {
			continue
		}
		if d.cp == nil || attrFlips(d.cp, n, name, old, value) {
			flip = append(flip, d)
		}
	}
	use(flip)
	if i := strings.IndexByte(name, ':'); i >= 0 {
		use(ix.attrs[name[i+1:]]) // ([*|name] goes by it)
	}
	if st.attrsRead[strings.ToLower(name)] {
		n.MarkStyle(false) // (an attr() may read it)
	}
}

// langChanged marks the boxes in n that go by the language they're in: text
// whose case is changed, and quotes.
func langChanged(n *dom.Node) {
	any := false
	n.WalkShadow(func(x *dom.Node) bool {
		if c := Of(x); c != nil && (c.TextTransform != "none" || c.Before != nil || c.After != nil) {
			x.MarkLayout()
			any = true
		}
		return true
	})
	if d := n.Doc(); any && d != nil {
		d.Shape++
	}
}

// attrFlips says whether n's attribute name going from old to value may
// have cp match it where it didn't, or not where it did, as far as the
// tests of that attribute in cp go: [class~=x] is the same of a class
// that hasn't x before or after. (It's true if there are none.)
func attrFlips(cp *css.Compound, n *dom.Node, name, old, value string) bool {
	found := false
	var flips func(cp *css.Compound) bool
	flips = func(cp *css.Compound) bool {
		for i := range cp.Simple {
			switch s := &cp.Simple[i]; s.Kind {
			case css.SelAttr:
				if s.AnyNS || s.Name == name {
					if found = true; s.AttrFlips(n, old, value) {
						return true
					}
				}
			case css.SelPseudo:
				if pa, ok := pseudoAttrs[s.Name]; ok && slices.Contains(pa.attrs, name) {
					return true
				}
				for _, a := range s.Args {
					for j := range a.Compounds {
						if flips(&a.Compounds[j]) {
							return true
						}
					}
				}
			}
		}
		return false
	}
	return flips(cp) || !found
}

// SetState sets or clears n's interactive state s (dom.Hover, Active,
// Focus, FocusVisible, Checked, Indeterminate), and marks what that can
// restyle.
func (st *Styler) SetState(n *dom.Node, s dom.State, on bool) {
	if dom.IsCarousel(n) {
		if on == (n.State&s != 0) {
			return
		}
		n.State ^= s
		n.Pseudo.Of.MarkStyle(false)
		n.Doc().Version++
		return
	}
	was := n.State
	var up, all bool
	if s == dom.Focus {
		up, all = st.FocusWithin()
	}
	n.SetStateReach(s, on, false, false, false, up, all)
	if n.State == was {
		return
	}
	if s == dom.Focus && on {
		n.SetFocused()
	}
	if !all {
		st.StateChanged(n, s)
	}
	if s == dom.Focus { // (the hosts of the trees it's in are :focus with it)
		for r := dom.ShadowRootOf(n); r != nil; r = dom.ShadowRootOf(r.Host()) {
			st.StateChanged(r.Host(), s)
		}
	}
}

// StateChanged marks what n's state s having changed can restyle.
func (st *Styler) StateChanged(n *dom.Node, s dom.State) {
	for _, d := range st.index().states[s] {
		if !d.cp.MayMatch(n) {
			continue
		}
		if d.r&rHas == 0 {
			n.MarkStyle(false)
		}
		if d.r != 0 {
			st.apply(n, d.r, d.subj, d.anchor, d.sib, d.child)
		}
	}
}

// ChildrenChanged marks what a child of p coming or going (c), or a text
// child's text changing (c nil), can restyle: siblings by position, p
// by :empty, and :has() anchors.
func (st *Styler) ChildrenChanged(p, prev, next, c *dom.Node) {
	if p.Type == dom.FragmentNode && p.Host() == nil {
		return // (nothing in it's on the page: what's put there from it is styled then)
	}
	// What takes its direction from its text (dir=auto) may turn round.
	auto := p.Doc() != nil && p.Doc().AutoDirs.Load()
	for a := p; auto && a != nil; a = a.Parent {
		if css.AutoDir(a) {
			if cs, ok := a.Style.(*Computed); ok && cs != nil && cs.Style != nil && cs.Direction != css.OwnDir(a) {
				a.MarkStyle(true)
			}
		}
	}
	ix := st.index()
	for _, d := range ix.empty {
		if d.cp.MayMatch(p) {
			st.apply(p, d.r, d.subj, nil)
		}
	}
	if c == nil || c.Type != dom.ElementNode {
		for _, d := range ix.has {
			if d.empty && p.Type == dom.ElementNode && d.of(p) {
				if d.outside {
					st.apply(p, rAll, d.subj, nil)
				} else {
					st.anchors(p.Parent, p.Prev, d.anchor, d.r&^rHas, d.subj, d.sib, d.child)
				}
			}
		}
	}
	if c == nil {
		return
	}
	if up, _ := st.FocusWithin(); up && c.Type == dom.ElementNode && c.Find(func(x *dom.Node) bool { return x.State&dom.Focus != 0 }) != nil {
		for x := p; x != nil; x = x.HostParent() { // (the focus went, or came, with it)
			if x.Type == dom.ElementNode {
				x.MarkStyle(false)
			}
		}
	}
	if c.Type == dom.ElementNode {
		for _, d := range ix.has {
			if d.touches(p, prev, next, c) {
				if d.outside {
					st.apply(p, rAll, d.subj, nil)
					continue
				}
				st.anchors(p, prev, d.anchor, d.r&^rHas, d.subj, d.sib, d.child)
			}
		}
	}
	if c.Type != dom.ElementNode {
		return // text has no position among elements
	}
	if st.sibRead {
		// sibling-index() and sibling-count()
		for k := p.FirstChild; k != nil; k = k.Next {
			if k.Type == dom.ElementNode {
				k.MarkStyle(false)
			}
		}
	}
	// Siblings after: their positions, and what + and ~ join; before.
	for _, dir := range []struct {
		from *dom.Node
		ds   []posDep
		next func(*dom.Node) *dom.Node
	}{
		{next, ix.later, func(x *dom.Node) *dom.Node { return x.Next }},
		{prev, ix.earlier, func(x *dom.Node) *dom.Node { return x.Prev }},
	} {
		ds := dir.ds[:0:0]
		for _, d := range dir.ds {
			if (d.left == nil || d.left.MayMatch(c)) && (d.par == nil || p.Type != dom.ElementNode || d.par.MayMatch(p)) {
				ds = append(ds, d)
			}
		}
		if len(ds) == 0 {
			continue
		}
		// How far it's worth going: the largest limit, unless some
		// rule has none or counts by type.
		far := 0
		for _, d := range ds {
			if d.limit == 0 || d.of {
				far = -1
				break
			}
			far = max(far, d.limit)
		}
		k, kt := 0, 0
		for s := dir.from; s != nil; s = dir.next(s) {
			if s.Type != dom.ElementNode || s == c {
				continue
			}
			k++
			if far >= 0 && k > far {
				break
			}
			same := strings.EqualFold(s.Tag, c.Tag)
			if same {
				kt++
			}
			st.position(s, ds, k, kt, same)
		}
	}
}

// position marks sibling s, the k-th from where a sibling came or went
// (kt-th of its type: same), for the positional rules it may match.
func (st *Styler) position(s *dom.Node, ds []posDep, k, kt int, same bool) {
	for _, d := range ds {
		n := k
		if d.of {
			if !same {
				continue
			}
			n = kt
		}
		if d.limit > 0 && n > d.limit {
			continue
		}
		if d.r == 0 && d.subj != nil && !d.subj.InNS(s) {
			continue // (the MathML sheet's rules, for an HTML element)
		}
		if d.cp.MayMatch(s) {
			s.MarkStyle(false)
			if d.r != 0 {
				st.apply(s, d.r, d.subj, nil)
			}
		}
	}
}

// collect gathers a :has() argument's compounds into d.args, noting
// what besides an element in what's inserted or removed matching one of
// them can change the argument's match.
func (d *dep) collect(c *css.Complex) {
	if c.Lead == '+' {
		d.adj = true
	}
	for _, comb := range c.Combinators {
		if comb == '+' {
			d.adj = true
		}
	}
	for i := range c.Compounds {
		cp := &c.Compounds[i]
		d.args = append(d.args, cp) // (MayMatch takes its pseudo-classes as matching)
		d.flags(cp.Simple)
	}
}

// flags notes what in a :has() argument's pseudo-classes (and what's in
// theirs) depends on positions.
func (d *dep) flags(ss []css.Simple) {
	for _, sm := range ss {
		if sm.Kind != css.SelPseudo {
			continue
		}
		switch {
		case forward[sm.Name] || backward[sm.Name]:
			d.pos = true
		case sm.Name == "empty":
			d.empty = true
		case sm.Name == "has":
			d.structural = true
		}
		for _, a := range sm.Args {
			if len(a.Compounds) > 1 {
				d.outside = true
				for i := range a.Compounds {
					d.args = append(d.args, &a.Compounds[i])
				}
			}
			for _, comb := range a.Combinators {
				switch comb {
				case '+':
					d.adj = true
				case '~':
					d.pos = true
				}
			}
			for i := range a.Compounds {
				d.flags(a.Compounds[i].Simple)
			}
		}
	}
}

// of says whether x may be one of the :has() argument's.
func (d *dep) of(x *dom.Node) bool {
	if x == nil || x.Type != dom.ElementNode {
		return false
	}
	for _, cp := range d.args {
		if cp.MayMatch(x) {
			return true
		}
	}
	return false
}

// touches says whether a child c of p coming or going (between prev and
// next) can change the :has() argument's match: something in c may
// match one of its compounds, or what's beside it, or (by position) p's
// children, or (:empty) p.
func (d *dep) touches(p, prev, next, c *dom.Node) bool {
	if d.structural {
		return true
	}
	match := d.of
	found := false
	c.Walk(func(x *dom.Node) bool {
		found = found || match(x)
		return !found
	})
	if found || d.empty && match(p) {
		return true
	}
	if d.adj {
		for s := prev; s != nil; s = s.Prev {
			if s.Type == dom.ElementNode {
				if match(s) {
					return true
				}
				break
			}
		}
		for s := next; s != nil; s = s.Next {
			if s.Type == dom.ElementNode {
				if match(s) {
					return true
				}
				break
			}
		}
	}
	if d.pos {
		for s := p.FirstChild; s != nil; s = s.Next {
			if s != c && match(s) {
				return true
			}
		}
	}
	return false
}
