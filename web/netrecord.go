package web

// The requests a page makes, as devtools show and save them: its own,
// its frames' and its workers', kept across navigations. Their heads and
// times are always kept (the last netKeep); what they sent and got only
// while the devtools have asked for it (RecordBodies), up to a limit.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	netKeep     = 1000     // requests kept
	netBodyMax  = 4 << 20  // of one's body
	netBodies   = 64 << 20 // of all the bodies: the oldest go first
	netMsgKeep  = 500      // a socket's messages kept
	netMsgBytes = 16 << 10 // of one
)

// NetEntry is one request. The slices and maps are shared: they're not
// to be changed.
type NetEntry struct {
	ID    uint64
	Page  int    // which of the tab's pages it's for: 1, then one more for each navigation
	Frame string // the frame's or worker's URL ("": the page's own)

	Method, URL   string
	Type          string // document, frame, style, script, image, font, media, fetch, xhr, websocket or other
	Mode          string // Fetch's: cors, no-cors…
	RequestHeader http.Header
	Sent          []byte // its body
	SentCut       bool   // and more, not kept

	Status      int
	Proto       string
	Header      http.Header // the answer's
	ContentType string
	Err         string
	Blocked     bool // by the filter lists
	Cached      bool
	Worker      bool // a service worker answered
	Redirects   []NetRedirect
	Wire, Size  int64  // its body's bytes as they came, and decoded
	Body        []byte // decoded (Kept)
	Kept        bool
	Cut         bool // Body is only its start

	// When: asked for, looked up, connected to, sent, its answer begun
	// and all of it come (zero: it didn't, or not yet).
	Start, DNS, Connect, TLS, Connected, Wrote, Head, End time.Time

	Messages []NetMessage // a WebSocket's
	MsgCount int
}

// NetRedirect is one redirect followed.
type NetRedirect struct {
	URL    string
	Status int
	Header http.Header
}

// NetMessage is one of a WebSocket's messages.
type NetMessage struct {
	Time   time.Time
	Out    bool // the page sent it
	Binary bool
	Data   []byte // its start, at most
	Size   int
}

// Failed says whether the request got no answer, or one that's an error.
func (e *NetEntry) Failed() bool { return e.Err != "" || e.Status >= 400 }

// netRecord is a request being recorded.
type netRecord struct {
	log *netLog
	z   *Zero    // whose it is, till it's answered (a page left isn't kept by its requests)
	t   resource // its times
	mu  sync.Mutex
	en  NetEntry
}

// netLog is a tab's requests.
type netLog struct {
	mu     sync.Mutex
	list   []*netRecord
	id     uint64
	page   int
	bodies bool
	bytes  int64 // of the bodies kept
	ver    uint64
}

// netLogOf is the log of the tab z's in.
func (z *Zero) netLogOf() *netLog {
	for {
		switch {
		case z.workerOf != nil:
			z = z.workerOf
		case z.host != nil && z.host.parent != nil:
			z = z.host.parent
		default:
			return &z.net
		}
	}
}

// RecordBodies has what's sent and answered kept for Requests from now
// on (devtools are open), or not.
func (z *Zero) RecordBodies(on bool) {
	l := z.netLogOf()
	l.mu.Lock()
	l.bodies = on
	l.mu.Unlock()
}

// Requests are the requests of the tab's pages, oldest first.
func (z *Zero) Requests() []NetEntry {
	l := z.netLogOf()
	l.mu.Lock()
	list := slices.Clone(l.list)
	l.mu.Unlock()
	out := make([]NetEntry, len(list))
	for i, r := range list {
		out[i] = r.entry()
	}
	return out
}

// RequestsSeq changes when Requests would.
func (z *Zero) RequestsSeq() uint64 {
	l := z.netLogOf()
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ver
}

// ClearRequests forgets the requests so far.
func (z *Zero) ClearRequests() {
	l := z.netLogOf()
	l.mu.Lock()
	l.list, l.bytes = nil, 0
	l.ver++
	l.mu.Unlock()
}

// NetPage is the number of the page shown, as its requests have it.
func (z *Zero) NetPage() int {
	l := z.netLogOf()
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.page
}

func (l *netLog) changed() {
	l.mu.Lock()
	l.ver++
	l.mu.Unlock()
}

// entry is the request as it is now.
func (r *netRecord) entry() NetEntry {
	r.mu.Lock()
	en := r.en
	en.Messages = slices.Clone(en.Messages)
	r.mu.Unlock()
	t := &r.t
	t.mu.Lock()
	en.DNS, en.Connect, en.TLS, en.Connected, en.Wrote = t.dns0, t.conn0, t.tls0, t.conn1, t.sent
	if !t.head.IsZero() {
		en.Head = t.head
	}
	en.Wire = t.wire
	t.mu.Unlock()
	return en
}

