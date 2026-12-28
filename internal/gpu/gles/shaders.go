package gles

import "github.com/undefinedopcode/zeropoint/internal/render"

// Every primitive is an instance of a 4-vertex strip; the vertex shader
// places the corners from gl_VertexID. Fragment shaders work in physical
// pixels and antialias with signed distances, so edges stay crisp at any
// fractional scale. Output is premultiplied alpha.

const shaderCommon = `#version 300 es
precision highp float;
uniform vec2 uViewport;
// uOrigin is the target's top left in window coordinates: (0, 0) for the
// window, the layer's corner when drawing into an offscreen layer.
uniform vec2 uOrigin;

vec4 toClip(vec2 p) {
	p -= uOrigin;
	return vec4(p.x / uViewport.x * 2.0 - 1.0, 1.0 - p.y / uViewport.y * 2.0, 0.0, 1.0);
}

vec2 corner() {
	return vec2(float(gl_VertexID & 1), float((gl_VertexID >> 1) & 1));
}
`

const fragCommon = `#version 300 es
precision highp float;

// Signed distance from p to a rounded box of half-size b and radius r
// centered on the origin.
float sdRoundBox(vec2 p, vec2 b, float r) {
	r = min(r, min(b.x, b.y));
	vec2 q = abs(p) - b + r;
	return min(max(q.x, q.y), 0.0) + length(max(q, 0.0)) - r;
}

// clipAlpha is the coverage of the pixel at p by the clip (x, y, w, h)
// rounded by r (as Clip.Packed has it).
float clipAlpha(vec2 p, vec4 clip, float r) {
	vec2 h = clip.zw * 0.5;
	p -= clip.xy + h;
	if (r < 4096.0) return clamp(0.5 - sdRoundBox(p, h, r), 0.0, 1.0);
	// Not all of its corners: r's 4096 times those that aren't, more.
	int square = int(r / 4096.0);
	r -= float(square) * 4096.0;
	vec2 q = abs(p) - h;
	float d = max(q.x, q.y);
	for (int i = 0; i < 4; i++) {
		if (((square >> i) & 1) != 0) continue;
		vec2 c = p * vec2(i == 1 || i == 2 ? 1.0 : -1.0, i >= 2 ? 1.0 : -1.0) - h + r;
		if (c.x > 0.0 && c.y > 0.0) d = max(d, length(c) - r);
	}
	return clamp(0.5 - d, 0.0, 1.0);
}
`

const quadVert = shaderCommon + `
layout(location = 0) in vec4 aRect;
layout(location = 1) in vec4 aRadii;
layout(location = 2) in vec4 aFill;
layout(location = 3) in vec4 aBorder;
layout(location = 4) in vec4 aParams; // border width, clip radius, segment, fade
layout(location = 5) in vec4 aClip;
layout(location = 6) in vec4 aBorder2;
layout(location = 7) in vec4 aBorder3;
layout(location = 8) in vec4 aGrad; // stops, angle, conic, fill gradient
layout(location = 9) in vec4 aFill2;

out vec2 vPos;
flat out vec4 vRect, vRadii, vFill, vBorder, vParams, vClip, vBorder2, vBorder3, vGrad, vFill2;

void main() {
	vec2 p = aRect.xy + corner() * aRect.zw;
	vPos = p;
	vRect = aRect; vRadii = aRadii; vFill = aFill; vBorder = aBorder; vParams = aParams; vClip = aClip;
	vBorder2 = aBorder2; vBorder3 = aBorder3; vGrad = aGrad; vFill2 = aFill2;
	gl_Position = toClip(p);
}
`

