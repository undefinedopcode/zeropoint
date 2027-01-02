package web

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// The network as scripts have it: fetch and XMLHttpRequest (the prelude
// makes both) over one host request through the engine's Fetcher. A
// request to another origin is sent without cookies and its answer is
// only given to the page if the server allows it (CORS), after a
// preflight when it isn't a simple request. Scripts can't read files.
// document.cookie is the jar's (not HttpOnly cookies); localStorage is
// kept per origin under StorageDir.

const scriptBodyMax = 16 << 20

// fetchBodyMax is the most of a body fetch streams to a script (which
// keeps what it wants of it): WebAssembly modules can be tens of MB.
const fetchBodyMax = 1 << 30

// origin is a URL's origin, as a string ("null" for files and the like).
func origin(u *url.URL) string {
	if u != nil && u.Scheme == "blob" {
		return blobOrigin(u) // its page's
	}
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "null"
	}
	h := strings.ToLower(u.Host)
	if (u.Scheme == "http" && strings.HasSuffix(h, ":80")) || (u.Scheme == "https" && strings.HasSuffix(h, ":443")) {
		h = h[:strings.LastIndexByte(h, ':')]
	}
	return u.Scheme + "://" + h
}

// hostRequest is a script's request, as the prelude gives it.
type hostRequest struct {
	// Via is the API that made it ("xhr"; "" fetch), for ZEROPOINT_WEB_SAVE.
	Via     string     `json:"via"`
	By      string     `json:"by"` // Resource Timing's initiatorType ("": fetch)
	Method  string     `json:"method"`
	URL     string     `json:"url"`
	Headers [][]string `json:"headers"`
	Mode    string     `json:"mode"`
	// Referrer is the page it's to say it's from ("no-referrer": none;
	// "", "about:client": its own).
	Referrer string `json:"referrer"`
	// Keepalive: it goes on when its page has gone.
	Keepalive bool `json:"keepalive"`
	// ReferrerPolicy is the fetch's own (its option), "" its page's.
	ReferrerPolicy string `json:"referrerPolicy"`
	// Credentials is its credentials mode: "omit", "same-origin" ("": it)
	// or "include".
	Credentials string `json:"credentials"`
	// Redirect is its redirect mode: "follow" (""), "manual" or "error".
	Redirect string `json:"redirect"`
	// Cache is its cache mode: no-store and reload ask past caches, with
	// the headers that say so added after CORS's check (they're the
	// browser's, not the page's).
	Cache string `json:"cache"`
	// Integrity is what its answer's to be (the prelude sees to it: a
	// service worker's told).
	Integrity string `json:"integrity"`
	// LastEventID is an EventSource's reconnection's Last-Event-ID (the
	// browser's header, so no preflight for it).
	LastEventID string `json:"lastEventID"`
	// Nav is, in a service worker, the navigation its fetch event's
	// request is (a fetch of it goes as that navigation would).
	Nav string `json:"nav"`
	// refused: the page's policy doesn't let it be sent; refuse says
	// whether it lets it be redirected to a URL.
	refused bool
	// foreign: it's of a blob: URL of another partition, which isn't there
	// for this page (blobPart).
	foreign bool
	dest    string // (its destination, if not a script's own)
	bare    bool   // (Request.bare)
	refuse  func(*url.URL) error
	// Progress: how much of its body has gone is to be told (sent), so
	// another origin's asked first.
	Progress bool `json:"progress"`
	sent     func(int)
	// origin is its page's; client, the page as service workers know it.
	origin string
	client *swClient
}

// hostReply is what the prelude gets back.
type hostReply struct {
	Status     int        `json:"status"`
	StatusText string     `json:"statusText"`
	URL        string     `json:"url"`
	Headers    [][]string `json:"headers"`
	Type       string     `json:"type"` // basic, cors, opaque
	Redirected bool       `json:"redirected"`
	// An opaque redirect's, which scripts don't see: where it goes, and
	// its status (a service worker's answer with it is that redirect).
	Location       string `json:"location"`
	RedirectStatus int    `json:"redirectStatus"`
	RedirectPolicy string `json:"redirectPolicy"`
	// hidden is what an opaque one is of.
	hidden *hiddenBody
}

