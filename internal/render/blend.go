package render

import "math"

// Blend is how a layer's colours mix with what's there as it's composited
// over it (CSS's mix-blend-mode).
type Blend uint8

const (
	BlendNormal Blend = iota
	BlendMultiply
	BlendScreen
	BlendOverlay
	BlendDarken
	BlendLighten
	BlendColorDodge
	BlendColorBurn
	BlendHardLight
	BlendSoftLight
	BlendDifference
	BlendExclusion
	BlendHue
	BlendSaturation
	BlendColor
	BlendLuminosity
)

// Over is the whole pixels of a w x h target, its top left at (ox, oy) in
// the window, that the layer goes over: from (x, y) of the target.
func (y *Layer) Over(ox, oy float32, w, h int) (px, py, pw, ph int) {
	r := y.Transformed()
	if y.Transform != [6]float32{} && !y.Clip.Rect.Empty() {
		r = r.Intersect(y.Clip.Rect)
	}
	x0 := max(0, int(math.Floor(float64(r.X-ox))))
	y0 := max(0, int(math.Floor(float64(r.Y-oy))))
	x1 := min(w, int(math.Ceil(float64(r.X+r.W-ox))))
	y1 := min(h, int(math.Ceil(float64(r.Y+r.H-oy))))
	return x0, y0, x1 - x0, y1 - y0
}

// BlendShader mixes colours by a Blend (not normal), for both the GL and
// Metal renderers: what's in it means the same in GLSL and, with vec3 and
// vec4 named, in Metal's language. blendOver is premultiplied src, to be
// drawn over premultiplied bd as usual (src + bd (1 - src's alpha)), with
// its colour mixed with bd's as far as that's there: the W3C's Compositing
// and Blending, 5 and 10.
const BlendShader = `
float blendLum(vec3 c) { return dot(c, vec3(0.3, 0.59, 0.11)); }

vec3 blendSetLum(vec3 c, float l) {
	c += vec3(l - blendLum(c));
	float n = min(c.x, min(c.y, c.z)), x = max(c.x, max(c.y, c.z));
	if (n < 0.0) c = vec3(l) + (c - vec3(l)) * (l / (l - n));
	if (x > 1.0) c = vec3(l) + (c - vec3(l)) * ((1.0 - l) / (x - l));
	return c;
}

float blendSat(vec3 c) { return max(c.x, max(c.y, c.z)) - min(c.x, min(c.y, c.z)); }

vec3 blendSetSat(vec3 c, float s) {
	float n = min(c.x, min(c.y, c.z)), x = max(c.x, max(c.y, c.z));
	if (x <= n) return vec3(0.0);
	return (c - vec3(n)) * (s / (x - n));
}

float blendHard(float b, float s) {
	return s <= 0.5 ? 2.0 * s * b : b + (2.0 * s - 1.0) - b * (2.0 * s - 1.0);
}

// blendOne mixes one channel: b of what's there, s of what's drawn.
float blendOne(int m, float b, float s) {
	if (m == 1) return b * s;
	if (m == 2) return b + s - b * s;
	if (m == 3) return blendHard(s, b);
	if (m == 4) return min(b, s);
	if (m == 5) return max(b, s);
	if (m == 6) return b <= 0.0 ? 0.0 : s >= 1.0 ? 1.0 : min(1.0, b / (1.0 - s));
	if (m == 7) return b >= 1.0 ? 1.0 : s <= 0.0 ? 0.0 : 1.0 - min(1.0, (1.0 - b) / s);
	if (m == 8) return blendHard(b, s);
	if (m == 9) {
		if (s <= 0.5) return b - (1.0 - 2.0 * s) * b * (1.0 - b);
		float d = b <= 0.25 ? ((16.0 * b - 12.0) * b + 4.0) * b : sqrt(b);
		return b + (2.0 * s - 1.0) * (d - b);
	}
	if (m == 10) return abs(b - s);
	return b + s - 2.0 * b * s;
}

vec4 blendOver(int m, vec4 src, vec4 bd) {
	if (m == 0 || src.w <= 0.0 || bd.w <= 0.0) return src;
	vec3 s = min(src.xyz / src.w, vec3(1.0)), b = min(bd.xyz / bd.w, vec3(1.0)), c;
	if (m == 12) c = blendSetLum(blendSetSat(s, blendSat(b)), blendLum(b));
	else if (m == 13) c = blendSetLum(blendSetSat(b, blendSat(s)), blendLum(b));
	else if (m == 14) c = blendSetLum(s, blendLum(b));
	else if (m == 15) c = blendSetLum(b, blendLum(s));
	else c = vec3(blendOne(m, b.x, s.x), blendOne(m, b.y, s.y), blendOne(m, b.z, s.z));
	return vec4(src.xyz * (1.0 - bd.w) + c * (src.w * bd.w), src.w);
}
`
