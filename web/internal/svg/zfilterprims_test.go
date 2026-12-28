package svg

import "testing"

// The primitives as Chrome 159 draws them (over white).
func TestFilterPrimitives(t *testing.T) {
	for _, c := range []struct {
		name, prims string
		at          [6][3]byte
	}{
		{"turbulence", `<feTurbulence baseFrequency="0.05"/>`,
			[6][3]byte{{142, 179, 143}, {208, 211, 214}, {250, 249, 250}, {171, 167, 168}, {239, 240, 243}, {177, 170, 197}}},
		{"turbulence, octaves", `<feTurbulence baseFrequency="0.05 0.1" numOctaves="3" seed="5"/>`,
			[6][3]byte{{219, 222, 224}, {221, 213, 229}, {201, 172, 207}, {225, 227, 226}, {200, 197, 170}, {197, 207, 199}}},
		{"fractal noise", `<feTurbulence type="fractalNoise" baseFrequency="0.04" numOctaves="2"/>`,
			[6][3]byte{{215, 198, 211}, {169, 204, 148}, {182, 152, 167}, {186, 184, 149}, {215, 213, 218}, {186, 223, 201}}},
		{"stitched noise, tiled", `<feTurbulence type="fractalNoise" baseFrequency="0.037" stitchTiles="stitch" width="50" height="50"/><feTile/>`,
			[6][3]byte{{218, 201, 220}, {168, 196, 157}, {201, 214, 184}, {200, 182, 189}, {210, 211, 208}, {169, 181, 185}}},
		{"convolved", `<feConvolveMatrix kernelMatrix="1 2 0 0 0 0 0 -2 -1" bias="0.2"/>`,
			[6][3]byte{{255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}}},
		{"convolved, alpha kept", `<feConvolveMatrix kernelMatrix="1 0 0 0 1 0 0 0 1" preserveAlpha="true"/>`,
			[6][3]byte{{255, 255, 255}, {51, 102, 204}, {214, 156, 41}, {214, 156, 41}, {255, 255, 255}, {255, 255, 255}}},
		{"diffuse light", `<feGaussianBlur in="SourceAlpha" stdDeviation="4"/><feDiffuseLighting surfaceScale="5" lighting-color="#fc8"><fePointLight x="30" y="20" z="40"/></feDiffuseLighting>`,
			[6][3]byte{{170, 136, 91}, {244, 195, 130}, {185, 148, 98}, {117, 94, 62}, {123, 98, 66}, {115, 92, 61}}},
		{"specular light", `<feGaussianBlur in="SourceAlpha" stdDeviation="4"/><feSpecularLighting surfaceScale="5" specularExponent="20"><feDistantLight azimuth="225" elevation="45"/></feSpecularLighting>`,
			[6][3]byte{{255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}}},
		{"a spot light", `<feDiffuseLighting in="SourceAlpha"><feSpotLight x="50" y="50" z="60" pointsAtX="60" pointsAtY="50" limitingConeAngle="30"/></feDiffuseLighting>`,
			[6][3]byte{{0, 0, 0}, {0, 0, 0}, {232, 232, 232}, {242, 242, 242}, {216, 216, 216}, {0, 0, 0}}},
		{"tiled", `<feFlood flood-color="teal" x="20" y="20" width="10" height="10"/><feOffset x="15" y="15" width="20" height="20"/><feTile/>`,
			[6][3]byte{{255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {0, 128, 128}, {255, 255, 255}}},
		{"an element", `<feImage href="#el"/>`,
			[6][3]byte{{255, 255, 255}, {128, 0, 128}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}, {255, 255, 255}}},
		{"eroded", `<feMorphology operator="erode" radius="4 1"/>`,
			[6][3]byte{{255, 255, 255}, {51, 102, 204}, {214, 156, 41}, {255, 187, 51}, {255, 255, 255}, {255, 255, 255}}},
	} {
		pix := render(t, `<defs><circle id="el" cx="30" cy="30" r="20" fill="purple"/></defs>`+
			`<filter id="f" filterUnits="userSpaceOnUse" x="0" y="0" width="75" height="100" color-interpolation-filters="sRGB">`+c.prims+
			`</filter><g filter="url(#f)"><rect x="15" y="15" width="40" height="50" fill="#36c"/>`+
			`<circle cx="50" cy="60" r="20" fill="#fa0" fill-opacity=".8"/></g>`, 80, 110, nil)
		for i, at := range [6][2]int{{12, 14}, {30, 30}, {37, 52}, {52, 62}, {60, 25}, {66, 90}} {
			p := pixel(pix, 80, at[0], at[1])
			var got [4]byte
			for j := range 3 {
				got[j] = p[j] + 255 - p[3]
			}
			if want := [4]byte{c.at[i][0], c.at[i][1], c.at[i][2]}; !near(got, want, 4) {
				t.Errorf("%s at %v: %v, want %v", c.name, at, got[:3], c.at[i])
			}
		}
	}
}

// A map with a colour of the page's in it moves nothing: a page could read
// the colour by it.
func TestTaintedDisplacement(t *testing.T) {
	for color, moved := range map[string]bool{"lime": true, "currentcolor": false} {
		pix := render(t, `<filter id="f" color-interpolation-filters="sRGB"><feFlood flood-color="`+color+`" style="color:lime"/><feBlend/>`+
			`<feDisplacementMap in="SourceGraphic" xChannelSelector="G" yChannelSelector="A" scale="40"/></filter>`+
			`<rect width="100" height="100" fill="green" filter="url(#f)"/>`, 100, 100, nil)
		if got := pixel(pix, 100, 90, 90)[3] == 0; got != moved {
			t.Errorf("%s: moved %v, want %v", color, got, moved)
		}
	}
}
