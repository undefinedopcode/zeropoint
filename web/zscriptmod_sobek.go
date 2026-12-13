//go:build sobek

package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"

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
	e *scriptEnv

	mu   sync.Mutex
	mods map[string]*modEntry // by URL
	urls map[sobek.ModuleRecord]string
	imap importMap
	n    int // inline modules so far
}

type modEntry struct {
	url  string
	rec  *sobek.SourceTextModuleRecord
	deps []string // what it imports, resolved
	err  error
	done chan struct{}
}

func newModLoader(e *scriptEnv) *modLoader {
	l := &modLoader{e: e, mods: map[string]*modEntry{}, urls: map[sobek.ModuleRecord]string{}}
	vm := e.vm
	vm.SetGetImportMetaProperties(func(m sobek.ModuleRecord) []sobek.MetaProperty {
		u := l.urlOf(m)
		shown, _, _ := strings.Cut(u, "#module-") // an inline one's is the page's
		return []sobek.MetaProperty{
			{Key: "url", Value: vm.ToValue(shown)},
			{Key: "resolve", Value: vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
				r, err := l.resolve(c.Argument(0).String(), u)
				if err != nil {
					panic(vm.NewTypeError(err.Error()))
				}
				return vm.ToValue(r)
			})},
		}
	})
	vm.SetImportModuleDynamically(func(ref any, spec sobek.Value, capability any) {
		base := l.baseOf(ref)
		u, err := l.resolve(spec.String(), base)
		finish := func(rec sobek.ModuleRecord, err error) {
			var jsErr any
			if err != nil {
				jsErr = vm.NewTypeError("Failed to fetch dynamically imported module: " + err.Error())
				rec = nil
			}
			e.guard("import()", func() error {
				vm.FinishLoadingImportModule(ref, spec, capability, rec, jsErr)
				_, err := vm.RunString("") // runs the promise jobs it queued
				return err
			})
		}
		if err != nil {
			// Settled as a task, as a fetch failing would be.
			e.post(func() { finish(nil, err) })
			return
		}
		go func() {
			err := l.graph(u, l.cors(nil))
			e.post(func() {
				if err != nil {
					finish(nil, err)
					return
				}
				finish(l.record(u), nil)
			})
		}()
	})
	return l
}

// urlOf is a module's URL ("" for one not this loader's).
func (l *modLoader) urlOf(m sobek.ModuleRecord) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.urls[m]
}

// baseOf is what a script or module's imports are relative to: a
// module's URL, or the document's base.
func (l *modLoader) baseOf(ref any) string {
	if m, ok := ref.(sobek.ModuleRecord); ok {
		if u := l.urlOf(m); u != "" {
			return u
		}
	}
	return l.e.resolve("")
}

func (l *modLoader) record(u string) *sobek.SourceTextModuleRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	if m := l.mods[u]; m != nil {
		return m.rec
	}
	return nil
}

// resolveHost is sobek's resolver: modules already fetched, by the
// specifier resolved against the one importing it.
func (l *modLoader) resolveHost(ref any, spec string) (sobek.ModuleRecord, error) {
	u, err := l.resolve(spec, l.baseOf(ref))
	if err != nil {
		return nil, err
	}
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
	return m.rec, nil
}

// fetchOpts is how a module graph is fetched: a crossorigin attribute's
// say.
type fetchOpts struct{ credentials bool }

func (l *modLoader) cors(n *dom.Node) fetchOpts {
	return fetchOpts{credentials: n != nil && strings.EqualFold(strings.TrimSpace(n.Attr("crossorigin")), "use-credentials")}
}

