package web

// Service workers: registrations (by storage key and scope) and their
// versions (installing, waiting, active), the jobs that make and update
// them (register, update, unregister), their clients (windows), and the
// events they're sent: install, activate, message, and fetch, for a
// navigation in a registration's scope and for what a page it controls
// asks for. The registrations are kept for the process's life (as
// IndexedDB is); a version's runtime (a worker with no owner) runs while
// it has work, and stops when it's been idle a while, to start again for
// the next event (its global state gone, as browsers have it).
//
// Engine-independent: the runtimes' sides are zscriptsw.go's (the host
// operations, starting a version's runtime) and zscript_sw.js.

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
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

	"github.com/undefinedopcode/zeropoint/internal/text"
)

//go:embed zscript_sw.js
var scriptSWJS string

// swInit is what e's zscript_sw.js starts with, as JSON: a window's, its
// client's controller and registration; a service worker's, its own
// version and registration.
func (e *scriptEnv) swInit() string {
	swState.Lock()
	defer swState.Unlock()
	m := map[string]any{}
	if v := e.swVer; v != nil {
		m["ver"], m["reg"] = v.desc(), v.reg.desc()
	} else if c := e.swClient; c != nil && c.ctl != nil {
		m["controller"], m["reg"] = c.ctl.live.desc(), c.ctl.desc()
	}
	j, _ := json.Marshal(m)
	return string(j)
}

// swIdle is how long a service worker with nothing to do runs before
// it's stopped (Chromium's: 30s).
var swIdle = 30 * time.Second

// swWait is the longest an event (install, activate, fetch) may take.
var swWait = 5 * time.Minute

var swState struct {
	sync.Mutex
	regs    map[string]*swRegistration // by storage key and scope
	clients map[string]*swClient       // by id
	ready   []*swReadyWait
	seq     uint64
}

// swRegistration is a service worker registration.
type swRegistration struct {
	id                        uint64
	key                       string // storage key (in its storage directory)
	scope                     *url.URL
	updateViaCache            string
	installing, waiting, live *swVersion // (live: the active worker)
	uninstalling              bool
	// navigation preload: whether it's on, and its header's value
	preload       bool
	preloadHeader string
	jobs          sync.Mutex // its jobs, one at a time
}

// swVersion is a service worker: a version of a registration's script.
type swVersion struct {
	id        uint64
	reg       *swRegistration
	scriptURL *url.URL
	module    bool
	src       []byte
	state     string // parsed, installing, installed, activating, activated, redundant
	skip      bool   // skipWaiting() was called
	base      *swBase
	// Its runtime, while it runs: started, it's evaluated (ok's sent
	// once it has been); what it's sent and is waiting for an answer to,
	// by id; its idle timer.
	run      *worker
	ran      chan error
	waits    map[uint64]chan swAnswer
	inflight int
	idle     *time.Timer
}

// swBase is what a service worker's runtime is made with: the engine
// that asked for it (registered it, or navigated in its scope).
type swBase struct {
	fetch      Fetcher // (the network's: its own requests aren't intercepted)
	viewTS     *text.System
	storageDir string
	perms      Permissions
	console    *Zero // where it logs
	idbKey     string
}

// swClient is a window (a document) as service workers see it.
type swClient struct {
	id     string
	z      *Zero
	env    *scriptEnv // (nil till its document's runtime is made)
	url    *url.URL
	key    string
	nested bool
	ctl    *swRegistration // what controls it (its active worker's the controller)
	// pending are messages to it from service workers, from before it
	// had a runtime (a navigation's client): sent once it has (each a
	// task in its sender's runtime, in order).
	pending []swPending
}

type swPending struct {
	env *scriptEnv
	f   func()
}

// swClientLater queues f, a message of e's to client id, if that's a
// navigation's client whose document isn't yet; it says it did.
func (e *scriptEnv) swClientLater(id string, f func()) bool {
	swState.Lock()
	defer swState.Unlock()
	c := swState.clients[id]
	if c == nil || c.env != nil {
		return false
	}
	c.pending = append(c.pending, swPending{e, f})
	return true
}

// swAnswer is what a service worker said to an event: whether it was
// handled (fetch: respondWith was called; others: their waitUntil
// promises fulfilled), the response's metadata and body, or what went
// wrong.
type swAnswer struct {
	ok   bool
	err  string
	meta *swResponseMeta
	body []byte
}

type swResponseMeta struct {
	Status     int         `json:"status"`
	StatusText string      `json:"statusText"`
	Headers    [][2]string `json:"headers"`
	URL        string      `json:"url"`
	Type       string      `json:"type"`
	Redirected bool        `json:"redirected"`
}

type swReadyWait struct {
	key   string
	u     *url.URL
	reply func(*swRegistration)
}

// swErr is a DOMException (or a TypeError: name "TypeError") for a job's
// promise.
type swErr struct{ name, msg string }

func (e *swErr) Error() string { return e.msg }

func swError(name, msg string) *swErr { return &swErr{name, msg} }

func swNextID() uint64 {
	swState.seq++
	return swState.seq
}

func swNewClientID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// swKey is the key z's registrations for u are kept under.
func (z *Zero) swKey(u *url.URL) string {
	return z.storageDir + "\x00" + z.storageKey(u)
}

// swMatch is the registration whose scope is the longest that u is in
// (swState's lock).
func swMatch(key string, u *url.URL) *swRegistration {
	s := u.String()
	var best *swRegistration
	for _, r := range swState.regs {
		if r.key != key || r.uninstalling {
			continue
		}
		if sc := r.scope.String(); strings.HasPrefix(s, sc) && (best == nil || len(sc) > len(best.scope.String())) {
			best = r
		}
	}
	return best
}

// newest is its newest version (installing, waiting, or active).
func (r *swRegistration) newest() *swVersion {
	switch {
	case r.installing != nil:
		return r.installing
	case r.waiting != nil:
		return r.waiting
	}
	return r.live
}

// ------------------------------------------------------------ the JSON --

type swVersionDesc struct {
	ID        uint64 `json:"id"`
	ScriptURL string `json:"scriptURL"`
	State     string `json:"state"`
}