const quadFrag = fragCommon + `
in vec2 vPos;
flat in vec4 vRect, vRadii, vFill, vBorder, vParams, vClip, vBorder2, vBorder3, vGrad, vFill2;
out vec4 fragColor;

// borderAt is the border's color at p (from the centre): its one color,
// or where p falls in its gradient.
vec4 borderAt(vec2 p, vec2 half_) {
	if (vGrad.x < 1.5) return vBorder;
	float t;
	if (vGrad.z > 0.5) {
		// Round the centre, clockwise (y down) from the angle.
		t = fract((atan(p.y, p.x) - vGrad.y) / 6.2831853);
	} else {
		vec2 dir = vec2(cos(vGrad.y), sin(vGrad.y));
		float reach = abs(dir.x) * half_.x + abs(dir.y) * half_.y;
		t = clamp(0.5 + 0.5 * dot(p, dir) / max(reach, 1.0), 0.0, 1.0);
	}
	if (vGrad.x < 2.5) return mix(vBorder, vBorder2, t);
	return t < 0.5 ? mix(vBorder, vBorder2, t * 2.0) : mix(vBorder2, vBorder3, t * 2.0 - 1.0);
}

void main() {
	if (vParams.z > 0.5) {
		// A line from vRadii.xy to vRadii.zw, vParams.x wide. Lines thinner
		// than a pixel are drawn a pixel wide and fainter.
		vec2 a = vRadii.xy, ba = vRadii.zw - a, pa = vPos - a;
		float h = clamp(dot(pa, ba) / max(dot(ba, ba), 1e-6), 0.0, 1.0);
		float w = max(vParams.x, 1.0);
		float d = length(pa - ba * h) - w * 0.5;
		float cov = clamp(0.5 - d, 0.0, 1.0) * min(vParams.x, 1.0);
		fragColor = vFill * cov * clipAlpha(vPos, vClip, vParams.y);
		return;
	}
	vec2 half_ = vRect.zw * 0.5;
	vec2 p = vPos - vRect.xy - half_;
	// Radii are top left, top right, bottom right, bottom left (y down).
	float r = p.x < 0.0 ? (p.y < 0.0 ? vRadii.x : vRadii.w) : (p.y < 0.0 ? vRadii.y : vRadii.z);
	float d = sdRoundBox(p, half_, r);
	float outer = clamp(0.5 - d, 0.0, 1.0);
	vec4 fill = vFill;
	if (vGrad.w > 0.5) // top to bottom, vFill to vFill2
		fill = mix(vFill, vFill2, clamp((vPos.y - vRect.y) / max(vRect.w, 1.0), 0.0, 1.0));
	vec4 color = fill;
	float bw = vParams.x;
	if (bw > 0.0) {
		// Offsetting the outer shape inward by bw gives the inner edge
		// with radius r - bw, which is what CSS draws.
		float inner = clamp(0.5 - (d + bw), 0.0, 1.0);
		color = mix(borderAt(p, half_), fill, inner);
	}
	if (vParams.w > 0.5) {
		// Fading out toward a side (right, left, down, up): eased and
		// solid for the last fifth so nothing shows at the far edge, or
		// (4 more) linear.
		vec2 t = clamp((vPos - vRect.xy) / max(vRect.zw, vec2(1.0)), 0.0, 1.0);
		float f = vParams.w;
		bool linear = f > 4.5;
		if (linear) f -= 4.0;
		float a = f < 1.5 ? 1.0 - t.x : f < 2.5 ? t.x : f < 3.5 ? 1.0 - t.y : t.y;
		color *= linear ? a : smoothstep(0.0, 0.8, a);
	}
	fragColor = color * outer * clipAlpha(vPos, vClip, vParams.y);
}
`

const shadowVert = shaderCommon + `
layout(location = 0) in vec4 aRect;
layout(location = 1) in vec4 aColor;
layout(location = 2) in vec4 aParams; // 1: inside the box (inset), -1: outside it; sigma, clip radius
layout(location = 3) in vec4 aClip;
layout(location = 4) in vec4 aBox;
layout(location = 5) in vec4 aC0; // its corners' radii: top left, top right
layout(location = 6) in vec4 aC1; // bottom right, bottom left
layout(location = 7) in vec4 aB0; // the box's
layout(location = 8) in vec4 aB1;

out vec2 vPos;
flat out vec4 vRect, vColor, vParams, vClip, vBox, vC0, vC1, vB0, vB1;

void main() {
	float margin = 3.0 * aParams.y + 1.0;
	vec2 p = aRect.xy - margin + corner() * (aRect.zw + 2.0 * margin);
	if (aParams.x > 0.5) p = aBox.xy + corner() * aBox.zw; // inset: only the box
	vPos = p;
	vRect = aRect; vColor = aColor; vParams = aParams; vClip = aClip; vBox = aBox;
	vC0 = aC0; vC1 = aC1; vB0 = aB0; vB1 = aB1;
	gl_Position = toClip(p);
}
`

