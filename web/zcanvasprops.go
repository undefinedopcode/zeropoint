//go:build !sobek

package web

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A canvas's colour space, and its text's spacing and font properties.
//
// A display-p3 canvas is kept in sRGB, as what it's drawn on is: its
// pixels are turned to and from display-p3 as scripts read and write
// them (so colours sRGB doesn't have are the nearest it does).

// colorSpaceOf is the colorSpace of a dictionary: whether it's
// display-p3 (or neither that nor srgb, a TypeError).
func (e *scriptEnv) colorSpaceOf(dict js.Value, what, name string) (p3, said bool) {
	o := dict.Object()
	if o == nil {
		return false, false
	}
	v := o.Get("colorSpace")
	if v.IsUndefined() {
		return false, false
	}
	switch s := v.String(); s {
	case "srgb":
		return false, true
	case "display-p3":
		return true, true
	default:
		panic(e.vm.TypeError("%s: Failed to read the 'colorSpace' property from '%s': The provided value '%s' is not a valid enum value of type PredefinedColorSpace.", what, name, s))
	}
}

func colorSpaceName(p3 bool) string {
	if p3 {
		return "display-p3"
	}
	return "srgb"
}

var (
	toP3   = [3][3]float64{{0.8224619687, 0.1775380313, 0}, {0.0331941989, 0.9668058011, 0}, {0.0170826307, 0.0723974407, 0.9105199286}}
	fromP3 = [3][3]float64{{1.2249401763, -0.2249401763, 0}, {-0.0420569547, 1.0420569547, 0}, {-0.0196375546, -0.0786360456, 1.0982736001}}
)

// convertPixels is straight RGBA pixels taken through m (in place).
func convertPixels(pix []byte, m *[3][3]float64) []byte {
	var was, is [3]byte
	for i := 0; i+3 < len(pix); i += 4 {
		px := [3]byte{pix[i], pix[i+1], pix[i+2]}
		if i == 0 || px != was { // (runs of a colour are common)
			was = px
			r, g, b := linear[px[0]], linear[px[1]], linear[px[2]]
			for k := range is {
				v := m[k][0]*r + m[k][1]*g + m[k][2]*b
				if v <= 0.0031308 {
					v *= 12.92
				} else {
					v = 1.055*math.Pow(v, 1/2.4) - 0.055
				}
				is[k] = byte(math.Round(255 * min(max(v, 0), 1)))
			}
		}
		pix[i], pix[i+1], pix[i+2] = is[0], is[1], is[2]
	}
	return pix
}

// spacingUnits are the lengths letterSpacing and wordSpacing take: in px,
// or (negative) in what the font or view has.
var spacingUnits = map[string]float64{"px": 1, "pt": 96.0 / 72, "pc": 16, "in": 96, "cm": 96 / 2.54, "mm": 96 / 25.4, "q": 96 / 101.6,
	"em": -1, "rem": -1, "ex": -1, "ch": -1, "ic": -1, "lh": -1, "rlh": -1, "cap": -1,
	"vw": -1, "vh": -1, "vmin": -1, "vmax": -1, "svw": -1, "svh": -1, "lvw": -1, "lvh": -1, "dvw": -1, "dvh": -1}

// spacingOf is a length as letterSpacing keeps it: its number, and its
// unit in lower case.
func spacingOf(s string) (string, bool) {
	s = strings.TrimSpace(s)
	i := len(s)
	for i > 0 && (s[i-1]|0x20) >= 'a' && (s[i-1]|0x20) <= 'z' {
		i--
	}
	unit := strings.ToLower(s[i:])
	f, err := strconv.ParseFloat(s[:i], 64)
	if err != nil || spacingUnits[unit] == 0 || math.IsInf(f, 0) || math.IsNaN(f) {
		return "", false
	}
	return strconv.FormatFloat(f, 'f', -1, 64) + unit, true
}

// spacingPx is a letterSpacing or wordSpacing as kept, in px for font f.
func (e *scriptEnv) spacingPx(v string, f style.Font) float64 {
	i := strings.IndexFunc(v, func(c rune) bool { return c >= 'a' && c <= 'z' })
	if i < 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(v[:i], 64)
	k := spacingUnits[v[i:]]
	if k > 0 {
		return n * k
	}
	size, w, h := float64(f.Size), float64(e.z.viewW)/100, float64(e.z.viewH)/100
	switch unit := v[i:]; unit {
	case "em", "ic":
		k = size
	case "ex", "ch", "cap":
		k = size / 2
	case "lh":
		k = size * 1.2
	case "rem":
		k = 16
	case "rlh":
		k = 19.2
	default:
		switch {
		case strings.HasSuffix(unit, "vw"):
			k = w
		case strings.HasSuffix(unit, "vh"):
			k = h
		case unit == "vmin":
			k = min(w, h)
		default:
			k = max(w, h)
		}
	}
	return n * k
}

// canvasStretches are fontStretch's keywords, and what they are in percent.
var canvasStretches = []struct {
	name string
	pct  float32
}{{"ultra-condensed", 50}, {"extra-condensed", 62.5}, {"condensed", 75}, {"semi-condensed", 87.5}, {"normal", 100},
	{"semi-expanded", 112.5}, {"expanded", 125}, {"extra-expanded", 150}, {"ultra-expanded", 200}}

// fontOf is the canvas's font as it is.
func (ce *canvasEl) fontOf() style.Font {
	if f, ok := ce.ctx.S.Font.(style.Font); ok {
		return f
	}
	return defaultCanvasFont
}

// setFont makes f the canvas's font, with what font reads back as.
func (ce *canvasEl) setFont(f style.Font) {
	ce.ctx.S.Font = f
	ce.ctx.S.Text["font"] = f.CanvasString()
}
