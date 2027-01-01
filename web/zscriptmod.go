package web

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// ES modules: <script type="module">, import maps, import() and
// import.meta. Sobek links and evaluates modules but asks for each one it
// imports synchronously, so a module's whole graph is fetched first (each
// module once a page, its imports at once), then linked and run from what
// was fetched, on the UI thread.
//
// Modules are fetched as the spec has it: another origin's only with the
// server's CORS allowance (without cookies unless crossorigin says
// use-credentials), and only those served as JavaScript.

// moduleMax is the most of one module read, and moduleCount the most
// modules a page loads.
const (
	moduleMax   = scriptMax
	moduleCount = 2000
)

type modLoader struct {
	head atomic.Pointer[http.Header] // a module worker's own script's response's
	e    *scriptEnv

	mu   sync.Mutex
	mods map[string]*modEntry // by key: the URL and type (js.SplitRequest)
	json js.Value             // JSON.parse, as the page finds it
	imap importMap
	n    int // inline modules so far
	// pol, if set, are the policies modules load under, as kind (a
	// worklet's page's, or, for a worker's own script and what that
	// imports, its owner's), not the document's own
	pol  *pagePolicy
	kind string
	// mapsDone is closed once the import maps the parser has yet to come
	// to (mapsLeft; of those looked ahead at) are in: modules asked for
	// ahead of it wait for them to resolve what they import (UI thread;
	// nil: none to come)
	mapsDone chan struct{}
	mapsLeft int
}

// mapMet notes that the parser came to an import map, or (all) to its end.
func (l *modLoader) mapMet(all bool) {
	if l.mapsDone == nil {
		return
	}
	if l.mapsLeft--; all || l.mapsLeft <= 0 {
		close(l.mapsDone)
		l.mapsDone = nil
	}
}

type modEntry struct {
	url    string // (where it came from, after redirects; an inline one's document's base)
	name   string // what errors call its source
	at     [2]int // where an inline one starts in its page
	inline bool
	o      fetchOpts
	policy string           // the referrer policy it came with
	typ    string           // what it was imported as, if not a script ("json", "css", "text")
	src    string           // (then) its text
	parsed *js.ParsedModule // (parsed off the UI thread)
	mod    *js.Module       // compiled, on the UI thread, when first linked
	deps   []string         // what it imports, resolved
	err    error            // it couldn't be fetched
	bad    error            // it was, but it isn't one: its source is wrong, or asks for what can't be
	thrown *js.Exception    // that as an exception, the same one each time
	done   chan struct{}
}

// scriptRef is what's kept with a script's code for its import()s, and
// those of what it evals: what they're relative to ("" its document's
// base, whatever that is then), and how they're fetched.
type scriptRef struct {
	base string
	o    fetchOpts
}

// noBase is a scriptRef's base for one of another origin's that didn't
// allow it: nothing's relative to it.
const noBase = "about:blank"

