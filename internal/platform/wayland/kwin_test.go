//go:build linux

package wayland

import (
	"errors"
	"testing"
)

func TestKWinBlurFromFrame(t *testing.T) {
	for v, want := range map[string]bool{
		"6.8.3": true, "6.8.4": true, "6.8.5": false, "6.8.90": false, "6.9.0": false,
		"6.7.2": true, "7.0.0": false, "6.8.4.1": true, "6.8.5-rc": false,
	} {
		info := "KWin Support Information:\nVersion\n=======\nKWin version: " + v + "\nQt Version: 6.12.1\n"
		if got := kwinBlurFromFrame(info); got != want {
			t.Errorf("%s: %v, want %v", v, got, want)
		}
	}
	if kwinBlurFromFrame("nothing to say") {
		t.Error("no version: from the frame")
	}
}

func TestDecideFromFrame(t *testing.T) {
	asked := 0
	old := func() (string, error) { asked++; return "KWin version: 6.8.4\n", nil }
	if !decideFromFrame("", true, old) || asked != 1 {
		t.Error("old KWin: not from the frame")
	}
	if decideFromFrame("", false, old) || asked != 1 {
		t.Error("not KWin: asked, or from the frame")
	}
	if decideFromFrame("0", true, old) || !decideFromFrame("1", false, old) || asked != 1 {
		t.Error("the environment's say")
	}
	if decideFromFrame("", true, func() (string, error) { return "", errors.New("no bus") }) {
		t.Error("no answer: from the frame")
	}
}
