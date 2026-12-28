package svg

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// The filter primitives that make pictures or look about them: feImage,
// feTile, feTurbulence, feDisplacementMap, feConvolveMatrix and the two
// lightings.

// numOr is attribute k's number, or def if it has none.
func (pr *fprim) numOr(k string, def float64) float64 {
	if v, ok := pr.p[k]; ok && strings.TrimSpace(v) != "" {
		return num(v)
	}
	return def
}

// image is feImage's: a picture fitted into the primitive's subregion, or
// an element of the document drawn as <use> would, from the subregion's
// corner.
func (fc *fctx) image(pr fprim) *fbuf {
	out := newBuf(fc.w, fc.h, false) // (pictures are sRGB)
	if fc.g == nil {
		return out
	}
	href := strings.TrimSpace(pr.p["href"])
	if href == "" {
		href = strings.TrimSpace(pr.p["xlink:href"])
	}
	c := fc.g.Layer()
	r := *fc.r
	r.c = c
	reg := fc.region(pr)
	if id, ok := strings.CutPrefix(href, "#"); ok {
		n := r.d.ids[id]
		if n == nil || r.used[n] {
			return out
		}
		fc.tainted = true // (it has the page's colours)
		r.used[n] = true
		r.draw(n, fc.m.Mul(icon.Affine{1, 0, 0, 1, reg[0], reg[1]}), r.stateAt(n.parent))
		delete(r.used, n)
	} else if href != "" {
		st := defaultState()
		r.image(map[string]string{"href": href, "preserveAspectRatio": pr.p["preserveAspectRatio"], "image-rendering": pr.p["image-rendering"],
			"x": ftoa(reg[0]), "y": ftoa(reg[1]), "width": ftoa(reg[2]), "height": ftoa(reg[3])}, fc.m, st)
	}
	for y := range fc.h {
		copy(out.pix[4*y*fc.w:4*(y+1)*fc.w], c.Pix[4*((fc.y0+y)*c.W+fc.x0):])
	}
	return out
}

// tile is b's subregion repeated over all of the region.
func (fc *fctx) tile(b *fbuf) *fbuf {
	out := newBuf(b.w, b.h, b.lin)
	x0, y0, x1, y1 := b.in[0], b.in[1], b.in[2], b.in[3]
	if b.in == [4]int{} {
		x0, y0, x1, y1 = fc.cut[0], fc.cut[1], fc.cut[2], fc.cut[3]
	}
	w, h := x1-x0, y1-y0
	if w <= 0 || h <= 0 {
		return out
	}
	mod := func(a, n int) int { return ((a % n) + n) % n }
	for y := range b.h {
		sy := y0 + mod(y-y0, h)
		if sy < 0 || sy >= b.h {
			continue
		}
		for x := range b.w {
			if sx := x0 + mod(x-x0, w); sx >= 0 && sx < b.w {
				copy(out.pix[4*(y*b.w+x):4*(y*b.w+x)+4], b.pix[4*(sy*b.w+sx):])
			}
		}
	}
	return out
}

// displace is a, each pixel from where map b's colour there says.
func (fc *fctx) displace(a, b *fbuf, pr fprim) *fbuf {
	ch := func(k string) int {
		if i := strings.Index("RGBA", strings.TrimSpace(pr.p[k])); i >= 0 && len(strings.TrimSpace(pr.p[k])) == 1 {
			return i
		}
		return 3
	}
	cx, cy, s := ch("xChannelSelector"), ch("yChannelSelector"), pr.numOr("scale", 0)
	kx, ky := s*fc.scale(0), s*fc.scale(1)
	out := newBuf(a.w, a.h, a.lin)
	for y := range a.h {
		for x := range a.w {
			i := 4 * (y*a.w + x)
			at := func(c int) float64 {
				v, al := b.pix[i+c], b.pix[i+3]
				if c < 3 {
					if al <= 0 {
						return 0
					}
					v /= al
				}
				return math.Round(float64(v)*255) / 255
			}
			sx, sy := int(math.Floor(float64(x)+0.5+kx*(at(cx)-0.5))), int(math.Floor(float64(y)+0.5+ky*(at(cy)-0.5)))
			if sx >= 0 && sx < a.w && sy >= 0 && sy < a.h {
				copy(out.pix[i:i+4], a.pix[4*(sy*a.w+sx):])
			}
		}
	}
	return out
}