func newModLoader(e *scriptEnv) *modLoader {
	l := &modLoader{e: e, mods: map[string]*modEntry{}}
	vm := e.vm
	l.json = vm.Global().Get("JSON").Object().Get("parse")
	vm.SetImportMeta(func(m *js.Module, meta *js.Object) {
		if v, ok := m.HostData.(js.Value); ok { // (valueModule's)
			meta.Set("value", v)
			return
		}
		u := l.baseOf(m)
		meta.Set("url", js.Str(u))
		meta.SetOperation("resolve", 1, func(c js.Call) js.Value {
			r, err := l.resolve(c.Arg(0).String(), u)
			if err != nil {
				panic(vm.TypeError("%s", err.Error()))
			}
			return js.Str(r)
		})
	})
	vm.SetModuleResolver(l.resolveHost)
	vm.SetDynamicImporter(func(ref *js.Module, host any, spec string, done func(*js.Module, error)) {
		if e.worker != nil && e.worker.service {
			e.post(func() {
				e.guard("import()", func() error {
					done(nil, errors.New("import() is disallowed on ServiceWorkerGlobalScope by the HTML specification. See https://github.com/w3c/ServiceWorker/issues/1356."))
					return vm.RunJobs()
				})
			})
			return
		}
		o := fetchOpts{imported: true}
		base := l.e.resolve("")
		if r, ok := host.(*scriptRef); ok {
			o.nonce, o.credentials, o.omit, o.policy = r.o.nonce, r.o.credentials, r.o.omit, r.o.policy
			if r.base != "" {
				base = r.base
			}
			if r.base != "" && r.base != noBase {
				o.from, _ = url.Parse(r.base)
			}
		}
		u, err := l.request(spec, base)
		finish := func(err error) {
			e.guard("import()", func() error {
				if err == nil {
					err = l.broken(u)
				}
				if err != nil {
					done(nil, err)
				} else {
					done(l.compiled(u))
				}
				return vm.RunJobs()
			})
		}
		if err != nil {
			if _, ok := err.(*unresolved); ok {
				err = fmt.Errorf("Failed to resolve module specifier '%s'", spec)
			}
			done(nil, err)
			return
		}
		if at := mustParse(u); at != nil && at.Scheme == "blob" {
			// (one revoked just now isn't one, though what was under way has it)
			if _, err := l.entry(u); err != nil {
				if b, ok := blobAt(at); !ok || !b.alive() {
					done(nil, fmt.Errorf("Failed to fetch dynamically imported module: %s", u))
					return
				}
			}
		}
		if l.here(u) {
			// (nothing to wait for: a microtask)
			e.inMicrotask(func() {
				if err := l.broken(u); err != nil {
					done(nil, err)
				} else {
					done(l.compiled(u))
				}
			})
			return
		}
		go func() {
			err := l.graph(u, o)
			e.post(func() {
				if err != nil {
					e.log("error", err.Error())
					shown, _ := js.SplitRequest(u)
					err = fmt.Errorf("Failed to fetch dynamically imported module: %s", shown)
				}
				finish(err)
			})
		}()
	})
	return l
}

// here says whether the module at u and all it imports have come, and
// could be fetched.
func (l *modLoader) here(u string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := map[string]bool{}
	var all func(u string) bool
	all = func(u string) bool {
		if seen[u] {
			return true
		}
		seen[u] = true
		m := l.mods[u]
		if m == nil {
			return false
		}
		select {
		case <-m.done:
		default:
			return false
		}
		return m.err == nil && !slices.ContainsFunc(m.deps, func(d string) bool { return !all(d) })
	}
	return all(u)
}

// baseOf is what a script or module's imports are relative to: a
// module's URL, or the document's base.
func (l *modLoader) baseOf(ref *js.Module) string {
	if ref != nil {
		if r, ok := ref.HostData.(*scriptRef); ok {
			return r.base
		}
	}
	return l.e.resolve("")
}

// entry is the module at u, fetched and parsed (nil if it wasn't
// asked for, or isn't yet).
func (l *modLoader) entry(u string) (*modEntry, error) {
	l.mu.Lock()
	m := l.mods[u]
	l.mu.Unlock()
	if m == nil {
		return nil, fmt.Errorf("module %s wasn't loaded", u)
	}
	select {
	case <-m.done:
	default:
		return nil, fmt.Errorf("module %s is still loading", u)
	}
	if m.err != nil {
		return nil, m.err
	}
	return m, nil
}

// broken is what's wrong with the first of the module at u and all it
// imports (fetched, all) that isn't one after all (UI thread).
func (l *modLoader) broken(u string) error {
	_, err := l.firstBroken(u)
	return err
}

func (l *modLoader) firstBroken(u string) (at *modEntry, err error) {
	seen := map[string]bool{}
	var walk func(u string) error
	walk = func(u string) error {
		if seen[u] {
			return nil
		}
		seen[u] = true
		if _, err := l.compiled(u); err != nil {
			at, _ = l.entry(u)
			return err
		}
		m, _ := l.entry(u)
		for _, d := range m.deps {
			if err := walk(d); err != nil {
				return err
			}
		}
		return nil
	}
	err = walk(u)
	return at, err
}