// The blur is Evan Wallace's closed-form approximation of a gaussian
// convolved with a rounded rectangle: exact along x via erf, integrated
// numerically along y.
const shadowFrag = fragCommon + `
in vec2 vPos;
flat in vec4 vRect, vColor, vParams, vClip, vBox, vC0, vC1, vB0, vB1;
out vec4 fragColor;

float gaussian(float x, float sigma) {
	return exp(-(x * x) / (2.0 * sigma * sigma)) / (sqrt(2.0 * 3.14159265) * sigma);
}

vec2 erf2(vec2 x) {
	vec2 s = sign(x), a = abs(x);
	x = 1.0 + (0.278393 + (0.230389 + 0.078108 * (a * a)) * a) * a;
	x *= x;
	return s - s / (x * x);
}

// cornersDist is how far p (from the middle) is outside a box of half
// size h, whose corners' radii are a (top left, top right) and b (bottom
// right, bottom left): exact for circular ones, near enough by the edge for
// others.
float cornersDist(vec2 p, vec2 h, vec4 a, vec4 b) {
	vec2 q = abs(p) - h;
	float d = min(max(q.x, q.y), 0.0) + length(max(q, vec2(0.0)));
	for (int i = 0; i < 4; i++) {
		vec2 r = i == 0 ? a.xy : i == 1 ? a.zw : i == 2 ? b.xy : b.zw;
		if (r.x <= 0.0 || r.y <= 0.0) continue;
		vec2 c = p * vec2(i == 1 || i == 2 ? 1.0 : -1.0, i >= 2 ? 1.0 : -1.0) - h + r;
		if (c.x <= 0.0 || c.y <= 0.0) continue;
		vec2 u = c / r;
		float k = length(u);
		d = max(d, k * (k - 1.0) / length(u / r));
	}
	return d;
}

// cut is how far a corner of radii r takes the edge in, d into it.
float cut(vec2 r, float d) {
	if (d <= 0.0 || r.x <= 0.0 || r.y <= 0.0) return 0.0;
	d = min(d / r.y, 1.0);
	return r.x * (1.0 - sqrt(max(0.0, 1.0 - d * d)));
}

float shadowX(float x, float y, float sigma, vec4 a, vec4 b, vec2 h) {
	float left = -h.x + max(cut(a.xy, a.y - h.y - y), cut(b.zw, b.w - h.y + y));
	float right = h.x - max(cut(a.zw, a.w - h.y - y), cut(b.xy, b.y - h.y + y));
	vec2 integral = 0.5 + 0.5 * erf2((x - vec2(right, left)) * (sqrt(0.5) / sigma));
	return max(0.0, integral.y - integral.x);
}

void main() {
	vec2 half_ = vRect.zw * 0.5;
	vec2 p = vPos - vRect.xy - half_;
	float sigma = vParams.y, v = 0.0;
	if (half_.x <= 0.0 || half_.y <= 0.0) {
		v = 0.0;
	} else if (sigma <= 0.0) {
		v = clamp(0.5 - cornersDist(p, half_, vC0, vC1), 0.0, 1.0);
	} else {
		sigma = max(sigma, 0.5);
		float low = p.y - half_.y, high = p.y + half_.y;
		float start = clamp(-3.0 * sigma, low, high), end = clamp(3.0 * sigma, low, high);
		float step_ = (end - start) / 4.0;
		float y = start + step_ * 0.5;
		for (int i = 0; i < 4; i++) {
			v += shadowX(p.x, p.y - y, sigma, vC0, vC1, half_) * gaussian(y, sigma) * step_;
			y += step_;
		}
	}
	if (vParams.x != 0.0) {
		vec2 bh = vBox.zw * 0.5;
		float inBox = clamp(0.5 - cornersDist(vPos - vBox.xy - bh, bh, vB0, vB1), 0.0, 1.0);
		// Inset: the box where the hole (rect, blurred) isn't; outer:
		// only outside the box.
		v = vParams.x > 0.0 ? (1.0 - v) * inBox : v * (1.0 - inBox);
	}
	fragColor = vColor * v * clipAlpha(vPos, vClip, vParams.z);
}
`

