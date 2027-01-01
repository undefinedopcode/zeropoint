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
	"cmp"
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
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/text"
)

//go:embed zscript_sw.js
var scriptSWJS string

//go:embed zscript_urlpattern.js
var scriptURLPatternJS string

//go:embed zscript_observable.js
var scriptObservableJS string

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
	leaving map[*swRegistration]bool // those unregistered, not yet gone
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
	checked       time.Time  // when its scripts were last asked for
	checks        bool       // they're to be, soon (checkSoon)
	parsing       *swVersion // one whose script's being run for the first time
	// what it's asked to hear of the cookies (cookiestore.go), and the
	// changes its worker's yet to be told of
	cookieSubs []cookieSub
	cookieStop func()
	cookieNews []map[string]any
	cookieBusy bool
}

// swVersion is a service worker: a version of a registration's script.
type swVersion struct {
	id        uint64
	reg       *swRegistration
	active    chan struct{} // closed once it's activated (made as it begins to)
	scriptURL *url.URL
	module    bool
	src       []byte
	imports   *swImports   // the scripts it imports, as it got them
	routes    []swRoute    // its static routes (swrouter.go)
	policy    string       // its referrer policy (its script's response's)
	csp       []*cspPolicy // its Content Security Policies (the same)
	fetches   bool         // its script listened for fetch events
	state     string       // parsed, installing, installed, activating, activated, redundant
	skip      bool         // skipWaiting() was called
	skipped   []func()     // answers to that, for when it's activating
	base      *swBase
	// Its runtime, while it runs: started, it's evaluated (ok's sent
	// once it has been); what it's sent and is waiting for an answer to,
	// by id; its idle timer.
	run      *worker
	ran      chan error
	waits    map[uint64]chan swAnswer
	inflight int
	// mail is the messages on their way to it, in the order posted (they
	// may wait for it to start); posting says a goroutine's sending them.
	mail    []swMail
	posting bool
	idle    *time.Timer
}

// swMail is a message for a service worker: its event's data, what was
// sent, and its sender.
type swMail struct {
	from  *scriptEnv
	extra map[string]any
	pk    *packet
}

// post sends v a message, after those before it (from any goroutine).
func (v *swVersion) post(m swMail) {
	swState.Lock()
	defer swState.Unlock()
	if v.run != nil && !v.run.isGone() {
		m.pk.bound(v.run.env) // (what's sent to its ports waits there)
	}
	v.mail = append(v.mail, m)
	if v.posting {
		return
	}
	v.posting = true
	go func() {
		for {
			swState.Lock()
			if len(v.mail) == 0 {
				v.posting = false
				swState.Unlock()
				return
			}
			m := v.mail[0]
			v.mail = v.mail[1:]
			swState.Unlock()
			if wait, err := v.send("message", m.extra, nil, m.pk); err != nil {
				m.from.lost(m.pk)
			} else {
				go wait(context.Background())
			}
		}
	}()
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
	from       *url.URL      // the page that registered it
	cookies    cookieContext // which cookies it sees
}

// swClient is a window (a document) as service workers see it.
type swClient struct {
	w      *worker   // (a worker's: nil, a window's)
	parent *swClient // (a blob: worker's: its owner's, whose controller is its)
	seq    uint64    // its place in the order clients were made
	id     string
	z      *Zero
	env    *scriptEnv // (nil till its document's runtime is made)
	url    *url.URL
	key    string
	nested bool
	// whether it or a frame in it has the focus, and when it last had it
	// itself (a seq; 0: it hasn't); top is the page it's in
	focused bool
	focusAt uint64
	top     *Zero
	ctl     *swRegistration // what controls it (its active worker's the controller)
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
	ok     bool
	err    string
	meta   *swResponseMeta
	hidden *hiddenBody // an opaque one's
	body   []byte
	stream *swStream // its body, if that's coming still
}

type swResponseMeta struct {
	Status     int         `json:"status"`
	StatusText string      `json:"statusText"`
	Headers    [][2]string `json:"headers"`
	URL        string      `json:"url"`
	Type       string      `json:"type"`
	Redirected bool        `json:"redirected"`
	Stream     uint64      `json:"stream,omitempty"` // (swStream's, its body)
	// (an opaque redirect's)
	Location       string `json:"location,omitempty"`
	RedirectStatus int    `json:"redirectStatus,omitempty"`
	// (an opaque one's: hiddenBody's id)
	Hidden         string `json:"hidden,omitempty"`
	RedirectPolicy string `json:"redirectPolicy,omitempty"` // (its Referrer-Policy: the internal response's)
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
	if t := c.kind(); t != "window" {
		return swClientDesc{ID: c.id, URL: c.url.String(), Type: t, FrameType: "none"}
	}
	ft := "top-level"
	if c.nested {
		ft = "nested"
	}
	return swClientDesc{ID: c.id, URL: c.url.String(), Type: "window", FrameType: ft, VisibilityState: "visible", Focused: c.focused}
}

// swFocused has the page's clients know which of them the focus is in now.
func (z *Zero) swFocused() {
	top := z.top()
	swState.Lock()
	defer swState.Unlock()
	if len(swState.clients) == 0 {
		return
	}
	in := map[*Zero]bool{}
	at := top.focusedPage()
	if !top.asleep {
		for f := top; ; f = f.frameFocus.child {
			in[f] = true
			if f.frameFocus == nil {
				break
			}
		}
	}
	for _, c := range swState.clients {
		if c.w != nil || c.top != top {
			continue
		}
		c.focused = in[c.z]
		if c.focused && c.z == at {
			c.focusAt = swNextID()
		}
	}
}

// swAddClient adds c to the clients (swState's lock).
func swAddClient(c *swClient) {
	if swState.clients == nil {
		swState.clients = map[string]*swClient{}
	}
	c.seq = swNextID()
	swState.clients[c.id] = c
}

