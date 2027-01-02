// Command wptrun runs web-platform-tests' testharness.js tests on
// zeropoint's engine and says
// how many of their subtests pass, by directory.
//
// It needs a checkout of the tests (-wpt, with its MANIFEST.json: run
// "./wpt manifest" there) and their server, which -serve starts on
// web-platform.localhost (*.localhost is the loopback address, so no
// hosts file needs changing), on ports clear of the usual 8000:
//
//	go run ./cmd/wptrun -serve dom/nodes url
//
// Each test runs in a child process (-j of them at once), so one that
// crashes or hangs the engine costs only itself. Results are written as
// JSON lines (-o); -baseline compares them with an earlier run's, to
// show what a change fixed and broke. Tests that need testdriver (real
// input) or HTTPS are skipped unless asked for (-testdriver, -https).
//
// With -ref it runs the reference tests instead: ref.go.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"runtime/pprof"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web"
)

var (
	wptDir   = flag.String("wpt", filepath.Join(os.Getenv("HOME"), "wpt"), "the web-platform-tests checkout")
	base     = flag.String("base", "http://web-platform.localhost:18000", "where the tests are served")
	serve    = flag.Bool("serve", false, "start the tests' server (wpt serve) for the run")
	jobs     = flag.Int("j", 4, "tests run at once")
	out      = flag.String("o", filepath.Join(os.Getenv("HOME"), ".cache", "zp-wpt", "results.jsonl"), "write each test's results here")
	baseline = flag.String("baseline", "", "compare with this earlier run's results")
	depth    = flag.Int("depth", 2, "how many directories deep to sum results by")
	limit    = flag.Int("n", 0, "run at most this many tests (0: all)")
	verbose  = flag.Bool("v", false, "print each test's result as it comes")
	scale    = flag.Float64("scale", 0.5, "scale the tests' timeouts by this (testharness's timeout_multiplier): our failures are mostly timeouts, and slow")
	httpsOn  = flag.Bool("https", false, "run the .https. tests too (with -serve: wpt serve makes a CA of its own, which the children trust)")
	httpsURL = flag.String("https-base", "https://web-platform.localhost:18443", "where the .https. tests are served")
	refsOn   = flag.Bool("ref", false, "run the reference tests instead (pages to look as others do): each child opens a window, so on a desktop run it in scripts/hidden.sh")
	shots    = flag.String("ref-shots", "", "with -ref, save the pictures of tests that fail in this directory")
	child    = flag.Bool("child", false, "(run tests named on stdin: the runner's children)")
	driver   = flag.Bool("testdriver", false, "run the tests that need testdriver too: set_permission works (camera, microphone), with fake devices; other actions fail")
)

// Short and long are the tests' timeouts (testharness's own), and grace
// how long past one a test's harness has to report before it's cut off.
const (
	short = 10 * time.Second
	long  = 60 * time.Second
	grace = 5 * time.Second
)

// Result is a test's outcome: its harness status (OK, ERROR, TIMEOUT,
// PRECONDITION_FAILED; or CRASH and HANG for an engine that died or
// stopped answering, and SKIP), and its subtests'.
type Result struct {
	Test     string    `json:"test"`
	Status   string    `json:"status"`
	Message  string    `json:"message,omitempty"`
	Subtests []Subtest `json:"subtests,omitempty"`
	Log      []string  `json:"log,omitempty"`    // the page's last errors
	Took     float64   `json:"took"`             // seconds
	Peak     int       `json:"peak,omitempty"`   // the most memory the engine had while running it, MB (Linux)
	Live     int       `json:"live,omitempty"`   // what its heap held at the last collection, MB
	Engine   int       `json:"engine,omitempty"` // the process that ran it
}

// Subtest is one test() in a test file.
type Subtest struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // PASS, FAIL, TIMEOUT, NOTRUN, PRECONDITION_FAILED
	Message string `json:"message,omitempty"`
}

func main() {
	flag.Parse()
	debug.SetMemoryLimit(2 << 30)
	if *child && *refsOn {
		runRefChild()
		return
	}
	if *child {
		runChild()
		return
	}
	tests, skipped := load(flag.Args())
	if *limit > 0 && len(tests) > *limit {
		tests = tests[:*limit]
	}
	if len(tests) == 0 {
		log.Fatal("no tests: name directories or files under ", *wptDir)
	}
	if *serve {
		stop := startServer()
		defer stop()
	}
	fmt.Fprintf(os.Stderr, "%d tests (%d skipped: testdriver or https)\n", len(tests), skipped)
	// (each result's written as it comes too, so a run cut short keeps
	// what it did: the whole file's rewritten, sorted, at the end)
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		log.Fatal(err)
	}
	partial, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	results := runAll(tests, json.NewEncoder(partial))
	partial.Close()
	results = append(results, skippedResults...)
	sort.Slice(results, func(i, j int) bool { return results[i].Test < results[j].Test })
	if err := write(*out, results); err != nil {
		log.Fatal(err)
	}
	summarize(results)
	if *baseline != "" {
		compare(*baseline, results)
	}
}

// test is one test URL to load (a file, or one of its variants).
type test struct {
	url  string // from the server's root: /dom/nodes/x.html?y
	long bool
	refs []ref // a reference test's
}

var skippedResults []Result