// compiled is the module at u, compiled in e's runtime (on the UI
// thread), once.
func (l *modLoader) compiled(u string) (*js.Module, error) {
	m, err := l.entry(u)
	if err != nil {
		return nil, err
	}
	if m.bad != nil {
		if m.thrown == nil {
			m.thrown = l.e.vm.ModuleError(m.bad, m.at[0], m.at[1])
		}
		return nil, m.thrown
	}
	if m.mod == nil {
		var mod *js.Module
		if m.typ != "" {
			mod, err = l.valueModule(m)
		} else {
			if mod, err = l.e.vm.CompileParsed(m.parsed); err == nil {
				o := m.o
				o.policy = cmp.Or(m.policy, o.policy)
				r := &scriptRef{base: m.url, o: o}
				mod.HostData = r
				mod.SetHost(r)
				if m.at[0] > 0 {
					mod.SetStart(m.at[0], m.at[1])
				}
			}
		}
		if err != nil {
			m.bad = err
			return l.compiled(u)
		}
		m.mod = mod
	}
	return m.mod, nil
}

// valueModule is a module that isn't a script: its one export, default,
// is what m's text is (JSON's value, a style sheet, or the text).
func (l *modLoader) valueModule(m *modEntry) (*js.Module, error) {
	vm := l.e.vm
	v := js.Str(m.src)
	switch m.typ {
	case "json":
		p, err := vm.Call(l.json, js.Undefined, v)
		if err != nil {
			return nil, err
		}
		v = p
	case "css":
		c := vm.Global().Get("CSSStyleSheet")
		o, err := vm.Construct(c)
		if err != nil {
			return nil, err
		}
		if _, err := vm.Call(o.Get("replaceSync"), o.Value(), v); err != nil {
			return nil, err
		}
		if _, err := vm.Call(l.e.hostObj.Get("sheetBase"), js.Undefined, o.Value(), js.Str(m.url)); err != nil {
			return nil, err
		}
		v = o.Value()
	}
	mod, err := vm.CompileModule(m.name, "export default import.meta.value;")
	if err == nil {
		mod.HostData = v
	}
	return mod, err
}

// resolveHost is the runtime's resolver (on the UI thread): modules
// already fetched, by the specifier resolved against the one importing
// it.
func (l *modLoader) resolveHost(ref *js.Module, spec string) (*js.Module, error) {
	u, err := l.request(spec, l.baseOf(ref))
	if err != nil {
		return nil, err
	}
	return l.compiled(u)
}

// request is the key of the module that a request (js.SplitRequest) from
// the module at base asks for.
func (l *modLoader) request(req, base string) (string, error) {
	spec, typ := js.SplitRequest(req)
	u, err := l.resolve(spec, base)
	if err != nil || req == spec {
		return u, err
	}
	if typ == "css" && l.e.worker != nil {
		return "", errors.New("CSS modules can't be loaded in a worker")
	}
	switch typ {
	case "json", "css", "text":
		return u + req[len(spec):], nil
	}
	return "", fmt.Errorf(`"%s" is not a valid module type.`, strings.Trim(typ, "\x01"))
}

// fetchOpts is how a script or module graph is fetched: a crossorigin attribute's
// say (cors: it has one; a module's always are), its referrerpolicy's and
// its integrity's.
type fetchOpts struct {
	cors, credentials bool
	omit              bool     // no credentials, even for its own origin's
	outside           *url.URL // a worker's module and what it imports are fetched as its owner's page would (nil: as its own)
	stays             bool     // it mustn't be redirected to another origin (a worker's own)
	dest              string   // what it's for, with what it imports ("": a page's script)
	hinted            bool     // by a <link rel=modulepreload>
	blocking          bool     // the page isn't shown till it's run
	imported          bool     // by a module, or import(): not a <script>'s own
	policy, integrity string
	charset           string // the attribute's: a classic one's encoding, if its response doesn't say
	nonce             string
	from              *url.URL        // the module that imports it (nil: the page)
	maps              <-chan struct{} // import maps to wait for (nil: none)
}

