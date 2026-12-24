package web

import (
	"fmt"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// paintOnce paints z's page, as a frame does.
func paintOnce(z *Zero) {
	var l render.List
	z.Paint(canvasx.NewPainter(&l, testText, 400, 300, 1, time.Now(), false).(*zp.Painter))
}

func imageSite(n int) *site {
	s := &site{pages: map[string]string{"https://e.com/two": `<!doctype html><img src=0.png><p>two`}}
	var b strings.Builder
	b.WriteString("<!doctype html>")
	for i := range n {
		fmt.Fprintf(&b, "<img src=%d.png>", i)
		s.pages[fmt.Sprintf("https://e.com/%d.png", i)] = pngOfSize(300, 300)
	}
	s.pages["https://e.com/"] = b.String()
	return s
}

// The images of the page before are dropped once the next has loaded,
// those it has too kept.
func TestOldImagesDropped(t *testing.T) {
	z := scripted(t, imageSite(3), "https://e.com/")
	waitUntil(t, func() bool { return z.ImagesPending() == 0 })
	paintOnce(z)
	if n := len(z.images); n != 3 {
		t.Fatalf("%d images", n)
	}
	z.Load("https://e.com/two")
	waitUntil(t, func() bool {
		paintOnce(z)
		z.mu.Lock()
		defer z.mu.Unlock()
		return len(z.images) == 1 && z.images["https://e.com/0.png"] != nil
	})
}

// Images over what's kept let go of the pixels longest unseen; painted
// again, they come back, and a script that reads one has it at once.
func TestImagePixelsLetGo(t *testing.T) {
	z := scripted(t, imageSite(4), "https://e.com/")
	waitUntil(t, func() bool { return z.ImagesPending() == 0 })
	paintOnce(z)
	z.mu.Lock()
	z.imagesMax = 2 * 300 * 300 * 4
	for _, im := range z.images {
		im.used = 1
	}
	z.images["https://e.com/3.png"].used = 1000
	z.frames0 = 1000
	z.imagesTidy = 0
	z.mu.Unlock()
	z.tidyImages()
	held := func() (n int) {
		z.mu.Lock()
		defer z.mu.Unlock()
		for _, im := range z.images {
			if im.data != nil {
				n++
			}
		}
		return n
	}
	if n := held(); n != 1 {
		t.Fatalf("%d kept", n)
	}
	if d := z.painted("https://e.com/0.png", 10, 10); d == nil {
		t.Error("not there for a script")
	}
	z.painting = true
	if d := z.painted("https://e.com/1.png", 10, 10); d != nil {
		t.Error("decoded while painting")
	}
	z.painting = false
	waitUntil(t, func() bool { return held() == 3 })
}

// Images that come to a page that's slow to lay out wait to be laid out
// together; to a quick one, or what a script asks for, they don't.
func TestImagesLaidOutTogether(t *testing.T) {
	z := scripted(t, imageSite(1), "https://e.com/")
	d := z.cur
	due := func(took, ago time.Duration) bool {
		z.laidTook, z.laidAt = took, time.Now().Add(-ago)
		gen, wait := z.imagesDue(d, z.laid.img+1)
		if (gen == z.laid.img) != (wait > 0) {
			t.Errorf("gen %d, wait %v", gen, wait)
		}
		return wait == 0
	}
	if !due(5*time.Millisecond, 0) || due(50*time.Millisecond, 20*time.Millisecond) || !due(50*time.Millisecond, 200*time.Millisecond) || !due(time.Second, 401*time.Millisecond) {
		t.Error("due wrongly")
	}
	// A layout done for something else has those that came in it.
	z.laidTook, z.laidAt = time.Second, time.Now()
	z.mu.Lock()
	z.imgGen++
	z.mu.Unlock()
	eval(t, z, `document.body.append("x"); document.body.offsetHeight`)
	if z.laid.img != z.imgGen || z.viewed.img != z.imgGen {
		t.Errorf("laid out with %d of %d", z.laid.img, z.imgGen)
	}
}
