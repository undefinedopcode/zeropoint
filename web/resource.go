package web

import (
	"cmp"
	"context"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Resource Timing: when a page's requests' parts happened, kept as they
// finish for performance's "resource" entries.

// resourceMax is the most entries kept that no script has asked for.
const resourceMax = 1000

// resource is one request's timing. Its fetch fills it in, on what
// goroutines it has.
type resource struct {
	url, by  string // as asked for, and what for: initiatorType
	blocking bool
	page     *url.URL
	cors     bool

	mu         sync.Mutex
	start      time.Time
	redirected time.Time // the last redirect followed
	dns0, dns1 time.Time
	conn0      time.Time
	tls0       time.Time
	conn1      time.Time
	sent       time.Time
	interim    time.Time // the first of the 1xx answers
	final      time.Time // the answer's own head
	head, end  time.Time
	hops       []hop
	tainted    bool         // one of another origin's led to a third's
	held       *resourceLog // a frame's page that's told of once it's loaded, no sooner
	loaded     time.Time    // when that was
	dropped    bool         // a file to save, not a page
	untold     bool         // a redirect of another origin's didn't say it may be told of
	status     int
	image      bool
	ctype      string
	coding     string
	proto      string
	wire, body int64 // its body's bytes, as they came and decoded
	cached     bool  // it came from the cache
	validated  bool  // its server said the cache's is good still
	crossed    bool  // a redirect of it was another origin's
	sw         bool
	server     []string        // Server-Timing
	told       bool            // its times and sizes may be told (its own origin's, or Timing-Allow-Origin)
	life       context.Context // its page's, if it may outlive it
	nav        bool            // a frame's page
	refused    bool            // its CORS check failed
	creds      bool            // asked for with cookies
	opaque     bool            // nothing of it may be: another origin's, asked for with no CORS
	failed     bool
}

// hop is a redirect: where from, and whom its Timing-Allow-Origin tells.
type hop struct {
	from *url.URL
	head http.Header
}

// resourceLog is the resources a page's scripts haven't had yet.
type resourceLog struct {
	mu   sync.Mutex
	list []*resource
	// wake is called (on any goroutine) as one's added past the first
	// keep: an observer waits for them, or there's room for no more.
	wake func()
	keep int
}

func (l *resourceLog) add(r *resource) {
	if l == nil || r.life != nil && r.life.Err() != nil { // (a page's own; one whose page has gone)
		return
	}
	l.mu.Lock()
	if len(l.list) >= resourceMax {
		l.list = slices.Delete(l.list, 0, 1)
	}
	l.list = append(l.list, r)
	wake := l.wake
	if len(l.list) <= l.keep {
		wake = nil
	}
	l.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// take is what's been added since the last take.
func (l *resourceLog) take() []*resource {
	l.mu.Lock()
	defer l.mu.Unlock()
	list := l.list
	l.list = nil
	return list
}

// timed starts timing r for the log of z's page (or, a frame's page
// asked for by its element, its parent's), if it's one to tell of: nil
// if not. It may set r.rec.
func (z *Zero) timed(r *Request) (*resourceLog, *resource) {
	if r.Mode == "navigate" && r.by == "" && r.rec == nil && r.URL != nil {
		// (the page's own: for its navigation's entry)
		r.rec = &resource{page: r.URL, start: time.Now()}
		return nil, r.rec
	}
	if r.rec != nil || r.Upgrade || !z.scripts || r.by == "-" || r.Method == http.MethodOptions ||
		r.URL == nil || r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		return nil, nil
	}
	by, to := r.by, z
	switch {
	case r.Mode == "navigate":
		if by == "" || z.host == nil || z.host.parent == nil {
			return nil, nil
		}
		to = z.host.parent
	case by != "":
	case r.Dest == "style":
		by = "link"
	case r.Dest == "font":
		by = "css"
	case r.Dest == "image":
		by = "img"
	case r.Dest == "" || r.Dest == "empty":
		by = "fetch"
	case r.Dest == "json" || r.Dest == "text":
		by = "script"
	case r.Dest == "script", r.Dest == "video", r.Dest == "audio", r.Dest == "track":
		by = r.Dest
	default:
		return nil, nil
	}
	page := r.Initiator
	if page == nil {
		page = r.Referrer
	}
	r.rec = &resource{life: r.life, url: r.URL.String(), by: by, image: r.Dest == "image", blocking: r.blocking, page: page, start: time.Now(),
		nav: r.Mode == "navigate", creds: !r.Anonymous, cors: r.Mode != "" && r.Mode != "no-cors" && r.Mode != "navigate"}
	return &to.resources, r.rec
}

// timing is the timing of what r got (resp and err, its answer), told
// once its body's been read.
func (l *resourceLog) timing(rec *resource, resp *Response, err error) {
	if err != nil {
		rec.done(l, err)
		return
	}
	rec.mu.Lock()
	rec.final = time.Now()
	if rec.head.IsZero() {
		rec.head = rec.final
	}
	rec.status, rec.ctype, rec.sw = resp.Status, strings.ToLower(resp.ContentType), resp.fromSW
	cross := resp.URL != nil && rec.page != nil && !sameOrigin(resp.URL, rec.page) || rec.untold
	rec.told = !cross && !rec.crossed || !rec.untold && timingAllowed(resp.Header, rec.page, rec.tainted)
	if rec.by != "" && rec.nav && (rec.status == http.StatusNoContent || rec.status == http.StatusResetContent) {
		rec.told = false // (a frame's that came to no page)
	} else if rec.nav && rec.by != "" && !rec.told && (rec.status < 400 || rec.by == "iframe" || rec.by == "frame") {
		rec.held = l // (how long its answer took isn't the page's to know: only when it's loaded, as any page can)
	}
	rec.opaque = (cross || rec.crossed) && !rec.cors || resp.swType == "opaque"
	if cross && rec.cors && !resp.fromSW && resp.URL.Scheme != "data" && resp.URL.Scheme != "blob" &&
		!corsAllowed(resp.Header, origin(rec.page), rec.creds) && (len(rec.hops) == 0 || !corsAllowed(resp.Header, "null", rec.creds)) {
		rec.refused = true // (a network error, to the page)
	}
	for _, v := range resp.Header.Values("Server-Timing") {
		rec.server = append(rec.server, v)
	}
	rec.proto = strings.ToLower(resp.Proto)
	if strings.HasPrefix(rec.proto, "http/2") {
		rec.proto = "h2"
	}
	rec.mu.Unlock()
	resp.Body = &resourceBody{ReadCloser: resp.Body, r: rec, l: l}
}

// done says the resource has all come (or, err, that it couldn't).
func (r *resource) done(l *resourceLog, err error) {
	r.mu.Lock()
	first := r.end.IsZero()
	if first {
		r.end, r.failed = time.Now(), err != nil || r.refused
	}
	wait := r.dropped || r.held != nil && r.loaded.IsZero() && err == nil
	r.mu.Unlock()
	if first && !wait {
		l.add(r)
	}
}

// drop has r not be told of: it's come to a file to save.
func (r *resource) drop() {
	if r != nil {
		r.mu.Lock()
		r.dropped = true
		r.mu.Unlock()
	}
}

// frameLoaded says that the frame whose page r was has loaded.
func (r *resource) frameLoaded() {
	if r == nil {
		return
	}
	r.mu.Lock()
	l := r.held
	due := l != nil && r.loaded.IsZero() && !r.dropped && !r.end.IsZero()
	if r.loaded.IsZero() {
		r.loaded = time.Now()
	}
	r.mu.Unlock()
	if due {
		l.add(r)
	}
}

// timingAllowed says whether a response's Timing-Allow-Origin lets page
// know its timing; tainted, its redirects went round by way of others' and
// page isn't who's asking any more, but "null".
func timingAllowed(h http.Header, page *url.URL, tainted bool) bool {
	for _, v := range h.Values("Timing-Allow-Origin") {
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s == "*" || tainted && s == "null" || !tainted && page != nil && s == origin(page) && s != "null" {
				return true
			}
		}
	}
	return false
}