// load reads the manifest's testharness tests under the given paths, or
// with -ref its reference tests.
func load(prefixes []string) ([]test, int) {
	f, err := os.Open(filepath.Join(*wptDir, "MANIFEST.json"))
	if err != nil {
		log.Fatalf("%v (run ./wpt manifest in %s)", err, *wptDir)
	}
	defer f.Close()
	var m struct {
		Items struct {
			Testharness map[string]any `json:"testharness"`
			Reftest     map[string]any `json:"reftest"`
		} `json:"items"`
	}
	if err := json.NewDecoder(f).Decode(&m); err != nil {
		log.Fatal("MANIFEST.json: ", err)
	}
	for i, p := range prefixes {
		prefixes[i] = strings.Trim(p, "/")
	}
	var tests []test
	skipped := 0
	var walk func(dir string, node map[string]any)
	walk = func(dir string, node map[string]any) {
		for name, v := range node {
			p := path.Join(dir, name)
			switch v := v.(type) {
			case map[string]any:
				if under(p, prefixes) || within(p, prefixes) {
					walk(p, v)
				}
			case []any: // [hash, [url or null, {extras}]...]
				if !under(p, prefixes) {
					continue
				}
				for _, item := range v[1:] {
					it, _ := item.([]any)
					if len(it) != 2 && !(*refsOn && len(it) == 3) {
						continue
					}
					u, _ := it[0].(string)
					if u == "" {
						u = p
					}
					u = "/" + strings.TrimPrefix(u, "/")
					extras, _ := it[len(it)-1].(map[string]any)
					if extras["testdriver"] == true && (!*driver || *refsOn) || !*httpsOn && isHTTPS(u) || strings.Contains(u, ".h2.") ||
						strings.Contains(u, "shadowrealm") || strings.HasSuffix(u, ".any.js") { // (.any.js: the jsshell global, a JS shell's, not a browser's)
						skipped++
						skippedResults = append(skippedResults, Result{Test: u, Status: "SKIP"})
						continue
					}
					t := test{url: u, long: extras["timeout"] == "long"}
					if *refsOn {
						t.refs = refsOf(it[1], extras)
					}
					tests = append(tests, t)
				}
			}
		}
	}
	if *refsOn {
		walk("", m.Items.Reftest)
	} else {
		walk("", m.Items.Testharness)
	}
	sort.Slice(tests, func(i, j int) bool { return tests[i].url < tests[j].url })
	return tests, skipped
}

// isHTTPS says the test at u is to be loaded over https.
func isHTTPS(u string) bool { return strings.Contains(u, ".https.") || strings.Contains(u, "/https/") }

// caFile is the CA the server's certificates are from (-https -serve).
var caFile string

// under says p is one of prefixes or inside one (all, without any).
func under(p string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	for _, x := range prefixes {
		if p == x || strings.HasPrefix(p, x+"/") {
			return true
		}
	}
	return false
}

// within says p is a directory on the way to one of prefixes.
func within(p string, prefixes []string) bool {
	for _, x := range prefixes {
		if strings.HasPrefix(x, p+"/") {
			return true
		}
	}
	return false
}

// startServer runs wpt serve with a config of its own, till stop.
func startServer() (stop func()) {
	// (a server left from before would answer for this one, which
	// couldn't have the ports)
	if r, err := http.Get(*base + "/resources/testharness.js"); err == nil {
		r.Body.Close()
		log.Fatal("something's already serving at ", *base, ": stop it first, or run without -serve")
	}
	cfg, err := os.CreateTemp("", "wptrun-config-*.json")
	if err != nil {
		log.Fatal(err)
	}
	// (https: certificates for these hosts, from a CA made for the run)
	ssl, certs := "", ""
	if *httpsOn {
		certs, err = os.MkdirTemp("", "wptrun-certs-*")
		if err != nil {
			log.Fatal(err)
		}
		caFile = filepath.Join(certs, "cacert.pem")
		b, _ := json.Marshal(certs)
		ssl = `, "ssl": {"type": "openssl", "openssl": {"base_path": ` + string(b) + `, "force_regenerate": true}}`
	}
	fmt.Fprint(cfg, `{"browser_host": "web-platform.localhost",
 "alternate_hosts": {"alt": "not-web-platform.localhost"},
 "server_host": "127.0.0.1", "check_subdomains": false,
 "ports": {"http": [18000, "auto"], "https": [18443, 18444], "h2": [19000], "dns": [18053]}`+ssl+`}`)
	cfg.Close()
	cmd := exec.Command(filepath.Join(*wptDir, "wpt"), "serve", "--config", cfg.Name())
	cmd.Dir = *wptDir
	logf, _ := os.CreateTemp("", "wptrun-serve-*.log")
	cmd.Stdout, cmd.Stderr = logf, logf
	ownGroup(cmd) // (its servers are processes of their own)
	if err := cmd.Start(); err != nil {
		log.Fatal("wpt serve: ", err)
	}
	done, stopping := make(chan struct{}), make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
		select {
		case <-stopping:
		default: // (what's run without it only times out)
			killGroup(cmd)
			log.Fatalf("wpt serve died: a port still in use, perhaps (its log is %s)", logf.Name())
		}
	}()
	stop = sync.OnceFunc(func() {
		close(stopping)
		cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			cmd.Process.Kill()
		}
		killGroup(cmd) // those that outlive it, holding the ports
		os.Remove(cfg.Name())
		if certs != "" {
			os.RemoveAll(certs)
		}
		logf.Close()
		os.Remove(logf.Name())
	})
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigs // (stopped early, by timeout say: the servers go too)
		stop()
		os.Exit(1)
	}()
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if r, err := http.Get(*base + "/resources/testharness.js"); err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return stop
			}
		}
	}
	stop()
	log.Fatalf("wpt serve didn't start (its log was %s)", logf.Name())
	return nil
}