type swRegDesc struct {
	ID             uint64         `json:"id"`
	Scope          string         `json:"scope"`
	UpdateViaCache string         `json:"updateViaCache"`
	Installing     *swVersionDesc `json:"installing"`
	Waiting        *swVersionDesc `json:"waiting"`
	Active         *swVersionDesc `json:"active"`
}

func (v *swVersion) desc() *swVersionDesc {
	if v == nil {
		return nil
	}
	return &swVersionDesc{ID: v.id, ScriptURL: v.scriptURL.String(), State: v.state}
}

// desc is r as runtimes are told it (swState's lock).
func (r *swRegistration) desc() *swRegDesc {
	if r == nil {
		return nil
	}
	return &swRegDesc{ID: r.id, Scope: r.scope.String(), UpdateViaCache: r.updateViaCache,
		Installing: r.installing.desc(), Waiting: r.waiting.desc(), Active: r.live.desc()}
}

type swClientDesc struct {
	ID              string `json:"id"`
	URL             string `json:"url"`
	Type            string `json:"type"`
	FrameType       string `json:"frameType"`
	VisibilityState string `json:"visibilityState"`
	Focused         bool   `json:"focused"`
}

func (c *swClient) desc() swClientDesc {
	ft := "top-level"
	if c.nested {
		ft = "nested"
	}
	return swClientDesc{ID: c.id, URL: c.url.String(), Type: "window", FrameType: ft, VisibilityState: "visible", Focused: !c.nested}
}

// ---------------------------------------------------- telling runtimes --

// swTell sends what happened to r (kind: "state" with the version and its
// state, "updatefound") to the runtimes that may have objects for it:
// its key's clients and running service workers (swState's lock; sent
// after it).
func swTell(r *swRegistration, kind string, v *swVersion) []func() {
	data := map[string]any{"reg": r.desc()}
	if v != nil {
		data["ver"] = v.desc()
	}
	var out []func()
	for _, c := range swState.clients {
		if c.key == r.key && c.env != nil {
			env := c.env
			out = append(out, func() { env.swEmit(kind, data, nil, nil) })
		}
	}
	for _, o := range swState.regs {
		if o.key != r.key {
			continue
		}
		for _, x := range []*swVersion{o.installing, o.waiting, o.live} {
			if x != nil && x.run != nil && !x.run.isGone() {
				env := x.run.env
				out = append(out, func() { env.swEmit(kind, data, nil, nil) })
			}
		}
	}
	return out
}

func swDo(fs []func()) {
	for _, f := range fs {
		f()
	}
}

// setState moves v to state, telling those it may concern (swState's
// lock).
func (v *swVersion) setState(state string) []func() {
	v.state = state
	return swTell(v.reg, "state", v)
}

// ------------------------------------------------------------- clients --

// swNavigating is z's navigation to r's URL starting: its document will
// be a client, controlled by the registration whose scope it's in, if
// that has an active worker; that worker hears of the navigation (a
// fetch event) and may answer it. ok says it did.
func (z *Zero) swNavigating(ctx context.Context, r *Request, fetch func(*Request) (*Response, error)) (*Response, bool, error) {
	if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		return nil, false, nil
	}
	key := z.swKey(r.URL)
	swState.Lock()
	c := &swClient{id: swNewClientID(), z: z, url: r.URL, key: key, nested: z.host != nil}
	reg := swMatch(key, r.URL)
	if reg != nil && reg.live != nil && reg.live.state != "redundant" {
		c.ctl = reg
	}
	if swState.clients == nil {
		swState.clients = map[string]*swClient{}
	}
	swState.clients[c.id] = c
	swState.Unlock()
	if old := z.swNav.Swap(c); old != nil {
		swDrop(old) // (a navigation that didn't come to a document)
	}
	if c.ctl == nil {
		return nil, false, nil
	}
	return c.ctl.fetchEvent(ctx, r, "", c.id, fetch)
}

// swCommit is z's navigation having come to a document from final (after
// any redirects): the client it made is the document's, whose requests
// go to its controller.
func (z *Zero) swCommit(final *url.URL, answered bool) {
	c := z.swNav.Swap(nil)
	if c != nil && final != nil && final.String() != c.url.String() && !answered {
		swState.Lock()
		c.url, c.key, c.ctl = final, z.swKey(final), nil
		if reg := swMatch(c.key, final); reg != nil && reg.live != nil && reg.live.state != "redundant" && (final.Scheme == "http" || final.Scheme == "https") {
			c.ctl = reg
		}
		swState.Unlock()
	}
	if old := z.swDoc.Swap(c); old != nil && old.env == nil {
		swDrop(old)
	}
}

// swIntercept gives a request of z's document's to the service worker
// controlling it, if one does; ok says it answered.
func (z *Zero) swIntercept(ctx context.Context, r *Request, fetch func(*Request) (*Response, error)) (*Response, bool, error) {
	c := z.swDoc.Load()
	if c == nil || r.Upgrade || r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		return nil, false, nil
	}
	swState.Lock()
	reg := c.ctl
	swState.Unlock()
	if reg == nil {
		return nil, false, nil
	}
	return reg.fetchEvent(ctx, r, c.id, "", fetch)
}

// swAttach makes e (a window's runtime) its document's client: the one
// its navigation made, or (a document that didn't come from the network:
// about:blank, srcdoc) a new one.
func (e *scriptEnv) swAttach() *swClient {
	z := e.z
	if e.d == nil || e.d.url == nil {
		return nil
	}
	swState.Lock()
	defer swState.Unlock()
	c := z.swDoc.Load()
	if c == nil || c.env != nil || c.url.String() != e.d.url.String() {
		c = &swClient{id: swNewClientID(), z: z, url: e.d.url, key: z.swKey(e.d.url), nested: z.host != nil}
		if swState.clients == nil {
			swState.clients = map[string]*swClient{}
		}
		swState.clients[c.id] = c
		if old := z.swDoc.Swap(c); old != nil && old.env == nil {
			delete(swState.clients, old.id)
		}
	}
	c.env = e
	e.swClient = c
	for _, p := range c.pending {
		p.env.post(p.f) // (post only queues: safe with the lock)
	}
	c.pending = nil
	return c
}

