package zeropoint

import (
	"testing"
	"time"
)

func drags(evs []Event, id string) []Drag {
	var out []Drag
	for _, e := range evs {
		if d, ok := e.(Drag); ok && d.ID == id {
			out = append(out, d)
		}
	}
	return out
}

func lastDrag(t *testing.T, evs []Event, id string) Drag {
	t.Helper()
	d := drags(evs, id)
	if len(d) == 0 {
		t.Fatalf("no Drag for %q in %v", id, evs)
	}
	return d[len(d)-1]
}

// A Draggable near its Scroll's edge scrolls it, and DX/DY follow the
// content; Escape cancels; DragStep steps.
func TestDragScrolls(t *testing.T) {
	rows := Col().Gap(0)
	for i := range 40 {
		row := Row(Text("row")).H(Px(40)).W(Pct(100))
		if i == 2 {
			row.ID("block").Draggable()
		}
		rows.Kids(row)
	}
	h := newHarness(t, Col())
	h.show(Col(Scroll(rows).ID("list").H(Px(300))).W(Px(400)))
	h.events()
	n, list := h.node("block"), h.node("list")
	h.over(n)
	h.press()
	y0 := n.abs.Y + n.abs.H/2
	h.at(200, y0+20)
	h.frame()
	if d := lastDrag(t, h.events(), "block"); d.DY != 20 || d.Phase != DragMove {
		t.Fatalf("moved 20: %+v", d)
	}
	// Into the bottom edge: it scrolls, and DY grows with it.
	bottom := (list.abs.Y + list.viewH) / h.w.scale
	h.at(200, bottom-5)
	for range 5 {
		h.now = h.now.Add(time.Second)
		h.paint()
	}
	scrolled := list.sy.to
	evs := h.events()
	d := lastDrag(t, evs, "block")
	if scrolled <= 0 || d.DY != bottom-5-y0+scrolled {
		t.Fatalf("scrolled %v, DY %v (pointer moved %v)", scrolled, d.DY, bottom-5-y0)
	}
	// Away from the edge it stops.
	h.at(200, y0)
	h.paint()
	h.now = h.now.Add(time.Second)
	h.paint()
	if list.sy.to != scrolled {
		t.Fatal("still scrolling away from the edge")
	}
	// Escape: cancelled, and no click.
	h.key(KeyEscape, "", 0)
	evs = h.events()
	if d := lastDrag(t, evs, "block"); d.Phase != DragEnd || !d.Cancelled {
		t.Fatalf("Escape: %+v", d)
	}
	h.release()
	h.frame()
	evs = h.events()
	if len(drags(evs, "block")) != 0 || hasClick(evs, "block") {
		t.Fatalf("after a cancel: %v", evs)
	}

	// Steps.
	h.show(Col(Row(Text("cell")).ID("cell").Draggable().DragStep(10, 25).W(Px(100)).H(Px(40))))
	h.events()
	c := h.node("cell")
	h.over(c)
	h.press()
	h.at((c.abs.X+c.abs.W/2)+14, (c.abs.Y+c.abs.H/2)+13)
	h.release()
	h.frame()
	if d := lastDrag(t, h.events(), "cell"); d.DX != 10 || d.DY != 25 || d.Phase != DragEnd || d.Cancelled {
		t.Fatalf("stepped: %+v", d)
	}
}

