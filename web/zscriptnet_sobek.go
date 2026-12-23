//go:build sobek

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
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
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
	Method  string     `json:"method"`
	URL     string     `json:"url"`
	Headers [][]string `json:"headers"`
	Mode    string     `json:"mode"`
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
	// LastEventID is an EventSource's reconnection's Last-Event-ID (the
	// browser's header, so no preflight for it).
	LastEventID string `json:"lastEventID"`
	// Nav is, in a service worker, the navigation its fetch event's
	// request is (a fetch of it goes as that navigation would).
	Nav string `json:"nav"`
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
	args := func(c sobek.FunctionCall) (req hostRequest, body []byte) {
		if err := vm.ExportTo(c.Argument(0), &req); err != nil {
			panic(vm.NewTypeError("bad request"))
		}
		switch b := c.Argument(1).Export().(type) {
		case string:
			body = []byte(b)
		case sobek.ArrayBuffer:
			body = append([]byte(nil), b.Bytes()...)
		case []byte:
			body = append([]byte(nil), b...)
		}
		// Resolved here, on the script's thread: a document's base URL
		// is its tree's, which the requests' goroutines mustn't read.
		req.URL = e.resolve(req.URL)
		return req, body
	}
	// requestSync(req, body): {error, reply, buf}, now. A synchronous
	// XHR: the page waits, as it does in browsers; the task's time limit
	// doesn't count the wait.
	host.Set("requestSync", func(c sobek.FunctionCall) sobek.Value {
		req, body := args(c)
		e.waiting.Add(1)
		start := time.Now()
		reply, data, err := e.request(req, body)
		took := time.Since(start)
		e.waiting.Add(-1)
		e.logRequest(req, reply, len(data), took, err)
		out := vm.NewObject()
		if err != nil {
			out.Set("error", err.Error())
			return out
		}
		out.Set("reply", reply)
		out.Set("buf", vm.NewArrayBuffer(data))
		return out
	})
	host.Set("request", func(c sobek.FunctionCall) sobek.Value {
		req, body := args(c)
		done := c.Argument(2)
		e.netBusy.Add(1)
		go func() {
			defer e.netBusy.Add(-1) // (after its answer's queued)
			start := time.Now()
			reply, data, err := e.request(req, body)
			took := time.Since(start)
			e.post(func() {
				e.logRequest(req, reply, len(data), took, err)
				if err != nil {
					e.call(done, sobek.Undefined(), vm.ToValue(err.Error()), sobek.Null(), sobek.Null())
					return
				}
				e.call(done, sobek.Undefined(), sobek.Null(), vm.ToValue(reply), vm.ToValue(vm.NewArrayBuffer(data)))
			})
		}()
		return sobek.Undefined()
	})
	// fetch(req, body, cb): a request whose body comes as it arrives:
	// cb("head", reply) once the headers are in, then cb("data",
	// ArrayBuffer) for each part, and cb("end") — or cb("error", message)
	// at any point. It returns an id for fetchCancel.
	host.Set("fetch", func(c sobek.FunctionCall) sobek.Value {
		req, body := args(c)
		cb := c.Argument(2)
		ctx, cancel := context.WithCancel(e.ctx)
		e.fetchSeq++
		id := e.fetchSeq
		if e.fetches == nil {
			e.fetches = map[int64]context.CancelFunc{}
		}
		e.fetches[id] = cancel
		say := func(args ...sobek.Value) { e.call(cb, sobek.Undefined(), args...) }
		e.netBusy.Add(1)
		go func() {
			defer e.netBusy.Add(-1) // (after its last part's queued)
			defer cancel()
			start := time.Now()
			reply, rc, err := e.open(ctx, req, body)
			if err != nil {
				e.post(func() {
					delete(e.fetches, id)
					e.logRequest(req, nil, 0, time.Since(start), err)
					say(vm.ToValue("error"), vm.ToValue(err.Error()))
				})
				return
			}
			defer rc.Close()
			e.post(func() { say(vm.ToValue("head"), vm.ToValue(reply)) })
			buf := make([]byte, 64<<10)
			total := 0
			for {
				n, rerr := rc.Read(buf)
				if n > 0 {
					total += n
					if total > fetchBodyMax {
						err = errors.New("TypeError: Failed to fetch (the body is too big)")
						break
					}
					part := append([]byte(nil), buf[:n]...)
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
				if err != nil {
					say(vm.ToValue("error"), vm.ToValue(err.Error()))
				} else {
					say(vm.ToValue("end"))
				}
			})
		}()
		return vm.ToValue(id)
	})
	// fetchCancel(id): the page no longer wants the rest of a fetch.
	host.Set("fetchCancel", func(c sobek.FunctionCall) sobek.Value {
		if cancel := e.fetches[c.Argument(0).ToInteger()]; cancel != nil {
			cancel()
		}
		return sobek.Undefined()
	})
	// fireTrusted(target, event): dispatches an event the browser makes
	// (a connection's), trusted; whether no listener canceled it.
	host.Set("fireTrusted", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.idbFire(c.Argument(0), c.Argument(1), sobek.Undefined())&1 != 0)
	})
	host.Set("utf8", func(c sobek.FunctionCall) sobek.Value {
		var b []byte
		switch x := c.Argument(0).Export().(type) {
		case sobek.ArrayBuffer:
			b = x.Bytes()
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
	host.Set("urlParse", func(c sobek.FunctionCall) sobek.Value {
		var base *string
		if b := c.Argument(1); !sobek.IsUndefined(b) {
			s := b.String()
			base = &s
		}
		if p := newURLParts(c.Argument(0).String(), base); p != nil {
			return vm.ToValue(p)
		}
		return sobek.Null()
	})
	host.Set("urlSet", func(c sobek.FunctionCall) sobek.Value {
		if p := setURLParts(c.Argument(0).String(), c.Argument(1).String(), c.Argument(2).String()); p != nil {
			return vm.ToValue(p)
		}
		return sobek.Null()
	})
	host.Set("formParse", func(c sobek.FunctionCall) sobek.Value {
		var out []any
		for _, kv := range wurl.FormParse(c.Argument(0).String()) {
			out = append(out, []any{kv[0], kv[1]})
		}
		return vm.ToValue(out)
	})
	host.Set("formEncode", func(s string) string { return wurl.FormEncode(s) })
	// encodingName(label) and decodeText(name, bytes, more, state):
	// TextDecoder's.
	host.Set("encodingName", func(label string) string { return textEncodingName(label) })
	host.Set("replacementLabel", func(label string) bool { return replacementLabel(label) })
	host.Set("decodeText", func(c sobek.FunctionCall) sobek.Value {
		var b []byte
		switch x := c.Argument(1).Export().(type) {
		case sobek.ArrayBuffer:
			b = x.Bytes()
		case []byte:
			b = x
		}
		s, rest, bad, state := decodeText(c.Argument(0).String(), b, c.Argument(2).ToBoolean(), int(c.Argument(3).ToInteger()))
		return vm.ToValue([]any{s, rest, bad, state})
	})
	host.Set("encode", func(s string) sobek.Value { return vm.ToValue(vm.NewArrayBuffer([]byte(s))) })
	host.Set("resolve", func(s string) string { return e.resolve(s) })
	host.Set("parses", func(s string) bool { return e.parses(s) })
	host.Set("failMsg", func(s string) string { return s }) // (no bindings here)
	host.Set("origin", origin(e.d.url))
	host.Set("adopt", func(c sobek.FunctionCall) sobek.Value {
		var texts []string
		if o, ok := c.Argument(1).(*sobek.Object); ok {
			for _, k := range o.Keys() {
				texts = append(texts, o.Get(k).String())
			}
		}
		e.adopt(e.nodeOf(c.Argument(0)), texts)
		return sobek.Undefined()
	})
	// styleSheet: a <style>'s sheet as a script changed it, made when the
	// element's text was base.
	host.Set("styleSheet", func(c sobek.FunctionCall) sobek.Value {
		e.styleSheet(e.nodeOf(c.Argument(0)), c.Argument(1).String(), c.Argument(2).String())
		return sobek.Undefined()
	})
	e.setupCrypto(host)
	// boxSizes(el): [content width, height, border-box width, height,
	// padding-left, padding-top], or null with no box (ResizeObserver).
	host.Set("boxSizes", func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.Argument(0))
		if n == nil {
			return sobek.Null()
		}
		r, ok := e.rect(n)
		if !ok {
			return sobek.Null()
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
		return vm.ToValue([]float32{cw, ch, bw, bh, pl, pt})
	})
	// onLayout(fn): fn is called after each layout (null: no more).
	host.Set("onLayout", func(c sobek.FunctionCall) sobek.Value {
		e.onLayout, _ = sobek.AssertFunction(c.Argument(0))
		return sobek.Undefined()
	})
	// seen(target, root, margins…): an IntersectionObserver's geometry
	// (seenList). onSeen(fn): fn is called each frame, once the page is
	// laid out (null: no more).
	host.Set("seen", func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.Argument(0))
		if n == nil {
			return sobek.Null()
		}
		m := make([]float64, 16)
		for i := range m {
			m[i] = c.Argument(i + 2).ToFloat()
		}
		return vm.ToValue(e.seenList(n, e.nodeOf(c.Argument(1)), m))
	})
	host.Set("onSeen", func(c sobek.FunctionCall) sobek.Value {
		e.onSeen, _ = sobek.AssertFunction(c.Argument(0))
		e.z.restyled()
		return sobek.Undefined()
	})
	e.setupWindows(host)
	e.setupPorts(host)
	e.setupSameOrigin(host)
	// cssNames are the names CSSStyleDeclaration has attributes for.
	host.Set("popSet", func(c sobek.FunctionCall) sobek.Value {
		if n := e.nodeOf(c.Argument(0)); n != nil {
			e.popSource(n, e.nodeOf(c.Argument(2)))
			e.popSet(n, c.Argument(1).ToBoolean())
		}
		return sobek.Undefined()
	})
	host.Set("popShowing", func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.Argument(0))
		return vm.ToValue(n != nil && e.popShowing(n))
	})
	host.Set("modalSet", func(c sobek.FunctionCall) sobek.Value {
		if n := e.nodeOf(c.Argument(0)); n != nil {
			e.topSet(n, c.Argument(1).ToBoolean(), dom.Modal)
		}
		return sobek.Undefined()
	})
	host.Set("vtSet", func(c sobek.FunctionCall) sobek.Value {
		e.vtSet(e.nodeOf(c.Argument(0)), c.Argument(1).ToBoolean(), c.Argument(2).String())
		return sobek.Undefined()
	})
	host.Set("vtCapture", func(c sobek.FunctionCall) sobek.Value { e.vtCapture(e.nodeOf(c.Argument(0))); return sobek.Undefined() })
	host.Set("vtDuplicate", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.vtDuplicate(e.nodeOf(c.Argument(0))) != "")
	})
	host.Set("vtCaptured", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(e.z.vt.started) })
	host.Set("vtAnimate", func(c sobek.FunctionCall) sobek.Value { e.vtAnimate(); return sobek.Undefined() })
	host.Set("vtGone", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(e.z.vtGone()) })
	host.Set("ruleSelector", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(css.ValidRuleSelector(c.Argument(0).String(), c.Argument(1).ToBoolean()))
	})
	host.Set("vtActive", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(e.z.vtActive()) })
	host.Set("vtEnd", func(c sobek.FunctionCall) sobek.Value { e.z.vtDrop(); return sobek.Undefined() })
	host.Set("isModal", func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.Argument(0))
		return vm.ToValue(n != nil && n.State&dom.Modal != 0 && n.Connected())
	})
	host.Set("popHook", func(c sobek.FunctionCall) sobek.Value {
		e.popHook, _ = sobek.AssertFunction(c.Argument(0))
		return sobek.Undefined()
	})
	host.Set("faceHook", func(c sobek.FunctionCall) sobek.Value {
		e.faceHook, _ = sobek.AssertFunction(c.Argument(0))
		return sobek.Undefined()
	})
	host.Set("customState", func(c sobek.FunctionCall) sobek.Value {
		if n := e.nodeOf(c.Argument(0)); n != nil {
			n.SetCustomState(c.Argument(1).String(), c.Argument(2).ToBoolean())
			e.z.restyled()
		}
		return sobek.Undefined()
	})
	host.Set("markDDA", func(sobek.FunctionCall) sobek.Value { return sobek.Undefined() }) // (sobek has no [[IsHTMLDDA]])
	host.Set("cssNames", func(sobek.FunctionCall) sobek.Value { return vm.ToValue(styleKeys()) })
	// cssSupports(prop, value) or cssSupports(condition): CSS.supports,
	// by what the document's styler takes (as @supports is answered).
	host.Set("cssSupports", func(c sobek.FunctionCall) sobek.Value {
		if e.d == nil || e.d.styler == nil {
			return vm.ToValue(false)
		}
		st := e.d.styler
		if len(c.Arguments) >= 2 {
			prop := strings.TrimSpace(c.Argument(0).String())
			if !strings.HasPrefix(prop, "--") {
				prop = strings.ToLower(prop)
			}
			return vm.ToValue(st.Supports(prop, css.TrimWS(css.Tokenize(c.Argument(1).String()))))
		}
		return vm.ToValue(css.SupportsCondition(c.Argument(0).String(), css.Options{Supports: st.Supports}))
	})
	// navTiming(): the document's navigation, in page time (zeros for
	// what hasn't happened or isn't known): Navigation Timing's entry.
	host.Set("navTiming", func() sobek.Value {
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
		}
		return vm.ToValue(o)
	})
	// priv(name): a private symbol, for the prelude's own state on its
	// objects (never among their keys).
	// (one per name: the prelude's scripts share them)
	privs := map[string]sobek.Value{}
	host.Set("priv", func(c sobek.FunctionCall) sobek.Value {
		name := c.Argument(0).String()
		if p, ok := privs[name]; ok {
			return p
		}
		p := vm.ToValue(sobek.NewPrivateSymbol(name))
		privs[name] = p
		return p
	})
	// task(f): f as a task, queued now (a message's delivery: not by a
	// timer, whose firing comes from another goroutine, too late for
	// the frame it was posted in).
	host.Set("task", func(c sobek.FunctionCall) sobek.Value {
		f := c.Argument(0)
		e.post(func() { e.call(f, sobek.Undefined()) })
		return sobek.Undefined()
	})
	// handlerProps(proto, types): the prelude's interfaces' on<type>s.
	host.Set("handlerProps", func(c sobek.FunctionCall) sobek.Value {
		if p, ok := c.Argument(0).(*sobek.Object); ok {
			e.handlerProps(p, c.Argument(1).String())
		}
		return sobek.Undefined()
	})
	e.setupWorkers(host)
	e.setupRealms(host)
	e.setupBlobs(host)
	e.setupSockets(host)
	e.hostObj = host
	e.rangeOps(host)
	e.xpathOps(host)
	// onScreen(fn): see zscriptnet.go
	host.Set("onScreen", func(c sobek.FunctionCall) sobek.Value {
		fn := c.Argument(0)
		e.screenHook = func(screen, view bool) { e.call(fn, sobek.Undefined(), vm.ToValue(screen), vm.ToValue(view)) }
		return sobek.Undefined()
	})
	vm.GlobalObject().Set("__host", host)
}

