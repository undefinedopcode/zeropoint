package bidi

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/unicode/bidi"
)

// conformance opens one of Unicode's test files, which come with a
// module we use.
func conformance(t *testing.T, name string) *bufio.Scanner {
	t.Helper()
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/go-text/typesetting").Output()
	if err != nil {
		t.Skip("no module cache:", err)
	}
	f, err := os.Open(filepath.Join(strings.TrimSpace(string(dir)), "bidi", "test", name))
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { f.Close() })
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	return s
}

// l1 resets separators and trailing white space to the paragraph's level,
// as the test files' levels are.
func l1(lv []int8, cs []bidi.Class, base int) {
	reset := true
	for i := len(cs) - 1; i >= 0; i-- {
		switch c := cs[i]; {
		case c == bidi.B || c == bidi.S:
			reset = true
			lv[i] = int8(base)
		case c == bidi.WS || isolate(c) || c == bidi.PDI:
			if reset {
				lv[i] = int8(base)
			}
		case removed(c):
		default:
			reset = false
		}
	}
}

// check compares levels ("x": removed) and the order with what's wanted.
func check(lv []int8, want, order []string) bool {
	var kept []int8
	var at []int
	for i, w := range want {
		if w == "x" {
			continue
		}
		if v, _ := strconv.Atoi(w); int(lv[i]) != v {
			return false
		}
		kept, at = append(kept, lv[i]), append(at, i)
	}
	var got []string
	for _, k := range Order(kept) {
		got = append(got, strconv.Itoa(at[k]))
	}
	return len(got) == 0 && len(order) == 0 || reflect.DeepEqual(got, order)
}

func TestBidiCharacter(t *testing.T) {
	s := conformance(t, "BidiCharacterTest.txt")
	n, bad := 0, 0
	for s.Scan() {
		line := s.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, ";")
		var rs []rune
		for _, h := range strings.Fields(f[0]) {
			v, _ := strconv.ParseInt(h, 16, 32)
			rs = append(rs, rune(v))
		}
		base, _ := strconv.Atoi(f[1])
		if base == 2 {
			base = Auto
		}
		lv, got := Levels(rs, base)
		l1(lv, classes(rs), got)
		n++
		if strconv.Itoa(got) != f[2] || !check(lv, strings.Fields(f[3]), strings.Fields(f[4])) {
			if bad++; bad <= 10 {
				t.Errorf("%s: got level %d %v", line, got, lv)
			}
		}
	}
	t.Logf("%d of %d wrong", bad, n)
	if n < 90000 {
		t.Errorf("only %d cases", n)
	}
}

func TestBidiClasses(t *testing.T) {
	s := conformance(t, "BidiTest.txt")
	names := map[string]bidi.Class{"L": bidi.L, "R": bidi.R, "EN": bidi.EN, "ES": bidi.ES, "ET": bidi.ET, "AN": bidi.AN, "CS": bidi.CS,
		"B": bidi.B, "S": bidi.S, "WS": bidi.WS, "ON": bidi.ON, "BN": bidi.BN, "NSM": bidi.NSM, "AL": bidi.AL, "LRO": bidi.LRO,
		"RLO": bidi.RLO, "LRE": bidi.LRE, "RLE": bidi.RLE, "PDF": bidi.PDF, "LRI": bidi.LRI, "RLI": bidi.RLI, "FSI": bidi.FSI, "PDI": bidi.PDI}
	var want, order []string
	n, bad := 0, 0
	for s.Scan() {
		line := s.Text()
		switch {
		case strings.HasPrefix(line, "@Levels:"):
			want = strings.Fields(line[8:])
			continue
		case strings.HasPrefix(line, "@Reorder:"):
			order = strings.Fields(line[9:])
			continue
		case line == "" || line[0] == '#' || line[0] == '@':
			continue
		}
		in, bits, _ := strings.Cut(line, ";")
		var cs []bidi.Class
		for _, c := range strings.Fields(in) {
			cs = append(cs, names[c])
		}
		set, _ := strconv.ParseInt(strings.TrimSpace(bits), 16, 32)
		for k, base := range []int{Auto, 0, 1} {
			if set&(1<<k) == 0 {
				continue
			}
			lv, got := levels(cs, nil, base)
			l1(lv, cs, got)
			n++
			if !check(lv, want, order) {
				if bad++; bad <= 10 {
					t.Errorf("%s, level %d: got %v, want %v", in, base, lv, want)
				}
			}
		}
	}
	t.Logf("%d of %d wrong", bad, n)
	if n < 700000 {
		t.Errorf("only %d cases", n)
	}
}
