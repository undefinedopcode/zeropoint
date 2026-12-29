package style

import "testing"

func TestBorderShape(t *testing.T) {
	for _, c := range [][2]string{
		{"circle() half-border-box", "circle()"},
		{"circle() border-box circle() content-box", "circle() circle() content-box"},
		{"circle() border-box circle() border-box", "circle() border-box"},
		{"circle() half-border-box circle() half-border-box", "circle()"},
		{"circle(closest-corner at 20px 50px)", "circle(closest-corner at 20px 50px)"},
		{"border-box", "none"},
		{"circle() circle() circle()", "none"},
	} {
		doc, _ := styled(t, `<p id=a style="border-shape:`+c[0]+`"></p>`, testEnv)
		s := sel(t, doc, "#a")
		if got := s.SaidValue("border-shape"); got != c[1] {
			t.Errorf("%s is %q, want %q", c[0], got, c[1])
		}
		if (s.BorderShape != nil) != (c[1] != "none") {
			t.Errorf("%s: its shape is %v", c[0], s.BorderShape)
		}
	}
	doc, _ := styled(t, `<p id=a style="writing-mode:vertical-rl"></p>`, testEnv)
	if at := sel(t, doc, "#a").BorderSides(); at != [4]int{1, 0, 3, 2} {
		t.Errorf("sides go %v", at)
	}
}
