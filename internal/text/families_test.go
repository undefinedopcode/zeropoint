package text

import (
	"testing"
	"time"
)

func TestFamilies(t *testing.T) {
	t0 := time.Now()
	fs, err := Families()
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) == 0 {
		t.Skip("no fonts installed")
	}
	t.Logf("%d families in %v", len(fs), time.Since(t0))
	var mono, prop int
	for i, f := range fs {
		if f.Name == "" || f.Name[0] == '.' {
			t.Errorf("family %q", f.Name)
		}
		if i > 0 && fs[i-1].Name == f.Name {
			t.Errorf("%q twice", f.Name)
		}
		if f.Mono {
			mono++
		} else {
			prop++
		}
	}
	if mono == 0 || prop == 0 {
		t.Errorf("%d monospace, %d not", mono, prop)
	}
	for _, f := range fs {
		switch f.Name {
		case "DejaVu Sans Mono", "Menlo", "Noto Sans Mono":
			if !f.Mono {
				t.Errorf("%s: not monospace", f.Name)
			}
		case "DejaVu Sans", "Helvetica", "Noto Sans":
			if f.Mono {
				t.Errorf("%s: monospace", f.Name)
			}
		}
	}
}
