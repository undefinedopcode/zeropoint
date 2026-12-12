package bench

import "testing"

// newPending are the kernels the new engine can't run yet, and why.
var newPending = map[string]string{
	"json":      "JSON is a Phase 3 built-in",
	"scheduler": "classes and for-of come after Phase 2",
}

// TestNewKernels runs the kernels the new engine can run.
func TestNewKernels(t *testing.T) {
	for _, k := range Kernels {
		if why, ok := newPending[k.Name]; ok {
			t.Logf("%s: skipped (%s)", k.Name, why)
			continue
		}
		src, err := Source(k)
		if err != nil {
			t.Fatal(err)
		}
		run, err := New{}.Load(k.Name, src, NewDoc())
		if err != nil {
			t.Errorf("%s: %v", k.Name, err)
			continue
		}
		got, err := run(k.N)
		if err != nil {
			t.Errorf("%s: %v", k.Name, err)
			continue
		}
		if got != k.Want {
			t.Errorf("%s: got %s, want %s", k.Name, got, k.Want)
		}
	}
}