func (e *scriptEnv) setupNet() {
	vm := e.vm
	host := vm.NewObject()
	// request(req, body, done): done(error, reply, ArrayBuffer) later, as
	// a task.
	args := func(c js.Call) (req hostRequest, body []byte) {
		if err := vm.ExportTo(c.Arg(0), &req); err != nil {
			panic(vm.TypeError("bad request"))
		}
		switch b := c.Arg(1).Export().(type) {
		case string:
			body = []byte(b)
		case []byte:
			body = append([]byte(nil), b...)
		}
		// Resolved here, on the script's thread: a document's base URL
		// is its tree's, which the requests' goroutines mustn't read.
		req.URL, req.origin, req.client = e.resolve(req.URL), e.ownOrigin(), e.swClient
		req.foreign = e.foreignBlob(req.URL)
		if len(e.csp) > 0 && req.Mode != "navigate" {
			if u, err := url.Parse(req.URL); err == nil {
				req.refused = !e.connectOK(u)
				req.refuse = e.connectHop(u)
			}
		}
		return req, body
	}
	e.setupLater(host, args)
	// requestSync(req, body, timeout): {error, late, reply, buf}, now. A synchronous
	// XHR: the page waits, as it does in browsers; the task's time limit
	// doesn't count the wait.
	host.SetOperation("requestSync", 0, func(c js.Call) js.Value {
		req, body := args(c)
		e.waiting.Add(1)
		start := time.Now()
		ctx, cancel := e.ctx, func() {}
		if ms := c.Arg(2).ToInteger(); ms > 0 {
			ctx, cancel = context.WithTimeout(ctx, time.Duration(ms)*time.Millisecond)
		}
		reply, data, err := e.request(ctx, req, body)
		took := time.Since(start)
		late := err != nil && ctx.Err() == context.DeadlineExceeded
		cancel()
		e.waiting.Add(-1)
		e.logRequest(req, reply, len(data), took, err)
		if err == nil {
			saveBody(req.Via, req.Method, e.resolve(req.URL), reply, data)
		}
		out := vm.NewObject()
		if err != nil {
			out.Set("error", js.Str(err.Error()))
			out.Set("late", js.Bool(late))
			return out.Value()
		}
		out.Set("reply", vm.ToValue(reply))
		out.Set("buf", vm.NewArrayBuffer(data).Value())
		return out.Value()
	})
	// xmlOf(node) is it as XML.
	host.SetOperation("xmlOf", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			return js.Str(n.SerializeXML(true))
		}
		return js.Str("") // (an attribute)
	})
	// contextFragment(el, html) is createContextualFragment's: html parsed
	// in the context of el, its scripts to run when they're inserted
	// (unlike innerHTML's).
	host.SetOperation("contextFragment", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Null
		}
		run := e.ttRun
		e.ttRun = false
		f := e.markup(n, n, c.Arg(1).String(), "execute 'createContextualFragment' on 'Range'")
		e.sheetsPut = nil // (it's not in yet)
		for k := f.FirstChild; k != nil; {
			// (as XML there may be these: what's in them is what's meant)
			if k.Is(atom.Html) || k.Is(atom.Head) || k.Is(atom.Body) {
				in, next := k.FirstChild, k.Next
				for x := in; x != nil; x = k.FirstChild {
					f.InsertBefore(x, k)
				}
				f.RemoveChild(k)
				if k = in; in == nil {
					k = next
				}
				continue
			}
			k = k.Next
		}
		if run {
			f.Unstart(c.Arg(1).String())
			e.trustWritten([]*dom.Node{f})
		}
		e.upgradeAll(f)
		return e.wrap(f)
	})
	host.SetOperation("request", 0, func(c js.Call) js.Value {
		req, body := args(c)
		done := c.Arg(2)
		e.netBusy.Add(1)
		go func() {
			defer e.netBusy.Add(-1) // (after its answer's queued)
			start := time.Now()
			reply, data, err := e.request(e.ctx, req, body)
			took := time.Since(start)
			e.post(func() {
				e.logRequest(req, reply, len(data), took, err)
				if err == nil {
					saveBody(req.Via, req.Method, e.resolve(req.URL), reply, data)
				}
				if err != nil {
					e.call(done, js.Undefined, vm.ToValue(err.Error()), js.Null, js.Null)
					return
				}
				e.call(done, js.Undefined, js.Null, vm.ToValue(reply), vm.ToValue(vm.NewArrayBuffer(data)))
			})
		}()
		return js.Undefined
	})
	// fetch(req, body, cb): a request whose body comes as it arrives:
	// cb("head", reply) once the headers are in, then cb("data",
	// ArrayBuffer) for each part, and cb("end") — or cb("error", message)
	// at any point. It returns an id for fetchCancel.
	host.SetOperation("fetch", 0, func(c js.Call) js.Value {
		req, body := args(c)
		cb := c.Arg(2)
		ctx, cancel := context.WithCancel(e.ctx)
		over, n := false, int64(0)
		if req.Keepalive {
			ctx, cancel = context.WithTimeout(context.WithoutCancel(e.ctx), beaconWait)
			n = int64(len(body))
			over = e.beacons.Add(n) > beaconMax // (they have so much between them)
		}
		e.fetchSeq++
		id := e.fetchSeq
		if e.fetches == nil {
			e.fetches = map[int64]context.CancelFunc{}
		}
		e.fetches[id] = cancel
		say := func(args ...js.Value) { e.call(cb, js.Undefined, args...) }
		// (resolved here, on the script's thread: the base URL may change)
		if e.trackFetch {
			req.By, req.dest = "track", "track" // (a text track's)
		}
		keep := saveDir != "" && wantSave(e.resolve(req.URL))
		e.netBusy.Add(1)
		go func() {
			defer e.netBusy.Add(-1) // (after its last part's queued)
			defer cancel()
			defer e.beacons.Add(-n)
			start := time.Now()
			if req.Progress {
				p := &uploadTold{tell: func(n int) { e.post(func() { say(vm.ToValue("sent"), vm.ToValue(n)) }) }}
				defer p.stop()
				req.sent = p.sent
			}
			var reply *hostReply
			var rc io.ReadCloser
			err := errKeepalive
			if !over {
				reply, rc, err = e.open(ctx, req, body)
			}
			if err != nil {
				e.post(func() {
					delete(e.fetches, id)
					e.logRequest(req, nil, 0, time.Since(start), err)
					say(vm.ToValue("error"), vm.ToValue(err.Error()), js.Bool(e.stopped(id)))
				})
				return
			}
			defer rc.Close()
			e.post(func() { say(vm.ToValue("head"), vm.ToValue(reply), e.hiddenHandle(reply.hidden)) })
			buf := make([]byte, 64<<10)
			total := 0
			var kept []byte // (for ZEROPOINT_WEB_SAVE)
			if h := reply.hidden; h != nil {
				total, err = h.fill() // (the script hears no more than that it's done)
			}
			for err == nil {
				n, rerr := rc.Read(buf)
				if n > 0 {
					total += n
					if total > fetchBodyMax {
						err = errors.New("TypeError: Failed to fetch (the body is too big)")
						break
					}
					part := append([]byte(nil), buf[:n]...)
					if keep {
						kept = append(kept, part...)
					}
					e.post(func() { say(vm.ToValue("data"), vm.ToValue(vm.NewArrayBuffer(part))) })
				}
				if rerr == io.EOF {
					break
				}
				if rerr != nil {
					err = errors.New("TypeError: Failed to fetch (" + rerr.Error() + ")")
					break
				}
			}
			took := time.Since(start)
			e.post(func() {
				delete(e.fetches, id)
				e.logRequest(req, reply, total, took, err)
				if err == nil {
					saveBody(req.Via, req.Method, e.resolve(req.URL), reply, kept)
				}
				if err != nil {
					say(vm.ToValue("error"), vm.ToValue(err.Error()), js.Bool(e.stopped(id)))
				} else {
					say(vm.ToValue("end"))
				}
			})
		}()
		return vm.ToValue(id)
	})
	// fetchCancel(id): the page no longer wants the rest of a fetch.
	host.SetOperation("fetchCancel", 0, func(c js.Call) js.Value {
		if cancel := e.fetches[c.Arg(0).ToInteger()]; cancel != nil {
			cancel()
		}
		return js.Undefined
	})
	// fireTrusted(target, event): dispatches an event the browser makes
	// (a connection's), trusted; whether no listener canceled it.
	host.SetOperation("fireTrusted", 2, func(c js.Call) js.Value {
		return vm.ToValue(e.idbFire(c.Arg(0), c.Arg(1), js.Undefined)&1 != 0)
	})
	// trust(event): the browser made it (for one a handler gets before
	// it's dispatched).
	host.SetOperation("trust", 1, func(c js.Call) js.Value {
		if x := eventOf(c.Arg(0)); x != nil {
			x.trusted = true
		}
		return js.Undefined
	})
	// feature(name, all, iframe): whether the document (or an iframe's)
	// may use it; all: every origin's may, unless told not.
	// useFeature(name, everyone's): feature, for a script that's about to use
	// it (useFeature). featureTold(fn): fn's told what's reported.
	host.SetOperation("useFeature", 2, func(c js.Call) js.Value { return js.Bool(e.useFeature(c.Arg(0).String(), c.Arg(1).Truthy())) })
	host.SetOperation("featureTold", 1, func(c js.Call) js.Value { e.featureFn = c.Arg(0); return js.Undefined })
	host.SetOperation("feature", 3, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(2)); n != nil {
			return js.Bool(e.frameFeature(n, c.Arg(0).String(), c.Arg(1).Truthy()))
		}
		return js.Bool(e.z.featureAllowed(c.Arg(0).String(), c.Arg(1).Truthy()))
	})
	// featureList(name): the origins the page's header gives it to.
	host.SetOperation("featureList", 1, func(c js.Call) js.Value {
		if p := e.z.featPolicy.Load(); p != nil {
			if l, ok := p.lists[c.Arg(0).String()]; ok {
				return js.Str(strings.Join(l, " "))
			}
		}
		return js.Undefined
	})
	e.setupTrusted(host)
	// parseDocument(text, mime, url): XMLHttpRequest's document
	// response: an HTML or XML document of that type and URL, or null
	// (XML that isn't well-formed).
	host.SetOperation("parseDocument", 0, func(c js.Call) js.Value {
		src, typ := c.Arg(0).String(), c.Arg(1).String()
		var d *dom.Document
		if typ == "text/html" {
			d, _ = dom.ParsePlain(src)
		} else if x, err := dom.ParseXMLText(strings.NewReader(src), typ); err == nil {
			d = x
		}
		if d == nil {
			return js.Null
		}
		d.URL = c.Arg(2).String()
		return e.wrap(madeBy(inertScripts(d.Root), e))
	})
	// instructionAttrs(pi): a processing instruction's attributes, pairs.
	host.SetOperation("instructionAttrs", 1, func(c js.Call) js.Value {
		var out []any
		if n := e.nodeOf(c.Arg(0)); n != nil {
			for _, a := range n.InstructionAttrs() {
				out = append(out, []any{a.Name, a.Value})
			}
		}
		return e.vm.ToValue(out)
	})
	// parseUnsafe(html): Document.parseHTMLUnsafe's.
	host.SetOperation("parseUnsafe", 0, func(c js.Call) js.Value {
		d, err := dom.ParseString(c.Arg(0).String())
		if err != nil {
			d, _ = dom.ParseString("")
		}
		d.URL = e.docHref()
		return e.wrap(madeBy(inertScripts(d.Root), e))
	})
	host.SetOperation("utf8", 0, func(c js.Call) js.Value {
		var b []byte
		switch x := c.Arg(0).Export().(type) {
		case []byte:
			b = x
		case string:
			return vm.ToValue(x)
		}
		if !utf8.Valid(b) {
			s, _, _ := decodeUTF8(b, false) // (a U+FFFD for each bad part)
			return vm.ToValue(s)
		}
		return vm.ToValue(string(b))
	})
	// urlParse(input, base?) and urlSet(href, part, value): URL's parts
	// (urlPartNames' order), or null; formParse(s) and formEncode(s):
	// URLSearchParams' parsing and serializing.
	host.SetOperation("urlParse", 0, func(c js.Call) js.Value {
		var base *string
		if b := c.Arg(1); !b.IsUndefined() {
			s := b.String()
			base = &s
		}
		if p := newURLParts(c.Arg(0).String(), base); p != nil {
			return vm.ToValue(p)
		}
		return js.Null
	})
	host.SetOperation("urlSet", 0, func(c js.Call) js.Value {
		if p := setURLParts(c.Arg(0).String(), c.Arg(1).String(), c.Arg(2).String()); p != nil {
			return vm.ToValue(p)
		}
		return js.Null
	})
	host.SetOperation("formParse", 0, func(c js.Call) js.Value {
		var out []any
		for _, kv := range wurl.FormParse(c.Arg(0).String()) {
			out = append(out, []any{kv[0], kv[1]})
		}
		return vm.ToValue(out)
	})
	host.Set("formEncode", vm.ToValue(func(s string) string { return wurl.FormEncode(s) }))
	// encodingName(label) and decodeText(name, bytes, more, state):
	// TextDecoder's.
	// listens(target): whether anything listens to it.
	host.SetOperation("listens", 1, func(c js.Call) js.Value {
		return js.Bool(e.listenedTo(e.targetOf(c.Arg(0))))
	})
	// mimeOf(headers): the MIME type a Content-Type gives, as its essence,
	// its charset and all of it, or null; mimeUTF8(type) is type with the
	// charset it gives, if any, UTF-8.
	host.SetOperation("mimeOf", 1, func(c js.Call) js.Value {
		m, ok := lastMIMEType(c.Arg(0).String())
		if !ok {
			return js.Null
		}
		return vm.ToValue([]any{m.typ + "/" + m.sub, m.param("charset"), m.String()})
	})
	host.SetOperation("mimeUTF8", 1, func(c js.Call) js.Value {
		m, ok := parseMIMEType(c.Arg(0).String())
		if cs := m.param("charset"); !ok || cs == "" || strings.EqualFold(cs, "utf-8") {
			return c.Arg(0)
		}
		for i := range m.params {
			if m.params[i][0] == "charset" {
				m.params[i][1] = "UTF-8"
			}
		}
		return js.Str(m.String())
	})
	host.SetOperation("mimeParam", 2, func(c js.Call) js.Value {
		m, _ := parseMIMEType(c.Arg(0).String())
		return js.Str(m.param(c.Arg(1).String()))
	})
	// markupEncoding(bytes, xml) is the encoding a document's own first
	// bytes give ("": they don't).
	host.SetOperation("markupEncoding", 2, func(c js.Call) js.Value {
		b, _ := c.Arg(0).Export().([]byte)
		return js.Str(markupEncoding(b, c.Arg(1).Truthy()))
	})
	host.Set("lastRow", vm.ToValue(func(t js.Value) js.Value { // (a table's or a section's)
		if n := e.nodeOf(t); n != nil {
			if r := lastTableRow(n); r != nil {
				return e.wrap(r)
			}
		}
		return js.Undefined
	}))
	host.Set("encodingName", vm.ToValue(func(label string) string { return textEncodingName(label) }))
	host.Set("replacementLabel", vm.ToValue(func(label string) bool { return replacementLabel(label) }))
	host.SetOperation("decodeText", 0, func(c js.Call) js.Value {
		b, _ := c.Arg(1).Export().([]byte)
		s, rest, bad, state := decodeText(c.Arg(0).String(), b, c.Arg(2).Truthy(), int(c.Arg(3).ToInteger()))
		return vm.ToValue([]any{s, rest, bad, state})
	})
	host.Set("encode", vm.ToValue(func(s string) js.Value { return vm.ToValue(vm.NewArrayBuffer([]byte(s))) }))
	host.Set("resolve", vm.ToValue(func(s string) string { return e.resolve(s) }))
	host.Set("parses", vm.ToValue(func(s string) bool { return e.parses(s) }))
	host.Set("origin", js.Str(e.ownOrigin()))
	host.SetOperation("adopt", 0, func(c js.Call) js.Value {
		var sheets []dom.AdoptedSheet
		if o, bases := c.Arg(1).Object(), c.Arg(2).Object(); o != nil {
			for _, k := range o.Keys() {
				sheets = append(sheets, dom.AdoptedSheet{Text: o.Get(k).String(), Base: bases.Get(k).String()})
			}
		}
		e.adopt(e.nodeOf(c.Arg(0)), sheets)
		return js.Undefined
	})
	// styleSheet: a <style>'s sheet as a script changed it, made when the
	// element's text was base.
	// sriAsks(integrity): whether it's something to check; sriOK(integrity,
	// buffer): whether a body's what it says.
	host.SetOperation("sriAsks", 1, func(c js.Call) js.Value {
		alg, _ := sriHashes(c.Arg(0).String())
		return js.Bool(alg != "")
	})
	host.SetOperation("sriOK", 2, func(c js.Call) js.Value {
		var b []byte
		_ = vm.ExportTo(c.Arg(1), &b)
		return js.Bool(sriOK(c.Arg(0).String(), b))
	})
	// sheetRefused(el): whether a <style> or link's sheet is refused.
	host.SetOperation("sheetRefused", 0, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		v := ""
		if n != nil && n.Tag == "style" {
			v = n.ChildText()
			if !n.CSSType() {
				return js.True
			}
		} else if n != nil {
			v = n.Attr("href")
		}
		return js.Bool(n != nil && n.Doc().Refused(n, false, v))
	})
	// sheetID(el): which sheet a style element or link has, of all it has had
	// (0: not known).
	host.SetOperation("sheetID", 0, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil || n.Doc() != e.d.dom {
			return js.Int(0)
		}
		return js.Int(e.sheetID(n))
	})
	// sheetText(style), sheetURL(link): what it's of.
	host.SetOperation("sheetText", 0, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Str("")
		}
		return js.Str(n.ChildText())
	})
	host.SetOperation("sheetURL", 0, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Str("")
		}
		if u := e.d.dom.LinkSheet[n]; u != "" {
			return js.Str(u)
		}
		return js.Str(e.resolve(strings.TrimSpace(n.Attr("href"))))
	})
	// sheetSrc(link): its sheet's text; null with none come, false if it's
	// another origin's (and not asked for with CORS).
	host.SetOperation("sheetSrc", 0, func(c js.Call) js.Value {
		src, state := e.linkSource(e.nodeOf(c.Arg(0)))
		switch state {
		case sheetNone:
			return js.Null
		case sheetOpaque:
			return js.False
		}
		return vm.ToValue(src)
	})
	host.SetOperation("styleSheet", 0, func(c js.Call) js.Value {
		e.styleSheet(e.nodeOf(c.Arg(0)), c.Arg(1).String(), c.Arg(2).String())
		return js.Undefined
	})
	e.setupCrypto(host)
	// boxSizes(el): [content width, height, border-box width, height,
	// padding-left, padding-top, zoom], or null with no box, in the
	// element's own px (ResizeObserver).
	host.SetOperation("boxSizes", 0, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Null
		}
		r, ok := e.rect(n)
		if !ok {
			return js.Null
		}
		bw, bh, cw, ch, pl, pt := r[2], r[3], r[2], r[3], float32(0), float32(0)
		if pg := e.layoutOf(n); pg != nil {
			if b := pg.BoxOf(n); b != nil && b.Kind != layout.Inline {
				bw, bh = b.W, b.H
				cw = max(0, b.W-b.P[1]-b.P[3]-b.B[1]-b.B[3])
				ch = max(0, b.H-b.P[0]-b.P[2]-b.B[0]-b.B[2])
				pl, pt = b.P[3], b.P[0]
			}
		}
		k := zoomOf(n)
		return vm.ToValue([]float32{cw / k, ch / k, bw / k, bh / k, pl / k, pt / k, k})
	})
	// onLayout(fn, due): fn is called after each layout (null: no more),
	// and in the next frame, if due (afterLayout).
	host.SetOperation("onLayout", 0, func(c js.Call) js.Value {
		e.onLayout, _ = assertFunction(c.Arg(0))
		if c.Arg(1).Truthy() {
			e.layoutDue = true
			e.z.frameWanted()
		}
		return js.Undefined
	})
	host.SetOperation("lastModified", 0, func(js.Call) js.Value { return js.Str(e.d.modified) })
	// paints(fn): fn is told what's been painted (lookForPaint).
	host.SetOperation("paints", 0, func(c js.Call) js.Value { e.paints.fn = c.Arg(0); return js.Undefined })
	// seen(target, root, margins…): an IntersectionObserver's geometry
	// (seenList). onSeen(fn): fn is called each frame, once the page is
	// laid out (null: no more).
	host.SetOperation("seen", 0, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if r := e.nodeOf(c.Arg(1)); n == nil || r == nil && n.Doc() != nil && n.Doc() != e.envOf(n).d.dom {
			return js.Null // (one in a document without a window isn't told of)
		}
		m := make([]float64, 16)
		for i := range m {
			m[i] = c.Arg(i + 2).ToNumber()
		}
		return vm.ToValue(e.seenList(n, e.nodeOf(c.Arg(1)), m))
	})
	host.SetOperation("onSeen", 0, func(c js.Call) js.Value {
		e.onSeen, _ = assertFunction(c.Arg(0))
		e.z.restyled()
		return js.Undefined
	})
	e.setupWindows(host)
	e.setupFonts(host)
	e.setupPorts(host)
	e.setupSameOrigin(host)
	// Popovers (popover.go): popSet(el, showing), popShowing(el), and
	// popHook(fn): fn(button) is a click's activation of a button, which
	// returns whether it acted on a popover.
	host.SetOperation("popSet", 3, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			e.popSource(n, e.nodeOf(c.Arg(2)))
			e.popSet(n, c.Arg(1).Truthy())
		}
		return js.Undefined
	})
	// modalSet(dialog, on): a modal dialog in the top layer, or out;
	// isModal(dialog).
	host.SetOperation("modalSet", 2, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			e.topSet(n, c.Arg(1).Truthy(), dom.Modal)
		}
		return js.Undefined
	})
	// vtSet(root, on, types), vtCapture(), vtAnimate(), vtActive(), vtEnd(): a
	// view transition's state and frames (viewtransition.go).
	// rejectionHook(f): f(promise, reason, type) fires a
	// PromiseRejectionEvent at the global, answering whether it wasn't
	// cancelled.
	host.SetOperation("rejectionHook", 1, func(c js.Call) js.Value {
		e.rejectHook, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	host.SetOperation("vtSet", 3, func(c js.Call) js.Value {
		e.vtSet(e.nodeOf(c.Arg(0)), c.Arg(1).Truthy(), c.Arg(2).String())
		return js.Undefined
	})
	host.SetOperation("vtCapture", 0, func(c js.Call) js.Value { e.vtCapture(e.nodeOf(c.Arg(0))); return js.Undefined })
	host.SetOperation("vtDuplicate", 1, func(c js.Call) js.Value { return js.Bool(e.vtDuplicate(e.nodeOf(c.Arg(0))) != "") })
	host.SetOperation("vtCaptured", 0, func(c js.Call) js.Value { return js.Bool(e.z.vt.started) })
	host.SetOperation("vtAnimate", 0, func(c js.Call) js.Value { e.vtAnimate(); return js.Undefined })
	host.SetOperation("vtGone", 0, func(c js.Call) js.Value { return js.Bool(e.z.vtGone()) })
	host.SetOperation("ruleSelector", 2, func(c js.Call) js.Value {
		return js.Bool(css.ValidRuleSelector(c.Arg(0).String(), c.Arg(1).Truthy(), prefixList(c.Arg(2))))
	})
	// selectorText and queryText: a selector's and a condition's text as
	// CSSOM has it.
	host.SetOperation("selectorText", 1, func(c js.Call) js.Value {
		return js.Str(css.SelectorText(c.Arg(0).String(), c.Arg(1).Truthy(), prefixList(c.Arg(2))))
	})
	// unslotted says that an element of the page's isn't shown for want of a
	// slot, its own or of what it's in.
	host.SetOperation("unslotted", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		for n != nil && n.Type == dom.ElementNode {
			p := dom.FlatParent(n)
			if p == nil && n.Parent != nil && n.Parent.Type != dom.DocumentNode {
				return js.True
			}
			n = p
		}
		return js.False
	})
	host.SetOperation("mediaOK", 1, func(c js.Call) js.Value { return js.Bool(css.MediaQueryOK(css.Tokenize(c.Arg(0).String()))) })
	host.SetOperation("supportsOK", 1, func(c js.Call) js.Value { return js.Bool(css.ConditionOK(c.Arg(0).String())) })
	host.SetOperation("queryText", 2, func(c js.Call) js.Value {
		return js.Str(css.ConditionText(c.Arg(0).String(), c.Arg(1).Truthy()))
	})
	// containerText is an @container rule's prelude as CSSOM has it: its
	// queries' names and conditions, one after another (null: not one).
	host.SetOperation("containerText", 1, func(c js.Call) js.Value {
		qs := css.ContainerText(c.Arg(0).String())
		if qs == nil {
			return js.Null
		}
		var out []js.Value
		for _, q := range qs {
			out = append(out, js.Str(q[0]), js.Str(q[1]))
		}
		return e.vm.NewArray(out...).Value()
	})
	host.SetOperation("vtActive", 0, func(c js.Call) js.Value { return js.Bool(e.z.vtActive()) })
	host.SetOperation("vtEnd", 0, func(c js.Call) js.Value { e.z.vtDrop(); return js.Undefined })
	host.SetOperation("isModal", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		return js.Bool(n != nil && n.State&dom.Modal != 0 && n.Connected())
	})
	host.SetOperation("popShowing", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		return js.Bool(n != nil && e.popShowing(n))
	})
	// focusIn(el, auto): what focusing the first thing in el that can be
	// (auto: that has autofocus) focuses, or null.
	host.SetOperation("focusIn", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Null
		}
		z := e.envOf(n).z
		z.scriptStyled()
		to := z.focusTarget(n, c.Arg(1).Truthy())
		if t := z.top(); t.cur != nil && (to != nil || n.Tag == "dialog" && n.Namespace == "") {
			t.cur.autoDone = true // (the page's own has had its turn)
		}
		if to != nil {
			return e.wrap(to)
		}
		return js.Null
	})
	// popSaid(fn): fn(el) is told el's popovertarget or commandfor was set
	// or removed, which takes back the element set in its place.
	host.SetOperation("popSaid", 1, func(c js.Call) js.Value {
		e.popSaid, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	// closeHook(fn): fn() closes what Escape does (a popover, a dialog, a
	// CloseWatcher), and says whether there was something. activations():
	// how often the user's pressed something.
	host.SetOperation("closeHook", 1, func(c js.Call) js.Value {
		e.closeHook, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	// partHook(fn): fn(el, type) is the CSSPseudoElement of el's.
	host.SetOperation("partHook", 1, func(c js.Call) js.Value {
		e.partHook, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	host.SetOperation("activations", 0, func(c js.Call) js.Value { return js.Int(e.d.acts) })
	// popGone(fn): fn(el) is told of a showing popover that left the
	// document.
	host.SetOperation("popGone", 1, func(c js.Call) js.Value {
		e.popGone, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	// interestHook(fn): fn(kind, old, el) is told where the pointer ("hover")
	// or the focus ("focus") went, in documents that have had interestfor,
	// and fn("gone") that something left while there's interest.
	// interestSet(source, target, on): one has interest in the other.
	host.SetOperation("interestHook", 1, func(c js.Call) js.Value {
		e.interest, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	host.SetOperation("interestSet", 3, func(c js.Call) js.Value {
		on := c.Arg(2).Truthy()
		if n := e.nodeOf(c.Arg(0)); n != nil {
			n.SetStateReach(dom.InterestSource, on, false, false, false, false, true)
		}
		if n := e.nodeOf(c.Arg(1)); n != nil {
			n.SetStateReach(dom.InterestTarget, on, false, false, false, false, true)
		}
		if e.interests--; on {
			e.interests += 2
		}
		return js.Undefined
	})
	// popTyped(fn): fn(el) hides a showing popover whose popover attribute
	// changed to another type, or none.
	host.SetOperation("popTyped", 1, func(c js.Call) js.Value {
		e.popTyped, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	host.SetOperation("popHook", 1, func(c js.Call) js.Value {
		e.popHook, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	// faceHook(fn): fn(el) is told of a form-associated custom element
	// just upgraded, fn() that its forms or disabled states may have
	// changed. customState(el, name, on): its custom state set.
	host.SetOperation("faceHook", 1, func(c js.Call) js.Value {
		e.faceHook, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	// ceInternals(el): why attachInternals refuses el ("": it doesn't).
	// ceForm(el, name): its class's form callback of that name.
	// ceNull(el): whether it's written with a customelementregistry
	// attribute it hasn't.
	host.SetOperation("ceInternals", 1, func(c js.Call) js.Value {
		return e.vm.ToValue(e.internalsRefused(e.nodeOf(c.Arg(0))))
	})
	host.SetOperation("ceForm", 2, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			if d := ceOf(n); d != nil && d.form != nil {
				return d.form[c.Arg(1).String()]
			}
		}
		return js.Undefined
	})
	// ceCall(el, fn, args) runs a callback of a custom element's as its
	// reactions run; ceShadow(el) is its shadow root, closed or not;
	// ceValid(el, flags) the flags setValidity gave it.
	host.SetOperation("ceCall", 3, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			fn, args := c.Arg(1), e.vm.IDLSequence(c.Arg(2))
			e.agent.reaction(n, func() { e.homeOf(fn.Object()).call(fn, e.wrap(n), args...) })
		}
		return js.Undefined
	})
	host.SetOperation("faceValidity", 1, func(c js.Call) js.Value { return e.validityOf(e.nodeOf(c.Arg(0))).Value() })
	// holds(a, b): b is a or in it, through shadow trees.
	host.SetOperation("holds", 2, func(c js.Call) js.Value {
		return js.Bool(inShadowIncluding(e.nodeOf(c.Arg(0)), e.nodeOf(c.Arg(1))))
	})
	// refTarget(el) is what a reference to el is to.
	host.SetOperation("refTarget", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)).RefTarget(); n != nil {
			return e.wrap(n)
		}
		return js.Null
	})
	host.SetOperation("faceLabels", 1, func(c js.Call) js.Value {
		return e.live(e.nodeOf(c.Arg(0)), "NodeList", "labels", false, labelsOf)
	})
	// outputDefault(el) is an <output>'s default value, undefined if no
	// script's set its value; (el, s) sets it.
	host.SetOperation("outputDefault", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		d := n.Doc()
		if len(c.Args) > 1 {
			if d.Outputs == nil {
				d.Outputs = map[*dom.Node]string{}
			}
			d.Outputs[n] = c.Arg(1).String()
		}
		if s, ok := d.Outputs[n]; ok {
			return js.Str(s)
		}
		return js.Undefined
	})
	host.SetOperation("ceShadow", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil && n.Shadow() != nil && n.Shadow().ShadowInfo().Internals {
			return e.wrap(n.Shadow())
		}
		return js.Null
	})
	host.SetOperation("ceValid", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Undefined
		}
		var f validityFlags
		for _, k := range e.vm.IDLSequence(c.Arg(1)) {
			f.set(k.String())
		}
		if f.valid() {
			delete(e.faceBad, n)
		} else {
			if e.faceBad == nil {
				e.faceBad = map[*dom.Node]validityFlags{}
			}
			e.faceBad[n] = f
		}
		validityChanged(n)
		return js.Undefined
	})
	host.SetOperation("ceNull", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		return js.Bool(n != nil && n.WritesNull())
	})
	host.SetOperation("beaconHook", 1, func(c js.Call) js.Value {
		e.beaconBody, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	host.SetOperation("customState", 3, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			n.SetCustomState(c.Arg(1).String(), c.Arg(2).Truthy())
			e.z.restyled()
		}
		return js.Undefined
	})
	// ariaElements(el, name, els): what a script gave for el's aria-name
	// (null: nothing now), or with "=" before it el's ElementInternals'.
	host.SetOperation("ariaElements", 3, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Undefined
		}
		var xs []*dom.Node
		if o := c.Arg(2).Object(); o != nil {
			xs = []*dom.Node{}
			for i := range o.Get("length").ToInteger() {
				if x := e.nodeOf(o.Get(strconv.FormatInt(i, 10))); x != nil {
					xs = append(xs, x)
				}
			}
		}
		n.SetAriaElements(c.Arg(1).String(), xs)
		return js.Undefined
	})
	host.SetOperation("ariaDefault", 3, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			n.SetAriaDefault(c.Arg(1).String(), c.Arg(2).String())
		}
		return js.Undefined
	})
	// The Navigation API (navigation.go): navHook(fn), fn(phase, info)
	// being the page's navigate events ("navigate": its answer) and
	// commits ("commit"); navInfo() the entries ([url, key, id, same
	// document] each, then the current one's index); navState(id), an
	// entry's state; navSetState(v), the current entry's; navDo(kind,
	// url, replace, state, hasState) a navigation whose navigate event
	// the page fired: "same" (the address changes in the document),
	// "push" or "replace" (to url), "traverse" (by url's number of
	// entries), "reload".
	host.SetOperation("navHook", 1, func(c js.Call) js.Value {
		e.navHook, _ = assertFunction(c.Arg(0))
		return js.Undefined
	})
	host.SetOperation("navInfo", 0, func(c js.Call) js.Value {
		if e.navOff() {
			return vm.ToValue([]any{[]any{}, -1})
		}
		es, at := e.z.navEntries(e.d)
		var out []any
		e.z.mu.Lock()
		doc := 0
		if e.d != nil {
			doc = e.d.histDoc
		}
		e.z.mu.Unlock()
		for _, h := range es {
			same, at := h.Doc == doc, any(h.URL)
			if h.hidden && !same {
				at = nil
			}
			var st any = js.Undefined
			if h.NavStateOf == any(e.d) {
				st = h.NavState // (for one that's dropped later)
			}
			out = append(out, []any{at, h.Key, h.ID, same, st})
		}
		return vm.ToValue([]any{out, at})
	})
	host.SetOperation("navState", 1, func(c js.Call) js.Value {
		return e.entryState(c.Arg(0).String(), true)
	})
	// navCame(): how the document was come to: the type of navigation, and
	// the entry it was from ([url, key, id], or null). null: it wasn't.
	host.SetOperation("navCame", 0, func(js.Call) js.Value {
		z := e.z
		z.mu.Lock()
		defer z.mu.Unlock()
		if e.d == nil || e.d.came == nil {
			return js.Null
		}
		c := *e.d.came
		if !c.had {
			return vm.ToValue([]any{c.kind, nil})
		}
		var at any = c.from.URL
		if c.from.hidden {
			at = nil
		}
		return vm.ToValue([]any{c.kind, []any{at, c.from.Key, c.from.ID}})
	})
	host.SetOperation("navOff", 0, func(js.Call) js.Value { return js.Bool(e.navOff()) })
	// navSetState(v, id): that of the entry of the id (none: the current
	// one).
	host.SetOperation("navSetState", 1, func(c js.Call) js.Value {
		v := e.cloneFor(c.Arg(0), "'updateCurrentEntry' on 'Navigation'")
		z, id := e.z, c.Arg(1)
		z.mu.Lock()
		if h, ok := z.hist.Current(); ok && id.IsUndefined() {
			h.setNavState(v, e.d)
		} else if ok {
			for i := range z.hist.entries {
				if h := &z.hist.entries[i]; h.ID == id.String() {
					h.setNavState(v, e.d)
				}
			}
		}
		z.mu.Unlock()
		return js.Undefined
	})
	// navClone(v, what): v as an entry keeps it, given to an operation.
	host.SetOperation("navClone", 2, func(c js.Call) js.Value {
		what := c.Arg(1).String()
		of := "'Navigation'"
		if what == "redirect" {
			of = "'NavigationPrecommitController'"
		}
		return e.cloneFor(c.Arg(0), "'"+what+"' on "+of)
	})
	host.SetOperation("formSent", 1, func(c js.Call) js.Value {
		e.sentForm = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("navFirst", 0, func(js.Call) js.Value { return js.Bool(e.z.onFirst()) })
	host.SetOperation("unloading", 0, func(js.Call) js.Value { return js.Bool(e.leaving || e.unloading) })
	host.SetOperation("focusMoves", 0, func(js.Call) js.Value { return js.Int(e.z.focusMoves) })
	// autofocusNow(): the first element with autofocus that can be focused
	// is, if there is one.
	host.SetOperation("autofocusNow", 0, func(js.Call) js.Value {
		z := e.z
		if h := z.host; h != nil && h.parent != nil && !z.hasFocus() && !z.activated() && !z.featureAllowed("focus-without-user-activation", true) {
			return js.False
		}
		if e.d == nil || !e.d.dom.Autofocus || z.scriptsOn() != e {
			return js.False
		}
		z.scriptStyled()
		n := z.focusTarget(e.d.dom.Root, true)
		if n != nil {
			z.focusOn(n, true, true)
		}
		return js.Bool(n != nil)
	})
	// errorSpot(err, here): where an error event says err's from, [file,
	// line, column]: here, where the page's script is now.
	host.SetOperation("errorSpot", 2, func(c js.Call) js.Value {
		file, line, col := "", 0, 0
		if c.Arg(1).Truthy() {
			for _, f := range e.vm.CaptureStack(0) {
				if !e.vm.IsBuiltin(f.File) {
					file, line, col = f.File, f.Line, f.Col
					break
				}
			}
		} else if x := c.Arg(0).Object(); x != nil {
			if _, ours := e.excOut(x); !ours {
				file, line, col = thrownAt(e.vm.ExceptionOf(x.Value()))
			}
		}
		if line > 0 {
			return e.vm.ToValue([]any{e.errorFile(file), line, col})
		}
		at := ""
		if e.docURL() != nil {
			at = e.docHref()
		}
		return e.vm.ToValue([]any{at, 0, 0})
	})
	host.SetOperation("gone", 0, func(js.Call) js.Value { return js.Bool(e.gone()) })
	// lapsed(f): f, a callback, is of a window that's gone (this one, or
	// another), and isn't to be run.
	host.SetOperation("lapsed", 1, func(c js.Call) js.Value {
		if e.worker != nil {
			return js.False
		}
		f := c.Arg(0)
		if o := f.Object(); o != nil && e.z.host != nil {
			if r, ok := vm.RealmOf(o); ok && r == vm {
				return js.Bool(e.gone())
			}
		}
		return js.Bool(e.lapsed(f))
	})
	// lapsedError(): what such a callback fails with where no operation
	// of the page's is running it.
	host.SetOperation("lapsedError", 0, func(js.Call) js.Value {
		return vm.NewError("Error", "The provided callback is no longer runnable.").Value()
	})
	host.SetOperation("navLoading", 0, func(js.Call) js.Value { return vm.ToValue(e.z.stillLoading()) })
	host.SetOperation("navDo", 5, func(c js.Call) js.Value {
		z, to, replace := e.z, c.Arg(1).String(), c.Arg(2).Truthy()
		switch c.Arg(0).String() {
		case "same":
			var st any
			has := c.Arg(4).Truthy()
			if has {
				st = e.clone(c.Arg(3))
			}
			z.pushURL(to, replace, nil, e.d, st, has)
			kind := "push"
			if replace {
				kind = "replace"
			}
			z.navCommitted(kind)
		case "state":
			if f := e.parked; f != nil {
				e.parked = nil
				f(to, replace)
			}
		case "scroll":
			if f := z.scrollKeep; f != nil {
				z.scrollKeep = nil
				f()
			}
		case "target":
			n := fragmentElement(z.cur, to)
			t := &z.target // (all of it: styling looks frag's element up again)
			t.frag, t.directive, t.show = to, "", nil
			if t.ranges != nil {
				t.ranges = nil
				t.gen++
			}
			z.setTarget(n)
			z.restyled()
			return e.wrap(n)
		case "pop":
			e.fire(windowKey{}, &jsEvent{typ: "popstate", kind: "PopStateEvent", trusted: true, init: map[string]any{"state": js.Null, "hasUAVisualTransition": false}})
		case "reloaded": // (as Chrome: history.state goes)
			z.mu.Lock()
			if h, ok := z.hist.Current(); ok {
				h.setState(nil, nil)
			}
			z.mu.Unlock()
		case "ask":
			delta, key := int(c.Arg(1).ToInteger()), c.Arg(3).String()
			e.post(func() { z.navPost(func() { z.askTraverse(delta, key) }) })
		case "push", "replace":
			at := func() (int, string) {
				z.mu.Lock()
				defer z.mu.Unlock()
				id := ""
				if h, ok := z.hist.Current(); ok {
					id = h.ID
				}
				return z.gen, id
			}
			gen, id := at()
			was := z.pushNav
			z.pushNav = !replace
			defer func() { z.pushNav = was }()
			e.navigateNav(to, replace, true) // (state for another document isn't kept)
			gen1, id1 := at()
			return js.Bool(gen1 != gen || id1 != id || e.gone())
		case "traverse":
			z.goQuiet(int(c.Arg(1).ToInteger())) // (in this document)
		case "reload":
			if !z.onFirst() {
				z.reloadSoon()
			}
		}
		return js.Undefined
	})
	// markDDA(o): o gets [[IsHTMLDDA]] (document.all).
	// eventSaid(ev, member, v): what ev has, as it is (undefined, say).
	host.SetOperation("eventSaid", 3, func(c js.Call) js.Value {
		if x := eventOf(c.Arg(0)); x != nil {
			if x.init == nil {
				x.init = map[string]any{}
			}
			x.init[c.Arg(1).String()] = c.Arg(2)
		}
		return js.Undefined
	})
	host.SetOperation("markDDA", 1, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			o.SetHTMLDDA()
		}
		return js.Undefined
	})
	// userActive(now): whether the user has pressed something, lately if
	// now.
	host.SetOperation("userActive", 0, func(c js.Call) js.Value {
		if c.Arg(0).Truthy() {
			return js.Bool(e.z.activated())
		}
		return js.Bool(e.z.stickyActivated() || e.z.activated())
	})
	host.SetOperation("optionOn", 2, func(c js.Call) js.Value {
		dom.InitSelected(e.nodeOf(c.Arg(0)), c.Arg(1).Truthy())
		return js.Undefined
	})
	host.SetOperation("showPicker", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			e.z.showPicker(n)
		}
		return js.Undefined
	})
	// registerProperty(name, syntax, inherits, initial): what's wrong
	// with it, or "".
	host.SetOperation("registerProperty", 0, func(c js.Call) js.Value {
		if e.d == nil || e.d.dom == nil {
			return vm.ToValue("")
		}
		p := dom.Property{Name: c.Arg(0).String(), Syntax: c.Arg(1).String(), Inherits: c.Arg(2).Truthy()}
		if v := c.Arg(3); v != js.Null {
			s := v.String()
			p.Initial = &s
		}
		if no := style.CanRegister(p); no != "" {
			return vm.ToValue(no)
		}
		for _, x := range e.d.dom.Registered {
			if x.Name == p.Name {
				return vm.ToValue("registered")
			}
		}
		e.d.dom.Registered = append(e.d.dom.Registered, p)
		e.d.needs.add(dueSheets | dueTree)
		return vm.ToValue("")
	})
	// ruleOK(name, prelude, syntax, initial): whether an at-rule can be
	// one.
	host.SetOperation("ruleOK", 0, func(c js.Call) js.Value {
		p := c.Arg(1).String()
		if c.Arg(0).String() != "property" {
			return js.Bool(css.RuleOK(c.Arg(0).String(), p))
		}
		pr := dom.Property{Name: p, Syntax: c.Arg(2).String()}
		if v := c.Arg(3); v != js.Null {
			s := v.String()
			pr.Initial = &s
		}
		return js.Bool(style.CanRegister(pr) == "")
	})
	// functionHead(prelude): an @function's name, its parameters ([name,
	// type, default or null]), return type, and text; null if it isn't one.
	host.SetOperation("functionHead", 0, func(c js.Call) js.Value {
		name, params, returns, text, ok := style.FunctionHead(c.Arg(0).String())
		if !ok {
			return js.Null
		}
		ps := []any{}
		for _, p := range params {
			var d any
			if p.Default != nil {
				d = *p.Default
			}
			ps = append(ps, []any{p.Name, p.Type, d})
		}
		return e.value([]any{name, ps, returns, text})
	})
	// importParts(prelude): an @import's URL, layer (null none), supports
	// (null none), media, its sheet's text (null: none), and where it is.
	host.SetOperation("importParts", 0, func(c js.Call) js.Value {
		p, ok := css.ImportText(c.Arg(0).String())
		if !ok {
			return js.Null
		}
		at := func(s *string) any {
			if s == nil {
				return nil
			}
			return *s
		}
		out := []any{p.URL, at(p.Layer), at(p.Supports), p.Media, nil, ""}
		base := e.fontBase()
		if b, err := url.Parse(c.Arg(1).String()); err == nil && b.IsAbs() {
			base = e.d.sheets.cameFrom(b)
		}
		if u, err := refURL(base, p.URL); err == nil {
			if e.d.sheets != nil && (p.Supports == nil || css.SupportsCondition(*p.Supports, css.Options{Supports: e.d.styler.Supports})) {
				out[5] = u.String()
				if src, ok := e.d.sheets.has(u.String()); ok {
					out[4] = src
				}
			}
		}
		return vm.ToValue(out)
	})
	// templatesOf(a, b): one of the documents is where the other's
	// templates' contents are.
	host.SetOperation("templatesOf", 2, func(c js.Call) js.Value {
		a, b := e.nodeOf(c.Arg(0)), e.nodeOf(c.Arg(1))
		return js.Bool(a != nil && b != nil && a.Doc().Inert() == b.Doc().Inert())
	})
	// imgDecode(img, done): done(true) once its image can be shown.
	host.SetOperation("imgDecode", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		f, ok := assertFunction(c.Arg(1))
		if n == nil || !ok {
			panic(vm.TypeError("Illegal invocation"))
		}
		e.envOf(n).decodeWait(n, func(ok bool) { f(js.Undefined, js.Bool(ok)) })
		return js.Undefined
	})
	// importedText is an imported sheet's text (null: it hasn't come).
	host.SetOperation("importedText", 1, func(c js.Call) js.Value {
		if e.d.sheets != nil {
			if src, ok := e.d.sheets.has(c.Arg(0).String()); ok {
				return js.Str(src)
			}
		}
		return js.Null
	})
	// cssSupports(prop, value) or cssSupports(condition): CSS.supports,
	// by what the document's styler takes (as @supports is answered).
	host.SetOperation("cssSupports", 0, func(c js.Call) js.Value {
		if e.d == nil || e.d.styler == nil {
			return vm.ToValue(false)
		}
		st := e.d.styler
		if len(c.Args) >= 2 {
			prop := c.Arg(0).String()
			if !strings.HasPrefix(prop, "--") {
				prop = strings.ToLower(prop)
			}
			return vm.ToValue(st.Supports(prop, css.TrimWS(css.Tokenize(c.Arg(1).String()))))
		}
		return vm.ToValue(css.SupportsCondition(c.Arg(0).String(), css.Options{Supports: st.Supports}))
	})
	e.setupEventTiming(host)
	host.Set("inWorker", js.Bool(e.worker != nil))
	// resources(): what's been fetched since the last call, as Resource
	// Timing entries' fields. resourceWatch(n, f): f's called in a task
	// once there are more than n.
	host.SetOperation("resources", 0, func(js.Call) js.Value {
		out := []any{}
		var askers map[string]string
		for _, r := range e.z.resources.take() {
			if !r.start.Before(e.z.scriptStart) { // (not the last page's)
				o := r.entry(e.since)
				if r.image && e.worker == nil && e.d != nil && e.d.dom != nil {
					if askers == nil {
						askers = e.imageAskers()
					}
					if by := askers[strings.SplitN(r.url, "#", 2)[0]]; by != "" {
						o["initiatorType"] = by
					}
				}
				out = append(out, o)
			}
		}
		return e.value(out)
	})
	host.SetOperation("resourceWatch", 0, func(c js.Call) js.Value {
		l, n, fn := &e.z.resources, int(c.Arg(0).ToInteger()), c.Arg(1)
		var due atomic.Bool
		wake := func() {
			if !due.Swap(true) {
				e.post(func() {
					due.Store(false)
					e.call(fn, js.Undefined)
				})
			}
		}
		l.mu.Lock()
		l.keep, l.wake = n, wake
		over := len(l.list) > n
		l.mu.Unlock()
		if over {
			wake()
		}
		return js.Undefined
	})
	// navTiming(): the document's navigation, in page time (zeros for
	// what hasn't happened or isn't known): Navigation Timing's entry.
	host.Set("navTiming", vm.ToValue(func() js.Value {
		o := map[string]any{"type": "navigate", "responseStatus": 0, "transferSize": 0, "contentType": ""}
		for k, v := range e.milestones {
			o[k] = v
		}
		if tm := e.d.timing; tm != nil {
			o["type"], o["responseStatus"], o["transferSize"], o["contentType"] = tm.kind, tm.status, tm.size, tm.contentType
			o["nextHopProtocol"] = tm.proto
			if !tm.responseStart.IsZero() {
				o["responseStart"] = e.since(tm.responseStart)
			}
			if !tm.responseEnd.IsZero() {
				o["responseEnd"] = e.since(tm.responseEnd)
			}
			if tm.rec != nil && e.d.url != nil {
				tm.rec.navigation(o, e.d.url, func(t time.Time) float64 { return max(0, e.since(t)) })
			}
			if !tm.unload0.IsZero() {
				o["unloadEventStart"], o["unloadEventEnd"] = e.since(tm.unload0), e.since(tm.unload1)
			}
		}
		return e.value(o)
	}))
	// priv(name): a private symbol, for the prelude's own state on its
	// objects (never among their keys).
	// priv(name): the prelude's private key name, one for the engine's
	// realms (internal slots: a port or blob of another same-origin
	// window's is one here too).
	e.setupErrors(host)
	// abortHook(f): f(signal, g) has g run when signal aborts.
	host.SetOperation("abortHook", 0, func(c js.Call) js.Value {
		e.onAbortFn = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("priv", 0, func(c js.Call) js.Value {
		name := c.Arg(0).String()
		if p := e.agent.privs[name]; p != nil {
			return p.Value()
		}
		p := vm.NewPrivateSymbol(name)
		if e.agent.privs == nil {
			e.agent.privs = map[string]*js.Symbol{}
		}
		e.agent.privs[name] = p
		return p.Value()
	})
	// task(f): f as a task, queued now (a message's delivery: not by a
	// timer, whose firing comes from another goroutine, too late for
	// the frame it was posted in).
	host.SetOperation("task", 0, func(c js.Call) js.Value {
		f := c.Arg(0)
		run := func() { e.call(f, js.Undefined) }
		switch p := c.Arg(1); { // (a scheduler's: 1 before other tasks, -1 after them)
		case p.IsUndefined():
			e.post(run)
		default:
			e.postAs(run, p.ToInteger() > 0)
		}
		return js.Undefined
	})
	// handlerProps(proto, types): the prelude's interfaces' on<type>s.
	host.SetOperation("handlerProps", 0, func(c js.Call) js.Value {
		if p := c.Arg(0).Object(); p != nil {
			e.handlerProps(p, c.Arg(1).String())
		}
		return js.Undefined
	})
	e.setupWorkers(host)
	e.setupRealms(host)
	e.setupBlobs(host)
	e.setupFiles(host)
	e.setupSockets(host)
	e.hostObj = host
	e.rangeOps(host)
	e.xpathOps(host)
	// onScreen(fn): fn(screenChanged, viewResized) is called when they
	// happen (screenTick)
	host.SetOperation("onScreen", 1, func(c js.Call) js.Value {
		fn := c.Arg(0)
		e.screenHook = func(screen, view bool) { e.call(fn, js.Undefined, js.Bool(screen), js.Bool(view)) }
		return js.Undefined
	})
	// failMsg(msg): msg as a binding's error says it ("Failed to execute
	// 'm' on 'I': " first), for the prelude's DOMExceptions
	host.SetOperation("failMsg", 1, func(c js.Call) js.Value {
		return vm.ToValue(vm.WithHostPrefix(c.Arg(0).String()))
	})
	vm.Global().Set("__host", host.Value())
}

// opaqueReply is an opaque response's reply: nothing of it, and what it
// is, hidden (its caller fills it, or closes it).
func opaqueReply(r *Response) (*hostReply, io.ReadCloser, error) {
	return &hostReply{Status: 0, Type: "opaque", hidden: hide(r)}, io.NopCloser(strings.NewReader("")), nil
}

// hiddenKey is where a handle keeps its hidden response.
var hiddenKey = js.NewSlotKey("hidden response")

// hiddenHandle is what a script's Response has of a hidden one: it keeps
// it, and has its id.
func (e *scriptEnv) hiddenHandle(h *hiddenBody) js.Value {
	if h == nil {
		return js.Undefined
	}
	o := e.vm.NewObject()
	o.SetSlot(hiddenKey, h)
	o.Set("id", js.Str(h.id))
	return o.Value()
}

// request makes a script's request (off the UI thread).
func (e *scriptEnv) request(ctx context.Context, req hostRequest, body []byte) (*hostReply, []byte, error) {
	reply, rc, err := e.open(ctx, req, body)
	if err != nil {
		return nil, nil, err
	}
	defer rc.Close()
	if reply.hidden != nil {
		reply.hidden.src.Close() // (nothing here may read it)
	}
	data, err := io.ReadAll(io.LimitReader(rc, scriptBodyMax))
	if err != nil {
		return nil, nil, errors.New("TypeError: Failed to fetch (" + err.Error() + ")")
	}
	return reply, data, nil
}

// connectHop is what says whether a request to u may be redirected on, by
// the policies e has now (any goroutine).
func (e *scriptEnv) connectHop(u *url.URL) func(*url.URL) error {
	ps, self, kind := e.csp, e.d.url, e.fetchKind()
	return func(to *url.URL) error {
		ok, vs := checkCSP(ps, func(l []string) bool { return originMatches(l, to, self) }, kind, reportedURL(u), "")
		if len(vs) > 0 {
			e.post(func() { e.cspReport(vs, nil, "connect to '"+to.String()+"'") })
		}
		if !ok {
			return errors.New("redirected to what the page's Content Security Policy refuses")
		}
		return nil
	}
}

// open makes a script's request: the reply's status and headers, and its
// body to read (and close).
func (e *scriptEnv) open(ctx context.Context, req hostRequest, body []byte) (*hostReply, io.ReadCloser, error) {
	none := io.NopCloser(strings.NewReader(""))
	if req.refused {
		return nil, nil, errors.New("TypeError: Failed to fetch (refused by the page's Content Security Policy)")
	}
	if len(req.URL) >= 5 && strings.EqualFold(req.URL[:5], "data:") {
		// (before url.Parse, which takes fewer data: URLs than the URL
		// standard does)
		mt, b, err := processDataURL(req.URL)
		if err != nil {
			return nil, nil, errors.New("TypeError: Failed to fetch (a data: URL that can't be processed)")
		}
		if req.Method == http.MethodHead {
			b = nil
		}
		return &hostReply{Status: 200, StatusText: "OK", URL: req.URL, Type: "basic",
			Headers: [][]string{{"content-type", mt}}}, io.NopCloser(bytes.NewReader(b)), nil
	}
	u, err := url.Parse(req.URL) // (resolved on the script's thread)
	if err == nil && !u.IsAbs() {
		err = errors.New("not absolute")
	}
	if err != nil {
		return nil, nil, errors.New("TypeError: Failed to fetch (a bad URL)")
	}
	method := strings.TrimSpace(req.Method) // (normalized by the script side: other methods keep their case)
	if method == "" {
		method = http.MethodGet
	}
	if u.Scheme == "blob" {
		b, ok := blobAt(u)
		if !ok || method != http.MethodGet || req.foreign {
			return nil, nil, errors.New("TypeError: Failed to fetch")
		}
		for _, kv := range req.Headers {
			if len(kv) < 2 || !strings.EqualFold(kv[0], "range") {
				continue
			}
			from, to, ok := blobRange(kv[1], len(b.data))
			if !ok {
				return nil, nil, errors.New("TypeError: Failed to fetch (a range it hasn't)")
			}
			part := b.data[from:to]
			return &hostReply{Status: 206, StatusText: "Partial Content", URL: u.String(), Type: "basic",
				Headers: [][]string{{"content-length", strconv.Itoa(len(part))}, {"content-range", fmt.Sprintf("bytes %d-%d/%d", from, to-1, len(b.data))}, {"content-type", b.ctype}}}, io.NopCloser(bytes.NewReader(part)), nil
		}
		return &hostReply{Status: 200, StatusText: "OK", URL: u.String(), Type: "basic",
			Headers: [][]string{{"content-type", b.ctype}, {"content-length", strconv.Itoa(len(b.data))}}}, io.NopCloser(bytes.NewReader(b.data)), nil
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, nil, errors.New("TypeError: Failed to fetch (scripts can only fetch http and https)")
	}
	if badPort(u) {
		return nil, nil, errors.New("TypeError: Failed to fetch (a blocked port: " + u.Port() + ")")
	}
	if req.Nav != "" && req.Mode == "navigate" {
		if orig := e.swNavRequest(req.Nav); orig != nil {
			return e.openNav(ctx, orig, u, method, req.Headers, body)
		}
	}
	page := req.origin
	if page == "" {
		page = origin(e.d.url)
	}
	cross := origin(u) != page
	if cross {
		u.User = nil // (no login goes there from here)
	}
	// Credentials (cookies) go with it as its mode says: to its own
	// origin unless "omit", to another only with "include".
	creds := req.Credentials == "include" || !cross && req.Credentials != "omit"
	h := http.Header{}
	simple := method == http.MethodGet || method == http.MethodHead || method == http.MethodPost
	safelisted := 0
	each := map[string][]string{} // (each value as it was given)
	var names map[string]string
	for _, kv := range req.Headers {
		if len(kv) < 2 || forbiddenHeader(kv[0]) {
			continue
		}
		h.Add(kv[0], stringBytes(kv[1]))
		each[http.CanonicalHeaderKey(kv[0])] = append(each[http.CanonicalHeaderKey(kv[0])], kv[1])
		if len(kv) > 2 && len(each[http.CanonicalHeaderKey(kv[0])]) == 1 { // (as the first of them has it)
			if k := http.CanonicalHeaderKey(kv[0]); k != kv[2] {
				if names == nil {
					names = map[string]string{}
				}
				names[k] = kv[2]
			}
		}
		if !simpleHeader(kv[0], kv[1]) {
			simple = false
		} else {
			safelisted += len(kv[1])
		}
	}
	if safelisted > 1024 || req.Progress {
		simple = false // (safelisted headers too big all told)
	}
	for k, vs := range h { // (those of one name are sent as one)
		if len(vs) > 1 {
			h[k] = []string{strings.Join(vs, ", ")}
		}
	}
	own := h.Clone() // (its script's; what's added from here on is the browser's)
	if h.Get("Accept") == "" {
		h.Set("Accept", "*/*")
	}
	policy := req.ReferrerPolicy
	if policy == "" && e.worker != nil {
		policy = e.z.docPolicy() // (a worker's: its script's response's)
	}
	out := Request{Referrer: e.d.hereURL(), ReferrerPolicy: policy, by: req.By, integrity: req.Integrity, opaque: page == "null", unreferred: req.Referrer == "no-referrer"}
	if req.Keepalive {
		out.life = e.ctx
	}
	if req.Referrer != "" && req.Referrer != "about:client" && !out.unreferred {
		out.refer, _ = url.Parse(req.Referrer)
	}
	// (a service worker's to answer first: what it says, the page has,
	// with no CORS checks of its own)
	sw := e.swControlled(req.client)
	if req.Keepalive && e.ctx.Err() != nil {
		sw, out.NoSW = false, true // (its page has gone: the next one's worker isn't its)
	}
	if cross {
		if req.Mode == "no-cors" && req.Redirect != "" && req.Redirect != "follow" {
			return nil, nil, errors.New("TypeError: Failed to fetch (another origin, in no-cors mode, its redirects not followed)")
		}
		if req.Mode == "same-origin" {
			return nil, nil, errors.New("TypeError: Failed to fetch (another origin, in same-origin mode)")
		}
		if req.Mode != "no-cors" {
			h.Set("Origin", page)
		}
		if req.Mode != "no-cors" && !sw && !simple && !e.preflight(ctx, &out, u, method, h, page, creds) {
			return nil, nil, errors.New("TypeError: Failed to fetch (the server didn't allow it: CORS)")
		}
	}
	if req.LastEventID != "" && !strings.ContainsAny(req.LastEventID, "\x00\r\n") {
		h.Set("Last-Event-ID", req.LastEventID)
	}
	if req.Cache == "no-store" || req.Cache == "reload" {
		if h.Get("Cache-Control") == "" {
			h.Set("Cache-Control", "no-cache")
		}
		if h.Get("Pragma") == "" {
			h.Set("Pragma", "no-cache")
		}
	}
	if req.Cache == "no-cache" && h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "max-age=0")
	}
	mode := req.Mode
	if mode == "" || mode == "navigate" {
		mode = "cors"
	}
	var rd io.Reader
	if len(body) > 0 && method != http.MethodGet && method != http.MethodHead {
		rd = strings.NewReader(string(body))
	}
	var again func(*url.URL, string, http.Header, string) bool
	if req.Mode != "no-cors" && !sw {
		again = func(u *url.URL, method string, now http.Header, from string) bool {
			h, simple := http.Header{}, !req.Progress && (method == http.MethodGet || method == http.MethodHead || method == http.MethodPost)
			for k, vs := range own {
				if k == "Origin" || now[k] == nil { // (a body's, gone with it)
					continue
				}
				h[k] = vs
				for _, v := range each[k] {
					simple = simple && simpleHeader(k, v)
				}
			}
			return simple || e.preflight(ctx, &out, u, method, h, from, req.Credentials == "include")
		}
	}
	q := out
	q.URL, q.Method, q.Header, q.Body = u, method, h, rd
	q.Anonymous, q.Mode, q.Redirect, q.CacheMode = !creds, mode, req.Redirect, req.Cache
	q.Dest, q.bare, q.clearStorage = req.dest, req.bare, e.z.clearStorage
	if q.Dest == "worker" || q.Dest == "sharedworker" {
		q.Mode = "same-origin" // (where it is has been seen to: staysAt)
	}
	q.creds = cmp.Or(req.Credentials, "same-origin")
	q.preflight, q.refuse, q.names, q.sent = again, req.refuse, names, req.sent
	r, err := e.z.fetch.Fetch(ctx, &q)
	if err != nil {
		e.preflights.drop(u) // (what it allowed may not hold)
		return nil, nil, errors.New("TypeError: Failed to fetch (" + err.Error() + ")")
	}
	if r.swType == "opaque" || r.swType == "cors" || r.swType != "" && cross {
		return e.swReply(r, req.Mode)
	}
	if req.Mode == "no-cors" && (cross || r.URL != nil && origin(r.URL) != page && (req.Redirect == "" || req.Redirect == "follow")) {
		return opaqueReply(r)
	}
	// (redirected to another origin, it's checked as one; by the Origin
	// its last hop sent: "null" once the redirects crossed origins)
	if r.URL != nil && origin(r.URL) != page && !cross && req.Redirect != "manual" && req.Redirect != "error" {
		cross, creds = true, req.Credentials == "include"
	}
	if cross {
		asked := page
		if r.sent != nil && r.sent.Get("Origin") != "" {
			asked = r.sent.Get("Origin")
		}
		if !corsAllowed(r.Header, asked, creds) {
			r.Body.Close()
			return nil, nil, errors.New("TypeError: Failed to fetch (the server didn't allow it: CORS)")
		}
	}
	// Not followed (its redirect mode): an error, or an opaque redirect
	// (no status, headers or body).
	if req.Redirect == "manual" || req.Redirect == "error" {
		if s := r.Status; s == 301 || s == 302 || s == 303 || s == 307 || s == 308 {
			if req.Redirect == "error" {
				r.Body.Close()
				return nil, nil, errors.New("TypeError: Failed to fetch (a redirect, in error mode)")
			}
			return opaqueRedirect(u, r), none, nil
		}
	}
	reply := &hostReply{Status: r.Status, StatusText: r.statusText(), URL: r.URL.String(), Type: "basic",
		Redirected: r.URL.String() != u.String()}
	if r.swType != "" {
		reply.Redirected = r.swMoved
	}
	if cross {
		reply.Type = "cors"
	}
	exposed, all := map[string]bool{}, false
	if cross {
		for _, k := range strings.Split(strings.Join(r.Header.Values("Access-Control-Expose-Headers"), ","), ",") {
			if k = strings.Trim(k, " \t"); k == "" {
				continue
			}
			if !httpToken(k) { // (not a list of names: none of it counts)
				clear(exposed)
				break
			}
			exposed[strings.ToLower(k)] = true
		}
		all = exposed["*"] && !creds // (with credentials, "*" is a header's name)
	}
	from := r.Header
	if r.wire.Length != "" || r.wire.Coding != "" {
		from = r.Header.Clone()
		for k, v := range map[string]string{"Content-Length": r.wire.Length, "Content-Encoding": r.wire.Coding} {
			if v != "" && from.Get(k) == "" {
				from.Set(k, v)
			}
		}
	}
	for k, vs := range from {
		lk := strings.ToLower(k)
		if lk == "set-cookie" || lk == "set-cookie2" {
			continue
		}
		if cross && !all && !exposed[lk] {
			switch lk {
			case "cache-control", "content-language", "content-length", "content-type", "expires", "last-modified", "pragma":
			default:
				continue
			}
		}
		for _, v := range vs {
			if r.swType == "" {
				v = byteString(v)
			}
			reply.Headers = append(reply.Headers, []string{lk, v})
		}
	}
	if r.ContentType != "" && r.Header.Get("Content-Type") == "" {
		ct := r.ContentType
		if r.Charset != "" {
			ct += "; charset=" + r.Charset
		}
		reply.Headers = append(reply.Headers, []string{"content-type", ct})
	}
	slices.SortStableFunc(reply.Headers, func(a, b []string) int { return strings.Compare(a[0], b[0]) })
	return reply, r.Body, nil
}

