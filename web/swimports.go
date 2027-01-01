package web

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// swStale is how old what's known of a service worker's scripts may be
// before they're asked of their server, whatever the HTTP cache has; swSoon
// how long after a page's come from a registration its scripts are checked.
const (
	swStale = 24 * time.Hour
	swSoon  = time.Second
)

// swImports are the scripts a service worker imports (importScripts), kept
// as they were when it was installed: it starts again with them, connected
// or not, and a changed one makes for a new version of it.
type swImports struct {
	fresh bool // they're got from their servers, not the HTTP cache

	mu   sync.Mutex
	got  map[string]*swImport
	done bool // it's installed: it can import no others
}

type swImport struct {
	src   string
	reply *hostReply
	muted bool
	// (a module's: where it came from, its referrer policy; given by the
	// worker's own script's address, mod says it's one)
	at, policy string
	mod        bool
}

// get gives script u: the one kept, or one fetched.
func (l *swImports) get(u string, fetch func() (string, *hostReply, bool, error)) (string, *hostReply, bool, error) {
	l.mu.Lock()
	x, done := l.got[u], l.done
	l.mu.Unlock()
	if x != nil {
		return x.src, x.reply, x.muted, nil
	}
	if done {
		return "", nil, false, errors.New("it wasn't imported when the service worker was installed")
	}
	src, reply, muted, err := fetch()
	if err != nil {
		return "", nil, false, err
	}
	l.keep(u, &swImport{src: src, reply: reply, muted: muted})
	return src, reply, muted, nil
}

func (l *swImports) keep(u string, x *swImport) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.got == nil {
		l.got = map[string]*swImport{}
	}
	l.got[u] = x
}

// settle says its worker's installed.
func (l *swImports) settle() {
	l.mu.Lock()
	l.done = true
	l.mu.Unlock()
}

// changed fetches the scripts again and says whether any's changed. (One
// that can't be had now hasn't.)
func (l *swImports) changed(b *swBase, by *url.URL, fresh bool) bool {
	l.mu.Lock()
	all := maps.Clone(l.got)
	l.mu.Unlock()
	for u, x := range all {
		at, err := url.Parse(u)
		if err != nil {
			continue
		}
		if src, ok := importedNow(b, by, at, x.mod, fresh); ok && src != x.src {
			return true
		}
	}
	return false
}

// importedNow is the script at u, for the worker by, as it is now.
func importedNow(b *swBase, by, u *url.URL, mod, fresh bool) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	h := http.Header{}
	if fresh {
		h.Set("Cache-Control", "max-age=0")
	}
	q := &Request{URL: u, Header: h, Dest: "script", Mode: "no-cors", Initiator: by, Referrer: by, bare: true}
	if mod {
		q.Dest, q.Mode = "serviceworker", "cors"
		h.Set("Origin", origin(by))
	}
	resp, err := b.fetch.Fetch(ctx, q)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.Status < 200 || resp.Status > 299 {
		return "", false
	}
	src, err := io.ReadAll(io.LimitReader(resp.Body, scriptBodyMax))
	if err != nil {
		return "", false
	}
	return strings.ToValidUTF8(strings.TrimPrefix(string(src), "\ufeff"), "\ufffd"), true
}

// checkSoon has r's scripts checked for changes in a while: after a page's
// come from it, or if they haven't been for a day.
func (r *swRegistration) checkSoon(page bool) {
	swState.Lock()
	defer swState.Unlock()
	if r.checks || !page && time.Since(r.checked) < swStale {
		return
	}
	r.checks = true
	time.AfterFunc(swSoon, func() {
		swState.Lock()
		r.checks = false
		n := r.newest()
		gone := r.uninstalling || n == nil
		swState.Unlock()
		if !gone {
			r.update(n.base, n.scriptURL, n.module, "", nil)
		}
	})
}

// module is what l keeps of a module's text, fetched if it isn't here.
func (l *swImports) module(u string, fetch func() (src, at, policy string, err error)) (src, at, policy string, err error) {
	l.mu.Lock()
	x, done := l.got[u], l.done
	l.mu.Unlock()
	if x != nil {
		return x.src, x.at, x.policy, nil
	}
	if done {
		return "", u, "", errors.New(u + ": it wasn't imported when the service worker was installed")
	}
	if src, at, policy, err = fetch(); err == nil {
		l.keep(u, &swImport{src: src, at: at, policy: policy, mod: true})
	}
	return src, at, policy, err
}
