package block

import (
	"hash/maphash"
	"net/url"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/publicsuffix"
)

// Request is something a page asks for.
type Request struct {
	URL *url.URL
	// Page is the page (or frame) asking, Top the one at the top level
	// it's in (nil: Page).
	Page, Top *url.URL
	Type      Type
}

// Verdict is what's to become of a request.
type Verdict struct {
	Block bool
	// As is what a request that's blocked is to be answered with, for a
	// page that breaks without: "js", "css", "text", "html" or "gif" (an
	// empty one of each); "" fails it.
	As string
}

// Blocker decides what pages may ask for, and what of them isn't shown.
// Its methods are called on any goroutine.
type Blocker interface {
	Check(r *Request) Verdict
	// Hide is what's to be hidden in page (in a frame of top's, or top
	// itself): nil for nothing.
	Hide(page, top *url.URL) *Hiding
}

var seed = maphash.MakeSeed()

func hash(s string) uint64 { return maphash.String(seed, s) }

// index is a set of network rules: those that are a host, by it; others
// by a word of theirs; and those with none.
type index struct {
	hosts map[uint64]uint16 // to combos
	words map[uint64][]*rule
	rest  []*rule
}

// Engine is filter lists' rules, ready to match. It doesn't change.
type Engine struct {
	combos    []opts
	block     index
	allow     index
	important bool    // there are rules that are
	pages     []*rule // the exceptions for whole pages
	hide      hideRules
	rules     int
}

// NewEngine reads filter lists.
func NewEngine(lists ...string) *Engine {
	e := &Engine{}
	for _, x := range []*index{&e.block, &e.allow} {
		x.hosts, x.words = map[uint64]uint16{}, map[uint64][]*rule{}
	}
	e.hide.init()
	combo := map[opts]uint16{}
	bad := map[string]bool{}
	for _, l := range lists {
		if strings.Contains(l, "badfilter") {
			eachRule(l, func(s string) {
				if strings.Contains(s, "badfilter") {
					allow := strings.HasPrefix(s, "@@")
					if _, key, is, _ := parseNet(strings.TrimPrefix(s, "@@")); is {
						if allow {
							key = "@@" + key
						}
						bad[key] = true
					}
				}
			})
		}
	}
	for _, l := range lists {
		eachRule(l, func(s string) {
			if i := strings.IndexByte(s, '#'); i >= 0 && i+1 < len(s) {
				if is, used := e.hide.add(s, i); is {
					if used {
						e.rules++
					}
					return
				}
			}
			if len(bad) > 0 && bad[s] {
				return
			}
			x := &e.block
			allow := strings.HasPrefix(s, "@@")
			if allow {
				s, x = s[2:], &e.allow
			}
			r, _, isBad, ok := parseNet(s)
			if !ok || isBad {
				return
			}
			e.rules++
			if whole := document | genericHide | elemHide; r.types&whole != 0 {
				if allow {
					p := r
					e.pages = append(e.pages, &p)
				}
				if r.types &^= whole; r.types == 0 {
					return // (a page itself isn't blocked)
				}
			}
			e.important = e.important || r.important && !allow
			if h := r.plainHost(); h != "" {
				c, ok := combo[r.opts]
				if !ok && len(e.combos) < 1<<16-1 {
					c = uint16(len(e.combos))
					e.combos, combo[r.opts], ok = append(e.combos, r.opts), c, true
				}
				k := hash(h)
				if was, dup := x.hosts[k]; ok && (!dup || was == c) {
					x.hosts[k] = c
					return
				}
			}
			p := r
			p.pat = strings.Clone(r.pat)
			if w := p.tokenOf(); w != "" {
				k := hash(w)
				x.words[k] = append(x.words[k], &p)
			} else {
				x.rest = append(x.rest, &p)
			}
		})
	}
	return e
}

// Rules is how many rules there are (that are used).
func (e *Engine) Rules() int { return e.rules }

func eachRule(list string, f func(s string)) {
	for list != "" {
		var s string
		s, list, _ = strings.Cut(list, "\n")
		if s = strings.TrimSpace(s); s == "" || s[0] == '!' || s[0] == '[' || strings.HasPrefix(s, "# ") {
			continue
		}
		f(s)
	}
}

// host is a host as rules' domains have it.
type host struct {
	name string
	site string   // its registrable domain (itself, if it has none)
	all  []string // it, and each domain it's in; and as entities (google.*)
}

var hostCache sync.Map // of name, to *host
var hostCount struct {
	sync.Mutex
	n int
}