// A DragItem carried onto a DropTarget: DragOver as it passes, ItemDropped
// when let go, its picture under the pointer meanwhile.
func TestDragItem(t *testing.T) {
	view := func() *El {
		return Row(
			Col(Row(Text("Write report")).ID("task:1").DragItem("task", "1").W(Px(150)).H(Px(30)).Bg(RGB(200, 0, 0))).W(Px(200)),
			Col().ID("day").DropTarget("task").W(Px(300)).H(Px(400)),
			Col().ID("other").DropTarget("note").W(Px(200)).H(Px(400)),
		)
	}
	h := newHarness(t, Col())
	h.show(view())
	h.events()
	src, day, other := h.node("task:1"), h.node("day"), h.node("other")
	h.over(src)
	h.press()
	h.at(src.abs.X+src.abs.W/2+30, src.abs.Y+src.abs.H/2)
	h.frame()
	// Its picture: the source's red, drawn again under the pointer.
	reds := 0
	for _, q := range h.w.list.Quads {
		if q.Fill.R > 0.7 && q.Fill.G < 0.1 && q.Fill.B < 0.1 && q.Rect.W == src.abs.W {
			reds++
			if reds == 2 && q.Rect.X != src.abs.X+30 {
				t.Errorf("the picture's at %v, want %v", q.Rect.X, src.abs.X+30)
			}
		}
	}
	if reds != 2 {
		t.Errorf("%d red boxes, want the item and its picture", reds)
	}
	h.events()
	// Over the day: told where.
	h.at(day.abs.X+50, day.abs.Y+120)
	h.frame()
	var over []DragOver
	for _, e := range h.events() {
		if o, ok := e.(DragOver); ok {
			over = append(over, o)
		}
	}
	if len(over) != 1 || over[0] != (DragOver{ID: "day", Kind: "task", Data: "1", X: 50, Y: 120, Over: true}) || h.w.dropOver != day {
		t.Fatalf("over %+v", over)
	}
	// Over something that takes other kinds: the day hears it's gone.
	h.at(other.abs.X+50, other.abs.Y+50)
	h.frame()
	over = over[:0]
	for _, e := range h.events() {
		if o, ok := e.(DragOver); ok {
			over = append(over, o)
		}
	}
	if len(over) != 1 || over[0].ID != "day" || over[0].Over || h.w.dropOver != nil {
		t.Fatalf("left %+v", over)
	}
	// Dropped on the day.
	h.at(day.abs.X+80, day.abs.Y+200)
	h.release()
	h.frame()
	evs := h.events()
	var dropped []ItemDropped
	for _, e := range evs {
		if d, ok := e.(ItemDropped); ok {
			dropped = append(dropped, d)
		}
	}
	if len(dropped) != 1 || dropped[0] != (ItemDropped{ID: "day", Source: "task:1", Kind: "task", Data: "1", X: 80, Y: 200}) {
		t.Fatalf("dropped %+v", dropped)
	}
	if d := lastDrag(t, evs, "task:1"); d.Phase != DragEnd || d.Target != "day" || hasClick(evs, "task:1") {
		t.Fatalf("end %+v", d)
	}
	if h.w.dropOver != nil {
		t.Fatal("still ringed")
	}
	// Let go over nothing: no drop; Escape over a target: told it's gone.
	h.over(src)
	h.press()
	h.at(day.abs.X+10, day.abs.Y+10)
	h.frame()
	h.events()
	h.key(KeyEscape, "", 0)
	evs = h.events()
	gone := false
	for _, e := range evs {
		switch e := e.(type) {
		case DragOver:
			gone = e.ID == "day" && !e.Over
		case ItemDropped:
			t.Fatal("dropped on Escape")
		}
	}
	if d := lastDrag(t, evs, "task:1"); !gone || !d.Cancelled || d.Target != "" {
		t.Fatalf("Escape: gone %v, %+v", gone, d)
	}
	h.release()
	h.frame()
}

// A Draggable outside any Scroll doesn't scroll one it's dragged over.
func TestDragNoScroll(t *testing.T) {
	rows := Col()
	for range 40 {
		rows.Kids(Row(Text("row")).H(Px(40)))
	}
	h := newHarness(t, Col())
	h.show(Row(Col().ID("divider").Draggable().W(Px(8)).H(Px(300)), Scroll(rows).ID("list").W(Px(300)).H(Px(300))))
	h.events()
	d, list := h.node("divider"), h.node("list")
	h.over(d)
	h.press()
	h.at(list.abs.X+100, list.abs.Y+list.viewH-5)
	for range 4 {
		h.now = h.now.Add(time.Second)
		h.paint()
	}
	if list.sy.to != 0 {
		t.Fatal("a divider's drag scrolled the list")
	}
	h.release()
	h.frame()
}

// A DragItem near the edge of the Scroll it's over scrolls it; DragOver's
// Y is in the target's content.
func TestDragItemScrolls(t *testing.T) {
	h := newHarness(t, Col())
	h.show(Row(
		Row(Text("x")).ID("item").DragItem("task", "1").W(Px(100)).H(Px(30)),
		Scroll(Col().ID("cal").DropTarget("task").H(Px(2000)).W(Pct(100))).ID("view").W(Px(300)).H(Px(300)),
	))
	h.events()
	item, view := h.node("item"), h.node("view")
	h.over(item)
	h.press()
	h.at(view.abs.X+50, view.abs.Y+view.viewH-4)
	for range 5 {
		h.now = h.now.Add(time.Second)
		h.paint()
	}
	if view.sy.to <= 0 {
		t.Fatal("didn't scroll")
	}
	var last DragOver
	for _, e := range h.events() {
		if o, ok := e.(DragOver); ok {
			last = o
		}
	}
	if want := view.viewH - 4 + view.sy.to; last.ID != "cal" || abs32(last.Y-want) > 1 { // (laid out on whole pixels)
		t.Fatalf("over %+v, want Y %v", last, want)
	}
	h.release()
	h.frame()
}