// byteString is a header's value as scripts have it: a letter for each of
// its bytes, whatever they spell.
func byteString(v string) string {
	for i := 0; i < len(v); i++ {
		if v[i] >= 0x80 {
			r := make([]rune, len(v))
			for i := range r {
				r[i] = rune(v[i])
			}
			return string(r)
		}
	}
	return v
}

// stringBytes undoes byteString: a script's header value as it's sent.
func stringBytes(v string) string {
	for i := 0; i < len(v); i++ {
		if v[i] >= 0x80 {
			b := make([]byte, 0, len(v))
			for _, r := range v {
				if r > 0xff {
					return v
				}
				b = append(b, byte(r))
			}
			return string(b)
		}
	}
	return v
}

// preflight asks another origin whether a request that isn't simple may
// be sent (with credentials or not).
func (e *scriptEnv) preflight(ctx context.Context, like *Request, u *url.URL, method string, h http.Header, page string, creds bool) bool {
	key := fmt.Sprint(u, " ", creds, " ", page)
	if a := e.preflights.get(key); a != nil && preflightOK(200, a, method, h, page, creds) {
		return true
	}
	q := *like
	q.URL, q.Method, q.Header, q.Anonymous, q.Mode, q.NoSW, q.Redirect = u, http.MethodOptions, preflightHeaders(method, h, page), true, "cors", true, "manual"
	q.opaque = page == "null" // (crossed over by now, maybe)
	r, err := e.z.fetch.Fetch(ctx, &q)
	if err != nil {
		return false
	}
	r.Body.Close()
	if !preflightOK(r.Status, r.Header, method, h, page, creds) {
		return false
	}
	e.preflights.keep(key, r.Header)
	return true
}