// convolve is a through a matrix of its neighbours (nil: it's no good).
func (fc *fctx) convolve(a *fbuf, pr fprim) *fbuf {
	ox, oy := pair(pr.p["order"], 3)
	nx, ny := int(ox), int(oy)
	k := numbers(pr.p["kernelMatrix"])
	if nx <= 0 || ny <= 0 || float64(nx) != ox || float64(ny) != oy || len(k) != nx*ny || nx*ny > 4096 {
		return nil
	}
	sum := 0.0
	for _, v := range k {
		sum += v
	}
	div := pr.numOr("divisor", 0)
	if div == 0 {
		if div = sum; div == 0 {
			div = 1
		}
	}
	tx, ty := int(pr.numOr("targetX", float64(nx/2))), int(pr.numOr("targetY", float64(ny/2)))
	if tx < 0 || tx >= nx || ty < 0 || ty >= ny {
		return nil
	}
	bias := pr.numOr("bias", 0)
	keepA := strings.TrimSpace(pr.p["preserveAlpha"]) == "true"
	edge := strings.TrimSpace(pr.p["edgeMode"])
	fold := func(i, n int) int { // where i, past the edge, is taken from (-1: nowhere)
		if i >= 0 && i < n {
			return i
		}
		switch edge {
		case "none":
			return -1
		case "wrap":
			return ((i % n) + n) % n
		}
		return min(max(i, 0), n-1)
	}
	out := newBuf(a.w, a.h, a.lin)
	for y := range a.h {
		for x := range a.w {
			var acc [4]float64
			for j := range ny {
				sy := fold(y+j-ty, a.h)
				for i := range nx {
					sx := fold(x+i-tx, a.w)
					if sx < 0 || sy < 0 {
						continue
					}
					w := k[(ny-1-j)*nx+nx-1-i]
					p := a.pix[4*(sy*a.w+sx) : 4*(sy*a.w+sx)+4]
					q := 1.0
					if keepA {
						if p[3] <= 0 {
							continue
						}
						q = 1 / float64(p[3])
					}
					for c := range 4 {
						acc[c] += w * float64(p[c]) * q
					}
				}
			}
			o := out.pix[4*(y*a.w+x) : 4*(y*a.w+x)+4]
			al := min(1, max(0, acc[3]/div+bias))
			if keepA {
				al = float64(a.pix[4*(y*a.w+x)+3])
			}
			for c := range 3 {
				v := acc[c]/div + bias
				if keepA {
					v = min(1, max(0, v)) * al
				}
				o[c] = float32(min(al, max(0, v)))
			}
			o[3] = float32(al)
		}
	}
	return out
}

// ---------------------------------------------------------- lighting --

