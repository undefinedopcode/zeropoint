package svg

import (
	"strconv"
	"testing"
)

func render(t *testing.T, body string, w, h int, setup func(*Doc)) []byte {
	t.Helper()
	d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="` + itoa(w) + `" height="` + itoa(h) + `">` + body + `</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		setup(d)
	}
	return d.Render(w, h)
}

func itoa(n int) string { return strconv.Itoa(n) }

// A square marker 10×10 (in a 10×10 view box, its reference its middle)
// shows where it's drawn by the ink it leaves.
const square = `<marker id="m" viewBox="0 0 10 10" refX="5" refY="5" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse"><rect width="10" height="10" fill="red"/></marker>`

func TestMarkers(t *testing.T) {
	for _, c := range []struct {
		name, body     string
		x0, y0, x1, y1 int
	}{
		{"end of a line", square + `<line x1="20" y1="50" x2="80" y2="50" marker-end="url(#m)"/>`, 75, 45, 85, 55},
		{"start of a line", square + `<line x1="20" y1="50" x2="80" y2="50" marker-start="url(#m)"/>`, 15, 45, 25, 55},
		{"mids of a polyline", square + `<polyline points="10,10 50,10 50,90" fill="none" marker-mid="url(#m)"/>`, 45, 5, 55, 15},
		{"all, the marker shorthand by CSS", `<style>path { marker: url(#m) }</style>` + square + `<path d="M10 10 L50 10 L90 10"/>`, 5, 5, 95, 15},
		{"scaled by the stroke's width", `<marker id="m" viewBox="0 0 10 10" refX="5" refY="5" markerWidth="2" markerHeight="2"><rect width="10" height="10" fill="red"/></marker>` +
			`<line x1="20" y1="50" x2="50" y2="50" stroke-width="10" marker-end="url(#m)"/>`, 40, 40, 60, 60},
		{"clipped to its box", `<marker id="m" refX="0" refY="0" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse"><rect x="-20" y="-20" width="100" height="100" fill="red"/></marker>` +
			`<line x1="20" y1="50" x2="50" y2="50" marker-end="url(#m)"/>`, 50, 50, 60, 60},
		{"overflowing", `<marker id="m" overflow="visible" refX="0" refY="0" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse"><rect x="0" y="0" width="20" height="5" fill="red"/></marker>` +
			`<line x1="20" y1="50" x2="50" y2="50" marker-end="url(#m)"/>`, 50, 50, 70, 55},
		// An arrow pointing right (along +x), at the end of a line going
		// down: turned to point down.
		{"oriented along it", `<marker id="m" orient="auto" refX="0" refY="2" markerWidth="20" markerHeight="4" markerUnits="userSpaceOnUse"><rect width="20" height="4" fill="red"/></marker>` +
			`<line x1="50" y1="10" x2="50" y2="50" marker-end="url(#m)"/>`, 48, 50, 52, 70},
		{"reversed at the start", `<marker id="m" orient="auto-start-reverse" refX="0" refY="2" markerWidth="20" markerHeight="4" markerUnits="userSpaceOnUse"><rect width="20" height="4" fill="red"/></marker>` +
			`<line x1="50" y1="30" x2="50" y2="80" marker-start="url(#m)"/>`, 48, 10, 52, 30},
		{"a fixed angle", `<marker id="m" orient="90deg" refX="0" refY="2" markerWidth="20" markerHeight="4" markerUnits="userSpaceOnUse"><rect width="20" height="4" fill="red"/></marker>` +
			`<line x1="10" y1="50" x2="50" y2="50" marker-end="url(#m)"/>`, 48, 50, 52, 70},
	} {
		t.Run(c.name, func(t *testing.T) {
			pix := render(t, c.body, 100, 100, nil)
			// Only the marker is red (the lines have no stroke).
			x0, y0, x1, y1 := 100, 100, -1, -1
			for y := range 100 {
				for x := range 100 {
					if p := pixel(pix, 100, x, y); p[0] > 127 && p[3] > 127 {
						x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
					}
				}
			}
			if [4]int{x0, y0, x1, y1} != [4]int{c.x0, c.y0, c.x1, c.y1} {
				t.Errorf("marker at %d,%d to %d,%d, want %d,%d to %d,%d", x0, y0, x1, y1, c.x0, c.y0, c.x1, c.y1)
			}
		})
	}
}

