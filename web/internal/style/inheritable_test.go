package style

import "testing"

// Every property can be inherited: those that aren't by default need a
// copy for "inherit" (unicode-bidi: inherit once crashed for want of one).
func TestAllPropsInheritable(t *testing.T) {
	for name, p := range props {
		if !p.inherited && p.copy == nil {
			t.Errorf("%s has no copy", name)
		}
	}
}
