// Package test262 runs test262 tests through any engine behind Engine,
// so the new engine can be compared with the fork on the same tests,
// harness and rules.
//
// The tests are the fork's checkout (web/internal/sobek/testdata/test262).
// A test runs in a fresh instance: the harness's assert.js and sta.js,
// its includes, then the test, once sloppy and once strict unless its
// flags say otherwise. It passes when every run does what it expects:
// no exception, or for a negative test the error it names (a parse
// error must come before anything runs).
package test262

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Engine makes instances to run tests in.
type Engine interface {
	Name() string
	New() Instance
}

// Instance is one fresh realm.
type Instance interface {
	// Run runs a script. A parse or early error is a *ParseError; an
	// uncaught exception is a *Thrown.
	Run(name, src string) error
	// Interrupt stops a running script; it's called from another
	// goroutine.
	Interrupt()
	// SetPrint makes a global print(s) that calls f (for async tests'
	// $DONE). Run runs queued jobs (promise reactions) after the script.
	SetPrint(f func(string))
	// SetBase sets the directory a script's import() resolves against
	// (a module's resolve against its own).
	SetBase(dir string)
	// RunModule runs src, the file at path, as a module: errors as Run's,
	// a module that doesn't link (or load) being a *ParseError.
	RunModule(path, src string) error
}

// ParseError is a script that didn't compile.
type ParseError struct {
	Name string // the error's kind: SyntaxError, or ReferenceError for an early one
	Msg  string
}

func (e *ParseError) Error() string { return e.Name + ": " + e.Msg }

// Thrown is an uncaught exception: Name is its constructor's name.
type Thrown struct {
	Name string
	Msg  string
}

func (e *Thrown) Error() string { return "uncaught " + e.Name + ": " + e.Msg }

// Unsupported is an engine that can't run the test (a feature it
// doesn't have): a failure, counted apart.
type Unsupported struct{ What string }

func (e *Unsupported) Error() string { return "unsupported: " + e.What }

// Meta is a test's frontmatter.
type Meta struct {
	Includes []string
	Flags    map[string]bool
	Features []string
	Negative struct{ Phase, Type string }
	ES5ID    string
}

// ReadMeta reads a test's frontmatter.
func ReadMeta(src string) (Meta, error) {
	var m Meta
	m.Flags = map[string]bool{}
	start := strings.Index(src, "/*---")
	end := strings.Index(src, "---*/")
	if start < 0 || end < start {
		return m, errors.New("no frontmatter")
	}
	sc := bufio.NewScanner(strings.NewReader(src[start+5 : end]))
	key := ""
	for sc.Scan() {
		line := sc.Text()
		trim := strings.TrimSpace(line)
		indented := len(line) > 0 && (line[0] == ' ' || line[0] == '\t')
		if !indented {
			k, v, ok := strings.Cut(trim, ":")
			if !ok {
				continue
			}
			key, v = k, strings.TrimSpace(v)
			switch key {
			case "includes":
				m.Includes = append(m.Includes, list(v)...)
			case "flags":
				for _, f := range list(v) {
					m.Flags[f] = true
				}
			case "features":
				m.Features = append(m.Features, list(v)...)
			case "es5id":
				m.ES5ID = v
			}
			continue
		}
		switch key {
		case "negative":
			if k, v, ok := strings.Cut(trim, ":"); ok {
				switch strings.TrimSpace(k) {
				case "phase":
					m.Negative.Phase = strings.TrimSpace(v)
				case "type":
					m.Negative.Type = strings.TrimSpace(v)
				}
			}
		case "includes", "features", "flags":
			if strings.HasPrefix(trim, "- ") {
				v := strings.TrimSpace(trim[2:])
				switch key {
				case "includes":
					m.Includes = append(m.Includes, v)
				case "features":
					m.Features = append(m.Features, v)
				default:
					m.Flags[v] = true
				}
			}
		}
	}
	return m, nil
}

