package render

import "testing"

// What a layer sees of a target further out, through the layers between.
func TestSees(t *testing.T) {
	double := &Layer{Transform: [6]float32{2, 0, 0, 2, 10, 0}}
	plain := &Layer{}
	from, m, ok := Sees([]*Layer{double, plain}, Rect{X: 5, Y: 5, W: 10, H: 10})
	if want := (Rect{X: 19, Y: 9, W: 22, H: 22}); !ok || from != want {
		t.Errorf("from %v, %v; want %v (with a pixel round it)", from, ok, want)
	}
	back := Layer{Transform: [6]float32(m[:6])}
	if x, y, _ := back.Apply(20, 10); x != 5 || y != 5 {
		t.Errorf("(20, 10) goes to %v, %v; want 5, 5", x, y)
	}
	if _, _, ok := Sees([]*Layer{{Transform: [6]float32{1, 0, 0, 0, 0, 1}}}, Rect{W: 1, H: 1}); ok {
		t.Error("seen through a flattened layer")
	}
}

// What's copied of a target is what's in it.
func TestFrom(t *testing.T) {
	y := Layer{Rect: Rect{X: 5, Y: 15, W: 20, H: 20}}
	sx, sy, dx, dy, w, h := y.From(10, 10, 12, 100)
	if got, want := [6]int{sx, sy, dx, dy, w, h}, [6]int{0, 5, 5, 0, 12, 20}; got != want {
		t.Errorf("copies %v, want %v", got, want)
	}
}