// scriptOpts are <script> n's.
func scriptOpts(n *dom.Node) fetchOpts {
	cred, cors := imgCORS(n)
	sum := n.Attr("integrity")
	if sum == "" && n.HasAttr("integrity") {
		sum = " " // (it says there's none: an import map's isn't used)
	}
	return fetchOpts{blocking: has(dom.Keywords(n.Attr("blocking")), "render"), cors: cors, credentials: cred, policy: parseReferrerPolicy([]string{n.Attr("referrerpolicy")}), integrity: sum, nonce: policyNonce(n), charset: n.Attr("charset")}
}

// moduleDirective is the directive a module of type typ loads under.
func moduleDirective(typ string) string {
	switch typ {
	case "css":
		return "style-src-elem"
	case "json", "text":
		return "connect-src"
	}
	return "script-src-elem"
}

// graph fetches the module at u and all it imports (from any goroutine),
// and says whether any couldn't be fetched. (What's wrong with those that
// were is broken's to say.)
func (l *modLoader) graph(u string, o fetchOpts) error {
	defer l.e.z.tl.span("modules", u, time.Now())
	seen := map[string]bool{}
	var walk func(u string, o fetchOpts) error
	walk = func(u string, o fetchOpts) error {
		if seen[u] {
			return nil
		}
		seen[u] = true
		m := l.start(u, o)
		select {
		case <-m.done:
		case <-l.e.ctx.Done():
			return l.e.ctx.Err()
		}
		if m.err != nil {
			return m.err
		}
		// Start them all, then wait for each.
		o.integrity, o.imported, o.stays, o.policy = "", true, false, cmp.Or(m.policy, o.policy)
		o.from, _ = url.Parse(m.url)
		for _, d := range m.deps {
			l.start(d, o)
		}
		for _, d := range m.deps {
			if err := walk(d, o); err != nil {
				return err
			}
		}
		return nil
	}
	// (Parsed here, off the UI thread; compiled and linked on it.)
	return walk(u, o)
}

// inline parses an inline module and fetches what it imports, from any
// goroutine: base is the document's then, name what it's called and at
// where it starts in that.
func (l *modLoader) inline(src, base, name string, at [2]int, o fetchOpts) (string, error) {
	l.mu.Lock()
	l.n++
	u := fmt.Sprintf("inline module %d", l.n)
	l.mu.Unlock()
	l.begin(u, &modEntry{inline: true, url: base, name: name, at: at, src: src}, o)
	return u, l.graph(u, o)
}

// start begins fetching a module, once.
func (l *modLoader) start(u string, o fetchOpts) *modEntry {
	m := &modEntry{}
	m.url, m.typ = js.SplitRequest(u)
	return l.begin(u, m, o)
}

// begin is start of m, or of what's u's already.
func (l *modLoader) begin(u string, m *modEntry, o fetchOpts) *modEntry {
	l.mu.Lock()
	if m := l.mods[u]; m != nil {
		l.mu.Unlock()
		return m
	}
	m.done, m.o = make(chan struct{}), o
	l.mods[u] = m
	tooMany := len(l.mods) > moduleCount
	l.mu.Unlock()
	go func() {
		defer close(m.done)
		if tooMany {
			m.err = errors.New("too many modules")
			return
		}
		src := m.src
		if !m.inline {
			if o.integrity == "" {
				l.mu.Lock()
				o.integrity = l.imap.integrity[m.url]
				l.mu.Unlock()
			}
			src, m.url, m.policy, m.err = l.fetch(m.url, m.typ, o)
			if m.name = m.url; m.err != nil {
				// (asked for again, it's fetched again)
				l.mu.Lock()
				delete(l.mods, u)
				l.mu.Unlock()
				return
			}
		}
		if m.typ != "" {
			m.src = strings.TrimPrefix(src, "\ufeff")
			return
		}
		m.src = ""
		pm, err := js.ParseModule(m.name, src)
		if err != nil {
			m.bad = err
			return
		}
		if o.maps != nil && len(pm.Requests()) > 0 {
			select {
			case <-o.maps:
			case <-l.e.ctx.Done():
				m.err = l.e.ctx.Err()
				return
			}
		}
		for _, spec := range pm.Requests() {
			d, err := l.request(spec, m.url)
			if err != nil {
				m.bad, m.deps = err, nil
				return
			}
			m.deps = append(m.deps, d)
		}
		l.mu.Lock()
		m.parsed = pm
		l.mu.Unlock()
	}()
	return m
}

