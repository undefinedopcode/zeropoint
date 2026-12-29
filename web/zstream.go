package web

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/url"
	"sync"
	"time"

	"golang.org/x/text/encoding/htmlindex"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/wenc"
)

// A page is parsed as it comes from the network: once its parser has to
// wait for more, what there is becomes the document, its scripts run, and
// the rest goes in its feed (zfeed.go) as it comes.

const (
	// streamGrace is how long the parser waits for more of a page before
	// what's come is shown.
	streamGrace = 5 * time.Millisecond
	// streamMost is how long a page that keeps coming is parsed before
	// what's come is shown.
	streamMost = 50 * time.Millisecond
)

// pageBody is what's come of a page.
type pageBody struct {
	ctx    context.Context
	cancel context.CancelFunc // gives up on the rest

	mu    sync.Mutex
	buf   []byte
	ended bool
	err   error
	at    time.Time // when it ended
	was   []byte    // what had come before it broke off and began again
	more  chan struct{}

	// Of its reader's goroutine:
	pos     int
	starved func() // it has to wait
}

func newPageBody(ctx context.Context) *pageBody {
	b := &pageBody{more: make(chan struct{}, 1)}
	b.ctx, b.cancel = context.WithCancel(ctx)
	return b
}

func (b *pageBody) tell() {
	select {
	case b.more <- struct{}{}:
	default:
	}
}

// add takes in more of it, and gives all there is.
func (b *pageBody) add(p []byte) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	b.tell()
	return b.buf
}

// again: it comes from its start again.
func (b *pageBody) again() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.was) < len(b.buf) {
		b.was = b.buf
	}
	b.buf = nil
}

func (b *pageBody) end(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ended, b.err, b.at = true, err, time.Now()
	b.tell()
}

// all is what's come so far.
func (b *pageBody) all() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf[:len(b.buf):len(b.buf)]
}

// peek is its start, once enough says that will do, or it's ended.
func (b *pageBody) peek(enough func([]byte) bool) ([]byte, error) {
	for {
		b.mu.Lock()
		p, ended, err := b.buf[:len(b.buf):len(b.buf)], b.ended, b.err
		b.mu.Unlock()
		if ended && err != nil {
			return nil, err
		}
		if ended || enough(p) {
			return p, nil
		}
		select {
		case <-b.more:
		case <-b.ctx.Done():
			return nil, b.ctx.Err()
		}
	}
}

// Read reads it as it comes. Its end is however it ends: a page that broke
// off is as far as it came.
func (b *pageBody) Read(p []byte) (int, error) {
	waited := false
	for {
		b.mu.Lock()
		if len(b.buf) > b.pos {
			if b.was != nil {
				if !bytes.Equal(b.buf[:b.pos], b.was[:b.pos]) {
					// (not the page it was: what's come can't go on with it)
					b.mu.Unlock()
					log.Print("zeropoint: a page that broke off was another when asked for again: it ends there")
					b.cancel()
					return 0, io.EOF
				}
				b.was = nil
			}
			n := copy(p, b.buf[b.pos:])
			b.pos += n
			b.mu.Unlock()
			return n, nil
		}
		ended := b.ended
		b.mu.Unlock()
		if ended || b.ctx.Err() != nil {
			return 0, io.EOF
		}
		if !waited && b.starved != nil {
			t := time.NewTimer(streamGrace)
			select {
			case <-b.more:
				t.Stop()
				continue
			case <-b.ctx.Done():
				t.Stop()
				continue
			case <-t.C:
			}
			waited = true
			b.starved()
		}
		select {
		case <-b.more:
		case <-b.ctx.Done():
		}
	}
}

// arrived gives tm when it was all here, and its size (on the page's
// thread, whose tm is).
func (b *pageBody) arrived(tm *navTiming) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if tm != nil && b.ended && tm.responseEnd.IsZero() {
		tm.responseEnd, tm.size = b.at, len(b.buf)
	}
}

// streams says whether a page at u is one to parse as it comes.
func (z *Zero) streams(u *url.URL) bool {
	return z.scripts && u != nil && (u.Scheme == "http" || u.Scheme == "https")
}

// streamPage parses the page body has as it comes. begin is given the
// document once there's something of it (and says whether it's to go on);
// the rest it's told of (its feed). ok is false if it can't be read so (its
// encoding): nothing's been done.
func (z *Zero) streamPage(body *pageBody, u *url.URL, cs string, w, h float32, dark bool, l *sheetLoader, begin func(*zeroDoc), arrived func()) (d *zeroDoc, ok bool, err error) {
	// What says its encoding: a mark at its start, its type, or a <meta>
	// in its first 1024 bytes.
	head, err := body.peek(func(p []byte) bool {
		return len(p) >= 1024 || len(p) >= 3 && encodingName(cs) != "" || metaRE.Match(p)
	})
	if err != nil {
		return nil, true, err
	}
	name := z.documentEncoding(head, cs, u)
	enc, err := htmlindex.Get(name)
	if err != nil || wenc.Multi(name) || name == "utf-16le" || name == "utf-16be" {
		return nil, false, nil
	}
	var rd io.Reader = body
	if name == "utf-8" {
		if bytes.HasPrefix(head, []byte("\xef\xbb\xbf")) {
			body.pos = 3
		}
	} else {
		rd = enc.NewDecoder().Reader(rd)
	}
	doc, b := dom.NewBuilder()
	doc.Charset = name
	l.inEncoding(name)
	f := &docFeed{build: b}
	var from time.Time
	parsing := time.Now()
	held := false
	start := func(ended bool) {
		z.tl.span("parse", u.String(), parsing)
		f.ended = ended
		if ended && len(f.rest) == 0 && !held {
			d = z.newDoc(doc, nil, u, w, h, dark, l)
		} else {
			d = z.newDoc(doc, f, u, w, h, dark, l)
		}
		d.body = body
		begin(d)
	}
	body.starved = func() {
		if d == nil && doc.Root.FirstChild != nil && doc.DocumentElement() != nil {
			start(false)
		}
	}
	err = dom.ParseStream(f.reader(rd), true, func(p *dom.Parsed) {
		if d != nil {
			f.push(p)
			return
		}
		if from.IsZero() {
			from = time.Now()
		}
		if held {
			f.rest = append(f.rest, p)
		} else {
			b.Add(p)
			held = holdsParser(p.Script)
		}
		if time.Since(from) > streamMost && doc.DocumentElement() != nil {
			start(false)
		}
	})
	if d == nil {
		body.mu.Lock()
		failed := body.err
		body.mu.Unlock()
		if err == nil {
			err = failed
		}
		if err == nil {
			err = body.ctx.Err()
		}
		if err != nil {
			return nil, true, err
		}
		start(true)
		arrived()
		return d, true, nil
	}
	arrived()
	f.end()
	return d, true, nil
}