// kind is its client type: window, worker or sharedworker.
func (c *swClient) kind() string {
	switch {
	case c.w == nil:
		return "window"
	case c.w.shared:
		return "sharedworker"
	}
	return "worker"
}

// ------------------------------------------------------ worker clients --

// swWorkerClient makes w (a worker of e's) a client: a blob: worker's of
// e's controller (it's e's, inherited; a data: one's of none); another's of
// the registration its script's in the scope of, once its script's asked
// for (see workerFetcher). Its requests go to that.
func (e *scriptEnv) swWorkerClient(w *worker) {
	wz := w.env.z
	wz.fetch = &workerFetcher{f: wz.fetch, w: w}
	owner := e.swClient
	if _, opaque := e.idbOrigin(); opaque || owner == nil && e.worker == nil {
		return // (an opaque origin's: a sandboxed frame's, say)
	}
	c := &swClient{w: w, id: swNewClientID(), z: wz, url: w.url, env: w.env}
	swState.Lock()
	defer swState.Unlock()
	if owner != nil {
		c.key = owner.key
		if w.url.Scheme == "blob" {
			c.ctl, c.parent = owner.ctl, owner
		}
	} else {
		c.key = e.z.swKey(w.url)
	}
	swAddClient(c)
	w.env.swClient = c
}

// workerFetcher is a worker's fetcher: its script's request is the
// service worker's whose scope that's in (a fetch event, from the client
// that made it, for the worker's client); what it asks for after, its
// controller's.
type workerFetcher struct {
	f    Fetcher
	w    *worker
	once sync.Once
	// asked is set once the worker's script has been: that's in the
	// timeline of the page that made it, the rest in the worker's.
	asked atomic.Bool
}

// isMain says whether r is for the worker's own script.
func (wf *workerFetcher) isMain(r *Request) bool {
	a, b := *r.URL, *wf.w.url
	a.Fragment, a.RawFragment, b.Fragment, b.RawFragment = "", "", "", ""
	return a.String() == b.String()
}

func (wf *workerFetcher) Fetch(ctx context.Context, r *Request) (*Response, error) {
	r.page = &hintPrefs{} // (workers ask for no client hints)
	if wf.isMain(r) && !wf.asked.Swap(true) {
		u := *wf.w.url // (with its fragment)
		r.URL = &u
		if r.by = "other"; wf.w.shared {
			r.by = "-" // (no one page's)
		}
		return wf.fetch(ctx, r)
	}
	l, rec := wf.w.env.z.timed(r)
	resp, err := wf.fetch(ctx, r)
	if rec != nil {
		l.timing(rec, resp, err)
	}
	return resp, err
}