// swLeave is e's document going: it's no longer a client; a waiting
// worker its controller kept waiting may activate, and an unregistered
// registration it kept goes.
func (e *scriptEnv) swLeave() {
	if c := e.swClient; c != nil {
		e.swClient = nil
		e.z.swDoc.CompareAndSwap(c, nil)
		swDrop(c)
	}
}

func swDrop(c *swClient) {
	swState.Lock()
	delete(swState.clients, c.id)
	c.pending = nil
	reg := c.ctl
	swState.Unlock()
	if reg != nil {
		go reg.unused()
	}
}

// controls says whether any client is controlled by r (swState's lock).
func (r *swRegistration) controls() bool {
	for _, c := range swState.clients {
		if c.ctl == r {
			return true
		}
	}
	return false
}

// unused is r's having lost a client: its waiting worker may activate,
// or, unregistered, it goes.
func (r *swRegistration) unused() {
	swState.Lock()
	if r.controls() {
		swState.Unlock()
		return
	}
	if r.uninstalling {
		fs := r.clear()
		swState.Unlock()
		swDo(fs)
		return
	}
	swState.Unlock()
	r.tryActivate()
}

// clear ends r's versions (swState's lock).
func (r *swRegistration) clear() []func() {
	var fs []func()
	for _, v := range []*swVersion{r.installing, r.waiting, r.live} {
		if v != nil {
			fs = append(fs, v.setState("redundant")...)
			v.stop()
		}
	}
	r.installing, r.waiting, r.live = nil, nil, nil
	return fs
}

// ---------------------------------------------------------------- jobs --

// swScriptType says whether a service worker's script may be of media
// type ct (JavaScript's, only).
func swScriptType(ct string) bool {
	t, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	switch t {
	case "text/javascript", "application/javascript", "application/x-javascript", "text/ecmascript",
		"application/ecmascript", "text/jscript":
		return true
	}
	return false
}

// swRegister is register(): the registration for scope (made if there's
// none), its script updated to script's (if it's another, or has
// changed). reply is called once the registration's settled (before its
// new worker's installed: that goes on after).
func swRegister(b *swBase, key string, script, scope *url.URL, module bool, uvc string, reply func(*swRegistration, error)) {
	swState.Lock()
	if swState.regs == nil {
		swState.regs = map[string]*swRegistration{}
	}
	rk := key + "\x00" + scope.String()
	r := swState.regs[rk]
	if r != nil && !r.uninstalling {
		if n := r.newest(); n != nil && n.scriptURL.String() == script.String() && n.module == module && r.updateViaCache == uvc {
			swState.Unlock()
			reply(r, nil)
			return
		}
	}
	if r == nil || r.uninstalling {
		if r != nil {
			fs := r.clear()
			defer swDo(fs)
		}
		r = &swRegistration{id: swNextID(), key: key, scope: scope, preloadHeader: "true"}
		swState.regs[rk] = r
	}
	r.updateViaCache = uvc
	swState.Unlock()
	go r.update(b, script, module, reply)
}

// update is the Update job: the script fetched, and if it's new, a new
// version installed (and maybe activated). reply hears the job's result
// (nil: its registration).
func (r *swRegistration) update(b *swBase, script *url.URL, module bool, reply func(*swRegistration, error)) {
	r.jobs.Lock()
	defer r.jobs.Unlock()
	fail := func(err error) {
		swState.Lock()
		gone := r.newest() == nil
		if gone && swState.regs[r.key+"\x00"+r.scope.String()] == r {
			delete(swState.regs, r.key+"\x00"+r.scope.String())
		}
		swState.Unlock()
		if reply != nil {
			reply(nil, err)
		}
	}
	src, err := r.fetchScript(b, script)
	if err != nil {
		fail(err)
		return
	}
	swState.Lock()
	if n := r.newest(); n != nil && n.scriptURL.String() == script.String() && bytes.Equal(n.src, src) {
		swState.Unlock()
		if reply != nil {
			reply(r, nil) // (no change)
		}
		return
	}
	v := &swVersion{id: swNextID(), reg: r, scriptURL: script, module: module, src: src, state: "parsed", base: b}
	swState.Unlock()
	// It's run (evaluated) first: one that throws isn't installed.
	if err := v.start(); err != nil {
		v.stop()
		fail(swError("TypeError", "ServiceWorker script evaluation failed"))
		return
	}
	r.install(v, reply)
}

