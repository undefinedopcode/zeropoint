package web

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What XMLHttpRequest (zscript_prelude.js) needs of the engine beside
// the requests themselves (zscriptnet.go).

// listenedTo says whether t has any listener or handler.
func (e *scriptEnv) listenedTo(t any) bool {
	if t == nil {
		return false
	}
	for _, ls := range e.listeners[t] {
		if len(ls) > 0 {
			return true
		}
	}
	for _, typ := range []string{"loadstart", "progress", "abort", "error", "load", "timeout", "loadend"} {
		if e.handled(t, typ) {
			return true
		}
	}
	return false
}

// param is a MIME type's parameter, "" if it hasn't it.
func (m mimeType) param(k string) string {
	for _, p := range m.params {
		if p[0] == k {
			return p[1]
		}
	}
	return ""
}

// lastMIMEType is the MIME type Content-Type headers, joined, give (as
// headerType has them).
func lastMIMEType(v string) (mimeType, bool) {
	var out mimeType
	found := false
	for _, v := range commaParts(v) {
		m, ok := parseMIMEType(v)
		if !ok || m.typ == "*" && m.sub == "*" {
			continue
		}
		if cs := out.param("charset"); found && cs != "" && m.typ == out.typ && m.sub == out.sub && m.param("charset") == "" {
			m.params = append(m.params, [2]string{"charset", cs})
		}
		out, found = m, true
	}
	return out, found
}

var xmlEncodingRE = regexp.MustCompile(`^<\?xml[^>]*?\sencoding\s*=\s*["']([A-Za-z][A-Za-z0-9._-]*)["']`)

// markupEncoding is the encoding an XML declaration, or an HTML page's
// meta, says b is in.
func markupEncoding(b []byte, xml bool) string {
	res := []*regexp.Regexp{metaRE}
	if xml {
		res[0] = xmlEncodingRE
	}
	for _, m := range res[0].FindAllSubmatch(b, -1) {
		switch n := encodingName(string(m[1])); n {
		case "":
		case "utf-16le", "utf-16be":
			return "utf-8" // (it's been read as ASCII, so it isn't)
		case "x-user-defined":
			return "windows-1252"
		default:
			return n
		}
	}
	return ""
}

// blobRange is the part [from, to) of a blob of size bytes that a Range
// header asks for (Fetch's "parse a single range header value", and its
// blob: URL steps).
func blobRange(v string, size int) (from, to int, ok bool) {
	v, ok = strings.CutPrefix(v, "bytes")
	v, ok2 := strings.CutPrefix(strings.TrimLeft(v, " \t"), "=")
	a, b, ok3 := strings.Cut(v, "-")
	if !ok || !ok2 || !ok3 {
		return 0, 0, false
	}
	num := func(s string) (int, bool) { // -1: none
		if s = strings.Trim(s, " \t"); s == "" {
			return -1, true
		}
		for i := range len(s) {
			if s[i] < '0' || s[i] > '9' {
				return 0, false
			}
		}
		n, err := strconv.Atoi(s)
		return n, err == nil
	}
	from, ok = num(a)
	last, ok2 := num(b)
	switch {
	case !ok || !ok2 || from < 0 && last < 0 || last >= 0 && from > last:
		return 0, 0, false
	case from < 0:
		from, to = max(0, size-last), size
	case last < 0 || last >= size:
		to = size
	default:
		to = last + 1
	}
	return from, to, from < size
}

// uploadTold tells how much of a request's body has gone: not in its
// first 100 ms, nor more often than that after (as Chrome; all of it's
// told of when the answer comes, too).
type uploadTold struct {
	mu   sync.Mutex
	t    *time.Timer
	n    int
	tell func(int)
	over bool
}

func (p *uploadTold) sent(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n = n
	if p.t == nil && !p.over {
		p.t = time.AfterFunc(100*time.Millisecond, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.t = nil; !p.over {
				p.tell(p.n)
			}
		})
	}
}

func (p *uploadTold) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.over = true; p.t != nil {
		p.t.Stop()
	}
}

// stopFetches ends the page's requests (window.stop): its
// XMLHttpRequests hear they're aborted.
func (e *scriptEnv) stopFetches() {
	for id, cancel := range e.fetches {
		if e.fetchStopped == nil {
			e.fetchStopped = map[int64]bool{}
		}
		e.fetchStopped[id] = true
		cancel()
	}
}

// stopped says whether it was that ended the request id, once.
func (e *scriptEnv) stopped(id int64) bool {
	was := e.fetchStopped[id]
	delete(e.fetchStopped, id)
	return was
}

var errKeepalive = errors.New("TypeError: Failed to fetch (the page's keepalive requests come to too much)")

// preflightCache keeps what preflights were answered, for as long as the
// answers say (Access-Control-Max-Age).
type preflightCache struct {
	mu sync.Mutex
	m  map[string]preflightAnswer
}

type preflightAnswer struct {
	h     http.Header
	until time.Time
}

func (c *preflightCache) get(key string) http.Header {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.m[key]
	if ok && time.Now().After(a.until) {
		delete(c.m, key)
		return nil
	}
	return a.h
}

// drop forgets what's kept for u.
func (c *preflightCache) drop(u *url.URL) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if strings.HasPrefix(k, u.String()+" ") {
			delete(c.m, k)
		}
	}
}

func (c *preflightCache) keep(key string, h http.Header) {
	age := 5 // (when it doesn't say)
	if v := strings.TrimSpace(h.Get("Access-Control-Max-Age")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			age = min(n, 7200) // (Chrome's most)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if delete(c.m, key); age <= 0 {
		return
	}
	if c.m == nil {
		c.m = map[string]preflightAnswer{}
	}
	c.m[key] = preflightAnswer{h, time.Now().Add(time.Duration(age) * time.Second)}
}

// namesKey is a request's context's key for Request.names.
type namesKey struct{}

// tellSent has sent told how much of req's body has gone as it goes.
func tellSent(req *http.Request, sent func(int)) {
	req.Body = &sentBody{ReadCloser: req.Body, sent: sent}
	if get := req.GetBody; get != nil {
		req.GetBody = func() (io.ReadCloser, error) {
			b, err := get()
			if err != nil {
				return nil, err
			}
			return &sentBody{ReadCloser: b, sent: sent}, nil
		}
	}
}

type sentBody struct {
	io.ReadCloser
	n    int
	sent func(int)
}

func (b *sentBody) Read(p []byte) (int, error) {
	if b.n > 0 {
		b.sent(b.n) // (what was read before has gone)
	}
	n, err := b.ReadCloser.Read(p)
	b.n += n
	return n, err
}
