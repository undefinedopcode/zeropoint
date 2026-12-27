package web

import (
	"os"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// An element that was never in the document plays on, and one taken out
// of it stops.
func TestAudioDetached(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.com/": `<audio id=b src=a.wav></audio><script>
var log = [], a = new Audio("a.wav"); B = document.getElementById("b"); a.play(); B.play();</script>`, "https://e.com/a.wav": string(silentWAV(60))}}
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) { o.AutoplayPolicy = AutoplayAllowed })
	waitJS(t, z, "a.currentTime > 0.6 && B.currentTime > 0.6")
	eval(t, z, "B.remove(); 1")
	waitJS(t, z, "B.paused")
	if eval(t, z, "a.paused") != "false" {
		t.Error("the one never in the document stopped")
	}
}

func TestPictureInPicture(t *testing.T) {
	webm, err := os.ReadFile("internal/media/testdata/clip-vp8.webm")
	if err != nil {
		t.Fatal(err)
	}
	var pips []*PiP
	s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><title>Films</title><body style="margin:0"><video id=v src=v.webm muted loop style="width:200px;height:100px"></video><script>
var log = [], win; ["enterpictureinpicture", "leavepictureinpicture", "pause"].forEach(function (n) { v.addEventListener(n, function (e) { log.push(n + (e.pictureInPictureWindow ? e.pictureInPictureWindow.width > 0 : "")) }) });
function ask() { v.requestPictureInPicture().then(function (w) { win = w; w.onresize = function () { log.push(w.width + "x" + w.height) } }, function (e) { log.push(e.name) }) }
v.play();</script>`, "https://e.com/v.webm": string(webm)}}
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) {
		o.AutoplayPolicy = AutoplayAllowed
		o.PictureInPicture = func(p *PiP) { pips = append(pips, p) }
	})
	waitJS(t, z, "v.currentTime > 0")
	want := func(what, w string) {
		t.Helper()
		if got := eval(t, z, "var s = log.join(); log = []; s"); got != w {
			t.Errorf("%s: %s, not %s", what, got, w)
		}
	}
	eval(t, z, "ask(); 1")
	waitJS(t, z, "log.length > 0")
	want("without a press", "NotAllowedError")

	z.userActivated()
	eval(t, z, "ask(); 1")
	waitJS(t, z, "!!win")
	want("in", "enterpictureinpicturetrue")
	if len(pips) != 1 {
		t.Fatalf("%d windows", len(pips))
	}
	p := pips[0]
	if eval(t, z, `(document.pictureInPictureElement === v) + " " + v.matches(":picture-in-picture")`) != "true true" {
		t.Error("the document doesn't say so")
	}
	if st := p.State(); st.Paused || st.Title+" "+st.Host != "Films e.com" || p.Picture() == nil {
		t.Errorf("shows %+v", st)
	}
	// Out of sight, its pictures go on.
	z.SetVisible(false)
	w, h, _ := p.Picture().Pixels()
	first := p.seq
	for end := time.Now().Add(3 * time.Second); p.seq == first && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		p.Picture()
	}
	if p.seq == first || w == 0 || h == 0 {
		t.Errorf("the pictures stopped (%dx%d)", w, h)
	}
	z.SetVisible(true)
	p.Resized(300, 150)
	waitJS(t, z, "log.length > 0")
	want("resized", "300x150")
	p.Leave(true)
	waitJS(t, z, "log.length > 1 && v.paused")
	want("closed", "leavepictureinpicturefalse,pause")
	select {
	case <-p.Done():
	default:
		t.Error("not over")
	}

	// From the menu; the page going ends it.
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 50, Y: 50})
	if z.doContextMenu(&zp.LightTheme); z.menuVideo == nil {
		t.Fatal("nothing in the menu")
	}
	z.menuChosen(zp.Click{ID: z.menuPrefix() + menuPiP})
	if len(pips) != 2 {
		t.Fatal("the menu's didn't open")
	}
	z.LoadHTML("<p>x", "https://e.com/2")
	z.WaitLoaded(2 * time.Second)
	z.Settle(testText, 800, 600, 200*time.Millisecond)
	select {
	case <-pips[1].Done():
	case <-time.After(time.Second):
		t.Error("it's outlived its page")
	}
}
