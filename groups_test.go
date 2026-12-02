package zeropoint

import "testing"

func TestNewControlsEvents(t *testing.T) {
	for _, look := range []Look{LookZeropoint, LookMac, LookTahoe} {
		th := look.Theme(true)
		root := Col(
			MixedCheckbox(&th, "all", "Select all"),
			SegmentedToggles(&th, "fmt", Opts("b", "i"), []string{"b"}),
			NumberInput(&th, "size", 12, 0, 100, 1).Suffix("pt"),
			AddRemoveButtons(&th, "list", false),
			PullDown(&th, "act", "Actions", func() *El { return Menu(&th, MenuItem(&th, "dup", "Duplicate", "")) }),
			SmallSwitch(&th, "sw", "", false),
		)
		h := newHarness(t, root)
		h.events()
		got := func() []Event {
			h.frame()
			return h.events()
		}
		has := func(evs []Event, want Event) bool {
			for _, e := range evs {
				if c, ok := e.(Click); ok {
					if w, ok := want.(Click); ok && c.ID == w.ID {
						return true
					}
				} else if e == want {
					return true
				}
			}
			return false
		}
		h.click(h.node("all"))
		if evs := got(); !has(evs, Toggled{ID: "all", On: true}) {
			t.Errorf("%v: mixed check box clicked: %v", look, evs)
		}
		h.click(h.node("fmt.i"))
		if evs := got(); !has(evs, Toggled{ID: "fmt.i", On: true}) {
			t.Errorf("%v: toggle segment clicked: %v", look, evs)
		}
		h.click(h.node("size\x001"))
		if evs := got(); !has(evs, ValueChanged{ID: "size", Value: 13, Final: true}) {
			t.Errorf("%v: step up: %v", look, evs)
		}
		h.click(h.node("list.add"))
		if evs := got(); !has(evs, Click{ID: "list.add"}) {
			t.Errorf("%v: +: %v", look, evs)
		}
		h.click(h.node("list.remove"))
		if evs := got(); has(evs, Click{ID: "list.remove"}) {
			t.Errorf("%v: − sent a click while it can't remove", look)
		}
		h.click(h.node("act"))
		got()
		if h.w.byID("dup") == nil {
			t.Errorf("%v: pull-down clicked: no menu", look)
		}
		h.click(h.node("act")) // and closed again
		h.click(h.node("sw"))
		if evs := got(); !has(evs, Toggled{ID: "sw", On: true}) {
			t.Errorf("%v: small switch: %v", look, evs)
		}
	}
}
