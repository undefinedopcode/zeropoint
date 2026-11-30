package css

import "testing"

func TestParseColor(t *testing.T) {
	for _, c := range []struct {
		in   string
		want Color
	}{
		{"#fff", Color{1, 1, 1, 1}},
		{"#ff000080", Color{1, 0, 0, 128.0 / 255}},
		{"#0f08", Color{0, 1, 0, 136.0 / 255}},
		{"rgb(255, 0, 0)", Color{1, 0, 0, 1}},
		{"rgba(0 0 255 / 50%)", Color{0, 0, 1, 0.5}},
		{"hsl(120, 100%, 50%)", Color{0, 1, 0, 1}},
		{"rebeccapurple", Color{0x66 / 255.0, 0x33 / 255.0, 0x99 / 255.0, 1}},
		{"transparent", Color{}},
	} {
		got, ok := ParseColor(c.in)
		d := func(a, b float32) bool { return a-b > 0.003 || b-a > 0.003 }
		if !ok || d(got.R, c.want.R) || d(got.G, c.want.G) || d(got.B, c.want.B) || d(got.A, c.want.A) {
			t.Errorf("%s: got %+v %v, want %+v", c.in, got, ok, c.want)
		}
	}
	for _, bad := range []string{"#12", "rgb(1)", "nocolour", "#ggg"} {
		if _, ok := ParseColor(bad); ok {
			t.Errorf("%s parsed", bad)
		}
	}
}

func TestSplitTop(t *testing.T) {
	got := SplitTop("a, rgb(1, 2, 3), b", ',')
	if len(got) != 3 || got[1] != " rgb(1, 2, 3)" {
		t.Fatalf("%q", got)
	}
	if s := StripComments("a /* x */ b '/* kept */'"); s != "a   b '/* kept */'" {
		t.Fatalf("%q", s)
	}
}
