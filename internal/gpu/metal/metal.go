//go:build darwin

// Package metal draws render.Lists with Metal, into a CAMetalLayer: the
// GL renderer's (internal/gpu/gles) drawing, batch for batch, with
// Metal's encoders in place of GL's framebuffers. Its frames are
// presented by the renderer (Present), not the platform.
//
// One frame is in flight at a time: Draw waits for the last one's GPU
// work first, so textures it uploads to can't change under it.
package metal

/*
#cgo CFLAGS: -x objective-c -fno-objc-arc
#cgo LDFLAGS: -framework Metal -framework QuartzCore -framework Foundation
#include <stdlib.h>
#include "mr.h"
*/
import "C"

import (
	"errors"
	"hash/maphash"
	"math"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/gpu/upload"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Instances' sizes, in vec4s (as gles's).
const (
	quadStride   = 10
	shadowStride = 9
	glyphStride  = 5
)

// Renderer draws render.Lists into a CAMetalLayer (SetSurface).
type Renderer struct {
	over          *behind // what the image being drawn mixes its colours with (nil: nothing)
	r             *C.mr
	layer         unsafe.Pointer
	drawing       bool // a frame's begun (Draw got a drawable)
	inst          []float32
	targets       []*rtarget
	kept          map[uint64]keptTex
	filtered      map[filterKey]*filteredTex
	frame         int
	atlas         unsafe.Pointer
	atlasW        int
	atlasSubpixel bool
	atlasH        int
	pace          upload.Pace
	images        map[uint64]*imageTex
	white         unsafe.Pointer // 1 x 1 opaque white: what punches draw
	img           [20]float32
}

// New compiles the shaders for the system's Metal device.
func New() (*Renderer, error) {
	src := C.CString(shaderSource)
	defer C.free(unsafe.Pointer(src))
	const n = 4096
	msg := (*C.char)(C.calloc(n, 1))
	defer C.free(unsafe.Pointer(msg))
	r := C.mr_new(src, msg, n)
	if r == nil {
		return nil, errors.New(C.GoString(msg))
	}
	return &Renderer{r: r}, nil
}

// SetSurface is the CAMetalLayer the next Draw draws into.
func (r *Renderer) SetSurface(layer unsafe.Pointer) { r.layer = layer }

// newLayer is a CAMetalLayer of its own, on no view: for drawing
// offscreen (tests).
func newLayer() unsafe.Pointer { return C.mr_layer() }

// imageTex is an ImageSource's texture.
type imageTex struct {
	tex     unsafe.Pointer
	w, h    int
	version uint64
	last    int
	live    bool // no mipmaps: a partial upload leaves nothing stale
	next    *nextTex
}

// nextTex is a picture being uploaded over more than one frame (gles's
// has the details).
type nextTex struct {
	tex     unsafe.Pointer
	small   unsafe.Pointer // its upload.Preview, or nil
	sw, sh  int            // its size
	w, h    int
	version uint64
	rows    int
}

func (n *nextTex) free() {
	C.mr_release(n.tex)
	if n.small != nil {
		C.mr_release(n.small)
	}
}

// upload uploads src over as many frames as it takes, and returns what to
// draw for now, or nil if it's to be uploaded at once.
func (r *Renderer) upload(t *imageTex, src *render.ImageSource) unsafe.Pointer {
	n := t.next
	if n == nil && (r.pace.Whole || src.W*src.H*4 <= upload.Small) ||
		n != nil && (n.version != src.Version || n.w != src.W || n.h != src.H) {
		return nil
	}
	if n == nil {
		tex := C.mr_texture(r.r, C.int(src.W), C.int(src.H), 1)
		if tex == nil {
			return nil
		}
		n = &nextTex{tex: tex, w: src.W, h: src.H, version: src.Version}
		t.next = n
	}
	n.rows = r.pace.Rows(n.rows, src.H, src.W*4, func(y, k int) {
		C.mr_replace(n.tex, C.int(src.W), (*C.uchar)(unsafe.Pointer(&src.Pix[0])), 0, C.int(y), C.int(src.W), C.int(k))
	})
	if n.rows == src.H {
		C.mr_mipmaps(r.r, n.tex)
		if t.tex != nil {
			C.mr_release(t.tex)
		}
		if n.small != nil {
			C.mr_release(n.small)
		}
		t.tex, t.next = n.tex, nil
		t.w, t.h, t.version, t.live = src.W, src.H, src.Version, false
		return t.tex
	}
	if t.tex != nil && t.w == src.W && t.h == src.H {
		return t.tex // as it was
	}
	if n.small == nil {
		w, h, pix := upload.Preview(src.W, src.H, src.Pix)
		if n.small = C.mr_texture(r.r, C.int(w), C.int(h), 0); n.small != nil {
			C.mr_replace(n.small, C.int(w), (*C.uchar)(unsafe.Pointer(&pix[0])), 0, 0, C.int(w), C.int(h))
		}
	}
	return n.small
}

// SetWhole says whether the frames drawn next are to have their pictures
// whole, however long that takes: they'll be read back.
func (r *Renderer) SetWhole(on bool) { r.pace.Whole = on }

// Late reports whether a picture in the last frame is still being
// uploaded: another frame's needed.
func (r *Renderer) Late() bool { return r.pace.Late }

// imageKeep is how many frames an image's texture outlives its last use.
const imageKeep = 120

// rtarget is a pooled offscreen texture.
type rtarget struct {
	tex    unsafe.Pointer
	w, h   int // texture size (a bucket: drawing uses its top left)
	busy   bool
	kept   bool
	last   int
	uw, uh int // a blur's used size
}

// keptTex is a layer's texture kept between frames, and the area it
// covered.
type keptTex struct {
	rt   *rtarget
	rect render.Rect
}

// target is where batches are drawn: the window (rt nil) or a layer.
type target struct {
	rt     *rtarget
	w, h   int
	ox, oy float32
	skip   bool
	xf     bool
	ly     *render.Layer
}

func (t target) tex() unsafe.Pointer {
	if t.rt == nil {
		return nil
	}
	return t.rt.tex
}

func (r *Renderer) bind(t target, clear bool) {
	C.mr_bind(r.r, t.tex(), C.int(t.w), C.int(t.h), cbool(clear))
}

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// get returns a free target at least w x h, its size rounded up to a
// bucket so layers whose bounds change during an animation reuse one.
func (r *Renderer) get(w, h int) *rtarget {
	const bucket = 128
	bw, bh := (w+bucket-1)/bucket*bucket, (h+bucket-1)/bucket*bucket
	for _, t := range r.targets {
		if !t.busy && !t.kept && t.w == bw && t.h == bh {
			t.busy, t.last = true, r.frame
			return t
		}
	}
	tex := C.mr_target(r.r, C.int(bw), C.int(bh))
	if tex == nil {
		return nil
	}
	t := &rtarget{tex: tex, w: bw, h: bh, busy: true, last: r.frame}
	r.targets = append(r.targets, t)
	return t
}

func (r *Renderer) keep(id uint64, t *rtarget, rect render.Rect) {
	if r.kept == nil {
		r.kept = map[uint64]keptTex{}
	}
	if old, ok := r.kept[id]; ok && old.rt != t {
		old.rt.kept = false
	}
	t.kept, t.busy = true, false
	r.kept[id] = keptTex{t, rect}
}

func (r *Renderer) drop(ids []uint64) {
	for _, id := range ids {
		if k, ok := r.kept[id]; ok {
			k.rt.kept = false
			delete(r.kept, id)
		}
	}
}

// filterKey is what a layer's filter (Layer.Filter) was given.
type filterKey struct {
	filter string
	pix    uint64 // a hash of its pixels
	w, h   int
}

type filteredTex struct {
	rt   *rtarget
	last int // frame it was last drawn
}

var filterSeed = maphash.MakeSeed()

// filter is what f makes of layer cur, in a target that's kept while the
// next frames ask for the same (as gles).
func (r *Renderer) filter(cur target, f render.PixelFilter) *rtarget {
	pix := make([]byte, cur.w*cur.h*4)
	C.mr_read_target(r.r, cur.tex(), C.int(cur.w), C.int(cur.h), (*C.uchar)(unsafe.Pointer(&pix[0])))
	k := filterKey{f.Key(), maphash.Bytes(filterSeed, pix), cur.w, cur.h}
	if t := r.filtered[k]; t != nil {
		t.last = r.frame
		return t.rt
	}
	f.Filter(pix, cur.w, cur.h)
	tex := C.mr_texture(r.r, C.int(cur.w), C.int(cur.h), 0)
	if tex == nil {
		return nil
	}
	defer C.mr_release(tex) // (the frame has it till it's drawn)
	t := r.get(cur.w, cur.h)
	if t == nil {
		return nil
	}
	C.mr_replace(tex, C.int(cur.w), (*C.uchar)(unsafe.Pointer(&pix[0])), 0, 0, C.int(cur.w), C.int(cur.h))
	C.mr_copy(r.r, tex, 0, 0, C.int(cur.w), C.int(cur.h), t.tex, C.int(cur.w), C.int(cur.h))
	t.kept = true
	if r.filtered == nil {
		r.filtered = map[filterKey]*filteredTex{}
	}
	r.filtered[k] = &filteredTex{t, r.frame}
	return t
}

// trim frees targets unused for a while.
func (r *Renderer) trim() {
	for k, t := range r.filtered {
		if r.frame-t.last > 2 {
			t.rt.kept = false
			delete(r.filtered, k)
		}
	}
	keep := r.targets[:0]
	for _, t := range r.targets {
		t.busy = false
		if t.kept {
			t.last = r.frame
			keep = append(keep, t)
			continue
		}
		if r.frame-t.last > 120 {
			C.mr_release(t.tex)
			continue
		}
		keep = append(keep, t)
	}
	clear(r.targets[len(keep):])
	r.targets = keep
}

func (r *Renderer) dropImages() {
	for id, t := range r.images {
		if r.frame-t.last > imageKeep {
			if t.tex != nil {
				C.mr_release(t.tex)
			}
			if t.next != nil {
				t.next.free()
			}
			delete(r.images, id)
		}
	}
}

// SyncAtlas uploads what's changed in the glyph atlas since the last.
func (r *Renderer) SyncAtlas(a *render.Atlas) {
	if a == nil || len(a.Pix) == 0 {
		return
	}
	r.atlasSubpixel = a.Subpixel
	if r.atlas == nil || r.atlasW != a.W || r.atlasH != a.H {
		if r.atlas != nil {
			C.mr_release(r.atlas)
		}
		r.atlas = C.mr_texture(r.r, C.int(a.W), C.int(a.H), 0)
		r.atlasW, r.atlasH = a.W, a.H
		a.MarkAll()
		C.mr_set_atlas(r.r, r.atlas)
	}
	for _, d := range a.Dirty {
		C.mr_replace(r.atlas, C.int(a.W), (*C.uchar)(unsafe.Pointer(&a.Pix[0])), C.int(d.X), C.int(d.Y), C.int(d.W), C.int(d.H))
	}
	a.Dirty = a.Dirty[:0]
}

// image draws tex (tw x th), its used region from (tox, toy), with the
// instance in r.img, by pipeline pipe (blended normally, as a mask, or
// punching).
func (r *Renderer) image(cur target, pipe C.int, tex unsafe.Pointer, tw, th int, tox, toy, sat, bright float32, rx, ry bool, colors render.ColorMatrix, xf *[9]float32) {
	var x *C.float
	if xf != nil {
		x = (*C.float)(unsafe.Pointer(&xf[0]))
	}
	var cm *C.float
	if colors != (render.ColorMatrix{}) {
		cm = (*C.float)(unsafe.Pointer(&colors[0]))
	}
	mode, back, bx, by := C.int(0), unsafe.Pointer(nil), 0, 0
	if b := r.over; b != nil {
		mode, back, bx, by = C.int(b.mode), b.rt.tex, b.x, b.y
	}
	C.mr_image(r.r, pipe, tex, C.int(tw), C.int(th), C.float(tox), C.float(toy), C.float(sat), C.float(bright), cbool(rx), cbool(ry),
		x, (*C.float)(unsafe.Pointer(&r.img[0])), C.int(cur.w), C.int(cur.h), C.float(cur.ox), C.float(cur.oy),
		mode, back, C.int(bx), C.int(by), cm)
}

// behind is a copy of what's in a target where a layer goes, from (x, y),
// for mixing the layer's colours with it by mode.
type behind struct {
	rt   *rtarget
	x, y int
	mode render.Blend
}

// behind copies what of cur layer ly goes over; nil if it's normal, or
// none of it shows.
func (r *Renderer) behind(cur target, ly *render.Layer) *behind {
	if ly.Blend == render.BlendNormal {
		return nil
	}
	x, y, w, h := ly.Over(cur.ox, cur.oy, cur.w, cur.h)
	if w <= 0 || h <= 0 {
		return nil
	}
	t := r.get(w, h)
	if t == nil {
		return nil
	}
	C.mr_copy(r.r, cur.tex(), C.int(x), C.int(y), C.int(w), C.int(h), t.tex, C.int(w), C.int(h))
	return &behind{t, x, y, ly.Blend}
}

// drawSource draws im from its source's texture, uploading it first if
// it's new or changed.
func (r *Renderer) drawSource(cur target, im render.Image, pipe C.int) {
	src := im.Src
	if len(src.Pix) < src.W*src.H*4 || src.W <= 0 || src.H <= 0 {
		return
	}
	if r.images == nil {
		r.images = map[uint64]*imageTex{}
	}
	t, tex := r.images[src.ID], unsafe.Pointer(nil)
	if t == nil || t.version != src.Version || t.w != src.W || t.h != src.H {
		if t == nil {
			t = &imageTex{}
			r.images[src.ID] = t
		}
		pix := (*C.uchar)(unsafe.Pointer(&src.Pix[0]))
		if !src.Live {
			tex = r.upload(t, src)
		}
		if tex == nil && t.next != nil {
			t.next.free()
			t.next = nil
		}
		switch {
		case tex != nil:
		case t.tex != nil && t.live && src.Live && src.Dirty != nil && t.version+1 == src.Version && t.w == src.W && t.h == src.H:
			for _, d := range src.Dirty { // just what changed
				x0, y0 := max(0, int(d.X)), max(0, int(d.Y))
				x1, y1 := min(src.W, int(d.X+d.W)), min(src.H, int(d.Y+d.H))
				if x1 > x0 && y1 > y0 {
					C.mr_replace(t.tex, C.int(src.W), pix, C.int(x0), C.int(y0), C.int(x1-x0), C.int(y1-y0))
				}
			}
		default:
			if t.tex == nil || t.w != src.W || t.h != src.H || t.live != src.Live {
				if t.tex != nil {
					C.mr_release(t.tex)
				}
				t.tex = C.mr_texture(r.r, C.int(src.W), C.int(src.H), cbool(!src.Live))
			}
			C.mr_replace(t.tex, C.int(src.W), pix, 0, 0, C.int(src.W), C.int(src.H))
			if !src.Live {
				C.mr_mipmaps(r.r, t.tex)
			}
		}
		if tex == nil {
			t.w, t.h, t.version, t.live = src.W, src.H, src.Version, src.Live
		}
	}
	if tex == nil {
		tex = t.tex
	}
	t.last = r.frame
	sr := im.SrcRect
	if sr.Empty() {
		sr = render.Rect{W: float32(src.W), H: float32(src.H)}
	}
	dst, clip := im.Rect, im.Clip
	at := dst
	tiled := !im.Tile.Empty()
	if tiled {
		at = im.Tile
	}
	r.img = [20]float32{
		dst.X, dst.Y, dst.W, dst.H,
		im.Radii[0], im.Radii[1], im.Radii[2], im.Radii[3],
		clip.Rect.X, clip.Rect.Y, clip.Rect.W, clip.Rect.H,
		im.Opacity, clip.Packed(), sr.W, sr.H,
		at.X, at.Y, at.W, at.H,
	}
	r.image(cur, pipe, tex, src.W, src.H, sr.X, sr.Y, 1, 1, tiled && im.RepeatX, tiled && im.RepeatY, render.ColorMatrix{}, nil)
}

// drawImage draws target t, which holds the window region src (scaled
// to used), into dst masked by radii and clip; through a color matrix
// (saturation, brightness, then colors) and a transform (nil: none).
func (r *Renderer) drawImage(cur target, pipe C.int, tex unsafe.Pointer, tw, th int, dst, src render.Rect, used [2]float32,
	radii render.Radii, clip render.Clip, opacity, sat, bright float32, colors render.ColorMatrix, xf *[9]float32) {
	r.img = [20]float32{
		dst.X, dst.Y, dst.W, dst.H,
		radii[0], radii[1], radii[2], radii[3],
		clip.Rect.X, clip.Rect.Y, clip.Rect.W, clip.Rect.H,
		opacity, clip.Packed(), used[0], used[1],
		src.X, src.Y, src.W, src.H,
	}
	r.image(cur, pipe, tex, tw, th, 0, 0, sat, bright, false, false, colors, xf)
}

// blurred blurs w x h of t (scaled down by ds) into a pooled target,
// whose used size it sets; nil if it can't.
func (r *Renderer) blurred(src unsafe.Pointer, sx, sy, sw, sh int, sigma float32, ds int, mirror bool) *rtarget {
	dw, dh := (sw+ds-1)/ds, (sh+ds-1)/ds
	a, c := r.get(dw, dh), r.get(dw, dh)
	if a == nil || c == nil {
		if a != nil {
			a.busy = false
		}
		if c != nil {
			c.busy = false
		}
		return nil
	}
	C.mr_copy(r.r, src, C.int(sx), C.int(sy), C.int(sw), C.int(sh), a.tex, C.int(dw), C.int(dh))
	if s := C.float(sigma / float32(ds)); s > 0 {
		C.mr_blur(r.r, a.tex, c.tex, C.int(dw), C.int(dh), 1, 0, s, cbool(mirror))
		C.mr_blur(r.r, c.tex, a.tex, C.int(dw), C.int(dh), 0, 1, s, cbool(mirror))
	}
	c.busy = false
	a.uw, a.uh = dw, dh
	return a
}

// downsample is how much a blur of sigma shrinks what it blurs first: the
// result is smooth anyway, and it keeps the kernel short.
func downsample(sigma float32) int {
	ds := 1
	for sigma/float32(ds) > 6 && ds < 8 {
		ds *= 2
	}
	return ds
}

// copy fills t, layer ly's, with what's under it in from.
func (r *Renderer) copy(from, t target, ly *render.Layer) {
	if sx, sy, dx, dy, w, h := ly.From(from.ox, from.oy, from.w, from.h); w > 0 && h > 0 {
		C.mr_copy_at(r.r, from.tex(), C.int(sx), C.int(sy), t.tex(), C.int(dx), C.int(dy), C.int(w), C.int(h))
	}
}

// under fills layer t with what's drawn under it in the targets of stack,
// the last of which it's Behind, and those that one's seen through to.
func (r *Renderer) under(t target, ly *render.Layer, stack []target) {
	i := len(stack) - 1
	for i > 0 && stack[i].ly != nil && stack[i].ly.Through && !stack[i-1].skip {
		i--
	}
	if i == len(stack)-1 {
		r.copy(stack[i], t, ly)
		return
	}
	var between []*render.Layer
	for _, s := range stack[i+1:] {
		between = append(between, s.ly)
	}
	for ; i < len(stack); i++ {
		s := stack[i]
		from, m, ok := render.Sees(between, ly.Rect)
		if len(between) > 0 {
			between = between[1:]
		}
		if from = from.Intersect(render.Rect{X: s.ox, Y: s.oy, W: float32(s.w), H: float32(s.h)}); !ok || from.Empty() {
			continue
		}
		part := render.Layer{Rect: from}
		c := r.get(int(from.W), int(from.H))
		if c == nil {
			return
		}
		at := target{rt: c, w: int(from.W), h: int(from.H), ox: from.X, oy: from.Y}
		r.bind(at, true)
		r.copy(s, at, &part)
		r.bind(t, false)
		r.drawImage(t, C.MR_IMAGE, c.tex, c.w, c.h, from, from, [2]float32{from.W, from.H}, render.Radii{}, render.NoClip, 1, 1, 1, render.ColorMatrix{}, &m)
		c.busy = false
	}
}

// backdrop blurs what cur holds under b and draws it back, masked.
func (r *Renderer) backdrop(cur target, b render.Backdrop) {
	if b.Sigma <= 0 && b.Colors == (render.ColorMatrix{}) || b.Opacity <= 0 {
		return
	}
	e := float32(math.Ceil(float64(3 * b.Sigma)))
	if b.Within {
		e = 0
	}
	x0 := max(float32(math.Floor(float64(b.Rect.X-e))), cur.ox)
	y0 := max(float32(math.Floor(float64(b.Rect.Y-e))), cur.oy)
	x1 := min(float32(math.Ceil(float64(b.Rect.X+b.Rect.W+e))), cur.ox+float32(cur.w))
	y1 := min(float32(math.Ceil(float64(b.Rect.Y+b.Rect.H+e))), cur.oy+float32(cur.h))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	region := render.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	a := r.blurred(cur.tex(), int(region.X-cur.ox), int(region.Y-cur.oy), int(region.W), int(region.H), b.Sigma, downsample(b.Sigma), b.Within)
	if a == nil {
		return
	}
	defer func() { a.busy = false }()
	r.bind(cur, false)
	r.drawImage(cur, C.MR_IMAGE, a.tex, a.w, a.h, b.Rect, region, [2]float32{float32(a.uw), float32(a.uh)}, b.Radii, b.Clip, b.Opacity, 1, 1, b.Colors, nil)
}

// punch clears b's rounded rectangle in the target being drawn into and
// those under it on the stack, so what's behind the window shows through
// all of them; a layer composited through a transform stops it.
func (r *Renderer) punch(stack []target, b render.Backdrop) {
	if r.white == nil {
		r.white = C.mr_texture(r.r, 1, 1, 0)
		px := [4]C.uchar{255, 255, 255, 255}
		C.mr_replace(r.white, 1, &px[0], 0, 0, 1, 1)
	}
	for i := len(stack) - 1; i >= 0; i-- {
		t := stack[i]
		if t.skip {
			break
		}
		r.bind(t, false)
		r.drawImage(t, C.MR_IMAGE_PUNCH, r.white, 1, 1, b.Rect, b.Rect, [2]float32{1, 1}, b.Radii, b.Clip, 1, 1, 1, render.ColorMatrix{}, nil)
		if t.xf {
			break
		}
	}
	r.bind(stack[len(stack)-1], false)
}

// Finish waits for the GPU to finish drawing (for timing frames).
func (r *Renderer) Finish() {
	if r.drawing {
		C.mr_finish(r.r)
	}
}

// Present shows the frame Draw drew.
func (r *Renderer) Present() {
	if r.drawing {
		C.mr_present(r.r)
		r.drawing = false
	}
}

// Draw clears the w x h surface to transparent and draws l.
func (r *Renderer) Draw(l *render.List, w, h int) {
	r.frame++
	r.pace.Begin()
	defer r.trim()
	defer r.dropImages()
	defer r.drop(l.Drop)
	r.drawing = C.mr_begin(r.r, r.layer, C.int(w), C.int(h)) != 0
	if !r.drawing {
		return
	}
	l.Merge()

	q := r.inst[:0] // quads, then shadows, then glyphs
	for _, p := range l.Quads {
		f, b := p.Fill.Premul(p.Opacity), p.Border.Premul(p.Opacity)
		q = append(q, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		q = append(q, p.Radii[0], p.Radii[1], p.Radii[2], p.Radii[3])
		q = append(q, f[:]...)
		q = append(q, b[:]...)
		seg := float32(0)
		if p.Segment {
			seg = 1
		}
		q = append(q, p.BorderWidth, p.Clip.Packed(), seg, float32(p.Fade))
		q = append(q, p.Clip.Rect.X, p.Clip.Rect.Y, p.Clip.Rect.W, p.Clip.Rect.H)
		b2, b3 := p.Border2.Premul(p.Opacity), p.Border3.Premul(p.Opacity)
		q = append(q, b2[:]...)
		q = append(q, b3[:]...)
		conic, fillGrad := float32(0), float32(0)
		if p.BorderConic {
			conic = 1
		}
		if p.FillGrad {
			fillGrad = 1
		}
		f2 := p.Fill2.Premul(p.Opacity)
		q = append(q, float32(p.BorderStops), p.BorderAngle, conic, fillGrad)
		q = append(q, f2[:]...)
	}
	shadows := len(q) * 4
	for _, p := range l.Shadows {
		c := p.Color.Premul(p.Opacity)
		q = append(q, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		q = append(q, c[:]...)
		box := float32(0) // 1: inside the box (inset), -1: outside it
		switch {
		case p.Inset:
			box = 1
		case !p.Box.Empty():
			box = -1
		}
		q = append(q, box, p.Sigma, p.Clip.Packed(), 0)
		q = append(q, p.Clip.Rect.X, p.Clip.Rect.Y, p.Clip.Rect.W, p.Clip.Rect.H)
		q = append(q, p.Box.X, p.Box.Y, p.Box.W, p.Box.H)
		for _, c := range [2]*render.Corners{&p.Corners, &p.BoxCorners} {
			q = append(q, c[0][0], c[0][1], c[1][0], c[1][1], c[2][0], c[2][1], c[3][0], c[3][1])
		}
	}
	glyphs := len(q) * 4
	for _, p := range l.Glyphs {
		c := p.Color.Premul(p.Opacity)
		q = append(q, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		q = append(q, p.UV[:]...)
		q = append(q, c[:]...)
		q = append(q, p.Clip.Rect.X, p.Clip.Rect.Y, p.Clip.Rect.W, p.Clip.Rect.H)
		colored := float32(0)
		if p.Colored {
			colored = 1
		}
		q = append(q, p.Clip.Packed(), colored, 0, 0)
	}
	r.inst = q
	if len(q) > 0 {
		C.mr_upload(r.r, unsafe.Pointer(&q[0]), C.long(len(q)*4))
	}

	subpixel := r.atlasSubpixel
	stack := []target{{w: w, h: h}}
	for _, b := range l.Batches {
		cur := stack[len(stack)-1]
		switch b.Kind {
		case render.KindLayerBegin:
			ly := l.Layers[b.Start]
			lw, lh := int(ly.Rect.W), int(ly.Rect.H)
			var t *rtarget
			if !cur.skip && lw > 0 && lh > 0 && ly.Opacity > 0 {
				t = r.get(lw, lh)
			}
			if t == nil {
				stack = append(stack, target{skip: true})
				continue
			}
			nt := target{rt: t, w: lw, h: lh, ox: ly.Rect.X, oy: ly.Rect.Y, xf: ly.Transform != [6]float32{}, ly: &l.Layers[b.Start]}
			r.bind(nt, true)
			if n := len(stack) - ly.Behind; ly.Behind > 0 && n >= 0 && !stack[n].skip {
				r.under(nt, &ly, stack[:n+1])
			}
			stack = append(stack, nt)
			continue
		case render.KindLayerEnd:
			stack = stack[:len(stack)-1]
			if cur.skip {
				continue
			}
			parent := stack[len(stack)-1]
			ly := l.Layers[b.Start]
			if ly.Filter != nil {
				if t := r.filter(cur, ly.Filter); t != nil {
					cur.rt.busy = false
					cur.rt = t
				}
			}
			if len(ly.Mask) > 0 {
				r.bind(cur, false)
				for _, m := range ly.Mask {
					r.drawSource(cur, m, C.MR_IMAGE_MASK)
				}
			}
			src, used := cur.rt, [2]float32{ly.Rect.W, ly.Rect.H}
			var tmp *rtarget
			if ly.Blur > 0 {
				if tmp = r.blurred(cur.tex(), 0, 0, cur.w, cur.h, ly.Blur, downsample(ly.Blur), ly.Mirror); tmp != nil {
					src = tmp
					used = [2]float32{float32(tmp.uw), float32(tmp.uh)}
				}
			}
			shadow, shadowUsed := cur.rt, used
			if shadowed := ly.Shadow.Color.A > 0; !shadowed {
				shadow = nil
			} else if ly.Shadow.Sigma > 0 {
				if tmp = r.blurred(cur.tex(), 0, 0, cur.w, cur.h, ly.Shadow.Sigma, downsample(ly.Shadow.Sigma), false); tmp != nil {
					shadow, shadowUsed = tmp, [2]float32{float32(tmp.uw), float32(tmp.uh)}
				}
			}
			over := r.behind(parent, &ly)
			r.bind(parent, false)
			clip, xf := render.NoClip, (*[9]float32)(nil)
			if ly.Transform != [6]float32{} {
				x8 := ly.Xform()
				xf = &x8
				if !ly.Clip.Rect.Empty() {
					clip = ly.Clip
				}
			}
			pipe := C.int(C.MR_IMAGE)
			switch {
			case ly.Plus:
				pipe = C.MR_IMAGE_PLUS
			case ly.In:
				pipe = C.MR_IMAGE_MASK
			}
			if shadow != nil {
				at := ly.Rect
				at.X, at.Y = at.X+ly.Shadow.X, at.Y+ly.Shadow.Y
				r.drawImage(parent, pipe, shadow.tex, shadow.w, shadow.h, at, at, shadowUsed, render.Radii{}, clip,
					ly.Opacity, 1, 1, ly.Shadow.Colors(), xf)
			}
			r.over = over
			r.drawImage(parent, pipe, src.tex, src.w, src.h, ly.Rect, ly.Rect, used, render.Radii{}, clip,
				ly.Opacity, ly.Saturation, ly.Brightness, ly.Colors, xf)
			if r.over != nil {
				r.over.rt.busy = false
				r.over = nil
			}
			if tmp != nil {
				tmp.busy = false
			}
			if ly.Keep != 0 {
				r.keep(ly.Keep, cur.rt, ly.Rect)
			} else {
				cur.rt.busy = false
			}
			continue
		case render.KindKept:
			if k, ok := r.kept[l.Kepts[b.Start].ID]; ok && !cur.skip {
				d := l.Kepts[b.Start]
				r.drawImage(cur, C.MR_IMAGE, k.rt.tex, k.rt.w, k.rt.h, d.Rect, d.Rect, [2]float32{k.rect.W, k.rect.H},
					render.Radii{}, d.Clip, d.Opacity, 1, 1, render.ColorMatrix{}, nil)
			}
			continue
		case render.KindBackdrop:
			switch bd := l.Backdrops[b.Start]; {
			case cur.skip:
			case bd.Punch:
				r.punch(stack, bd)
			default:
				r.backdrop(cur, bd)
			}
			continue
		case render.KindImage:
			if !cur.skip {
				r.drawSource(cur, l.Images[b.Start], C.MR_IMAGE)
			}
			continue
		case render.KindCustom:
			// App GL (Painter.Custom) has no GL context to draw with here.
			continue
		}
		if cur.skip {
			continue
		}
		var pipe C.int
		var base, stride int
		switch b.Kind {
		case render.KindQuad:
			pipe, base, stride = C.MR_QUAD, 0, quadStride
		case render.KindShadow:
			pipe, base, stride = C.MR_SHADOW, shadows, shadowStride
		case render.KindGlyph:
			pipe, base, stride = C.MR_GLYPH, glyphs, glyphStride
		default:
			continue
		}
		off := C.long(base + b.Start*stride*16)
		n := C.int(b.End - b.Start)
		if b.Kind != render.KindGlyph || !subpixel {
			C.mr_draw(r.r, pipe, C.int(cur.w), C.int(cur.h), C.float(cur.ox), C.float(cur.oy), off, n)
			continue
		}
		// Subpixel glyphs: a pass per color channel, with that channel's
		// coverage as alpha, then one for the alpha (as gles).
		for ch := C.int(0); ch < 4; ch++ {
			C.mr_draw(r.r, C.MR_GLYPH_R+ch, C.int(cur.w), C.int(cur.h), C.float(cur.ox), C.float(cur.oy), off, n)
		}
	}
}

// ReadPixels reads back a rectangle of the window's surface (top-left
// origin) after Draw, as premultiplied RGBA rows top to bottom. (bufH,
// the surface's height, is for GL's bottom-up rows; Metal's are top
// down.)
func (r *Renderer) ReadPixels(x, y, w, h, bufH int) []byte {
	if w <= 0 || h <= 0 || !r.drawing {
		return nil
	}
	buf := make([]byte, w*h*4)
	C.mr_read(r.r, C.int(x), C.int(y), C.int(w), C.int(h), (*C.uchar)(unsafe.Pointer(&buf[0])))
	return buf
}
