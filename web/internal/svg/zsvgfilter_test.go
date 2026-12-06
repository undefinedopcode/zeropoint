package svg

import (
	"testing"
)

func near(a, b [4]byte, tol int) bool {
	for i := range a {
		if d := int(a[i]) - int(b[i]); d < -tol || d > tol {
			return false
		}
	}
	return true
}

func TestMasks(t *testing.T) {
	red, none := [4]byte{255, 0, 0, 255}, [4]byte{}
	for _, c := range []struct {
		name, body string
		at         map[[2]int][4]byte
	}{
		{"luminance", `<mask id="m"><rect width="50" height="100" fill="white"/><rect x="50" width="25" height="100" fill="#777"/></mask>` +
			`<rect width="100" height="100" fill="red" mask="url(#m)"/>`,
			map[[2]int][4]byte{{25, 50}: red, {60, 50}: {119, 0, 0, 119}, {90, 50}: none}},
		{"alpha", `<mask id="m" mask-type="alpha"><rect width="50" height="100" fill="black"/></mask><rect width="100" height="100" fill="red" mask="url(#m)"/>`,
			map[[2]int][4]byte{{25, 50}: red, {75, 50}: none}},
		{"content in the box's units", `<mask id="m" maskContentUnits="objectBoundingBox"><rect width="0.5" height="1" fill="white"/></mask>` +
			`<rect x="20" y="20" width="60" height="60" fill="red" mask="url(#m)"/>`,
			map[[2]int][4]byte{{30, 50}: red, {60, 50}: none}},
		// (A stroke's past the box: the region, 2 past it here, cuts it.)
		{"its region (the box's, 120%)", `<mask id="m"><rect width="100" height="100" fill="white"/></mask>` +
			`<rect x="40" y="40" width="20" height="20" fill="red" stroke="red" stroke-width="20" mask="url(#m)"/>`,
			map[[2]int][4]byte{{50, 50}: red, {39, 50}: red, {33, 50}: none}},
		{"in user space", `<mask id="m" maskUnits="userSpaceOnUse" x="0" y="0" width="100" height="100"><rect width="100" height="100" fill="white"/></mask>` +
			`<rect x="40" y="40" width="20" height="20" fill="red" stroke="red" stroke-width="20" mask="url(#m)"/>`,
			map[[2]int][4]byte{{50, 50}: red, {33, 50}: red}},
		// A group masked as one: its overlapping halves don't show through
		// each other.
		{"a group, as one", `<mask id="m"><rect width="100" height="100" fill="#777"/></mask>` +
			`<g mask="url(#m)"><rect width="100" height="100" fill="blue"/><rect width="100" height="100" fill="red"/></g>`,
			map[[2]int][4]byte{{50, 50}: {119, 0, 0, 119}}},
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
}

func TestFilters(t *testing.T) {
	red, none := [4]byte{255, 0, 0, 255}, [4]byte{}
	sq := `<rect x="30" y="30" width="40" height="40" fill="red" filter="url(#f)"/>`
	for _, c := range []struct {
		name, body string
		at         map[[2]int][4]byte
		// faint: points with some ink, but not all
		faint [][2]int
	}{
		{"blurred", `<filter id="f"><feGaussianBlur stdDeviation="3"/></filter>` + sq,
			map[[2]int][4]byte{{50, 50}: red, {10, 10}: none}, [][2]int{{29, 50}, {71, 50}}},
		{"a small blur", `<filter id="f"><feGaussianBlur stdDeviation="0.7"/></filter>` + sq,
			map[[2]int][4]byte{{50, 50}: red, {27, 50}: none}, [][2]int{{29, 50}}},
		{"offset", `<filter id="f" x="0" y="0" width="2" height="2"><feOffset dx="10" dy="5"/></filter>` + sq,
			map[[2]int][4]byte{{35, 50}: none, {75, 50}: red, {50, 72}: red}, nil},
		{"cut to its region", `<filter id="f"><feOffset dx="20"/></filter>` + sq,
			map[[2]int][4]byte{{60, 50}: red, {78, 50}: none}, nil},
		{"flood, in the shape", `<filter id="f"><feFlood flood-color="blue"/><feComposite in2="SourceAlpha" operator="in"/></filter>` + sq,
			map[[2]int][4]byte{{50, 50}: {0, 0, 255, 255}, {28, 50}: none}, nil},
		{"a subregion", `<filter id="f"><feFlood flood-color="blue" x="30" y="30" width="20" height="40"/></filter>` + sq,
			map[[2]int][4]byte{{40, 50}: {0, 0, 255, 255}, {60, 50}: none}, nil},
		{"merged", `<filter id="f" x="0" y="0" width="2" height="2"><feOffset dx="10" result="o"/><feMerge><feMergeNode in="o"/><feMergeNode in="SourceGraphic"/></feMerge></filter>` + sq,
			map[[2]int][4]byte{{35, 50}: red, {75, 50}: red, {85, 50}: none}, nil},
		{"grayed", `<filter id="f"><feColorMatrix type="saturate" values="0"/></filter>` + sq,
			map[[2]int][4]byte{{50, 50}: {127, 127, 127, 255}}, nil}, // (in linearRGB)
		{"grayed in sRGB", `<filter id="f" color-interpolation-filters="sRGB"><feColorMatrix type="saturate" values="0"/></filter>` + sq,
			map[[2]int][4]byte{{50, 50}: {54, 54, 54, 255}}, nil},
		{"inverted", `<filter id="f"><feComponentTransfer><feFuncR type="table" tableValues="1 0"/><feFuncB type="linear" slope="0" intercept="1"/></feComponentTransfer></filter>` + sq,
			map[[2]int][4]byte{{50, 50}: {0, 0, 255, 255}}, nil},
		{"dilated", `<filter id="f"><feMorphology operator="dilate" radius="3"/></filter>` + sq,
			map[[2]int][4]byte{{28, 50}: red, {26, 50}: none}, nil},
		{"multiplied", `<filter id="f"><feFlood flood-color="#00ff00" result="g"/><feBlend in="SourceGraphic" in2="g" mode="screen"/></filter>` + sq,
			map[[2]int][4]byte{{50, 50}: {255, 255, 0, 255}}, nil},
		{"a drop shadow (its name's case aside)", `<filter id="f" x="0" y="0" width="2" height="2"><fedropshadow dx="10" dy="0" stdDeviation="0" flood-color="blue"/></filter>` + sq,
			map[[2]int][4]byte{{50, 50}: red, {75, 50}: {0, 0, 255, 255}}, nil},
		{"CSS functions", `<rect x="30" y="30" width="40" height="40" fill="red" style="filter: drop-shadow(10px 0 blue) opacity(50%)"/>`,
			map[[2]int][4]byte{{50, 50}: {128, 0, 0, 128}, {75, 50}: {0, 0, 128, 128}}, nil},
		{"CSS blur reaches past the box", `<rect x="30" y="30" width="40" height="40" fill="red" filter="blur(4px)"/>`,
			map[[2]int][4]byte{{50, 50}: red}, [][2]int{{24, 50}}},
		{"no such filter: none", `<rect x="30" y="30" width="40" height="40" fill="red" filter="url(#nope)"/>`,
			map[[2]int][4]byte{{50, 50}: red}, nil},
		{"then clipped", `<clipPath id="c"><rect width="50" height="100"/></clipPath><filter id="f"><feGaussianBlur stdDeviation="3"/></filter>` +
			`<rect x="30" y="30" width="40" height="40" fill="red" filter="url(#f)" clip-path="url(#c)"/>`,
			map[[2]int][4]byte{{40, 50}: red, {60, 50}: none}, [][2]int{{28, 50}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			pix := render(t, c.body, 100, 100, nil)
			for at, want := range c.at {
				if got := pixel(pix, 100, at[0], at[1]); !near(got, want, 3) {
					t.Errorf("at %v: %v, want %v", at, got, want)
				}
			}
			for _, at := range c.faint {
				if a := pixel(pix, 100, at[0], at[1])[3]; a < 10 || a > 245 {
					t.Errorf("at %v: alpha %d, want some", at, a)
				}
			}
		})
	}
}

// A filtered element's change redraws its filter's region; a masked
// one's mask's change, what it masks.
func TestFilterChanges(t *testing.T) {
	doc := func(fill, maskFill string) *Doc {
		d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100">` +
			`<filter id="f"><feGaussianBlur stdDeviation="4"/></filter><mask id="m"><rect width="200" height="100" fill="` + maskFill + `"/></mask>` +
			`<rect x="20" y="20" width="40" height="40" fill="` + fill + `" filter="url(#f)"/>` +
			`<rect x="120" y="20" width="40" height="40" fill="blue" mask="url(#m)"/></svg>`))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a, b := doc("red", "white"), doc("green", "white")
	rs, ok := b.Paints(200, 100).Changed(a.Paints(200, 100))
	if !ok || len(rs) != 1 || rs[0].X0 > 16 || rs[0].X1 < 64 || rs[0].X1 > 100 {
		t.Errorf("filtered: changed %v %v, want its region (16…64)", rs, ok)
	}
	if got, want := b.RenderOver(200, 100, a.Render(200, 100), rs), b.Render(200, 100); string(got) != string(want) {
		t.Error("drawn over, not as drawn whole")
	}
	c := doc("red", "#777")
	rs, ok = c.Paints(200, 100).Changed(a.Paints(200, 100))
	if !ok || len(rs) != 1 || rs[0].X0 < 100 {
		t.Errorf("masked: changed %v %v, want only the masked one", rs, ok)
	}
}
