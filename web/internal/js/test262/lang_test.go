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

const root = "../../sobek/testdata/test262"

// TestES5Language runs the ES5-era tests of test/language (those with
// an es5id) on the fork and the new engine, and compares them by
// directory. Set ZP_TEST262=1 to run it; ZP_TEST262_OUT=dir writes the
// comparison and the new engine's failures there. ZP_TEST262_DIRS=a,b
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
	fork := r.RunAll(forkEngine{}, tests, n)
	nw := r.RunAll(newEngine{}, tests, n)
	fd, nd := ByDir(fork), ByDir(nw)
	var dirs []string
	for d := range fd {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	var b strings.Builder
	var ft, nt Tally
	behind := 0
	fmt.Fprintf(&b, "# ES5-era test262 language tests (es5id): passes, fork vs new\n# fork\tnew\tnew unsupported\tdirectory\n")
	for _, d := range dirs {
		f, x := fd[d], nd[d]
		fmt.Fprintf(&b, "%d\t%d\t%d\t%s\n", f.Pass, x.Pass, x.Unsup, strings.TrimPrefix(d, "test/language/"))
		ft.Pass += f.Pass
		ft.Fail += f.Fail
		nt.Pass += x.Pass
		nt.Fail += x.Fail
		nt.Unsup += x.Unsup
		if x.Pass < f.Pass {
			behind++
		}
	}
	summary := fmt.Sprintf("%d tests: fork %d pass, %d fail; new %d pass, %d fail (%d unsupported); new behind in %d of %d directories",
		len(tests), ft.Pass, ft.Fail, nt.Pass, nt.Fail, nt.Unsup, behind, len(dirs))
	t.Log(summary)
	if out := os.Getenv("ZP_TEST262_OUT"); out != "" {
		os.MkdirAll(out, 0o755)
		os.WriteFile(filepath.Join(out, "compare.txt"), []byte("# "+summary+"\n"+b.String()), 0o644)
		var fails strings.Builder
		for i, res := range nw {
			if !res.Pass && res.Skip == "" {
				mark := ""
				if fork[i].Pass {
					mark = " [fork passes]"
				}
				fmt.Fprintf(&fails, "%s%s\n\t%s\n", res.Path, mark, res.Error)
			}
		}
		os.WriteFile(filepath.Join(out, "new-failures.txt"), []byte(fails.String()), 0o644)
		var ff strings.Builder
		for _, res := range fork {
			if !res.Pass && res.Skip == "" {
				fmt.Fprintf(&ff, "%s\n\t%s\n", res.Path, res.Error)
			}
		}
		os.WriteFile(filepath.Join(out, "fork-failures.txt"), []byte(ff.String()), 0o644)
	}
}
