package web

// What the page shown has stored, item by item, for the devtools' Storage
// panel and trace files: cookies, localStorage and sessionStorage,
// databases, caches and service workers, its own and its frames'.

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Kinds of StoreArea.
const (
	StoreCookies  = "cookies"
	StoreLocal    = "local"
	StoreSession  = "session"
	StoreDatabase = "database" // one of a database's stores
	StoreCache    = "cache"
	StoreWorkers  = "workers"
)

const (
	storeItems = 500      // the most of an area's items listed
	storeText  = 64 << 10 // and of an item's text
	storePace  = time.Second
)

// StoreArea is one of the places a page keeps things.
type StoreArea struct {
	Key   string // which, among the page's
	Kind  string
	Of    string // the storage key it's kept under: an origin ("… in …": framed by another site)
	Name  string // a database and its store ("db / store"), or a cache
	Count int    // the items there are
	Bytes int    // about, when it's cheap to say
	Items []StoreItem
}

// StoreItem is a thing kept.
type StoreItem struct {
	Key   string // which, in its area
	Name  string
	Value string
	Size  int
	Info  [][2]string // more of it: a cookie's attributes, say
}

// siteStore is a tab's devtools' look at it.
type siteStore struct {
	mu     sync.Mutex
	areas  []StoreArea
	seq    uint64
	asked  time.Time
	asking bool
	pick   string // the area whose items are wanted
	texts  map[*packet]string
}

// storeLook has the page's thread look at what's stored, once a second at
// most (now: at once), with the items of area pick.
func (z *Zero) storeLook(pick string, now bool) {
	z = z.top()
	s := &z.store
	s.mu.Lock()
	if s.asking || !now && pick == s.pick && time.Since(s.asked) < storePace {
		s.mu.Unlock()
		return
	}
	s.asking, s.asked, s.pick = true, time.Now(), pick
	s.mu.Unlock()
	z.postQuiet(func() {
		areas := z.stored(func(a *StoreArea) bool { return a.Key == pick })
		s.mu.Lock()
		s.asking = false
		same := slices.EqualFunc(areas, s.areas, sameArea)
		if !same {
			s.areas = areas
			s.seq++
		}
		s.mu.Unlock()
		if !same {
			z.restyled() // (the panel's drawn again)
		}
	})
}

func sameArea(a, b StoreArea) bool {
	return a.Key == b.Key && a.Count == b.Count && a.Bytes == b.Bytes && slices.EqualFunc(a.Items, b.Items, func(x, y StoreItem) bool {
		return x.Key == y.Key && x.Name == y.Name && x.Value == y.Value && slices.Equal(x.Info, y.Info)
	})
}

func (z *Zero) storeSeq() uint64 {
	s := &z.top().store
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seq
}

// storeAreas is what the last look found.
func (z *Zero) storeAreas() []StoreArea {
	s := &z.top().store
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.areas
}

// storeOwner is a page whose storage is shown: the tab's, or a frame's.
type storeOwner struct {
	z   *Zero
	u   *url.URL
	key string
}

// storeOwners are z's page and its frames', each storage key once.
// (z's thread, as all that follow.)
func (z *Zero) storeOwners() []storeOwner {
	var out []storeOwner
	var walk func(z *Zero)
	walk = func(z *Zero) {
		if u := z.pageURL(); u != nil {
			if k := z.storageKey(u); k != "null" && !slices.ContainsFunc(out, func(o storeOwner) bool { return o.key == k }) {
				out = append(out, storeOwner{z, u, k})
			}
		}
		for _, f := range z.frames {
			if f != nil && f.child != nil && !f.child.sandboxed("allow-same-origin") {
				walk(f.child)
			}
		}
	}
	walk(z)
	if len(out) > 1 { // (frames come in no order: the page's own first, then by name)
		slices.SortFunc(out[1:], func(a, b storeOwner) int { return cmp.Compare(a.key, b.key) })
	}
	return out
}

