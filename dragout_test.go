package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// dragSourceNative is a window that can drag out, recording what.
type dragSourceNative struct {
	fakeNative
	started []platform.DragOut
	refuse  bool
}

func (f *dragSourceNative) StartDragOut(d platform.DragOut) bool {
	if f.refuse {
		return false
	}
	f.started = append(f.started, d)
	return true
}

// Dragged past the threshold, a DragOut element starts the system's
// drag with its data (no Drag events, no Click); its end is DraggedOut.
// Short of the threshold it's a click.
func TestDragOut(t *testing.T) {
	h := newHarness(t, Col())
	nat := &dragSourceNative{}
	h.w.native = nat
	h.show(Col(Text("song").ID("song").DragOut(func() DragData { return DragData{Files: []string{"/music/a song.mod"}} }).W(Px(100)).H(Px(40))))
	h.events()
	n := h.node("song")
	h.over(n)
	h.press()
	h.at((n.abs.X+n.abs.W/2)/h.w.scale+2, (n.abs.Y+n.abs.H/2)/h.w.scale) // not far enough
	h.release()
	h.frame()
	evs := h.events()
	if len(nat.started) != 0 || !hasClick(evs, "song") {
		t.Fatalf("a short move: started %v, events %v", nat.started, evs)
	}

	h.over(n)
	h.press()
	h.at((n.abs.X+n.abs.W/2)/h.w.scale+30, (n.abs.Y+n.abs.H/2)/h.w.scale+5)
	if len(nat.started) != 1 || len(nat.started[0].Files) != 1 || nat.started[0].Files[0] != "/music/a song.mod" {
		t.Fatalf("started %v", nat.started)
	}
	h.at((n.abs.X+n.abs.W/2)/h.w.scale+60, (n.abs.Y+n.abs.H/2)/h.w.scale+5) // (the system's now)
	h.w.handle(platform.DragOutEvent{Done: true})
	h.frame()
	evs = h.events()
	if hasClick(evs, "song") || len(nat.started) != 1 {
		t.Fatalf("a drag out clicked or started again: %v", evs)
	}
	var out []DraggedOut
	for _, e := range evs {
		switch e := e.(type) {
		case DraggedOut:
			out = append(out, e)
		case Drag:
			t.Errorf("a Drag event: %v", e)
		}
	}
	if len(out) != 1 || out[0] != (DraggedOut{ID: "song", Done: true}) {
		t.Fatalf("DraggedOut %v", out)
	}
	// Where the windowing system can't, nothing's reported.
	nat.refuse = true
	h.over(n)
	h.press()
	h.at((n.abs.X+n.abs.W/2)/h.w.scale+30, (n.abs.Y+n.abs.H/2)/h.w.scale+5)
	h.release()
	h.w.handle(platform.DragOutEvent{})
	h.frame()
	for _, e := range h.events() {
		if _, ok := e.(DraggedOut); ok {
			t.Fatal("DraggedOut for a drag that didn't start")
		}
	}
}

func hasClick(evs []Event, id string) bool {
	for _, e := range evs {
		if c, ok := e.(Click); ok && c.ID == id {
			return true
		}
	}
	return false
}

// A table's rows drag out what DragOut says for the rows picked, if the
// row's one of them, or the row alone.
func TestTableDragOut(t *testing.T) {
	h := newHarness(t, Col())
	nat := &dragSourceNative{}
	h.w.native = nat
	tb := &Table{ID: "songs", Columns: []Column{{Key: "name", Title: "Name", Width: 200}},
		Keys: []string{"a", "b", "c"}, Selected: map[string]bool{"a": true, "c": true}, Multi: true,
		Cell:    func(r, c int) *El { return Text([]string{"a", "b", "c"}[r]) },
		DragOut: func(keys []string) DragData { return DragData{Files: keys} }}
	h.show(Col(DataTable(&DarkTheme, tb).H(Px(200))))
	drag := func(k string) []string {
		n := h.node("songs\x00row\x00" + k)
		h.over(n)
		h.press()
		h.at((n.abs.X+n.abs.W/2)/h.w.scale+30, (n.abs.Y+n.abs.H/2)/h.w.scale+20)
		h.w.handle(platform.DragOutEvent{})
		h.frame()
		h.events()
		return nat.started[len(nat.started)-1].Files
	}
	if got := drag("c"); len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Errorf("a picked row: %v, want a and c", got)
	}
	if got := drag("b"); len(got) != 1 || got[0] != "b" {
		t.Errorf("a row not picked: %v, want b", got)
	}
}

// dragImageNative can show a drag's picture too.
type dragImageNative struct {
	dragSourceNative
	w, h, hx, hy int
	pix          []byte
}

func (f *dragImageNative) SetDragImage(pix []byte, w, h, hx, hy int, scale float32) {
	f.pix, f.w, f.h, f.hx, f.hy = pix, w, h, hx, hy
}

// A drag out's picture is the element dragged, as the next frame drew
// it, faded, cut to the most a drag shows around the pointer, which is
// where it took it.
func TestDragImage(t *testing.T) {
	h := newHarness(t, Col())
	nat := &dragImageNative{}
	h.w.native = nat
	h.show(Col(Text("song").ID("song").DragOut(func() DragData { return DragData{Text: "a"} }).W(Px(600)).H(Px(40))).Padding(10))
	n := h.node("song")
	h.at(n.abs.X/h.w.scale+20, n.abs.Y/h.w.scale+10)
	h.press()
	h.at(n.abs.X/h.w.scale+50, n.abs.Y/h.w.scale+12)
	if h.w.dragImage == nil {
		t.Fatal("no picture asked for")
	}
	sc := h.w.scale
	var asked [4]int
	h.w.sendDragImage(2000, 1000, sc, func(x, y, w, hh, bufH int) []byte {
		asked = [4]int{x, y, w, hh}
		p := make([]byte, w*hh*4)
		for i := range p {
			p[i] = 255
		}
		return p
	})
	r := n.abs
	if asked[0] != int(r.X) || asked[1] != int(r.Y) || float32(asked[3]) != r.H {
		t.Errorf("read %v of %+v", asked, r)
	}
	if w := float32(asked[2]); w > (dragImageW/2+50)*sc+1 || w >= r.W {
		t.Errorf("not cut to around the pointer: %v wide of %v", w, r.W)
	}
	if nat.w != asked[2] || nat.hx != int(h.w.ptrX*sc)-asked[0] || nat.hy != int(h.w.ptrY*sc)-asked[1] || nat.pix[0] != 200 {
		t.Errorf("given %d×%d at %d,%d, %d", nat.w, nat.h, nat.hx, nat.hy, nat.pix[0])
	}
	if h.w.dragImage != nil {
		t.Error("asked again")
	}
}
