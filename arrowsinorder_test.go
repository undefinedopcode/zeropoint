package zeropoint

import (
	"strconv"
	"strings"
	"testing"
)

// The arrows in a page's text fields (Typesetting.InOrder), as recorded
// from Chrome: the direction, the text, then where the caret was and is
// after each of three presses.
func TestArrowsInOrder(t *testing.T) {
	for _, line := range strings.Split(`ltr אבג דה: 0ArrowRight,1,2,3
ltr אבג דה: 0ArrowLeft,0,0,0
ltr אבג דה: 6ArrowLeft,5,4,3
ltr אבג דה: 0C-ArrowLeft,0,0,0
ltr אבג דה: 0S-ArrowLeft,0,0,0
ltr abאבcd: 0ArrowRight,1,2,3
ltr abאבcd: 0ArrowLeft,0,0,0
ltr abאבcd: 6ArrowLeft,5,4,3
ltr abאבcd: 0C-ArrowLeft,0,0,0
ltr abאבcd: 0S-ArrowLeft,0,0,0
rtl אבג דה: 0ArrowRight,0,0,0
rtl אבג דה: 0ArrowLeft,1,2,3
rtl אבג דה: 6ArrowLeft,6,6,6
rtl אבג דה: 0C-ArrowLeft,3,6,6
rtl אבג דה: 0S-ArrowLeft,0-1f,0-2f,0-3f
rtl abאבcd: 0ArrowRight,0,0,0
rtl abאבcd: 0ArrowLeft,1,2,3
rtl abאבcd: 6ArrowLeft,6,6,6
rtl abאבcd: 0C-ArrowLeft,6,6,6
rtl abאבcd: 0S-ArrowLeft,0-1f,0-2f,0-3f`, "\n") {
		dir, rest, _ := strings.Cut(line, " ")
		val, seq, _ := strings.Cut(rest, ": ")
		at := strings.Split(seq, ",")
		i := strings.IndexFunc(at[0], func(r rune) bool { return r > '9' })
		from, _ := strconv.Atoi(at[0][:i])
		first := at[0][i:]
		name, _, _ := strings.Cut(first, ",")
		var mods Mods
		if s, ok := strings.CutPrefix(name, "C-"); ok {
			name, mods = s, ModCtrl
		} else if s, ok := strings.CutPrefix(name, "S-"); ok {
			name, mods = s, ModShift
		}
		key := map[string]Key{"ArrowLeft": KeyLeft, "ArrowRight": KeyRight}[name]
		if key == 0 || len(at) != 4 {
			t.Fatalf("%q isn't a recording", line)
		}
		e := &textEdit{}
		e.set(val)
		set := fakeSet(new(int))
		set.InOrder, set.RTL = true, dir == "rtl"
		e.laid.use(set, nil, 1)
		e.moveTo(from, false)
		for n, want := range at[1:] {
			w, _, _ := strings.Cut(want, "-")
			if _, end, ok := strings.Cut(want, "-"); ok {
				w = strings.TrimRight(end, "fb")
			}
			e.key(key, "", mods)
			if got := strconv.Itoa(e.caret); got != w {
				t.Errorf("%s: press %d: at %s, want %s", line, n+1, got, w)
			}
		}
	}
}