// fetchScript gets a version's script: by default (updateViaCache
// "imports" or "none"), from the network, not the HTTP cache.
func (r *swRegistration) fetchScript(b *swBase, script *url.URL) ([]byte, error) {
	h := http.Header{"Service-Worker": {"script"}}
	if r.updateViaCache != "all" {
		h.Set("Cache-Control", "no-cache")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	resp, err := b.fetch.Fetch(ctx, &Request{URL: script, Header: h, Dest: "serviceworker", Mode: "same-origin", Initiator: r.scope})
	if err != nil {
		return nil, swError("TypeError", "Failed to register a ServiceWorker for scope ('"+r.scope.String()+"') with script ('"+script.String()+"'): An unknown error occurred when fetching the script.")
	}
	defer resp.Body.Close()
	what := "Failed to register a ServiceWorker for scope ('" + r.scope.String() + "') with script ('" + script.String() + "'): "
	if resp.Status < 200 || resp.Status > 299 {
		return nil, swError("TypeError", what+fmt.Sprintf("A bad HTTP response code (%d) was received when fetching the script.", resp.Status))
	}
	if resp.URL != nil && resp.URL.String() != script.String() {
		return nil, swError("SecurityError", what+"The script resource is behind a redirect, which is disallowed.")
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" && resp.ContentType != "" {
		ct = resp.ContentType
	}
	if !swScriptType(ct) {
		t, _, _ := mime.ParseMediaType(ct)
		return nil, swError("SecurityError", what+"The script has an unsupported MIME type ('"+t+"').")
	}
	// Its scope must be within where it may be: its directory, or what
	// Service-Worker-Allowed says.
	max := *script
	max.RawQuery, max.Fragment = "", ""
	max.Path = max.Path[:strings.LastIndexByte(max.Path, '/')+1]
	if a := resp.Header.Get("Service-Worker-Allowed"); a != "" {
		if au, err := script.Parse(a); err == nil {
			max.Path = au.Path
		}
	}
	if !strings.HasPrefix(r.scope.Path, max.Path) {
		return nil, swError("SecurityError", what+"The path of the provided scope ('"+r.scope.Path+"') is not under the max scope allowed ('"+max.Path+
			"'). Adjust the scope, move the Service Worker script, or use the Service-Worker-Allowed HTTP header to allow the scope.")
	}
	return io.ReadAll(io.LimitReader(resp.Body, MaxBody))
}

// install installs v as r's newest version: the install event, then it
// waits (or activates).
func (r *swRegistration) install(v *swVersion, reply func(*swRegistration, error)) {
	swState.Lock()
	var fs []func()
	if old := r.installing; old != nil {
		fs = append(fs, old.setState("redundant")...)
		old.stop()
	}
	r.installing = v
	fs = append(fs, v.setState("installing")...)
	if reply != nil {
		fs = append(fs, func() { reply(r, nil) })
	}
	fs = append(fs, swTell(r, "updatefound", nil)...)
	swState.Unlock()
	swDo(fs)
	a := v.event("install", nil)
	swState.Lock()
	if r.installing != v {
		swState.Unlock()
		return // (replaced while it installed)
	}
	if !a.ok {
		r.installing = nil
		fs = v.setState("redundant")
		v.stop()
		if r.newest() == nil && swState.regs[r.key+"\x00"+r.scope.String()] == r {
			delete(swState.regs, r.key+"\x00"+r.scope.String())
		}
		swState.Unlock()
		swDo(fs)
		return
	}
	fs = nil
	if old := r.waiting; old != nil {
		fs = append(fs, old.setState("redundant")...)
		old.stop()
	}
	r.installing, r.waiting = nil, v
	fs = append(fs, v.setState("installed")...)
	swState.Unlock()
	swDo(fs)
	r.tryActivate()
}

// tryActivate activates r's waiting worker if it may: there's no active
// one, or it asked not to wait, or nothing uses the active one.
func (r *swRegistration) tryActivate() {
	swState.Lock()
	w := r.waiting
	if w == nil || r.live != nil && r.live.state == "activating" ||
		r.live != nil && !w.skip && r.controls() {
		swState.Unlock()
		return
	}
	var fs []func()
	if old := r.live; old != nil {
		fs = append(fs, old.setState("redundant")...)
		old.stop()
	}
	r.waiting, r.live = nil, w
	fs = append(fs, w.setState("activating")...)
	// Its clients' controller is the new one.
	for _, c := range swState.clients {
		if c.ctl == r && c.env != nil {
			env, d := c.env, w.desc()
			fs = append(fs, func() { env.swEmit("controller", map[string]any{"ver": d, "reg": r.desc()}, nil, nil) })
		}
	}
	swState.Unlock()
	swDo(fs)
	a := w.event("activate", nil)
	_ = a // (an activate event's failing doesn't stop it)
	swState.Lock()
	if r.live == w && w.state == "activating" {
		fs = w.setState("activated")
		fs = append(fs, swReadied()...)
	} else {
		fs = nil
	}
	swState.Unlock()
	swDo(fs)
}

// swReadied answers ready promises whose registration's now active
// (swState's lock).
func swReadied() []func() {
	var fs []func()
	keep := swState.ready[:0]
	for _, w := range swState.ready {
		if r := swMatch(w.key, w.u); r != nil && r.live != nil {
			reply, reg := w.reply, r
			fs = append(fs, func() { reply(reg) })
			continue
		}
		keep = append(keep, w)
	}
	swState.ready = keep
	return fs
}

// unregister is unregister(): r goes from its scope, and once nothing
// uses it, its workers end.
func (r *swRegistration) unregister() bool {
	swState.Lock()
	rk := r.key + "\x00" + r.scope.String()
	if swState.regs[rk] != r {
		swState.Unlock()
		return false
	}
	delete(swState.regs, rk)
	r.uninstalling = true
	var fs []func()
	if !r.controls() {
		fs = r.clear()
	}
	swState.Unlock()
	swDo(fs)
	return true
}

// claim is clients.claim(): r's clients (those in its scope that its
// active worker v's is the registration for) are controlled by it.
func (r *swRegistration) claim(v *swVersion) error {
	swState.Lock()
	if r.live != v || v.state != "activating" && v.state != "activated" {
		swState.Unlock()
		return swError("InvalidStateError", "Only the active worker can claim clients.")
	}
	var fs []func()
	for _, c := range swState.clients {
		if c.key != r.key || c.ctl == r || swMatch(c.key, c.url) != r {
			continue
		}
		old := c.ctl
		c.ctl = r
		if c.env != nil {
			env, d := c.env, v.desc()
			fs = append(fs, func() { env.swEmit("controller", map[string]any{"ver": d, "reg": r.desc()}, nil, nil) })
		}
		if old != nil {
			fs = append(fs, func() { go old.unused() })
		}
	}
	swState.Unlock()
	swDo(fs)
	return nil
}

// ---------------------------------------------------- running versions --

// start runs v's runtime, if it isn't running, and waits till its script
// has been evaluated: the error is its script's (or its not starting).
func (v *swVersion) start() error {
	swState.Lock()
	if v.state == "redundant" {
		swState.Unlock()
		return errors.New("redundant")
	}
	if v.run == nil || v.run.isGone() {
		v.ran = make(chan error, 1)
		v.run = startServiceWorker(v)
	}
	ran := v.ran
	swState.Unlock()
	select {
	case err := <-ran:
		ran <- err // (for whoever waits next)
		return err
	case <-time.After(swWait):
		return errors.New("timed out")
	}
}

// evaluated is v's runtime having run its script (err: it threw).
func (v *swVersion) evaluated(w *worker, err error) {
	swState.Lock()
	defer swState.Unlock()
	if v.run == w {
		v.ran <- err
	}
}

// stop ends v's runtime (swState's lock, or v's no longer reachable).
func (v *swVersion) stop() {
	if v.run != nil {
		v.run.terminate()
		v.run = nil
	}
	if v.idle != nil {
		v.idle.Stop()
		v.idle = nil
	}
	for id, ch := range v.waits {
		ch <- swAnswer{err: "the service worker stopped"}
		delete(v.waits, id)
	}
}

// event sends v an event (install, activate, message, fetch) and waits
// for its answer: its waitUntil promises settled, or, for a fetch, its
// response.
func (v *swVersion) event(kind string, data map[string]any) swAnswer {
	return v.eventCtx(context.Background(), kind, data, nil, nil)
}

func (v *swVersion) eventCtx(ctx context.Context, kind string, data map[string]any, body []byte, pk *packet) swAnswer {
	if err := v.start(); err != nil {
		return swAnswer{err: "the service worker didn't start: " + err.Error()}
	}
	swState.Lock()
	if v.run == nil || v.run.isGone() {
		swState.Unlock()
		return swAnswer{err: "the service worker stopped"}
	}
	id := swNextID()
	ch := make(chan swAnswer, 1)
	if v.waits == nil {
		v.waits = map[uint64]chan swAnswer{}
	}
	v.waits[id] = ch
	v.inflight++
	if v.idle != nil {
		v.idle.Stop()
		v.idle = nil
	}
	env := v.run.env
	swState.Unlock()
	if data == nil {
		data = map[string]any{}
	}
	data["id"] = id
	env.swEmit(kind, data, body, pk)
	var a swAnswer
	select {
	case a = <-ch:
	case <-ctx.Done():
		a = swAnswer{err: ctx.Err().Error()}
	case <-time.After(swWait):
		a = swAnswer{err: "the service worker took too long"}
	}
	swState.Lock()
	delete(v.waits, id)
	v.inflight--
	v.idleLater()
	swState.Unlock()
	return a
}

// answered is v's answer to event id (from its runtime).
func (v *swVersion) answered(id uint64, a swAnswer) {
	swState.Lock()
	defer swState.Unlock()
	if ch := v.waits[id]; ch != nil {
		delete(v.waits, id)
		ch <- a
	}
}

// idleLater stops v's runtime once it's been idle swIdle (swState's
// lock).
func (v *swVersion) idleLater() {
	if v.inflight > 0 || v.run == nil {
		return
	}
	run := v.run
	if v.idle != nil {
		v.idle.Stop()
	}
	v.idle = time.AfterFunc(swIdle, func() {
		swState.Lock()
		defer swState.Unlock()
		if v.run == run && v.inflight == 0 {
			v.run.terminate()
			v.run = nil
			v.idle = nil
		}
	})
}

// ------------------------------------------------------- fetch events --

type swRequestMeta struct {
	URL            string      `json:"url"`
	Method         string      `json:"method"`
	Headers        [][2]string `json:"headers"`
	Mode           string      `json:"mode"`
	Credentials    string      `json:"credentials"`
	Redirect       string      `json:"redirect"`
	Referrer       string      `json:"referrer"`
	ReferrerPolicy string      `json:"referrerPolicy"`
	Destination    string      `json:"destination"`
	Reload         bool        `json:"reload"`
	Nav            string      `json:"nav,omitempty"` // (a navigation's: see openNav)
}

// fetchEvent gives request q to r's active worker (a fetch event, from
// client id, or for the navigation making client resulting): ok says it
// answered (resp, or err: a network error). What it doesn't answer goes
// to the network (fetch).
func (r *swRegistration) fetchEvent(ctx context.Context, q *Request, client, resulting string, fetch func(*Request) (*Response, error)) (*Response, bool, error) {
	swState.Lock()
	v := r.live
	swState.Unlock()
	if v == nil {
		return nil, false, nil
	}
	var body []byte
	if q.Body != nil {
		b, err := io.ReadAll(io.LimitReader(q.Body, MaxBody))
		if err != nil {
			return nil, true, err
		}
		body = b
		q.Body = bytes.NewReader(b)
	}
	m := swRequestMeta{URL: q.URL.String(), Method: q.Method, Mode: q.Mode, Destination: q.Dest, Redirect: q.Redirect,
		ReferrerPolicy: q.ReferrerPolicy, Credentials: "include"}
	if m.Method == "" {
		m.Method = "GET"
	}
	switch {
	case m.Mode == "" && (q.Dest == "document" || q.Dest == "iframe"):
		m.Mode = "navigate"
	case m.Mode == "":
		m.Mode = "no-cors"
	}
	if m.Mode == "navigate" {
		m.Redirect = "manual"
	}
	if m.Redirect == "" {
		m.Redirect = "follow"
	}
	if q.Anonymous {
		m.Credentials = "same-origin"
	}
	if m.Destination == "empty" {
		m.Destination = ""
	}
	if q.Referrer != nil {
		m.Referrer = q.Referrer.String()
	}
	for k, vs := range q.Header {
		for _, x := range vs {
			m.Headers = append(m.Headers, [2]string{strings.ToLower(k), x})
		}
	}
	sort.Slice(m.Headers, func(i, j int) bool { return m.Headers[i][0] < m.Headers[j][0] })
	data := map[string]any{"request": &m, "clientId": client, "resultingClientId": resulting}
	if m.Mode == "navigate" {
		m.Nav = swNavKeep(q, body)
		defer swNavDrop(m.Nav)
		swState.Lock()
		pre, val := r.preload, r.preloadHeader
		swState.Unlock()
		if pre {
			data["preload"] = true
			go v.preload(ctx, q, body, val, m.Nav, fetch)
		}
	}
	a := v.eventCtx(ctx, "fetch", data, body, nil)
	if body != nil {
		q.Body = bytes.NewReader(body)
	}
	switch {
	case !a.ok && a.err == "":
		return nil, false, nil // (not answered: the network's)
	case a.err != "":
		if strings.HasPrefix(a.err, "the service worker") {
			return nil, false, nil // (it couldn't run: as if it weren't there)
		}
		return nil, true, errors.New("the service worker's answer: " + a.err)
	}
	rm := a.meta
	switch rm.Type {
	case "error":
		return nil, true, errors.New("the service worker answered with a network error")
	case "opaque", "opaqueredirect":
		// (What an opaque response holds isn't kept where it was made:
		// what it's for comes from the network.)
		if rm.Type == "opaque" && rm.URL != "" {
			if u, err := url.Parse(rm.URL); err == nil && u.String() != q.URL.String() {
				nq := *q
				nq.URL = u
				resp, err := fetch(&nq)
				return resp, true, err
			}
		}
		return nil, false, nil
	}
	resp := &Response{URL: q.URL, Status: rm.Status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(a.body))}
	if rm.URL != "" {
		if u, err := url.Parse(rm.URL); err == nil {
			resp.URL = u
		}
	}
	for _, h := range rm.Headers {
		resp.Header.Add(h[0], h[1])
	}
	resp.ContentType, resp.Charset = mediaType(resp.Header.Get("Content-Type"))
	// A navigation it redirects goes there (asking the workers again).
	if m.Mode == "navigate" && rm.Status >= 300 && rm.Status < 400 {
		if loc := resp.Header.Get("Location"); loc != "" {
			if u, err := q.URL.Parse(loc); err == nil {
				nq := *q
				nq.URL = u
				resp, err := fetch(&nq)
				return resp, true, err
			}
		}
	}
	return resp, true, nil
}