// runAll runs the tests in -j children, starting a new child for one
// that dies or stops answering.
func runAll(tests []test, enc *json.Encoder) []Result {
	queue := make(chan test)
	go func() {
		for _, t := range tests {
			queue <- t
		}
		close(queue)
	}()
	var mu sync.Mutex
	var results []Result
	done := 0
	var wg sync.WaitGroup
	for range max(1, *jobs) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var c *childProc
			defer func() {
				if c != nil {
					c.close()
				}
			}()
			for t := range queue {
				if c == nil {
					c = startChild()
				}
				r, ok := c.run(t)
				if !ok {
					c.close()
					c = nil
				}
				mu.Lock()
				results = append(results, r)
				enc.Encode(r)
				done++
				if *verbose {
					fmt.Fprintf(os.Stderr, "[%d/%d] %s %s %s\n", done, len(tests), r.Status, passes(r), r.Test)
				} else if done%50 == 0 {
					fmt.Fprintf(os.Stderr, "%d/%d\n", done, len(tests))
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return results
}

func passes(r Result) string {
	n := 0
	for _, s := range r.Subtests {
		if s.Status == "PASS" {
			n++
		}
	}
	return fmt.Sprintf("%d/%d", n, len(r.Subtests))
}

// childProc is a child running tests, one at a time.
type childProc struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *bufio.Reader
	runs int
	errs *tailWriter // the end of what it wrote to stderr (a panic, if it died of one)
}

// tailWriter keeps the last n bytes written to it.
type tailWriter struct {
	mu  sync.Mutex
	buf []byte
	n   int
}

func (w *tailWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	if len(w.buf) > w.n {
		w.buf = append([]byte(nil), w.buf[len(w.buf)-w.n:]...)
	}
	return len(p), nil
}

// panicked is the panic the child's stderr ends with, if any.
func (w *tailWriter) panicked() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := string(w.buf)
	if i := strings.LastIndex(s, "panic: "); i >= 0 {
		s = s[i:]
		if len(s) > 1500 {
			s = s[:1500]
		}
		return s
	}
	return ""
}

func startChild() *childProc {
	self, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	cmd := exec.Command(self, "-child", "-base", *base, "-https-base", *httpsURL, "-scale", fmt.Sprint(*scale), "-testdriver="+fmt.Sprint(*driver),
		"-ref="+fmt.Sprint(*refsOn), "-ref-shots", *shots)
	cmd.Env = os.Environ()
	if caFile != "" {
		cmd.Env = append(cmd.Env, "SSL_CERT_FILE="+caFile)
	}
	if *refsOn {
		// (coloured edges differ with what's beside the text)
		cmd.Env = append(cmd.Env, "ZEROPOINT_TEXT=gray")
		if os.Getenv("AMD_DEBUG") == "" {
			// (its compressed targets have a pixel blended twice now and
			// then, one frame in 500: enough to fail a test at random)
			cmd.Env = append(cmd.Env, "AMD_DEBUG=nodcc")
		}
	}
	errs := &tailWriter{n: 64 << 10}
	cmd.Stderr = errs // (the page's console, kept only for a crash's panic)
	if p := os.Getenv("WPTRUN_CONSOLE"); p != "" {
		// (and, asked for, all of it: to debug a test)
		if f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			cmd.Stderr = io.MultiWriter(errs, f)
		}
	}
	in, _ := cmd.StdinPipe()
	outp, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}
	return &childProc{cmd: cmd, in: in, out: bufio.NewReaderSize(outp, 1<<20), errs: errs}
}

// run has the child run t; ok is false when the child's done for (it
// died, or didn't answer in time and was killed).
func (c *childProc) run(t test) (Result, bool) {
	c.runs++
	start := time.Now()
	lim := timeout(t.long)
	refs := ""
	if t.refs != nil {
		b, _ := json.Marshal(t.refs)
		refs = "\t" + string(b)
		lim *= 2 // (each page's)
	}
	if _, err := fmt.Fprintf(c.in, "%s\t%v%s\n", t.url, t.long, refs); err != nil {
		return Result{Test: t.url, Status: "CRASH", Message: "the engine had died"}, false
	}
	line := make(chan string, 1)
	go func() {
		s, _ := c.out.ReadString('\n')
		line <- s
	}()
	select {
	case s := <-line:
		var r Result
		if s == "" || json.Unmarshal([]byte(s), &r) != nil {
			c.cmd.Wait()
			msg := "the engine died"
			if p := c.errs.panicked(); p != "" {
				msg += ": " + p
			}
			return Result{Test: t.url, Status: "CRASH", Message: msg, Took: time.Since(start).Seconds()}, false
		}
		return r, c.runs < 200 // a fresh child now and then, for anything a page leaks
	case <-time.After(lim + grace + 20*time.Second):
		c.dumpStacks(t.url)
		c.cmd.Process.Kill()
		c.cmd.Wait()
		return Result{Test: t.url, Status: "HANG", Message: "the engine stopped answering", Took: time.Since(start).Seconds()}, false
	}
}