// fetch fetches a module's text: at is where from in the end, and policy
// the referrer policy it came with, if any.
func (l *modLoader) fetch(us, typ string, o fetchOpts) (src, at, policy string, err error) {
	if v := l.e.swVer; v != nil && !strings.HasPrefix(us, "blob:") && !strings.HasPrefix(us, "data:") {
		if us == v.scriptURL.String() {
			return strings.ToValidUTF8(strings.TrimPrefix(string(v.src), "\ufeff"), "\ufffd"), us, v.policy, nil
		}
		return v.imports.module(us, func() (string, string, string, error) { return l.fetchNow(us, typ, o) })
	}
	return l.fetchNow(us, typ, o)
}

func (l *modLoader) fetchNow(us, typ string, o fetchOpts) (src, at, policy string, err error) {
	u, err := url.Parse(us)
	if err != nil {
		return "", us, "", err
	}
	if u.Scheme == "file" && (l.e.d.url == nil || l.e.d.url.Scheme != "file") {
		return "", us, "", errors.New("pages can't load files")
	}
	pol, kind := l.pol, l.kind
	if pol == nil {
		pol, kind = l.e.d.pol.Load(), moduleDirective(typ)
	}
	if o.imported && !pol.script(kind, u, o.nonce) {
		return "", us, "", fmt.Errorf("%s: %w", us, errPolicy)
	}
	hop := pol.hop(kind, u)
	if o.stays {
		hop = staysAt(u, hop)
	}
	by := cmp.Or(o.outside, l.e.d.url)
	page := origin(by)
	cross := origin(u) != page && u.Scheme != "blob"
	h := http.Header{"Accept": {cmp.Or(map[string]string{"json": "application/json,*/*;q=0.5", "css": "text/css,*/*;q=0.1", "text": "text/plain,*/*;q=0.5"}[typ], "*/*")}}
	if cross {
		h.Set("Origin", page)
	}
	ctx, cancel := context.WithTimeout(l.e.ctx, loadLimit)
	defer cancel()
	what := ""
	if o.hinted {
		what = "other"
	}
	creds := ""
	if o.credentials {
		creds = "include"
	}
	dest, bare := cmp.Or(map[string]string{"css": "style"}[typ], typ, o.dest, "script"), false
	mode := "cors"
	if o.stays {
		mode = "same-origin"
	}
	if v := l.e.swVer; v != nil {
		if dest, bare = "serviceworker", true; v.imports.fresh {
			h.Set("Cache-Control", "max-age=0")
		}
		h.Set("Origin", page)
	}
	r, err := fetchVia(ctx, l.e.z.fetch, &Request{URL: u, bare: bare, creds: creds, by: what, blocking: o.blocking, Header: h, Referrer: cmp.Or(o.from, by), Initiator: by, ReferrerPolicy: o.policy, Anonymous: o.omit || cross && !o.credentials, Dest: dest, Mode: mode, integrity: o.integrity, refuse: hop})
	if err != nil {
		return "", us, "", err
	}
	defer r.Body.Close()
	if r.Status < 200 || r.Status >= 300 {
		return "", us, "", fmt.Errorf("%s: status %d", us, r.Status)
	}
	if cross && u.Scheme != "data" && r.swType == "" && !corsAllowed(r.Header, page, o.credentials) {
		return "", us, "", fmt.Errorf("%s: the server didn't allow it (CORS)", us)
	}
	web := map[string]bool{"http": true, "https": true, "blob": true, "data": true}[u.Scheme]
	if !moduleType(typ, r.ContentType) || web && typ == "" && r.ContentType == "" {
		return "", us, "", fmt.Errorf("Failed to load module script: Expected a %s module script but the server responded with a MIME type of %q. Strict MIME type checking is enforced for module scripts per HTML spec. (%s)",
			map[string]string{"": "JavaScript", "json": "JSON", "css": "CSS"}[typ], r.ContentType, us)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, moduleMax+1))
	if err != nil {
		return "", us, "", err
	}
	if len(b) > moduleMax {
		return "", us, "", fmt.Errorf("%s: too big", us)
	}
	if !sriOK(o.integrity, b) {
		return "", us, "", errIntegrity
	}
	if w := l.e.worker; w != nil && w.url != nil && us == w.url.String() && strings.HasPrefix(us, "http") {
		l.head.Store(&r.Header)
	}
	at = us
	if r.URL != nil && r.URL.Scheme != "data" && r.URL.Scheme != "blob" {
		x := *r.URL
		x.Fragment, x.RawFragment = u.Fragment, u.RawFragment
		at = x.String()
	}
	src, _, _, _ = decodeText("utf-8", bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), false, 0) // (whatever it says it is)
	return src, at, parseReferrerPolicy(r.Header.Values("Referrer-Policy")), nil
}

