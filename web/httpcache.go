package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HTTPCache keeps responses on disk as a browser's private cache does:
// served while fresh (Cache-Control max-age, Expires, or a tenth of the
// time since Last-Modified), revalidated with ETag and Last-Modified
// once stale, never kept for no-store. It holds up to MaxBytes, the
// least recently used going first; no response bigger than an eighth
// of that is kept (Chrome's rule). It's safe for concurrent use.
type HTTPCache struct {
	dir string
	// MaxBytes is how much it keeps (0: 1 GiB).
	MaxBytes int64

	mu     sync.Mutex
	stores int
	now    func() time.Time
}

// NewHTTPCache is a cache in dir (made when needed).
func NewHTTPCache(dir string) *HTTPCache { return &HTTPCache{dir: dir, now: time.Now} }

// cacheMax is the largest response read whole before it's handed on
// (bigger ones are kept as they're read: cacheTee).
const cacheMax = 8 << 20

// limit is how much the cache keeps.
func (c *HTTPCache) limit() int64 {
	if c.MaxBytes > 0 {
		return c.MaxBytes
	}
	return 1 << 30
}

// entryMax is the biggest response it keeps.
func (c *HTTPCache) entryMax() int64 { return c.limit() / 8 }

// cacheTee is a response's body, kept as it's read: stored once it has
// all been read (not if it's more than max, or reading it failed).
type cacheTee struct {
	r     io.Reader
	buf   []byte
	max   int64
	over  bool
	store func(body []byte)
}

func (t *cacheTee) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if !t.over {
		if int64(len(t.buf)+n) > t.max {
			t.over, t.buf = true, nil
		} else {
			t.buf = append(t.buf, p[:n]...)
		}
	}
	if err == io.EOF && !t.over && t.store != nil {
		t.store(t.buf)
		t.store, t.buf = nil, nil
	} else if err != nil && err != io.EOF {
		t.over, t.buf = true, nil
	}
	return n, err
}

// cacheEntry is a kept response: its head (as JSON) and body.
type cacheEntry struct {
	URL     string // the key: the partition, then the URL (cacheKey)
	Status  int
	Header  http.Header
	Stored  time.Time // when it was fetched or last revalidated
	Request time.Time // when the request that got it was sent
	body    []byte
}

func (c *HTTPCache) file(url string) string {
	h := sha256.Sum256([]byte(url))
	k := hex.EncodeToString(h[:])
	return filepath.Join(c.dir, k[:2], k)
}

// get is the entry for url, if there's one.
func (c *HTTPCache) get(url string) *cacheEntry {
	b, err := os.ReadFile(c.file(url))
	if err != nil || len(b) < 4 {
		return nil
	}
	n := binary.BigEndian.Uint32(b)
	if int(n) > len(b)-4 {
		return nil
	}
	e := &cacheEntry{}
	if json.Unmarshal(b[4:4+n], e) != nil || e.URL != url {
		return nil
	}
	e.body = b[4+n:]
	now := c.now()
	os.Chtimes(c.file(url), now, now) // recently used
	return e
}

// put keeps an entry.
func (c *HTTPCache) put(e *cacheEntry) {
	head, err := json.Marshal(e)
	if err != nil {
		return
	}
	var buf bytes.Buffer
	binary.Write(&buf, binary.BigEndian, uint32(len(head)))
	buf.Write(head)
	buf.Write(e.body)
	p := c.file(e.URL)
	if os.MkdirAll(filepath.Dir(p), 0o700) != nil {
		return
	}
	if writeFileAtomic(p, buf.Bytes()) != nil {
		return
	}
	c.mu.Lock()
	c.stores++
	prune := c.stores%64 == 1
	c.mu.Unlock()
	if prune {
		go c.prune()
	}
}

// drop forgets url.
func (c *HTTPCache) drop(url string) { os.Remove(c.file(url)) }

// prune deletes the least recently used entries past MaxBytes.
func (c *HTTPCache) prune() {
	limit := c.limit()
	type ent struct {
		path string
		size int64
		used time.Time
	}
	var all []ent
	var total int64
	filepath.WalkDir(c.dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			all = append(all, ent{p, fi.Size(), fi.ModTime()})
			total += fi.Size()
		}
		return nil
	})
	sort.Slice(all, func(a, b int) bool { return all[a].used.Before(all[b].used) })
	for _, e := range all {
		if total <= limit {
			break
		}
		if os.Remove(e.path) == nil {
			total -= e.size
		}
	}
}

// directives are a Cache-Control header's, lower case.
func directives(h http.Header) map[string]string {
	out := map[string]string{}
	for _, v := range h.Values("Cache-Control") {
		for _, d := range strings.Split(v, ",") {
			k, val, _ := strings.Cut(strings.TrimSpace(d), "=")
			if k != "" {
				out[strings.ToLower(k)] = strings.Trim(val, `"`)
			}
		}
	}
	return out
}

// storable says whether a response may be kept.
func storable(req *http.Request, status int, h http.Header) bool {
	if req.Method != http.MethodGet || req.Header.Get("Authorization") != "" {
		return false
	}
	if status != http.StatusOK {
		return false
	}
	cc := directives(h)
	if _, ok := cc["no-store"]; ok {
		return false
	}
	for _, v := range h.Values("Vary") {
		for _, f := range strings.Split(v, ",") {
			if f = strings.TrimSpace(f); f != "" && !strings.EqualFold(f, "Accept-Encoding") {
				return false // varies on what we can't key by
			}
		}
	}
	if _, ok := cc["max-age"]; ok {
		return true
	}
	return h.Get("Expires") != "" || h.Get("ETag") != "" || h.Get("Last-Modified") != ""
}

// fresh says whether an entry may be served without asking the server.
func (e *cacheEntry) fresh(now time.Time) bool {
	cc := directives(e.Header)
	if _, ok := cc["no-cache"]; ok {
		return false
	}
	date := e.Request
	if d, err := http.ParseTime(e.Header.Get("Date")); err == nil {
		date = d
	}
	age := now.Sub(e.Stored)
	if a, err := strconv.Atoi(e.Header.Get("Age")); err == nil && a > 0 {
		age += time.Duration(a) * time.Second
	}
	var life time.Duration
	switch {
	case cc["max-age"] != "":
		s, err := strconv.Atoi(cc["max-age"])
		if err != nil {
			return false
		}
		life = time.Duration(s) * time.Second
	case e.Header.Get("Expires") != "":
		x, err := http.ParseTime(e.Header.Get("Expires"))
		if err != nil {
			return false
		}
		life = x.Sub(date)
	case e.Header.Get("Last-Modified") != "":
		// Heuristic: a tenth of how long it hadn't changed, at most a day.
		lm, err := http.ParseTime(e.Header.Get("Last-Modified"))
		if err != nil {
			return false
		}
		life = min(date.Sub(lm)/10, 24*time.Hour)
	}
	return age < life
}

// response is an entry as a Response.
func (e *cacheEntry) response(r *Response) *Response {
	r.Status, r.Header = e.Status, e.Header.Clone()
	r.ContentType, r.Charset = mediaType(e.Header.Get("Content-Type"))
	r.Body = io.NopCloser(bytes.NewReader(e.body))
	return r
}
