package icon

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// chartPaths is a stacked area chart's: series of points across w×h, as
// smooth curves (a charting library's), and each area closed down to
// the axis.
func chartPaths(series, points int, w, h float64) (lines, areas [][]Seg) {
	base := make([]float64, points)
	for s := range series {
		ys := make([]float64, points)
		for i := range ys {
			v := (math.Sin(float64(i)*0.13+float64(s))*0.5 + 0.6 + 0.3*math.Sin(float64(i*i%97))) * h / float64(series+1)
			ys[i] = base[i] + v
		}
		var d strings.Builder
		x := func(i int) float64 { return float64(i) / float64(points-1) * w }
		fmt.Fprintf(&d, "M%.2f,%.2f", x(0), h-ys[0])
		for i := 1; i < points; i++ {
			mx := (x(i-1) + x(i)) / 2
			fmt.Fprintf(&d, "C%.2f,%.2f,%.2f,%.2f,%.2f,%.2f", mx, h-ys[i-1], mx, h-ys[i], x(i), h-ys[i])
		}
		line, err := ParsePath(d.String())
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(&d, "L%.2f,%.2f", w, h-base[points-1])
		for i := points - 1; i >= 0; i-- {
			fmt.Fprintf(&d, "L%.2f,%.2f", x(i), h-base[i])
		}
		d.WriteString("Z")
		area, err := ParsePath(d.String())
		if err != nil {
			panic(err)
		}
		lines, areas = append(lines, line), append(areas, area)
		copy(base, ys)
	}
	return lines, areas
}

// A chart's areas and their lines, drawn as an SVG chart is.
func BenchmarkChart(b *testing.B) {
	const w, h = 1250, 340
	lines, areas := chartPaths(8, 288, w, h)
	for _, join := range []Join{JoinMiter, JoinRound} {
		b.Run(fmt.Sprint("join", join), func(b *testing.B) {
			for range b.N {
				c := NewCanvas(w, h)
				for i := range lines {
					c.Fill(areas[i], Identity, false, Paint{Color: RGBA{R: 0.2, G: 0.3, B: 0.8, A: 0.6}})
					c.Stroke(lines[i], Identity, StrokeStyle{Width: 1.5, Join: join}, Paint{Color: RGBA{R: 0.9, A: 1}})
				}
			}
		})
	}
}

// drawChart draws the chart's areas and lines on c (with a clip and a
// layer at half opacity for some, as charts' SVG can have).
func drawChart(c *Canvas, lines, areas [][]Seg, join Join) {
	drawChartStyled(c, lines, areas, StrokeStyle{Width: 1.5, Join: join})
}

func drawChartStyled(c *Canvas, lines, areas [][]Seg, st StrokeStyle) {
	for i := range lines {
		target := c
		if i%3 == 1 {
			c = c.Layer()
		}
		if i%4 == 2 {
			c.PushClip(RectPath(40, 10, 900, 300, 0, 0), Identity, false)
		}
		c.Fill(areas[i], Identity, false, Paint{Color: RGBA{R: 0.2, G: 0.3, B: 0.8, A: 0.6}})
		c.Stroke(lines[i], Identity, st, Paint{Color: RGBA{R: 0.9, A: 1}})
		if i%4 == 2 {
			c.PopClip()
		}
		if c != target {
			target.Draw(c, 0.5)
			c = target
		}
	}
}

// Drawn in a window, a canvas has exactly what it would drawn whole there,
// and nothing elsewhere.
func TestCanvasWindow(t *testing.T) {
	const w, h = 300, 120
	lines, areas := chartPaths(5, 60, w, h)
	for _, st := range []StrokeStyle{{Width: 1.5}, {Width: 7, Join: JoinRound, Cap: CapRound}, {Width: 5, Join: JoinBevel, Cap: CapSquare},
		{Width: 3, Join: JoinMiter, MiterLimit: 10}, {Width: 2, Dashes: []float64{5, 3}, DashOffset: 2}} {
		whole := NewCanvas(w, h)
		drawChartStyled(whole, lines, areas, st)
		all := whole.Bytes()
		for _, win := range [][4]int{{0, 0, w, h}, {100, 0, 130, h}, {37, 41, 200, 77}, {0, 100, w, 300}, {-5, -5, 3, 3}, {250, 0, 250, h}, {150, 60, 152, 62}} {
			c := NewCanvas(w, h)
			c.SetWindow(win[0], win[1], win[2], win[3])
			drawChartStyled(c, lines, areas, st)
			out := make([]byte, 4*w*h)
			c.BytesInto(out)
			inside := 0
			for y := range h {
				for x := range w {
					in := x >= win[0] && x < win[2] && y >= win[1] && y < win[3]
					for k := range 4 {
						i := 4*(y*w+x) + k
						switch {
						case in && out[i] != all[i]:
							t.Fatalf("window %v: at %d,%d: %d, drawn whole %d", win, x, y, out[i], all[i])
						case !in && out[i] != 0:
							t.Fatalf("window %v: at %d,%d outside: %d", win, x, y, out[i])
						}
					}
					if in && all[4*(y*w+x)+3] != 0 {
						inside++
					}
				}
			}
			_ = inside
		}
	}
}

// The chart drawn in a strip a hover's line and dots change.
func BenchmarkChartStrip(b *testing.B) {
	const w, h = 1250, 340
	lines, areas := chartPaths(8, 288, w, h)
	for range b.N {
		c := NewCanvas(w, h)
		c.SetWindow(600, 0, 620, h)
		drawChart(c, lines, areas, JoinMiter)
	}
}