var jsonMIME = regexp.MustCompile("^\\s*[-!#$%&'*+.^_`|~0-9a-z]+/[-!#$%&'*+.^_`|~0-9a-z]*\\+json\\s*(;|$)")

// moduleType says whether a module of type typ may be served as ct.
func moduleType(typ, ct string) bool {
	t, _, _ := mime.ParseMediaType(ct)
	switch typ {
	case "json":
		return t == "application/json" || t == "text/json" || jsonMIME.MatchString(strings.ToLower(ct))
	case "css":
		return t == "text/css"
	case "text":
		return true
	}
	return jsType(ct)
}

// jsType says whether a MIME type is JavaScript's (an empty one passes,
// as files and some servers send none).
func jsType(ct string) bool {
	if ct == "" {
		return true
	}
	t, _, _ := strings.Cut(ct, ";") // (its parameters don't matter, however they're written)
	t = strings.ToLower(strings.TrimSpace(t))
	switch t {
	case "application/ecmascript", "application/javascript", "application/x-ecmascript", "application/x-javascript",
		"text/ecmascript", "text/jscript", "text/livescript", "text/x-ecmascript", "text/x-javascript":
		return true
	}
	return strings.HasPrefix(t, "text/javascript")
}

// unfit is why the module at u can't be run: it, or one it needs,
// doesn't parse, or they don't fit together.
func (l *modLoader) unfit(u string) (out error) {
	if x, err := l.firstBroken(u); x != nil {
		return err
	}
	l.e.guardFor(l.e.runLimit, u, func() error {
		var mod *js.Module
		if mod, out = l.compiled(u); out == nil {
			out = l.e.vm.LinkModule(mod)
		}
		return nil
	})
	return out
}

// run links and evaluates the module at u (already fetched), on the UI
// thread. The page hears what's wrong with it, or what it throws, as of
// other scripts; the error is that (broken: it didn't get to run).
func (l *modLoader) run(u string) (out error, broken bool) {
	e := l.e
	name := u
	if m, _ := l.entry(u); m != nil {
		name = m.name
	}
	x, out := l.firstBroken(u)
	if x != nil {
		name = x.name // (it's told of as that one's)
	}
	e.guardFor(e.runLimit, name, func() error {
		broken = true
		if ex, ok := out.(*js.Exception); ok {
			file, line, col := thrownAt(ex)
			e.reportEx(ex, name, cmp.Or(file, name), line, col)
			return nil
		}
		mod, err := l.compiled(u)
		if err == nil {
			err = e.vm.LinkModule(mod)
		}
		if out = err; err != nil {
			return err
		}
		broken = false
		p, err := e.vm.EvaluateModule(mod)
		if out = err; err != nil {
			return err
		}
		if st, v := e.vm.PromiseState(p); st == "rejected" {
			out = e.vm.ExceptionOf(v)
		}
		e.vm.OnSettled(p, func(v js.Value, rejected bool) {
			if rejected {
				ex := e.vm.ExceptionOf(v)
				file, line, col := thrownAt(ex)
				e.reportEx(ex, name, file, line, col)
			}
		})
		return nil
	})
	if !e.vm.Running() {
		e.guardFor(e.runLimit, "a microtask", e.vm.RunJobs)
	}
	return out, broken
}