func hostOf(u *url.URL) *host {
	if u == nil {
		return &host{}
	}
	name := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if h, ok := hostCache.Load(name); ok {
		return h.(*host)
	}
	h := &host{name: name, site: name}
	if s, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil {
		h.site = s
	}
	for d := name; d != ""; {
		h.all = append(h.all, d)
		_, d, _ = strings.Cut(d, ".")
	}
	if ps, _ := publicsuffix.PublicSuffix(name); ps != name && h.site != name || strings.HasSuffix(name, "."+ps) {
		for d := strings.TrimSuffix(name, "."+ps); d != "" && d != name; {
			h.all = append(h.all, d+".*")
			_, d, _ = strings.Cut(d, ".")
		}
	}
	hostCount.Lock()
	if hostCount.n++; hostCount.n > 4096 {
		hostCache.Clear()
		hostCount.n = 0
	}
	hostCount.Unlock()
	hostCache.Store(name, h)
	return h
}

// in says whether the host is one of domains, or in one.
func (h *host) in(domains []string) bool {
	for _, d := range domains {
		if slices.Contains(h.all, d) {
			return true
		}
	}
	return false
}

// asked is a request as it's matched.
type asked struct {
	u, low string
	h0, h1 int // its host in them
	host   *host
	page   *host
	third  bool
	typ    Type
	words  []uint64
}

func (a *asked) fits(o *opts) bool {
	return o.types&a.typ != 0 && (o.third == 0 || (o.third > 0) == a.third)
}

func (r *rule) matches(a *asked) bool {
	return a.fits(&r.opts) && r.onPage(a.page) && (r.to == nil || !a.host.in(r.to)) && r.matchURL(a.u, a.low, a.h0, a.h1)
}

func (r *rule) onPage(h *host) bool {
	if r.notOn != nil && h.in(r.notOn) {
		return false
	}
	return r.on == nil || h.in(r.on)
}

func newAsked(u, page *url.URL, t Type) *asked {
	a := &asked{typ: t, host: hostOf(u), page: hostOf(page)}
	x := *u
	x.Fragment, x.RawFragment, x.User = "", "", nil
	a.u = x.String()
	a.low = strings.ToLower(a.u)
	if len(a.low) != len(a.u) { // (letters whose lower case is longer)
		a.u = a.low
	}
	if i := strings.Index(a.low, "://"); i >= 0 {
		a.h0 = i + 3
		a.h1 = min(a.h0+len(x.Hostname()), len(a.low))
	}
	a.third = page != nil && a.host.site != a.page.site
	return a
}

func (a *asked) tokens() []uint64 {
	if a.words == nil {
		a.words = make([]uint64, 0, 32)
		for i := 0; i < len(a.low); {
			if !wordy(a.low[i]) {
				i++
				continue
			}
			j := i
			for j < len(a.low) && wordy(a.low[j]) {
				j++
			}
			a.words = append(a.words, hash(a.low[i:j]))
			i = j
		}
	}
	return a.words
}

// find is a rule of x that matches: one that's important, if only is.
func (e *Engine) find(x *index, a *asked, only bool) *opts {
	for d := a.host.name; d != ""; {
		if c, ok := x.hosts[hash(d)]; ok {
			if o := &e.combos[c]; (!only || o.important) && a.fits(o) {
				return o
			}
		}
		_, d, _ = strings.Cut(d, ".")
	}
	try := func(rs []*rule) *opts {
		for _, r := range rs {
			if (!only || r.important) && r.matches(a) {
				return &r.opts
			}
		}
		return nil
	}
	for _, w := range a.tokens() {
		if o := try(x.words[w]); o != nil {
			return o
		}
	}
	return try(x.rest)
}

// pageAllowed is what of page is excepted (document, genericHide…).
func (e *Engine) pageAllowed(page *url.URL) (t Type) {
	if page == nil || page.Hostname() == "" {
		return 0
	}
	a := newAsked(page, page, document|genericHide|elemHide)
	for _, r := range e.pages {
		if t&r.types != r.types && r.matches(a) {
			t |= r.types
		}
	}
	return t & (document | genericHide | elemHide)
}

// Check matches a request.
func (e *Engine) Check(r *Request) Verdict {
	if r.URL == nil || r.URL.Host == "" {
		return Verdict{}
	}
	switch r.URL.Scheme {
	case "http", "https", "ws", "wss":
	default:
		return Verdict{}
	}
	a := newAsked(r.URL, r.Page, r.Type)
	if e.important {
		if o := e.find(&e.block, a, true); o != nil {
			return Verdict{true, o.as}
		}
	}
	o := e.find(&e.block, a, false)
	if o == nil || e.find(&e.allow, a, false) != nil || e.pageAllowed(r.Page)&document != 0 {
		return Verdict{}
	}
	if r.Top != nil && r.Top != r.Page && e.pageAllowed(r.Top)&document != 0 {
		return Verdict{}
	}
	return Verdict{true, o.as}
}
