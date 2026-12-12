package date

import (
	"math"
	"testing"
)

func TestArithmetic(t *testing.T) {
	for _, tv := range []float64{0, -1, 951782400000, -62198755200000, MaxTime, -MaxTime, 1e12 + 123} {
		y, m, d := YearMonthDate(tv)
		h, mi, s, ms := HourMinSecMs(tv)
		back := MakeDate(MakeDay(float64(y), float64(m), float64(d)), MakeTime(float64(h), float64(mi), float64(s), float64(ms)))
		if back != tv {
			t.Errorf("%v: %d-%d-%d %d:%d:%d.%d makes %v", tv, y, m, d, h, mi, s, ms, back)
		}
	}
	if s := UTCString(MakeDate(MakeDay(-1, 0, 1), 0)); s != "Fri, 01 Jan -0001 00:00:00 GMT" {
		t.Errorf("UTCString: %s", s)
	}
	if !math.IsNaN(MakeDay(1e9, 0, 1)) || !math.IsNaN(TimeClip(MaxTime+1)) {
		t.Error("range")
	}
}