// dumpStacks has a child that's stuck write its goroutines' stacks to a
// file in the directory WPTRUN_HANGS names, if it does.
func (c *childProc) dumpStacks(url string) {
	dir := os.Getenv("WPTRUN_HANGS")
	if dir == "" {
		return
	}
	c.errs.mu.Lock()
	c.errs.buf, c.errs.n = nil, 4<<20
	c.errs.mu.Unlock()
	c.cmd.Process.Signal(syscall.SIGQUIT)
	time.Sleep(3 * time.Second)
	c.errs.mu.Lock()
	defer c.errs.mu.Unlock()
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune("/?&=", r) {
			return '_'
		}
		return r
	}, url)
	if err := os.WriteFile(filepath.Join(dir, name+".txt"), c.errs.buf, 0o644); err != nil {
		log.Print(err)
	}
}

func (c *childProc) close() {
	c.in.Close()
	done := make(chan struct{})
	go func() { c.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		c.cmd.Process.Kill()
		<-done
	}
}

// report stands in for the server's testharnessreport.js: it keeps
// testharness's results where the runner looks for them, as JSON, and
// doesn't draw them into the page.
const report = `(function () {
  setup({output: false, timeout_multiplier: TIMEOUT_SCALE});
  add_completion_callback(function (tests, status) {
    var names = ["PASS", "FAIL", "TIMEOUT", "NOTRUN", "PRECONDITION_FAILED"];
    var harness = ["OK", "ERROR", "TIMEOUT", "PRECONDITION_FAILED"];
    window.__wptResult = JSON.stringify({
      status: harness[status.status] || String(status.status), message: status.message || "",
      subtests: tests.map(function (t) {
        return {name: t.name, status: names[t.status] || String(t.status), message: t.message || ""};
      })
    });
  });
})();
`

// reportFetcher fetches as the engine does, but for testharnessreport.js
// (and, with -testdriver, testdriver-vendor.js and the permissions it
// sets).
type reportFetcher struct {
	web.Fetcher
	perms *testPerms
	input *testInput
	authn *testAuthn
}

// Unwrap lets the page have the cookies of what it's over.
func (f reportFetcher) Unwrap() web.Fetcher { return f.Fetcher }

// testInput is the engine testdriver's clicks and keys go to (set once
// it's made).
// systemSpeech is the system's speech synthesizer (Piper), if any.
var systemSpeech = sync.OnceValue(web.SystemSpeech)

// deafRecognizer recognizes no speech in the fake microphone's tone, as
// browsers' fake recognition doesn't: SpeechRecognition's tests of its
// events and errors run.
type deafRecognizer struct{}

func (deafRecognizer) Available(lang string) bool { return true }

func (deafRecognizer) Recognize(ctx context.Context, r web.RecognitionRequest, audio <-chan []float32, phrase func(string)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, ok := <-audio:
			if !ok {
				return nil
			}
		}
	}
}

// noNotifier takes notifications and shows none.
type noNotifier struct{}

func (noNotifier) Show(web.Notification) {}
func (noNotifier) Close(string)          {}

type testInput struct {
	mu   sync.Mutex
	z    *web.Zero
	jobs []func(z *web.Zero)

	// What action_sequence holds down.
	mods zp.Mods
	held bool
	btn  zp.MouseButton
}

// act is a step of action_sequence: what is keyDown, keyUp (v the key),
// or pointerMove, pointerDown or pointerUp (v the button) at x, y.
func (t *testInput) act(z *web.Zero, what, v string, x, y float32) {
	switch what {
	case "keyDown", "keyUp":
		c, _ := utf8.DecodeRuneInString(v)
		down := what == "keyDown"
		if m, ok := webdriverMods[c]; ok {
			if t.mods &^= m; down {
				t.mods |= m
			}
			z.TypeKey(zp.WebKey{Key: webdriverModKeys[c], Mods: t.mods, Pressed: down})
			return
		}
		k, txt := zp.Key(c), string(c)
		if wk, ok := webdriverKeys[c]; ok {
			k, txt = wk, ""
		} else if c == '\ue00d' {
			k, txt = ' ', " "
		}
		if !down || t.mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 {
			txt = ""
		}
		z.TypeKey(zp.WebKey{Key: k, Text: txt, Mods: t.mods, Pressed: down})
		return
	case "pointerMove":
		z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y, Mods: t.mods, Held: t.held, Button: t.btn})
		return
	}
	if what == "scroll" { // (v: how far, "dx,dy")
		var dx, dy float32
		fmt.Sscanf(v, "%g,%g", &dx, &dy)
		z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y, Mods: t.mods, Held: t.held, Button: t.btn})
		z.Scroll(zp.WebScroll{DX: dx, DY: dy, Mods: t.mods})
		return
	}
	t.btn, t.held = zp.ButtonLeft, what == "pointerDown"
	switch v {
	case "1":
		t.btn = zp.ButtonMiddle
	case "2":
		t.btn = zp.ButtonRight
	case "3":
		t.btn = zp.ButtonBack
	case "4":
		t.btn = zp.ButtonForward
	}
	do := zp.WebRelease
	if t.held {
		do = zp.WebPress
	}
	z.Pointer(zp.WebPointer{Action: do, Button: t.btn, X: x, Y: y, Mods: t.mods})
	if !t.held {
		t.btn = zp.ButtonLeft
	}
}

// webdriverMods are WebDriver's codes for modifier keys.
var webdriverMods = map[rune]zp.Mods{'\ue008': zp.ModShift, '\ue009': zp.ModCtrl, '\ue00a': zp.ModAlt, '\ue03d': zp.ModSuper,
	'\ue050': zp.ModShift, '\ue051': zp.ModCtrl, '\ue052': zp.ModAlt, '\ue053': zp.ModSuper}

