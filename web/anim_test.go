package web

import (
	"os"
	"strings"
	"testing"
)

// testdata/anim's pages write what they find in their <pre id=o>; the
// .txt beside each is what Chrome 159 wrote there (less what we're known
// to do another way): how animations compose, how each property is
// blended halfway, the motion of ::before and ::after, and what goes by
// a scroll or view timeline.
func TestAnimChrome(t *testing.T) {
	for _, name := range []string{"compose", "blend", "pseudo", "scroll"} {
		t.Run(name, func(t *testing.T) {
			page, err := os.ReadFile("testdata/anim/" + name + ".html")
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile("testdata/anim/" + name + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			z := scripted(t, onePage(string(page)), "https://e.com/")
			got := map[string]int{}
			for _, l := range strings.Split(till(t, z, "document.getElementById('o').textContent"), "\n") {
				got[strings.TrimSpace(l)]++
			}
			for _, l := range strings.Split(strings.TrimSpace(string(want)), "\n") {
				if l = strings.TrimSpace(l); got[l] == 0 {
					t.Errorf("Chrome has %q", l)
				} else {
					got[l]--
				}
			}
			if t.Failed() {
				t.Logf("left over: %v", got)
			}
		})
	}
}