// resourceBody is a timed response's body.
type resourceBody struct {
	io.ReadCloser
	r *resource
	l *resourceLog
}

func (b *resourceBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.r.mu.Lock()
	b.r.body += int64(n)
	b.r.mu.Unlock()
	if err == io.EOF {
		b.r.done(b.l, nil)
	} else if err != nil {
		b.r.done(b.l, nil) // (cut short, or its coding's wrong: told of as far as it came)
	}
	return n, err
}

func (b *resourceBody) Close() error {
	err := b.ReadCloser.Close()
	b.r.done(b.l, nil)
	return err
}

// trace notes when a request's connection and answer happened.
func (r *resource) trace() *httptrace.ClientTrace {
	at := func(t *time.Time) {
		r.mu.Lock()
		if t.IsZero() {
			*t = time.Now()
		}
		r.mu.Unlock()
	}
	return &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { at(&r.dns0) },
		DNSDone:           func(httptrace.DNSDoneInfo) { at(&r.dns1) },
		ConnectStart:      func(string, string) { at(&r.conn0) },
		TLSHandshakeStart: func() { at(&r.tls0) },
		GotConn:           func(httptrace.GotConnInfo) { at(&r.conn1) },
		WroteHeaders:      func() { at(&r.sent) },
		Got1xxResponse: func(int, textproto.MIMEHeader) error {
			at(&r.interim)
			return nil
		},
		GotFirstResponseByte: func() { at(&r.head) },
	}
}