// recordNet starts recording r, asked for by z (nil: it's not one to).
func (z *Zero) recordNet(r *Request) *netRecord {
	if r.net != nil || r.URL == nil || r.URL.Scheme == "data" || r.URL.Scheme == "blob" || r.URL.Scheme == "about" {
		return nil
	}
	l := z.netLogOf()
	en := NetEntry{Method: r.Method, URL: r.URL.String(), Mode: r.Mode, Type: netType(z, r), RequestHeader: r.Header.Clone(), Start: time.Now()}
	if en.Method == "" {
		en.Method = http.MethodGet
	}
	switch from := r.Initiator; {
	case z.workerOf != nil:
		en.Frame = z.workerSrc
	case z.host != nil:
		if from == nil {
			from = r.Referrer
		}
		if from != nil {
			en.Frame = from.String()
		}
	}
	l.mu.Lock()
	bodies := l.bodies
	l.mu.Unlock()
	if again := r.again(); again != nil && bodies {
		en.Sent, _ = io.ReadAll(io.LimitReader(again(), netBodyMax+1))
		if len(en.Sent) > netBodyMax {
			en.Sent, en.SentCut = en.Sent[:netBodyMax], true
		}
	}
	rec := &netRecord{log: l, z: z}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.id++
	l.ver++
	if en.Type == "document" || l.page == 0 {
		l.page++
	}
	en.ID, en.Page = l.id, l.page
	rec.en = en
	if len(l.list) >= netKeep {
		l.forget(l.list[0])
		l.list = slices.Delete(l.list, 0, 1)
	}
	l.list = append(l.list, rec)
	r.net = rec
	return rec
}

// forget lets go of what r got. (l.mu is held.)
func (l *netLog) forget(r *netRecord) {
	r.mu.Lock()
	l.bytes -= int64(len(r.en.Body))
	r.en.Body, r.en.Kept = nil, false
	r.mu.Unlock()
}

// netType is what r is for.
func netType(z *Zero, r *Request) string {
	if r.forPage() {
		return "document"
	}
	switch r.Dest {
	case "iframe", "frame", "object", "embed":
		return "frame"
	case "style", "script", "image", "font", "websocket":
		return r.Dest
	case "video", "audio", "track":
		return "media"
	case "", "empty":
		if r.Mode == "navigate" {
			if z.host != nil {
				return "frame"
			}
			return "document"
		}
		if r.by == "xmlhttprequest" {
			return "xhr"
		}
		return "fetch"
	}
	return "other"
}

// answered notes what a recorded request got, and has its body noted as
// it's read.
func (r *netRecord) answered(resp *Response, err error) {
	if r == nil {
		return
	}
	defer r.log.changed()
	defer r.complain()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.en.Err, r.en.Blocked, r.en.End = err.Error(), errors.Is(err, errBlocked), time.Now()
		if errors.Is(err, context.Canceled) {
			r.en.Err = "cancelled"
		}
		return
	}
	r.en.Status, r.en.Proto, r.en.ContentType, r.en.Worker = resp.Status, resp.Proto, resp.ContentType, resp.fromSW
	r.en.Head = time.Now()
	if r.en.Header == nil {
		r.en.Header = resp.Header.Clone()
	}
	if resp.Status == http.StatusSwitchingProtocols || resp.Body == nil {
		return // (a socket's: its end is told apart)
	}
	r.log.mu.Lock()
	r.en.Kept = r.log.bodies
	r.log.mu.Unlock()
	resp.Body = &netBody{ReadCloser: resp.Body, r: r}
}

// complain puts a request that failed in the console, as browsers do:
// one of the page's own. (Its scripts' are there already, and a page
// that doesn't load says so itself.)
func (r *netRecord) complain() {
	r.mu.Lock()
	en := &r.en
	bad := en.Failed() && !en.Blocked && en.Err != "cancelled"
	switch en.Type {
	case "fetch", "xhr", "websocket", "document":
		bad = false
	}
	why := en.Err
	if why == "" {
		why = strings.TrimSpace(strconv.Itoa(en.Status) + " " + http.StatusText(en.Status))
	}
	line := ConsoleEntry{Level: "error", Text: "Failed to load the " + en.Type + " " + en.URL + ": " + why, Frame: en.Frame}
	if en.Type == "other" {
		line.Text = "Failed to load " + en.URL + ": " + why
	}
	z := r.z
	r.z = nil
	r.mu.Unlock()
	if bad && z != nil {
		z.addConsole(line)
	}
}