// ------------------------------------------------------------ cookies --

func (z *Zero) jar() *CookieJar {
	if nf := z.netFetcher(); nf != nil {
		return nf.Cookies
	}
	return nil
}

func (z *Zero) scriptCookies(u *url.URL) string {
	if j := z.jar(); j != nil {
		return j.DocumentCookies(u, z.frameAncestors())
	}
	return ""
}

func (z *Zero) setScriptCookie(u *url.URL, line string) {
	if j := z.jar(); j != nil {
		j.SetDocumentCookie(u, z.frameAncestors(), line)
	}
}

// ------------------------------------------------------------ storage --

// storageQuota is how much an origin may keep, in UTF-16 units as
// browsers count (near enough).
const storageQuota = 5 << 20

// webStorage is an origin's localStorage (or a page's sessionStorage):
// kept in a file when it has a path.
type webStorage struct {
	mu    sync.Mutex
	path  string
	items map[string]string
	order []string
	size  int
	save  *time.Timer
	users []*scriptEnv // the windows that have it (its storage events are theirs)
}

var (
	storesMu sync.Mutex
	stores   = map[string]*webStorage{}
)

func newWebStorage(path string) *webStorage {
	s := &webStorage{path: path, items: map[string]string{}}
	if path == "" {
		return s
	}
	if b, err := os.ReadFile(path); err == nil {
		var kept struct {
			Order []string          `json:"order"`
			Items map[string]string `json:"items"`
		}
		if json.Unmarshal(b, &kept) == nil && kept.Items != nil {
			for _, k := range kept.Order {
				if v, ok := kept.Items[k]; ok {
					if _, dup := s.items[k]; !dup {
						s.items[k] = v
						s.order = append(s.order, k)
						s.size += len(k) + len(v)
					}
				}
			}
		}
	}
	return s
}

