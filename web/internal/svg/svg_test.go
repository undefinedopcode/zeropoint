package svg

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

func pixel(pix []byte, w, x, y int) [4]byte {
	i := 4 * (y*w + x)
	return [4]byte{pix[i], pix[i+1], pix[i+2], pix[i+3]}
}

func TestRender(t *testing.T) {
	d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20" viewBox="0 0 20 10">
<style>.r { fill: #f00 }</style>
<defs><linearGradient id="g"><stop offset="0" stop-color="#000"/><stop offset="1" stop-color="#fff"/></linearGradient></defs>
<rect class="r" width="10" height="10"/>
<rect x="10" width="10" height="10" fill="url(#g)"/>
<g opacity="0.5"><circle cx="5" cy="5" r="2" fill="#00f"/></g></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if w, h, ok := d.Size(); !ok || w != 40 || h != 20 {
		t.Errorf("size %v×%v %v", w, h, ok)
	}
	pix := d.Render(40, 20)
	if p := pixel(pix, 40, 2, 2); p != [4]byte{255, 0, 0, 255} {
		t.Errorf("styled rect: %v", p)
	}
	if p := pixel(pix, 40, 10, 10); p[0] < 120 || p[0] > 135 || p[2] < 120 || p[3] != 255 {
		t.Errorf("half blue over red: %v", p)
	}
	l, r := pixel(pix, 40, 21, 10), pixel(pix, 40, 38, 10)
	if l[0] > 20 || r[0] < 235 {
		t.Errorf("gradient from %v to %v", l, r)
	}
}

func TestSizes(t *testing.T) {
	for src, want := range map[string][3]float64{
		`<svg viewBox="0 0 30 10"/>`:            {0, 0, 0},
		`<svg width="60" viewBox="0 0 30 10"/>`: {60, 20, 1},
		`<svg width="2in" height="10pt"/>`:      {192, 10 * 96.0 / 72, 1},
		`<svg/>`:                                {0, 0, 0},
	} {
		d, err := Parse([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		w, h, ok := d.Size()
		if math.Abs(w-want[0]) > 1e-9 || math.Abs(h-want[1]) > 1e-9 || ok != (want[2] == 1) {
			t.Errorf("%s: %v×%v %v", src, w, h, ok)
		}
	}
	d, _ := Parse([]byte(`<svg viewBox="0 0 30 10"/>`))
	if d.Ratio() != 3 {
		t.Errorf("ratio %v", d.Ratio())
	}
}

func TestTransformParse(t *testing.T) {
	m := parseTransform("translate(10,20) scale(2)")
	if p := m.Apply(icon.Point{X: 1, Y: 1}); p.X != 12 || p.Y != 22 {
		t.Errorf("%v", p)
	}
}

// What a drawing program keeps in entities of its DOCTYPE is used.
func TestOwnEntities(t *testing.T) {
	d, err := Parse([]byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.0//EN" "svg10.dtd" [<!ENTITY ns "http://www.w3.org/2000/svg"><!ENTITY st0 "fill:#f00;">]>
<svg xmlns="&ns;" width="10" height="10"><rect style="&st0;" width="10" height="10"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if p := pixel(d.Render(10, 10), 10, 5, 5); p != [4]byte{255, 0, 0, 255} {
		t.Error("drawn", p)
	}
}
