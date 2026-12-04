package style

import "github.com/undefinedopcode/zeropoint/web/internal/css"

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
	out := &Customs{own: map[string][]css.Token{}}
	c.Each(func(k string, v []css.Token) { out.own[k] = v })
	return out
}

// customsSame says whether a and b have the same properties with the
// same values.
func customsSame(a, b *Customs) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return a.Len() == 0 && b.Len() == 0
	}
	if a.parent == b.parent && len(a.gone) == len(b.gone) && tokenMapsSame(a.own, b.own) {
		for k := range a.gone {
			if !b.gone[k] {
				return false
			}
		}
		return true
	}
	return tokenMapsSame(a.flat().own, b.flat().own)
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
