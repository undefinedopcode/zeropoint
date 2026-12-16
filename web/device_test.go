package web

import (
	"math"
	"testing"
)

func TestDeviceMemory(t *testing.T) {
	for _, c := range []struct {
		gib  float64
		want float64
	}{{27, 32}, {23, 16}, {8, 8}, {5.5, 4}, {0.1, 0.25}, {200, 32}} {
		if got := approxMemory(uint64(c.gib * (1 << 30))); got != c.want {
			t.Errorf("%v GiB: %v, want %v", c.gib, got, c.want)
		}
	}
}

func TestConnection(t *testing.T) {
	nan := math.NaN()
	for _, c := range []struct {
		rtt, kbps float64
		r, d      float64
		et        string
	}{
		{nan, nan, 0, 10, "4g"},
		{212, 1712, 200, 1.7, "4g"},
		{300, 20000, 300, 10, "3g"},
		{80, 600, 75, 0.6, "3g"},
		{1500, nan, 1500, 10, "2g"},
		{9000, 30, 3000, 0.025, "slow-2g"},
	} {
		r, d, et := connection(c.rtt, c.kbps)
		if r != c.r || math.Abs(d-c.d) > 1e-9 || et != c.et {
			t.Errorf("connection(%v, %v) = %v, %v, %s; want %v, %v, %s", c.rtt, c.kbps, r, d, et, c.r, c.d, c.et)
		}
	}
}

func TestSampledHost(t *testing.T) {
	for h, want := range map[string]bool{"example.com": true, "localhost": false, "127.0.0.1": false, "192.168.1.4": false,
		"::1": false, "8.8.8.8": true, "printer.local": false} {
		if sampledHost(h) != want {
			t.Errorf("sampledHost(%q) = %v", h, !want)
		}
	}
}
