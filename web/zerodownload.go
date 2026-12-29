package web

import (
	"context"
	"errors"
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

	path     string
	received atomic.Int64
	cancel   context.CancelFunc
	mu       sync.Mutex
	done     bool
	err      error
}

// errDownloaded ends a navigation that became a download.
var errDownloaded = errors.New("downloaded")

// errCancelled is a cancelled download's error.
var errCancelled = errors.New("cancelled")

// Path is where it's saved.
func (d *Download) Path() string { return d.path }

// Received is how many bytes have come.
func (d *Download) Received() int64 { return d.received.Load() }

// State says whether it's over, and if it failed, why (Cancel's:
// "cancelled").
func (d *Download) State() (done bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.done, d.err
}

// Cancel stops it, and deletes what's been saved.
func (d *Download) Cancel() {
	if d.cancel != nil {
		d.cancel()
	}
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
// owning r from here; cancel stops it. It reports whether the app took it
// (else r is closed).
func (z *Zero) download(r *Response, given string, cancel context.CancelFunc) bool {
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
	d := &Download{URL: r.URL.String(), Type: r.ContentType, Size: size, cancel: cancel}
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
		defer r.Body.Close()
		part := d.path + ".part"
		f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			d.finish(err)
			return
		}
		_, err = io.Copy(f, &countReader{r.Body, &d.received})
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(part, d.path)
		}
		if err != nil {
			os.Remove(part)
			if errors.Is(err, context.Canceled) {
				err = errCancelled
			}
		}
		d.finish(err)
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
		z.download(r, name, cancel)
	}()
}

// noDownloads says whether z is in a frame sandboxed without
// allow-downloads.
func (z *Zero) noDownloads() bool {
	for ; z != nil && z.host != nil; z = z.host.parent {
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
