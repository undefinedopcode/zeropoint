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
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
)

// A Download is a file a page downloads: a link with a download
// attribute, a response its server says to save (Content-Disposition:
// attachment), or one of a type the engine doesn't show (an archive, a
// PDF). The engine asks the app where to save it (ZeroOptions.Download)
// and writes it there; its methods may be called from any goroutine.
type Download struct {
	URL  string
	Name string // the file's name, as the page or server suggests it (safe to use as one)
	Type string // its media type, if known
	Size int64  // its length in bytes; -1 if not known

	// Keep says to keep what's come of one that breaks off, for Resume
	// (the app's to set, when it's asked where to save it).
	Keep bool

	path     string
	received atomic.Int64
	fetch    Fetcher
	req      *Request // what it was asked for with (nil: it can't be again)
	mu       sync.Mutex
	cancel   context.CancelFunc
	check    string // what says it's still the same file (If-Range)
	pausing  bool
	done     bool
	err      error
}

// errDownloaded ends a navigation that became a download.
var errDownloaded = errors.New("downloaded")

// errCancelled is a cancelled download's error.
var errCancelled = errors.New("cancelled")

// ErrPaused is a paused download's error.
var ErrPaused = errors.New("paused")

// Path is where it's saved.
func (d *Download) Path() string { return d.path }

// Received is how many bytes have come.
func (d *Download) Received() int64 { return d.received.Load() }

// State says whether it's over, and if it failed, why (Cancel's:
// "cancelled"; Pause's: ErrPaused).
func (d *Download) State() (done bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.done, d.err
}

// Cancel stops it, and deletes what's been saved.
func (d *Download) Cancel() {
	d.mu.Lock()
	d.pausing = false
	if d.done && d.err != nil && d.err != errCancelled && d.path != "" { // (one paused, or that broke off)
		d.err = errCancelled
		os.Remove(d.path + ".part")
	}
	cancel := d.cancel
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Pause stops it, keeping what's come, for Resume to go on from. One that
// can't be asked for again (a form's answer) goes on, and it says false.
func (d *Download) Pause() bool {
	d.mu.Lock()
	ok := !d.done && d.req != nil
	d.pausing = d.pausing || ok
	cancel := d.cancel
	d.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

// CanResume says whether it's stopped short (paused, or it broke off) and
// Resume may finish it.
func (d *Download) CanResume() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.resumable()
}

func (d *Download) resumable() bool {
	return d.done && d.req != nil && d.err != nil && d.err != errCancelled && (d.Keep || d.err == ErrPaused)
}

// Resume goes on with one that CanResume: from where it stopped, if the
// server sends the rest of the same file; else from the start.
func (d *Download) Resume() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.resumable() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.done, d.err, d.pausing, d.cancel = false, nil, false, cancel
	go d.again(ctx, d.check)
}

// A StoppedDownload is what's needed to go on with a download another time.
type StoppedDownload struct {
	URL, Name, Type, Path string
	Size                  int64
	Referrer              string `json:",omitempty"`
	Check                 string `json:",omitempty"`
}

// Stopped is what to keep of a download that CanResume, for
// ReopenDownload once the app's started again.
func (d *Download) Stopped() (s StoppedDownload, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.resumable() {
		return s, false
	}
	s = StoppedDownload{URL: d.req.URL.String(), Name: d.Name, Type: d.Type, Path: d.path, Size: d.Size, Check: d.check}
	if u := referrerFor(d.req.Referrer, d.req.URL, d.req.ReferrerPolicy); u != "" {
		s.Referrer = u
	}
	return s, true
}

// ReopenDownload is a stopped download as it was, paused; f is what fetches
// the rest. It's nil if what had come of it is gone.
func ReopenDownload(f Fetcher, s StoppedDownload) *Download {
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || s.Path == "" {
		return nil
	}
	st, err := os.Stat(s.Path + ".part")
	if err != nil {
		return nil
	}
	d := &Download{URL: s.URL, Name: s.Name, Type: s.Type, Size: s.Size, Keep: true, path: s.Path, check: s.Check, fetch: f, done: true, err: ErrPaused}
	d.req = &Request{URL: u, Dest: "document", Mode: "navigate", User: true}
	if r, err := url.Parse(s.Referrer); err == nil && s.Referrer != "" {
		d.req.Referrer = r
	}
	d.received.Store(st.Size())
	return d
}