// list reads a [a, b] YAML list (or nothing, for a block list).
func list(v string) []string {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "[") {
		return nil
	}
	var out []string
	for _, x := range strings.Split(strings.Trim(v, "[]"), ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// Result is one test's outcome.
type Result struct {
	Path  string // relative to the test262 root
	Pass  bool
	Skip  string // why it wasn't run ("": it was)
	Error string // why it failed
	Unsup bool   // it failed as unsupported
}

// Runner runs tests from a test262 checkout.
type Runner struct {
	Root    string
	Timeout time.Duration

	mu      sync.Mutex
	harness map[string]string
}

func (r *Runner) harnessFile(name string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.harness[name]; ok {
		return s, nil
	}
	b, err := os.ReadFile(filepath.Join(r.Root, "harness", name))
	if err != nil {
		return "", err
	}
	if r.harness == nil {
		r.harness = map[string]string{}
	}
	r.harness[name] = string(b)
	return string(b), nil
}

// skipFlags are flags whose tests this runner doesn't run.
var skipFlags = []string{"CanBlockIsFalse", "CanBlockIsTrue"}

// Run runs the test at rel (relative to the root) on e.
func (r *Runner) Run(e Engine, rel string) Result {
	res := Result{Path: rel}
	b, err := os.ReadFile(filepath.Join(r.Root, rel))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	src := string(b)
	m, err := ReadMeta(src)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	for _, f := range skipFlags {
		if m.Flags[f] {
			res.Skip = "flag " + f
			return res
		}
	}
	var modes []bool // strict?
	switch {
	case m.Flags["module"]:
		modes = []bool{true}
	case m.Flags["raw"] || m.Flags["noStrict"]:
		modes = []bool{false}
	case m.Flags["onlyStrict"]:
		modes = []bool{true}
	default:
		modes = []bool{false, true}
	}
	for _, strict := range modes {
		if err := r.runMode(e, rel, src, m, strict); err != nil {
			res.Error = err.Error()
			if strict {
				res.Error = "strict: " + res.Error
			}
			var u *Unsupported
			res.Unsup = errors.As(err, &u)
			return res
		}
	}
	res.Pass = true
	return res
}

func (r *Runner) runMode(e Engine, rel, src string, m Meta, strict bool) (err error) {
	inst := e.New()
	done := make(chan struct{})
	defer close(done)
	timeout := r.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	go func() {
		select {
		case <-done:
		case <-time.After(timeout):
			inst.Interrupt()
		}
	}()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	var printed []string
	inst.SetPrint(func(s string) { printed = append(printed, s) })
	path := filepath.Join(r.Root, rel)
	inst.SetBase(filepath.Dir(path))
	includes := append([]string{"assert.js", "sta.js"}, m.Includes...)
	if m.Flags["async"] {
		includes = append(includes, "doneprintHandle.js")
	}
	if !m.Flags["raw"] {
		for _, h := range includes {
			hs, err := r.harnessFile(h)
			if err != nil {
				return err
			}
			if err := inst.Run(h, hs); err != nil {
				return fmt.Errorf("harness %s: %w", h, err)
			}
		}
	}
	switch {
	case m.Flags["module"]:
		err = inst.RunModule(path, src)
	case strict:
		err = inst.Run(rel, "'use strict';\n"+src)
	default:
		err = inst.Run(rel, src)
	}
	if err == nil && m.Flags["async"] {
		// (an async test says how it went by $DONE, which prints)
		err = fmt.Errorf("async test didn't finish")
		for _, p := range printed {
			if p == "Test262:AsyncTestComplete" {
				err = nil
				break
			}
			if strings.HasPrefix(p, "Test262:AsyncTestFailure:") {
				err = &Thrown{Msg: strings.TrimPrefix(p, "Test262:AsyncTestFailure:")}
				break
			}
		}
	}
	neg := m.Negative
	switch {
	case neg.Phase == "":
		return err
	case err == nil:
		return fmt.Errorf("expected %s (%s), got none", neg.Type, neg.Phase)
	case neg.Phase == "parse" || neg.Phase == "early" || neg.Phase == "resolution":
		var pe *ParseError
		if errors.As(err, &pe) && pe.Name == neg.Type {
			return nil
		}
		return fmt.Errorf("expected a %s %s, got %w", neg.Phase, neg.Type, err)
	default:
		var t *Thrown
		if errors.As(err, &t) && t.Name == neg.Type {
			return nil
		}
		return fmt.Errorf("expected %s, got %w", neg.Type, err)
	}
}

// Tests lists the .js tests under dir (relative to the root), sorted,
// leaving out fixtures.
func (r *Runner) Tests(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(filepath.Join(r.Root, dir), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".js") || strings.Contains(p, "_FIXTURE") {
			return nil
		}
		rel, _ := filepath.Rel(r.Root, p)
		out = append(out, rel)
		return nil
	})
	sort.Strings(out)
	return out, err
}

// RunAll runs tests on e with n workers, in the order given.
func (r *Runner) RunAll(e Engine, tests []string, n int) []Result {
	out := make([]Result, len(tests))
	ch := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < n; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range ch {
				out[i] = r.Run(e, tests[i])
			}
		}()
	}
	for i := range tests {
		ch <- i
	}
	close(ch)
	wg.Wait()
	return out
}

// Tally is a directory's counts.
type Tally struct{ Pass, Fail, Unsup, Skip int }

// ByDir tallies results by their directory.
func ByDir(results []Result) map[string]*Tally {
	m := map[string]*Tally{}
	for _, res := range results {
		d := filepath.Dir(res.Path)
		t := m[d]
		if t == nil {
			t = &Tally{}
			m[d] = t
		}
		switch {
		case res.Skip != "":
			t.Skip++
		case res.Pass:
			t.Pass++
		case res.Unsup:
			t.Unsup++
			t.Fail++
		default:
			t.Fail++
		}
	}
	return m
}
