package style

import "math"

// Blending transforms that don't pair up function by function: as
// matrices, decomposed (into translation, scale, skew, perspective and
// a rotation), each part blended, and put back together, as CSS
// Transforms says (2D ones as 3D ones, as Chrome does).

// pairs says whether two transform functions blend by their arguments
// (the same function, or ones with the same primitive).
func pairs(a, b TransformFn) bool {
	if a.Name != b.Name || a.Skew != b.Skew {
		return false
	}
	if a.Name == "rotate3d" {
		// (about the same axis; others turn as quaternions)
		return [3]float64(a.N[0:3]) == [3]float64(b.N[0:3])
	}
	return a.Name != "matrix" && a.Name != "matrix3d" // (matrices decompose)
}

// blendMatrices blends two lists as matrices, giving one matrix() or
// matrix3d(); false if either has a percentage (its box isn't known).
func blendMatrices(a, b []TransformFn, t float64) (TransformFn, bool) {
	for _, f := range append(append([]TransformFn(nil), a...), b...) {
		if f.L[0].hasPct() || f.L[1].hasPct() {
			return TransformFn{}, false
		}
	}
	ma, mb := Matrix4(a, 0, 0), Matrix4(b, 0, 0)
	da, ok1 := decompose(ma)
	db, ok2 := decompose(mb)
	if !ok1 || !ok2 {
		return TransformFn{}, false
	}
	m := recompose(da.blend(db, t))
	if m.Is2D() {
		return TransformFn{Name: "matrix", N: [16]float64{m[0], m[4], m[1], m[5], m[3], m[7]}}, true
	}
	f := TransformFn{Name: "matrix3d"}
	for c := range 4 {
		for r := range 4 {
			f.N[c*4+r] = m[r*4+c]
		}
	}
	return f, true
}

// ------------------------------------------------------------------ 3D --

// unmatrix3 is a 3D matrix decomposed.
type unmatrix3 struct {
	translate, scale, skew [3]float64
	perspective, quat      [4]float64
}

// sq4 is a matrix as CSS's decomposition writes it: m[i][j] is
// matrix3d()'s argument 4i + j (rows for row vectors).
type sq4 [4][4]float64

func toSq(m Mat4) sq4 {
	var s sq4
	for i := range 4 {
		for j := range 4 {
			s[i][j] = m[j*4+i]
		}
	}
	return s
}

func fromSq(s sq4) Mat4 {
	var m Mat4
	for i := range 4 {
		for j := range 4 {
			m[j*4+i] = s[i][j]
		}
	}
	return m
}

func (a sq4) mul(b sq4) sq4 {
	var o sq4
	for i := range 4 {
		for j := range 4 {
			for k := range 4 {
				o[i][j] += a[i][k] * b[k][j]
			}
		}
	}
	return o
}

func det4(m sq4) float64 {
	var d float64
	for c := range 4 {
		var sub [3][3]float64
		for i := 1; i < 4; i++ {
			k := 0
			for j := range 4 {
				if j != c {
					sub[i-1][k] = m[i][j]
					k++
				}
			}
		}
		d3 := sub[0][0]*(sub[1][1]*sub[2][2]-sub[1][2]*sub[2][1]) - sub[0][1]*(sub[1][0]*sub[2][2]-sub[1][2]*sub[2][0]) +
			sub[0][2]*(sub[1][0]*sub[2][1]-sub[1][1]*sub[2][0])
		if c%2 == 0 {
			d += m[0][c] * d3
		} else {
			d -= m[0][c] * d3
		}
	}
	return d
}

// inv4 inverts m (by Gauss-Jordan); false if it can't be.
func inv4(m sq4) (sq4, bool) {
	var a [4][8]float64
	for i := range 4 {
		for j := range 4 {
			a[i][j] = m[i][j]
		}
		a[i][4+i] = 1
	}
	for c := range 4 {
		p := c
		for r := c + 1; r < 4; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[p][c]) {
				p = r
			}
		}
		if math.Abs(a[p][c]) < 1e-12 {
			return sq4{}, false
		}
		a[c], a[p] = a[p], a[c]
		d := a[c][c]
		for j := range 8 {
			a[c][j] /= d
		}
		for r := range 4 {
			if r != c && a[r][c] != 0 {
				f := a[r][c]
				for j := range 8 {
					a[r][j] -= f * a[c][j]
				}
			}
		}
	}
	var o sq4
	for i := range 4 {
		for j := range 4 {
			o[i][j] = a[i][4+j]
		}
	}
	return o, true
}