func (d *Download) again(ctx context.Context, check string) {
	var at int64
	if st, err := os.Stat(d.path + ".part"); err == nil && check != "" {
		at = st.Size()
	}
	d.received.Store(at)
	req := &Request{URL: d.req.URL, Referrer: d.req.Referrer, ReferrerPolicy: d.req.ReferrerPolicy, Dest: d.req.Dest, Mode: d.req.Mode, User: d.req.User}
	if at > 0 {
		req.Header = http.Header{"Range": {fmt.Sprintf("bytes=%d-", at)}, "If-Range": {check}}
	}
	r, err := fetchVia(ctx, d.fetch, req)
	if err != nil {
		d.finish(d.stopped(err))
		return
	}
	switch {
	case r.Status == http.StatusPartialContent && at > 0 && strings.HasPrefix(r.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", at)):
	case r.Status == http.StatusOK:
		at = 0
		d.received.Store(0)
		d.mu.Lock()
		d.check = resumeCheck(r)
		d.mu.Unlock()
	default:
		r.Body.Close()
		d.finish(fmt.Errorf("the server said %d", r.Status))
		return
	}
	d.save(r.Body, at)
}

// resumeCheck is what tells r's file from another that's come to be in its
// place ("": nothing does, or its bytes aren't as they were sent).
func resumeCheck(r *Response) string {
	if r.wire.Coding != "" || r.Header.Get("Content-Encoding") != "" {
		return ""
	}
	if et := r.Header.Get("ETag"); et != "" && !strings.HasPrefix(et, "W/") {
		return et
	}
	return r.Header.Get("Last-Modified")
}

// stopped is what it's over with, for err: its own if it was stopped.
func (d *Download) stopped(err error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case d.pausing:
		return ErrPaused
	case errors.Is(err, context.Canceled):
		return errCancelled
	}
	return err
}

// save writes what's left of it, from byte at.
func (d *Download) save(body io.ReadCloser, at int64) {
	defer body.Close()
	part := d.path + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		d.finish(err)
		return
	}
	if err = f.Truncate(at); err == nil {
		_, err = f.Seek(at, io.SeekStart)
	}
	if err == nil {
		_, err = io.Copy(f, &countReader{body, &d.received})
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(part, d.path)
	}
	if err != nil {
		err = d.stopped(err)
		if err == errCancelled || err != ErrPaused && !(d.Keep && d.req != nil) {
			os.Remove(part)
		}
	}
	d.finish(err)
}

func (d *Download) finish(err error) {
	d.mu.Lock()
	d.done, d.err = true, err
	d.mu.Unlock()
}

// fileName is a safe file name for a download: the server's
// Content-Disposition filename, else the page's (a download attribute),
// else the URL's last part, else "download".
func fileName(h http.Header, given string, u *url.URL, ctype string) string {
	name := ""
	if cd := h.Get("Content-Disposition"); cd != "" {
		if _, ps, err := mime.ParseMediaType(cd); err == nil {
			name = ps["filename"] // (mime decodes filename*)
		}
	}
	if name == "" {
		name = given
	}
	if name == "" && u != nil && u.Scheme != "data" && u.Scheme != "blob" {
		name = path.Base(u.Path)
		if un, err := url.PathUnescape(name); err == nil {
			name = un
		}
	}
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.TrimLeft(name, ".")
	if name == "" || name == "_" {
		name = "download"
	}
	if !strings.Contains(name, ".") && ctype != "" {
		if ext, ok := commonExt[ctype]; ok {
			name += ext
		} else if exts, _ := mime.ExtensionsByType(ctype); len(exts) > 0 {
			name += exts[0]
		}
	}
	if len(name) > 200 {
		ext := path.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = name[:200-len(ext)] + ext
	}
	return name
}

