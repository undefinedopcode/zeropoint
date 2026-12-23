package web

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"sync"
	"weak"
)

// Opaque responses: what a no-cors request to another origin got. A
// script may keep one, cache it and answer with it, but not read it, so
// what it holds stays here, and the script's Response has only its id
// (which says nothing, and which no script is told).

// hiddenBody is an opaque response's own response.
type hiddenBody struct {
	id     string
	url    *url.URL
	status int
	header http.Header
	src    io.ReadCloser // till it's filled
	done   chan struct{} // closed once it is
	body   []byte
	err    error
}

// hiddenOnes finds them by id. They last as long as something has them: a
// Response, a cache.
var hiddenOnes struct {
	sync.Mutex
	m map[string]weak.Pointer[hiddenBody]
}

// hide is r, kept from scripts; its body is still to come (fill).
func hide(r *Response) *hiddenBody {
	h := &hiddenBody{id: rand.Text(), url: r.URL, status: r.Status, header: r.Header.Clone(), src: r.Body, done: make(chan struct{})}
	if h.header == nil {
		h.header = http.Header{}
	}
	if h.header.Get("Content-Type") == "" && r.ContentType != "" {
		h.header.Set("Content-Type", r.ContentType)
	}
	hiddenOnes.Lock()
	defer hiddenOnes.Unlock()
	if hiddenOnes.m == nil {
		hiddenOnes.m = map[string]weak.Pointer[hiddenBody]{}
	}
	hiddenOnes.m[h.id] = weak.Make(h)
	runtime.AddCleanup(h, func(id string) {
		hiddenOnes.Lock()
		delete(hiddenOnes.m, id)
		hiddenOnes.Unlock()
	}, h.id)
	return h
}

// hiddenByID is the one with an id, if it's still there.
func hiddenByID(id string) *hiddenBody {
	if id == "" {
		return nil
	}
	hiddenOnes.Lock()
	defer hiddenOnes.Unlock()
	return hiddenOnes.m[id].Value()
}

// fill reads its body (once), and says how long it is.
func (h *hiddenBody) fill() (int, error) {
	defer close(h.done)
	defer h.src.Close()
	h.body, h.err = io.ReadAll(io.LimitReader(h.src, MaxBody+1))
	if h.err == nil && len(h.body) > MaxBody {
		h.err = errors.New("the body is too big")
	}
	if h.err != nil {
		h.body = nil
	}
	return len(h.body), h.err
}

// response is it as a service worker's answer, once it's all come.
func (h *hiddenBody) response() (*Response, error) {
	<-h.done
	if h.err != nil {
		return nil, h.err
	}
	r := &Response{URL: h.url, Status: h.status, Header: h.header.Clone(), Body: io.NopCloser(bytes.NewReader(h.body)), swType: "opaque"}
	r.ContentType, r.Charset = mediaType(r.Header.Get("Content-Type"))
	return r, nil
}