const glyphVert = shaderCommon + `
layout(location = 0) in vec4 aRect;
layout(location = 1) in vec4 aUV;
layout(location = 2) in vec4 aColor;
layout(location = 3) in vec4 aClip;
layout(location = 4) in vec4 aParams; // clip radius, colored

out vec2 vPos, vUV;
flat out vec4 vColor, vClip, vParams, vCell;

void main() {
	vec2 c = corner();
	vec2 p = aRect.xy + c * aRect.zw;
	vPos = p;
	vUV = aUV.xy + c * aUV.zw;
	vCell = vec4(aUV.xy, aUV.xy + aUV.zw - 1.0);
	vColor = aColor; vClip = aClip; vParams = aParams;
	gl_Position = toClip(p);
}
`

const glyphFrag = fragCommon + `
uniform sampler2D uAtlas;
// -1: grayscale glyphs, one pass using A. 0-2: one pass per color channel
// for subpixel glyphs (writes are masked to that channel). 3: the pass
// for the framebuffer's alpha.
uniform int uChannel;
in vec2 vPos, vUV;
flat in vec4 vColor, vClip, vParams, vCell;
out vec4 fragColor;

// texel reads the glyph's own atlas cell, clamped so neighbours don't
// bleed in.
vec4 texel(vec2 t) { return texelFetch(uAtlas, ivec2(clamp(t, vCell.xy, vCell.zw)), 0); }

// sample filters bilinearly. Glyphs are normally placed on whole pixels,
// where each fragment centre is a texel centre and this is that texel
// exactly; scaled glyphs (a transform mid-transition) come out smooth.
vec4 sampleGlyph(vec2 uv) {
	vec2 t = uv - 0.5;
	vec2 f = fract(t), i = floor(t);
	if (all(lessThan(abs(f), vec2(1e-3))) || all(greaterThan(f, vec2(1.0 - 1e-3)))) {
		return texel(floor(uv)); // on a texel centre: skip the filtering
	}
	return mix(mix(texel(i), texel(i + vec2(1, 0)), f.x),
	           mix(texel(i + vec2(0, 1)), texel(i + vec2(1, 1)), f.x), f.y);
}

// Blending coverage in sRGB space (as the framebuffer does) makes light
// text on dark backgrounds look thin and grey: half coverage of white on
// black lands far below half brightness. Raising coverage to a power below
// 1 for light text counters that; dark text, which sRGB blending already
// makes slightly heavy, is left alone. Exponent 1/2.2 would be fully
// gamma-correct for white on black; that looks too bold, so it stops short.
const float lightTextGamma = 0.6;

void main() {
	float clip0 = clipAlpha(vPos, vClip, vParams.x);
	if (vParams.y > 0.5) {
		// A colour glyph: premultiplied colour of its own, faded by the
		// opacity (vColor is white × opacity). Every channel pass writes
		// the same value, so the channel masks still assemble it.
		fragColor = sampleGlyph(vUV) * vColor.a * clip0;
		return;
	}
	vec4 cov4 = sampleGlyph(vUV);
	vec3 straight = vColor.rgb / max(vColor.a, 1e-4);
	float luma = dot(straight, vec3(0.2126, 0.7152, 0.0722));
	cov4 = pow(cov4, vec4(mix(1.0, lightTextGamma, luma)));
	float clip = clipAlpha(vPos, vClip, vParams.x);
	float cov = uChannel < 0 || uChannel == 3 || vParams.z > 0.5 ? cov4.a : cov4[uChannel];
	// vColor is premultiplied; with one coverage value per pass this is
	// the usual premultiplied output, and the mask keeps the channel.
	fragColor = vColor * cov * clip;
}
`