// A marker's content inherits from its own ancestors; context-stroke is
// the shape's stroke.
func TestMarkerPaint(t *testing.T) {
	body := `<g fill="blue"><marker id="m" refX="5" refY="5" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse">` +
		`<rect width="5" height="10"/><rect x="5" width="5" height="10" fill="context-stroke"/></marker></g>` +
		`<g fill="yellow"><line x1="10" y1="50" x2="50" y2="50" stroke="lime" stroke-width="0.01" marker-end="url(#m)"/></g>`
	pix := render(t, body, 100, 100, nil)
	if p := pixel(pix, 100, 47, 50); p != [4]byte{0, 0, 255, 255} {
		t.Errorf("inherited fill %v, want blue", p)
	}
	if p := pixel(pix, 100, 52, 50); p != [4]byte{0, 255, 0, 255} {
		t.Errorf("context-stroke %v, want lime", p)
	}
}

// The root <svg>'s own properties are inherited.
func TestRootProperties(t *testing.T) {
	d, _ := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10" fill="red" style="color: blue"><rect width="5" height="5"/><rect x="5" width="5" height="5" fill="currentColor"/></svg>`))
	pix := d.Render(10, 10)
	if p := pixel(pix, 10, 2, 2); p != [4]byte{255, 0, 0, 255} {
		t.Errorf("fill %v, want the root's red", p)
	}
	if p := pixel(pix, 10, 7, 2); p != [4]byte{0, 0, 255, 255} {
		t.Errorf("currentColor %v, want the root's blue", p)
	}
}

// A 2×2 picture: red, green / blue, white.
func quad() *Picture {
	return &Picture{W: 2, H: 2, Key: "quad", Pix: []byte{255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 255, 255, 255, 255, 255}}
}

func TestImage(t *testing.T) {
	pics := func(d *Doc) {
		inner, _ := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 1"><rect width="1" height="1" fill="red"/><rect x="1" width="1" height="1" fill="blue"/></svg>`))
		d.Image = func(href string) *Picture {
			switch href {
			case "quad.png":
				return quad()
			case "pic.svg":
				return &Picture{Doc: inner, Key: "pic"}
			}
			return nil
		}
	}
	red, green, blue, white, none := [4]byte{255, 0, 0, 255}, [4]byte{0, 255, 0, 255}, [4]byte{0, 0, 255, 255}, [4]byte{255, 255, 255, 255}, [4]byte{}
	for _, c := range []struct {
		name, body string
		at         map[[2]int][4]byte
	}{
		{"stretched over its box", `<image href="quad.png" x="10" y="10" width="40" height="40" preserveAspectRatio="none" image-rendering="pixelated"/>`,
			map[[2]int][4]byte{{15, 15}: red, {45, 15}: green, {15, 45}: blue, {45, 45}: white, {5, 5}: none, {55, 55}: none}},
		{"natural size, xlink", `<image xlink:href="quad.png" x="10" y="10" image-rendering="pixelated"/>`,
			map[[2]int][4]byte{{10, 10}: red, {11, 11}: white, {12, 12}: none}},
		{"fitted (meet), centred", `<image href="quad.png" width="80" height="40" image-rendering="pixelated"/>`,
			map[[2]int][4]byte{{15, 5}: none, {25, 5}: red, {45, 35}: white, {65, 5}: none}},
		{"filling it (slice), cropped", `<image href="quad.png" width="80" height="40" preserveAspectRatio="xMinYMin slice" image-rendering="pixelated"/>`,
			map[[2]int][4]byte{{5, 5}: red, {75, 5}: green, {75, 35}: green, {5, 45}: none}},
		{"an SVG", `<image href="pic.svg" width="40" height="20"/>`,
			map[[2]int][4]byte{{5, 10}: red, {35, 10}: blue, {5, 25}: none}},
		{"not there", `<image href="nope.png" width="40" height="20"/>`, map[[2]int][4]byte{{5, 5}: none}},
		{"faded", `<image href="quad.png" width="40" height="40" opacity="0.5" image-rendering="pixelated"/>`,
			map[[2]int][4]byte{{5, 5}: {128, 0, 0, 128}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			pix := render(t, c.body, 100, 100, pics)
			for at, want := range c.at {
				got := pixel(pix, 100, at[0], at[1])
				for i := range got {
					if d := int(got[i]) - int(want[i]); d < -1 || d > 1 {
						t.Errorf("at %v: %v, want %v", at, got, want)
						break
					}
				}
			}
		})
	}
	// Smooth by default: between red and green, both.
	pix := render(t, `<image href="quad.png" width="40" height="40" preserveAspectRatio="none"/>`, 100, 100, pics)
	if p := pixel(pix, 100, 20, 5); p[0] < 60 || p[1] < 60 {
		t.Errorf("not smooth: %v", p)
	}
}