// storageFor is the localStorage of a page at u: one per storage key
// (storageKey) and directory, shared by every engine (as tabs share
// it).
func (z *Zero) storageFor(u *url.URL) *webStorage { return z.storageOf(z.storageKey(u)) }

func (z *Zero) storageOf(o string) *webStorage {
	if o == "null" {
		return newWebStorage("") // files and the like: for the page's life
	}
	if z.storageDir == "" {
		return z.memSet().get(o)
	}
	key := z.storageDir + "\x00" + o
	storesMu.Lock()
	defer storesMu.Unlock()
	if s, ok := stores[key]; ok {
		return s
	}
	path := ""
	if !inMemory(z.storageDir) {
		sum := sha256.Sum256([]byte(o))
		name := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
				return r
			}
			return '_'
		}, o) + "-" + hex.EncodeToString(sum[:4]) + ".json"
		path = filepath.Join(z.storageDir, name)
	}
	s := newWebStorage(path)
	stores[key] = s
	return s
}

func (s *webStorage) get(k string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.items[k]
	return v, ok
}

// set keeps a value for a page of e's; false: past the quota.
func (s *webStorage) set(e *scriptEnv, k, v string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, had := s.items[k]
	size := s.size + len(v) - len(old)
	if !had {
		size += len(k)
	}
	if size > storageQuota {
		return false
	}
	if had && old == v {
		return true
	}
	if !had {
		s.order = append(s.order, k)
	}
	s.items[k], s.size = v, size
	s.saveSoon()
	was := &old
	if !had {
		was = nil
	}
	s.tell(e, &k, was, &v)
	return true
}