var webdriverModKeys = map[rune]zp.Key{'\ue008': 0xffe1, '\ue009': 0xffe3, '\ue00a': 0xffe9, '\ue03d': 0xffeb,
	'\ue050': 0xffe2, '\ue051': 0xffe4, '\ue052': 0xffea, '\ue053': 0xffec}

func (t *testInput) zero() *web.Zero {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.z
}

// do has f run by the test's loop (the page's goroutine: a fetch's isn't
// one) and waits for it; false if it didn't run in time.
func (t *testInput) do(f func(z *web.Zero)) bool {
	done := make(chan struct{})
	t.mu.Lock()
	t.jobs = append(t.jobs, func(z *web.Zero) { f(z); close(done) })
	t.mu.Unlock()
	select {
	case <-done:
		return true
	case <-time.After(10 * time.Second):
		return false
	}
}

// run runs the input queued for z.
func (t *testInput) run(z *web.Zero) {
	t.mu.Lock()
	jobs := t.jobs
	t.jobs = nil
	t.mu.Unlock()
	for _, j := range jobs {
		j(z)
	}
}

// webdriverKeys are WebDriver's codes for keys that type nothing.
var webdriverKeys = map[rune]zp.Key{'\ue003': zp.KeyBackspace, '\ue004': zp.KeyTab, '\ue006': zp.KeyEnter,
	'\ue007': zp.KeyEnter, '\ue00c': zp.KeyEscape, '\ue012': zp.KeyLeft, '\ue013': zp.KeyUp, '\ue014': zp.KeyRight,
	'\ue015': zp.KeyDown, '\ue011': zp.KeyHome, '\ue010': zp.KeyEnd, '\ue00e': zp.KeyPageUp, '\ue00f': zp.KeyPageDown, '\ue017': zp.KeyDelete}

func (f reportFetcher) Fetch(ctx context.Context, r *web.Request) (*web.Response, error) {
	script := func(js string) *web.Response {
		return &web.Response{URL: r.URL, Status: 200, ContentType: "text/javascript", Charset: "utf-8",
			Header: http.Header{"Content-Type": {"text/javascript; charset=utf-8"}},
			Body:   io.NopCloser(strings.NewReader(js))}
	}
	switch {
	case r.URL.Path == "/resources/testharnessreport.js":
		return script(strings.Replace(report, "TIMEOUT_SCALE", fmt.Sprint(*scale), 1)), nil
	case *driver && r.URL.Path == "/resources/testdriver-vendor.js":
		return script(vendor), nil
	case *driver && r.URL.Path == "/__zp/authn" && f.authn != nil:
		out, ok := f.authn.do(r.URL.Query().Get("op"), r.URL.Query().Get("arg"))
		status := 200
		if !ok {
			status = 400
		}
		return &web.Response{URL: r.URL, Status: status, ContentType: "application/json", Body: io.NopCloser(strings.NewReader(out))}, nil
	case *driver && r.URL.Path == "/__zp/permission" && f.perms != nil:
		q := r.URL.Query()
		status := 200
		if !f.perms.set(q.Get("name"), q.Get("state")) {
			status = 400
		}
		return &web.Response{URL: r.URL, Status: status, ContentType: "text/plain", Body: io.NopCloser(strings.NewReader(""))}, nil
	case *driver && r.URL.Path == "/__zp/aria" && f.input != nil && f.input.zero() != nil:
		q := r.URL.Query()
		var role, name string
		ok := false
		i, err := strconv.Atoi(q.Get("i"))
		if err != nil || !f.input.do(func(z *web.Zero) { role, name, ok = z.ElementAria(fmt.Sprintf("__zpAria[%d]", i)) }) || !ok {
			return &web.Response{URL: r.URL, Status: 503, ContentType: "text/plain", Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		if q.Get("what") == "role" {
			name = role
		}
		out, _ := json.Marshal(name)
		return &web.Response{URL: r.URL, Status: 200, ContentType: "application/json", Body: io.NopCloser(bytes.NewReader(out))}, nil
	case *driver && (r.URL.Path == "/__zp/click" || r.URL.Path == "/__zp/keys" || r.URL.Path == "/__zp/act") && f.input != nil:
		// (a press and release at a point in the page's view; or keys
		// typed, to what has the focus)
		z := f.input.zero()
		status := 200
		q := r.URL.Query()
		var x, y float64
		_, err1 := fmt.Sscan(q.Get("x"), &x)
		_, err2 := fmt.Sscan(q.Get("y"), &y)
		switch {
		case z == nil:
			status = 503
		case r.URL.Path == "/__zp/act":
			// (one step of action_sequence)
			if !f.input.do(func(z *web.Zero) { f.input.act(z, q.Get("do"), q.Get("v"), float32(x), float32(y)) }) {
				status = 503
			}
		case r.URL.Path == "/__zp/keys":
			keys, held := q.Get("keys"), []string(nil)
			if !f.input.do(func(z *web.Zero) {
				for _, c := range keys {
					// (a modifier's held to the end, or till it's given again)
					if m := webdriverMods[c]; m == 0 || f.input.mods&m == 0 {
						f.input.act(z, "keyDown", string(c), 0, 0)
						if m != 0 {
							held = append(held, string(c))
							continue
						}
					}
					f.input.act(z, "keyUp", string(c), 0, 0)
				}
				for _, c := range held {
					if r, _ := utf8.DecodeRuneInString(c); f.input.mods&webdriverMods[r] != 0 {
						f.input.act(z, "keyUp", c, 0, 0)
					}
				}
			}) {
				status = 503
			}
		case err1 != nil || err2 != nil:
			status = 400
		default:
			X, Y := float32(x), float32(y)
			if !f.input.do(func(z *web.Zero) {
				z.Pointer(zp.WebPointer{Action: zp.WebMove, X: X, Y: Y})
				z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: X, Y: Y})
				z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: X, Y: Y})
			}) {
				status = 503
			}
		}
		return &web.Response{URL: r.URL, Status: status, ContentType: "text/plain", Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	return f.Fetcher.Fetch(ctx, r)
}

