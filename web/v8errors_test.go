//go:build !sobek

package web

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestV8Errors runs testdata/v8errors/page.html (syntax errors, runtime
// errors, a Function's, the DOM's, and stacks) and compares what its
// errors say with what Chrome's did (chrome159.json, recorded with
// headless Chrome from the same page). Cases in known.txt may still
// differ; any other that does fails, and one listed that now matches is
// reported, to take off the list. ZP_V8ERRORS_UPDATE=1 writes known.txt
// afresh from what differs now; ZP_V8ERRORS_ALL=1 logs the known ones'
// differences too.
func TestV8Errors(t *testing.T) {
	dir := filepath.Join("testdata", "v8errors")
	src, err := os.ReadFile(filepath.Join(dir, "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	var want v8Results
	b, err := os.ReadFile(filepath.Join(dir, "chrome159.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	const u = "file:///d/v8errors.html"
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{u: string(src)}), Scripts: true, StorageDir: t.TempDir()})
	z.Load(u)
	if !z.WaitLoaded(10 * time.Second) {
		t.Fatal("not loaded")
	}
	var out string
	for end := time.Now().Add(30 * time.Second); ; {
		z.relayout() // (which starts the page's scripts, and lets them run)
		if title, _ := z.EvalScript("document.title"); title == "done" {
			out, err = z.EvalScript("document.getElementById('out').textContent")
			if err != nil {
				t.Fatal(err)
			}
			break
		}
		if time.Now().After(end) {
			at, aerr := z.EvalScript(`typeof out == "object" ? JSON.stringify([out.syntax.length, out.runtime.length, out["function"].length, out.dom.length, out.stack.length]) : "no out"`)
			c := z.Console()
			t.Fatalf("the page didn't finish (cases run, by group: %s %v); console:\n%s", at, aerr, strings.Join(c[max(0, len(c)-15):], "\n"))
		}
		time.Sleep(50 * time.Millisecond)
	}
	var got v8Results
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %.200s", err, out)
	}
	diffs := v8Diff(want, got)
	known := map[string]bool{}
	if b, err := os.ReadFile(filepath.Join(dir, "known.txt")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimRight(l, "\r"); l != "" && !strings.HasPrefix(l, "#") {
				known[l] = true
			}
		}
	}
	if os.Getenv("ZP_V8ERRORS_UPDATE") != "" {
		keys := make([]string, 0, len(diffs))
		for k := range diffs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		body := "# Cases whose errors still differ from Chrome's (TestV8Errors).\n" + strings.Join(keys, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, "known.txt"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("%d cases differ; known.txt written", len(diffs))
		return
	}
	var fixed []string
	for k := range known {
		if _, ok := diffs[k]; !ok {
			fixed = append(fixed, k)
		}
	}
	sort.Strings(fixed)
	for _, k := range fixed {
		t.Logf("now matches Chrome (take it off known.txt): %s", k)
	}
	all := os.Getenv("ZP_V8ERRORS_ALL") != "" // (log the known ones too)
	var bad []string
	for k, d := range diffs {
		if all && known[k] {
			t.Logf("differs (known): %s\n%s", k, d)
		}
		if !known[k] {
			bad = append(bad, k+"\n"+d)
		}
	}
	sort.Strings(bad)
	for _, d := range bad {
		t.Errorf("differs from Chrome: %s", d)
	}
	t.Logf("%d of %d cases differ from Chrome (%d known)", len(diffs), want.count(), len(known))
}

type v8Case struct {
	Code    string `json:"code"`
	OK      bool   `json:"ok"`
	Threw   string `json:"threw"`
	Name    string `json:"name"`
	Message string `json:"message"`
	String  string `json:"string"`
}

type v8Stack struct {
	Name  string  `json:"name"`
	OK    bool    `json:"ok"`
	Error *v8Case `json:"error"`
	Stack string  `json:"stack"`
}

type v8Results struct {
	Syntax   []v8Case       `json:"syntax"`
	Runtime  []v8Case       `json:"runtime"`
	Function []v8Case       `json:"function"`
	DOM      []v8Case       `json:"dom"`
	Stack    []v8Stack      `json:"stack"`
	Info     map[string]any `json:"info"`
}

func (r v8Results) count() int {
	return len(r.Syntax) + len(r.Runtime) + len(r.Function) + len(r.DOM) + len(r.Stack) + len(r.Info)
}

// v8Diff is what differs between Chrome's results and ours, by case
// ("group<TAB>code"), each as both sides.
func v8Diff(want, got v8Results) map[string]string {
	out := map[string]string{}
	show := func(c v8Case) string {
		switch {
		case c.OK:
			return "(no error)"
		case c.Threw != "":
			return "threw " + c.Threw
		}
		return c.Name + ": " + c.Message
	}
	cases := func(group string, w, g []v8Case) {
		mine := map[string]v8Case{}
		for _, c := range g {
			mine[c.Code] = c
		}
		for _, c := range w {
			m, ok := mine[c.Code]
			if !ok {
				out[group+"\t"+c.Code] = "  (not run)"
				continue
			}
			if show(c) != show(m) {
				out[group+"\t"+c.Code] = fmt.Sprintf("  chrome: %s\n  ours:   %s", show(c), show(m))
			}
		}
	}
	cases("syntax", want.Syntax, got.Syntax)
	cases("runtime", want.Runtime, got.Runtime)
	cases("function", want.Function, got.Function)
	cases("dom", want.DOM, got.DOM)
	mine := map[string]v8Stack{}
	for _, s := range got.Stack {
		mine[s.Name] = s
	}
	for _, s := range want.Stack {
		if m := mine[s.Name]; m.Stack != s.Stack {
			out["stack\t"+s.Name] = fmt.Sprintf("  chrome:\n%s\n  ours:\n%s", s.Stack, m.Stack)
		}
	}
	for k, v := range want.Info {
		if g := got.Info[k]; fmt.Sprint(g) != fmt.Sprint(v) {
			out["info\t"+k] = fmt.Sprintf("  chrome: %v\n  ours:   %v", v, g)
		}
	}
	return out
}
