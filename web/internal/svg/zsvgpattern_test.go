package svg

import "testing"

func TestPatterns(t *testing.T) {
	red, blue, none := [4]byte{255, 0, 0, 255}, [4]byte{0, 0, 255, 255}, [4]byte{}
	// A 20×20 tile: its top left 10×10 red, the rest clear.
	cell := `<rect width="10" height="10" fill="red"/>`
	for _, c := range []struct {
		name, body string
		at         map[[2]int][4]byte
	}{
		{"in user space, repeated", `<pattern id="p" patternUnits="userSpaceOnUse" width="20" height="20">` + cell + `</pattern>` +
			`<rect width="100" height="100" fill="url(#p)"/>`,
			map[[2]int][4]byte{{5, 5}: red, {15, 5}: none, {25, 25}: red, {85, 65}: red, {95, 95}: none}},
		{"from its x, y", `<pattern id="p" patternUnits="userSpaceOnUse" x="5" y="5" width="20" height="20">` + cell + `</pattern>` +
			`<rect width="100" height="100" fill="url(#p)"/>`,
			map[[2]int][4]byte{{2, 2}: none, {7, 7}: red, {12, 12}: red, {16, 16}: none, {27, 27}: red}},
		{"in the box's units", `<pattern id="p" width="0.25" height="0.5">` + cell + `</pattern>` +
			`<rect x="20" y="20" width="80" height="40" fill="url(#p)"/>`,
			map[[2]int][4]byte{{25, 25}: red, {35, 25}: none, {45, 45}: red, {55, 25}: none}},
		{"its content in the box's units", `<pattern id="p" width="1" height="1" patternContentUnits="objectBoundingBox"><rect width="0.5" height="1" fill="blue"/></pattern>` +
			`<rect x="20" y="20" width="60" height="60" fill="url(#p)"/>`,
			map[[2]int][4]byte{{30, 50}: blue, {70, 50}: none}},
		{"a view box", `<pattern id="p" patternUnits="userSpaceOnUse" width="20" height="20" viewBox="0 0 2 2"><rect width="1" height="1" fill="red"/></pattern>` +
			`<rect width="100" height="100" fill="url(#p)"/>`,
			map[[2]int][4]byte{{5, 5}: red, {15, 5}: none}},
		{"transformed", `<pattern id="p" patternUnits="userSpaceOnUse" width="20" height="20" patternTransform="translate(10 0)">` + cell + `</pattern>` +
			`<rect width="100" height="100" fill="url(#p)"/>`,
			map[[2]int][4]byte{{5, 5}: none, {15, 5}: red}},
		{"its href's", `<pattern id="a" patternUnits="userSpaceOnUse" width="20" height="20">` + cell + `</pattern>` +
			`<pattern id="p" href="#a" x="10"/><rect width="100" height="100" fill="url(#p)"/>`,
			map[[2]int][4]byte{{5, 5}: none, {15, 5}: red}},
		{"stroked with", `<pattern id="p" patternUnits="userSpaceOnUse" width="20" height="20">` + cell + `</pattern>` +
			`<line x1="0" y1="5" x2="100" y2="5" stroke="url(#p)" stroke-width="4"/>`,
			map[[2]int][4]byte{{5, 5}: red, {15, 5}: none, {5, 15}: none}},
		{"none: its fallback", `<pattern id="p" width="0" height="0"/><rect width="100" height="100" fill="url(#p) blue"/>`,
			map[[2]int][4]byte{{50, 50}: blue}},
		{"inheriting from its own", `<g fill="blue"><pattern id="p" patternUnits="userSpaceOnUse" width="20" height="20"><rect width="10" height="10"/></pattern></g>` +
			`<rect width="100" height="100" fill="url(#p)"/>`,
			map[[2]int][4]byte{{5, 5}: blue}},
		{"itself in it: nothing", `<pattern id="p" patternUnits="userSpaceOnUse" width="20" height="20"><rect width="10" height="10" fill="url(#p)"/></pattern>` +
			`<rect width="100" height="100" fill="url(#p)"/>`,
			map[[2]int][4]byte{{5, 5}: none}},
	} {
		t.Run(c.name, func(t *testing.T) {
			pix := render(t, c.body, 100, 100, nil)
			for at, want := range c.at {
				if got := pixel(pix, 100, at[0], at[1]); !near(got, want, 2) {
					t.Errorf("at %v: %v, want %v", at, got, want)
				}
			}
		})
	}
	// Changing the pattern's content changes what it paints.
	doc := func(fill string) *Doc {
		d, _ := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><pattern id="p" patternUnits="userSpaceOnUse" width="20" height="20"><rect width="10" height="10" fill="` + fill + `"/></pattern>` +
			`<rect x="10" y="10" width="40" height="40" fill="url(#p)"/><rect x="60" y="60" width="20" height="20" fill="green"/></svg>`))
		return d
	}
	rs, ok := doc("blue").Paints(100, 100).Changed(doc("red").Paints(100, 100))
	if !ok || len(rs) != 1 || rs[0].X1 > 60 {
		t.Errorf("changed %v %v, want the patterned rect", rs, ok)
	}
}