// awaits says whether the module at u (linked), or one it imports, has a
// top-level await.
func (l *modLoader) awaits(u string) bool {
	seen := map[string]bool{}
	var walk func(u string) bool
	walk = func(u string) bool {
		if seen[u] {
			return false
		}
		seen[u] = true
		m, _ := l.entry(u)
		return m != nil && (m.mod != nil && m.mod.Awaits() || slices.ContainsFunc(m.deps, walk))
	}
	return walk(u)
}

// promiseError is what a rejected promise was rejected with (v), as an
// error.
func promiseError(v js.Value) error {
	if o := v.Object(); o != nil {
		// A JS Error: its stack has the message and where.
		if s := o.Get("stack"); s.IsString() {
			return errors.New(s.String())
		}
	}
	return errors.New(v.String())
}

// ---------------------------------------------------------- import maps --

// importMap is a page's <script type="importmap">s, merged.
type importMap struct {
	imports map[string]string            // specifier (or prefix ending /) → URL
	scopes  map[string]map[string]string // scope URL prefix → its imports
	// integrity is what the module at a URL is to be, as integrity="" has it
	integrity map[string]string
	used      map[moduleRef]bool // what's been resolved so far
}

// addImportMap adds an import map's JSON, resolved against base.
func (l *modLoader) addImportMap(src, base string) error {
	fail := func(kind, why string) error { return l.e.vm.Error(kind, "%s", "Failed to parse import map: "+why) }
	var top any
	if err := json.Unmarshal([]byte(src), &top); err != nil {
		return fail("SyntaxError", "invalid JSON")
	}
	raw, ok := top.(map[string]any)
	if !ok {
		return fail("TypeError", "not an object")
	}
	part := func(m map[string]any, k, name string) (map[string]any, error) {
		v, ok := m[k]
		if !ok {
			return nil, nil
		}
		o, ok := v.(map[string]any)
		if !ok {
			return nil, fail("TypeError", strconv.Quote(name)+" top-level key must be a JSON object.")
		}
		return o, nil
	}
	norm := func(m map[string]any) map[string]string { // ("": it's to resolve to nothing)
		out := map[string]string{}
		for k, v := range m {
			if k == "" {
				continue
			}
			to, _ := v.(string)
			if key, err := resolveURL(k, base); err == nil && urlLike(k) {
				k = key
			}
			r, err := "", error(nil)
			if urlLike(to) {
				r, err = resolveURL(to, base)
			}
			if err != nil || strings.HasSuffix(k, "/") && !strings.HasSuffix(r, "/") {
				r = ""
			}
			out[k] = r
		}
		return out
	}
	imports, err := part(raw, "imports", "imports")
	if err != nil {
		return err
	}
	in, err := part(raw, "scopes", "scopes")
	if err != nil {
		return err
	}
	scopes := map[string]map[string]string{}
	for s := range in {
		m, err := part(in, s, s)
		if err != nil {
			return err
		}
		if su, err := resolveURL(s, base); err == nil {
			scopes[su] = norm(m)
		}
	}
	sums, err := part(raw, "integrity", "integrity")
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.imap.imports == nil {
		l.imap.imports, l.imap.scopes, l.imap.integrity = map[string]string{}, map[string]map[string]string{}, map[string]string{}
	}
	// Rules already there win, and so does what's been resolved without.
	merge := func(to, from map[string]string, scope string) {
		for k, v := range from {
			_, had := to[k]
			for r := range l.imap.used {
				if (scope == "" || r.base == scope || strings.HasSuffix(scope, "/") && strings.HasPrefix(r.base, scope)) &&
					(r.key == k || strings.HasSuffix(k, "/") && strings.HasPrefix(r.key, k) && (r.bare || specialURL(r.key))) {
					had = true
				}
			}
			if !had {
				to[k] = v
			}
		}
	}
	for s, m := range scopes {
		if l.imap.scopes[s] == nil {
			l.imap.scopes[s] = map[string]string{}
		}
		merge(l.imap.scopes[s], m, s)
	}
	merge(l.imap.imports, norm(imports), "")
	for k, v := range sums {
		v, ok := v.(string)
		if !ok || !urlLike(k) {
			continue
		}
		if u, err := resolveURL(k, base); err == nil {
			if _, had := l.imap.integrity[u]; !had {
				l.imap.integrity[u] = v
			}
		}
	}
	return nil
}