// stored is all that's stored, with the items of the areas items says.
func (z *Zero) stored(items func(*StoreArea) bool) []StoreArea {
	var out []StoreArea
	add := func(a StoreArea, list func() []StoreItem) {
		a.Key = a.Kind + "|" + a.Of + "|" + a.Name
		if items(&a) {
			a.Items = list()
		}
		out = append(out, a)
	}
	for _, o := range z.storeOwners() {
		if j := o.z.jar(); j != nil {
			cs := j.seenBy(o.u, o.z.frameAncestors())
			add(StoreArea{Kind: StoreCookies, Of: o.key, Count: len(cs)}, func() []StoreItem { return cookieItems(cs) })
		}
		for _, k := range []struct {
			kind string
			s    *webStorage
		}{{StoreLocal, o.z.storageFor(o.u)}, {StoreSession, o.z.sessionFor(o.u)}} {
			k.s.mu.Lock()
			n, size := len(k.s.items), k.s.size
			k.s.mu.Unlock()
			add(StoreArea{Kind: k.kind, Of: o.key, Count: n, Bytes: size}, k.s.storeItems)
		}
		key := o.z.storageDir + "\x00" + o.key
		for _, d := range databasesOf(key) {
			add(StoreArea{Kind: StoreDatabase, Of: o.key, Name: d.name, Count: d.count}, func() []StoreItem { return z.recordItems(d.recs) })
		}
		cacheState.Lock()
		type cached struct {
			name    string
			entries []*cacheItem
		}
		var caches []cached
		if st := cacheState.stores[key]; st != nil {
			for _, n := range st.names {
				if c := st.caches[n]; c != nil {
					caches = append(caches, cached{n, slices.Clone(c.entries)})
				}
			}
		}
		cacheState.Unlock()
		for _, c := range caches {
			size := 0
			for _, e := range c.entries {
				size += len(e.body)
			}
			add(StoreArea{Kind: StoreCache, Of: o.key, Name: c.name, Count: len(c.entries), Bytes: size}, func() []StoreItem { return cacheItems(c.entries) })
		}
		if ws := workerItems(key); len(ws) > 0 {
			add(StoreArea{Kind: StoreWorkers, Of: o.key, Count: len(ws)}, func() []StoreItem { return ws })
		}
	}
	return out
}

// storeRemove takes an item out of an area, or everything ("" for all).
func (z *Zero) storeRemove(area, item string) {
	z = z.top()
	z.post(func() {
		for _, o := range z.storeOwners() {
			var s *webStorage
			switch area {
			case StoreCookies + "|" + o.key + "|":
				if j := o.z.jar(); j != nil {
					j.drop(j.seenBy(o.u, o.z.frameAncestors()), item)
				}
			case StoreLocal + "|" + o.key + "|":
				s = o.z.storageFor(o.u)
			case StoreSession + "|" + o.key + "|":
				s = o.z.sessionFor(o.u)
			}
			if s != nil && item == "" {
				s.clear(nil)
			} else if s != nil {
				s.remove(nil, item)
			}
		}
		z.storeLook(area, true)
	})
}

// seenBy are the cookies a page at u, framed by ancestors, may have:
// every path's, and those its scripts don't see.
func (j *CookieJar) seenBy(u *url.URL, ancestors []*url.URL) []jarCookie {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	host, part := canonicalHost(u.Host), documentContext(u, ancestors).partition
	now := j.now()
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []jarCookie
	for _, c := range j.cookies {
		if !c.Expires.IsZero() && !c.Expires.After(now) || c.Partition != "" && c.Partition != part ||
			c.HostOnly && c.Domain != host || !c.HostOnly && !domainMatch(host, c.Domain) {
			continue
		}
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b jarCookie) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.key(), b.key()))
	})
	return out
}

// drop forgets those of cs with key ("": all).
func (j *CookieJar) drop(cs []jarCookie, key string) {
	keys := map[string]bool{}
	for i := range cs {
		if k := cs[i].key(); key == "" || k == key {
			keys[k] = true
		}
	}
	j.forget(func(k string, _ *jarCookie) bool { return keys[k] })
}