// vendor is testdriver's for this engine: set_permission sets the
// child's permissions (testPerms), click presses at a point and
// send_keys types (testInput), through requests it answers. (A click in
// a frame is at its point in the page's view: frames of another origin
// aren't reached.)
const vendor = `window.test_driver_internal.in_automation = true;
window.test_driver_internal.click = function (element, coords) {
  var x = coords.x, y = coords.y, w = element.ownerDocument.defaultView;
  try {
    while (w !== w.parent) {
      var f = w.frameElement, r = f.getBoundingClientRect();
      x += r.left + f.clientLeft; y += r.top + f.clientTop;
      w = w.parent;
    }
  } catch (e) {}
  return fetch("/__zp/click?x=" + x + "&y=" + y).then(function (r) {
    if (!r.ok) throw new Error("unimplemented");
  });
};
// action_sequence: each tick's actions in turn, the pointers all a mouse.
window.test_driver_internal.action_sequence = async function (actions, context) {
  var ticks = Math.max.apply(null, actions.map(function (a) { return a.actions.length; }).concat(0));
  var act = async function (q) {
    var r = await fetch("/__zp/act?" + q);
    if (!r.ok) throw new Error("unimplemented");
  };
  var at = {x: 0, y: 0};
  for (var i = 0; i < ticks; i++) {
    for (var src of actions) {
      var a = src.actions[i];
      if (a && a.type === "pause" && a.duration > 0) await new Promise(function (r) { setTimeout(r, a.duration); });
      if (!a || a.type === "pause") continue;
      if (src.type === "key") { await act("do=" + a.type + "&v=" + encodeURIComponent(a.value)); continue; }
      var wheel = src.type === "wheel" && a.type === "scroll";
      if (src.type !== "pointer" && !wheel) throw new Error("unimplemented");
      if (a.type === "pointerMove" || wheel) {
        var x = a.x, y = a.y;
        if (a.origin === "pointer") { x += at.x; y += at.y; }
        else if (a.origin && typeof a.origin === "object") {
          var el = a.origin, r = el.getClientRects()[0] || el.getBoundingClientRect(), w = el.ownerDocument.defaultView;
          var left = Math.max(0, r.left), top = Math.max(0, r.top);
          x += (left + Math.min(w.innerWidth, r.right)) / 2; y += (top + Math.min(w.innerHeight, r.bottom)) / 2;
          while (w !== w.parent) {
            var f = w.frameElement, fr = f.getBoundingClientRect();
            x += fr.left + f.clientLeft; y += fr.top + f.clientTop;
            w = w.parent;
          }
        }
        if (wheel) { await act("do=scroll&v=" + a.deltaX + "," + a.deltaY + "&x=" + x + "&y=" + y); continue; }
        at = {x: x, y: y};
      } else if (a.type !== "pointerDown" && a.type !== "pointerUp") throw new Error("unimplemented");
      await act("do=" + a.type + "&v=" + (a.button || 0) + "&x=" + at.x + "&y=" + at.y);
    }
    await new Promise(function (r) { requestAnimationFrame(r); });
  }
};
// get_computed_role and get_computed_label: what the element is to
// assistive technology.
var zpAria = window.__zpAria = [];
["role", "label"].forEach(function (what) {
  window.test_driver_internal["get_computed_" + what] = async function (element) {
    var i = zpAria.push(element) - 1;
    var r = await fetch("/__zp/aria?what=" + what + "&i=" + i);
    if (!r.ok) throw new Error("unimplemented");
    return r.json();
  };
});
window.test_driver_internal.send_keys = function (element, keys) {
  element.focus();
  return fetch("/__zp/keys?keys=" + encodeURIComponent(keys)).then(function (r) {
    if (!r.ok) throw new Error("unimplemented");
  });
};
function zpAuthn(op, arg) {
  return fetch("/__zp/authn?op=" + op + "&arg=" + encodeURIComponent(JSON.stringify(arg === undefined ? null : arg))).then(function (r) {
    if (!r.ok) throw new Error("unimplemented");
    return r.json();
  });
}
window.test_driver_internal.add_virtual_authenticator = function (config) { return zpAuthn("add", config); };
window.test_driver_internal.remove_virtual_authenticator = function (id) { return zpAuthn("remove", id).then(function () {}); };
window.test_driver_internal.add_credential = function (id, cred) { return zpAuthn("addcred", cred).then(function () {}); };
window.test_driver_internal.get_credentials = function (id) { return zpAuthn("getcreds", id); };
window.test_driver_internal.remove_credential = function (id, cid) { return zpAuthn("removecred", cid).then(function () {}); };
window.test_driver_internal.remove_all_credentials = function (id) { return zpAuthn("removeall", id).then(function () {}); };
window.test_driver_internal.set_user_verified = function (id, uv) { return zpAuthn("uv", uv).then(function () {}); };
window.test_driver_internal.set_permission = function (params) {
  var d = params.descriptor || {};
  return fetch("/__zp/permission?name=" + encodeURIComponent(d.name) + "&state=" + encodeURIComponent(params.state)).then(function (r) {
    if (!r.ok) throw new Error("unimplemented");
  });
};
`