// light is diffuse or specular lighting of a's alpha, as a surface.
func (fc *fctx) light(a *fbuf, pr fprim) *fbuf {
	specular := pr.kind == "feSpecularLighting"
	var src *fprim
	for i := range pr.kids {
		switch pr.kids[i].kind {
		case "feDistantLight", "fePointLight", "feSpotLight":
			if src == nil {
				src = &pr.kids[i]
			}
		}
	}
	out := newBuf(a.w, a.h, a.lin)
	if src == nil {
		return out
	}
	col := style.Color{R: 1, G: 1, B: 1, A: 1}
	fc.taint(pr.p["lighting-color"])
	if v := strings.TrimSpace(pr.p["lighting-color"]); strings.EqualFold(v, "currentColor") {
		col = fc.st.color
	} else if c, ok := style.ParseColor(v); ok {
		col = c
	}
	lc := [3]float64{float64(col.R), float64(col.G), float64(col.B)}
	if a.lin {
		lc = [3]float64{float64(lut(&linLUT, col.R)), float64(lut(&linLUT, col.G)), float64(lut(&linLUT, col.B))}
	}
	scale := pr.numOr("surfaceScale", 1)
	kd, ks, ex := pr.numOr("diffuseConstant", 1), pr.numOr("specularConstant", 1), pr.numOr("specularExponent", 1)
	ex = min(128, max(1, ex))
	// A light's place, in the region's pixels; its height by the scale.
	kz := math.Sqrt((fc.scale(0)*fc.scale(0) + fc.scale(1)*fc.scale(1)) / 2)
	scale *= kz
	place := func(kx, ky, kz2 string) [3]float64 {
		x, y, z := src.numOr(kx, 0), src.numOr(ky, 0), src.numOr(kz2, 0)
		if fc.primBBox {
			x = fc.f.box[0] + x*(fc.f.box[2]-fc.f.box[0])
			y = fc.f.box[1] + y*(fc.f.box[3]-fc.f.box[1])
		}
		p := fc.m.Apply(icon.Point{X: x, Y: y})
		return [3]float64{p.X - float64(fc.x0), p.Y - float64(fc.y0), z * kz}
	}
	unit := func(v [3]float64) [3]float64 {
		n := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
		if n == 0 {
			return v
		}
		return [3]float64{v[0] / n, v[1] / n, v[2] / n}
	}
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	var dir, pos, aim [3]float64
	spotEx, cone := 1.0, -2.0
	switch src.kind {
	case "feDistantLight":
		az, el := src.numOr("azimuth", 0)*math.Pi/180, src.numOr("elevation", 0)*math.Pi/180
		dir = [3]float64{math.Cos(az) * math.Cos(el), math.Sin(az) * math.Cos(el), math.Sin(el)}
	case "feSpotLight":
		pos = place("x", "y", "z")
		to := place("pointsAtX", "pointsAtY", "pointsAtZ")
		aim = unit([3]float64{to[0] - pos[0], to[1] - pos[1], to[2] - pos[2]})
		spotEx = min(128, max(1, src.numOr("specularExponent", 1)))
		if v, ok := src.p["limitingConeAngle"]; ok && strings.TrimSpace(v) != "" {
			cone = math.Cos(math.Abs(num(v)) * math.Pi / 180)
		}
	default:
		pos = place("x", "y", "z")
	}
	al := func(x, y int) float64 { return float64(a.pix[4*(y*a.w+x)+3]) }
	// The slope along an axis: Sobel's, by what there is beside the pixel.
	slope := func(x, y int, horiz bool) float64 {
		// (no further than the filter's region)
		n0, n, m0, m, i, j := fc.cut[0], fc.cut[2], fc.cut[1], fc.cut[3], x, y
		at := func(i, j int) float64 { return al(i, j) }
		if !horiz {
			n0, n, m0, m, i, j = fc.cut[1], fc.cut[3], fc.cut[0], fc.cut[2], y, x
			at = func(i, j int) float64 { return al(j, i) }
		}
		lo, hi := max(i-1, n0), min(i+1, n-1)
		if hi == lo {
			return 0
		}
		sum, w := 0.0, 0.0
		for d, k := range [3]float64{1, 2, 1} {
			if jj := j + d - 1; jj >= m0 && jj < m {
				sum += k * (at(hi, jj) - at(lo, jj))
				w += k
			}
		}
		return 2 * sum / (w * float64(hi-lo)) // (as the spec has it)
	}
	for y := fc.cut[1]; y < fc.cut[3]; y++ {
		for x := fc.cut[0]; x < fc.cut[2]; x++ {
			n := unit([3]float64{-scale * slope(x, y, true), -scale * slope(x, y, false), 1})
			l, c := dir, lc
			if src.kind != "feDistantLight" {
				l = unit([3]float64{pos[0] - float64(x) - 0.5, pos[1] - float64(y) - 0.5, pos[2] - scale*al(x, y)})
			}
			if src.kind == "feSpotLight" {
				d := -dot(l, aim)
				if d <= 0 || d < cone {
					c = [3]float64{}
				} else {
					k := math.Pow(d, spotEx)
					if edge := cone + 0.016; d < edge {
						k *= (d - cone) / 0.016
					}
					c = [3]float64{c[0] * k, c[1] * k, c[2] * k}
				}
			}
			o := out.pix[4*(y*a.w+x) : 4*(y*a.w+x)+4]
			if specular {
				h := unit([3]float64{l[0], l[1], l[2] + 1})
				k := ks * math.Pow(max(0, dot(n, h)), ex)
				for i := range 3 {
					o[i] = float32(min(1, max(0, k*c[i])))
				}
				o[3] = max(o[0], o[1], o[2])
				continue
			}
			k := kd * max(0, dot(n, l))
			for i := range 3 {
				o[i] = float32(min(1, max(0, k*c[i])))
			}
			o[3] = 1
		}
	}
	return out
}

// -------------------------------------------------------- turbulence --

// perlin is feTurbulence's tables, for a seed, as the spec makes them.
type perlin struct {
	lattice [514]int
	grad    [4][514][2]float64
}

func newPerlin(seed int64) *perlin {
	const m, a, q, r = 2147483647, 16807, 127773, 2836
	next := func() int64 {
		seed = a*(seed%q) - r*(seed/q)
		if seed <= 0 {
			seed += m
		}
		return seed
	}
	if seed <= 0 {
		seed = -(seed % (m - 1)) + 1
	}
	seed = min(seed, m-1)
	p := &perlin{}
	for k := range 4 {
		for i := range 256 {
			p.lattice[i] = i
			var g [2]float64
			for j := range 2 {
				g[j] = float64(next()%512-256) / 256
			}
			if s := math.Hypot(g[0], g[1]); s > 0 {
				g[0], g[1] = g[0]/s, g[1]/s
			}
			p.grad[k][i] = g
		}
	}
	for i := 255; i > 0; i-- {
		j := next() % 256
		p.lattice[i], p.lattice[j] = p.lattice[j], p.lattice[i]
	}
	for i := range 258 {
		p.lattice[256+i] = p.lattice[i]
		for k := range 4 {
			p.grad[k][256+i] = p.grad[k][i]
		}
	}
	return p
}