// --------------------------------------------- the runtimes' operations --

// swOp is one of the service worker operations a runtime asks for (name,
// with its argument as JSON, and a body): reply answers it (as a task in
// the runtime), with a result for JSON, or an error.
func (e *scriptEnv) swOp(name string, arg []byte, body []byte, reply func(res any, body []byte, err *swErr)) {
	var a struct {
		ID                  uint64          `json:"id"`
		URL                 string          `json:"url"`
		Scope               string          `json:"scope"`
		Type                string          `json:"type"`
		UpdateViaCache      string          `json:"updateViaCache"`
		OK                  bool            `json:"ok"`
		Err                 string          `json:"err"`
		IncludeUncontrolled bool            `json:"includeUncontrolled"`
		Meta                *swResponseMeta `json:"meta"`
	}
	if len(arg) > 0 {
		json.Unmarshal(arg, &a)
	}
	switch name {
	case "done", "respond", "skipWaiting", "claim", "matchAll", "getClient":
		if e.swVer == nil {
			reply(nil, nil, swError("InvalidStateError", "not a service worker"))
			return
		}
	case "register", "getRegistration", "getRegistrations", "ready":
		if e.swVer != nil || e.worker != nil || e.d == nil || e.d.url == nil {
			reply(nil, nil, swError("InvalidStateError", "not a window"))
			return
		}
	}
	switch name {
	case "register":
		e.swRegisterOp(a.URL, a.Scope, a.Type, a.UpdateViaCache, reply)
	case "getRegistration":
		u := e.d.url
		if a.URL != "" {
			x, err := e.d.base.Parse(a.URL)
			if err != nil {
				reply(nil, nil, swError("TypeError", "Failed to execute 'getRegistration' on 'ServiceWorkerContainer': The provided documentURL is invalid."))
				return
			}
			u = x
		}
		if origin(u) != origin(e.d.url) {
			reply(nil, nil, swError("SecurityError", "Failed to execute 'getRegistration' on 'ServiceWorkerContainer': The origin of the provided documentURL ('"+origin(u)+"') does not match the current origin ('"+origin(e.d.url)+"')."))
			return
		}
		swState.Lock()
		d := swMatch(e.z.swKey(u), u).desc()
		swState.Unlock()
		reply(d, nil, nil)
	case "getRegistrations":
		key := e.z.swKey(e.d.url)
		swState.Lock()
		out := []*swRegDesc{}
		for _, r := range swState.regs {
			if r.key == key && !r.uninstalling {
				out = append(out, r.desc())
			}
		}
		swState.Unlock()
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		reply(out, nil, nil)
	case "ready":
		key, u := e.z.swKey(e.d.url), e.d.url
		swState.Lock()
		if r := swMatch(key, u); r != nil && r.live != nil {
			d := r.desc()
			swState.Unlock()
			reply(d, nil, nil)
			return
		}
		swState.ready = append(swState.ready, &swReadyWait{key: key, u: u, reply: func(r *swRegistration) {
			swState.Lock()
			d := r.desc()
			swState.Unlock()
			reply(d, nil, nil)
		}})
		swState.Unlock()
	case "client":
		// (the document's client: its id, and controller)
		c := e.swClient
		if c == nil {
			reply(nil, nil, nil)
			return
		}
		swState.Lock()
		res := map[string]any{"id": c.id}
		if c.ctl != nil {
			res["controller"] = c.ctl.live.desc()
			res["reg"] = c.ctl.desc()
		}
		swState.Unlock()
		reply(res, nil, nil)
	case "preload":
		// (navigationPreload's: a.Type what's asked, a.URL a header's value)
		r := swRegByID(a.ID)
		if r == nil {
			reply(nil, nil, swError("InvalidStateError", "The registration is no longer usable."))
			return
		}
		swState.Lock()
		defer swState.Unlock()
		switch a.Type {
		case "enable", "disable":
			if r.live == nil {
				what := map[string]string{"enable": "enable", "disable": "disable"}[a.Type]
				reply(nil, nil, swError("InvalidStateError", "Failed to execute '"+what+"' on 'NavigationPreloadManager': The registration does not have an active worker."))
				return
			}
			r.preload = a.Type == "enable"
			reply(nil, nil, nil)
		case "setHeaderValue":
			if r.live == nil {
				reply(nil, nil, swError("InvalidStateError", "Failed to execute 'setHeaderValue' on 'NavigationPreloadManager': The registration does not have an active worker."))
				return
			}
			r.preloadHeader = a.URL
			reply(nil, nil, nil)
		default:
			reply(map[string]any{"enabled": r.preload, "headerValue": r.preloadHeader}, nil, nil)
		}
	case "update", "unregister":
		r := swRegByID(a.ID)
		if r == nil {
			if name == "unregister" {
				reply(false, nil, nil)
				return
			}
			reply(nil, nil, swError("InvalidStateError", "Failed to update a ServiceWorker: The object is no longer usable."))
			return
		}
		if name == "unregister" {
			reply(r.unregister(), nil, nil)
			return
		}
		swState.Lock()
		n := r.newest()
		swState.Unlock()
		if n == nil {
			reply(nil, nil, swError("InvalidStateError", "Failed to update a ServiceWorker: The registration is not active."))
			return
		}
		b := e.swBase()
		go r.update(b, n.scriptURL, n.module, func(reg *swRegistration, err error) {
			if err != nil {
				reply(nil, nil, toSwErr(err))
				return
			}
			swState.Lock()
			d := reg.desc()
			swState.Unlock()
			reply(d, nil, nil)
		})

	// (a service worker's)
	case "done", "respond":
		e.swVer.answered(a.ID, swAnswer{ok: a.OK, err: a.Err, meta: a.Meta, body: body})
	case "skipWaiting":
		v := e.swVer
		swState.Lock()
		v.skip = true
		r := v.reg
		swState.Unlock()
		go func() {
			r.tryActivate()
			reply(nil, nil, nil)
		}()
	case "claim":
		v := e.swVer
		if err := v.reg.claim(v); err != nil {
			reply(nil, nil, toSwErr(err))
			return
		}
		reply(nil, nil, nil)
	case "matchAll", "getClient":
		v := e.swVer
		swState.Lock()
		var out []swClientDesc
		for _, c := range swState.clients {
			if c.key != v.reg.key {
				continue
			}
			if name == "getClient" {
				if c.id != a.URL {
					continue
				}
				d := c.desc()
				swState.Unlock()
				reply(d, nil, nil)
				return
			}
			if c.env == nil {
				continue
			}
			if c.ctl == v.reg || a.IncludeUncontrolled {
				out = append(out, c.desc())
			}
		}
		swState.Unlock()
		if name == "getClient" {
			reply(nil, nil, nil)
			return
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		if out == nil {
			out = []swClientDesc{}
		}
		reply(out, nil, nil)
	default:
		if strings.HasPrefix(name, "cache.") {
			e.cacheOp(name, arg, body, reply)
			return
		}
		reply(nil, nil, swError("NotSupportedError", "not supported: "+name))
	}
}

func toSwErr(err error) *swErr {
	var se *swErr
	if errors.As(err, &se) {
		return se
	}
	return swError("TypeError", err.Error())
}

func swRegByID(id uint64) *swRegistration {
	swState.Lock()
	defer swState.Unlock()
	for _, r := range swState.regs {
		if r.id == id {
			return r
		}
	}
	return nil
}

// swBase is what a service worker e starts is made with.
func (e *scriptEnv) swBase() *swBase {
	key, _ := e.idbOrigin()
	return &swBase{fetch: e.z.baseFetcher(), viewTS: e.z.viewTS, storageDir: e.z.storageDir, perms: e.z.perms, console: e.z, idbKey: key}
}

// swRegisterOp checks register()'s arguments and runs its job.
func (e *scriptEnv) swRegisterOp(script, scope, typ, uvc string, reply func(res any, body []byte, err *swErr)) {
	what := "Failed to register a ServiceWorker: "
	here := e.d.url
	if here == nil || here.Scheme != "http" && here.Scheme != "https" {
		reply(nil, nil, swError("SecurityError", what+"The URL protocol of the current origin ('"+origin(here)+"') is not supported."))
		return
	}
	su, err := e.d.base.Parse(script)
	if err != nil {
		reply(nil, nil, swError("TypeError", what+"The provided scriptURL ('"+script+"') is invalid."))
		return
	}
	su.Fragment, su.RawFragment = "", ""
	if su.Scheme != "http" && su.Scheme != "https" {
		reply(nil, nil, swError("TypeError", what+"The URL protocol of the script ('"+su.String()+"') is not supported."))
		return
	}
	if origin(su) != origin(here) {
		reply(nil, nil, swError("SecurityError", what+"The origin of the provided scriptURL ('"+origin(su)+"') does not match the current origin ('"+origin(here)+"')."))
		return
	}
	if strings.Contains(strings.ToLower(su.EscapedPath()), "%2f") || strings.Contains(strings.ToLower(su.EscapedPath()), "%5c") {
		reply(nil, nil, swError("TypeError", what+"The provided scriptURL includes a disallowed escape character."))
		return
	}
	var sc *url.URL
	if scope == "" {
		x := *su
		x.RawQuery = ""
		x.Path = x.Path[:strings.LastIndexByte(x.Path, '/')+1]
		x.RawPath = ""
		sc = &x
	} else {
		sc, err = e.d.base.Parse(scope)
		if err != nil {
			reply(nil, nil, swError("TypeError", what+"The provided scope ('"+scope+"') is invalid."))
			return
		}
	}
	sc.Fragment, sc.RawFragment = "", ""
	if sc.Scheme != "http" && sc.Scheme != "https" {
		reply(nil, nil, swError("TypeError", what+"The URL protocol of the scope ('"+sc.String()+"') is not supported."))
		return
	}
	if origin(sc) != origin(here) {
		reply(nil, nil, swError("SecurityError", what+"The origin of the provided scope ('"+origin(sc)+"') does not match the current origin ('"+origin(here)+"')."))
		return
	}
	if strings.Contains(strings.ToLower(sc.EscapedPath()), "%2f") || strings.Contains(strings.ToLower(sc.EscapedPath()), "%5c") {
		reply(nil, nil, swError("TypeError", what+"The provided scope ('"+sc.String()+"') includes a disallowed escape character."))
		return
	}
	if uvc == "" {
		uvc = "imports"
	}
	swRegister(e.swBase(), e.z.swKey(here), su, sc, typ == "module", uvc, func(r *swRegistration, err error) {
		if err != nil {
			reply(nil, nil, toSwErr(err))
			return
		}
		swState.Lock()
		d := r.desc()
		swState.Unlock()
		reply(d, nil, nil)
	})
}

// swPostTarget is where a message posted to a service worker (from a
// client) or to a client (from a service worker) goes: its runtime (nil
// with a version: one that's to be started first), and what to tell it
// of the message's source.
func (e *scriptEnv) swPostTarget(kind string, id string) (*scriptEnv, map[string]any, *swVersion) {
	switch kind {
	case "worker":
		// (from a client: its source is that client)
		var v *swVersion
		swState.Lock()
		for _, r := range swState.regs {
			for _, x := range []*swVersion{r.installing, r.waiting, r.live} {
				if x != nil && fmt.Sprint(x.id) == id {
					v = x
				}
			}
		}
		var src any
		if c := e.swClient; c != nil {
			src = c.desc()
		}
		swState.Unlock()
		extra := map[string]any{"source": src, "origin": origin(e.d.url)}
		if v == nil {
			return nil, nil, nil
		}
		swState.Lock()
		defer swState.Unlock()
		if v.run == nil || v.run.isGone() {
			return nil, extra, v // (to be started first)
		}
		return v.run.env, extra, v
	case "client":
		swState.Lock()
		defer swState.Unlock()
		c := swState.clients[id]
		if c == nil || c.env == nil || e.swVer == nil {
			return nil, nil, nil
		}
		return c.env, map[string]any{"source": e.swVer.desc(), "reg": e.swVer.reg.desc(), "origin": origin(e.swVer.scriptURL)}, nil
	}
	return nil, nil, nil
}

// swDeliver is a message (pk, packed for dst) going to where
// swPostTarget said: a service worker's a message event (it runs till
// that's handled), a client's to its container.
func swDeliver(dst *scriptEnv, extra map[string]any, v *swVersion, pk *packet) {
	if v != nil {
		go v.eventCtx(context.Background(), "message", extra, nil, pk)
		return
	}
	dst.swEmit("message", extra, nil, pk)
}

// ----------------------------------------- a navigation passed through --

// swNavs are the navigations service workers have been sent fetch events
// for, while they're answering them, by token: a service worker's fetch
// of one (its fetch event's request, as it was) goes as the navigation
// would have (its referrer, initiator, mode and destination), not as a
// script's request.
var swNavs struct {
	sync.Mutex
	m map[string]*swNav
}

type swNav struct {
	q    Request
	body []byte
}

func swNavKeep(q *Request, body []byte) string {
	b := make([]byte, 12)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	swNavs.Lock()
	defer swNavs.Unlock()
	if swNavs.m == nil {
		swNavs.m = map[string]*swNav{}
	}
	swNavs.m[tok] = &swNav{q: *q, body: body}
	return tok
}

func swNavDrop(tok string) {
	swNavs.Lock()
	delete(swNavs.m, tok)
	swNavs.Unlock()
}

// swNavRequest is the navigation tok is (in a service worker), or nil.
func (e *scriptEnv) swNavRequest(tok string) *swNav {
	if e.swVer == nil {
		return nil
	}
	swNavs.Lock()
	defer swNavs.Unlock()
	return swNavs.m[tok]
}

// openNav fetches navigation n (to u, with method, headers and body, as
// the service worker's request has them) for a service worker: its
// redirects not followed (an opaque redirect), as a navigation's
// request's aren't.
func (e *scriptEnv) openNav(ctx context.Context, n *swNav, u *url.URL, method string, headers [][]string, body []byte) (*hostReply, io.ReadCloser, error) {
	q := n.q
	q.URL, q.Method, q.Redirect = u, method, "manual"
	q.Header = http.Header{}
	for _, kv := range headers {
		if len(kv) == 2 && !forbiddenHeader(kv[0]) {
			q.Header.Add(kv[0], kv[1])
		}
	}
	for _, k := range []string{"Cache-Control", "Pragma"} {
		if v := n.q.Header.Get(k); v != "" && q.Header.Get(k) == "" {
			q.Header.Set(k, v)
		}
	}
	q.Body = nil
	if len(body) > 0 && method != http.MethodGet && method != http.MethodHead {
		q.Body = bytes.NewReader(body)
	}
	r, err := e.z.fetch.Fetch(ctx, &q)
	if err != nil {
		return nil, nil, errors.New("TypeError: Failed to fetch (" + err.Error() + ")")
	}
	if s := r.Status; (s == 301 || s == 302 || s == 303 || s == 307 || s == 308) && r.Header.Get("Location") != "" {
		r.Body.Close()
		return &hostReply{Status: 0, URL: u.String(), Type: "opaqueredirect"}, io.NopCloser(bytes.NewReader(nil)), nil
	}
	reply := &hostReply{Status: r.Status, StatusText: http.StatusText(r.Status), URL: r.URL.String(), Type: "basic"}
	for k, vs := range r.Header {
		lk := strings.ToLower(k)
		if lk == "set-cookie" || lk == "set-cookie2" {
			continue
		}
		for _, v := range vs {
			reply.Headers = append(reply.Headers, []string{lk, v})
		}
	}
	if r.ContentType != "" && r.Header.Get("Content-Type") == "" {
		reply.Headers = append(reply.Headers, []string{"content-type", r.ContentType})
	}
	return reply, r.Body, nil
}

// preload is navigation preload: navigation q fetched (with its
// Service-Worker-Navigation-Preload header) while v's fetch event for it
// runs, and v's told what came (its preloadResponse), by tok.
func (v *swVersion) preload(ctx context.Context, q *Request, body []byte, val, tok string, fetch func(*Request) (*Response, error)) {
	nq := *q
	nq.Header = q.Header.Clone()
	if nq.Header == nil {
		nq.Header = http.Header{}
	}
	nq.Header.Set("Service-Worker-Navigation-Preload", val)
	nq.Redirect = "manual"
	nq.Body = nil
	if body != nil {
		nq.Body = bytes.NewReader(body)
	}
	res := map[string]any{"nav": tok}
	var b []byte
	resp, err := fetch(&nq)
	if err != nil {
		res["err"] = err.Error()
	} else {
		// (what came of a body that broke off: its headers came, so it
		// resolves)
		b, _ = io.ReadAll(io.LimitReader(resp.Body, MaxBody))
		resp.Body.Close()
		{
			m := swResponseMeta{Status: resp.Status, StatusText: http.StatusText(resp.Status), URL: resp.URL.String(), Type: "basic"}
			if s := resp.Status; s >= 300 && s < 400 && resp.Header.Get("Location") != "" {
				m = swResponseMeta{Type: "opaqueredirect", URL: q.URL.String()}
				b = nil
			}
			for k, vs := range resp.Header {
				if lk := strings.ToLower(k); lk != "set-cookie" && m.Type == "basic" {
					for _, x := range vs {
						m.Headers = append(m.Headers, [2]string{lk, x})
					}
				}
			}
			if resp.ContentType != "" && resp.Header.Get("Content-Type") == "" && m.Type == "basic" {
				m.Headers = append(m.Headers, [2]string{"content-type", resp.ContentType})
			}
			res["meta"] = m
		}
	}
	swState.Lock()
	run := v.run
	swState.Unlock()
	if run != nil && !run.isGone() {
		run.env.swEmit("preload", res, b, nil)
	}
}