func (wf *workerFetcher) fetch(ctx context.Context, r *Request) (*Response, error) {
	if r.NoSW || r.Upgrade || r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		r.NoSW = true
		return wf.f.Fetch(ctx, r)
	}
	c := wf.w.env.swClient
	if c == nil {
		r.NoSW = true
		return wf.f.Fetch(ctx, r)
	}
	main := false
	if wf.isMain(r) {
		wf.once.Do(func() { main = true })
	}
	net := func(q *Request) (*Response, error) {
		q.NoSW = true
		return wf.f.Fetch(ctx, q)
	}
	swState.Lock()
	var reg *swRegistration
	from := ""
	if main {
		if x := swMatch(c.key, r.URL); x != nil && x.live != nil {
			reg = x
		}
		c.ctl = reg
		if o := wf.w.owner; o != nil && o.swClient != nil {
			from = o.swClient.id
		}
	} else {
		reg = c.ctl
		from = c.id
	}
	swState.Unlock()
	if reg == nil {
		return net(r)
	}
	q := r
	resulting := ""
	if main {
		x := *r
		x.Dest, x.Mode = c.kind(), "same-origin"
		q, resulting = &x, c.id
	}
	resp, ok, err := reg.fetchEvent(ctx, q, from, resulting, net)
	for hop := 0; main && ok && err == nil; hop++ {
		// (its script's elsewhere, says the service worker: the one whose
		// scope that's in is asked next, and controls it; with none there it
		// keeps the one it had, and the network has the script)
		to, bad := redirectTo(resp, q.URL)
		if to == nil && !bad {
			break
		}
		resp.Body.Close()
		if bad || hop >= 20 {
			return nil, errors.New("the worker's script was redirected to nowhere")
		}
		x := *q
		x.URL = to
		q = &x
		swState.Lock()
		next := swMatch(c.key, to)
		if next != nil && next.live != nil && origin(to) == origin(wf.w.url) {
			c.ctl, c.url = next, to
		} else {
			next = nil
		}
		swState.Unlock()
		if next == nil {
			ok = false
			break
		}
		resp, ok, err = next.fetchEvent(ctx, q, from, resulting, net)
	}
	if !ok {
		y := *r
		y.URL = q.URL
		return net(&y)
	}
	return resp, err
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
// (hop: it's a redirect of the navigation before, whose client it keeps
// if it's to the same origin.)
func (z *Zero) swNavigating(ctx context.Context, r *Request, hop bool, fetch func(*Request) (*Response, error)) (*Response, bool, error) {
	if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		return nil, false, nil
	}
	if h := z.host; h != nil && (h.el.Tag == "embed" || h.el.Tag == "object") || !z.boxedBy(nil).allows("allow-same-origin") {
		if old := z.swNav.Swap(nil); old != nil {
			swDrop(old)
		}
		return nil, false, nil // (a plug-in's content, or of no origin: no worker's)
	}
	key := z.swKey(r.URL)
	swState.Lock()
	reg := swMatch(key, r.URL)
	if reg != nil && (reg.live == nil || reg.live.state == "redundant") {
		reg = nil
	}
	c := z.swNav.Load()
	var was *swRegistration
	if hop && c != nil && swState.clients[c.id] == c && origin(c.url) == origin(r.URL) {
		was = c.ctl
		c.url, c.key, c.ctl = r.URL, key, reg
		swState.Unlock()
		if was != nil && was != reg {
			go was.unused()
		}
	} else {
		c = &swClient{id: swNewClientID(), z: z, url: r.URL, key: key, nested: z.host != nil, top: z.top(), ctl: reg}
		swAddClient(c)
		swState.Unlock()
		if old := z.swNav.Swap(c); old != nil {
			swDrop(old) // (a navigation that didn't come to a document)
		}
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
	if c == nil || r.Upgrade || r.Dest == "embed" || r.Dest == "object" || r.by == "embed" || r.by == "object" || r.URL.Scheme != "http" && r.URL.Scheme != "https" {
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
	shown := z.shownURL()
	z.mu.Lock()
	before := e.d.initial || z.doc != e.d
	z.mu.Unlock()
	swState.Lock()
	defer swState.Unlock()
	c := z.swDoc.Load()
	if c == nil || c.env != nil || noFragment(c.url) != noFragment(e.d.url) {
		c = &swClient{id: swNewClientID(), z: z, url: e.d.url, key: z.swKey(e.d.url), nested: z.host != nil, top: z.top()}
		swAddClient(c)
		// (a frame's blank page's may be made, for a script that's reached
		// it, when the client of the page it's going to is there already:
		// that's left for that page)
		if old := z.swDoc.Load(); old == nil || old.env != nil || !before {
			if z.swDoc.Store(c); old != nil && old.env == nil {
				delete(swState.clients, old.id)
			}
		}
	}
	if h := z.host; c.ctl == nil && h != nil && h.parent != nil && shown == "about:srcdoc" {
		// (a srcdoc's: its page's controller. A blob:'s or blank one's has
		// none, in Chrome)
		if p := h.parent.js; p != nil && p.swClient != nil {
			c.ctl, c.key = p.swClient.ctl, p.swClient.key
		}
	}
	c.env, c.focused = e, z.hasFocus()
	if z.sandboxed("allow-same-origin") {
		// (its policy's sandbox leaves it no origin: it's no client of its
		// navigation's, nor are there others to hear of it)
		delete(swState.clients, c.id)
		c.ctl, c.pending = nil, nil
	}
	c.url = e.d.url // (with its fragment)
	if u, err := url.Parse(shown); err == nil && u.Scheme == "about" {
		c.url = u
	}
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
	if r.controls() && (r.uninstalling || r.waiting == nil || !r.waiting.skip) {
		swState.Unlock()
		return
	}
	if r.uninstalling {
		var fs []func()
		if !r.busy() {
			fs = r.clear()
		}
		swState.Unlock()
		swDo(fs)
		return
	}
	swState.Unlock()
	r.tryActivate()
}

// busy says whether any of r's versions has events it's yet to be done
// with (swState's lock).
func (r *swRegistration) busy() bool {
	for _, v := range []*swVersion{r.installing, r.waiting, r.live} {
		if v != nil && v.inflight > 0 {
			return true
		}
	}
	return false
}

// clear ends r's versions (swState's lock).
func (r *swRegistration) clear() []func() {
	var fs []func()
	if v := r.parsing; v != nil {
		r.parsing, v.state = nil, "redundant"
		v.stop()
		select {
		case v.ran <- errors.New("unregistered"):
		default:
		}
	}
	all := []*swVersion{r.installing, r.waiting, r.live}
	r.installing, r.waiting, r.live = nil, nil, nil // (they're none of its when that's told)
	delete(swState.leaving, r)
	for _, v := range all {
		if v != nil {
			fs = append(fs, v.setState("redundant")...)
			v.stop()
		}
	}
	return fs
}

// ---------------------------------------------------------------- jobs --

// swScriptType says whether a service worker's script may be of media
// type ct (JavaScript's, only).
func swScriptType(ct string) bool {
	return ct != "" && jsType(ct)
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
	swState.Unlock()
	go r.update(b, script, module, uvc, reply)
}

// update is the Update job: the script fetched, and if it's new, a new
// version installed (and maybe activated). reply hears the job's result
// (nil: its registration). uvc is its updateViaCache from here on, once the
// script has come ("": as it was).
func (r *swRegistration) update(b *swBase, script *url.URL, module bool, uvc string, reply func(*swRegistration, error)) {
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
	swState.Lock()
	n := r.newest()
	via := cmp.Or(uvc, r.updateViaCache)
	stale := time.Since(r.checked) > swStale // (or never looked at)
	fresh, freshLibs := stale || via != "all", stale || via == "none"
	r.checked = time.Now()
	swState.Unlock()
	src, head, err := r.getScript(b, script, fresh)
	if err != nil {
		if se, ok := err.(*swErr); ok && n != nil && se.name == "SecurityError" {
			name := se.name
			if strings.Contains(se.msg, "behind a redirect") {
				name = "TypeError"
			}
			err = swError(name, strings.Replace(se.msg, "Failed to register", "Failed to update", 1))
		}
		fail(err)
		return
	}
	settled := func() {
		swState.Lock()
		var fs []func()
		if r.updateViaCache != via {
			r.updateViaCache = via
			fs = swTell(r, "changed", nil)
		}
		swState.Unlock()
		swDo(fs)
	}
	libs := &swImports{fresh: freshLibs}
	if n != nil && n.scriptURL.String() == script.String() && n.module == module && bytes.Equal(n.src, src) && !n.imports.changed(b, script, freshLibs) {
		settled()
		if reply != nil {
			reply(r, nil) // (no change)
		}
		return
	}
	swState.Lock()
	v := &swVersion{id: swNextID(), reg: r, scriptURL: script, module: module, src: src, imports: libs, state: "parsed", base: b,
		policy: parseReferrerPolicy(head.Values("Referrer-Policy")), csp: headerCSP(head)}
	r.parsing = v
	swState.Unlock()
	// It's run (evaluated) first: one that throws isn't installed.
	err = v.start()
	swState.Lock()
	gone := r.parsing != v
	r.parsing = nil
	swState.Unlock()
	if gone {
		fail(swError("AbortError", "Failed to register a ServiceWorker for scope ('"+r.scope.String()+"') with script ('"+script.String()+"'): ServiceWorker cannot be started"))
		return
	}
	if err != nil {
		v.stop()
		fail(swError("TypeError", "ServiceWorker script evaluation failed"))
		return
	}
	settled()
	r.install(v, reply)
}

// getScript gets a version's script and its response's headers: by
// default (updateViaCache "imports" or "none"), from the network, not the
// HTTP cache.
func (r *swRegistration) getScript(b *swBase, script *url.URL, fresh bool) ([]byte, http.Header, error) {
	h := http.Header{"Service-Worker": {"script"}}
	if fresh {
		h.Set("Cache-Control", "max-age=0")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	resp, err := b.fetch.Fetch(ctx, &Request{URL: script, Header: h, Dest: "serviceworker", Mode: "same-origin", Redirect: "manual", Initiator: r.scope, Referrer: b.from, bare: true})
	if err != nil {
		return nil, nil, swError("TypeError", "Failed to register a ServiceWorker for scope ('"+r.scope.String()+"') with script ('"+script.String()+"'): An unknown error occurred when fetching the script.")
	}
	defer resp.Body.Close()
	what := "Failed to register a ServiceWorker for scope ('" + r.scope.String() + "') with script ('" + script.String() + "'): "
	if resp.Status/100 == 3 && resp.Header.Get("Location") != "" {
		return nil, nil, swError("SecurityError", what+"The script resource is behind a redirect, which is disallowed.")
	}
	if resp.Status < 200 || resp.Status > 299 {
		return nil, nil, swError("TypeError", what+fmt.Sprintf("A bad HTTP response code (%d) was received when fetching the script.", resp.Status))
	}
	if resp.URL != nil && resp.URL.String() != script.String() {
		return nil, nil, swError("SecurityError", what+"The script resource is behind a redirect, which is disallowed.")
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" && resp.ContentType != "" {
		ct = resp.ContentType
	}
	if !swScriptType(ct) {
		t, _, _ := mime.ParseMediaType(ct)
		return nil, nil, swError("SecurityError", what+"The script has an unsupported MIME type ('"+t+"').")
	}
	// Its scope must be within where it may be: its directory, or what
	// Service-Worker-Allowed says.
	max := *script
	max.RawQuery, max.Fragment = "", ""
	max.Path = max.Path[:strings.LastIndexByte(max.Path, '/')+1]
	if a := resp.Header.Get("Service-Worker-Allowed"); a != "" {
		au, err := refURL(script, a)
		if err != nil || origin(au) != origin(script) {
			return nil, nil, swError("SecurityError", what+"The Service-Worker-Allowed header is another origin's, or no address.")
		}
		max.Path = au.Path
	}
	if !strings.HasPrefix(r.scope.Path, max.Path) {
		return nil, nil, swError("SecurityError", what+"The path of the provided scope ('"+r.scope.Path+"') is not under the max scope allowed ('"+max.Path+
			"'). Adjust the scope, move the Service Worker script, or use the Service-Worker-Allowed HTTP header to allow the scope.")
	}
	src, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody))
	return src, resp.Header, err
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
	v.imports.settle()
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
	if w == nil || r.live != nil && (r.live.state == "activating" || r.live.inflight > 0 || !w.skip && r.controls()) {
		swState.Unlock()
		return
	}
	var fs []func()
	if old := r.live; old != nil {
		fs = append(fs, old.setState("redundant")...)
		old.stop()
	}
	r.waiting, r.live = nil, w
	w.active = make(chan struct{})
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
	defer close(w.active)
	wait, err := w.send("activate", nil, nil, nil)
	swState.Lock()
	fs = w.skipped
	w.skipped = nil
	swState.Unlock()
	swDo(fs)
	if err == nil {
		wait(context.Background()) // (an activate event's failing doesn't stop it)
	}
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
	r.unsubscribeAll()
	if swState.leaving == nil {
		swState.leaving = map[*swRegistration]bool{}
	}
	swState.leaving[r] = true
	var fs []func()
	if !r.controls() && !r.busy() {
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
	take := func(c *swClient) {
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
	for _, c := range swState.clients {
		if c.key != r.key || c.ctl == r || c.parent != nil || swMatch(c.key, c.url) != r {
			continue
		}
		take(c)
	}
	// (blob: and data: workers go with their owners, theirs with theirs)
	for more := true; more; {
		more = false
		for _, c := range swState.clients {
			if c.parent != nil && c.ctl != r && c.parent.ctl == r {
				take(c)
				more = true
			}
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
		if v.run.streams > 0 {
			v.run.leaving = true // (once what it's answering with has come)
		} else {
			v.run.terminate()
		}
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
	wait, err := v.send(kind, data, body, pk)
	if err != nil {
		return swAnswer{err: err.Error()}
	}
	return wait(ctx)
}

// send sends v an event, started if it isn't running: wait gives its
// answer.
func (v *swVersion) send(kind string, data map[string]any, body []byte, pk *packet) (wait func(context.Context) swAnswer, err error) {
	if err := v.start(); err != nil {
		return nil, fmt.Errorf("the service worker didn't start: %w", err)
	}
	swState.Lock()
	if v.run == nil || v.run.isGone() {
		swState.Unlock()
		return nil, errors.New("the service worker stopped")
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
	if pk != nil {
		pk.bound(env)
	}
	env.swEmit(kind, data, body, pk)
	return func(ctx context.Context) swAnswer {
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
		v.rested()
		swState.Unlock()
		return a
	}, nil
}

// rested has what waits for v to have nothing to do (its replacement's
// activating, its registration's going) go on, if that's so (swState's
// lock).
func (v *swVersion) rested() {
	if r := v.reg; v.inflight == 0 && (r.uninstalling || r.live == v && r.waiting != nil) {
		go r.unused()
	}
}

// answered is v's answer to event id (from its runtime).
func (v *swVersion) answered(id uint64, a swAnswer) {
	swState.Lock()
	defer swState.Unlock()
	if ch := v.waits[id]; ch != nil {
		delete(v.waits, id)
		ch <- a
	} else if a.stream != nil {
		go a.stream.Close() // (nobody's waiting for it)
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
	Cache          string      `json:"cache,omitempty"`
	Integrity      string      `json:"integrity,omitempty"`
	Keepalive      bool        `json:"keepalive,omitempty"`
	History        bool        `json:"history,omitempty"` // (Back or Forward)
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
	if v.active != nil {
		// (it hears of fetches once it's activated)
		select {
		case <-v.active:
		case <-ctx.Done():
			return nil, true, ctx.Err()
		}
	}
	r.checkSoon(resulting != "" && (q.Dest == "document" || q.Dest == "iframe" || q.Dest == "frame"))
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
		ReferrerPolicy: cmp.Or(q.ReferrerPolicy, "strict-origin-when-cross-origin"), Credentials: cmp.Or(q.creds, "include"),
		Cache: q.CacheMode, Integrity: q.integrity, Keepalive: q.life != nil, History: q.past}
	if m.Method == "" {
		m.Method = "GET"
	}
	switch {
	case m.Mode == "" && (q.Dest == "document" || q.Dest == "iframe" || q.Dest == "frame"):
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
	m.Reload = m.Mode == "navigate" && q.CacheMode == "no-cache"
	if q.creds == "" && (q.Anonymous || m.Mode == "cors") {
		m.Credentials = "same-origin"
	}
	if m.Destination == "empty" {
		m.Destination = ""
	}
	if ref := cmp.Or(q.refer, q.Referrer); ref != nil && !q.unreferred {
		m.Referrer = referrerFor(ref, q.URL, m.ReferrerPolicy)
	}
	accept := true
	for k, vs := range q.Header {
		switch k {
		case "Origin":
			continue // (the network's to add)
		case "Cache-Control", "Pragma":
			if q.CacheMode != "" && q.CacheMode != "default" {
				continue // (its cache mode's)
			}
		case "Accept":
			accept = false
		}
		for _, x := range vs {
			m.Headers = append(m.Headers, [2]string{strings.ToLower(k), byteString(x)})
		}
	}
	if accept {
		m.Headers = append(m.Headers, [2]string{"accept", acceptFor(q.Dest)})
	}
	if q.asked != nil && trustworthy(q.URL) {
		for k, vs := range q.asked.hintsFor(q, q.URL) {
			m.Headers = append(m.Headers, [2]string{strings.ToLower(k), vs[0]})
		}
	}
	sort.Slice(m.Headers, func(i, j int) bool { return m.Headers[i][0] < m.Headers[j][0] })
	if rt := v.route(q, &m); rt != nil {
		// (a static route's: before any fetch event)
		switch rt.Source {
		case "network":
			return nil, false, nil
		case "cache":
			if resp := fromCache(r.key, rt.CacheName, &m); resp != nil {
				return resp, true, nil
			}
			return nil, false, nil
		case "race-network-and-fetch-handler":
			q2 := *q
			q2.Body = nil
			return raceRoute(&q2, body, fetch, func() (*Response, bool, error) {
				q3 := q2
				if body != nil {
					q3.Body = bytes.NewReader(body)
				}
				return r.dispatchFetch(ctx, v, &q3, m, body, client, resulting, fetch)
			})
		}
	}
	return r.dispatchFetch(ctx, v, q, m, body, client, resulting, fetch)
}

// swReply is a fetch()'s answer a service worker gave (r): the page has
// it as it is, with no CORS checks of the page's own (an opaque one,
// only in no-cors mode).
func (e *scriptEnv) swReply(r *Response, mode string) (*hostReply, io.ReadCloser, error) {
	if r.swType == "opaque" {
		if mode != "no-cors" {
			r.Body.Close()
			return nil, nil, errors.New("TypeError: Failed to fetch (the service worker's answer was opaque)")
		}
		return opaqueReply(r)
	}
	typ := r.swType
	if typ == "default" {
		typ = "basic"
	}
	reply := &hostReply{Status: r.Status, StatusText: r.statusText(), URL: r.URL.String(), Type: typ, Redirected: r.swMoved}
	for k, vs := range r.Header {
		for _, v := range vs {
			reply.Headers = append(reply.Headers, []string{strings.ToLower(k), v})
		}
	}
	return reply, r.Body, nil
}

// swControlled says whether c, e's client, has a service worker (its
// requests are that one's to answer first).
func (e *scriptEnv) swControlled(c *swClient) bool {
	if c == nil || e.swVer != nil {
		return false
	}
	swState.Lock()
	defer swState.Unlock()
	return c.ctl != nil && c.ctl.live != nil
}

// dispatchFetch fires v's fetch event for q (m), and makes its answer a
// response.
func (r *swRegistration) dispatchFetch(ctx context.Context, v *swVersion, q *Request, m swRequestMeta, body []byte, client, resulting string, fetch func(*Request) (*Response, error)) (*Response, bool, error) {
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
	case "opaqueredirect":
		if rm.Location == "" && a.hidden != nil {
			resp, err := a.hidden.response() // (it goes nowhere: shown as it is)
			if err == nil {
				resp.swType = ""
			}
			return resp, true, err
		}
		// (the redirect it is: followed, or not, as the request says)
		resp := &Response{URL: q.URL, Status: rm.RedirectStatus, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}
		if resp.Status < 300 || resp.Status > 399 {
			resp.Status = 302
		}
		if rm.Location != "" {
			resp.Header.Set("Location", rm.Location)
		}
		if rm.RedirectPolicy != "" {
			resp.Header.Set("Referrer-Policy", rm.RedirectPolicy)
		}
		return resp, true, nil
	case "opaque":
		if a.hidden != nil {
			resp, err := a.hidden.response()
			return resp, true, err
		}
		// (With nothing kept of it, what it's for comes from the network.)
		if rm.URL != "" {
			if u, err := url.Parse(rm.URL); err == nil && u.String() != q.URL.String() {
				nq := *q
				nq.URL = u
				resp, err := fetch(&nq)
				return resp, true, err
			}
		}
		return nil, false, nil
	}
	resp := &Response{URL: q.URL, Status: rm.Status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(a.body)), swNoURL: rm.URL == "", swType: rm.Type, swMoved: rm.Redirected}
	resp.wire.Reason = &rm.StatusText
	if a.stream != nil {
		resp.Body = a.stream.until(ctx)
	}
	if rm.URL != "" {
		if u, err := url.Parse(rm.URL); err == nil {
			resp.URL = u
		}
	}
	for _, h := range rm.Headers {
		resp.Header.Add(h[0], h[1])
	}
	resp.ContentType, resp.Charset = headerType(resp.Header)
	return resp, true, nil
}

func noFragment(u *url.URL) string {
	x := *u
	x.Fragment, x.RawFragment = "", ""
	return x.String()
}

// swWants says whether a navigation to u is a service worker's to hear
// of (it's in the scope of one that's active).
func (z *Zero) swWants(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	swState.Lock()
	defer swState.Unlock()
	r := swMatch(z.swKey(u), u)
	return r != nil && r.live != nil
}

// redirectTo is where resp redirects (nil: it doesn't); bad says it's
// one that can't be followed (a relative one with no URL to be relative
// to).
func redirectTo(resp *Response, from *url.URL) (*url.URL, bool) {
	if resp.Status < 300 || resp.Status > 399 || resp.Status == 304 {
		return nil, false
	}
	l := resp.Header.Get("Location")
	if l == "" {
		return nil, false
	}
	if resp.swNoURL {
		if u, err := url.Parse(l); err != nil || !u.IsAbs() {
			return nil, true
		}
	}
	at := from
	if resp.URL != nil {
		at = resp.URL
	}
	u, err := refURL(at, l)
	if err != nil {
		return nil, true
	}
	if !strings.Contains(l, "#") && from != nil {
		// (a Location without a fragment keeps the request's)
		u.Fragment, u.RawFragment = from.Fragment, from.RawFragment
	}
	return u, false
}

// swFetch is a request of z's page's as service workers have it: a
// navigation each of whose hops (its redirects) the worker whose scope
// it's in hears of; another request, its controller's to answer (a
// redirect it answers with followed from the network, as the request's
// redirect mode says).
func (ff *frameFetcher) swFetch(ctx context.Context, r *Request) (*Response, error) {
	z := ff.z
	net := func(q *Request) (*Response, error) { return ff.f.Fetch(ctx, q) }
	if r.Mode != "navigate" {
		// (a redirect the worker answers with is followed, the worker
		// asked again: twenty at most)
		for n := 0; ; n++ {
			resp, ok, err := z.swIntercept(ctx, r, net)
			if !ok {
				return ff.f.Fetch(ctx, r)
			}
			if err != nil || r.Redirect == "manual" {
				return resp, err
			}
			to, bad := redirectTo(resp, r.URL)
			if to == nil && !bad {
				return resp, nil
			}
			resp.Body.Close()
			switch {
			case bad:
				return nil, errors.New("a redirect that can't be followed")
			case r.Redirect == "error":
				return nil, errors.New("a redirect, in error mode")
			case n == 20:
				return nil, errors.New("too many redirects")
			}
			nr := *r
			nr.URL = to
			if resp.Status == 303 || (resp.Status == 301 || resp.Status == 302) && r.Method == http.MethodPost {
				nr.Method, nr.Body = http.MethodGet, nil
			}
			r = &nr
		}
	}
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, MaxBody))
		if err != nil {
			return nil, err
		}
		body = b
	}
	r.chain = &redirectChain{}
	for hop := 0; hop <= 20; hop++ {
		if body != nil {
			r.Body = bytes.NewReader(body)
		}
		r.StopAt = z.swWants
		resp, ok, err := z.swNavigating(ctx, r, hop > 0, net)
		if !ok {
			if body != nil {
				r.Body = bytes.NewReader(body)
			}
			resp, err = ff.f.Fetch(ctx, r)
		}
		if err != nil {
			return nil, err
		}
		to, bad := redirectTo(resp, r.URL)
		if bad {
			resp.Body.Close()
			return nil, errors.New("a redirect that can't be followed")
		}
		if to == nil {
			resp.fromSW = ok
			if ok && resp.sent == nil && r.chain.policy != "" {
				// (what the navigation's last hop would have sent as its
				// Referer, by the policy its redirects left it: the
				// document's referrer)
				resp.sent = http.Header{}
				if ref := referrerFor(r.Referrer, r.URL, r.chain.policy); ref != "" {
					resp.sent.Set("Referer", ref)
				}
			}
			return resp, nil
		}
		resp.Body.Close()
		if ok {
			r.chain.step(r) // (a hop the network didn't make: the service worker's answer)
		}
		r.chain.follows(resp)
		nr := *r
		nr.URL = to
		if resp.Status == 303 || (resp.Status == 301 || resp.Status == 302) && r.Method == http.MethodPost {
			nr.Method, body = http.MethodGet, nil
			nr.Body = nil
			if nr.Header != nil {
				nr.Header = nr.Header.Clone()
				nr.Header.Del("Content-Type")
			}
		}
		r = &nr
	}
	return nil, errors.New("too many redirects")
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
		Subs                []cookieSub     `json:"subs"`
		Err                 string          `json:"err"`
		IncludeUncontrolled bool            `json:"includeUncontrolled"`
		Meta                *swResponseMeta `json:"meta"`
	}
	if len(arg) > 0 {
		json.Unmarshal(arg, &a)
	}
	switch name {
	case "done", "respond", "skipWaiting", "claim", "matchAll", "getClient", "navigate", "addRoutes":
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
			x, err := refURL(e.d.base, a.URL)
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
	case "cookies":
		// (a registration's subscriptions: a.Type what's asked)
		r := swRegByID(a.ID)
		if r == nil {
			reply(nil, nil, swError("InvalidStateError", "The registration is no longer usable."))
			return
		}
		if a.Type != "list" {
			_, cx := e.cookiePlace()
			r.subscribe(e.z.jar(), cx, a.Subs, a.Type == "unsubscribe")
		}
		swState.Lock()
		subs := append([]cookieSub{}, r.cookieSubs...)
		swState.Unlock()
		reply(subs, nil, nil)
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
			swState.Lock()
			var gone *swRegistration
			for x := range swState.leaving {
				if x.id == a.ID {
					gone = x
				}
			}
			swState.Unlock()
			if gone != nil {
				reply(nil, nil, swError("TypeError", "Failed to update a ServiceWorker for scope ('"+gone.scope.String()+"'): The registration is being unregistered."))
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
		early := e.swVer != nil && (e.swVer.state == "parsed" || e.swVer.state == "installing")
		swState.Unlock()
		if early {
			reply(nil, nil, swError("InvalidStateError", "Failed to update a ServiceWorker: Can't update a service worker that's installing."))
			return
		}
		if n == nil {
			reply(nil, nil, swError("InvalidStateError", "Failed to update a ServiceWorker: The registration is not active."))
			return
		}
		b := e.swBase()
		go r.update(b, n.scriptURL, n.module, "", func(reg *swRegistration, err error) {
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
		an := swAnswer{ok: a.OK, err: a.Err, meta: a.Meta, body: body}
		if a.Meta != nil {
			an.hidden = hiddenByID(a.Meta.Hidden)
			an.stream = e.swOut.by[a.Meta.Stream]
		}
		e.swVer.answered(a.ID, an)
	case "skipWaiting":
		v := e.swVer
		swState.Lock()
		v.skip = true
		r := v.reg
		waits := r.waiting == v
		if waits {
			v.skipped = append(v.skipped, func() { reply(nil, nil, nil) }) // (once it's been sent its activate event)
		}
		swState.Unlock()
		if !waits {
			reply(nil, nil, nil)
			return
		}
		go r.tryActivate()
	case "addRoutes":
		if err := e.swVer.addRoutes(arg); err != nil {
			reply(nil, nil, err)
			return
		}
		reply(nil, nil, nil)
	case "claim":
		v := e.swVer
		if err := v.reg.claim(v); err != nil {
			reply(nil, nil, toSwErr(err))
			return
		}
		reply(nil, nil, nil)
	case "navigate":
		// (WindowClient.navigate: a.ID's not it; a.URL is the client's id,
		// a.Scope the URL)
		v := e.swVer
		what := "Failed to execute 'navigate' on 'WindowClient': "
		swState.Lock()
		c := swState.clients[a.URL]
		if c == nil || c.env == nil || c.kind() != "window" {
			swState.Unlock()
			reply(nil, nil, swError("TypeError", what+"The client was not found."))
			return
		}
		to, err := c.url.Parse(a.Scope)
		if err != nil || to.Scheme != "http" && to.Scheme != "https" {
			swState.Unlock()
			reply(nil, nil, swError("TypeError", what+"Cannot navigate to URL: "+a.Scope))
			return
		}
		if c.nested && c.url.Scheme == "https" && to.Scheme == "http" {
			swState.Unlock()
			reply(nil, nil, swError("TypeError", what+"Cannot navigate to URL: "+a.Scope+" (mixed content: a secure page's frame)"))
			return
		}
		if c.ctl != v.reg || v.reg.live != v {
			swState.Unlock()
			reply(nil, nil, swError("TypeError", what+"This service worker is not the client's active service worker."))
			return
		}
		env, z := c.env, c.z
		swState.Unlock()
		env.post(func() { env.navigate(to.String(), false) })
		go func() {
			// (once the client's navigated: its new document's client)
			deadline := time.Now().Add(swWait)
			for time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
				swState.Lock()
				d := z.swDoc.Load()
				if d != nil && d != c && d.env != nil && d.env != env {
					var res any
					if origin(d.url) == origin(v.scriptURL) {
						res = d.desc()
					}
					swState.Unlock()
					reply(res, nil, nil)
					return
				}
				swState.Unlock()
			}
			reply(nil, nil, swError("TypeError", what+"The navigation failed."))
		}()
	case "matchAll", "getClient":
		v := e.swVer
		swState.Lock()
		var found []*swClient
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
			if c.env == nil || a.Type != "all" && c.kind() != a.Type {
				continue
			}
			if c.ctl == v.reg && v.reg.live == v || a.IncludeUncontrolled {
				found = append(found, c)
			}
		}
		// (the last to have had the focus first, then in the order made)
		sort.Slice(found, func(i, j int) bool {
			if a, b := found[i].focusAt, found[j].focusAt; a != b {
				return a > b
			}
			return found[i].seq < found[j].seq
		})
		out := []swClientDesc{}
		for _, c := range found {
			out = append(out, c.desc())
		}
		swState.Unlock()
		if name == "getClient" {
			reply(nil, nil, nil)
			return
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

// swVersionByID is the version of id, of a registration there is or one
// unregistered that still has clients or something to do (swState's lock).
func swVersionByID(id string) *swVersion {
	of := func(r *swRegistration) *swVersion {
		for _, x := range []*swVersion{r.parsing, r.installing, r.waiting, r.live} {
			if x != nil && fmt.Sprint(x.id) == id {
				return x
			}
		}
		return nil
	}
	for _, r := range swState.regs {
		if v := of(r); v != nil {
			return v
		}
	}
	for r := range swState.leaving {
		if v := of(r); v != nil {
			return v
		}
	}
	return nil
}

// swBase is what a service worker e starts is made with.
func (e *scriptEnv) swBase() *swBase {
	key, _ := e.idbOrigin()
	_, cx := e.cookiePlace()
	return &swBase{from: e.d.hereURL(), cookies: cx, fetch: e.z.workerNet(), viewTS: e.z.viewed.ts, storageDir: e.z.storageDir, perms: e.z.perms, console: e.z, idbKey: key}
}

// swRegisterOp checks register()'s arguments and runs its job.
func (e *scriptEnv) swRegisterOp(script, scope, typ, uvc string, reply func(res any, body []byte, err *swErr)) {
	what := "Failed to register a ServiceWorker: "
	here := e.d.url
	if here == nil || here.Scheme != "http" && here.Scheme != "https" {
		reply(nil, nil, swError("SecurityError", what+"The URL protocol of the current origin ('"+origin(here)+"') is not supported."))
		return
	}
	su, err := url.Parse(e.resolve(script))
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
	if !e.workerOK(su) {
		reply(nil, nil, swError("SecurityError", what+"The provided scriptURL ('"+su.String()+"') violates the Content Security Policy."))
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
		sc, err = url.Parse(e.resolve(scope))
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
		// (or from a service worker, itself maybe)
		swState.Lock()
		v := swVersionByID(id)
		extra := map[string]any{"origin": origin(e.d.url)}
		if c := e.swClient; c != nil {
			extra["source"] = c.desc()
		} else if e.swVer != nil {
			extra["worker"] = e.swVer.desc()
		}
		swState.Unlock()
		return nil, extra, v // (which may be to be started first)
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
	q      Request
	body   []byte
	hidden *hiddenBody // its preload's, if that's a redirect that goes nowhere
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

// opaqueRedirect is redirect r to a request for u, as an opaque
// redirect (where it goes kept from scripts; what one that doesn't say
// has to show, a navigation's answered with it, too). It has r's body, or
// closes it.
func opaqueRedirect(u *url.URL, r *Response) *hostReply {
	h := &hostReply{Status: 0, URL: u.String(), Type: "opaqueredirect", RedirectStatus: r.Status}
	at := u
	if r.URL != nil {
		at = r.URL
	}
	if to := r.Header.Get("Location"); to == "" {
		h.hidden = hide(r)
	} else {
		r.Body.Close()
		if l, err := refURL(at, to); err == nil {
			h.Location = l.String()
		}
	}
	h.RedirectPolicy = parseReferrerPolicy(r.Header.Values("Referrer-Policy"))
	return h
}

// openNav fetches navigation n (to u, with method, headers and body, as
// the service worker's request has them) for a service worker: its
// redirects not followed (an opaque redirect), as a navigation's
// request's aren't.
func (e *scriptEnv) openNav(ctx context.Context, n *swNav, u *url.URL, method string, headers [][]string, body []byte) (*hostReply, io.ReadCloser, error) {
	q := n.q
	q.URL, q.Method, q.Redirect = u, method, "manual"
	// (a Request made of another hasn't its destination: the worker's
	// fetch of it is for no particular destination)
	if q.Mode == "" {
		q.Mode = "navigate"
	}
	q.Dest = ""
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
		return opaqueRedirect(u, r), io.NopCloser(bytes.NewReader(nil)), nil
	}
	reply := &hostReply{Status: r.Status, StatusText: r.statusText(), URL: r.URL.String(), Type: "basic"}
	for k, vs := range r.Header {
		lk := strings.ToLower(k)
		if lk == "set-cookie" || lk == "set-cookie2" {
			continue
		}
		for _, v := range vs {
			reply.Headers = append(reply.Headers, []string{lk, byteString(v)})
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
			if s := resp.Status; s >= 300 && s < 400 && s != 304 {
				// (manual: opaque, whether or not it says where)
				m = swResponseMeta{Type: "opaqueredirect", URL: q.URL.String(), RedirectStatus: s,
					RedirectPolicy: parseReferrerPolicy(resp.Header.Values("Referrer-Policy"))}
				if l := resp.Header.Get("Location"); l != "" {
					if u, err := refURL(resp.URL, l); err == nil {
						m.Location = u.String()
					}
				} else {
					h := hide(&Response{URL: resp.URL, Status: s, Header: resp.Header, ContentType: resp.ContentType, Body: io.NopCloser(bytes.NewReader(b))})
					h.fill()
					m.Hidden = h.id
					swNavs.Lock()
					if n := swNavs.m[tok]; n != nil {
						n.hidden = h
					}
					swNavs.Unlock()
				}
				b = nil
			}
			for k, vs := range resp.Header {
				if lk := strings.ToLower(k); lk != "set-cookie" && m.Type == "basic" {
					for _, x := range vs {
						m.Headers = append(m.Headers, [2]string{lk, byteString(x)})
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
