package web

import (
	"math"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Chrome 159's scrolling, frame by frame (ms from the first, px): a notch
// of 180px, and five 60ms apart or a little more. When they came isn't
// recorded, but the first did within a frame or so of the first frame.
func TestGlideCurve(t *testing.T) {
	for _, c := range []struct {
		notches int
		frames  [][2]float64
	}{
		{1, [][2]float64{{0, 4}, {18, 15}, {35, 34}, {52, 60}, {69, 90}, {85, 120}, {102, 146}, {118, 165}, {136, 176}, {152, 180}}},
		{5, [][2]float64{{0, 3}, {22, 12}, {44, 29}, {56, 51}, {68, 79}, {89, 114}, {105, 156}, {118, 203}, {139, 255}, {155, 311}, {173, 370}, {185, 427}, {206, 482}, {223, 537}, {239, 590}, {251, 638}, {272, 687}, {289, 736}, {306, 784}, {322, 825}, {339, 858}, {356, 881}, {372, 894}, {389, 899}, {406, 900}}},
	} {
		best, by := math.Inf(1), 0
		for try := range 13 * 7 {
			start, gap := -2*(try%13), 60+try/13
			t0 := time.Unix(1000, 0)
			ms := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
			g, turned, off := &glide{turned: ms(-100)}, 0, 0.0
			for _, f := range c.frames {
				for turned < c.notches && start+turned*gap <= int(f[0]) {
					turned++
					g.send([2]float32{0, float32(180 * turned)}, ms(start+(turned-1)*gap), glideTime)
				}
				at, _, _ := g.when(ms(int(f[0])))
				off = max(off, math.Abs(float64(at[1])-f[1]))
			}
			if off < best {
				best, by = off, start
			}
		}
		t.Logf("%d notches: within %.1fpx (from %dms)", c.notches, best, by)
		if best > 20 {
			t.Errorf("%d notches: %.1fpx from Chrome's", c.notches, best)
		}
	}
}

const wheelPage = `<!doctype html><body style="margin:0"><style>div:hover{color:red}</style>
<div id=top style="height:300px"></div><div id=map style="height:300px"></div>
<div id=box style="height:200px;overflow:auto"><div style="height:900px"></div></div><div id=end style="height:3000px"></div>
<script>var log = [];
map.addEventListener('wheel', e => { log.push('map ' + e.deltaY + ' ' + e.cancelable); e.preventDefault(); });
document.addEventListener('wheel', e => { e.preventDefault(); log.push(e.target.id + ' ' + e.defaultPrevented + ' ' + scrollY); });
for (const t of ['mousemove', 'mouseover', 'scrollend']) document.addEventListener(t, e => log.push(t + ' ' + (e.target.id || 'doc')), true);
box.addEventListener('scroll', () => log.push('box ' + box.scrollTop));</script>`

func turnWheel(z *Zero, dy float32) { z.Scroll(zp.WebScroll{DY: dy, Wheel: true}) }

func wheelLog(t *testing.T, z *Zero) string {
	z.relayout()
	return eval(t, z, `var l = log.join('|'); log = []; l`)
}

func point(z *Zero, x, y float32) {
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y, Time: time.Now()})
}

// rest is the gesture's end, without the wait.
func (z *Zero) rest() {
	z.gestureDue.Store(int64(z.gestureGen))
	z.workGesture()
}

func TestWheelGesture(t *testing.T) {
	z := scripted(t, onePage(wheelPage), "https://e.com/")
	z.relayout()
	point(z, 50, 100)
	wheelLog(t, z)
	// From above the map, the page scrolls on past it; what the listener
	// on the document says is too late to keep it, and nothing passing
	// under the pointer hears of it till it's over.
	turnWheel(z, 120)
	turnWheel(z, 120)
	point(z, 52, 102)
	turnWheel(z, 120)
	if got, want := wheelLog(t, z), "top false 0|top false 120|top false 240"; got != want {
		t.Errorf("scrolling: %s, want %s", got, want)
	}
	if z.scrollY != 360 {
		t.Errorf("scrolled to %v", z.scrollY)
	}
	z.rest()
	if got, want := wheelLog(t, z), "scrollend doc|mouseover map|mousemove map"; got != want {
		t.Errorf("after: %s, want %s", got, want)
	}
	// A gesture that starts over the map is the map's.
	turnWheel(z, 120)
	turnWheel(z, -120)
	if got, want := wheelLog(t, z), "map 120 true|map true 360|map -120 true|map true 360"; got != want {
		t.Errorf("over the map: %s, want %s", got, want)
	}
	// The pointer gone further, it's another's; at the box's end it stays
	// the box's.
	point(z, 50, 350)
	wheelLog(t, z)
	turnWheel(z, 700)
	turnWheel(z, 120)
	got := wheelLog(t, z)
	if !strings.Contains(got, "box 700") || z.scrollY != 360 {
		t.Errorf("over the box: %s, %v", got, z.scrollY)
	}
	z.rest()
	turnWheel(z, 120)
	if z.scrollY != 480 {
		t.Errorf("the next, at its end: %v", z.scrollY)
	}
}

