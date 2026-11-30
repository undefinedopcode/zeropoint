package zeropoint

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// TerminalPreview is a live thumbnail of the Terminal showing engine (in
// the same window: hidden is fine, as in a background tab), for a tab
// sidebar or a switcher. It draws the screen as a minimap, the scale
// chosen to fit its box: backgrounds as they are, text as bars in its
// colors, images scaled. It reads what the Terminal already has, so it
// costs no engine work and changes nothing in it; it's empty while no
// Terminal in the window shows the engine.
func TerminalPreview(t *Theme, engine TermEngine) *El {
	e := box(false, nil).Bg(t.Window.Mix(Hex("#000000"), 0.2)).Clip()
	e.termPreview = engine
	return e.widget("terminal-preview")
}

// previewState is a preview's drawing, in the source grid's cells, made
// again when the source changes.
type previewState struct {
	src        *termState
	gen        uint64
	cols, rows int
	quads      []render.Quad // rects in cells
	bg         Color
	margin     Color // the box round the grid: bg, or a full-screen program's
}

func (n *node) paintPreview(l *render.List, c *frameCtx, content, padBox render.Rect, op float32) {
	if c.win == nil {
		return
	}
	src := c.win.termNode(n.el.termPreview)
	if src == nil || src.term == nil {
		return
	}
	ts := src.term
	sc := &ts.screen
	if sc.Rows == 0 || sc.Cols == 0 {
		return
	}
	ps := n.preview
	if ps == nil || ps.src != ts || ps.gen != ts.gen || ps.cols != sc.Cols || ps.rows != sc.Rows {
		ps = previewOf(ts)
		n.preview = ps
	}

	// The grid's shape: its cells', or a typical cell's before the
	// Terminal has drawn.
	cw, ch := ts.cellW, ts.cellH
	if cw <= 0 || ch <= 0 {
		cw, ch = 1, 2
	}
	gw, gh := float32(sc.Cols)*cw, float32(sc.Rows)*ch
	s := min(content.W/gw, content.H/gh)
	if s <= 0 {
		return
	}
	ox := content.X + (content.W-gw*s)/2
	oy := content.Y + (content.H-gh*s)/2
	sx, sy := cw*s, ch*s // one cell, physical px

	r := n.style.Radius
	bw := n.style.BorderWidth
	l.AddQuad(render.Quad{Rect: padBox, Radii: render.Radii{
		max(0, r[0]-bw) * c.scale, max(0, r[1]-bw) * c.scale, max(0, r[2]-bw) * c.scale, max(0, r[3]-bw) * c.scale,
	}, Fill: ps.margin.r(), Opacity: op})
	l.PushClip(render.Clip{Rect: render.Rect{X: ox, Y: oy, W: gw * s, H: gh * s}})
	// Edges on whole pixels, so neighbouring rows' backgrounds meet
	// without seams.
	snap := func(v float32) float32 { return float32(math.Round(float64(v))) }
	for _, q := range ps.quads {
		x0, y0 := snap(ox+q.Rect.X*sx), snap(oy+q.Rect.Y*sy)
		x1, y1 := snap(ox+(q.Rect.X+q.Rect.W)*sx), snap(oy+(q.Rect.Y+q.Rect.H)*sy)
		q.Rect = render.Rect{X: x0, Y: y0, W: max(1, x1-x0), H: max(1, y1-y0)}
		q.Opacity = op
		l.AddQuad(q)
	}
	for _, im := range sc.Images {
		if im.Image == nil {
			continue
		}
		srcTex := im.Image.src.Load()
		if srcTex == nil || ts.cellW <= 0 {
			continue
		}
		k := s * cw / ts.cellW // image px (the Terminal's) to ours
		l.AddImage(render.Image{
			Rect:    render.Rect{X: ox + im.X*k, Y: oy + im.Y*k, W: im.W * k, H: im.H * k},
			Src:     srcTex,
			SrcRect: render.Rect{X: im.SrcX, Y: im.SrcY, W: im.SrcW, H: im.SrcH},
			Opacity: op,
		})
	}
	l.PopClip()
}

// previewOf draws ts's screen as runs: backgrounds that differ from the
// default, and a bar for each run of text in one color (lighter for
// faint text), in cell units.
func previewOf(ts *termState) *previewState {
	sc := &ts.screen
	ps := &previewState{src: ts, gen: ts.gen, cols: sc.Cols, rows: sc.Rows, bg: sc.Bg.WithAlpha(1)}
	ps.margin = ps.bg
	if bg, ok := ts.edgeBg(); ok {
		ps.margin = bg.WithAlpha(1)
	}
	fgOf := func(c *TermCell) Color {
		fg := c.Fg
		if fg.A == 0 {
			fg = sc.Fg
		}
		if c.Attrs&TermFaint != 0 {
			fg = fg.WithAlpha(fg.A * 0.5)
		}
		return fg
	}
	for y := range sc.Rows {
		row := sc.Row(y)
		fy := float32(y)
		// Backgrounds.
		for x := 0; x < sc.Cols; {
			bg := row[x].Bg
			end := x + 1
			for end < sc.Cols && row[end].Bg == bg {
				end++
			}
			if bg.A > 0 && bg != sc.Bg {
				ps.quads = append(ps.quads, render.Quad{Rect: render.Rect{X: float32(x), Y: fy, W: float32(end - x), H: 1}, Fill: bg.r()})
			}
			x = end
		}
		// Text: a bar through the middle of each run, a little short of
		// the cells' height so lines stay apart.
		for x := 0; x < sc.Cols; {
			if !inked(&row[x]) {
				x++
				continue
			}
			fg := fgOf(&row[x])
			end := x + 1
			for end < sc.Cols && inked(&row[end]) && fgOf(&row[end]) == fg {
				end++
			}
			// A single space between words of one color joins them.
			for end+1 < sc.Cols && !inked(&row[end]) && inked(&row[end+1]) && fgOf(&row[end+1]) == fg {
				end += 2
				for end < sc.Cols && inked(&row[end]) && fgOf(&row[end]) == fg {
					end++
				}
			}
			h := float32(0.45)
			if row[x].Attrs&TermBold != 0 {
				h = 0.55
			}
			ps.quads = append(ps.quads, render.Quad{
				Rect: render.Rect{X: float32(x) + 0.1, Y: fy + (1-h)/2, W: float32(end-x) - 0.2, H: h},
				Fill: fg.WithAlpha(fg.A * 0.8).r(),
			})
			x = end
		}
	}
	return ps
}

// inked reports whether a cell shows something.
func inked(c *TermCell) bool {
	t := c.Text
	return t != "" && t != " " && t != " "
}