func (s *webStorage) remove(e *scriptEnv, k string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.items[k]
	if !ok {
		return
	}
	delete(s.items, k)
	s.size -= len(k) + len(v)
	for i, x := range s.order {
		if x == k {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	s.saveSoon()
	s.tell(e, &k, &v, nil)
}

func (s *webStorage) clear(e *scriptEnv) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return
	}
	s.items, s.order, s.size = map[string]string{}, nil, 0
	s.saveSoon()
	s.tell(e, nil, nil, nil)
}

func (s *webStorage) keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.order...)
}

// saveSoon writes it a moment later (pages write often). Locked.
func (s *webStorage) saveSoon() {
	if s.path == "" || s.save != nil {
		return
	}
	s.save = time.AfterFunc(500*time.Millisecond, func() { s.Flush() })
}

// Flush writes it now.
func (s *webStorage) Flush() error {
	s.mu.Lock()
	if s.save != nil {
		s.save.Stop()
		s.save = nil
	}
	if s.path == "" {
		s.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(struct {
		Order []string          `json:"order"`
		Items map[string]string `json:"items"`
	}{s.order, s.items})
	path := s.path
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, b)
}

// storageObject is a Storage as scripts see it: methods, and the items as
// properties.
type storageObject struct {
	e *scriptEnv
	s *webStorage
}