// opaqueReply is an opaque response's reply (this engine doesn't keep
// what's in it).
func opaqueReply(r *Response) (*hostReply, io.ReadCloser, error) {
	r.Body.Close()
	return &hostReply{Status: 0, Type: "opaque"}, io.NopCloser(strings.NewReader("")), nil
}

// request makes a script's request (off the UI thread).
func (e *scriptEnv) request(req hostRequest, body []byte) (*hostReply, []byte, error) {
	reply, rc, err := e.open(e.ctx, req, body)
	if err != nil {
		return nil, nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, scriptBodyMax))
	if err != nil {
		return nil, nil, errors.New("TypeError: Failed to fetch (" + err.Error() + ")")
	}
	return reply, data, nil
}

// open makes a script's request: the reply's status and headers, and its
// body to read (and close).
func (e *scriptEnv) open(ctx context.Context, req hostRequest, body []byte) (*hostReply, io.ReadCloser, error) {
	none := io.NopCloser(strings.NewReader(""))
	if len(req.URL) >= 5 && strings.EqualFold(req.URL[:5], "data:") {
		// (before url.Parse, which takes fewer data: URLs than the URL
		// standard does)
		mt, b, err := processDataURL(req.URL)
		if err != nil {
			return nil, nil, errors.New("TypeError: Failed to fetch (a data: URL that can't be processed)")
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
		if !ok || method != http.MethodGet {
			return nil, nil, errors.New("TypeError: Failed to fetch")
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
	page := origin(e.d.url)
	cross := origin(u) != page
	// Credentials (cookies) go with it as its mode says: to its own
	// origin unless "omit", to another only with "include".
	creds := req.Credentials == "include" || !cross && req.Credentials != "omit"
	h := http.Header{}
	simple := method == http.MethodGet || method == http.MethodHead || method == http.MethodPost
	safelisted := 0
	for _, kv := range req.Headers {
		if len(kv) != 2 || forbiddenHeader(kv[0]) {
			continue
		}
		h.Add(kv[0], kv[1])
		if !simpleHeader(kv[0], kv[1]) {
			simple = false
		} else {
			safelisted += len(kv[1])
		}
	}
	if safelisted > 1024 {
		simple = false // (safelisted headers too big all told)
	}
	if h.Get("Accept") == "" {
		h.Set("Accept", "*/*")
	}
	// (a service worker's to answer first: what it says, the page has,
	// with no CORS checks of its own)
	sw := e.swControlled()
	if cross {
		if req.Mode == "no-cors" && !sw {
			// The page can't read it anyway: don't send it.
			return &hostReply{Status: 0, Type: "opaque"}, none, nil
		}
		if req.Mode == "same-origin" {
			return nil, nil, errors.New("TypeError: Failed to fetch (another origin, in same-origin mode)")
		}
		if req.Mode != "no-cors" {
			h.Set("Origin", page)
		}
		if req.Mode != "no-cors" && !sw && !simple && !e.preflight(u, method, h, page, creds) {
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
	mode := req.Mode
	if mode == "" || mode == "navigate" {
		mode = "cors"
	}
	policy := req.ReferrerPolicy
	if policy == "" && e.swVer != nil {
		policy = e.z.docPolicy() // (a service worker's: its script's response's)
	}
	var rd io.Reader
	if len(body) > 0 && method != http.MethodGet && method != http.MethodHead {
		rd = strings.NewReader(string(body))
	}
	r, err := e.z.fetch.Fetch(ctx, &Request{URL: u, Method: method, Header: h, Body: rd, Referrer: e.d.url, ReferrerPolicy: policy, Anonymous: !creds, Mode: mode, Redirect: req.Redirect})
	if err != nil {
		return nil, nil, errors.New("TypeError: Failed to fetch (" + err.Error() + ")")
	}
	if r.swType == "opaque" || r.swType != "" && cross {
		return e.swReply(r, req.Mode)
	}
	if cross && req.Mode == "no-cors" {
		r.Body.Close()
		return &hostReply{Status: 0, Type: "opaque"}, none, nil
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
		if s := r.Status; (s == 301 || s == 302 || s == 303 || s == 307 || s == 308) && r.Header.Get("Location") != "" {
			r.Body.Close()
			if req.Redirect == "error" {
				return nil, nil, errors.New("TypeError: Failed to fetch (a redirect, in error mode)")
			}
			return opaqueRedirect(u, r), none, nil
		}
	}
	reply := &hostReply{Status: r.Status, StatusText: http.StatusText(r.Status), URL: r.URL.String(), Type: "basic",
		Redirected: r.URL.String() != u.String()}
	if cross {
		reply.Type = "cors"
	}
	exposed := map[string]bool{}
	if cross {
		for _, k := range strings.Split(r.Header.Get("Access-Control-Expose-Headers"), ",") {
			exposed[strings.ToLower(strings.TrimSpace(k))] = true
		}
		if creds {
			delete(exposed, "*") // (with credentials, "*" is a header's name)
		}
	}
	for k, vs := range r.Header {
		lk := strings.ToLower(k)
		if lk == "set-cookie" || lk == "set-cookie2" {
			continue
		}
		if cross && !exposed["*"] && !exposed[lk] {
			switch lk {
			case "cache-control", "content-language", "content-length", "content-type", "expires", "last-modified", "pragma":
			default:
				continue
			}
		}
		for _, v := range vs {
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
	return reply, r.Body, nil
}

// preflight asks another origin whether a request that isn't simple may
// be sent (with credentials or not).
func (e *scriptEnv) preflight(u *url.URL, method string, h http.Header, page string, creds bool) bool {
	r, err := e.z.fetch.Fetch(e.ctx, &Request{URL: u, Method: http.MethodOptions, Header: preflightHeaders(method, h, page), Anonymous: true, Mode: "cors", Referrer: e.d.url, NoSW: true})
	if err != nil {
		return false
	}
	r.Body.Close()
	return preflightOK(r.Status, r.Header, method, h, page, creds)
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

// storageFor is the localStorage of u's origin: one per origin and
// directory, shared by every engine (as tabs share it).
func (z *Zero) storageFor(u *url.URL) *webStorage {
	o := z.storageKey(u)
	if o == "null" {
		return newWebStorage("") // files and the like: for the page's life
	}
	if z.storageDir == "" {
		if z.memStores == nil {
			z.memStores = map[string]*webStorage{}
		}
		if z.memStores[o] == nil {
			z.memStores[o] = newWebStorage("")
		}
		return z.memStores[o]
	}
	key := z.storageDir + "\x00" + o
	storesMu.Lock()
	defer storesMu.Unlock()
	if s, ok := stores[key]; ok {
		return s
	}
	path := ""
	if z.storageDir != "" {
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

// set keeps a value; false: past the quota.
func (s *webStorage) set(k, v string) bool {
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
	return true
}

func (s *webStorage) remove(k string) {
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
}

func (s *webStorage) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return
	}
	s.items, s.order, s.size = map[string]string{}, nil, 0
	s.saveSoon()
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
func (o *storageObject) Get(k string) sobek.Value {
	if o.e.storageNames[k] {
		return nil
	}
	if v, ok := o.s.get(k); ok {
		return o.e.vm.ToValue(v)
	}
	return nil
}

// setupStorage makes Storage and the two storages.
func (e *scriptEnv) setupStorage(g *sobek.Object) {
	vm := e.vm
	p := e.ctor("Storage", nil)
	objs := map[*sobek.Object]*webStorage{}
	this := func(c sobek.FunctionCall) *webStorage {
		if o, ok := c.This.(*sobek.Object); ok {
			if s := objs[o]; s != nil {
				return s
			}
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	p.Set("getItem", func(c sobek.FunctionCall) sobek.Value {
		if v, ok := this(c).get(c.Argument(0).String()); ok {
			return vm.ToValue(v)
		}
		return sobek.Null()
	})
	p.Set("setItem", func(c sobek.FunctionCall) sobek.Value {
		if !this(c).set(c.Argument(0).String(), c.Argument(1).String()) {
			panic(e.domErr("QuotaExceededError", "Setting the value of '"+c.Argument(0).String()+"' exceeded the quota."))
		}
		return sobek.Undefined()
	})
	p.Set("removeItem", func(c sobek.FunctionCall) sobek.Value {
		this(c).remove(c.Argument(0).String())
		return sobek.Undefined()
	})
	p.Set("clear", func(c sobek.FunctionCall) sobek.Value { this(c).clear(); return sobek.Undefined() })
	p.Set("key", func(c sobek.FunctionCall) sobek.Value {
		ks := this(c).keys()
		if i := int(c.Argument(0).ToInteger()); i >= 0 && i < len(ks) {
			return vm.ToValue(ks[i])
		}
		return sobek.Null()
	})
	p.DefineAccessorProperty("length", vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(len(this(c).keys()))
	}), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	e.storageNames = map[string]bool{"getItem": true, "setItem": true, "removeItem": true, "clear": true, "key": true,
		"length": true, "constructor": true}
	if v, err := vm.RunString(`Object.getOwnPropertyNames(Object.prototype)`); err == nil {
		var names []string
		if vm.ExportTo(v, &names) == nil {
			for _, k := range names {
				e.storageNames[k] = true
			}
		}
	}
	for name, s := range map[string]*webStorage{"localStorage": e.storage, "sessionStorage": e.session} {
		o := vm.NewDynamicObject(&storageObject{e, s})
		o.SetPrototype(p)
		objs[o] = s
		g.Set(name, o)
	}
}

func (o *storageObject) Set(k string, v sobek.Value) bool {
	return o.s.set(k, v.String())
}
func (o *storageObject) Has(k string) bool    { _, ok := o.s.get(k); return ok }
func (o *storageObject) Delete(k string) bool { o.s.remove(k); return true }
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
		e.log("net", fmt.Sprintf("%s %s (no-cors: not sent)", method, link))
	case reply.Status >= 400:
		e.log("error", fmt.Sprintf("%s %s %d %s (%d bytes, %v)", method, link, reply.Status, reply.StatusText, n, ms))
	default:
		e.log("net", fmt.Sprintf("%s %s %d (%d bytes, %v)", method, link, reply.Status, n, ms))
	}
}

// laidOut tells the page it was laid out (its ResizeObservers, paint timing).
func (e *scriptEnv) laidOut() {
	if e.onLayout == nil || e.layoutQueued {
		return
	}
	e.layoutQueued = true
	e.post(func() {
		e.layoutQueued = false
		if f := e.onLayout; f != nil {
			e.guard("a layout hook", func() error {
				_, err := f(sobek.Undefined())
				return err
			})
		}
	})
}

// popInvoke hands a click's activation of button b to the prelude,
// returning whether it acted on a popover or a command's target.
func (e *scriptEnv) popInvoke(b *dom.Node) bool { return e.popCall(e.wrap(b)) }

// dialogSubmit hands the prelude a <form method=dialog>'s submission.
func (e *scriptEnv) dialogSubmit(form, submitter *dom.Node) {
	var s sobek.Value = sobek.Null()
	if submitter != nil {
		s = e.wrap(submitter)
	}
	e.popCall(e.wrap(form), e.vm.ToValue("dialog"), s)
}

func (e *scriptEnv) popCall(args ...sobek.Value) bool {
	f := e.popHook
	if f == nil {
		return false
	}
	var acted bool
	e.guard("a popover invoker", func() error {
		r, err := f(sobek.Undefined(), args...)
		acted = err == nil && r.ToBoolean()
		return err
	})
	return acted
}

// navCall: the sobek build has no Navigation API.
func (e *scriptEnv) navCall(string, navEv) string { return "" }
