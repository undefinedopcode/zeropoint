package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// A slow network (a phone's, a hotel's) is let take as long as it takes:
// what gives up on a request is its stalling, nothing coming for a while,
// not how long it's taken. A request that failed of the network (reset,
// dropped, stalled) is sent again, if sending it again is safe.

// loadLimit is the most a load of a page's (a sheet, an image, a font, a
// module) is let take in all, however slowly it comes: a stall gives it
// up long before.
const loadLimit = 10 * time.Minute

// stallTime is how long a request may wait with nothing coming (for its
// answer to begin, or for more of it) before it's given up (a var:
// tests').
var stallTime = 60 * time.Second

// errStalled is a request given up for stalling.
var errStalled = errors.New("nothing came for a minute: the connection stalled")

// fetchRetries is how many times more a request is sent after a network
// failure, waiting retryWait (then twice as long) first.
const fetchRetries = 2

var retryWait = 400 * time.Millisecond

// watchesStalls says whether r is given up when it stalls: what a page
// loads (its document, frames, sheets, scripts, images, fonts), but not
// what its scripts ask for (fetch, XMLHttpRequest, EventSource), which may
// wait as long as a server likes (long polling, streams).
func watchesStalls(r *Request) bool {
	switch r.Dest {
	case "", "empty", "eventsource", "websocket":
		return false
	}
	return !r.Upgrade
}

// stallWatch cancels a request's context once it's stalled.
type stallWatch struct {
	ctx    context.Context
	t      *time.Timer
	cancel context.CancelCauseFunc
}

func newStallWatch(ctx context.Context) *stallWatch {
	c, cancel := context.WithCancelCause(ctx)
	w := &stallWatch{ctx: c, cancel: cancel}
	w.t = time.AfterFunc(stallTime, func() { cancel(errStalled) })
	return w
}

// alive notes that something came.
func (w *stallWatch) alive() { w.t.Reset(stallTime) }

// done ends the watch (the request's over).
func (w *stallWatch) done() {
	w.t.Stop()
	w.cancel(context.Canceled)
}

// err is err, or errStalled if that's why it failed.
func (w *stallWatch) err(err error) error {
	if err != nil && err != io.EOF && errors.Is(context.Cause(w.ctx), errStalled) {
		return errStalled
	}
	return err
}

// stallBody is a response's body, watched.
type stallBody struct {
	io.ReadCloser
	w *stallWatch
}

func (b *stallBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.w.alive()
	}
	return n, b.w.err(err)
}

func (b *stallBody) Close() error {
	err := b.ReadCloser.Close()
	b.w.done()
	return err
}

// retryable says whether a request that failed with err (its caller's
// ctx not done) failed of the network, so may do better sent again.
func retryable(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	if errors.Is(err, errStalled) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ETIMEDOUT) || errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) ||
		errors.Is(err, syscall.ENETDOWN) || errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return dns.IsTimeout || dns.IsTemporary
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	s := err.Error()
	for _, m := range []string{"connection reset", "GOAWAY", "stream error", "TLS handshake timeout",
		"use of closed network connection", "client connection lost", "connection lost", "broken pipe",
		"server closed idle connection", "unexpected EOF"} {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

// unreached says whether err is of a server there's no way to, or that
// refuses connections. Pages are told of that at once, as in browsers
// (some ask to see what can be reached, and time it); only a page itself
// is worth asking for again, the network perhaps coming back.
func unreached(err error) bool {
	return errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) ||
		errors.Is(err, syscall.ENETDOWN) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EADDRNOTAVAIL)
}

// resumeMax is how much of a body resumeBody keeps, to check a second
// copy against (when the server can't send the rest alone): past it, a
// body that breaks off is only resumed where it broke.
const resumeMax = 16 << 20

// resumeBody is a response's body that, broken off (the network), asks
// for the rest (a range, from where it broke, if the server sends one;
// else all of it again, checked against what's been read), for as long
// as each try gets further.
type resumeBody struct {
	io.ReadCloser
	ctx context.Context
	// again asks for it again, with these headers too.
	again   func(h http.Header) (*Response, error)
	check   string // If-Range's: the response's strong ETag or Last-Modified
	seen    []byte // what's been read (up to resumeMax; nil past it)
	n       int64  // how much
	stuck   int    // tries in a row that got no further
	wait    time.Duration
	resumed int // (tests)
}

func newResumeBody(ctx context.Context, resp *Response, again func(http.Header) (*Response, error)) *resumeBody {
	b := &resumeBody{ReadCloser: resp.Body, ctx: ctx, again: again, seen: []byte{}, wait: retryWait}
	if et := resp.Header.Get("ETag"); et != "" && !strings.HasPrefix(et, "W/") {
		b.check = et
	} else if lm := resp.Header.Get("Last-Modified"); lm != "" {
		b.check = lm
	}
	return b
}

func (b *resumeBody) Read(p []byte) (int, error) {
	for {
		n, err := b.ReadCloser.Read(p)
		if n > 0 {
			if b.seen != nil && len(b.seen)+n <= resumeMax {
				b.seen = append(b.seen, p[:n]...)
			} else {
				b.seen = nil // (too big to check)
			}
			b.n += int64(n)
			b.stuck, b.wait = 0, retryWait
		}
		if err == nil || err == io.EOF {
			return n, err
		}
		if n > 0 {
			return n, nil // (the error again next time, resumed then)
		}
		for {
			if b.stuck >= resumeTries || !retryable(b.ctx, err) {
				return 0, err
			}
			var ok bool
			if ok, err = b.resume(); ok {
				break
			}
			if err == nil {
				return 0, io.ErrUnexpectedEOF // (it can't be resumed)
			}
		}
	}
}

// resumeTries is how many tries in a row that get no further a body
// that broke off has.
const resumeTries = 6

// resume swaps in a new copy, from where the old one broke; not, it says
// why if the network failed it again (so another try may do).
func (b *resumeBody) resume() (bool, error) {
	b.stuck++
	b.resumed++
	select {
	case <-time.After(b.wait):
	case <-b.ctx.Done():
		return false, nil
	}
	b.wait = min(b.wait*2, 5*time.Second)
	h := http.Header{}
	// (the rest of its bytes as they are: those of the body read, if
	// that came encoded, so If-Range's check may fail, all then coming)
	ranged := b.check != "" && b.n > 0
	if ranged {
		h.Set("Range", fmt.Sprintf("bytes=%d-", b.n))
		h.Set("If-Range", b.check)
	}
	r, err := b.again(h)
	if err != nil {
		return false, err
	}
	switch {
	case r.Status == http.StatusPartialContent && ranged && strings.HasPrefix(r.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", b.n)):
		// the rest
	case r.Status == http.StatusOK && b.seen != nil:
		head := make([]byte, len(b.seen))
		if _, err := io.ReadFull(r.Body, head); err != nil {
			r.Body.Close()
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return false, err
		}
		if !bytes.Equal(head, b.seen) {
			r.Body.Close()
			return false, nil // (another page now)
		}
	default:
		r.Body.Close()
		return false, nil
	}
	b.ReadCloser.Close()
	b.ReadCloser = r.Body
	return true, nil
}
