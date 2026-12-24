package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"
)

// preloadKey is what a preload answers: a request for the same thing, to
// be used the same way.
type preloadKey struct {
	url, dest  string
	cors, anon bool
}

// preloaded is something asked for before it was needed (<link
// rel=preload>).
type preloaded struct {
	done chan struct{}
	resp Response // (its body read)
	body []byte
	err  error
	// integrity is what it was held to.
	integrity string
}

// preloads are a page's, each till something uses it.
type preloads struct {
	mu sync.Mutex
	m  map[preloadKey]*preloaded
}

func (p *preloads) clear() {
	p.mu.Lock()
	p.m = nil
	p.mu.Unlock()
}

// preloadKeyOf is the key of a request: by its URL, what it's for and
// its CORS mode.
func preloadKeyOf(r *Request) preloadKey {
	u := *r.URL
	u.Fragment, u.RawFragment = "", ""
	k := preloadKey{url: u.String(), dest: r.Dest, cors: r.Mode == "cors"}
	if k.dest == "empty" {
		k.dest = ""
	}
	cross := r.Referrer != nil && !sameOrigin(r.URL, r.Referrer)
	if cross {
		k.anon = r.Anonymous
	} else if k.dest == "" {
		k.cors = true // (a fetch of the page's own origin's: the same either way)
	}
	return k
}

// preload asks for r now, kept (keep) for the request that wants it.
// One that isn't what its integrity says fails, and what uses it; blind:
// it can't be checked, which is the same.
func (z *Zero) preload(ctx context.Context, r *Request, blind, keep bool) *preloaded {
	if a := z.ahead.Load(); a != nil && keep && !blind {
		if had := a.use(r); had != nil { // (the scan found it: the page's own now)
			z.preloads.mu.Lock()
			defer z.preloads.mu.Unlock()
			if z.preloads.m == nil {
				z.preloads.m = map[preloadKey]*preloaded{}
			}
			z.preloads.m[preloadKeyOf(r)] = had
			return had
		}
	}
	return z.preloads.start(ctx, z.fetch, r, blind, keep)
}

// start is preload, with f.
func (ps *preloads) start(ctx context.Context, f Fetcher, r *Request, blind, keep bool) *preloaded {
	p := &preloaded{done: make(chan struct{}), integrity: r.integrity}
	r.preload = true
	if keep {
		k := preloadKeyOf(r)
		ps.mu.Lock()
		if had := ps.m[k]; had != nil {
			ps.mu.Unlock()
			return had
		}
		if ps.m == nil {
			ps.m = map[preloadKey]*preloaded{}
		}
		ps.m[k] = p
		ps.mu.Unlock()
	}
	go func() {
		defer close(p.done)
		resp, err := fetchVia(ctx, f, r)
		if err != nil {
			p.err = err
			return
		}
		defer resp.Body.Close()
		p.resp = *resp
		p.resp.Body = nil
		if !keep {
			_, p.err = io.Copy(io.Discard, io.LimitReader(resp.Body, MaxBody))
			return
		}
		p.body, p.err = io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
		if p.err == nil && len(p.body) > MaxBody {
			p.err = errors.New("too big to preload")
		}
		if p.err == nil && (blind || !sriOK(r.integrity, p.body)) {
			p.err = errIntegrity
		}
	}()
	return p
}

// usePreload is what was preloaded for r, if anything was: used once.
func (z *Zero) usePreload(ctx context.Context, r *Request) (*Response, error, bool) {
	if r.preload || r.Upgrade || r.Method != "" && r.Method != http.MethodGet || r.Mode == "navigate" || r.URL == nil ||
		r.Header.Get("Range") != "" || r.Header.Get("Cache-Control") != "" {
		return nil, nil, false
	}
	p := z.preloads.use(r)
	if a := z.ahead.Load(); p == nil && a != nil {
		p = a.use(r)
	}
	if p == nil {
		return nil, nil, false
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		return nil, ctx.Err(), true
	}
	if p.err != nil {
		return nil, p.err, true
	}
	resp := p.resp
	resp.Header = resp.Header.Clone()
	resp.Body = io.NopCloser(bytes.NewReader(p.body))
	return &resp, nil, true
}

// use takes what was preloaded for r (nil: nothing).
func (ps *preloads) use(r *Request) *preloaded {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if len(ps.m) == 0 {
		return nil
	}
	k := preloadKeyOf(r)
	p := ps.m[k]
	if p != nil && !sameIntegrity(r.integrity, p.integrity) {
		return nil
	}
	delete(ps.m, k)
	return p
}

// sameIntegrity says whether what was held to had will do for what's to
// be want: anything does if want asks nothing.
func sameIntegrity(want, had string) bool {
	a, d := sriHashes(want)
	if a == "" {
		return true
	}
	b, h := sriHashes(had)
	slices.Sort(d)
	slices.Sort(h)
	return a == b && slices.Equal(d, h)
}
