package style

import (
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
	if len(old.parsed) < 8192 {
		st.parsed = old.parsed
	}
	st.Changes = append(st.Changes, old.Changes...)
}

// Restyles marks for restyling what in doc the difference between st's
// sheets and old's can style differently (the elements a rule added or
// taken away can match), and reports whether that's all that can change.
// If not, Compute restyles everything, as for any new Styler.
func (st *Styler) Restyles(old *Styler, doc *dom.Document) bool {
	if old == nil || old.env != st.env || old.quirks != st.quirks || len(st.scopes) > 0 || len(old.scopes) > 0 {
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
			if count[l.key] != 0 {
				diff = append(diff, l.sh)
			} else {
				keys = append(keys, l.key)
			}
		}
		return keys
	}
	a, b := same(old.loaded), same(st.loaded)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false // the same sheets in another order: their rules' order changed
		}
	}
	// The rules' selectors, by their subject's key.
	tags, ids, classes := map[string][]*css.Complex{}, map[string][]*css.Complex{}, map[string][]*css.Complex{}
	var any []*css.Complex      // (keyless: tried on every element)
	frames := map[string]bool{} // @keyframes: what animates by them
	for _, sh := range diff {
		if len(sh.Imports) > 0 || len(sh.Layers) > 0 {
			return false
		}
		for _, k := range sh.Keyframes {
			frames[k.Name] = true
		}
		for _, r := range sh.Rules {
			if r.Layer >= 0 {
				return false
			}
			for _, sel := range r.Selectors {
				if sel.Pseudo == "slotted" || sel.Pseudo == "part" {
					return false
				}
				switch k := sel.Key(); {
				case k == "":
					any = append(any, sel) // *, [attr], :root, :hover…
				case k[0] == '#':
					ids[k[1:]] = append(ids[k[1:]], sel)
				case k[0] == '.':
					classes[k[1:]] = append(classes[k[1:]], sel)
				default:
					k = strings.ToLower(k)
					tags[k] = append(tags[k], sel)
				}
			}
		}
	}
	st.stale = false
	none := len(tags)+len(ids)+len(classes)+len(any)+len(frames) == 0
	doc.Root.WalkShadow(func(n *dom.Node) bool {
		if n.Type != dom.ElementNode {
			return true
		}
		// The styles kept are st's now (their pseudo-elements' made
		// later by its rules, and old let go).
		if c := Of(n); c != nil {
			c.st = st
		}
		if none {
			return true
		}
		// (Matching is far cheaper than styling: only what a rule
		// matches is restyled, not all its key could.)
		matches := func(sels []*css.Complex) bool {
			for _, sel := range sels {
				if sel.Matches(n) {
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
		return true
	})
	return true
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
