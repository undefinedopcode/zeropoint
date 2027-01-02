package web

// blob: URLs (URL.createObjectURL): a Blob's contents under a URL of its
// page's origin, which fetch, XHR, scripts, modules, images and workers
// can load (new Worker(URL.createObjectURL(blob)) is how bundles start
// theirs). The registry is the process's, as a worker's runtime and the
// page that made the URL are on different threads; a URL lasts until it's
// revoked or the runtime that made it is gone.

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

type blobEntry struct {
	data  []byte
	ctype string
	env   *scriptEnv    // the runtime that made it
	csp   []*cspPolicy  // its page's, which a page of it has too
	part  string        // the partition it was made in (blobPart)
	feat  *featPolicies // and its say over features
	gone  bool          // revoked: only what was under way has it
}

// blobGrace is how long a revoked URL's contents are kept, for what was
// asked for before (a worker, a script, a frame: pages revoke a URL as
// soon as they've used it, and the engine gets to the load after).
const blobGrace = 10 * time.Second

var blobURLs struct {
	sync.Mutex
	m map[string]*blobEntry
}

// newBlobURL registers data under a new blob: URL of e's origin.
func (e *scriptEnv) newBlobURL(data []byte, ctype string) string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	o := e.z.docOrigin()
	u := fmt.Sprintf("blob:%s/%x-%x-%x-%x-%x", o, id[0:4], id[4:6], id[6:8], id[8:10], id[10:])
	blobURLs.Lock()
	if blobURLs.m == nil {
		blobURLs.m = map[string]*blobEntry{}
	}
	blobURLs.m[u] = &blobEntry{data: data, ctype: ctype, env: e, part: e.blobPart(), feat: e.z.featPolicy.Load(), csp: slices.Clip(e.csp)}
	blobURLs.Unlock()
	return u
}

// blobPart is the partition e's blob: URLs are of: the top level's site, in a
// frame where it or one it's in is of another site, "" elsewhere. Scripts of
// other partitions can't use them, nor revoke them.
func (e *scriptEnv) blobPart() string {
	chain := e.z.frameAncestors()
	if own := mustParse(e.z.docOrigin()); own != nil {
		chain = append([]*url.URL{own}, chain...)
	}
	if top, cross := chainSites(chain); cross {
		return top
	}
	return ""
}

// mayUse says whether scripts of e may use b.
func (b *blobEntry) mayUse(e *scriptEnv) bool { return b.part == e.blobPart() }

// foreignBlob says whether u is a blob: URL of another partition than e's
// (e's thread: it goes by what page it has).
func (e *scriptEnv) foreignBlob(u string) bool {
	if !strings.HasPrefix(u, "blob:") {
		return false
	}
	at := mustParse(u)
	if at == nil {
		return false
	}
	b, ok := blobAt(at)
	return ok && !b.mayUse(e) && !e.isPage(at)
}

// isPage says whether e's page is u itself, which it may read again wherever
// it's shown.
func (e *scriptEnv) isPage(u *url.URL) bool {
	p := e.z.pageURL()
	return p != nil && p.Scheme == "blob" && p.Opaque == u.Opaque
}

// revokeBlobURL forgets u.
func revokeBlobURL(u string) {
	blobURLs.Lock()
	b := blobURLs.m[u]
	if b != nil {
		b.gone = true
	}
	blobURLs.Unlock()
	if b != nil {
		time.AfterFunc(blobGrace, func() {
			blobURLs.Lock()
			delete(blobURLs.m, u)
			blobURLs.Unlock()
		})
	}
}

// dropBlobURLs forgets the URLs e made (its document's gone).
func (e *scriptEnv) dropBlobURLs() {
	var mine []string
	blobURLs.Lock()
	for k, b := range blobURLs.m {
		if b.env == e {
			b.env = nil
			if !b.gone {
				mine = append(mine, k)
			}
		}
	}
	blobURLs.Unlock()
	for _, u := range mine {
		revokeBlobURL(u) // (what's being loaded from them goes on)
	}
}

// blobAt is what blob: URL u holds (its fragment aside), or did a moment
// ago (blobEntry.gone).
func blobAt(u *url.URL) (*blobEntry, bool) {
	k := *u
	k.Fragment, k.RawFragment = "", ""
	blobURLs.Lock()
	defer blobURLs.Unlock()
	b, ok := blobURLs.m[k.String()]
	return b, ok
}

// blobOrigin is the origin a blob: URL is of ("null" for an opaque one).
func blobOrigin(u *url.URL) string {
	in, err := url.Parse(u.Opaque)
	if err != nil || in.Host == "" {
		return "null"
	}
	return origin(in)
}

// fetchVia is f.Fetch, with blob: URLs answered from the registry and
// data: URLs from themselves.
func fetchVia(ctx context.Context, f Fetcher, r *Request) (*Response, error) {
	if r.URL != nil && r.URL.Scheme == "blob" {
		return blobResponse(r)
	}
	if r.URL != nil && r.URL.Scheme == "data" {
		return dataResponse(r)
	}
	return f.Fetch(ctx, r)
}

// blobResponse is a request for a blob: URL's answer: its contents, or a
// network error (it's been revoked, or never was).
func blobResponse(r *Request) (*Response, error) {
	b, ok := blobAt(r.URL)
	if !ok || r.Method != "" && r.Method != http.MethodGet {
		return nil, fmt.Errorf("%s: no such blob", r.URL)
	}
	h := http.Header{}
	h.Set("Content-Type", b.ctype)
	h.Set("Content-Length", strconv.Itoa(len(b.data)))
	_, cs := headerType(h)
	return &Response{URL: r.URL, Status: 200, ContentType: b.ctype, Charset: cs, Header: h,
		Body: io.NopCloser(bytes.NewReader(b.data))}, nil
}

// setupBlobs gives the prelude blob: URLs: blobURL(bytes, type) (an
// ArrayBuffer) and blobRevoke(url).
func (e *scriptEnv) setupBlobs(host *js.Object) {
	vm := e.vm
	host.SetOperation("blobURL", 0, func(c js.Call) js.Value {
		return vm.ToValue(e.newBlobURL(bufferBytes(c.Arg(0)), c.Arg(1).String()))
	})
	host.SetOperation("blobRevoke", 0, func(c js.Call) js.Value {
		u := c.Arg(0).String()
		blobURLs.Lock()
		b := blobURLs.m[u]
		blobURLs.Unlock()
		if b != nil && !b.gone && b.mayUse(e) && origin(mustParse(u)) == e.z.docOrigin() {
			revokeBlobURL(u)
		}
		return js.Undefined
	})
	// blobLive says whether a blob: URL can be asked for now.
	host.SetOperation("blobLive", 0, func(c js.Call) js.Value {
		u := mustParse(c.Arg(0).String())
		if u == nil {
			return js.Bool(false)
		}
		b, ok := blobAt(u)
		return js.Bool(ok && b.alive() && (b.mayUse(e) || e.isPage(u)))
	})
}

func (b *blobEntry) alive() bool {
	blobURLs.Lock()
	defer blobURLs.Unlock()
	return !b.gone
}

// mustParse is s parsed (nil if it isn't a URL).
func mustParse(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		return nil
	}
	return u
}

// bufferBytes is a copy of an ArrayBuffer's bytes (a string's, as UTF-8).
func bufferBytes(v js.Value) []byte {
	switch x := v.Export().(type) {
	case []byte:
		return append([]byte(nil), x...)
	}
	return []byte(v.String())
}
