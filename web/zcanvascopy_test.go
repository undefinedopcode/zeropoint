package web

import (
	"image"
	"math/rand"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// A canvas's frame, once the window has it, isn't drawn on: what the
// window's drawing is one frame of the script's, whole.
func TestCanvasFramesWhole(t *testing.T) {
	w := newThreadWindow(t, `<body style="margin:0"><canvas id=c width=300 height=200></canvas><script>
var g = document.getElementById("c").getContext("2d"), n = 0;
(function draw() {
  n++;
  g.fillStyle = n % 2 ? "rgb(255,0,0)" : "rgb(0,0,255)";
  for (var y = 0; y < 200; y += 5) g.fillRect(0, y, 300, 5);
  setTimeout(draw, 0);
})();
</script>`)
	seen := map[byte]bool{}
	w.until(t, 5*time.Second, "both colours", func() bool {
		for _, im := range w.l.Images {
			if im.Src.W != 300 {
				continue
			}
			first := im.Src.Pix[0]
			for range 3 { // (a slow window: the script goes on meanwhile)
				for i := 0; i < len(im.Src.Pix); i += 4 {
					if im.Src.Pix[i] != first {
						t.Fatalf("pixel %d is %d, the first %d", i/4, im.Src.Pix[i], first)
					}
				}
				time.Sleep(2 * time.Millisecond)
			}
			seen[first] = true
		}
		return len(seen) == 2
	})
}

func TestFrameCopies(t *testing.T) {
	const w, h = 20, 10
	r := rand.New(rand.NewSource(1))
	pix := make([]byte, 4*w*h)
	var f frameCopies
	var last [2][]byte
	var want [2]string
	for i := range 200 {
		x, y := r.Intn(w), r.Intn(h)
		d := image.Rect(x, y, x+1+r.Intn(w-x), y+1+r.Intn(h-y))
		for yy := d.Min.Y; yy < d.Max.Y; yy++ {
			for xx := d.Min.X; xx < d.Max.X; xx++ {
				pix[4*(yy*w+xx)] = byte(i)
			}
		}
		got := f.copy(pix, w, h, d)
		if string(got) != string(pix) {
			t.Fatalf("%d: the copy differs", i)
		}
		for k := range last { // the two before are as they were
			if last[k] != nil && string(last[k]) != want[k] {
				t.Fatalf("%d: an earlier copy changed", i)
			}
		}
		last[i%2], want[i%2] = got, string(got)
	}
}

// The menu of a page that's busy comes all the same.
func TestMenuOfBusyPage(t *testing.T) {
	w := newThreadWindow(t, `<title>x</title><p>hi`)
	w.until(t, 3*time.Second, "loaded", func() bool { return w.state.Title == "x" })
	hold := make(chan bool)
	w.z.post(func() { <-hold })
	t0 := time.Now()
	el := w.z.ContextMenu(&zp.LightTheme)
	d := time.Since(t0)
	close(hold)
	if el == nil || d > time.Second {
		t.Errorf("menu %v after %v", el != nil, d)
	}
}