func cookieItems(cs []jarCookie) []StoreItem {
	var out []StoreItem
	for i := range cs[:min(len(cs), storeItems)] {
		c := &cs[i]
		it := StoreItem{Key: c.key(), Name: c.Name, Value: c.Value, Size: len(c.Name) + len(c.Value)}
		info := func(k, v string) { it.Info = append(it.Info, [2]string{k, v}) }
		if c.HostOnly {
			info("Domain", c.Domain+" (this host only)")
		} else {
			info("Domain", c.Domain+" and its subdomains")
		}
		info("Path", c.Path)
		if c.Expires.IsZero() {
			info("Expires", "with the session")
		} else {
			info("Expires", c.Expires.Local().Format("2006-01-02 15:04:05"))
		}
		var flags []string
		if c.Secure {
			flags = append(flags, "Secure")
		}
		if c.HTTPOnly {
			flags = append(flags, "HttpOnly")
		}
		switch c.SameSite {
		case "strict":
			flags = append(flags, "SameSite=Strict")
		case "lax":
			flags = append(flags, "SameSite=Lax")
		case "none":
			flags = append(flags, "SameSite=None")
		case "default":
			flags = append(flags, "SameSite not given (Lax)")
		}
		if len(flags) > 0 {
			info("Flags", strings.Join(flags, ", "))
		}
		if c.Partition != "" {
			info("Partitioned", strings.TrimSuffix(c.Partition, " cross"))
		}
		out = append(out, it)
	}
	return out
}

func cutText(s string) string {
	if len(s) > storeText {
		return strings.ToValidUTF8(s[:storeText], "") + "…"
	}
	return s
}

func (s *webStorage) storeItems() []StoreItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []StoreItem
	for _, k := range s.order[:min(len(s.order), storeItems)] {
		v := s.items[k]
		out = append(out, StoreItem{Key: k, Name: k, Value: cutText(v), Size: len(k) + len(v)})
	}
	return out
}

// storedRecs is a database's store: its first records.
type storedRecs struct {
	name  string
	count int
	recs  []idbRec
}

func databasesOf(key string) []storedRecs {
	idbReg.Lock()
	defer idbUnlock()
	var out []storedRecs
	o := idbOriginFor(key)
	for _, d := range o.dbs {
		if !d.exists {
			continue
		}
		version := " (version " + strconv.FormatFloat(d.version, 'f', -1, 64) + ")"
		if len(d.stores) == 0 {
			out = append(out, storedRecs{name: d.name + version})
		}
		for _, s := range d.stores {
			out = append(out, storedRecs{d.name + " / " + s.name + version, len(s.recs), slices.Clone(s.recs[:min(len(s.recs), storeItems)])})
		}
	}
	slices.SortFunc(out, func(a, b storedRecs) int { return cmp.Compare(a.name, b.name) })
	return out
}

// recordItems are records as text: their values made again in the page
// (each once: they don't change).
func (z *Zero) recordItems(recs []idbRec) []StoreItem {
	was, now := z.store.texts, map[*packet]string{}
	var out []StoreItem
	for _, r := range recs {
		text, ok := was[r.val]
		if !ok {
			text = "(can't be shown)"
			if e := z.scriptsOn(); e != nil && r.val != nil {
				e.guard("the devtools", func() error {
					v, _, err := e.unpack(r.val)
					if err == nil {
						text = cutText(e.storedText(v))
					}
					return nil
				})
			}
		}
		now[r.val] = text
		out = append(out, StoreItem{Key: r.key, Name: idbKeyText(r.key), Value: text, Size: len(text)})
	}
	z.store.texts = now
	return out
}

// storedText is a value as JSON has it, on lines of their own, but for
// what JSON would lose: a Date is its time, and other kinds of object say
// what they are.
func (e *scriptEnv) storedText(v js.Value) string {
	var b strings.Builder
	e.writeStored(&b, v, "\n")
	return b.String()
}

func (e *scriptEnv) writeStored(b *strings.Builder, v js.Value, nl string) {
	o := v.Object()
	if o == nil || len(nl) > 40 || b.Len() > storeText {
		b.WriteString(e.inspect(v, 2, true))
		return
	}
	in := nl + "  "
	list := func(open, end string, keys []string, name func(string) string) {
		b.WriteString(open)
		for i, k := range keys {
			if i > 0 {
				b.WriteString(",")
			}
			if b.Len() > storeText {
				b.WriteString(in + "…")
				break
			}
			b.WriteString(in + name(k))
			x, _ := o.OwnData(k)
			e.writeStored(b, x, in)
		}
		if len(keys) > 0 {
			b.WriteString(nl)
		}
		b.WriteString(end)
	}
	kind := o.Class()
	if c := peek(o, "constructor").Object(); kind == "Object" && c != nil {
		if n := peek(c, "name"); n.IsString() { // (a Map, an ArrayBuffer, a File)
			kind = n.String()
		}
	}
	switch kind {
	case "Array":
		list("[", "]", o.Keys(), func(string) string { return "" })
	case "Object":
		if e.nodeOf(v) == nil && !isErrorObject(o) {
			list("{", "}", o.Keys(), func(k string) string { return strconv.Quote(k) + ": " })
			return
		}
		fallthrough
	case "Date", "RegExp", "Error":
		b.WriteString(e.inspect(v, 0, true))
	default:
		b.WriteString(kind + " {…}")
	}
}

