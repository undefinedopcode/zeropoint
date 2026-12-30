package regexp

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
)

func run(t *testing.T, src, flags string, s *atom.String, start int) string {
	t.Helper()
	p, err := Compile(src, flags)
	if err != nil {
		return "error: " + err.Error()
	}
	m, err := NewMatcher(p).Exec(s, start, p.Sticky)
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprint(m)
}

func TestExec(t *testing.T) {
	wide := atom.FromUTF16(utf16.Encode([]rune("a😀b")))
	for _, c := range []struct {
		src, flags string
		s          *atom.String
		start      int
		want       string
	}{
		{`b(c)?`, "", atom.New("abd"), 0, "[1 2 -1 -1]"},
		{`(?<x>a)(b)(?<y>c)`, "", atom.New("abc"), 0, "[0 3 0 1 1 2 2 3]"},
		{`.b`, "", wide, 0, "[2 4]"},
		{`.b`, "u", wide, 0, "[1 4]"},
		{`b`, "y", atom.New("ab"), 0, "[]"},
		{`b`, "y", atom.New("ab"), 1, "[1 2]"},
		{`ABC`, "i", atom.New("xabc"), 0, "[1 4]"},
		{`^b`, "m", atom.New("a\nb"), 0, "[2 3]"},
		{`a.b`, "s", atom.New("a\nb"), 0, "[0 3]"},
		{`[\q{ab}]`, "v", atom.New("xab"), 0, "[1 3]"},
		{`(`, "", atom.New(""), 0, "error"},
		{`a`, "gg", atom.New(""), 0, "error"},
	} {
		got := run(t, c.src, c.flags, c.s, c.start)
		if len(c.want) > 0 && c.want == "error" {
			if len(got) < 5 || got[:5] != "error" {
				t.Errorf("/%s/%s: got %s, want an error", c.src, c.flags, got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("/%s/%s on %q at %d: got %s, want %s", c.src, c.flags, c.s.String(), c.start, got, c.want)
		}
	}
	p, _ := Compile(`(?<x>a)(b)(?<y>c)`, "")
	names, has := p.GroupNames()
	if fmt.Sprintf("%q %v", names, has) != `["" "x" "" "y"] true` {
		t.Errorf("names %q %v", names, has)
	}
}

func TestStringProperties(t *testing.T) {
	flag := atom.FromUTF16(utf16.Encode([]rune("x🇯🇵y")))
	family := atom.FromUTF16(utf16.Encode([]rune("👨‍👩‍👧")))
	for _, c := range []struct {
		src  string
		s    *atom.String
		want string
	}{
		{`\p{RGI_Emoji_Flag_Sequence}`, flag, "[1 5]"},
		{`^\p{RGI_Emoji}+$`, family, "[0 8]"},
		{`[\p{RGI_Emoji}--\p{RGI_Emoji_ZWJ_Sequence}]`, family, "[0 2]"},
		{`^[\p{Emoji_Keycap_Sequence}a]$`, atom.FromUTF16(utf16.Encode([]rune("#️⃣"))), "[0 3]"},
		{`\P{RGI_Emoji}`, family, "error"},
		{`[^\p{RGI_Emoji}]`, family, "error"},
	} {
		got := run(t, c.src, "v", c.s, 0)
		if c.want == "error" {
			if len(got) < 5 || got[:5] != "error" {
				t.Errorf("/%s/v: got %s, want an error", c.src, got)
			}
		} else if got != c.want {
			t.Errorf("/%s/v: got %s, want %s", c.src, got, c.want)
		}
	}
}

// A sticky match that fails costs no search ahead: split, which tries
// one at each index, was quadratic in the string's length.
func TestStickyAnchored(t *testing.T) {
	s := atom.New(strings.Repeat("y", 1000000) + "${x}")
	p, err := Compile(`\$\{([^ }]*)\}`, "y")
	if err != nil {
		t.Fatal(err)
	}
	m := NewMatcher(p)
	t0 := time.Now()
	for i := 0; i < 2000; i++ {
		if got, _ := m.Exec(s, i, true); got != nil {
			t.Fatalf("matched at %d: %v", i, got)
		}
	}
	if got, _ := m.Exec(s, 1000000, true); len(got) == 0 || got[0] != 1000000 {
		t.Errorf("at the match: %v", got)
	}
	if d := time.Since(t0); d > time.Second {
		t.Errorf("2000 failing sticky matches took %v", d)
	}
}

// Classes that differ only in surrogates are different classes.
func TestSurrogateClasses(t *testing.T) {
	for _, c := range []struct {
		p, s string
		want bool
	}{
		{`[\ud800-\udbff][\udc00-\udfff]$`, "x😀", true},
		{`^x[\uD800-\uDBFF](?=[\uDC00-\uDFFF])`, "x😀", true},
		{`[^\ud800-\udbff][^\udc00-\udfff]$`, "x😀", false},
		{`[-\ud800-\udbff][-\udc00-\udfff-]`, "--", true},
		{`[-\ud800-\udbff][-\udc00-\udfff-]`, "xy", false},
		{`[\udc00-\udfff][\ud800-\udbff]`, "😀", false},
		{`[\ud83d][\ude00]`, "😀", true},
		{`[\ud83c\ud83d][\ude00\ude01]`, "😀", true},
		{`[\ud83c\ud83d][\ude01\ude02]`, "😀", false},
		{`(?:[\u2700-\u27bf]|(?:\ud83c[\udde6-\uddff]){2}|[\ud800-\udbff][\udc00-\udfff])`, "x😀", true},
		{`\[[\ud800-\udbff][\]\udc00-\udfff]`, "[😀", true},
	} {
		p, err := Compile(c.p, "")
		if err != nil {
			t.Fatal(c.p, err)
		}
		m, err := NewMatcher(p).Exec(atom.FromUTF16(utf16.Encode([]rune(c.s))), 0, false)
		if got := m != nil; got != c.want || err != nil {
			t.Errorf("/%s/ on %q: %v, %v", c.p, c.s, got, err)
		}
	}
}

// Patterns with the v flag are as strict as u's outside classes, and the
// errors are V8's.
func TestStrictSets(t *testing.T) {
	for _, c := range []struct{ src, flags, want string }{
		{`\m`, "v", `/\m/v: Invalid escape`},
		{`\-`, "vi", `/\-/iv: Invalid escape`},
		{`]`, "v", `/]/v: Lone quantifier brackets`},
		{`{`, "v", `/{/v: Lone quantifier brackets`},
		{`a{`, "v", `/a{/v: Incomplete quantifier`},
		{`a{`, "u", `/a{/u: Incomplete quantifier`},
		{`(?<a>b)\k`, "v", `/(?<a>b)\k/v: Invalid named reference`},
		{`[a&&[b\-]]x{2}[\q{ab|c}]`, "v", ""},
		{`a{`, "", ""},
	} {
		got := ""
		if _, err := Compile(c.src, c.flags); err != nil {
			got = strings.TrimPrefix(err.Error(), "Invalid regular expression: ")
		}
		if got != c.want {
			t.Errorf("/%s/%s: %q, not %q", c.src, c.flags, got, c.want)
		}
	}
}
