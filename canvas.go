package zeropoint

import (
	"math"
	"time"

	"github.com/go-text/typesetting/font"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// Canvas is an element drawn by paint, for what elements don't describe
// well: charts, graphs, editors' gutters, games. paint runs on the UI
// thread every time the window is painted, so it should be quick and only
// read data the app has finished with (capture a snapshot in the closure,
// and show a new Canvas when it changes). It draws in the canvas's content
// box, clipped to its padding box. Give the canvas a size (W and H, or Grow
// in a sized parent); it has none of its own.
func Canvas(paint func(p *Painter)) *El {
	e := box(false, nil)
	e.canvas = paint
	return e.widget("canvas")
}

// Over has paint draw over a text field, as a Canvas's does, its content
// box the one the text's in: something beside the text, in its padding.
func (e *El) Over(paint func(p *Painter)) *El {
	e.canvas = paint
	return e
}

// Painter draws a Canvas. Coordinates are logical pixels from the top
// left of the canvas's content box.
type Painter struct {
	l       *render.List
	c       *frameCtx
	n       *node
	ox, oy  float32 // content box origin, physical pixels
	sc      float32
	op      float32
	w, h    float32 // logical
	fg      Color
	font    string
	size    float32
	animate bool
}

// Size is the canvas's content size.
func (p *Painter) Size() (w, h float32) { return p.w, p.h }

// Scale is the number of physical pixels per logical pixel, for snapping
// to the pixel grid.
func (p *Painter) Scale() float32 { return p.sc }

// Now is the frame's time, for animation (see Animate).
func (p *Painter) Now() time.Time { return p.c.now }

// ReducedMotion says whether the window has reduced motion on
// (Window.SetReducedMotion): animate less, or not at all.
func (p *Painter) ReducedMotion() bool { return p.c.reduced }

// Foreground is the color the canvas inherits for text and lines.
func (p *Painter) Foreground() Color { return p.fg }

// Animate asks for another frame after this one, so paint runs again: call
// it each frame while something moves.
func (p *Painter) Animate() { p.animate = true }

func (p *Painter) rect(x, y, w, h float32) render.Rect {
	return render.Rect{X: p.ox + x*p.sc, Y: p.oy + y*p.sc, W: w * p.sc, H: h * p.sc}
}

// Rect fills a rectangle.
func (p *Painter) Rect(x, y, w, h float32, c Color) {
	p.l.AddQuad(render.Quad{Rect: p.rect(x, y, w, h), Fill: c.r(), Opacity: p.op})
}

// BoxStyle is how Painter.Box draws: a fill, an inside border, and corner
// radii (top left, top right, bottom right, bottom left).
type BoxStyle struct {
	Fill        Color
	Border      Color
	BorderWidth float32
	Radius      [4]float32
}

// Box draws a rounded rectangle with an optional border.
func (p *Painter) Box(x, y, w, h float32, b BoxStyle) {
	p.l.AddQuad(render.Quad{
		Rect: p.rect(x, y, w, h), Radii: scaled(b.Radius, p.sc), Fill: b.Fill.r(),
		Border: b.Border.r(), BorderWidth: b.BorderWidth * p.sc, Opacity: p.op,
	})
}

// Shadow draws a box shadow for a box with corner radius radius.
func (p *Painter) Shadow(x, y, w, h, radius float32, s Shadow) {
	sp := s.Spread
	p.l.AddShadow(render.Shadow{
		Rect:    p.rect(x+s.X-sp, y+s.Y-sp, w+2*sp, h+2*sp),
		Corners: render.Round((radius + sp) * p.sc),
		Color:   s.Color.r(),
		Sigma:   s.Blur * p.sc / 2,
		Opacity: p.op,
	})
}

// Line draws an antialiased line with round caps.
func (p *Painter) Line(x0, y0, x1, y1, width float32, c Color) {
	p.l.AddLine(p.ox+x0*p.sc, p.oy+y0*p.sc, p.ox+x1*p.sc, p.oy+y1*p.sc, width*p.sc, c.r(), p.op)
}

// Polyline draws lines through pts, given as x, y pairs. Where a
// translucent line's segments meet, the joins are drawn twice.
func (p *Painter) Polyline(pts []float32, width float32, c Color) {
	for i := 0; i+3 < len(pts); i += 2 {
		p.Line(pts[i], pts[i+1], pts[i+2], pts[i+3], width, c)
	}
}

// TextStyle is how Painter.Text draws. Zero fields take the canvas's
// inherited font, size and foreground.
type TextStyle struct {
	Color  Color
	Font   string
	Size   float32
	Bold   bool
	Italic bool
}

func (p *Painter) textStyle(st TextStyle) text.Style {
	w := font.WeightNormal
	if st.Bold {
		w = font.WeightBold
	}
	fam, size := st.Font, st.Size
	if fam == "" {
		fam = p.font
	}
	if size == 0 {
		size = p.size
	}
	return text.Style{Family: fam, Weight: w, Italic: st.Italic, Size: size * p.sc}
}

// MeasureText is the size s takes in st: its width and its line height
// times its number of lines.
func (p *Painter) MeasureText(s string, st TextStyle) (w, h float32) {
	b := p.c.text.Shape(s, p.textStyle(st))
	return b.Width / p.sc, b.Height / p.sc
}

// Text draws s with its first line's top at (x, y) ('\n' starts a new
// line; no wrapping), and returns its width.
func (p *Painter) Text(x, y float32, s string, st TextStyle) float32 {
	b := p.c.text.Shape(s, p.textStyle(st))
	c := st.Color
	if c == (Color{}) {
		c = p.fg
	}
	// Whole physical pixels keep glyphs crisp.
	px := float32(math.Round(float64(p.ox + x*p.sc)))
	py := float32(math.Round(float64(p.oy + y*p.sc)))
	p.c.text.Draw(p.l, b, px, py, c.r(), p.op)
	return b.Width / p.sc
}

// Icon draws img size logical pixels square at (x, y), in c.
func (p *Painter) Icon(img *IconImage, x, y, size float32, c Color) {
	n := int(math.Round(float64(size * p.sc)))
	px := float32(math.Round(float64(p.ox + x*p.sc)))
	py := float32(math.Round(float64(p.oy + y*p.sc)))
	ic := img.ic
	p.c.text.DrawMask(p.l, img, px, py, n, n, func() []byte { return icon.Rasterize(ic, n, n) }, c.r(), p.op)
}

// Image draws img stretched over the rectangle x, y, w, h.
func (p *Painter) Image(img *ImageData, x, y, w, h float32) {
	if img == nil {
		return
	}
	src := img.src.Load()
	if src == nil {
		return
	}
	p.l.AddImage(render.Image{Rect: p.rect(x, y, w, h), Src: src, Opacity: p.op})
}

// Clip runs f with drawing clipped to a rectangle with corner radius r.
func (p *Painter) Clip(x, y, w, h, r float32, f func()) {
	p.l.PushClip(render.Clip{Rect: p.rect(x, y, w, h), Radius: r * p.sc})
	defer p.l.PopClip()
	f()
}

// Within runs f with the painter's origin moved to (x, y) and its size
// w×h, clipped to that rectangle: to paint something sized on its own
// (a page's frame) inside the canvas, as if it were a canvas itself.
func (p *Painter) Within(x, y, w, h float32, f func(p *Painter)) {
	ox, oy, pw, ph := p.ox, p.oy, p.w, p.h
	p.Clip(x, y, w, h, 0, func() {
		p.ox, p.oy = ox+x*p.sc, oy+y*p.sc
		p.w, p.h = w, h
		defer func() { p.ox, p.oy, p.w, p.h = ox, oy, pw, ph }()
		f(p)
	})
}

// GLTarget describes where a Custom draw function draws, in physical
// pixels of the bound framebuffer, with GL's bottom-left origin.
type GLTarget struct {
	Framebuffer uint32 // the bound framebuffer object (0: the window's)
	// Viewport is the area asked for (x, y, w, h); it is already set with
	// glViewport. Scissor is the part of it that is visible, already set
	// with glScissor and GL_SCISSOR_TEST enabled.
	Viewport, Scissor [4]int
	Scale             float32 // physical pixels per logical pixel
}

// Custom runs draw in the middle of painting, with the window's OpenGL ES
// 3 context current, to draw an area with the app's own GL: a 3D view, a
// video frame, a shader effect. It's an escape hatch: draw is called on
// the UI thread (it must not block), it may change any GL state (zeropoint
// restores what it uses), and it must draw only through the framebuffer
// and viewport it is given, with premultiplied alpha, which is what the
// rest of the frame blends with. Rounded clips clip it to their bounding
// rectangle. Where the window's drawn with Metal (macOS, unless
// ZP_RENDERER=gl), there's no GL context: draw isn't called.
func (p *Painter) Custom(x, y, w, h float32, draw func(GLTarget)) {
	sc := p.sc
	p.l.AddCustom(p.rect(x, y, w, h), func(t render.CustomTarget) {
		draw(GLTarget{Framebuffer: t.Framebuffer, Viewport: t.Viewport, Scissor: t.Scissor, Scale: sc})
	})
}

// paintCanvas runs n's paint function over content, inside its padding
// box clip.
func (n *node) paintCanvas(l *render.List, c *frameCtx, content, padBox render.Rect, op float32) {
	l.PushClip(render.Clip{Rect: padBox, Radius: max(0, max(n.style.Radius[0], n.style.Radius[1])-n.style.BorderWidth) * c.scale})
	defer l.PopClip()
	p := &Painter{
		l: l, c: c, n: n, ox: content.X, oy: content.Y, sc: c.scale, op: op,
		w: content.W / c.scale, h: content.H / c.scale,
		fg: n.fg.cur, font: n.style.Font, size: n.style.FontSize,
	}
	n.el.canvas(p)
	if p.animate {
		c.wantFrame = true
	}
}

func init() {
	canvasx.Of = func(p any) canvasx.Target {
		pp := p.(*Painter)
		return canvasx.Target{List: pp.l, Text: pp.c.text, X: pp.ox, Y: pp.oy, Scale: pp.sc, Opacity: pp.op}
	}
	canvasx.NewPainter = func(l *render.List, ts *text.System, w, h, scale float32, now time.Time, reduced bool) any {
		return &Painter{l: l, c: &frameCtx{text: ts, scale: scale, now: now, reduced: reduced}, sc: scale, op: 1, w: w, h: h, fg: RGB(0, 0, 0)}
	}
	canvasx.Animated = func(p any) bool { return p.(*Painter).animate }
	canvasx.Zoomed = func(p any, z float32, f func(p any)) {
		pp := p.(*Painter)
		sc, w, h := pp.sc, pp.w, pp.h
		pp.sc, pp.w, pp.h = sc*z, w/z, h/z
		defer func() { pp.sc, pp.w, pp.h = sc, w, h }()
		f(pp)
	}
	canvasx.Rescale = func(p any, x, y, scale float32) {
		pp := p.(*Painter)
		pp.ox, pp.oy, pp.sc = x, y, scale
	}
	canvasx.Source = func(img any) *render.ImageSource {
		if d, ok := img.(*ImageData); ok && d != nil {
			return d.src.Load()
		}
		return nil
	}
}