// moduleRef is a specifier that's been resolved: key is it (as a URL, if
// it isn't bare), from base.
type moduleRef struct {
	base, key string
	bare      bool
}

// specialURL says whether u's scheme is one of the URL standard's special
// ones.
func specialURL(u string) bool {
	s, _, _ := strings.Cut(u, ":")
	return slices.Contains([]string{"http", "https", "ws", "wss", "ftp", "file"}, s)
}

// urlLike says whether a specifier is a URL or a path (not bare).
func urlLike(s string) bool {
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme != "" && len(u.Scheme) > 1 // not a drive letter
}

func resolveURL(s, base string) (string, error) {
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	if b.Opaque != "" && !strings.HasPrefix(s, "#") {
		if u, err := url.Parse(s); err != nil || u.Scheme == "" {
			return "", errors.New("nothing's relative to " + b.Scheme + ": addresses")
		}
	}
	u, err := refURL(b, s)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// unresolved is a specifier that names no module, and why.
type unresolved struct{ spec, why string }

func (x *unresolved) Error() string {
	return `Failed to resolve module specifier "` + x.spec + `". ` + x.why
}

// resolve resolves a module specifier imported by the module (or
// document) at base: by the import map, then as a URL.
func (l *modLoader) resolve(spec, base string) (string, error) {
	asURL := ""
	if urlLike(spec) {
		r, err := resolveURL(spec, base)
		if err != nil {
			return "", &unresolved{spec, "Invalid relative url or base scheme isn't hierarchical."}
		}
		asURL = r
	}
	key := spec
	if asURL != "" {
		key = asURL
	}
	l.mu.Lock()
	var scopes []string
	for s := range l.imap.scopes {
		if strings.HasSuffix(s, "/") && strings.HasPrefix(base, s) || base == s {
			scopes = append(scopes, s)
		}
	}
	// The most specific scope first.
	sort.Slice(scopes, func(i, j int) bool { return len(scopes[i]) > len(scopes[j]) })
	maps := make([]map[string]string, 0, len(scopes)+1)
	if l.imap.used == nil {
		l.imap.used = map[moduleRef]bool{}
	}
	l.imap.used[moduleRef{base, key, asURL == ""}] = true
	for _, s := range scopes {
		maps = append(maps, l.imap.scopes[s])
	}
	maps = append(maps, l.imap.imports)
	l.mu.Unlock()
	for _, m := range maps {
		if r, as, ok := mapLookup(m, key); ok {
			if r == "" {
				return "", &unresolved{spec, fmt.Sprintf(`Import Map: "%s" matches with "%s" but is blocked by a null value`, key, as)}
			}
			return r, nil
		}
	}
	if asURL == "" {
		return "", &unresolved{spec, `Relative references must start with either "/", "./", or "../".`}
	}
	return asURL, nil
}

// mapLookup finds a specifier in imports: exactly, or by its longest
// prefix ending in / (as: "" is what's blocked).
func mapLookup(m map[string]string, key string) (to, as string, ok bool) {
	if r, ok := m[key]; ok {
		return r, key, true
	}
	best := ""
	for k := range m {
		if strings.HasSuffix(k, "/") && strings.HasPrefix(key, k) && len(k) > len(best) && (specialURL(key) || !strings.Contains(key, ":")) {
			best = k
		}
	}
	if best == "" {
		return "", "", false
	}
	if m[best] == "" {
		return "", best, true
	}
	return m[best] + key[len(best):], best, true
}
