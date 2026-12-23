package style

import (
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// reachEnt is a compound in a rule's selector that asks for a state, and
// what a change of it reaches when an element matches the compound.
type reachEnt struct {
	cp              *css.Compound
	self, desc, sib bool
}

type reachInfo struct {
	ents map[dom.State][]reachEnt
	all  map[dom.State]bool
	up   bool // :focus-within
}

// StateReach says whose styles a change of n's interactive state s
// (dom.Hover, Active, Focus or FocusVisible) can change, by the rules
// whose selectors n can match with that state: its own (self), its
// descendants' (desc), and its later siblings' and theirs (sib). all
// says a rule asks in a way only restyling everything answers (:has()
// with the state in it, or :focus-within before a combinator). up says
// rules use :focus-within, so the ancestors' styles can change with the
// focus.
func (st *Styler) StateReach(n *dom.Node, s dom.State) (self, desc, sib, all, up bool) {
	if st.reach == nil || st.reachFor != len(st.rules) {
		st.reach = &reachInfo{ents: map[dom.State][]reachEnt{}, all: map[dom.State]bool{}}
		st.reachFor = len(st.rules)
		for _, r := range st.rules {
			if r.sel.UsesState() {
				st.reach.note(r.sel)
			}
			if r.scope.UsesState() {
				for _, c := range r.scoping() {
					st.reach.note(c)
				}
			}
		}
	}
	ri := st.reach
	if ri.all[s] {
		return true, true, true, true, false
	}
	for _, e := range ri.ents[s] {
		if (e.self && self || !e.self) && (e.desc && desc || !e.desc) && (e.sib && sib || !e.sib) {
			continue // adds nothing
		}
		if n == nil || e.cp.MatchesAssumingState(n) {
			self, desc, sib = self || e.self, desc || e.desc, sib || e.sib
		}
	}
	return self, desc, sib, false, s == dom.Focus && ri.up
}

var stateNames = map[string]dom.State{"hover": dom.Hover, "active": dom.Active, "focus": dom.Focus,
	"-moz-focusring": dom.Focus, "focus-visible": dom.FocusVisible, "checked": dom.Checked, "indeterminate": dom.Indeterminate}

// note adds what a selector's state pseudo-classes reach.
func (ri *reachInfo) note(c *css.Complex) {
	last := len(c.Compounds) - 1
	for i := range c.Compounds {
		cp := &c.Compounds[i]
		var found []dom.State
		var visit func(ss []css.Simple, nested bool)
		visit = func(ss []css.Simple, nested bool) {
			for _, s := range ss {
				if s.Kind != css.SelPseudo {
					continue
				}
				if s.Name == "focus-within" {
					ri.up = true
					if i != last || nested {
						ri.all[dom.Focus] = true
					}
				}
				if f, ok := stateNames[s.Name]; ok {
					if nested {
						// In :has(), or a selector list whose complex
						// selectors aren't followed here: everything.
						ri.all[f] = true
					}
					found = append(found, f)
				}
				for _, a := range s.Args {
					if len(a.Compounds) > 1 || s.Name == "has" {
						for _, acp := range a.Compounds {
							visit(acp.Simple, true)
						}
						continue
					}
					for _, acp := range a.Compounds {
						visit(acp.Simple, nested)
					}
				}
			}
		}
		visit(cp.Simple, false)
		for _, f := range found {
			e := reachEnt{cp: cp, self: i == last}
			for _, comb := range c.Combinators[i:] {
				switch comb {
				case ' ', '>':
					e.desc = true
				case '+', '~':
					e.sib = true
				}
			}
			ri.ents[f] = append(ri.ents[f], e)
		}
	}
	// ::part(x):hover: the part element's own state.
	if c.PartState != nil {
		for _, sm := range c.PartState.Simple {
			if f, ok := stateNames[sm.Name]; ok && sm.Kind == css.SelPseudo {
				ri.ents[f] = append(ri.ents[f], reachEnt{cp: c.PartState, self: true})
			}
		}
	}
}