// commonExt are the extensions files of common types are given, where
// mime's first (alphabetical) isn't the usual one.
var commonExt = map[string]string{
	"text/plain": ".txt", "text/html": ".html", "text/csv": ".csv", "application/json": ".json",
	"image/jpeg": ".jpg", "application/octet-stream": ".bin", "application/xml": ".xml",
	"text/xml": ".xml", "audio/mpeg": ".mp3", "video/mp4": ".mp4", "application/zip": ".zip",
	"application/pdf": ".pdf", "image/svg+xml": ".svg", "text/javascript": ".js",
}

// downloadable says a navigation's response is to be saved, not shown:
// its server says so, or the engine can't show its type.
func downloadable(r *Response) bool {
	if cd := r.Header.Get("Content-Disposition"); cd != "" {
		if t, _, err := mime.ParseMediaType(cd); err == nil && t == "attachment" {
			return true
		}
	}
	ct := r.ContentType
	switch {
	case ct == "", isPDF(ct), strings.Contains(ct, "html"), xmlType(ct), strings.HasPrefix(ct, "text/"),
		strings.HasPrefix(ct, "image/"), strings.Contains(ct, "json"):
		return false
	}
	return true
}

// download saves r's body (to where the app says), in the background,
// owning r from here; req is what it answers, and cancel stops it. It reports whether the app took it
// (else r is closed).
func (z *Zero) download(r *Response, req *Request, given string, cancel context.CancelFunc) bool {
	if z.downloadFn == nil {
		r.Body.Close()
		cancel()
		return false
	}
	size := int64(-1)
	if r.Header != nil {
		if n, err := parseLength(r.Header.Get("Content-Length")); err == nil {
			size = n
		}
	}
	d := &Download{URL: r.URL.String(), Type: r.ContentType, Size: size, cancel: cancel, fetch: z.fetch, check: resumeCheck(r)}
	if req != nil && req.Body == nil && (req.Method == "" || req.Method == http.MethodGet) && (req.URL.Scheme == "http" || req.URL.Scheme == "https") {
		d.req = req
	}
	d.Name = fileName(r.Header, given, r.URL, r.ContentType)
	d.path = z.downloadFn(d)
	if d.path == "" {
		r.Body.Close()
		cancel()
		d.finish(errCancelled)
		return true
	}
	go func() {
		defer cancel()
		d.save(r.Body, 0)
	}()
	return true
}

func parseLength(s string) (int64, error) {
	var n int64
	if s == "" {
		return 0, errors.New("no length")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("bad length")
		}
		n = n*10 + int64(c-'0')
	}
	return n, nil
}

// countReader counts what's read through it.
type countReader struct {
	r io.Reader
	n *atomic.Int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// downloadLink starts downloading link (a link with a download
// attribute, name its value), apart from any navigation.
func (z *Zero) downloadLink(u *url.URL, name string) {
	ctx, cancel := context.WithCancel(context.Background())
	req := &Request{URL: u, Referrer: z.refURL(), Dest: "document", Mode: "navigate", User: true}
	go func() {
		r, err := fetchVia(ctx, z.fetch, req)
		if err != nil {
			cancel()
			return
		}
		if r.Status >= 400 {
			r.Body.Close()
			cancel()
			return
		}
		if r.URL == nil {
			r.URL = u
		}
		z.download(r, req, name, cancel)
	}()
}

// noDownloads says whether z is in a frame sandboxed without
// allow-downloads.
func (z *Zero) noDownloads() bool {
	for ; z != nil; z = z.parentEngine() {
		if z.sandboxed("allow-downloads") {
			return true
		}
	}
	return false
}

// linkDownload is a link's download attribute (whether it has one, and
// its value), if the link last found is to link.
func (z *Zero) linkDownload(link string) (string, bool) {
	n := z.linkEl
	if n == nil || !n.HasAttr("download") || z.resolve(linkHref(n)) != link {
		return "", false
	}
	return n.Attr("download"), true
}
