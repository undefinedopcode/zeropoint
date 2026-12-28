package web

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Scripts are told of a font's news with the fonts let go of: telling
// them takes the page's lock, which a paint asking for a font holds.
func TestFontNewsUnlocked(t *testing.T) {
	fs := newFontSet(&needs{}, nil, css.Env{})
	told := 0
	fs.tell = func() {
		if told++; !fs.mu.TryLock() {
			t.Error("told with the fonts held")
			return
		}
		fs.mu.Unlock()
	}
	fs.mu.Lock()
	fs.turn(&webFace{}, faceReady)
	fs.turn(&webFace{}, faceReady)
	fs.unlock()
	if told != 1 {
		t.Errorf("told %d times, not once", told)
	}
	fs.mu.Lock()
	fs.unlock()
	if told != 1 {
		t.Error("told of nothing")
	}
}