// redirect notes a redirect followed, from what via's last answered.
func (r *resource) redirect(req *http.Request, via []*http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := hop{from: via[len(via)-1].URL}
	if req.Response != nil {
		h.head = req.Response.Header
	}
	r.hops = append(r.hops, h)
	r.redirected = time.Now()
	r.dns0, r.dns1, r.conn0, r.tls0, r.conn1, r.sent, r.interim, r.head = time.Time{}, time.Time{}, time.Time{}, time.Time{}, time.Time{}, time.Time{}, time.Time{}, time.Time{}
	if r.page != nil {
		far := !sameOrigin(h.from, r.page)
		if r.crossed = r.crossed || far; r.crossed {
			r.untold = r.untold || !timingAllowed(h.head, r.page, r.tainted)
		}
		r.tainted = r.tainted || far && !sameOrigin(h.from, req.URL)
	}
}

// wireBody counts a response's body's bytes as they came.
type wireBody struct {
	io.ReadCloser
	r *resource
}

func (b *wireBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.r.mu.Lock()
	b.r.wire += int64(n)
	b.r.mu.Unlock()
	return n, err
}

// entry is the resource as its entry's fields, times by at.
func (r *resource) entry(at func(time.Time) float64) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	start, end := at(r.start), at(r.end)
	if r.held != nil && !r.loaded.IsZero() {
		end = at(r.loaded)
	}
	o := map[string]any{"name": r.url, "startTime": start, "duration": end - start, "initiatorType": r.by, "responseEnd": end,
		"fetchStart": start, "renderBlockingStatus": "non-blocking"}
	if r.blocking {
		o["renderBlockingStatus"] = "blocking"
	}
	if r.failed {
		return o
	}
	if !r.opaque {
		o["responseStatus"], o["contentType"] = r.status, minimalType(r.ctype)
		if !r.cached {
			o["contentEncoding"] = contentCoding(r.coding)
		}
	}
	if r.told {
		r.parts(o, at, len(r.hops) > 0)
	}
	return o
}