// image draws a texture holding a region of the window (a layer, or a
// blurred backdrop) back over it, masked by a rounded rectangle and the
// clip. Textures are bottom-up (GL's framebuffer order) and may be
// smaller than the region they cover (downsampled blurs): params.zw is
// the texture's used size.
const imageVert = shaderCommon + `
layout(location = 0) in vec4 aRect;   // where to draw
layout(location = 1) in vec4 aRadii;
layout(location = 2) in vec4 aClip;
layout(location = 3) in vec4 aParams; // opacity, clip radius, used w, used h
layout(location = 4) in vec4 aSrc;    // the window region the texture holds

// uXform maps where it's drawn to the window: rows (a, c, e), (b, d, f),
// and (g, h, i) dividing them (a perspective).
uniform vec3 uXformX, uXformY, uXformW;

out vec2 vPos;
out vec3 vWinH; // the window position, homogeneous (perspective-correct)
flat out vec4 vRect, vRadii, vClip, vParams, vSrc;

void main() {
	vec2 p = aRect.xy + corner() * aRect.zw;
	vPos = p;
	vec3 q = vec3(p, 1.0);
	vWinH = vec3(dot(uXformX, q), dot(uXformY, q), dot(uXformW, q));
	vRect = aRect; vRadii = aRadii; vClip = aClip; vParams = aParams; vSrc = aSrc;
	gl_Position = toClip(vWinH.xy / vWinH.z) * vWinH.z;
}
`

