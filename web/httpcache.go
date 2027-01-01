package web

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	neturl "net/url"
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
// of that is kept (Chrome's rule). Small ones used lately are in memory
// too. It writes in the background (Flush waits for that). It's safe for
// concurrent use, and one is best shared by a browser's tabs.
type HTTPCache struct {
	dir string
	// MaxBytes is how much it keeps (0: 1 GiB).
	MaxBytes int64

	now func() time.Time

	mu     sync.Mutex
	stores int
	mem    map[string]*list.Element // of *cacheEntry, in lru (latest first)
	lru    list.List
	memory int64 // the bodies' bytes in mem

	// What's to be written, by key, in order: get looks here first.
	pending map[string]*cacheWrite
	queue   []string
	queued  int64 // the bodies' bytes in pending
	writing bool
	written sync.Cond // (L is &mu) something was

	// cleared is when origins had theirs cleared, by origin: what's from
	// before then isn't kept any more (read from its file when needed).
	cleared map[string]time.Time
}

// cacheWrite is a change to make on disk: an entry to keep (only its
// head's changed: touch), or, without one, a key to forget.
type cacheWrite struct {
	e     *cacheEntry
	touch bool
}

const (
	cacheMemory    = 32 << 20 // how much of the cache is in memory
	cacheMemoryMax = 2 << 20  // the biggest response that is
	cacheQueueMax  = 256 << 20
	// headSlack is how much an entry's head may grow on disk before all
	// of it's written again (a revalidation changes a few headers).
	headSlack = 512
)

// NewHTTPCache is a cache in dir (made when needed); "" is one in memory
// only, which holds little (cacheMemory).
func NewHTTPCache(dir string) *HTTPCache { return &HTTPCache{dir: dir, now: time.Now} }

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

// cacheEntry is a kept response: its head (as JSON) and body. It isn't
// changed once it's in the cache.
type cacheEntry struct {
	URL     string // the key: the partition, then the URL (cacheKey)
	Status  int
	Header  http.Header
	Stored  time.Time // when it was fetched or last revalidated
	Request time.Time // when the request that got it was sent
	// Vary is what the request had of the headers its Vary names.
	Vary map[string]string `json:",omitempty"`
	Wire wireHead
	body []byte
}

// suits says whether the response goes with a request of these headers
// (Vary).
func (e *cacheEntry) suits(h http.Header) bool {
	for k, v := range e.Vary {
		if strings.Join(h.Values(k), ", ") != v {
			return false
		}
	}
	return true
}

// varied is a response's cacheEntry.Vary.
func varied(req, resp http.Header) map[string]string {
	var out map[string]string
	for _, k := range varyNames(resp) {
		if !strings.EqualFold(k, "Accept-Encoding") { // (always the same)
			if out == nil {
				out = map[string]string{}
			}
			out[k] = strings.Join(req.Values(k), ", ")
		}
	}
	return out
}

func varyNames(h http.Header) (out []string) {
	for _, v := range h.Values("Vary") {
		for _, f := range strings.Split(v, ",") {
			if f = strings.TrimSpace(f); f != "" {
				out = append(out, http.CanonicalHeaderKey(f))
			}
		}
	}
	return out
}

func (c *HTTPCache) file(url string) string {
	h := sha256.Sum256([]byte(url))
	k := hex.EncodeToString(h[:])
	return filepath.Join(c.dir, k[:2], k)
}

// clearOrigin forgets what's kept of origin o, in every partition.
func (c *HTTPCache) clearOrigin(o string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readCleared()
	c.cleared[o] = c.now()
	for k := range c.mem {
		if keyOrigin(k) == o {
			c.unremember(k)
		}
	}
	if c.dir != "" {
		if b, err := json.Marshal(c.cleared); err == nil && os.MkdirAll(c.dir, 0o700) == nil {
			writeFileAtomic(c.clearedFile(), b)
		}
	}
}

func (c *HTTPCache) clearedFile() string { return c.dir + "-cleared.json" }

// readCleared has cleared be what its file says, once. c.mu is held.
func (c *HTTPCache) readCleared() {
	if c.cleared != nil {
		return
	}
	c.cleared = map[string]time.Time{}
	if c.dir != "" {
		if b, err := os.ReadFile(c.clearedFile()); err == nil {
			json.Unmarshal(b, &c.cleared)
		}
	}
}

