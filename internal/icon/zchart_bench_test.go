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