func decompose(m4 Mat4) (unmatrix3, bool) {
	var d unmatrix3
	m := toSq(m4)
	if m[3][3] == 0 {
		return d, false
	}
	w := m[3][3]
	for i := range 4 {
		for j := range 4 {
			m[i][j] /= w
		}
	}
	pm := m
	for i := range 3 {
		pm[i][3] = 0
	}
	pm[3][3] = 1
	if det4(pm) == 0 {
		return d, false
	}
	if m[0][3] != 0 || m[1][3] != 0 || m[2][3] != 0 {
		rhs := [4]float64{m[0][3], m[1][3], m[2][3], m[3][3]}
		inv, ok := inv4(pm)
		if !ok {
			return d, false
		}
		// rhs times the inverse's transpose
		for i := range 4 {
			for j := range 4 {
				d.perspective[i] += rhs[j] * inv[i][j]
			}
		}
	} else {
		d.perspective = [4]float64{0, 0, 0, 1}
	}
	for i := range 3 {
		d.translate[i] = m[3][i]
	}
	var row [3][3]float64
	for i := range 3 {
		for j := range 3 {
			row[i][j] = m[i][j]
		}
	}
	length := func(v [3]float64) float64 { return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }
	norm := func(v [3]float64) [3]float64 {
		l := length(v)
		if l == 0 {
			return v
		}
		return [3]float64{v[0] / l, v[1] / l, v[2] / l}
	}
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	comb := func(a, b [3]float64, sa, sb float64) [3]float64 {
		return [3]float64{sa*a[0] + sb*b[0], sa*a[1] + sb*b[1], sa*a[2] + sb*b[2]}
	}
	d.scale[0] = length(row[0])
	row[0] = norm(row[0])
	d.skew[0] = dot(row[0], row[1])
	row[1] = comb(row[1], row[0], 1, -d.skew[0])
	d.scale[1] = length(row[1])
	row[1] = norm(row[1])
	if d.scale[1] != 0 {
		d.skew[0] /= d.scale[1]
	}
	d.skew[1] = dot(row[0], row[2])
	row[2] = comb(row[2], row[0], 1, -d.skew[1])
	d.skew[2] = dot(row[1], row[2])
	row[2] = comb(row[2], row[1], 1, -d.skew[2])
	d.scale[2] = length(row[2])
	row[2] = norm(row[2])
	if d.scale[2] != 0 {
		d.skew[1] /= d.scale[2]
		d.skew[2] /= d.scale[2]
	}
	cross := [3]float64{row[1][1]*row[2][2] - row[1][2]*row[2][1], row[1][2]*row[2][0] - row[1][0]*row[2][2],
		row[1][0]*row[2][1] - row[1][1]*row[2][0]}
	if dot(row[0], cross) < 0 {
		for i := range 3 {
			d.scale[i] = -d.scale[i]
			row[i] = comb(row[i], row[i], -1, 0)
		}
	}
	q := &d.quat
	q[0] = 0.5 * math.Sqrt(max(1+row[0][0]-row[1][1]-row[2][2], 0))
	q[1] = 0.5 * math.Sqrt(max(1-row[0][0]+row[1][1]-row[2][2], 0))
	q[2] = 0.5 * math.Sqrt(max(1-row[0][0]-row[1][1]+row[2][2], 0))
	q[3] = 0.5 * math.Sqrt(max(1+row[0][0]+row[1][1]+row[2][2], 0))
	if row[2][1] > row[1][2] {
		q[0] = -q[0]
	}
	if row[0][2] > row[2][0] {
		q[1] = -q[1]
	}
	if row[1][0] > row[0][1] {
		q[2] = -q[2]
	}
	return d, true
}

func (a unmatrix3) blend(b unmatrix3, t float64) unmatrix3 {
	var o unmatrix3
	for i := range 3 {
		o.translate[i] = a.translate[i] + t*(b.translate[i]-a.translate[i])
		o.scale[i] = a.scale[i] + t*(b.scale[i]-a.scale[i])
		o.skew[i] = a.skew[i] + t*(b.skew[i]-a.skew[i])
	}
	for i := range 4 {
		o.perspective[i] = a.perspective[i] + t*(b.perspective[i]-a.perspective[i])
	}
	// slerp
	qa, qb := a.quat, b.quat
	p := qa[0]*qb[0] + qa[1]*qb[1] + qa[2]*qb[2] + qa[3]*qb[3]
	p = max(-1, min(1, p))
	if math.Abs(p) == 1 {
		o.quat = qa
		return o
	}
	theta := math.Acos(p)
	w := math.Sin(t*theta) / math.Sqrt(1-p*p)
	for i := range 4 {
		o.quat[i] = qa[i]*(math.Cos(t*theta)-p*w) + qb[i]*w
	}
	return o
}

func recompose(d unmatrix3) Mat4 {
	m := toSq(Identity4)
	for i := range 4 {
		m[i][3] = d.perspective[i]
	}
	for i := range 4 { // (w too: the translation's in front of the perspective)
		for j := range 3 {
			m[3][i] += d.translate[j] * m[j][i]
		}
	}
	x, y, z, w := d.quat[0], d.quat[1], d.quat[2], d.quat[3]
	rot := toSq(Identity4)
	// (as decompose reads the quaternion out of the rows: the spec's
	// matrix transposed, which turned the other way)
	rot[0][0] = 1 - 2*(y*y+z*z)
	rot[0][1] = 2 * (x*y + z*w)
	rot[0][2] = 2 * (x*z - y*w)
	rot[1][0] = 2 * (x*y - z*w)
	rot[1][1] = 1 - 2*(x*x+z*z)
	rot[1][2] = 2 * (y*z + x*w)
	rot[2][0] = 2 * (x*z + y*w)
	rot[2][1] = 2 * (y*z - x*w)
	rot[2][2] = 1 - 2*(x*x+y*y)
	m = rot.mul(m) // (each part applied before what's there)
	tmp := toSq(Identity4)
	if d.skew[2] != 0 {
		tmp[2][1] = d.skew[2]
		m = tmp.mul(m)
	}
	if d.skew[1] != 0 {
		tmp[2][1] = 0
		tmp[2][0] = d.skew[1]
		m = tmp.mul(m)
	}
	if d.skew[0] != 0 {
		tmp[2][0] = 0
		tmp[1][0] = d.skew[0]
		m = tmp.mul(m)
	}
	for i := range 3 {
		for j := range 4 {
			m[i][j] *= d.scale[i]
		}
	}
	return fromSq(m)
}
