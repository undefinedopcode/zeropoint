package style

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// A page's scripts add and remove style sheets as they go (a component's
// <style> with it), and each change makes the document a new Styler.
// Restyling all of a big page for each (thousands of elements, against
// tens of thousands of rules) took seconds; a browser restyles only what
// the sheets' rules can reach, and so does Restyles.

// loadedSheet is a document sheet LoadDocument took in: what it was made
// from (its key), and its rules.
type loadedSheet struct {
	key sheetText
	sh  *css.Sheet
}

// sheetText is what a document sheet is made from: its element's kind,
// URL (a link's) and media, and its text.
type sheetText struct{ kind, url, media, text string }

// Reuse takes over what old (the document's last Styler) parsed, its
// sheets' text unchanged, and the restyling it did that's not been laid
// out yet (Changes). Call it before LoadDocument.
func (st *Styler) Reuse(old *Styler) {
	if old == nil {
		return
	}
	if len(old.parsed) < 8192 && len(old.prepared) < 1<<18 {
		st.parsed = old.parsed
		st.prepared = old.prepared // (the parsed sheets' rules')
	}
	st.Changes = append(st.Changes, old.Changes...)
	st.cont.sizes, st.cont.units = old.cont.sizes, old.cont.units
	st.cont.unlaid, st.cont.rounds = old.cont.unlaid, old.cont.rounds
}

// Restyles marks for restyling what in doc the difference between st's
// sheets and old's can style differently (the elements a rule added or
// taken away can match), and reports whether that's all that can change.
// If not, Compute restyles everything, as for any new Styler.
func (st *Styler) Restyles(old *Styler, doc *dom.Document) bool {
	if old == nil || old.env != st.env || old.quirks != st.quirks {
		return false
	}
	count := map[sheetText]int{}
	for _, l := range old.loaded {
		count[l.key]++
	}
	for _, l := range st.loaded {
		count[l.key]--
	}
	var diff []*css.Sheet
	same := func(ls []loadedSheet) []sheetText {
		var keys []sheetText
		for _, l := range ls {
			if strings.TrimSpace(l.key.text) == "" {
				continue // (nothing, wherever it is)
			}
			if count[l.key] != 0 {
				diff = append(diff, l.sh)
			} else {
				keys = append(keys, l.key)
			}
		}
		return keys
	}
	if !st.regs.same(old.regs) {
		return false
	}
	if !slices.Equal(st.imported, old.imported) {
		return false // (one that had yet to come has)
	}
	for _, ls := range [][]loadedSheet{old.loaded, st.loaded} {
		for _, l := range ls {
			if l.sh.Implicit {
				return false // (its @scope is where its element is)
			}
		}
	}
	a, b := same(old.loaded), same(st.loaded)
	if len(a) != len(b) {
		return false
	}
	// The same sheets in another order: those that moved were taken away
	// and put back.
	rules := map[sheetText]int{}
	for _, l := range st.loaded {
		rules[l.key] = len(l.sh.Rules)
	}
	moved, ok := outOfOrder(a, b, func(k sheetText) int { return 1 + rules[k] })
	if !ok {
		return false
	}
	for _, l := range st.loaded {
		if moved[l.key] {
			diff = append(diff, l.sh)
		}
	}
	// The rules' selectors, by their subject's key.
	tags, ids, classes := map[string][]cand{}, map[string][]cand{}, map[string][]cand{}
	var any []cand              // (keyless: tried on every element)
	frames := map[string]bool{} // @keyframes: what animates by them
	for _, sh := range diff {
		if len(sh.Imports) > 0 || len(sh.Layers) > 0 || len(sh.Functions) > 0 {
			return false
		}
		for _, k := range sh.Keyframes {
			frames[k.Name] = true
		}
		for _, r := range sh.Rules {
			if r.Layer >= 0 || r.Scope != nil {
				return false
			}
			if slices.ContainsFunc(r.Media, func(m css.MediaList) bool { return !m.Matches(st.env) }) {
				continue // (nor in old: it's the same env)
			}
			for _, sel := range r.Selectors {
				if sel.Pseudo == "slotted" || sel.Pseudo == "part" {
					return false
				}
				c := cand{sel, ancestors(sel)}
				switch k := sel.Key(); {
				case k == "":
					any = append(any, c) // *, [attr], :root, :hover…
				case k[0] == '#':
					ids[k[1:]] = append(ids[k[1:]], c)
				case k[0] == '.':
					classes[k[1:]] = append(classes[k[1:]], c)
				default:
					k = strings.ToLower(k)
					tags[k] = append(tags[k], c)
				}
			}
		}
	}
	trees, ok := st.scopesChanged(old)
	if !ok {
		return false
	}
	for _, r := range trees {
		if h := r.Host(); h != nil {
			h.MarkStyle(true) // (it by :host, what's in it by ::slotted())
		}
	}
	st.stale = false
	none := len(tags)+len(ids)+len(classes)+len(any)+len(frames) == 0
	// Walked with what's above each element in a filter (as Compute
	// does), so that a rule needing an ancestor none has is passed by
	// without matching up the tree.
	var f ancFilter
	var walk func(p *dom.Node)
	visit := func(n *dom.Node) {
		if n.Type != dom.ElementNode {
			walk(n)
			return
		}
		// The styles kept are st's now (their pseudo-elements' made
		// later by its rules, and old let go).
		if c := Of(n); c != nil {
			c.st = st
		}
		if none {
			walk(n)
			return
		}
		// (Matching is far cheaper than styling: only what a rule
		// matches is restyled, not all its key could.)
		matches := func(cs []cand) bool {
			for _, c := range cs {
				ok := true
				for _, h := range c.anc {
					if !f.has(h) {
						ok = false
						break
					}
				}
				if ok && c.sel.Matches(n) {
					return true
				}
			}
			return false
		}
		hit := matches(tags[n.Tag]) || matches(any) || len(frames) > 0 && animatedBy(n, frames)
		if !hit && len(ids) > 0 {
			if id := n.ID(); id != "" {
				hit = matches(ids[id])
			}
		}
		if !hit && len(classes) > 0 {
			for _, c := range n.Classes() {
				if matches(classes[c]) {
					hit = true
					break
				}
			}
		}
		if hit {
			n.MarkStyle(false)
		}
		f.push(n, 1)
		walk(n)
		f.push(n, -1)
	}
	walk = func(p *dom.Node) {
		for k := p.FirstChild; k != nil; k = k.Next {
			visit(k)
		}
		if sr := p.Shadow(); sr != nil {
			walk(sr)
		}
	}
	walk(doc.Root)
	return true
}