// keyOrigin is the origin of what's kept by key (cacheKey).
func keyOrigin(key string) string {
	u, err := neturl.Parse(key[strings.LastIndexByte(key, ' ')+1:])
	if err != nil {
		return ""
	}
	return origin(u)
}

// get is the entry for url, if there's one.
func (c *HTTPCache) get(url string) *cacheEntry {
	e := c.find(url)
	if e == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readCleared(); len(c.cleared) > 0 && !e.Stored.After(c.cleared[keyOrigin(url)]) {
		return nil
	}
	return e
}

func (c *HTTPCache) find(url string) *cacheEntry {
	c.mu.Lock()
	if w := c.pending[url]; w != nil {
		c.mu.Unlock()
		return w.e
	}
	if el := c.mem[url]; el != nil {
		c.lru.MoveToFront(el)
		c.mu.Unlock()
		return el.Value.(*cacheEntry)
	}
	c.mu.Unlock()
	if c.dir == "" {
		return nil
	}
	b, err := os.ReadFile(c.file(url))
	if err != nil || len(b) < 4 {
		return nil
	}
	n := binary.BigEndian.Uint32(b)
	if int64(n) > int64(len(b)-4) {
		return nil
	}
	e := &cacheEntry{}
	if json.Unmarshal(b[4:4+n], e) != nil || e.URL != url {
		return nil
	}
	e.body = b[4+n:]
	now := c.now()
	os.Chtimes(c.file(url), now, now) // recently used
	c.mu.Lock()
	defer c.mu.Unlock()
	if w := c.pending[url]; w != nil { // (changed meanwhile)
		return w.e
	}
	c.remember(e)
	return e
}

// remember keeps e in memory, if it's small. c.mu is held.
func (c *HTTPCache) remember(e *cacheEntry) {
	c.unremember(e.URL)
	if len(e.body) > cacheMemoryMax {
		return
	}
	if c.mem == nil {
		c.mem = map[string]*list.Element{}
	}
	c.mem[e.URL] = c.lru.PushFront(e)
	c.memory += int64(len(e.body))
	for c.memory > cacheMemory {
		c.unremember(c.lru.Back().Value.(*cacheEntry).URL)
	}
}

func (c *HTTPCache) unremember(url string) {
	if el := c.mem[url]; el != nil {
		c.memory -= int64(len(el.Value.(*cacheEntry).body))
		c.lru.Remove(el)
		delete(c.mem, url)
	}
}

// put keeps an entry.
func (c *HTTPCache) put(e *cacheEntry) { c.change(e.URL, &cacheWrite{e: e}) }

// touch keeps an entry whose body is the one kept already.
func (c *HTTPCache) touch(e *cacheEntry) { c.change(e.URL, &cacheWrite{e: e, touch: true}) }

// drop forgets url.
func (c *HTTPCache) drop(url string) { c.change(url, &cacheWrite{}) }

// change makes a change: at once as get sees it, on disk soon.
func (c *HTTPCache) change(url string, w *cacheWrite) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir == "" {
		if w.e != nil {
			c.remember(w.e)
		} else {
			c.unremember(url)
		}
		return
	}
	if c.written.L == nil {
		c.written.L = &c.mu
	}
	for c.queued > cacheQueueMax { // (the disk's far behind)
		c.written.Wait()
	}
	if w.e != nil {
		c.remember(w.e)
		c.queued += int64(len(w.e.body))
	} else {
		c.unremember(url)
	}
	if old := c.pending[url]; old != nil {
		if old.e != nil {
			c.queued -= int64(len(old.e.body))
			w.touch = w.touch && old.touch
		} else {
			w.touch = false
		}
	} else {
		c.queue = append(c.queue, url)
	}
	if c.pending == nil {
		c.pending = map[string]*cacheWrite{}
	}
	c.pending[url] = w
	if !c.writing {
		c.writing = true
		go c.write()
	}
}

