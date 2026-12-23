package style

import (
	"maps"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Customs are an element's custom properties, var() already substituted:
// the ones its own declarations set, over its parent's, which are shared
// rather than copied (pages define hundreds on :root and set a few here
// and there; copying them all for each element that does took hundreds
// of megabytes on big pages). Not changed once made. A nil *Customs has
// none.
type Customs struct {
	parent *Customs
	own    map[string][]css.Token
	// gone are names this layer takes away (initial, or invalid where
	// computed), hiding the parent's.
	gone  map[string]bool
	depth int
	// reg are the registered properties. local marks a layer of those
	// that don't inherit: children see what's under it.
	reg   registry
	local bool
}

// customsFlatten is how deep layers go before one holds all of them
// (lookups walk the layers).
const customsFlatten = 16

// Get is the named property's value.
func (c *Customs) Get(name string) ([]css.Token, bool) {
	for ; c != nil; c = c.parent {
		if v, ok := c.own[name]; ok {
			return v, true
		}
		if c.gone[name] {
			return nil, false
		}
	}
	return nil, false
}

// Each calls f with each property (in no order).
func (c *Customs) Each(f func(name string, v []css.Token)) {
	seen := map[string]bool{}
	for ; c != nil; c = c.parent {
		for k, v := range c.own {
			if !seen[k] {
				seen[k] = true
				f(k, v)
			}
		}
		for k := range c.gone {
			seen[k] = true
		}
	}
}

// Len is how many properties there are.
func (c *Customs) Len() int {
	n := 0
	c.Each(func(string, []css.Token) { n++ })
	return n
}

// flat is c as one layer.
func (c *Customs) flat() *Customs {
	out := &Customs{own: map[string][]css.Token{}, reg: c.registered()}
	c.Each(func(k string, v []css.Token) { out.own[k] = v })
	return out
}

// customsSame says whether a and b have the same properties with the
// same values.
func customsSame(a, b *Customs) bool { return len(customsDiff(a, b, nil)) == 0 }

// customDiffs are customsDiff's answers, by the pair asked about.
type customDiffs map[[2]*Customs]map[string]bool

// customsDiff is the names whose values differ between a and b (nil if
// none). It goes by their layers, not flattening them: a restyle that
// changes a value high up (on :root, where pages define hundreds) makes
// new layers for everything under it, each of which would flatten all of
// them. Two layers that set the same differ where their parents do, less
// what they set; two with one parent, only in what they set. memo (if
// not nil) keeps answers, so each pair of parents is compared once.
func customsDiff(a, b *Customs, memo customDiffs) map[string]bool {
	if a == b {
		return nil
	}
	key := [2]*Customs{a, b}
	if d, ok := memo[key]; ok {
		return d
	}
	var d map[string]bool
	switch {
	case a != nil && b != nil && layerSame(a, b):
		pd := customsDiff(a.parent, b.parent, memo)
		for k := range pd {
			_, set := a.own[k]
			if set || a.gone[k] {
				continue
			}
			if d == nil {
				d = map[string]bool{}
			}
			d[k] = true
		}
	case a != nil && b != nil && a.parent == b.parent:
		d = getsDiffer(a, b, slices.Concat(slices.Collect(maps.Keys(a.own)), slices.Collect(maps.Keys(b.own)),
			slices.Collect(maps.Keys(a.gone)), slices.Collect(maps.Keys(b.gone))))
	default:
		fa, fb := a.flat(), b.flat()
		d = getsDiffer(fa, fb, slices.Concat(slices.Collect(maps.Keys(fa.own)), slices.Collect(maps.Keys(fb.own))))
	}
	if memo != nil {
		memo[key] = d
	}
	return d
}

// layerSame says whether a and b set the same (their own layers, not
// their parents').
func layerSame(a, b *Customs) bool {
	if a.local != b.local || len(a.gone) != len(b.gone) || !tokenMapsSame(a.own, b.own) {
		return false
	}
	for k := range a.gone {
		if !b.gone[k] {
			return false
		}
	}
	return true
}

// getsDiffer is which of names differ between a and b.
func getsDiffer(a, b *Customs, names []string) map[string]bool {
	var d map[string]bool
	for _, k := range names {
		if d[k] {
			continue
		}
		va, oka := a.Get(k)
		vb, okb := b.Get(k)
		if oka != okb || !tokensSame(va, vb) {
			if d == nil {
				d = map[string]bool{}
			}
			d[k] = true
		}
	}
	return d
}

func tokensSame(a, b []css.Token) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 || &a[0] == &b[0] {
		return true
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func tokenMapsSame(a, b map[string][]css.Token) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || len(va) != len(vb) {
			return false
		}
		if len(va) == 0 || &va[0] == &vb[0] {
			continue
		}
		for i := range va {
			if va[i] != vb[i] {
				return false
			}
		}
	}
	return true
}