// graph fetches the module at u and all it imports (from any goroutine),
// and says whether any failed.
func (l *modLoader) graph(u string, o fetchOpts) error {
	defer l.e.z.tl.span("modules", u, time.Now())
	seen := map[string]bool{}
	var walk func(u string) error
	walk = func(u string) error {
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
		for _, d := range m.deps {
			l.start(d, "", o)
		}
		for _, d := range m.deps {
			if err := walk(d); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(u); err != nil {
		return err
	}
	// Compiled here, off the UI thread (sobek compiles each module once,
	// whichever goroutine gets there first, and links without a runtime).
	if rec := l.record(u); rec != nil {
		if err := rec.Link(); err != nil {
			l.mu.Lock()
			if m := l.mods[u]; m != nil && m.err == nil {
				m.err = err
			}
			l.mu.Unlock()
			return err
		}
	}
	return nil
}

// inline parses an inline module and fetches what it imports.
func (l *modLoader) inline(src string, o fetchOpts) (string, error) {
	l.mu.Lock()
	l.n++
	u := l.e.resolve("") + fmt.Sprintf("#module-%d", l.n)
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
	m := &modEntry{url: u, done: make(chan struct{})}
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
			src, m.err = l.fetch(u, o)
			if m.err != nil {
				return
			}
		}
		rec, err := sobek.ParseModule(u, src, l.resolveHost)
		if err != nil {
			m.err = err
			return
		}
		for _, spec := range rec.RequestedModules() {
			d, err := l.resolve(spec, u)
			if err != nil {
				m.err = err
				return
			}
			m.deps = append(m.deps, d)
		}
		l.mu.Lock()
		m.rec = rec
		l.urls[rec] = u
		l.mu.Unlock()
	}()
	return m
}

// fetch fetches a module's text.
func (l *modLoader) fetch(us string, o fetchOpts) (string, error) {
	u, err := url.Parse(us)
	if err != nil {
		return "", err
	}
	if u.Scheme == "file" && (l.e.d.url == nil || l.e.d.url.Scheme != "file") {
		return "", errors.New("pages can't load files")
	}
	page := origin(l.e.d.url)
	cross := origin(u) != page
	h := http.Header{"Accept": {"*/*"}}
	if cross {
		h.Set("Origin", page)
	}
	ctx, cancel := context.WithTimeout(l.e.ctx, 30*time.Second)
	defer cancel()
	r, err := fetchVia(ctx, l.e.z.fetch, &Request{URL: u, Header: h, Referrer: l.e.d.url, Anonymous: cross && !o.credentials, Dest: "script", Mode: "cors"})
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	if r.Status < 200 || r.Status >= 300 {
		return "", fmt.Errorf("%s: status %d", us, r.Status)
	}
	if cross && u.Scheme != "data" && !corsOK(r.Header, page) {
		return "", fmt.Errorf("%s: the server didn't allow it (CORS)", us)
	}
	if !jsType(r.ContentType) {
		return "", fmt.Errorf("%s: served as %q, not JavaScript", us, r.ContentType)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, moduleMax+1))
	if err != nil {
		return "", err
	}
	if len(b) > moduleMax {
		return "", fmt.Errorf("%s: too big", us)
	}
	return string(b), nil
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
	case "text/javascript", "application/javascript", "application/x-javascript", "text/ecmascript",
		"application/ecmascript", "text/jscript", "module", "text/plain":
		return true
	}
	return false
}

// run links and evaluates the module at u (already fetched), on the UI
// thread.
func (l *modLoader) run(u string) error {
	rec := l.record(u)
	if rec == nil {
		return fmt.Errorf("module %s wasn't loaded", u)
	}
	var out error
	l.e.guardFor(l.e.runLimit, u, func() error {
		if err := rec.Link(); err != nil { // compiled already (graph): quick
			out = err
			return err
		}
		p := l.e.vm.CyclicModuleRecordEvaluate(rec, l.resolveHost)
		if p.State() == sobek.PromiseStateRejected {
			out = errors.New("threw")
			return promiseError(p)
		}
		return nil
	})
	return out
}

// promiseError is what a rejected promise was rejected with, as an error.
func promiseError(p *sobek.Promise) error {
	v := p.Result()
	if o, ok := v.(*sobek.Object); ok {
		switch x := o.Export().(type) {
		case *sobek.Exception:
			return errors.New(x.String())
		case error:
			return x
		}
		// A JS Error: its stack has the message and where.
		if s := o.Get("stack"); s != nil && !sobek.IsUndefined(s) {
			return errors.New(s.String())
		}
	}
	if v == nil {
		return errors.New("rejected")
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
	u, err := b.Parse(s)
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
		return "", fmt.Errorf("can't resolve the bare specifier %q (no import map has it)", spec)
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
