package svg

import (
	"fmt"
	"testing"
)

func filterDoc(t testing.TB, body string) *Doc {
	t.Helper()
	d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg">` + body + `</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFilterOf(t *testing.T) {
	d := filterDoc(t, `<filter id="e"/><rect id="r"/>
<filter id="half" x="0" y="0" width=".5" height="1" color-interpolation-filters="sRGB"><feFlood flood-color="lime"/></filter>
<filter id="px" x="0" y="0" width="calc(25% + 0.25px)" height="1"><feFlood flood-color="lime"/></filter>
<filter id="em" x="0" y="0" width="1em" height="1" font-size="10px"><feFlood/></filter>
<filter id="user" filterUnits="userSpaceOnUse" x="2" y="3" width="50%" height="4"><feFlood/></filter>`)
	for _, id := range []string{"e", "r", "none"} {
		if d.FilterOf(id, 20, 10, [4]float64{0, 0, 20, 10}) != nil {
			t.Errorf("%s: a filter, want none", id)
		}
	}
	for id, want := range map[string][4]float64{
		"half": {-10, 0, 15, 10}, "px": {-10, 0, 15, 10}, "em": {-10, 0, 300, 10}, "user": {2, 3, 10, 4},
	} {
		if got := d.FilterOf(id, 20, 10, [4]float64{-10, 0, 20, 10}).Region(); got != want {
			t.Errorf("%s: region %v, want %v", id, got, want)
		}
	}
	// Two pixels a unit, from (4, 2): lime over the left half, nothing
	// elsewhere.
	pix := make([]byte, 4*48*24)
	for i := range pix {
		pix[i] = 255
	}
	d.FilterOf("half", 20, 10, [4]float64{0, 0, 20, 10}).Apply(pix, 48, 24, 2, 4, 2)
	for _, c := range []struct {
		x, y int
		want [4]byte
	}{{3, 10, [4]byte{}}, {4, 2, [4]byte{0, 255, 0, 255}}, {23, 21, [4]byte{0, 255, 0, 255}}, {24, 10, [4]byte{}}, {10, 22, [4]byte{}}} {
		if got := [4]byte(pix[4*(c.y*48+c.x):]); got != c.want {
			t.Errorf("at %d,%d: %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

// A list of filters: one on what comes of the one before; one that's not
// there is left out; a data: URL's semicolon doesn't end the style.
func TestFilterList(t *testing.T) {
	const fs = `<filter id="g" x="0" y="0" width="1" height="1" color-interpolation-filters="sRGB"><feFlood flood-color="red" width="20"/></filter>`
	pix := render(t, fs+`<rect width="40" height="40" fill="blue" filter="url(#g) url(#none) drop-shadow(20px 0 0 lime)"/>`, 60, 40, nil)
	for x, want := range map[int][4]byte{10: {255, 0, 0, 255}, 30: {0, 255, 0, 255}} {
		if got := pixel(pix, 60, x, 20); !near(got, want, 4) {
			t.Errorf("at %d: %v, want %v", x, got, want)
		}
	}
	if got := declarations(`a:b;filter:url("data:x;y");c:'(;'`); len(got) != 3 {
		t.Errorf("declarations: %q", got)
	}
}

func BenchmarkFilterApply(b *testing.B) {
	for name, prims := range map[string]string{
		"matrix":   `<feColorMatrix values="0 1 0 0 0 1 0 0 0 0 0 0 1 0 0 0 0 0 1 0"/>`,
		"goo":      `<feGaussianBlur stdDeviation="10"/><feColorMatrix values="1 0 0 0 0 0 1 0 0 0 0 0 1 0 0 0 0 0 18 -7" result="g"/><feBlend in="SourceGraphic" in2="g"/>`,
		"grain":    `<feTurbulence type="fractalNoise" baseFrequency="0.8" numOctaves="3"/>`,
		"displace": `<feTurbulence baseFrequency="0.02" result="n"/><feDisplacementMap in="SourceGraphic" in2="n" scale="20"/>`,
	} {
		f := filterDoc(b, `<filter id="f" x="0" y="0" width="1" height="1">`+prims+`</filter>`).FilterOf("f", 400, 400, [4]float64{0, 0, 400, 400})
		b.Run(fmt.Sprint(name, " 400x400"), func(b *testing.B) {
			pix := make([]byte, 4*400*400)
			for i := range pix {
				pix[i] = 200
			}
			for b.Loop() {
				f.Apply(pix, 400, 400, 1, 0, 0)
			}
		})
	}
}
