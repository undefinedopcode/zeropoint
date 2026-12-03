package css

import (
	"strings"
	"testing"
)

func TestURange(t *testing.T) {
	sh := Parse(`@font-face { font-family: X; unicode-range: U+0000-00FF, U+1E00-1E9F, U+4??, u+20AC; } u+a { color: red }`, Options{})
	var got []string
	for _, d := range sh.FontFaces[0].Decls {
		if d.Name == "unicode-range" {
			for _, tk := range d.Value {
				if tk.Kind == URange {
					got = append(got, tk.Value)
				}
			}
		}
	}
	if strings.Join(got, " ") != "U+0000-00FF U+1E00-1E9F U+4?? u+20AC" {
		t.Errorf("ranges %q", got)
	}
	if len(sh.Rules) != 1 || len(sh.Rules[0].Selectors) != 1 {
		t.Errorf("the u+a rule: %+v", sh.Rules)
	}
}