// stitch is where noise wraps round, for tiles that meet.
type stitch struct{ w, h, wrapX, wrapY int }

func (p *perlin) noise(ch int, x, y float64, st *stitch) float64 {
	const n = 4096
	x, y = x+n, y+n
	x0, y0 := int(x), int(y)
	fx, fy := x-float64(x0), y-float64(y0)
	x1, y1 := x0+1, y0+1
	if st != nil {
		if x0 >= st.wrapX {
			x0 -= st.w
		}
		if x1 >= st.wrapX {
			x1 -= st.w
		}
		if y0 >= st.wrapY {
			y0 -= st.h
		}
		if y1 >= st.wrapY {
			y1 -= st.h
		}
	}
	x0, x1, y0, y1 = x0&255, x1&255, y0&255, y1&255
	i, j := p.lattice[x0], p.lattice[x1]
	g := &p.grad[ch]
	at := func(k int, dx, dy float64) float64 { return dx*g[k][0] + dy*g[k][1] }
	sx, sy := fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	u, v := at(p.lattice[i+y0], fx, fy), at(p.lattice[j+y0], fx-1, fy)
	a := u + sx*(v-u)
	u, v = at(p.lattice[i+y1], fx, fy-1), at(p.lattice[j+y1], fx-1, fy-1)
	b := u + sx*(v-u)
	return a + sy*(b-a)
}

// turbulence is feTurbulence's noise.
func (fc *fctx) turbulence(pr fprim) *fbuf {
	out := newBuf(fc.w, fc.h, pr.linear)
	bx, by := pair(pr.p["baseFrequency"], 0)
	octaves := int(pr.numOr("numOctaves", 1))
	if bx < 0 || by < 0 {
		octaves = 0
	}
	fractal := strings.TrimSpace(pr.p["type"]) == "fractalNoise"
	if octaves <= 0 {
		if fractal {
			for i := range out.pix { // (no noise: half of all)
				out.pix[i] = 0.25
				if i%4 == 3 {
					out.pix[i] = 0.5
				}
			}
		}
		return out
	}
	octaves = min(octaves, 9) // (more say nothing in 8 bits)
	p := newPerlin(int64(math.Round(pr.numOr("seed", 0))))
	var st0 *stitch
	reg := fc.region(pr)
	if strings.TrimSpace(pr.p["stitchTiles"]) == "stitch" && reg[2] > 0 && reg[3] > 0 {
		fit := func(f, size float64) float64 {
			if f == 0 {
				return 0
			}
			lo, hi := math.Floor(size*f)/size, math.Ceil(size*f)/size
			if lo > 0 && f/lo < hi/f {
				return lo
			}
			return hi
		}
		bx, by = fit(bx, reg[2]), fit(by, reg[3])
		st0 = &stitch{w: int(reg[2]*bx + 0.5), h: int(reg[3]*by + 0.5)}
		st0.wrapX, st0.wrapY = int(reg[0]*bx)+4096+st0.w, int(reg[1]*by)+4096+st0.h
	}
	inv := fc.m.Invert()
	for y := range fc.h {
		for x := range fc.w {
			q := inv.Apply(icon.Point{X: float64(fc.x0+x) + 0.5, Y: float64(fc.y0+y) + 0.5})
			q.X, q.Y = q.X+0.5, q.Y+0.5 // (as Chrome's is)
			var c [4]float64
			for ch := range 4 {
				vx, vy, k := q.X*bx, q.Y*by, 1.0
				var st stitch
				ps := (*stitch)(nil)
				if st0 != nil {
					st, ps = *st0, &st
				}
				for range octaves {
					n := p.noise(ch, vx, vy, ps)
					if !fractal {
						n = math.Abs(n)
					}
					c[ch] += n / k
					vx, vy, k = vx*2, vy*2, k*2
					if ps != nil {
						st.w, st.wrapX, st.h, st.wrapY = st.w*2, st.wrapX*2-4096, st.h*2, st.wrapY*2-4096
					}
				}
				if fractal {
					c[ch] = (c[ch] + 1) / 2
				}
				c[ch] = min(1, max(0, c[ch]))
			}
			o := out.pix[4*(y*fc.w+x) : 4*(y*fc.w+x)+4]
			for i := range 3 {
				o[i] = float32(c[i] * c[3])
			}
			o[3] = float32(c[3])
		}
	}
	return out
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }
