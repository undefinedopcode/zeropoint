//go:build ghostty

package ghostty

import "testing"

func TestTitleStrip(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"plain", "plain"},
		{"\x1bkmicro\x1b\\$ ", "$ "},
		{"a\x1bkmicro\x07b", "ab"},
		{"\x1b[1mbold\x1b[0m", "\x1b[1mbold\x1b[0m"},
		{"\x1bktitle\x1b[2Jafter", "\x1b[2Jafter"},                     // ended by another sequence
		{"\x1bktitle\x1bkagain\x1b\\x", "x"},                           // and another title
		{"\x1b]2;\x1bknot a title\x07", "\x1b]2;\x1bknot a title\x07"}, // inside an OSC
		{"\x1bPtmux;\x1b\x1bkx\x1b\x1b\\\x1b\\y", "\x1bPtmux;\x1b\x1bkx\x1b\x1b\\\x1b\\y"},
		{"\x1b7saved\x1b8", "\x1b7saved\x1b8"},
		{"\x1b\x1bkt\x1b\\z", "\x1bz"},
	} {
		// Whole, and split at every byte.
		for cut := 0; cut <= len(c.in); cut++ {
			var f titleStrip
			got := string(f.Filter([]byte(c.in[:cut])))
			got += string(f.Filter([]byte(c.in[cut:])))
			got += string(f.Filter(nil))
			if got != c.want {
				t.Errorf("%q cut at %d: %q, want %q", c.in, cut, got, c.want)
				break
			}
		}
	}
	// A stray ESC k gives up after titleMax bytes.
	var f titleStrip
	long := make([]byte, titleMax+10)
	for i := range long {
		long[i] = 'x'
	}
	if got := f.Filter(append([]byte("\x1bk"), long...)); len(got) != 9 {
		t.Fatalf("after a long title: %d bytes shown", len(got))
	}
}