// testPerms are a test's permissions: camera, microphone and
// notifications asked for
// until it sets them otherwise, and asking grants them (as browsers'
// runners' fake prompts do).
type testPerms struct {
	mu sync.Mutex
	m  map[string]string
}

func (p *testPerms) set(name, state string) bool {
	if name != "camera" && name != "microphone" && name != "notifications" && name != "screen-wake-lock" || state != "granted" && state != "denied" && state != "prompt" {
		return false
	}
	p.mu.Lock()
	p.m[name] = state
	p.mu.Unlock()
	return true
}

func (p *testPerms) State(origin, name string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.m[name]; ok {
		return s
	}
	return "prompt"
}

func (p *testPerms) Request(origin string, names []string, answer func(bool)) {
	for _, n := range names {
		if p.State(origin, n) == "denied" {
			answer(false)
			return
		}
	}
	for _, n := range names {
		p.set(n, "granted")
	}
	answer(true)
}

// runChild runs the tests named on stdin ("url\tlong" lines), and
// writes each one's Result as a JSON line.
func runChild() {
	ts := text.New(1024, nil)
	in := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for in.Scan() {
		url, isLong, _ := strings.Cut(in.Text(), "\t")
		// (each test with cookies and a cache of its own, as a browser
		// keeps them)
		fetch := &web.NetFetcher{Cookies: web.NewCookieJar(""), Logins: web.NewLogins()}
		dir, err := os.MkdirTemp("", "wptrun-cache")
		if err == nil {
			fetch.Cache = web.NewHTTPCache(dir)
		}
		os.WriteFile("/proc/self/clear_refs", []byte("5"), 0) // (the peak from here)
		r := runOne(ts, fetch, url, isLong == "true")
		r.Peak, r.Live, r.Engine = peakMemory(), liveMemory(), os.Getpid()
		if dir := os.Getenv("WPTRUN_HEAPS"); dir != "" && r.Live > 700 && heaps < 4 {
			saveHeap(dir, &r)
		}
		enc.Encode(r)
		if err == nil {
			fetch.Cache.Flush()
			os.RemoveAll(dir)
		}
	}
}

// peakMemory is the most memory the process has had resident since its
// peak was last reset, in MB; 0 where that isn't known.
func peakMemory() int {
	b, _ := os.ReadFile("/proc/self/status")
	_, s, _ := strings.Cut(string(b), "VmHWM:")
	kb := 0
	fmt.Sscan(s, &kb)
	return kb >> 10
}

// liveMemory is what the last collection found in use, in MB.
func liveMemory() int {
	v := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(v)
	return int(v[0].Value.Uint64() >> 20)
}

// heaps counts the profiles saveHeap wrote.
var heaps int

// saveHeap collects garbage and, if that leaves over 700 MB, writes what
// holds it and what's running to files in dir, named for the test before.
func saveHeap(dir string, r *Result) {
	runtime.GC()
	runtime.GC()
	if r.Live = liveMemory(); r.Live < 700 {
		return
	}
	heaps++
	name := filepath.Join(dir, fmt.Sprintf("%d-%d-%dMB", r.Engine, heaps, r.Live))
	for _, p := range []struct {
		name  string
		debug int
	}{{"heap", 0}, {"goroutine", 2}} {
		if f, err := os.Create(name + "." + p.name); err == nil {
			pprof.Lookup(p.name).WriteTo(f, p.debug)
			f.Close()
		}
	}
	os.WriteFile(name+".test", []byte(r.Test+"\n"), 0o644)
}

func runOne(ts *text.System, fetch web.Fetcher, u string, isLong bool) Result {
	start := time.Now()
	var mu sync.Mutex
	var errs []string
	// (WebRTC's peers on loopback: the tests' are this machine's)
	o := web.ZeroOptions{Fetcher: reportFetcher{Fetcher: fetch}, Scripts: true, Autoplay: true, RTCLoopbackOnly: true, Download: savedAt, PictureInPicture: func(*web.PiP) {}}
	input := &testInput{}
	if *driver {
		perms, authn := &testPerms{m: map[string]string{}}, &testAuthn{}
		o.Fetcher, o.Capture, o.Permissions = reportFetcher{Fetcher: fetch, perms: perms, input: input, authn: authn}, web.FakeCaptureDevices(), perms
		o.Notifier = noNotifier{}
		o.Speech = systemSpeech() // (heard by nothing: there's no sound output)
		o.Recognizer = deafRecognizer{}
		o.Credentials, o.CredentialPrompt = authn, authn
	}
	echo := os.Getenv("WPTRUN_CONSOLE") != ""
	o.Console = func(level, msg string) {
		if echo {
			fmt.Fprintln(os.Stderr, "console."+level+": "+msg)
		}
		if level == "error" {
			mu.Lock()
			if len(errs) == 5 {
				errs = errs[1:]
			}
			errs = append(errs, strings.ToValidUTF8(msg[:min(len(msg), 300)], ""))
			mu.Unlock()
		}
	}
	z := web.NewZero(o)
	defer z.Close()
	input.mu.Lock()
	input.z = z
	input.mu.Unlock()
	lim := timeout(isLong)
	deadline := start.Add(lim + grace)
	if isHTTPS(u) {
		z.Load(*httpsURL + u)
	} else {
		z.Load(*base + u)
	}
	z.WaitLoaded(lim)
	r := Result{Test: u, Status: "TIMEOUT", Message: "the harness didn't report"}
	for time.Now().Before(deadline) {
		t0 := time.Now()
		input.run(z)
		var st zp.WebState
		z.Update(&st)
		for _, ef := range st.Effects {
			// (the window's part of a pointer lock: there's none here)
			if l, ok := ef.(zp.WebPointerLock); ok && l.On {
				z.PointerLock(zp.WebLocked)
			}
		}
		z.Settle(ts, 800, 600, 50*time.Millisecond)
		if v, err := z.EvalScript("window.__wptResult || ''"); err == nil && v != "" {
			if json.Unmarshal([]byte(v), &r) == nil {
				r.Test = u
			}
			break
		}
		if d := time.Since(t0); d < 20*time.Millisecond {
			time.Sleep(20*time.Millisecond - d)
		}
	}
	if r.Status != "OK" || hasFailure(r) {
		mu.Lock()
		r.Log = errs
		mu.Unlock()
	}
	r.Took = time.Since(start).Seconds()
	return r
}