// imageAskers are the page's images that aren't <img>s' or a style's, each
// by what its element's called in entries.
func (e *scriptEnv) imageAskers() map[string]string {
	m := map[string]string{}
	add := func(s, by string) {
		if s = strings.TrimSpace(s); s != "" {
			u, _, _ := strings.Cut(e.resolve(s), "#")
			m[u] = by
		}
	}
	e.d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		if n.Type != dom.ElementNode {
			return true
		}
		switch n.Tag {
		case "input":
			if strings.EqualFold(n.Attr("type"), "image") {
				add(n.Attr("src"), "input")
			}
		case "body":
			add(n.Attr("background"), "body")
		case "object":
			add(n.Attr("data"), "object")
		case "embed":
			add(n.Attr("src"), "embed")
		case "video":
			add(n.Attr("poster"), "video")
		case "use":
			add(cmp.Or(n.Attr("href"), n.Attr("xlink:href")), "other")
		case "image":
			add(cmp.Or(n.Attr("href"), n.Attr("xlink:href")), "image")
		}
		return true
	})
	return m
}

// contentCoding is a Content-Encoding as an entry tells of it.
func contentCoding(s string) string {
	switch s = strings.TrimSpace(s); {
	case strings.Contains(s, ","):
		return "multiple"
	case s == "" || has([]string{"gzip", "br", "zstd", "deflate", "dcb", "dcz"}, s):
		return s
	}
	return "@unknown"
}

// minimalType is a MIME type as an entry tells of it: one of those the
// browser knows ("" for the rest), as Chrome has them.
func minimalType(t string) string {
	t, _, _ = strings.Cut(strings.ToLower(t), ";")
	t = strings.TrimSpace(t)
	kind, sub, _ := strings.Cut(t, "/")
	switch {
	case t == "":
		return ""
	case jsType(t):
		return "text/javascript"
	case sub == "json" && (kind == "application" || kind == "text"), strings.HasSuffix(sub, "+json"):
		return "application/json"
	case t == "image/svg+xml":
		return t
	case t == "text/xml", t == "application/xml", kind == "application" && strings.HasSuffix(sub, "+xml"):
		return "application/xml"
	case kind == "text" && !unshownText[sub], knownTypes[t]:
		return t
	}
	return ""
}

// unshownText are the text types that are files to save.
var unshownText = map[string]bool{"calendar": true, "x-calendar": true, "x-vcalendar": true, "vcalendar": true, "vcard": true, "x-vcard": true,
	"directory": true, "ldif": true, "qif": true, "x-qif": true, "x-csv": true, "x-vcf": true, "rtf": true, "comma-separated-values": true,
	"csv": true, "tab-separated-values": true, "tsv": true, "ofx": true, "vnd.sun.j2me.app-descriptor": true, "x-ms-iqy": true, "x-ms-odc": true}

// knownTypes are the others minimalType keeps.
var knownTypes = func() map[string]bool {
	m := map[string]bool{"application/ogg": true, "application/vnd.apple.mpegurl": true, "application/x-mpegurl": true,
		"message/rfc822": true, "multipart/related": true, "multipart/x-mixed-replace": true}
	for kind, subs := range map[string]string{
		"image": "png jpg jpeg pjpeg gif webp avif apng jxl bmp x-icon vnd.microsoft.icon x-png x-xbitmap",
		"video": "mp4 webm ogg x-matroska x-m4v 3gpp",
		"audio": "mpeg mp3 x-mp3 ogg wav x-wav webm flac aac mp4 x-m4a",
	} {
		for _, s := range strings.Fields(subs) {
			m[kind+"/"+s] = true
		}
	}
	return m
}()