// Shown, a notch takes a while, and the touchpad's let go gliding.
func TestWheelEases(t *testing.T) {
	z := scripted(t, onePage(wheelPage), "https://e.com/")
	z.relayout()
	point(z, 50, 100)
	z.paints = 1
	t0 := time.Unix(1000, 0)
	at := func(ms int) float32 {
		z.frameNow = t0.Add(time.Duration(ms) * time.Millisecond)
		z.stepGlides(z.frameNow)
		return z.scrollY
	}
	at(0)
	turnWheel(z, 120)
	if y := at(100); y < 55 || y > 65 {
		t.Errorf("halfway: %v", y)
	}
	turnWheel(z, 120)
	if y := at(150); y < 100 || y > 200 {
		t.Errorf("turned again: %v", y)
	}
	if y := at(400); y != 240 || len(z.glides) != 0 {
		t.Errorf("at the end: %v, %d", y, len(z.glides))
	}
	z.Scroll(zp.WebScroll{DY: 10})
	z.Scroll(zp.WebScroll{Lift: true, VY: 1000})
	if y := at(400 + 325); y < 440 || y > 470 {
		t.Errorf("let go: %v", y)
	}
	z.Scroll(zp.WebScroll{DY: 1})
	if y, y2 := at(800), at(1500); y != y2 {
		t.Errorf("caught: %v, %v", y, y2)
	}
	z.frameNow = time.Time{}
}

// A script's smooth scrolling takes its time too.
func TestScriptSmoothScroll(t *testing.T) {
	z := scripted(t, onePage(wheelPage), "https://e.com/")
	z.relayout()
	z.paints = 1
	wheelLog(t, z)
	eval(t, z, `scrollTo({top: 400, behavior: 'smooth'}); box.scrollTop = 30; box.scrollTo({top: 500, behavior: 'smooth'})`)
	if got := eval(t, z, `scrollY + ',' + box.scrollTop`); got != "0,30" {
		t.Errorf("at first: %s", got)
	}
	// (as in Chrome, the box is told of its first scroll before the glide ends)
	if got := wheelLog(t, z); strings.Count(got, "scrollend") != 1 {
		t.Errorf("told at first: %s", got)
	}
	z.frameNow = time.Now().Add(time.Second)
	z.stepGlides(z.frameNow)
	z.frameNow = time.Time{}
	if got := eval(t, z, `scrollY + ',' + box.scrollTop`); got != "400,500" {
		t.Errorf("then: %s", got)
	}
	if got := wheelLog(t, z); strings.Count(got, "scrollend") != 2 {
		t.Errorf("told: %s", got)
	}
	eval(t, z, `document.documentElement.style.scrollBehavior = 'smooth'; scrollTo(0, 0)`)
	if z.scrollY != 400 || len(z.glides) != 1 {
		t.Errorf("scroll-behavior: %v, %d", z.scrollY, len(z.glides))
	}
	eval(t, z, `scrollTo({top: 10, behavior: 'instant'})`)
	if z.scrollY != 10 || len(z.glides) != 0 {
		t.Errorf("instant: %v, %d", z.scrollY, len(z.glides))
	}
}

// offsetX and offsetY are in the target's padding box.
func TestMouseOffset(t *testing.T) {
	z := scripted(t, onePage(`<body style="margin:0"><div id=a style="margin:20px 0 0 30px;border:5px solid;width:100px;height:100px"></div>
<script>var at; a.onmousemove = e => at = e.offsetX + ',' + e.offsetY + ' ' + e.clientX + ',' + e.clientY</script>`), "https://e.com/")
	z.relayout()
	point(z, 50, 60)
	if got := eval(t, z, `at`); got != "15,35 50,60" {
		t.Errorf("at %s", got)
	}
}
