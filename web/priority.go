package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

// How urgent requests are: Chrome's priorities, as it puts them in the
// Priority header (RFC 9218) of HTTP/2 requests. They order those waiting
// for a turn at a host, too.
type priority uint8

const (
	prioAuto    priority = iota // by what it's for
	prioHighest                 // u=0: the page, its head's sheets, fonts in use
	prioHigh                    // u=1: scripts the parser waits for, fetches
	prioMedium                  // u=2: scripts and sheets further down the page
	prioLow                     // u=3, the header's default: async scripts, images
	prioLowest                  // u=4: prefetches, sheets for other media
)

// urgency is r's priority.
func (r *Request) urgency() priority {
	if r.prio != prioAuto {
		return r.prio
	}
	if r.Mode == "navigate" {
		return prioHighest
	}
	switch r.Dest {
	case "document", "iframe", "frame", "object", "embed", "style":
		return prioHighest
	case "font":
		if r.preload {
			return prioHigh
		}
		return prioHighest
	case "image", "video", "audio", "track":
		if r.by == "-" { // (an icon)
			return prioHigh
		}
		return prioLow
	case "worker", "sharedworker":
		return prioLowest
	}
	if r.by == "beacon" || r.Header.Get("Sec-Purpose") == "prefetch" {
		return prioLowest
	}
	return prioHigh
}

// priorityHeader is r's Priority header ("": the default's, which isn't
// sent): how urgent, and whether it's of use as it arrives.
func (r *Request) priorityHeader() string {
	u := [...]string{prioHighest: "u=0", prioHigh: "u=1", prioMedium: "u=2", prioLow: "", prioLowest: "u=4"}[r.urgency()]
	switch r.Dest {
	case "style", "script", "font":
		return u
	}
	if u == "" {
		return "i"
	}
	return u + ", i"
}

// fetchPriority is an element's fetchpriority on a request that's p
// without it.
func fetchPriority(attr string, p priority) priority {
	switch strings.ToLower(strings.TrimSpace(attr)) {
	case "high":
		if p > prioHigh {
			return prioHigh
		}
	case "low":
		if p == prioHighest {
			return prioHigh
		}
		return max(p, prioLow)
	}
	return p
}

// hostGate is a host's turns: how many requests are out, whether it
// speaks HTTP/2, and those waiting, the most urgent first.
type hostGate struct {
	busy    int
	h2      bool
	waiting []*turnWait
}

type turnWait struct {
	prio priority
	turn chan struct{} // closed when it's its turn
}

// gate is host's (f.mu held).
func (f *NetFetcher) gate(host string) *hostGate {
	if f.hosts == nil {
		f.hosts = map[string]*hostGate{}
	}
	g := f.hosts[host]
	if g == nil {
		g = &hostGate{}
		f.hosts[host] = g
	}
	return g
}

// next gives the turns that are free to those waiting (f.mu held).
func (f *NetFetcher) next(g *hostGate) {
	limit := f.PerHost
	if limit <= 0 {
		limit = h1PerHost
	}
	if g.h2 {
		limit = max(limit, h2PerHost)
	}
	for g.busy < limit && len(g.waiting) > 0 {
		g.busy++
		close(g.waiting[0].turn)
		g.waiting = g.waiting[1:]
	}
}

// slot waits for a turn at host; release gives it back.
func (f *NetFetcher) slot(ctx context.Context, host string, p priority) (release func(), err error) {
	w := &turnWait{prio: p, turn: make(chan struct{})}
	f.mu.Lock()
	g := f.gate(host)
	i := len(g.waiting)
	for i > 0 && g.waiting[i-1].prio > p {
		i--
	}
	g.waiting = slices.Insert(g.waiting, i, w)
	f.next(g)
	f.mu.Unlock()
	done := false
	release = func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !done {
			done = true
			g.busy--
			f.next(g)
		}
	}
	select {
	case <-w.turn:
		return release, nil
	case <-ctx.Done():
	}
	f.mu.Lock()
	if i := slices.Index(g.waiting, w); i >= 0 {
		g.waiting = slices.Delete(g.waiting, i, i+1)
		f.mu.Unlock()
	} else { // (its turn came as it gave up)
		f.mu.Unlock()
		release()
	}
	return nil, ctx.Err()
}

// spokeH2 notes that host answered over HTTP/2: more requests may go to
// it at once, those waiting too.
func (f *NetFetcher) spokeH2(host string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g := f.gate(host); !g.h2 {
		g.h2 = true
		f.next(g)
	}
}

// withoutPriority is req for an HTTP/1.1 connection, on which Chrome
// sends no Priority.
func withoutPriority(req *http.Request) *http.Request {
	if req.Header.Get("Priority") == "" {
		return req
	}
	r := *req
	r.Header = req.Header.Clone()
	r.Header.Del("Priority")
	return &r
}
