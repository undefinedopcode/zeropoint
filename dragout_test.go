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
