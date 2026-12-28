//go:build darwin

package metal

import "github.com/undefinedopcode/zeropoint/internal/render"

// The GL renderer's shaders (internal/gpu/gles/shaders.go) in Metal's
// language, line for line where they can be: every primitive an instance
// of a 4-vertex strip, signed-distance antialiasing in physical pixels,
// premultiplied output. Unlike GL's, every texture here is top-down, so
// there's nothing to flip.
const shaderSource = `
#include <metal_stdlib>
using namespace metal;

// The target's size, and its top left in window coordinates: (0, 0) for
// the window, the layer's corner when drawing into an offscreen layer.
struct U { float2 viewport; float2 origin; };

static float4 toClip(float2 p, constant U &u) {
	p -= u.origin;
	return float4(p.x / u.viewport.x * 2.0 - 1.0, 1.0 - p.y / u.viewport.y * 2.0, 0.0, 1.0);
}

static float2 corner(uint vid) { return float2(float(vid & 1), float((vid >> 1) & 1)); }

// Signed distance from p to a rounded box of half-size b and radius r
// centered on the origin.
static float sdRoundBox(float2 p, float2 b, float r) {
	r = min(r, min(b.x, b.y));
	float2 q = abs(p) - b + r;
	return min(max(q.x, q.y), 0.0) + length(max(q, 0.0)) - r;
}

// clipAlpha is the coverage of the pixel at p by the clip (x, y, w, h)
// rounded by r (as Clip.Packed has it).
static float clipAlpha(float2 p, float4 clip, float r) {
	float2 h = clip.zw * 0.5;
	p -= clip.xy + h;
	if (r < 4096.0) return clamp(0.5 - sdRoundBox(p, h, r), 0.0, 1.0);
	// Not all of its corners: r's 4096 times those that aren't, more.
	int square = int(r / 4096.0);
	r -= float(square) * 4096.0;
	float2 q = abs(p) - h;
	float d = max(q.x, q.y);
	for (int i = 0; i < 4; i++) {
		if (((square >> i) & 1) != 0) continue;
		float2 c = p * float2(i == 1 || i == 2 ? 1.0 : -1.0, i >= 2 ? 1.0 : -1.0) - h + r;
		if (c.x > 0.0 && c.y > 0.0) d = max(d, length(c) - r);
	}
	return clamp(0.5 - d, 0.0, 1.0);
}

// GLSL's mod: toward negative infinity.
static float modf_(float x, float y) { return x - y * floor(x / y); }

// ---------------------------------------------------------------- quad --

struct Quad {
	float4 rect, radii, fill, border;
	float4 params; // border width, clip radius, segment, fade
	float4 clip, border2, border3;
	float4 grad; // stops, angle, conic, fill gradient
	float4 fill2;
};

struct QuadV {
	float4 position [[position]];
	float2 pos;
	float4 rect [[flat]];
	float4 radii [[flat]];
	float4 fill [[flat]];
	float4 border [[flat]];
	float4 params [[flat]];
	float4 clip [[flat]];
	float4 border2 [[flat]];
	float4 border3 [[flat]];
	float4 grad [[flat]];
	float4 fill2 [[flat]];
};

vertex QuadV quad_vs(uint vid [[vertex_id]], uint iid [[instance_id]], const device Quad *in [[buffer(0)]],
                     constant U &u [[buffer(1)]]) {
	Quad q = in[iid];
	float2 p = q.rect.xy + corner(vid) * q.rect.zw;
	QuadV o;
	o.pos = p;
	o.rect = q.rect; o.radii = q.radii; o.fill = q.fill; o.border = q.border; o.params = q.params; o.clip = q.clip;
	o.border2 = q.border2; o.border3 = q.border3; o.grad = q.grad; o.fill2 = q.fill2;
	o.position = toClip(p, u);
	return o;
}

// borderAt is the border's color at p (from the centre): its one color,
// or where p falls in its gradient.
static float4 borderAt(QuadV v, float2 p, float2 half_) {
	if (v.grad.x < 1.5) return v.border;
	float t;
	if (v.grad.z > 0.5) {
		// Round the centre, clockwise (y down) from the angle.
		t = fract((atan2(p.y, p.x) - v.grad.y) / 6.2831853);
	} else {
		float2 dir = float2(cos(v.grad.y), sin(v.grad.y));
		float reach = abs(dir.x) * half_.x + abs(dir.y) * half_.y;
		t = clamp(0.5 + 0.5 * dot(p, dir) / max(reach, 1.0), 0.0, 1.0);
	}
	if (v.grad.x < 2.5) return mix(v.border, v.border2, t);
	return t < 0.5 ? mix(v.border, v.border2, t * 2.0) : mix(v.border2, v.border3, t * 2.0 - 1.0);
}

fragment float4 quad_fs(QuadV v [[stage_in]]) {
	if (v.params.z > 0.5) {
		// A line from radii.xy to radii.zw, params.x wide. Lines thinner
		// than a pixel are drawn a pixel wide and fainter.
		float2 a = v.radii.xy, ba = v.radii.zw - a, pa = v.pos - a;
		float h = clamp(dot(pa, ba) / max(dot(ba, ba), 1e-6), 0.0, 1.0);
		float w = max(v.params.x, 1.0);
		float d = length(pa - ba * h) - w * 0.5;
		float cov = clamp(0.5 - d, 0.0, 1.0) * min(v.params.x, 1.0);
		return v.fill * cov * clipAlpha(v.pos, v.clip, v.params.y);
	}
	float2 half_ = v.rect.zw * 0.5;
	float2 p = v.pos - v.rect.xy - half_;
	// Radii are top left, top right, bottom right, bottom left (y down).
	float r = p.x < 0.0 ? (p.y < 0.0 ? v.radii.x : v.radii.w) : (p.y < 0.0 ? v.radii.y : v.radii.z);
	float d = sdRoundBox(p, half_, r);
	float outer = clamp(0.5 - d, 0.0, 1.0);
	float4 fill = v.fill;
	if (v.grad.w > 0.5) // top to bottom, fill to fill2
		fill = mix(v.fill, v.fill2, clamp((v.pos.y - v.rect.y) / max(v.rect.w, 1.0), 0.0, 1.0));
	float4 color = fill;
	float bw = v.params.x;
	if (bw > 0.0) {
		// Offsetting the outer shape inward by bw gives the inner edge
		// with radius r - bw, which is what CSS draws.
		float inner = clamp(0.5 - (d + bw), 0.0, 1.0);
		color = mix(borderAt(v, p, half_), fill, inner);
	}
	if (v.params.w > 0.5) {
		// Fading out toward a side (right, left, down, up): eased and
		// solid for the last fifth so nothing shows at the far edge, or
		// (4 more) linear.
		float2 t = clamp((v.pos - v.rect.xy) / max(v.rect.zw, float2(1.0)), 0.0, 1.0);
		float f = v.params.w;
		bool linear = f > 4.5;
		if (linear) f -= 4.0;
		float a = f < 1.5 ? 1.0 - t.x : f < 2.5 ? t.x : f < 3.5 ? 1.0 - t.y : t.y;
		color *= linear ? a : smoothstep(0.0, 0.8, a);
	}
	return color * outer * clipAlpha(v.pos, v.clip, v.params.y);
}

// -------------------------------------------------------------- shadow --

struct Shadow {
	float4 rect, color;
	float4 params; // 1: inside the box (inset), -1: outside it; sigma, clip radius
	float4 clip;
	float4 box;
	float4 c0, c1; // its corners' radii: top left, top right; bottom right, bottom left
	float4 b0, b1; // the box's
};

struct ShadowV {
	float4 position [[position]];
	float2 pos;
	float4 rect [[flat]];
	float4 color [[flat]];
	float4 params [[flat]];
	float4 clip [[flat]];
	float4 box [[flat]];
	float4 c0 [[flat]];
	float4 c1 [[flat]];
	float4 b0 [[flat]];
	float4 b1 [[flat]];
};

vertex ShadowV shadow_vs(uint vid [[vertex_id]], uint iid [[instance_id]], const device Shadow *in [[buffer(0)]],
                         constant U &u [[buffer(1)]]) {
	Shadow s = in[iid];
	float margin = 3.0 * s.params.y + 1.0;
	float2 p = s.rect.xy - margin + corner(vid) * (s.rect.zw + 2.0 * margin);
	if (s.params.x > 0.5) p = s.box.xy + corner(vid) * s.box.zw; // inset: only the box
	ShadowV o;
	o.pos = p;
	o.rect = s.rect; o.color = s.color; o.params = s.params; o.clip = s.clip; o.box = s.box;
	o.c0 = s.c0; o.c1 = s.c1; o.b0 = s.b0; o.b1 = s.b1;
	o.position = toClip(p, u);
	return o;
}

// The blur is Evan Wallace's closed-form approximation of a gaussian
// convolved with a rounded rectangle: exact along x via erf, integrated
// numerically along y.
static float gaussian(float x, float sigma) {
	return exp(-(x * x) / (2.0 * sigma * sigma)) / (sqrt(2.0 * 3.14159265) * sigma);
}

static float2 erf2(float2 x) {
	float2 s = sign(x), a = abs(x);
	x = 1.0 + (0.278393 + (0.230389 + 0.078108 * (a * a)) * a) * a;
	x *= x;
	return s - s / (x * x);
}

// cornersDist is how far p (from the middle) is outside a box of half
// size h, whose corners' radii are a (top left, top right) and b (bottom
// right, bottom left): exact for circular ones, near enough by the edge for
// others.
static float cornersDist(float2 p, float2 h, float4 a, float4 b) {
	float2 q = abs(p) - h;
	float d = min(max(q.x, q.y), 0.0) + length(max(q, float2(0.0)));
	for (int i = 0; i < 4; i++) {
		float2 r = i == 0 ? a.xy : i == 1 ? a.zw : i == 2 ? b.xy : b.zw;
		if (r.x <= 0.0 || r.y <= 0.0) continue;
		float2 c = p * float2(i == 1 || i == 2 ? 1.0 : -1.0, i >= 2 ? 1.0 : -1.0) - h + r;
		if (c.x <= 0.0 || c.y <= 0.0) continue;
		float2 u = c / r;
		float k = length(u);
		d = max(d, k * (k - 1.0) / length(u / r));
	}
	return d;
}

// cut is how far a corner of radii r takes the edge in, d into it.
static float cut(float2 r, float d) {
	if (d <= 0.0 || r.x <= 0.0 || r.y <= 0.0) return 0.0;
	d = min(d / r.y, 1.0);
	return r.x * (1.0 - sqrt(max(0.0, 1.0 - d * d)));
}

static float shadowX(float x, float y, float sigma, float4 a, float4 b, float2 h) {
	float left = -h.x + max(cut(a.xy, a.y - h.y - y), cut(b.zw, b.w - h.y + y));
	float right = h.x - max(cut(a.zw, a.w - h.y - y), cut(b.xy, b.y - h.y + y));
	float2 integral = 0.5 + 0.5 * erf2((x - float2(right, left)) * (sqrt(0.5) / sigma));
	return max(0.0, integral.y - integral.x);
}

fragment float4 shadow_fs(ShadowV in [[stage_in]]) {
	float2 half_ = in.rect.zw * 0.5;
	float2 p = in.pos - in.rect.xy - half_;
	float sigma = in.params.y, v = 0.0;
	if (half_.x <= 0.0 || half_.y <= 0.0) {
		v = 0.0;
	} else if (sigma <= 0.0) {
		v = clamp(0.5 - cornersDist(p, half_, in.c0, in.c1), 0.0, 1.0);
	} else {
		sigma = max(sigma, 0.5);
		float low = p.y - half_.y, high = p.y + half_.y;
		float start = clamp(-3.0 * sigma, low, high), end = clamp(3.0 * sigma, low, high);
		float step_ = (end - start) / 4.0;
		float y = start + step_ * 0.5;
		for (int i = 0; i < 4; i++) {
			v += shadowX(p.x, p.y - y, sigma, in.c0, in.c1, half_) * gaussian(y, sigma) * step_;
			y += step_;
		}
	}
	if (in.params.x != 0.0) {
		float2 bh = in.box.zw * 0.5;
		float inBox = clamp(0.5 - cornersDist(in.pos - in.box.xy - bh, bh, in.b0, in.b1), 0.0, 1.0);
		// Inset: the box where the hole (rect, blurred) isn't; outer:
		// only outside the box.
		v = in.params.x > 0.0 ? (1.0 - v) * inBox : v * (1.0 - inBox);
	}
	return in.color * v * clipAlpha(in.pos, in.clip, in.params.z);
}

// --------------------------------------------------------------- glyph --

struct Glyph {
	float4 rect, uv, color, clip;
	float4 params; // clip radius, colored
};

struct GlyphV {
	float4 position [[position]];
	float2 pos;
	float2 uv;
	float4 color [[flat]];
	float4 clip [[flat]];
	float4 params [[flat]];
	float4 cell [[flat]];
};

vertex GlyphV glyph_vs(uint vid [[vertex_id]], uint iid [[instance_id]], const device Glyph *in [[buffer(0)]],
                       constant U &u [[buffer(1)]]) {
	Glyph g = in[iid];
	float2 c = corner(vid);
	float2 p = g.rect.xy + c * g.rect.zw;
	GlyphV o;
	o.pos = p;
	o.uv = g.uv.xy + c * g.uv.zw;
	o.cell = float4(g.uv.xy, g.uv.xy + g.uv.zw - 1.0);
	o.color = g.color; o.clip = g.clip; o.params = g.params;
	o.position = toClip(p, u);
	return o;
}

// texel reads the glyph's own atlas cell, clamped so neighbours don't
// bleed in.
static float4 texel(texture2d<float> atlas, float4 cell, float2 t) {
	return atlas.read(uint2(clamp(t, cell.xy, cell.zw)));
}

// sampleGlyph filters bilinearly. Glyphs are normally placed on whole
// pixels, where each fragment centre is a texel centre and this is that
// texel exactly; scaled glyphs (a transform mid-transition) come out
// smooth.
static float4 sampleGlyph(texture2d<float> atlas, float4 cell, float2 uv) {
	float2 t = uv - 0.5;
	float2 f = fract(t), i = floor(t);
	if (all(abs(f) < float2(1e-3)) || all(f > float2(1.0 - 1e-3))) {
		return texel(atlas, cell, floor(uv)); // on a texel centre: skip the filtering
	}
	return mix(mix(texel(atlas, cell, i), texel(atlas, cell, i + float2(1, 0)), f.x),
	           mix(texel(atlas, cell, i + float2(0, 1)), texel(atlas, cell, i + float2(1, 1)), f.x), f.y);
}

// Blending coverage in sRGB space (as the framebuffer does) makes light
// text on dark backgrounds look thin and grey; raising coverage to a
// power below 1 for light text counters that (see the GL shader).
constant float lightTextGamma = 0.6;

// channel: -1 grayscale glyphs, one pass using A; 0-2 one pass per color
// channel for subpixel glyphs (writes masked to it); 3 the alpha's pass.
fragment float4 glyph_fs(GlyphV v [[stage_in]], texture2d<float> atlas [[texture(0)]], constant int &channel [[buffer(0)]]) {
	float clip = clipAlpha(v.pos, v.clip, v.params.x);
	if (v.params.y > 0.5) {
		// A colour glyph: premultiplied colour of its own, faded by the
		// opacity (color is white × opacity).
		return sampleGlyph(atlas, v.cell, v.uv) * v.color.a * clip;
	}
	float4 cov4 = sampleGlyph(atlas, v.cell, v.uv);
	float3 straight = v.color.rgb / max(v.color.a, 1e-4);
	float luma = dot(straight, float3(0.2126, 0.7152, 0.0722));
	cov4 = pow(cov4, float4(mix(1.0, lightTextGamma, luma)));
	float cov = channel < 0 || channel == 3 ? cov4.a : cov4[channel];
	return v.color * cov * clip;
}

// --------------------------------------------------------------- image --

// image draws a texture (an upload, a layer, a blurred backdrop) masked
// by a rounded rectangle and the clip. Textures may be smaller than the
// region they cover (downsampled blurs): params.zw is their used size.
struct Img {
	float4 rect; // where to draw
	float4 radii;
	float4 clip;
	float4 params; // opacity, clip radius, used w, used h
	float4 src;    // the window region the texture holds
};

struct ImgV {
	float4 position [[position]];
	float2 pos;
	float3 winh; // the window position, homogeneous (perspective-correct)
	float4 rect [[flat]];
	float4 radii [[flat]];
	float4 clip [[flat]];
	float4 params [[flat]];
	float4 src [[flat]];
};

// Xf maps where it's drawn to the window: rows (a, c, e), (b, d, f),
// and (g, h, i) dividing them (a perspective).
struct Xf { float4 x; float4 y; float4 w; };

vertex ImgV image_vs(uint vid [[vertex_id]], constant Img *in [[buffer(0)]], constant U &u [[buffer(1)]],
                     constant Xf &xf [[buffer(2)]]) {
	Img m = in[0];
	float2 p = m.rect.xy + corner(vid) * m.rect.zw;
	ImgV o;
	o.pos = p;
	float3 q = float3(p, 1.0);
	o.winh = float3(dot(xf.x.xyz, q), dot(xf.y.xyz, q), dot(xf.w.xyz, q));
	o.rect = m.rect; o.radii = m.radii; o.clip = m.clip; o.params = m.params; o.src = m.src;
	o.position = toClip(o.winh.xy / o.winh.z, u) * o.winh.z;
	return o;
}

typedef float3 vec3;
typedef float4 vec4;
` + render.BlendShader + `
struct ImgU {
	float2 texSize;
	float2 texOrigin; // where the used region starts, in texels
	float2 color;     // saturation, brightness (1, 1: as it is)
	float2 repeat;    // repeat the source rectangle across x, y
	// A render.Blend, and where the top left of back (a copy of what's in
	// the target, to mix colours with) was there.
	float blend, backX, backY;
	float matrixOn;   // then a color matrix: its rows, and what's added
	float4 matrix[4], matrixAdd;
};

fragment float4 image_fs(ImgV v [[stage_in]], texture2d<float> img [[texture(0)]], texture2d<float> back [[texture(1)]],
		constant ImgU &u [[buffer(0)]]) {
	constexpr sampler s(filter::linear, mip_filter::linear, address::clamp_to_edge);
	float2 local = v.pos - v.src.xy;
	// The unrepeated coordinate's derivatives pick the mipmap level, so
	// there's no seam where a repeat wraps.
	float2 scale = v.params.zw / v.src.zw / u.texSize;
	float2 gx = dfdx(local) * scale, gy = dfdy(local) * scale;
	if (u.repeat.x > 0.5) local.x = modf_(local.x, v.src.z);
	if (u.repeat.y > 0.5) local.y = modf_(local.y, v.src.w);
	float2 t = local * v.params.zw / v.src.zw + u.texOrigin;
	// Filtering at its edge mustn't reach what's past the used region: a
	// pooled texture has what was last drawn there.
	float2 lo = u.texOrigin + 0.5, hi = max(u.texOrigin + v.params.zw - 0.5, lo);
	if (u.repeat.x < 0.5) t.x = clamp(t.x, lo.x, hi.x);
	if (u.repeat.y < 0.5) t.y = clamp(t.y, lo.y, hi.y);
	float4 c;
	float2 fx = gx * u.texSize, fy = gy * u.texSize;
	if (img.get_num_mip_levels() == 1 && all(u.repeat < 0.5) && max(dot(fx, fx), dot(fy, fy)) > 2.5) {
		// A layer drawn smaller than it is (it has no mipmaps): the mean of
		// four places in the pixel, apart only the way it's smaller.
		fx *= clamp(length(fx) - 1.0, 0.0, 1.0);
		fy *= clamp(length(fy) - 1.0, 0.0, 1.0);
		float2 a = (fx + fy) * 0.25, b = (fx - fy) * 0.25;
		c = (img.sample(s, clamp(t + a, lo, hi) / u.texSize, level(0)) + img.sample(s, clamp(t - a, lo, hi) / u.texSize, level(0)) +
			img.sample(s, clamp(t + b, lo, hi) / u.texSize, level(0)) + img.sample(s, clamp(t - b, lo, hi) / u.texSize, level(0))) * 0.25;
	} else {
		c = img.sample(s, t / u.texSize, gradient2d(gx, gy));
	}
	if (any(u.color != float2(1.0))) {
		// Linear in the color, so it works on premultiplied pixels.
		float luma = dot(c.rgb, float3(0.2126, 0.7152, 0.0722));
		c.rgb = min(mix(float3(luma), c.rgb, u.color.x) * u.color.y, float3(c.a));
		c.rgb = max(c.rgb, float3(0.0));
	}
	if (u.matrixOn > 0.5) {
		float4 n = float4(c.a > 0.0 ? c.rgb / c.a : float3(0.0), c.a);
		n = clamp(float4(dot(u.matrix[0], n), dot(u.matrix[1], n), dot(u.matrix[2], n), dot(u.matrix[3], n)) + u.matrixAdd, 0.0, 1.0);
		c = float4(n.rgb * n.a, n.a);
	}
	float2 half_ = v.rect.zw * 0.5;
	float2 p = v.pos - v.rect.xy - half_;
	float r = p.x < 0.0 ? (p.y < 0.0 ? v.radii.x : v.radii.w) : (p.y < 0.0 ? v.radii.y : v.radii.z);
	float mask = clamp(0.5 - sdRoundBox(p, half_, r), 0.0, 1.0);
	c *= v.params.x * mask * clipAlpha(v.winh.xy / v.winh.z, v.clip, v.params.y);
	if (u.blend > 0.5) {
		int2 most = int2(back.get_width(), back.get_height()) - 1;
		int2 at = clamp(int2(v.position.xy) - int2(int(u.backX), int(u.backY)), int2(0), most);
		c = blendOver(int(u.blend + 0.5), c, back.read(uint2(at)));
	}
	return c;
}

// ------------------------------------------------------- blur and copy --

struct FullV { float4 position [[position]]; };

vertex FullV full_vs(uint vid [[vertex_id]]) {
	FullV o;
	o.position = float4(corner(vid) * 2.0 - 1.0, 0.0, 1.0);
	return o;
}

// blur is one direction of a separable Gaussian over the used part
// (0..max) of a texture, drawn into another of the same size.
// mirror: past the edges it's mirrored, not the edge again.
struct BlurU { int2 dir; int2 maxp; float sigma; float mirror; };

fragment float4 blur_fs(FullV v [[stage_in]], texture2d<float> img [[texture(0)]], constant BlurU &u [[buffer(0)]]) {
	int2 p = int2(v.position.xy);
	int n = int(ceil(3.0 * u.sigma));
	float k = -0.5 / (u.sigma * u.sigma);
	float4 sum = float4(0.0);
	float wsum = 0.0;
	for (int i = -n; i <= n; i++) {
		float w = exp(float(i * i) * k);
		int2 q = p + u.dir * i;
		if (u.mirror > 0.5) {
			int2 n2 = 2 * (u.maxp + 1);
			q = ((q % n2) + n2) % n2;
			q = min(q, n2 - 1 - q);
		}
		sum += w * img.read(uint2(clamp(q, int2(0), u.maxp)));
		wsum += w;
	}
	return sum / wsum;
}

// copy is a blit: the source rectangle (src: x, y, w, h) scaled to the
// target's (dst: w, h, then the source texture's w, h), filtered.
struct CopyU { float4 src; float4 dst; };

fragment float4 copy_fs(FullV v [[stage_in]], texture2d<float> img [[texture(0)]], constant CopyU &u [[buffer(0)]]) {
	constexpr sampler s(filter::linear, address::clamp_to_edge);
	float2 p = u.src.xy + v.position.xy / u.dst.xy * u.src.zw;
	return img.sample(s, p / u.dst.zw);
}
`
