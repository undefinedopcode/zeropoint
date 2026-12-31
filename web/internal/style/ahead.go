package style

import (
	"maps"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Ahead is a sheet parsed, and its rules' declarations checked, before a
// Styler wants it: on what fetched it, say. It's not changed after, so
// Stylers can share it.
type Ahead struct {
	sheet    *css.Sheet
	prepared map[declsKey][]decl
}

// ParseAhead parses src. Neither parsing nor checking goes by the page,
// so any goroutine can.
func ParseAhead(src string) *Ahead {
	p := importParser()
	st := &Styler{initial: p.initial}
	sh := p.ParseSheet(src)
	for _, r := range sh.Rules {
		st.prepareRule(r)
	}
	return &Ahead{sheet: sh, prepared: st.prepared}
}

// Imports are what the sheet imports.
func (a *Ahead) Imports() []css.Import { return a.sheet.Imports }

// parse is src's sheet: as it was parsed ahead, or now.
func (st *Styler) parse(src string) *css.Sheet {
	if st.Ahead != nil {
		if a := st.Ahead(src); a != nil {
			if st.prepared == nil {
				st.prepared = make(map[declsKey][]decl, len(a.prepared))
			}
			maps.Copy(st.prepared, a.prepared)
			return a.sheet
		}
	}
	return st.ParseSheet(src)
}

// FontsCame marks for restyling what in doc goes by a font's measures
// (ch, ex, lh of a normal line…), the fonts there are having changed.
func (st *Styler) FontsCame(doc *dom.Document) {
	if st.MetricsUsed {
		doc.Root.MarkStyle(true)
		return
	}
	doc.Root.WalkShadow(func(n *dom.Node) bool {
		if c := Of(n); c != nil && c.measured() {
			n.MarkStyle(false)
		}
		return true
	})
}

// measured says whether any of the element's styles measured a font.
func (c *Computed) measured() bool {
	if c.Style.measured {
		return true
	}
	for _, s := range c.generated() {
		if s != nil && s.measured {
			return true
		}
	}
	for _, s := range c.Extras.Made() {
		if s.measured {
			return true
		}
	}
	if p := dom.Inner(c.el); p != nil && Of(p) != nil && Of(p).measured() {
		return true
	}
	for _, s := range c.lazy {
		if s != nil && s.measured {
			return true
		}
	}
	return false
}
