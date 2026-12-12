package sobek

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// (zeropoint) A record of each test262 file's outcome, written as the
// baseline a new engine is held to: ZP_TC39_BASELINE=dir go test -run
// TestTC39 . writes dir/dirs.txt (pass, fail and skip counts for each
// directory) and dir/failures.txt (each failing file).

var (
	tc39Baseline = os.Getenv("ZP_TC39_BASELINE")
	tc39Mu       sync.Mutex
	tc39Results  = map[string]byte{} // file: 'p', 'f' or 's'
)

// recordTC39 notes how the test of file name ends.
func recordTC39(name string, t testing.TB) {
	if tc39Baseline == "" {
		return
	}
	t.Cleanup(func() {
		r := byte('p')
		switch {
		case t.Skipped():
			r = 's'
		case t.Failed():
			r = 'f'
		}
		tc39Mu.Lock()
		tc39Results[name] = r
		tc39Mu.Unlock()
	})
}

// writeTC39Baseline writes the outcomes recorded so far.
func writeTC39Baseline(t *testing.T, base string) {
	if tc39Baseline == "" {
		return
	}
	tc39Mu.Lock()
	defer tc39Mu.Unlock()
	rev := "unknown"
	if out, err := exec.Command("git", "-C", base, "rev-parse", "HEAD").Output(); err == nil {
		rev = strings.TrimSpace(string(out))
	}
	type count struct{ p, f, s int }
	dirs := map[string]*count{}
	var fails []string
	var total count
	for name, r := range tc39Results {
		d := path.Dir(name)
		c := dirs[d]
		if c == nil {
			c = &count{}
			dirs[d] = c
		}
		switch r {
		case 'p':
			c.p++
			total.p++
		case 'f':
			c.f++
			total.f++
			fails = append(fails, name)
		default:
			c.s++
			total.s++
		}
	}
	keys := make([]string, 0, len(dirs))
	for d := range dirs {
		keys = append(keys, d)
	}
	slices.Sort(keys)
	slices.Sort(fails)

	var b strings.Builder
	fmt.Fprintf(&b, "# test262 %s on the fork: pass fail skip directory\n", rev)
	fmt.Fprintf(&b, "# total: %d pass, %d fail, %d skip\n", total.p, total.f, total.s)
	for _, d := range keys {
		c := dirs[d]
		fmt.Fprintf(&b, "%d\t%d\t%d\t%s\n", c.p, c.f, c.s, d)
	}
	write := func(name, s string) {
		if err := os.MkdirAll(tc39Baseline, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tc39Baseline, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("dirs.txt", b.String())
	write("failures.txt", fmt.Sprintf("# test262 %s: files failing on the fork\n", rev)+strings.Join(fails, "\n")+"\n")
}
