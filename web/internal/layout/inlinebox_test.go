package layout

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func drawnList(t *testing.T, src string) *render.List {
	t.Helper()
	pg, _ := lay(t, src, 300)
	var l render.List
	pg.Paint(canvasx.NewPainter(&l, sys, 300, 400, 1, time.Time{}, false).(*zp.Painter), 0, nil)
	return &l
}

// An inline box on several lines has its shadow, corners and background as
// if it were on one, cut where the lines are.
func TestInlineBoxCut(t *testing.T) {
	l := drawnList(t, `<body style="margin:0;font:16px/40px Arial"><span style="box-shadow:3px 3px red;border-radius:9px;background:linear-gradient(90deg,red,blue)">some words which go on over more than one line of it all here</span>`)
	if len(l.Shadows) != 2 {
		t.Fatalf("%d shadows", len(l.Shadows))
	}
	a, b := l.Shadows[0], l.Shadows[1]
	if abs(a.Rect.W-b.Rect.W) > 0.1 || a.Rect.W < 300 || a.Rect.X != 3 || b.Rect.X >= 0 {
		t.Errorf("shadows of %v and %v", a.Rect, b.Rect)
	}
	if a.Clip.Rect.X+a.Clip.Rect.W >= a.Rect.X+a.Rect.W || b.Clip.Rect.X < 0 {
		t.Errorf("shadows seen in %v and %v", a.Clip.Rect, b.Clip.Rect)
	}
	if n := len(l.Images); n != 2 || abs(l.Images[0].Tile.W-l.Images[1].Tile.W) > 0.1 {
		t.Errorf("%d backgrounds: %+v", n, l.Images)
	}
}

// overflow: hidden rounds what's in a box at the corners that are round.
func TestClipSomeCorners(t *testing.T) {
	l := drawnList(t, `<body style="margin:0"><div style="width:100px;height:80px;overflow:hidden;border-radius:12px 12px 0 0"><p style="margin:0;height:80px;background:#123456">`)
	c := style.RGB8(0x12, 0x34, 0x56)
	for _, q := range l.Quads {
		if q.Fill.R == c.R && q.Fill.B == c.B {
			if q.Clip.Radius != 12 || q.Clip.Square != 0b1100 {
				t.Errorf("clipped to %+v", q.Clip)
			}
			return
		}
	}
	t.Error("not drawn")
}

// A shadow's corners grow with it, small ones less, square ones not at all.
func TestShadowCorners(t *testing.T) {
	c := corners{{0, 0}, {5, 5}, {20, 20}, {25, 25}}
	got := c.outset(10, 100, 100)
	if got[0] != [2]float32{} || got[1][0] <= 5 || got[1][0] >= 15 || got[2] != [2]float32{30, 30} || got[3] != [2]float32{35, 35} {
		t.Errorf("out: %v", got)
	}
	if got := c.outset(-10, 100, 100); got != (corners{{}, {}, {10, 10}, {15, 15}}) {
		t.Errorf("in: %v", got)
	}
}
