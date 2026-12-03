package style

import (
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// The ancestor filter: while the styler walks the document, a counting
// Bloom filter holds the tags, ids and classes of the elements above the
// one being styled. A rule whose selector needs an ancestor with one the
// filter hasn't can't match, and isn't tried (most descendant selectors,
// on most elements).

const filterBits = 1 << 12

type ancFilter struct {
	on     bool
	counts [filterBits]uint8
}

func fhash(kind byte, s string, lower bool) uint32 {
	h := uint32(2166136261)
	h = (h ^ uint32(kind)) * 16777619
	for i := 0; i < len(s); i++ {
		c := s[i]
		if lower && c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		h = (h ^ uint32(c)) * 16777619
	}
	return h
}

func (f *ancFilter) slots(h uint32) [2]uint32 {
	return [2]uint32{h % filterBits, (h >> 16) % filterBits}
}

func (f *ancFilter) add(h uint32, d int) {
	for _, i := range f.slots(h) {
		switch c := f.counts[i]; {
		case c == 255:
			// Stuck: never taken out (it only lets more through).
		case d > 0:
			f.counts[i] = c + 1
		case c > 0:
			f.counts[i] = c - 1
		}
	}
}

func (f *ancFilter) has(h uint32) bool {
	s := f.slots(h)
	return f.counts[s[0]] > 0 && f.counts[s[1]] > 0
}

// push adds (d > 0) or takes away an element's tag, id and classes.
func (f *ancFilter) push(n *dom.Node, d int) {
	f.add(fhash('t', n.Tag, true), d)
	if id := n.ID(); id != "" {
		f.add(fhash('#', id, false), d)
	}
	for _, c := range n.Classes() {
		f.add(fhash('.', c, false), d)
	}
}

// ancestors are what a selector needs its subject's ancestors to have
// (a few of them: ids and classes first).
func ancestors(sel *css.Complex) []uint32 {
	if sel.Lead != 0 {
		return nil
	}
	var ids, others []uint32
	for i := range len(sel.Compounds) - 1 {
		if c := sel.Combinators[i]; c != ' ' && c != '>' {
			continue // a sibling's
		}
		cp := &sel.Compounds[i]
		if cp.Tag != "" && cp.Tag != "*" {
			others = append(others, fhash('t', cp.Tag, true))
		}
		for _, s := range cp.Simple {
			switch s.Kind {
			case css.SelID:
				ids = append(ids, fhash('#', s.Name, false))
			case css.SelClass:
				others = append(others, fhash('.', s.Name, false))
			}
		}
	}
	out := append(ids, others...)
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

// mayMatch says whether a rule's selector can match, by the filter.
func (r *rule) mayMatch(f *ancFilter) bool {
	if !f.on {
		return true
	}
	for _, h := range r.anc {
		if !f.has(h) {
			return false
		}
	}
	return true
}