// mostSheets is how many sheets are worth putting in order.
const mostSheets = 1000

// outOfOrder are those of a, in another order in b, that moved: the rest,
// the most there can be by weight, are in the same order in both.
func outOfOrder(a, b []sheetText, weight func(sheetText) int) (moved map[sheetText]bool, ok bool) {
	for len(a) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	n := len(a)
	if n == 0 {
		return nil, true
	}
	if n > mostSheets {
		return nil, false
	}
	// long[i][j] is the most a[i:] and b[j:] have in common, in order.
	long := make([][]int, n+1)
	for i := range long {
		long[i] = make([]int, n+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			long[i][j] = max(long[i+1][j], long[i][j+1])
			if a[i] == b[j] {
				long[i][j] = max(long[i][j], long[i+1][j+1]+weight(a[i]))
			}
		}
	}
	moved = map[sheetText]bool{}
	for i, j := 0, 0; i < n; {
		switch {
		case j < n && a[i] == b[j] && long[i][j] == long[i+1][j+1]+weight(a[i]):
			i, j = i+1, j+1
		case j < n && long[i][j+1] >= long[i+1][j]:
			j++
		default:
			moved[a[i]] = true
			i++
		}
	}
	return moved, true
}

// scopesChanged are the shadow trees whose sheets aren't what they were
// in old, those still in the document: false if what theirs say reaches
// beyond them.
func (st *Styler) scopesChanged(old *Styler) (trees []*dom.Node, ok bool) {
	local := func(ks []sheetKey) bool {
		for _, k := range ks {
			// (layers are in one order, whatever tree names them)
			if len(k.sh.Layers) > 0 || len(k.sh.Functions) > 0 || len(k.sh.Properties) > 0 {
				return false
			}
		}
		return true
	}
	for r, sc := range st.scopes {
		if r == nil {
			continue // the document's ::part() rules
		}
		var was []sheetKey
		if o := old.scopes[r]; o != nil {
			was = o.from
		}
		if !slices.Equal(sc.from, was) {
			if !local(sc.from) || !local(was) {
				return nil, false
			}
			trees = append(trees, r)
		}
	}
	for r, o := range old.scopes {
		if r != nil && st.scopes[r] == nil {
			if !local(o.from) {
				return nil, false
			}
			if r.Host() != nil && r.Host().Connected() {
				trees = append(trees, r)
			}
		}
	}
	return trees, true
}

// cand is a selector of a sheet that changed, with what its subject's
// ancestors must have.
type cand struct {
	sel *css.Complex
	anc []uint32
}

// animatedBy says whether n's style (or its pseudo-elements') names any of frames' keyframes.
func animatedBy(n *dom.Node, frames map[string]bool) bool {
	c := Of(n)
	if c == nil {
		return false
	}
	for _, s := range []*Style{c.Style, c.Before, c.After, c.Marker} {
		if s == nil {
			continue
		}
		for _, t := range s.Motion.AnimationName {
			if (t.Kind == css.Ident || t.Kind == css.String) && frames[t.Value] {
				return true
			}
		}
	}
	return false
}
