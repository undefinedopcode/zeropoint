package web

// Trace files: what a tab's devtools know of a page that misbehaves, in
// one zip to look into later or elsewhere: the console, the requests (as
// a HAR, which other browsers' devtools open too), the page as it is,
// and what it was run by.

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// TraceOptions are what a trace file is to have.
type TraceOptions struct {
	// Secrets leaves in what lets others be the user: cookies,
	// authorization headers, and fields named like passwords or tokens.
	// They're removed otherwise, but what answers and the page's own
	// scripts say is kept as it is: a page signed in to is the user's.
	Secrets bool
	// Picture, if set, is what the page looks like.
	Picture image.Image
	// App is the app's name and version.
	App string
}

// traceAbout is trace.json.
type traceAbout struct {
	Format      int       `json:"format"`
	Saved       time.Time `json:"saved"`
	App         string    `json:"app,omitempty"`
	Engine      string    `json:"engine"`
	UserAgent   string    `json:"userAgent,omitempty"`
	OS          string    `json:"os"`
	URL         string    `json:"url"`
	Title       string    `json:"title"`
	Width       float32   `json:"width"`
	Height      float32   `json:"height"`
	Scale       float32   `json:"scale"`
	Dark        bool      `json:"dark"`
	Scripts     bool      `json:"scripts"`
	Requests    int       `json:"requests"`
	Failed      int       `json:"failed"`
	Blocked     int       `json:"blocked"`
	Errors      int       `json:"errors"`
	SecretsKept bool      `json:"secretsKept"`
}

const traceReadme = `A trace of a web page, saved by zeropoint's developer tools.

trace.json     what it was run by, and what's here in numbers
console.txt    the console's lines
console.jsonl  the same, a JSON object each
network.har    the requests (HAR 1.2: other browsers' developer tools open it)
performance.json  what it spent its time on, if that was recorded (Chrome's
               devtools and ui.perfetto.dev open it)
storage.json   what it has stored (names and sizes; the values only in a trace
               saved with secrets)
css.json       the page's CSS that the engine didn't take
page.html      the page as it was, each element with its box and styles (data-zp)
page.png       what it looked like, if it was pictured

Cookies, authorization headers, and fields named like passwords or tokens are
removed unless trace.json says secretsKept. What the servers answered is not
gone through: a page you were signed in to can have private things in it.
`

// SaveTrace writes a trace file of the tab: z's page, its console and its
// requests. It waits for the page's scripts to be done with what they're
// doing (a few seconds at most: the page is left out then), so it's not
// to be called on the UI thread of a threaded view.
func (z *Zero) SaveTrace(w io.Writer, o TraceOptions) error {
	about := traceAbout{Format: 1, Saved: time.Now(), App: o.App, Engine: "zeropoint " + Version, OS: runtime.GOOS + "/" + runtime.GOARCH, SecretsKept: o.Secrets}
	if nf := z.netFetcher(); nf != nil {
		about.UserAgent = nf.userAgent()
	}
	type page struct {
		html  string
		about traceAbout
		css   []style.RefusedDecl
	}
	got := make(chan page, 1)
	z.postQuiet(func() {
		p := page{about: about}
		a := &p.about
		a.Width, a.Height, a.Scale, a.Scripts, a.Dark = z.laid.w, z.laid.h, float32(z.pixelRatio()), z.scripts, z.prefDark.Load()
		if u := z.pageURL(); u != nil {
			a.URL = u.String()
		}
		d := z.cur
		if z.js != nil && !z.js.closed {
			d = z.js.d // (one not laid out yet, too)
		}
		if d == nil {
			z.mu.Lock()
			d = z.doc // (never shown)
			z.mu.Unlock()
		}
		if d != nil {
			a.Title = d.title
			if d.styler != nil {
				p.css = d.styler.Refused()
			}
			if d.dom != nil && d.dom.Root != nil {
				p.html = z.snapshotHTML(d, o.Secrets)
			}
		}
		got <- p
	})
	var html string
	var css []style.RefusedDecl
	select {
	case p := <-got:
		about, html, css = p.about, p.html, p.css
	case <-time.After(5 * time.Second):
		about.Title = "(the page was busy)"
	}

	reqs, lines := z.Requests(), z.ConsoleSince(0)
	about.Requests = len(reqs)
	for i := range reqs {
		switch e := &reqs[i]; {
		case e.Blocked:
			about.Blocked++
		case e.Failed():
			about.Failed++
		}
	}
	clean := func(s string) string { return s }
	if !o.Secrets {
		clean = cleanText
		about.URL = cleanURL(about.URL)
	}
	var text, jsonl bytes.Buffer
	enc := json.NewEncoder(&jsonl)
	enc.SetEscapeHTML(false)
	for _, l := range lines {
		if l.Level == "error" {
			about.Errors++
		}
		l.Text, l.Source, l.SourceURL, l.Frame = clean(l.Text), clean(l.Source), clean(l.SourceURL), clean(l.Frame)
		fmt.Fprintf(&text, "%s %-7s %s", l.Time.Format("15:04:05.000"), l.Level, l.Text)
		if at := cmp.Or(l.SourceURL, l.Source); at != "" {
			fmt.Fprintf(&text, "  (%s)", at)
		}
		if l.Frame != "" {
			fmt.Fprintf(&text, "  [in %s]", l.Frame)
		}
		text.WriteByte('\n')
		enc.Encode(map[string]any{"time": l.Time, "level": l.Level, "text": l.Text, "source": l.SourceURL, "frame": l.Frame})
	}
	har, err := harJSON(reqs, about, o.Secrets)
	if err != nil {
		return err
	}
	var refused []byte
	if len(css) > 0 {
		for i := range css {
			css[i].Decl = clean(css[i].Decl)
			for j, s := range css[i].Where {
				css[i].Where[j] = clean(s)
			}
		}
		if refused, err = json.MarshalIndent(css, "", " "); err != nil {
			return err
		}
	}
	head, err := json.MarshalIndent(about, "", "  ")
	if err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	add := func(name string, data []byte) {
		if err != nil || len(data) == 0 {
			return
		}
		var f io.Writer
		if f, err = zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: about.Saved}); err == nil {
			_, err = f.Write(data)
		}
	}
	add("README.txt", []byte(traceReadme))
	add("trace.json", head)
	add("console.txt", text.Bytes())
	add("console.jsonl", jsonl.Bytes())
	add("network.har", har)
	add("css.json", refused)
	if r := z.LastRecording(); r != nil && err == nil {
		var b []byte
		if b, err = json.Marshal(r.cleaned(clean)); err == nil {
			add("performance.json", b)
		}
	}
	add("storage.json", z.storageJSON(o.Secrets))
	add("page.html", []byte(html))
	if o.Picture != nil {
		var b bytes.Buffer
		if e := png.Encode(&b, o.Picture); e == nil {
			add("page.png", b.Bytes())
		}
	}
	if err != nil {
		return err
	}
	return zw.Close()
}