const imageFrag = fragCommon + render.BlendShader + `
uniform sampler2D uImage;
uniform vec2 uTexSize;
uniform vec2 uTexOrigin; // where the used region starts, in texels
uniform float uTopDown;  // rows stored top first (uploads), not GL's bottom first (layers)
uniform vec2 uColor;     // saturation, brightness (1, 1: as it is)
uniform bool uMatrixOn;  // then a color matrix: its rows, and what's added
uniform vec4 uMatrix[4], uMatrixAdd;
uniform vec2 uRepeat;    // repeat the source rectangle across x, y
// What's drawn over, for mixing colours with it: a copy of the target
// whose bottom left was at uBackAt. uBlend is a render.Blend.
uniform sampler2D uBack;
uniform ivec2 uBackAt;
uniform int uBlend;
in vec2 vPos;
in vec3 vWinH;
flat in vec4 vRect, vRadii, vClip, vParams, vSrc;
out vec4 fragColor;

void main() {
	vec2 vWin = vWinH.xy / vWinH.z;
	vec2 local = vPos - vSrc.xy;
	// The unrepeated coordinate's derivatives pick the mipmap level, so
	// there's no seam where a repeat wraps.
	vec2 scale = vParams.zw / vSrc.zw / uTexSize;
	vec2 gx = dFdx(local) * scale, gy = dFdy(local) * scale;
	if (uRepeat.x > 0.5) local.x = mod(local.x, vSrc.z);
	if (uRepeat.y > 0.5) local.y = mod(local.y, vSrc.w);
	float ly = uTopDown > 0.5 ? local.y : vSrc.w - local.y;
	vec2 t = vec2(local.x, ly) * vParams.zw / vSrc.zw + uTexOrigin;
	// Filtering at its edge mustn't reach what's past the used region: a
	// pooled texture has what was last drawn there.
	vec2 lo = uTexOrigin + 0.5, hi = max(uTexOrigin + vParams.zw - 0.5, lo);
	if (uRepeat.x < 0.5) t.x = clamp(t.x, lo.x, hi.x);
	if (uRepeat.y < 0.5) t.y = clamp(t.y, lo.y, hi.y);
	if (uTopDown < 0.5) { gx.y = -gx.y; gy.y = -gy.y; }
	vec4 c;
	vec2 fx = gx * uTexSize, fy = gy * uTexSize;
	if (uTopDown < 0.5 && max(dot(fx, fx), dot(fy, fy)) > 2.5) {
		// A layer drawn smaller than it is (it has no mipmaps): the mean of
		// four places in the pixel, apart only the way it's smaller.
		fx *= clamp(length(fx) - 1.0, 0.0, 1.0);
		fy *= clamp(length(fy) - 1.0, 0.0, 1.0);
		vec2 a = (fx + fy) * 0.25, b = (fx - fy) * 0.25;
		c = (textureLod(uImage, clamp(t + a, lo, hi) / uTexSize, 0.0) + textureLod(uImage, clamp(t - a, lo, hi) / uTexSize, 0.0) +
			textureLod(uImage, clamp(t + b, lo, hi) / uTexSize, 0.0) + textureLod(uImage, clamp(t - b, lo, hi) / uTexSize, 0.0)) * 0.25;
	} else {
		c = textureGrad(uImage, t / uTexSize, gx, gy);
	}
	if (uColor != vec2(1.0)) {
		// Linear in the color, so it works on premultiplied pixels.
		float luma = dot(c.rgb, vec3(0.2126, 0.7152, 0.0722));
		c.rgb = min(mix(vec3(luma), c.rgb, uColor.x) * uColor.y, vec3(c.a));
		c.rgb = max(c.rgb, vec3(0.0));
	}
	if (uMatrixOn) {
		vec4 u = vec4(c.a > 0.0 ? c.rgb / c.a : vec3(0.0), c.a);
		u = clamp(vec4(dot(uMatrix[0], u), dot(uMatrix[1], u), dot(uMatrix[2], u), dot(uMatrix[3], u)) + uMatrixAdd, 0.0, 1.0);
		c = vec4(u.rgb * u.a, u.a);
	}
	vec2 half_ = vRect.zw * 0.5;
	vec2 p = vPos - vRect.xy - half_;
	float r = p.x < 0.0 ? (p.y < 0.0 ? vRadii.x : vRadii.w) : (p.y < 0.0 ? vRadii.y : vRadii.z);
	float mask = clamp(0.5 - sdRoundBox(p, half_, r), 0.0, 1.0);
	fragColor = c * vParams.x * mask * clipAlpha(vWin, vClip, vParams.y);
	if (uBlend != 0) {
		ivec2 at = clamp(ivec2(gl_FragCoord.xy) - uBackAt, ivec2(0), textureSize(uBack, 0) - 1);
		fragColor = blendOver(uBlend, fragColor, texelFetch(uBack, at, 0));
	}
}
`

// blur is one direction of a separable Gaussian over the used part
// (0..uMax) of a texture, drawn into another of the same size.
const blurVert = `#version 300 es
void main() {
	vec2 c = vec2(float(gl_VertexID & 1), float((gl_VertexID >> 1) & 1));
	gl_Position = vec4(c * 2.0 - 1.0, 0.0, 1.0);
}
`

const blurFrag = `#version 300 es
precision highp float;
uniform sampler2D uImage;
uniform ivec2 uDir, uMax;
uniform float uSigma;
uniform bool uMirror; // past the edges it's mirrored, not the edge again
out vec4 fragColor;

void main() {
	ivec2 p = ivec2(gl_FragCoord.xy);
	int n = int(ceil(3.0 * uSigma));
	float k = -0.5 / (uSigma * uSigma);
	vec4 sum = vec4(0.0);
	float wsum = 0.0;
	for (int i = -n; i <= n; i++) {
		float w = exp(float(i * i) * k);
		ivec2 q = p + uDir * i;
		if (uMirror) {
			ivec2 n2 = 2 * (uMax + 1);
			q = max(q, -1 - q) % n2; // (% of what is negative says nothing certain)
			q = min(q, n2 - 1 - q);
		}
		sum += w * texelFetch(uImage, clamp(q, ivec2(0), uMax), 0);
		wsum += w;
	}
	fragColor = sum / wsum;
}
`
