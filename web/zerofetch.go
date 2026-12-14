package web

import (
	"context"
	"net/url"
)

// frameFetcher is an engine's fetcher: its page's requests say where
// they're from (Request.Frames), for their cookies: the page, and the
// frames it's in.
type frameFetcher struct {
	f Fetcher
	z *Zero
}

func (ff *frameFetcher) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if r.Frames == nil && r.Mode != "navigate" {
		if anc := ff.z.frameAncestors(); len(anc) > 0 {
			page := r.Initiator
			if page == nil {
				page = r.Referrer
			}
			r.Frames = append([]*url.URL{page}, anc...)
		}
	}
	return ff.f.Fetch(ctx, r)
}

// frameAncestors are the pages the engine's frame is in, nearest first
// (none at the top level), as they were when it last navigated.
func (z *Zero) frameAncestors() []*url.URL {
	if p := z.frameAnc.Load(); p != nil {
		return *p
	}
	return nil
}

// baseFetcher is the fetcher the engine was made with.
func (z *Zero) baseFetcher() Fetcher {
	if ff, ok := z.fetch.(*frameFetcher); ok {
		return ff.f
	}
	return z.fetch
}

// netFetcher is the engine's NetFetcher, if it fetches with one (its
// cookies, user agent and languages).
func (z *Zero) netFetcher() *NetFetcher {
	nf, _ := z.baseFetcher().(*NetFetcher)
	return nf
}