// write writes what's pending, until nothing is.
func (c *HTTPCache) write() {
	c.mu.Lock()
	for len(c.queue) > 0 {
		url := c.queue[0]
		c.queue = c.queue[1:]
		w := c.pending[url]
		c.mu.Unlock()
		if w.e == nil {
			os.Remove(c.file(url))
		} else if !w.touch || !c.writeHead(w.e) {
			c.writeAll(w.e)
		}
		c.mu.Lock()
		if c.pending[url] == w {
			delete(c.pending, url)
			if w.e != nil {
				c.queued -= int64(len(w.e.body))
			}
		} else {
			c.queue = append(c.queue, url) // (changed again meanwhile)
			c.pending[url].touch = false
		}
		c.written.Broadcast()
	}
	c.writing = false
	c.written.Broadcast()
	c.mu.Unlock()
}

// Flush waits until all that's kept is on disk.
func (c *HTTPCache) Flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.writing {
		c.written.Wait()
	}
}

// Clear forgets everything, and the WebAssembly compiled from it.
func (c *HTTPCache) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.writing {
		c.written.Wait()
	}
	c.mem, c.memory = nil, 0
	c.lru.Init()
	if c.dir == "" {
		return nil
	}
	// (compiled modules' files only: their directories are in use)
	pruneDir(c.wasmDir(), 0)
	return os.RemoveAll(c.dir)
}

// wasmDir is where the WebAssembly compiled from the cache's modules is.
func (c *HTTPCache) wasmDir() string { return c.dir + "-wasm" }

// writeAll writes an entry's file: its head's length, its head (padded:
// headSlack) and its body.
func (c *HTTPCache) writeAll(e *cacheEntry) {
	head, err := json.Marshal(e)
	if err != nil {
		return
	}
	head = append(head, bytes.Repeat([]byte(" "), headSlack)...)
	buf := make([]byte, 0, 4+len(head)+len(e.body))
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(head)))
	buf = append(append(buf, head...), e.body...)
	if writeFileAtomic(c.file(e.URL), buf) != nil {
		return
	}
	c.mu.Lock()
	c.stores++
	prune := c.stores%64 == 1
	c.mu.Unlock()
	if prune {
		go pruneDir(c.dir, c.limit())
	}
}

// writeHead writes only an entry's head, in its file: false if there's
// no file or no room for it. (Torn by a crash, the head isn't JSON, and
// the entry's lost.)
func (c *HTTPCache) writeHead(e *cacheEntry) bool {
	head, err := json.Marshal(e)
	if err != nil {
		return false
	}
	f, err := os.OpenFile(c.file(e.URL), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	var n [4]byte
	if _, err := io.ReadFull(f, n[:]); err != nil {
		return false
	}
	room := int64(binary.BigEndian.Uint32(n[:]))
	if fi, err := f.Stat(); err != nil || fi.Size() != 4+room+int64(len(e.body)) || int64(len(head)) > room {
		return false
	}
	head = append(head, bytes.Repeat([]byte(" "), int(room)-len(head))...)
	_, err = f.WriteAt(head, 4)
	return err == nil
}

// pruneDir deletes the files least recently used (by their times) in dir
// past limit bytes.
func pruneDir(dir string, limit int64) {
	type ent struct {
		path string
		size int64
		used time.Time
	}
	var all []ent
	var total int64
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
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

// wasmPruned are the directories of compiled modules pruned already in
// this run.
var wasmPruned sync.Map

// pruneWasm keeps the compiled modules in dir to what the cache may
// hold, once a run. (Upgrades leave modules no longer used.)
func pruneWasm(dir string, limit int64) {
	if _, done := wasmPruned.LoadOrStore(dir, true); !done {
		go pruneDir(dir, limit)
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
	cc := directives(h)
	switch status {
	case http.StatusOK, http.StatusNonAuthoritativeInfo, http.StatusMultipleChoices, http.StatusGone:
	case http.StatusPartialContent, http.StatusNotModified:
		return false
	default: // (others only if they say for how long)
		if cc["max-age"] == "" && h.Get("Expires") == "" {
			return false
		}
	}
	if _, ok := cc["no-store"]; ok {
		return false
	}
	for _, k := range varyNames(h) {
		if k == "*" || k == "Cookie" || k == "Authorization" {
			return false // varies on what we don't key by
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
	if _, ok := cc["no-cache"]; ok || strings.Contains(strings.ToLower(e.Header.Get("Pragma")), "no-cache") {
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
	r.Status, r.Header, r.wire = e.Status, e.Header.Clone(), e.Wire
	r.ContentType, r.Charset = headerType(e.Header)
	r.Body = io.NopCloser(bytes.NewReader(e.body))
	return r
}
