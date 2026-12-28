package style

import "testing"

func TestObjectViewBox(t *testing.T) {
	doc, _ := styled(t, `<style>#a { object-view-box: inset(50px 0 0 10px) } #b { object-view-box: xywh(25px 50px 25% 50px) }
#c { object-view-box: rect(50% 100% auto 50%) } #d { object-view-box: inset(60%) } #e { object-view-box: inset(5px); object-view-box: none }</style>
<img id=a><img id=b><img id=c><img id=d><img id=e><p id=f>`, testEnv)
	for id, want := range map[string][5]float32{
		"#a": {10, 50, 90, 150, 1}, "#b": {25, 50, 25, 50, 1}, "#c": {50, 100, 50, 100, 1},
		"#d": {0, 0, 100, 200, 0}, "#e": {0, 0, 100, 200, 0}, "#f": {0, 0, 100, 200, 0},
	} {
		x, y, w, h, ok := sel(t, doc, id).ViewBox(100, 200)
		got := [5]float32{x, y, w, h, 0}
		if ok {
			got[4] = 1
		}
		if got != want {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
	}
}
