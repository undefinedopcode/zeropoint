package sobek

import (
	"testing"
	"time"
)

// A yield asked for runs between two of a script's instructions, and the
// script goes on where it was; an Interrupt still stops it, and clearing
// one leaves a yield asked for (zeropoint).
func TestYield(t *testing.T) {
	r := New()
	yields := 0
	r.SetYield(func() {
		yields++
		r.Set("seen", r.Get("i")) // where the script had got to
	})
	stop := time.AfterFunc(10*time.Millisecond, r.RequestYield)
	defer stop.Stop()
	v, err := r.RunString(`var i = 0, seen; var t = Date.now(); while (Date.now() - t < 50) i++; [i > 0, typeof seen === "number" && seen > 0 && seen <= i].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "true,true" || yields != 1 {
		t.Errorf("got %s, %d yields", v, yields)
	}

	r.RequestYield()
	r.ClearInterrupt()
	yields = 0
	if _, err := r.RunString(`1`); err != nil || yields != 1 {
		t.Errorf("a yield asked for, the interrupt cleared: %v, %d yields", err, yields)
	}

	r.SetYield(func() { r.Interrupt("stop") })
	r.RequestYield()
	if _, err := r.RunString(`for (;;) {}`); err == nil {
		t.Error("not interrupted")
	}
	r.ClearInterrupt()
}