// idbKeyText is a database's key (zscript_idb.js's enc) for people.
func idbKeyText(k string) string {
	s, _ := idbKeyPart(k)
	return s
}

func idbKeyPart(k string) (text, rest string) {
	if k == "" {
		return "", ""
	}
	switch k[0] {
	case '1', '2':
		if len(k) < 17 {
			break
		}
		n, ok := idbKeyNumber("1" + k[1:17])
		if !ok {
			break
		}
		if k[0] == '2' && !math.IsInf(n, 0) {
			return time.UnixMilli(int64(n)).UTC().Format(time.RFC3339Nano), k[17:]
		}
		return strconv.FormatFloat(n, 'g', -1, 64), k[17:]
	case '3', '4':
		in, rest, ok := strings.Cut(k[1:], "!")
		if !ok {
			break
		}
		if k[0] == '4' {
			return "bytes " + in, rest
		}
		var u []uint16
		for ; len(in) >= 4; in = in[4:] {
			c, err := strconv.ParseUint(in[:4], 16, 16)
			if err != nil {
				return k, ""
			}
			u = append(u, uint16(c))
		}
		return strconv.Quote(string(utf16.Decode(u))), rest
	case '5':
		var parts []string
		in := k[1:]
		for in != "" && in[0] != '0' {
			var p string
			p, in = idbKeyPart(in)
			parts = append(parts, p)
		}
		return "[" + strings.Join(parts, ", ") + "]", strings.TrimPrefix(in, "0")
	}
	return k, ""
}

func cacheItems(es []*cacheItem) []StoreItem {
	var out []StoreItem
	for i, e := range es[:min(len(es), storeItems)] {
		it := StoreItem{Key: strconv.Itoa(i) + " " + e.req.URL, Name: e.req.URL, Size: len(e.body)}
		ctype := ""
		it.Info = append(it.Info, [2]string{"Request", e.req.Method}, [2]string{"Answer", fmt.Sprintf("%d %s (%s)", e.resp.Status, e.resp.StatusText, e.resp.Type)})
		for _, h := range e.resp.Headers {
			if strings.EqualFold(h[0], "content-type") {
				ctype = h[1]
			}
			it.Info = append(it.Info, h)
		}
		if textType(ctype) {
			it.Value = cutText(devText(e.body[:min(len(e.body), storeText)], ctype))
		}
		out = append(out, it)
	}
	return out
}

// textType says whether a type's bodies are text.
func textType(ctype string) bool {
	return strings.HasPrefix(ctype, "text/") || strings.Contains(ctype, "json") || strings.Contains(ctype, "javascript") || strings.Contains(ctype, "xml")
}

func workerItems(key string) []StoreItem {
	swState.Lock()
	defer swState.Unlock()
	var out []StoreItem
	for _, r := range swState.regs {
		if r.key != key || r.uninstalling {
			continue
		}
		it := StoreItem{Key: r.scope.String(), Name: r.scope.String()}
		for _, v := range []struct {
			as string
			v  *swVersion
		}{{"Active", r.live}, {"Waiting", r.waiting}, {"Installing", r.installing}} {
			if v.v == nil {
				continue
			}
			state := v.v.state
			if v.v.run != nil {
				state += ", running"
			}
			if v.v.fetches {
				state += ", answers requests"
			}
			if it.Value == "" {
				it.Value = state
			}
			it.Info = append(it.Info, [2]string{v.as, v.v.scriptURL.String() + " (" + state + ")"})
		}
		out = append(out, it)
	}
	slices.SortFunc(out, func(a, b StoreItem) int { return cmp.Compare(a.Key, b.Key) })
	return out
}
