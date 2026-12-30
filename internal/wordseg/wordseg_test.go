package wordseg

import "testing"

// Where the caret stops by words, as recorded from Chrome.
func TestStops(t *testing.T) {
	for _, c := range []struct {
		s           string
		right, left []int
	}{
		{"foo_bar.baz(qux, 1);", []int{7, 8, 11, 12, 15, 16, 18, 20}, []int{18, 17, 15, 12, 11, 8, 7, 0}},
		{"1,000 http://x.y/z", []int{5, 10, 13, 14, 15, 16, 17, 18}, []int{17, 16, 15, 14, 13, 10, 6, 0}},
		{"one two\n\nthree", []int{3, 7, 8, 9, 14}, []int{9, 8, 7, 4, 0}},
		{"  a  ", []int{3, 5}, []int{2, 0}},
	} {
		rs := []rune(c.s)
		check := func(name string, i int, step func([]rune, int) int, want []int) {
			for _, w := range want {
				if i = step(rs, i); i != w {
					t.Errorf("%q %s: at %d, want %d", c.s, name, i, w)
					return
				}
			}
		}
		check("right", 0, Right, c.right)
		check("left", len(rs), Left, c.left)
	}
}

func TestAt(t *testing.T) {
	rs := []rune("one,  don't a.b 3.14 日本語の")
	for i, want := range map[int]string{0: "one", 3: ",", 4: "  ", 8: "don't", 12: "a", 13: ".", 17: "3.14", 22: "日本語", 24: "の"} {
		if s := At(rs, i); string(rs[s.From:s.To]) != want {
			t.Errorf("at %d: %q, want %q", i, string(rs[s.From:s.To]), want)
		}
	}
}
