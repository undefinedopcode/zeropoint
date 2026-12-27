package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// dropWeb is a page that takes drops on its left half.
type dropWeb struct {
	fakeWeb
	got []WebDrop
}

func (f *dropWeb) Drop(d WebDrop, answer func(bool)) {
	f.got = append(f.got, d)
	ok := d.X < 50
	if d.Phase == WebDropDone { // (where it was last over)
		ok = f.got[len(f.got)-2].X < 50
	}
	answer(ok && d.Phase != WebDropLeave)
}

// answers is the window the drag's answers go to.
type answers struct {
	platform.Window
	got []bool
}

func (a *answers) AnswerDrop(ok bool) { a.got = append(a.got, ok) }

func TestWebDrop(t *testing.T) {
	th := DarkTheme
	run := func(own, in bool) (*dropWeb, *answers, *harness) {
		f := &dropWeb{}
		v := WebView(&th, "web", f).W(Px(100)).H(Px(100))
		if own {
			v.Droppable(DropFiles)
		}
		h := newHarness(t, Row(inside(v, in), Col(Text("no")).ID("no").W(Px(100)).H(Px(100))).Align(Start))
		h.frame()
		h.events()
		a := &answers{Window: h.w.native}
		h.w.native = a
		return f, a, h
	}
	post := func(h *harness) {
		h.w.app.mu.Lock()
		fs := h.w.app.posted
		h.w.app.posted = nil
		h.w.app.mu.Unlock()
		for _, f := range fs {
			f()
		}
	}
	send := func(h *harness, ph platform.DropPhase, x float32, data string) {
		at := h.node("web").abs
		h.w.handle(platform.DropEvent{Phase: ph, Kind: platform.DropFiles, X: at.X/h.w.scale + x, Y: at.Y/h.w.scale + 10, Data: data})
		post(h)
	}
	last := func(a *answers) bool { return len(a.got) > 0 && a.got[len(a.got)-1] }

	f, a, h := run(false, false)
	send(h, platform.DropEnter, 10, "file:///a.txt\r\n")
	if len(f.got) != 1 || f.got[0].X != 10 || len(f.got[0].Files) != 1 || !last(a) || h.w.dropOver != nil {
		t.Fatalf("over: %+v, answered %v, ringed %v", f.got, a.got, h.w.dropOver)
	}
	if send(h, platform.DropMove, 80, ""); last(a) {
		t.Error("the page's no wasn't passed on")
	}
	send(h, platform.DropMove, 150, "")
	if n := len(f.got); n != 3 || f.got[2].Phase != WebDropLeave || last(a) {
		t.Errorf("off it: %+v, answered %v", f.got, a.got)
	}
	send(h, platform.DropMove, 10, "")
	send(h, platform.DropDone, 0, "file:///a%20b.txt\r\n")
	if d := f.got[len(f.got)-1]; d.Phase != WebDropDone || d.Files[0] != "/a b.txt" {
		t.Errorf("dropped: %+v", d)
	}
	if len(h.events()) != 0 {
		t.Error("the app's told of what the page took")
	}

	// A Droppable view: what the page doesn't take is the app's.
	f, a, h = run(true, false)
	if send(h, platform.DropEnter, 80, "file:///a.txt\n"); !last(a) {
		t.Error("the app's kind refused")
	}
	send(h, platform.DropDone, 0, "file:///a.txt\n")
	if d := only[Dropped](h.events()); len(d) != 1 || d[0].ID != "web" || d[0].X != 80 || d[0].Files[0] != "/a.txt" {
		t.Errorf("the app's: %+v", d)
	}
	send(h, platform.DropEnter, 10, "file:///a.txt\n")
	if send(h, platform.DropDone, 0, "file:///a.txt\n"); len(h.events()) != 0 {
		t.Error("the page took it, and so did the app")
	}
	_, _, h = run(false, true)
	send(h, platform.DropEnter, 80, "file:///a.txt\n")
	send(h, platform.DropDone, 0, "file:///a.txt\n")
	if d := only[Dropped](h.events()); len(d) != 1 || d[0].ID != "around" || d[0].X != 85 {
		t.Errorf("what it's in: %+v", d)
	}
}

// inside is v, or (in) v in what takes files.
func inside(v *El, in bool) *El {
	if in {
		return Col(v).ID("around").Padding(5).Droppable(DropFiles)
	}
	return v
}