var textURL = regexp.MustCompile(`https?://[^\s"'<>()]+`)

// cleanText is a console line with the secrets of the URLs in it removed.
func cleanText(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	return textURL.ReplaceAllStringFunc(s, cleanURL)
}

type harNV struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type harContent struct {
	Size     int64  `json:"size"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text,omitempty"`
	Encoding string `json:"encoding,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

// HAR writes the requests as a HAR file; secrets: with what
// TraceOptions.Secrets says.
func (z *Zero) HAR(w io.Writer, secrets bool) error {
	about := traceAbout{Engine: "zeropoint " + Version}
	b, err := harJSON(z.Requests(), about, secrets)
	if err == nil {
		_, err = w.Write(b)
	}
	return err
}

func harJSON(reqs []NetEntry, about traceAbout, secrets bool) ([]byte, error) {
	link := func(s string) string {
		if secrets {
			return s
		}
		return cleanURL(s)
	}
	headers := func(h http.Header) []harNV {
		out := []harNV{}
		keys := make([]string, 0, len(h))
		for k := range h {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			for _, v := range h[k] {
				switch {
				case secrets:
				case secretHeader(k):
					v = hiddenValue
				default:
					v = cleanText(v) // (Referer, Location)
				}
				out = append(out, harNV{k, v})
			}
		}
		return out
	}
	stamp := func(t time.Time) string { return t.Format("2006-01-02T15:04:05.000Z07:00") }
	pages, seen := []any{}, map[int]bool{}
	entries := []any{}
	for i := range reqs {
		e := &reqs[i]
		ref := fmt.Sprintf("page_%d", e.Page)
		if !seen[e.Page] {
			seen[e.Page] = true
			pages = append(pages, map[string]any{"id": ref, "title": link(e.URL), "startedDateTime": stamp(e.Start), "pageTimings": map[string]any{}})
		}
		query := []harNV{}
		if u, err := url.Parse(e.URL); err == nil {
			for _, p := range strings.Split(u.RawQuery, "&") {
				if p == "" {
					continue
				}
				k, v, _ := strings.Cut(p, "=")
				if !secrets && v != "" && secretField(k) {
					v = hiddenValue
				} else if d, err := url.QueryUnescape(v); err == nil {
					v = d
				}
				if d, err := url.QueryUnescape(k); err == nil {
					k = d
				}
				query = append(query, harNV{k, v})
			}
		}
		proto := cmp.Or(e.Proto, "HTTP/1.1")
		req := map[string]any{"method": e.Method, "url": link(e.URL), "httpVersion": proto, "headers": headers(e.RequestHeader), "cookies": []any{},
			"queryString": query, "headersSize": -1, "bodySize": len(e.Sent)}
		if len(e.Sent) > 0 {
			ct := e.RequestHeader.Get("Content-Type")
			req["postData"] = map[string]any{"mimeType": ct, "text": sentText(e.Sent, ct, secrets)}
		}
		content := harContent{Size: e.Size, MimeType: e.ContentType}
		if e.Kept && len(e.Body) > 0 {
			if utf8.Valid(e.Body) {
				content.Text = string(e.Body)
			} else {
				content.Text, content.Encoding = base64.StdEncoding.EncodeToString(e.Body), "base64"
			}
			if e.Cut {
				content.Comment = "only its start"
			}
		}
		to := ""
		if e.Status >= 300 && e.Status < 400 {
			to = link(e.Header.Get("Location"))
		}
		x := map[string]any{"pageref": ref, "startedDateTime": stamp(e.Start), "request": req,
			"response": map[string]any{"status": e.Status, "statusText": http.StatusText(e.Status), "httpVersion": proto, "headers": headers(e.Header),
				"cookies": []any{}, "content": content, "redirectURL": to, "headersSize": -1, "bodySize": e.Wire},
			"cache": map[string]any{}, "_resourceType": e.Type}
		x["timings"], x["time"] = harTimings(e)
		for k, v := range map[string]string{"_error": e.Err, "_frame": link(e.Frame), "_mode": e.Mode} {
			if v != "" {
				x[k] = v
			}
		}
		if e.Cached {
			x["_fromCache"] = "disk"
		}
		if e.Worker {
			x["_fromServiceWorker"] = true
		}
		if e.Blocked {
			x["_blocked"] = true
		}
		if e.End.IsZero() {
			x["_unfinished"] = true
		}
		if len(e.Redirects) > 0 {
			var hops []any
			for _, h := range e.Redirects {
				hops = append(hops, map[string]any{"url": link(h.URL), "status": h.Status, "headers": headers(h.Header)})
			}
			x["_redirects"] = hops
		}
		if len(e.Messages) > 0 {
			var ms []any
			for _, m := range e.Messages {
				dir, op, data := "receive", 1, string(m.Data)
				if m.Out {
					dir = "send"
				}
				if m.Binary {
					op, data = 2, base64.StdEncoding.EncodeToString(m.Data)
				}
				ms = append(ms, map[string]any{"type": dir, "time": float64(m.Time.UnixMicro()) / 1e6, "opcode": op, "data": data, "_size": m.Size})
			}
			x["_webSocketMessages"] = ms
		}
		entries = append(entries, x)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	err := enc.Encode(map[string]any{"log": map[string]any{"version": "1.2", "creator": map[string]any{"name": "zeropoint", "version": strings.TrimPrefix(about.Engine, "zeropoint ")},
		"pages": pages, "entries": entries}})
	return b.Bytes(), err
}

// harTimings are a request's parts, in milliseconds (-1: it had none).
func harTimings(e *NetEntry) (map[string]any, float64) {
	ms := func(a, b time.Time) float64 {
		if a.IsZero() || b.IsZero() || b.Before(a) {
			return -1
		}
		return float64(b.Sub(a).Microseconds()) / 1000
	}
	first := func(ts ...time.Time) time.Time {
		for _, t := range ts {
			if !t.IsZero() {
				return t
			}
		}
		return time.Time{}
	}
	up := func(v float64) float64 { return max(0, v) }
	end := e.End
	sent := first(e.Connected, e.Wrote, e.Start)
	return map[string]any{"blocked": ms(e.Start, first(e.DNS, e.Connect, e.Connected, e.Wrote)), "dns": ms(e.DNS, first(e.Connect, e.Connected)),
		"connect": ms(e.Connect, e.Connected), "ssl": ms(e.TLS, e.Connected), "send": up(ms(sent, e.Wrote)),
		"wait": up(ms(first(e.Wrote, e.Start), first(e.Head, end))), "receive": up(ms(e.Head, end))}, up(ms(e.Start, end))
}

var jsonSecret = regexp.MustCompile(`"([^"\\]{1,64})"(\s*:\s*)("(?:[^"\\]|\\.)*"|[0-9.]+)`)

// sentText is a request's body, with the fields named like secrets
// removed unless they're to be kept.
func sentText(b []byte, ctype string, secrets bool) string {
	if !utf8.Valid(b) {
		return "base64:" + base64.StdEncoding.EncodeToString(b)
	}
	s := string(b)
	if secrets {
		return s
	}
	switch ctype = strings.ToLower(ctype); {
	case strings.Contains(ctype, "x-www-form-urlencoded"):
		parts := strings.Split(s, "&")
		for i, p := range parts {
			if k, _, ok := strings.Cut(p, "="); ok && secretField(k) {
				parts[i] = k + "=" + hiddenValue
			}
		}
		return strings.Join(parts, "&")
	case strings.Contains(ctype, "multipart/form-data"):
		return "[a form, removed: it can have secrets]"
	}
	return jsonSecret.ReplaceAllStringFunc(s, func(m string) string {
		p := jsonSecret.FindStringSubmatch(m)
		if secretField(p[1]) {
			return `"` + p[1] + `"` + p[2] + `"` + hiddenValue + `"`
		}
		return m
	})
}