// head notes one hop's request as it was sent, and its answer's headers
// as they came.
func (r *netRecord) head(sent, got http.Header) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.en.Status == 0 { // (else it's being gone on with: a part)
		r.en.RequestHeader, r.en.Header = sent.Clone(), got.Clone()
	}
	r.mu.Unlock()
}

// redirected notes a redirect followed.
func (r *netRecord) redirected(req *http.Request, via []*http.Request) {
	if r == nil || len(via) == 0 {
		return
	}
	h := NetRedirect{URL: via[len(via)-1].URL.String()}
	if req.Response != nil {
		h.Status, h.Header = req.Response.StatusCode, req.Response.Header.Clone()
	}
	r.t.redirect(req, via)
	r.mu.Lock()
	r.en.Redirects = append(r.en.Redirects, h)
	r.mu.Unlock()
}

func (r *netRecord) cached() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.en.Cached = true
	r.mu.Unlock()
}

// message notes a socket's message.
func (r *netRecord) message(out, binary bool, data []byte) {
	if r == nil {
		return
	}
	r.log.mu.Lock()
	keep := r.log.bodies
	r.log.ver++
	r.log.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.en.MsgCount++
	r.en.Size += int64(len(data))
	if !keep {
		return
	}
	if len(r.en.Messages) >= netMsgKeep {
		r.en.Messages = slices.Delete(r.en.Messages, 0, 1)
	}
	r.en.Messages = append(r.en.Messages, NetMessage{Time: time.Now(), Out: out, Binary: binary, Size: len(data),
		Data: slices.Clone(data[:min(len(data), netMsgBytes)])})
}

// over says the request's done (err: how it failed).
func (r *netRecord) over(err error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	first := r.en.End.IsZero()
	if first {
		r.en.End = time.Now()
		if err != nil {
			r.en.Err = err.Error()
			if errors.Is(err, context.Canceled) {
				r.en.Err = "cancelled"
			}
		}
	}
	r.mu.Unlock()
	if first {
		r.log.changed()
	}
}

// netBody is a recorded answer's body.
type netBody struct {
	io.ReadCloser
	r *netRecord
}

func (b *netBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.r.read(p[:n])
	if err == io.EOF {
		b.r.over(nil)
	} else if err != nil {
		b.r.over(err)
	}
	return n, err
}

func (b *netBody) Close() error {
	err := b.ReadCloser.Close()
	b.r.over(nil)
	return err
}

func (r *netRecord) read(p []byte) {
	if len(p) == 0 {
		return
	}
	r.mu.Lock()
	r.en.Size += int64(len(p))
	kept := 0
	if r.en.Kept {
		if kept = min(len(p), netBodyMax-len(r.en.Body)); kept < len(p) {
			r.en.Cut = true
		}
		r.en.Body = append(r.en.Body, p[:kept]...)
	}
	r.mu.Unlock()
	if kept == 0 {
		return
	}
	l := r.log
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Contains(l.list, r) {
		return // (cleared since)
	}
	l.bytes += int64(kept)
	for _, o := range l.list {
		if l.bytes <= netBodies {
			break
		}
		if o != r {
			l.forget(o)
		}
	}
}

// secretHeader says whether a header's value is one that lets others be
// the user.
func secretHeader(k string) bool {
	switch k = strings.ToLower(k); k {
	case "cookie", "set-cookie", "authorization", "proxy-authorization", "x-csrf-token", "x-xsrf-token", "x-api-key", "x-auth-token":
		return true
	}
	return strings.Contains(k, "secret") || strings.Contains(k, "session")
}

// secretField says whether a form's or query's field is such a one.
func secretField(k string) bool {
	k = strings.ToLower(k)
	for _, s := range []string{"pass", "pwd", "secret", "token", "otp", "auth", "session", "apikey", "api_key", "signature", "credential"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return k == "sid" || k == "key" || k == "code"
}

const hiddenValue = "REMOVED"

// cleanURL is a URL with its secrets removed: a password in it, and
// query fields named like one.
func cleanURL(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	changed := false
	if _, ok := u.User.Password(); ok {
		u.User, changed = url.UserPassword(u.User.Username(), hiddenValue), true
	}
	clean := func(q string) string {
		parts := strings.Split(q, "&")
		for i, p := range parts {
			if k, v, ok := strings.Cut(p, "="); ok && v != "" && secretField(k) {
				parts[i], changed = k+"="+hiddenValue, true
			}
		}
		return strings.Join(parts, "&")
	}
	u.RawQuery = clean(u.RawQuery)
	if strings.Contains(u.Fragment, "=") { // (OAuth's)
		if f := clean(u.Fragment); f != u.Fragment {
			u.Fragment, u.RawFragment = f, ""
		}
	}
	if !changed {
		return s
	}
	return u.String()
}
