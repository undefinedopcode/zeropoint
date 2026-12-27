package web

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Links opened with Ctrl or the middle button are asked for behind the
// page, those with Shift too in front, and a page can say no.
func TestLinksBehind(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://l.test/": `<!doctype html><body style="margin:0">
<a href="/a" style="position:absolute;left:0;top:0;width:100px;height:20px;background:red">a</a>
<a id=no href="/no" style="position:absolute;left:0;top:40px;width:100px;height:20px">no</a>
<script>no.addEventListener('auxclick', function (e) { e.preventDefault(); });</script>`}}, "https://l.test/")
	zupdate(z)
	click := func(y float32, b zp.MouseButton, m zp.Mods) []zp.WebEffect {
		z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 10, Y: y, Mods: m})
		z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 10, Y: y, Button: b, Mods: m})
		z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 10, Y: y, Button: b, Mods: m})
		var out []zp.WebEffect
		for _, e := range zupdate(z).Effects {
			if o, ok := e.(zp.WebOpenRequested); ok {
				out = append(out, o)
			}
		}
		return out
	}
	ask := func(behind bool) []zp.WebEffect {
		return []zp.WebEffect{zp.WebOpenRequested{URL: "https://l.test/a", NewWindow: true, Background: behind}}
	}
	if got := click(10, zp.ButtonLeft, zp.ModCtrl); !slices.Equal(got, ask(true)) {
		t.Errorf("ctrl: %v", got)
	}
	if got := click(10, zp.ButtonMiddle, 0); !slices.Equal(got, ask(true)) {
		t.Errorf("middle: %v", got)
	}
	if got := click(10, zp.ButtonLeft, zp.ModCtrl|zp.ModShift); !slices.Equal(got, ask(false)) {
		t.Errorf("ctrl+shift: %v", got)
	}
	click(10, zp.ButtonRight, 0)
	if z.WaitLoaded(time.Second); eval(t, z, "location.pathname") != "/" {
		t.Error("a right click followed the link")
	}
	if got := click(50, zp.ButtonMiddle, 0); len(got) != 0 {
		t.Errorf("refused: %v", got)
	}
}

// The context menu's items for pictures and links, and the app's own.
func TestMenuItems(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 7, 5)))
	saved := make(chan string, 4)
	done := ""
	z := scripted(t, &site{pages: map[string]string{
		"https://m.test/":      `<!doctype html><body style="margin:0"><a href="/f.zip"><img src="/p.png" width=100 height=50></a>`,
		"https://m.test/p.png": buf.String(), "https://m.test/f.zip": "zip"}}, "https://m.test/", func(o *ZeroOptions) {
		o.Download = func(d *Download) string { saved <- d.URL; return "" }
		o.MenuItems = func(on MenuOn) []MenuItem {
			return []MenuItem{{Label: "Mine", Do: func() { done = on.Link + " " + on.Image }}}
		}
	})
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 10, Y: 10})
	z.doContextMenu(&zp.LightTheme)
	choose := func(id string) {
		t.Helper()
		if !z.menuChosen(zp.Click{ID: z.menuPrefix() + id}) {
			t.Fatalf("%s isn't an item", id)
		}
	}
	choose(menuApp + "0")
	if done != "https://m.test/f.zip https://m.test/p.png" {
		t.Errorf("the app's item: %q", done)
	}
	for id, want := range map[string]string{menuSaveLink: "https://m.test/f.zip", menuSaveImage: "https://m.test/p.png"} {
		choose(id)
		select {
		case got := <-saved:
			if got != want {
				t.Errorf("%s saved %s", id, got)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s saved nothing", id)
		}
	}
	choose(menuOpenImage)
	if e := zupdate(z).Effects; !slices.Contains(e, zp.WebEffect(zp.WebOpenRequested{URL: "https://m.test/p.png", NewWindow: true, Background: true})) {
		t.Errorf("open image: %v", e)
	}
	choose(menuCopyImage)
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		for _, e := range zupdate(z).Effects {
			if c, ok := e.(zp.WebCopied); ok {
				if c.Image == nil || c.Image.Bounds().Dx() != 7 {
					t.Errorf("copied %v", c.Image)
				}
				return
			}
		}
		if time.Now().After(end) {
			t.Fatal("no picture copied")
		}
	}
}
