package style

import (
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// within says what the sheets use :focus-within for, which changes with
// the focus of anything inside an element.
type within struct {
	up  bool // it's used: the ancestors' styles
	all bool // before a combinator, or in another's argument: anything's
}

// FocusWithin says what else an element gaining or losing the focus can
// restyle, by :focus-within: its ancestors (up), or all there is.
func (st *Styler) FocusWithin() (up, all bool) {
	if st.within == nil || st.withinFor != len(st.rules) {
		st.within, st.withinFor = &within{}, len(st.rules)
		for _, r := range st.rules {
			if r.sel.UsesState() {
				st.within.note(r.sel)
			}
			if r.scope.UsesState() {
				for _, c := range r.scoping() {
					st.within.note(c)
				}
			}
		}
	}
	return st.within.up, st.within.all
}

var stateNames = map[string]dom.State{"hover": dom.Hover, "active": dom.Active, "focus": dom.Focus,
	"focus-visible": dom.FocusVisible, "checked": dom.Checked, "indeterminate": dom.Indeterminate, "open": dom.PickerOpen,
	"target": dom.Target, "defined": dom.Custom, "playing": dom.Playing, "paused": dom.Playing, "seeking": dom.Seeking,
	"buffering": dom.Buffering, "muted": dom.Muted,
	"target-current": dom.TargetCurrent, "target-before": dom.TargetBefore, "target-after": dom.TargetAfter}

func (w *within) note(c *css.Complex) {
	last := len(c.Compounds) - 1
	for i := range c.Compounds {
		var visit func(ss []css.Simple, nested bool)
		visit = func(ss []css.Simple, nested bool) {
			for _, s := range ss {
				if s.Kind != css.SelPseudo {
					continue
				}
				if s.Name == "focus-within" {
					w.up = true
					w.all = w.all || i != last || nested
				}
				for _, a := range s.Args {
					for _, acp := range a.Compounds {
						visit(acp.Simple, nested || len(a.Compounds) > 1 || s.Name == "has")
					}
				}
			}
		}
		visit(c.Compounds[i].Simple, false)
	}
}
