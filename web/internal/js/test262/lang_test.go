package test262

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

const root = "testdata/test262"

// TestES5Language runs the ES5-era tests of test/language (those with
// an es5id) and counts them by directory. Set ZP_TEST262=1 to run it;
// ZP_TEST262_OUT=dir writes the counts and the failures there. ZP_TEST262_DIRS=a,b
// runs every test in those directories (relative to the test262 root)
// instead, ES5-era or not.
func TestES5Language(t *testing.T) {
	if os.Getenv("ZP_TEST262") == "" {
		t.Skip("set ZP_TEST262=1 to run")
	}
	r := &Runner{Root: root, Timeout: 10 * time.Second}
	var tests []string
	if dirs := os.Getenv("ZP_TEST262_DIRS"); dirs != "" {
		for _, d := range strings.Split(dirs, ",") {
			ts, err := r.Tests(d)
			if err != nil {
				t.Fatal(err)
			}
			tests = append(tests, ts...)
		}
	} else {
		all, err := r.Tests("test/language")
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range all {
			b, err := os.ReadFile(filepath.Join(root, p))
			if err != nil {
				t.Fatal(err)
			}
			if m, err := ReadMeta(string(b)); err == nil && m.ES5ID != "" {
				tests = append(tests, p)
			}
		}
	}
	if f := os.Getenv("ZP_TEST262_FILTER"); f != "" {
		var keep []string
		for _, p := range tests {
			if strings.Contains(p, f) {
				keep = append(keep, p)
			}
		}
		tests = keep
	}
	n := runtime.GOMAXPROCS(0)
	results := r.RunAll(newEngine{}, tests, n)
	by := ByDir(results)
	var dirs []string
	for d := range by {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	var b strings.Builder
	var sum Tally
	b.WriteString("# passes\tfails\tunsupported\tdirectory\n")
	for _, d := range dirs {
		x := by[d]
		fmt.Fprintf(&b, "%d\t%d\t%d\t%s\n", x.Pass, x.Fail, x.Unsup, strings.TrimPrefix(d, "test/language/"))
		sum.Pass += x.Pass
		sum.Fail += x.Fail
		sum.Unsup += x.Unsup
	}
	summary := fmt.Sprintf("%d tests: %d pass, %d fail (%d unsupported)", len(tests), sum.Pass, sum.Fail, sum.Unsup)
	t.Log(summary)
	if out := os.Getenv("ZP_TEST262_OUT"); out != "" {
		os.MkdirAll(out, 0o755)
		os.WriteFile(filepath.Join(out, "dirs.txt"), []byte("# "+summary+"\n"+b.String()), 0o644)
		var fails strings.Builder
		for _, res := range results {
			if !res.Pass && res.Skip == "" {
				fmt.Fprintf(&fails, "%s\n\t%s\n", res.Path, res.Error)
			}
		}
		os.WriteFile(filepath.Join(out, "failures.txt"), []byte(fails.String()), 0o644)
	}
}
