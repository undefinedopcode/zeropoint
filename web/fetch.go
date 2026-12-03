package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Fetcher gets what pages are made of: the pages, their stylesheets,
// pictures and scripts. NetFetcher gets http, https and file URLs; an app
// may wrap it to serve its own (files copied from a server, say), or to
// refuse some.
type Fetcher interface {
	Fetch(ctx context.Context, r *Request) (*Response, error)
}

// FetcherFunc is a function as a Fetcher.
type FetcherFunc func(ctx context.Context, r *Request) (*Response, error)

func (f FetcherFunc) Fetch(ctx context.Context, r *Request) (*Response, error) { return f(ctx, r) }

// Request is something to fetch.
type Request struct {
	URL    *url.URL
	Method string // "" is GET
	Header http.Header
	Body   io.Reader
	// Referrer is the page asking for it, if any.
	Referrer *url.URL
}

// Response is what a fetch got. Close its Body.
type Response struct {
	URL         *url.URL // where it came from, after redirects
	Status      int      // HTTP status; 200 for a file
	ContentType string   // the media type, without parameters
	Charset     string   // the content type's charset, if it gave one
	Header      http.Header
	Body        io.ReadCloser
}

// MaxBody is the most of a response engines read.
const MaxBody = 32 << 20

// NetFetcher fetches http, https and file URLs.
type NetFetcher struct {
	Client    *http.Client // nil: one with a 30s timeout
	UserAgent string       // "" is DefaultUserAgent
}

// DefaultUserAgent is what NetFetcher says it is.
const DefaultUserAgent = "Mozilla/5.0 (X11; Linux x86_64) zeropoint-web/0"

var defaultClient = &http.Client{Timeout: 30 * time.Second}

// Fetch gets r.URL.
func (f *NetFetcher) Fetch(ctx context.Context, r *Request) (*Response, error) {
	switch r.URL.Scheme {
	case "file":
		return fetchFile(r.URL)
	case "http", "https":
	default:
		return nil, fmt.Errorf("can't fetch %s: URLs", r.URL.Scheme)
	}
	method := r.Method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, r.URL.String(), r.Body)
	if err != nil {
		return nil, err
	}
	for k, v := range r.Header {
		req.Header[k] = v
	}
	if req.Header.Get("User-Agent") == "" {
		ua := f.UserAgent
		if ua == "" {
			ua = DefaultUserAgent
		}
		req.Header.Set("User-Agent", ua)
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	}
	if r.Referrer != nil && r.Referrer.Scheme == r.URL.Scheme {
		req.Header.Set("Referer", r.Referrer.String())
	}
	c := f.Client
	if c == nil {
		c = defaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	out := &Response{URL: resp.Request.URL, Status: resp.StatusCode, Header: resp.Header, Body: resp.Body}
	out.ContentType, out.Charset = mediaType(resp.Header.Get("Content-Type"))
	return out, nil
}

func fetchFile(u *url.URL) (*Response, error) {
	p := u.Path
	if p == "" {
		p = u.Opaque
	}
	p = filepath.FromSlash(p)
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		idx := filepath.Join(p, "index.html")
		if _, err := os.Stat(idx); err != nil {
			return nil, errors.New("a folder")
		}
		p = idx
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	ct := mime.TypeByExtension(filepath.Ext(p))
	if ct == "" {
		ct = "application/octet-stream"
	}
	out := &Response{URL: u, Status: http.StatusOK, Header: http.Header{}, Body: f}
	out.ContentType, out.Charset = mediaType(ct)
	return out, nil
}

// mediaType splits a Content-Type into its media type and charset.
func mediaType(ct string) (string, string) {
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0])), ""
	}
	return mt, strings.ToLower(params["charset"])
}

// ParseLocation is what a user typed as an address: a URL, or a path
// (relative to the working directory) as a file URL; a bare host gets
// https.
func ParseLocation(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("no address")
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "~/") {
		return fileURL(s)
	}
	if u, err := url.Parse(s); err == nil && u.Scheme != "" && (u.Host != "" || u.Scheme == "file" || u.Opaque != "") {
		return u, nil
	}
	if _, err := os.Stat(s); err == nil {
		return fileURL(s)
	}
	return url.Parse("https://" + s)
}

func fileURL(p string) (*url.URL, error) {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		p = filepath.Join(home, p[2:])
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return nil, err
	}
	return &url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}, nil
}