// timeout is a test's harness timeout, scaled.
func timeout(isLong bool) time.Duration {
	d := short
	if isLong {
		d = long
	}
	return time.Duration(float64(d) * max(*scale, 0.05))
}

func hasFailure(r Result) bool {
	return slices.ContainsFunc(r.Subtests, func(s Subtest) bool { return s.Status != "PASS" })
}

func write(name string, results []Result) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, r := range results {
		enc.Encode(r)
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func read(name string) (map[string]Result, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := map[string]Result{}
	dec := json.NewDecoder(f)
	for {
		var r Result
		if err := dec.Decode(&r); err == io.EOF {
			return m, nil
		} else if err != nil {
			return nil, err
		}
		m[r.Test] = r
	}
}

// summarize prints subtests passed and files' harness statuses by
// directory, and the whole run's.
func summarize(results []Result) {
	type sum struct {
		pass, total int
		status      map[string]int
	}
	sums := map[string]*sum{}
	all := &sum{status: map[string]int{}}
	for _, r := range results {
		parts := strings.Split(strings.TrimPrefix(r.Test, "/"), "/")
		dir := strings.Join(parts[:min(*depth, len(parts)-1)], "/")
		s := sums[dir]
		if s == nil {
			s = &sum{status: map[string]int{}}
			sums[dir] = s
		}
		for _, x := range []*sum{s, all} {
			x.status[r.Status]++
			if r.Status == "SKIP" {
				continue
			}
			for _, st := range r.Subtests {
				x.total++
				if st.Status == "PASS" {
					x.pass++
				}
			}
		}
	}
	dirs := make([]string, 0, len(sums))
	for d := range sums {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	line := func(name string, s *sum) {
		pct := 0.0
		if s.total > 0 {
			pct = 100 * float64(s.pass) / float64(s.total)
		}
		var st []string
		for _, k := range []string{"OK", "ERROR", "TIMEOUT", "PRECONDITION_FAILED", "CRASH", "HANG", "SKIP"} {
			if n := s.status[k]; n > 0 {
				st = append(st, fmt.Sprintf("%s %d", strings.ToLower(k), n))
			}
		}
		fmt.Printf("%-44s %6d/%-6d %5.1f%%   %s\n", name, s.pass, s.total, pct, strings.Join(st, ", "))
	}
	for _, d := range dirs {
		line(cmp.Or(d, "."), sums[d])
	}
	line("all", all)
}

// compare prints what passes now that didn't in the baseline, and what
// doesn't that did.
func compare(name string, results []Result) {
	old, err := read(name)
	if err != nil {
		log.Print("baseline: ", err)
		return
	}
	var fixed, broke []string
	for _, r := range results {
		o, ok := old[r.Test]
		if !ok {
			continue
		}
		was := map[string]string{}
		for _, s := range o.Subtests {
			was[s.Name] = s.Status
		}
		for _, s := range r.Subtests {
			w, ok := was[s.Name]
			switch {
			case !ok:
			case w != "PASS" && s.Status == "PASS":
				fixed = append(fixed, r.Test+" | "+s.Name)
			case w == "PASS" && s.Status != "PASS":
				broke = append(broke, r.Test+" | "+s.Name+": "+s.Status)
			}
		}
		if o.Status == "OK" && r.Status != "OK" && r.Status != "SKIP" {
			broke = append(broke, r.Test+": "+r.Status)
		}
	}
	fmt.Printf("\nagainst %s: %d subtests pass now that didn't, %d don't that did\n", name, len(fixed), len(broke))
	for i, b := range broke {
		if i == 50 {
			fmt.Printf("  ... and %d more\n", len(broke)-50)
			break
		}
		fmt.Println("  broke:", b)
	}
}

// savedAt is where a test's download goes: a file of its own, taken away
// when it's done with.
func savedAt(d *web.Download) string {
	f, err := os.CreateTemp("", "wptrun-download-")
	if err != nil {
		return ""
	}
	f.Close()
	go func() {
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if done, _ := d.State(); done {
				break
			}
		}
		d.Cancel()
		os.Remove(f.Name())
	}()
	return f.Name()
}
