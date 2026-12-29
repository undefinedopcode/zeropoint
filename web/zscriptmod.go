package web

import (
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
	"sort"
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
	url     string // (where it came from, after redirects)
	inline  bool
	typ     string           // what it was imported as, if not a script ("json", "css", "text")
	src     string           // (then) its text
	parsed  *js.ParsedModule // (parsed off the UI thread)
	mod     *js.Module       // compiled, on the UI thread, when first linked
	deps    []string         // what it imports, resolved
	err     error
	missing bool // (the error: it couldn't be fetched)
	done    chan struct{}
}

func newModLoader(e *scriptEnv) *modLoader {
	l := &modLoader{e: e, mods: map[string]*modEntry{}}
	vm := e.vm
	l.json = vm.Global().Get("JSON").Object().Get("parse")
	vm.SetImportMeta(func(m *js.Module, meta *js.Object) {
		if v, ok := m.HostData.(js.Value); ok { // (valueModule's)
			meta.Set("value", v)
			return
		}
		u := m.Name
		shown, _, _ := strings.Cut(u, "#module-") // an inline one's is the page's
		meta.Set("url", js.Str(shown))
		meta.Set("resolve", vm.ToValue(func(c js.Call) js.Value {
			r, err := l.resolve(c.Arg(0).String(), u)
			if err != nil {
				panic(vm.TypeError("%s", err.Error()))
			}
			return js.Str(r)
		}))
	})
	vm.SetModuleResolver(l.resolveHost)
	vm.SetDynamicImporter(func(ref *js.Module, spec string, done func(*js.Module, error)) {
		if e.worker != nil && e.worker.service {
			e.post(func() {
				e.guard("import()", func() error {
					done(nil, errors.New("import() is disallowed on ServiceWorkerGlobalScope by the HTML specification. See https://github.com/w3c/ServiceWorker/issues/1356."))
					return vm.RunJobs()
				})
			})
			return
		}
		base := l.baseOf(ref)
		var from *url.URL
		if ref != nil && !strings.Contains(ref.Name, "#module-") {
			from, _ = url.Parse(ref.Name)
		}
		u, err := l.request(spec, base)
		finish := func(err error) {
			e.guard("import()", func() error {
				if err != nil {
					done(nil, err)
				} else {
					done(l.compiled(u))
				}
				return vm.RunJobs()
			})
		}
		if err != nil {
			// Settled as a task, as a fetch failing would be.
			e.post(func() { finish(err) })
			return
		}
		go func() {
			err := l.graph(u, fetchOpts{from: from, imported: true})
			e.post(func() {
				if err != nil && !js.IsSyntaxError(err) {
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

// baseOf is what a script or module's imports are relative to: a
// module's URL, or the document's base.
func (l *modLoader) baseOf(ref *js.Module) string {
	if ref != nil && ref.Name != "" {
		return ref.Name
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

// compiled is the module at u, compiled in e's runtime (on the UI
// thread), once.
func (l *modLoader) compiled(u string) (*js.Module, error) {
	m, err := l.entry(u)
	if err != nil {
		return nil, err
	}
	if m.mod == nil {
		var mod *js.Module
		if m.typ != "" {
			mod, err = l.valueModule(m)
		} else {
			mod, err = l.e.vm.CompileParsed(m.parsed)
		}
		if err != nil {
			return nil, err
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
		v = o.Value()
	}
	mod, err := vm.CompileModule(m.url, "export default import.meta.value;")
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
	return "", fmt.Errorf("%q is not a valid module type.", typ)
}

// fetchOpts is how a script or module graph is fetched: a crossorigin attribute's
// say (cors: it has one; a module's always are), its referrerpolicy's and
// its integrity's.
type fetchOpts struct {
	cors, credentials bool
	imported          bool // by a module, or import(): not a <script>'s own
	policy, integrity string
	charset           string // the attribute's: a classic one's encoding, if its response doesn't say
	nonce             string
	from              *url.URL        // the module that imports it (nil: the page)
	maps              <-chan struct{} // import maps to wait for (nil: none)
}

// scriptOpts are <script> n's.
func scriptOpts(n *dom.Node) fetchOpts {
	cred, cors := imgCORS(n)
	return fetchOpts{cors: cors, credentials: cred, policy: parseReferrerPolicy([]string{n.Attr("referrerpolicy")}), integrity: n.Attr("integrity"), nonce: policyNonce(n), charset: n.Attr("charset")}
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
// and says whether any failed.
func (l *modLoader) graph(u string, o fetchOpts) error {
	defer l.e.z.tl.span("modules", u, time.Now())
	seen := map[string]bool{}
	var walk func(u string, o fetchOpts) error
	walk = func(u string, o fetchOpts) error {
		if seen[u] {
			return nil
		}
		seen[u] = true
		m := l.start(u, "", o)
		select {
		case <-m.done:
		case <-l.e.ctx.Done():
			return l.e.ctx.Err()
		}
		if m.err != nil {
			return m.err
		}
		// Start them all, then wait for each.
		o.integrity, o.imported = "", true
		if !m.inline {
			o.from, _ = url.Parse(m.url)
		}
		for _, d := range m.deps {
			l.start(d, "", o)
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
// goroutine: base is the document's then.
func (l *modLoader) inline(src, base string, o fetchOpts) (string, error) {
	l.mu.Lock()
	l.n++
	u := base + fmt.Sprintf("#module-%d", l.n)
	l.mu.Unlock()
	m := l.start(u, src, o)
	<-m.done
	if m.err != nil {
		return u, m.err
	}
	return u, l.graph(u, o)
}

// start begins fetching (or parsing, src given) a module, once.
func (l *modLoader) start(u, src string, o fetchOpts) *modEntry {
	l.mu.Lock()
	if m := l.mods[u]; m != nil {
		l.mu.Unlock()
		return m
	}
	m := &modEntry{done: make(chan struct{}), inline: src != ""}
	m.url, m.typ = js.SplitRequest(u)
	l.mods[u] = m
	tooMany := len(l.mods) > moduleCount
	l.mu.Unlock()
	go func() {
		defer close(m.done)
		if tooMany {
			m.err = errors.New("too many modules")
			return
		}
		if src == "" {
			src, m.url, m.err = l.fetch(m.url, m.typ, o)
			if m.missing = m.err != nil; m.missing {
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
		pm, err := js.ParseModule(m.url, src)
		if err != nil {
			m.err = err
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
				m.err = err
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

// fetch fetches a module's text.
func (l *modLoader) fetch(us, typ string, o fetchOpts) (src, at string, err error) {
	u, err := url.Parse(us)
	if err != nil {
		return "", us, err
	}
	if u.Scheme == "file" && (l.e.d.url == nil || l.e.d.url.Scheme != "file") {
		return "", us, errors.New("pages can't load files")
	}
	pol, kind := l.pol, l.kind
	if pol == nil {
		pol, kind = l.e.d.pol.Load(), moduleDirective(typ)
	}
	if o.imported && !pol.script(kind, u, o.nonce) {
		return "", us, fmt.Errorf("%s: %w", us, errPolicy)
	}
	page := origin(l.e.d.url)
	cross := origin(u) != page && u.Scheme != "blob"
	h := http.Header{"Accept": {cmp.Or(map[string]string{"json": "application/json,*/*;q=0.5", "css": "text/css,*/*;q=0.1"}[typ], "*/*")}}
	if cross {
		h.Set("Origin", page)
	}
	ctx, cancel := context.WithTimeout(l.e.ctx, loadLimit)
	defer cancel()
	r, err := fetchVia(ctx, l.e.z.fetch, &Request{URL: u, Header: h, Referrer: cmp.Or(o.from, l.e.d.url), Initiator: l.e.d.url, ReferrerPolicy: o.policy, Anonymous: cross && !o.credentials, Dest: cmp.Or(map[string]string{"css": "style"}[typ], typ, "script"), Mode: "cors", integrity: o.integrity, refuse: pol.hop(kind, u)})
	if err != nil {
		return "", us, err
	}
	defer r.Body.Close()
	if r.Status < 200 || r.Status >= 300 {
		return "", us, fmt.Errorf("%s: status %d", us, r.Status)
	}
	if cross && u.Scheme != "data" && !corsAllowed(r.Header, page, o.credentials) {
		return "", us, fmt.Errorf("%s: the server didn't allow it (CORS)", us)
	}
	if !moduleType(typ, r.ContentType) {
		return "", us, fmt.Errorf("Failed to load module script: Expected a %s module script but the server responded with a MIME type of %q. Strict MIME type checking is enforced for module scripts per HTML spec. (%s)",
			map[string]string{"": "JavaScript", "json": "JSON", "css": "CSS"}[typ], r.ContentType, us)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, moduleMax+1))
	if err != nil {
		return "", us, err
	}
	if len(b) > moduleMax {
		return "", us, fmt.Errorf("%s: too big", us)
	}
	if !sriOK(o.integrity, b) {
		return "", us, errIntegrity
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
	return string(b), at, nil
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
	t, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	switch t {
	case "application/ecmascript", "application/javascript", "application/x-ecmascript", "application/x-javascript",
		"text/ecmascript", "text/jscript", "text/livescript", "text/x-ecmascript", "text/x-javascript":
		return true
	}
	return strings.HasPrefix(t, "text/javascript")
}

// run links and evaluates the module at u (already fetched), on the UI
// thread.
func (l *modLoader) run(u string) error {
	var out error
	l.e.guardFor(l.e.runLimit, u, func() error {
		mod, err := l.compiled(u)
		if err != nil {
			out = err
			return err
		}
		if err := l.e.vm.LinkModule(mod); err != nil {
			out = err
			return err
		}
		p, err := l.e.vm.EvaluateModule(mod)
		if err != nil {
			out = err
			return err
		}
		if st, v := l.e.vm.PromiseState(p); st == "rejected" {
			out = errors.New("threw")
			return promiseError(v)
		}
		return nil
	})
	return out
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
}

// addImportMap adds an import map's JSON, resolved against base.
func (l *modLoader) addImportMap(src, base string) error {
	var raw struct {
		Imports map[string]string            `json:"imports"`
		Scopes  map[string]map[string]string `json:"scopes"`
	}
	if err := json.Unmarshal([]byte(src), &raw); err != nil {
		return err
	}
	norm := func(m map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			r, err := resolveURL(v, base)
			if err != nil {
				continue
			}
			if strings.HasSuffix(k, "/") && !strings.HasSuffix(r, "/") {
				continue
			}
			if key, err := resolveURL(k, base); err == nil && urlLike(k) {
				k = key
			}
			out[k] = r
		}
		return out
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.imap.imports == nil {
		l.imap.imports = map[string]string{}
		l.imap.scopes = map[string]map[string]string{}
	}
	// Rules already there win (as merging import maps does).
	for k, v := range norm(raw.Imports) {
		if _, ok := l.imap.imports[k]; !ok {
			l.imap.imports[k] = v
		}
	}
	for s, m := range raw.Scopes {
		su, err := resolveURL(s, base)
		if err != nil {
			continue
		}
		if l.imap.scopes[su] == nil {
			l.imap.scopes[su] = map[string]string{}
		}
		for k, v := range norm(m) {
			if _, ok := l.imap.scopes[su][k]; !ok {
				l.imap.scopes[su][k] = v
			}
		}
	}
	return nil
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
	u, err := refURL(b, s)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// resolve resolves a module specifier imported by the module (or
// document) at base: by the import map, then as a URL.
func (l *modLoader) resolve(spec, base string) (string, error) {
	asURL := ""
	if urlLike(spec) {
		r, err := resolveURL(spec, base)
		if err != nil {
			return "", err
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
		if strings.HasPrefix(base, s) || base == s {
			scopes = append(scopes, s)
		}
	}
	// The most specific scope first.
	sort.Slice(scopes, func(i, j int) bool { return len(scopes[i]) > len(scopes[j]) })
	maps := make([]map[string]string, 0, len(scopes)+1)
	for _, s := range scopes {
		maps = append(maps, l.imap.scopes[s])
	}
	maps = append(maps, l.imap.imports)
	l.mu.Unlock()
	for _, m := range maps {
		if r, ok := mapLookup(m, key); ok {
			return r, nil
		}
	}
	if asURL == "" {
		return "", fmt.Errorf("Failed to resolve module specifier '%s'", spec)
	}
	return asURL, nil
}

// mapLookup finds a specifier in imports: exactly, or by its longest
// prefix ending in /.
func mapLookup(m map[string]string, key string) (string, bool) {
	if r, ok := m[key]; ok {
		return r, true
	}
	best := ""
	for k := range m {
		if strings.HasSuffix(k, "/") && strings.HasPrefix(key, k) && len(k) > len(best) {
			best = k
		}
	}
	if best == "" {
		return "", false
	}
	return m[best] + key[len(best):], true
}