// Get is an item, by its key; Storage.prototype's members (and
// Object.prototype's) win over items of their names, as in browsers.
func (o *storageObject) Get(k string) (js.Value, bool) {
	if o.e.storageNames[k] {
		return js.Undefined, false
	}
	if v, ok := o.s.get(k); ok {
		return o.e.vm.ToValue(v), true
	}
	return js.Undefined, false
}

// setupStorage makes Storage and the two storages.
func (e *scriptEnv) setupStorage(g *js.Object) {
	vm := e.vm
	p := e.ctor("Storage", nil)
	objs := map[*js.Object]*webStorage{}
	this := func(c js.Call) *webStorage {
		if o := c.This.Object(); o != nil {
			if s := objs[o]; s != nil {
				return s
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	p.SetOperation("getItem", 0, func(c js.Call) js.Value {
		if v, ok := this(c).get(c.Arg(0).String()); ok {
			return vm.ToValue(v)
		}
		return js.Null
	})
	p.SetOperation("setItem", 0, func(c js.Call) js.Value {
		if !this(c).set(e, c.Arg(0).String(), c.Arg(1).String()) {
			panic(e.domErr("QuotaExceededError", "Setting the value of '"+c.Arg(0).String()+"' exceeded the quota."))
		}
		return js.Undefined
	})
	p.SetOperation("removeItem", 0, func(c js.Call) js.Value {
		this(c).remove(e, c.Arg(0).String())
		return js.Undefined
	})
	p.SetOperation("clear", 0, func(c js.Call) js.Value { this(c).clear(e); return js.Undefined })
	p.SetOperation("key", 0, func(c js.Call) js.Value {
		ks := this(c).keys()
		if i := int(c.Arg(0).ToInteger()); i >= 0 && i < len(ks) {
			return vm.ToValue(ks[i])
		}
		return js.Null
	})
	p.DefineAccessor("length", vm.ToValue(func(c js.Call) js.Value {
		return vm.ToValue(len(this(c).keys()))
	}).Object(), nil, js.Enumerable|js.Configurable)
	e.storageNames = map[string]bool{"getItem": true, "setItem": true, "removeItem": true, "clear": true, "key": true,
		"length": true, "constructor": true}
	if v, err := vm.RunScript("", `Object.getOwnPropertyNames(Object.prototype)`); err == nil {
		var names []string
		if vm.ExportTo(v, &names) == nil {
			for _, k := range names {
				e.storageNames[k] = true
			}
		}
	}
	for name, s := range map[string]*webStorage{"localStorage": e.storage, "sessionStorage": e.session} {
		if e.z.sandboxed("allow-same-origin") {
			// (an opaque origin has no storage)
			g.DefineAccessor(name, vm.ToValue(func(js.Call) js.Value {
				panic(e.domErr("SecurityError", "Failed to read the '"+name+"' property from 'Window': The document is sandboxed and lacks the 'allow-same-origin' flag."))
			}).Object(), nil, js.Enumerable|js.Configurable)
			continue
		}
		o := vm.NewDynamicObject(&storageObject{e, s}, nil)
		o.SetProto(p)
		objs[o] = s
		g.Set(name, o.Value())
		s.join(e)
		e.storageObjs = append(e.storageObjs, storageObj{s, o.Value()})
	}
}

func (o *storageObject) Set(k string, v js.Value) bool {
	return o.s.set(o.e, k, v.String())
}
func (o *storageObject) Has(k string) bool    { _, ok := o.s.get(k); return ok }
func (o *storageObject) Delete(k string) bool { o.s.remove(o.e, k); return true }
func (o *storageObject) Keys() []string       { return o.s.keys() }

// logRequest puts a script's request in the console, as a browser's
// network panel and console would show it: every one as "net", and the
// failures (refused, unreachable, 4xx and 5xx) as errors.
func (e *scriptEnv) logRequest(req hostRequest, reply *hostReply, n int, took time.Duration, err error) {
	method := cmp.Or(strings.ToUpper(strings.TrimSpace(req.Method)), "GET")
	link := e.resolve(req.URL)
	ms := took.Round(time.Millisecond)
	switch {
	case err != nil:
		e.log("error", fmt.Sprintf("%s %s failed: %s (%v)", method, link, strings.TrimPrefix(err.Error(), "TypeError: "), ms))
	case reply.Type == "opaque":
		e.log("net", fmt.Sprintf("%s %s (no-cors: its answer hidden from the page; %d bytes, %v)", method, link, n, ms))
	case reply.Status >= 400:
		e.log("error", fmt.Sprintf("%s %s %d %s (%d bytes, %v)", method, link, reply.Status, reply.StatusText, n, ms))
	default:
		e.log("net", fmt.Sprintf("%s %s %d (%d bytes, %v)", method, link, reply.Status, n, ms))
	}
}

// laidOut tells the page it was laid out (its ResizeObservers, paint timing).
func (e *scriptEnv) laidOut() {
	e.laidTimes++
	e.forgetSizes(false)
	if e.onLayout == nil && !style.IntrinsicSaid.Load() || e.layoutDue {
		return
	}
	e.layoutDue = true
	e.z.frameWanted()
}

// afterLayout tells the page's ResizeObservers of what d's layout changed,
// in the frame it was in (after its animation frame callbacks, before it's
// painted), and lays out what they change, till there's no more to tell.
// Each time only those deeper in the page than the last are told of, so it
// ends; what's left, an error says, is for the next frame.
func (e *scriptEnv) afterLayout(d *zeroDoc, v laidFor) {
	z := e.z
	e.layoutDue = false
	e.rememberSizes()
	for depth := 0; e.onLayout != nil && !e.closed && z.cur == d; {
		next := -1
		e.guard("resize observers", func() error {
			r, err := e.onLayout(js.Undefined, e.vm.ToValue(depth))
			if err == nil {
				next = int(r.ToInteger())
			}
			return err
		})
		if e.closed || z.cur != d {
			return
		}
		z.layoutDoc(d, v)
		if next == resizesLeft {
			e.fire(windowKey{}, &jsEvent{typ: "error", kind: "ErrorEvent", trusted: true, init: map[string]any{
				"message": "ResizeObserver loop completed with undelivered notifications.", "filename": z.pageURL().String()}})
			e.layoutDue = true
			z.frameWanted()
			return
		}
		if next < 0 {
			break
		}
		depth = next
	}
	e.layoutDue = false // (its own layouts have been told of)
}

// resizesLeft is what the ResizeObservers give when only those too near the
// root to be told of again have changed.
const resizesLeft = -2

// rememberSizes notes how big the elements with contain-intrinsic-size:
// auto are now, for when what's in them is skipped, and forgets it of those
// without it any more, or gone from the page.
func (e *scriptEnv) rememberSizes() {
	z := e.z
	if !style.IntrinsicSaid.Load() || z.page == nil || z.cur == nil || z.cur != e.d || e.d.needs.has(dueTree|dueLayout) {
		return // (a layout to come tells)
	}
	if e.sized == nil {
		e.sized = map[*dom.Node]bool{}
	}
	for _, n := range z.page.Remember() {
		e.sized[n] = true
	}
	e.forgetSizes(true)
}

// forgetSizes forgets the sizes of those that no longer have
// contain-intrinsic-size: auto, as laid out, and if gone, of those no longer
// in the page.
func (e *scriptEnv) forgetSizes(gone bool) {
	for n := range e.sized {
		c := style.Of(n)
		switch {
		case !n.Connected() || n.Doc() != e.d.dom:
			if !gone {
				continue // (it may be put back before that matters)
			}
			n.Was = nil
		case c == nil || n.Was == nil || e.z.page.BoxOf(n) == nil:
			continue
		default:
			// (each axis by itself)
			was := *n.Was
			w, h := c.IntrinsicAuto(false), c.IntrinsicAuto(true)
			if c.WritingMode != "" && c.WritingMode != "horizontal-tb" {
				w, h = h, w
			}
			if !w {
				was[0] = float32(math.NaN())
			}
			if !h {
				was[1] = float32(math.NaN())
			}
			if n.Was = &was; !w && !h {
				n.Was = nil
			}
		}
		if n.Was == nil {
			delete(e.sized, n)
		}
	}
}

// popInvoke hands a click's activation of button b to the prelude,
// returning whether it acted on a popover or a command's target.
func (e *scriptEnv) popInvoke(b *dom.Node) bool { return e.popCall(e.wrap(b)) }

// dialogSubmit hands the prelude a <form method=dialog>'s submission
// (submitter: its button, or nil): the dialog it's in closes.
func (e *scriptEnv) dialogSubmit(form, submitter *dom.Node) {
	var s js.Value = js.Null
	if submitter != nil {
		s = e.wrap(submitter)
	}
	e.popCall(e.wrap(form), js.Str("dialog"), s)
}

func (e *scriptEnv) popCall(args ...js.Value) bool {
	f := e.popHook
	if f == nil {
		return false
	}
	var acted bool
	e.guard("a popover invoker", func() error {
		r, err := f(js.Undefined, args...)
		acted = err == nil && r.Truthy()
		return err
	})
	return acted
}

// navCall hands the prelude's navigation hook a navigation (phase
// "navigate": the page's navigate event, whose answer it returns) or a
// commit ("commit").
func (e *scriptEnv) navCall(phase string, ev navEv) string {
	f := e.navHook
	if f == nil {
		return ""
	}
	o := e.vm.NewObject()
	o.Set("kind", js.Str(ev.kind))
	o.Set("url", js.Str(ev.url))
	o.Set("user", js.Bool(ev.user))
	o.Set("key", js.Str(ev.key))
	o.Set("id", js.Str(ev.id))
	o.Set("sameDoc", js.Bool(ev.sameDoc))
	if ev.download != nil {
		o.Set("download", js.Str(*ev.download))
	}
	if ev.data.Object() != nil {
		o.Set("data", ev.data)
	}
	if n := ev.source; n != nil { // (another page's, if they may reach each other)
		if by := e.envOf(n); by == e || by.agent == e.agent && by.sameOrigin(e.z) {
			o.Set("source", by.wrap(n))
		}
	}
	var out string
	e.guard("a navigation", func() error {
		r, err := f(js.Undefined, js.Str(phase), o.Value())
		if err == nil && !r.IsUndefined() {
			out = r.String()
		}
		return err
	})
	return out
}

// faceNudge tells the prelude that a form-associated custom element was
// upgraded (n), or (nil) that the document changed in a way that may
// change such elements' forms or disabled states.
func (e *scriptEnv) faceNudge(n *dom.Node) {
	f := e.faceHook
	if f == nil {
		return
	}
	var arg js.Value = js.Undefined
	if n != nil {
		e.faceOn = true
		arg = e.wrap(n)
	}
	reacting := e.agent.reacting
	e.guard("a form-associated custom element", func() error {
		e.agent.reacting = reacting // (it's part of the operation running)
		_, err := f(js.Undefined, arg)
		return err
	})
}

// prefixList is a list of namespace prefixes a script gives, joined by |
// (nil: it gives none).
func prefixList(v js.Value) []string {
	if !v.IsString() {
		return nil
	}
	return strings.Split(v.String(), "|")
}