// parts adds to o when the resource's parts happened, how big it was and
// how it came; redirected, with its redirects.
func (r *resource) parts(o map[string]any, at func(time.Time) float64, redirected bool) {
	fetched := r.start
	if len(r.hops) > 0 {
		fetched = r.redirected
		if redirected {
			o["redirectStart"], o["redirectEnd"] = max(at(r.start), 0.1), at(fetched) // (0 says there were none)
		}
		o["fetchStart"] = at(fetched)
	}
	// (in order, each no sooner than the one before; without a
	// connection made for it, all of that is when it was asked for)
	last := fetched
	step := func(t time.Time) float64 {
		if t.After(last) {
			last = t
		}
		if !r.end.IsZero() && last.After(r.end) {
			last = r.end
		}
		return at(last)
	}
	o["domainLookupStart"], o["domainLookupEnd"] = step(r.dns0), step(r.dns1)
	o["connectStart"] = step(r.conn0)
	if strings.HasPrefix(r.url, "https:") {
		o["secureConnectionStart"] = step(r.tls0)
	}
	if !r.conn0.IsZero() {
		step(r.conn1)
	}
	o["connectEnd"] = at(last)
	o["requestStart"] = step(r.sent)
	if !r.interim.IsZero() {
		o["firstInterimResponseStart"] = step(r.interim)
		o["responseStart"] = o["firstInterimResponseStart"]
		o["finalResponseHeadersStart"] = step(r.final)
	} else {
		o["responseStart"] = step(r.head)
		o["finalResponseHeadersStart"] = at(last)
	}
	if r.sw {
		o["workerStart"] = at(fetched)
	}
	wire := r.wire
	if r.cached || r.validated || r.coding == "" {
		wire = r.body // (kept decoded)
	}
	o["encodedBodySize"], o["decodedBodySize"], o["transferSize"] = wire, r.body, wire+300 // (as Chrome counts a head)
	if r.cached {
		o["deliveryType"], o["transferSize"] = "cache", 0
	} else {
		o["nextHopProtocol"] = r.proto
	}
	if r.validated {
		o["deliveryType"], o["transferSize"] = "cache", 300
	}
	if r.status >= 400 && r.by == "css" { // (a font's error page isn't read)
		o["encodedBodySize"], o["decodedBodySize"], o["transferSize"] = 0, 0, 300
	}
	var st []any
	for _, v := range r.server {
		st = append(st, serverTimings(v)...)
	}
	if st != nil {
		o["serverTiming"] = st
	}
}

// navigation adds to o a page's own fetch's parts; its redirects only if
// they were all its own origin's, or said it may be told.
func (r *resource) navigation(o map[string]any, page *url.URL, at func(time.Time) float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	told := len(r.hops) > 0
	for _, h := range r.hops {
		told = told && (sameOrigin(h.from, page) || timingAllowed(h.head, page, false))
	}
	o["fetchStart"] = at(r.start)
	r.parts(o, at, told)
	o["contentEncoding"] = contentCoding(r.coding)
	if told {
		o["redirectCount"] = len(r.hops)
	}
}

// serverTimings reads a Server-Timing header: [name, duration,
// description] of each metric.
func serverTimings(h string) (out []any) {
	i := 0
	space := func() {
		for i < len(h) && (h[i] == ' ' || h[i] == '\t') {
			i++
		}
	}
	token := func() string {
		space()
		from := i
		for i < len(h) && !strings.ContainsRune(" \t,;=\"", rune(h[i])) {
			i++
		}
		return h[from:i]
	}
	for i < len(h) {
		name, dur, desc := token(), 0.0, ""
		var hasDur, hasDesc bool
		for space(); i < len(h) && h[i] != ','; space() {
			if h[i] != ';' {
				i++ // (what doesn't belong there)
				continue
			}
			i++
			k, v := strings.ToLower(token()), ""
			if space(); i < len(h) && h[i] == '=' {
				i++
				if space(); i < len(h) && h[i] == '"' {
					var b strings.Builder
					for i++; i < len(h) && h[i] != '"'; i++ {
						if h[i] == '\\' && i+1 < len(h) {
							i++
						}
						b.WriteByte(h[i])
					}
					i++
					v = b.String()
				} else {
					v = token()
				}
			}
			switch {
			case k == "dur" && !hasDur:
				hasDur, dur = true, leadingFloat(v)
			case k == "desc" && !hasDesc:
				hasDesc, desc = true, v
			}
		}
		i++
		if name != "" {
			out = append(out, []any{name, dur, desc})
		}
	}
	return out
}

// leadingFloat is the number s starts with (0: none).
func leadingFloat(s string) float64 {
	for n := len(s); n > 0; n-- {
		if f, err := strconv.ParseFloat(s[:n], 64); err == nil && s[n-1] != '_' {
			return f
		}
	}
	return 0
}
