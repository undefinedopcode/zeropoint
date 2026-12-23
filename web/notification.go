package web

import (
	"context"
	_ "embed"
	"image"
	"io"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/text/language"
)

//go:embed zscript_notification.js
var scriptNotification string

// Notifier shows pages' notifications (new Notification(…)) as the
// desktop does. Show and Close are called on the page's goroutine; the
// app tells the page of a click, or the notification going (dismissed,
// expired), with Zero.NotificationClicked and NotificationClosed.
type Notifier interface {
	Show(n Notification)
	Close(id string)
}

// Notification is one a page shows.
type Notification struct {
	ID     string // the engine's, for Close and the app's calls
	Origin string // the page's ("https://example.com")
	Title  string
	Body   string
	// Tag names it, so a later one with the same tag replaces it:
	// Replaces is the ID of the one it replaces ("": none).
	Tag, Replaces string
	Lang, Dir     string // its language ("" unknown); "ltr", "rtl" or "auto"
	// Icon is its picture (nil: none, or it didn't load).
	Icon image.Image
	// Silent: no sound or vibration; RequireInteraction: it stays until
	// the person deals with it.
	Silent, RequireInteraction bool
}

// NotificationClicked tells the page whose notification id is that it
// was clicked (from any goroutine).
func (z *Zero) NotificationClicked(id string) { noteFromApp(id, "click") }

// NotificationClosed tells the page whose notification id is that it's
// gone (the person dismissed it, or it expired; from any goroutine).
func (z *Zero) NotificationClosed(id string) { noteFromApp(id, "close") }

// notes are the notifications shown, or being, by ID: whichever page's.
var (
	notes  sync.Map // id → *noteRec
	noteID atomic.Uint64
)

// noteRec is a notification's state (changed on its page's goroutine).
type noteRec struct {
	env           *scriptEnv
	tag           string
	shown, closed bool
}

// notesState is a page's notifications: by tag, the one shown with it.
type notesState struct {
	tags map[string]string
}

func noteFromApp(id, kind string) {
	v, ok := notes.Load(id)
	if !ok {
		return
	}
	r := v.(*noteRec)
	r.env.post(func() {
		if r.closed {
			return
		}
		if kind == "close" {
			r.env.noteGone(id, r)
		}
		r.env.noteFire(kind, id)
	})
}

// notePermission is Notification.permission: "denied" for a page that
// can't (no notifier; not a secure context; a frame of another origin
// than the top's), else what Permissions say, "default" if undecided.
func (e *scriptEnv) notePermission() string {
	if e.z.notifier == nil || e.z.perms == nil || !e.secureContext() || !e.sameOriginAsTop() {
		return "denied"
	}
	switch e.z.perms.State(e.captureOrigin(), "notifications") {
	case "granted":
		return "granted"
	case "denied":
		return "denied"
	}
	return "default"
}

// sameOriginAsTop says whether z's page is of its top page's origin.
func (z *Zero) sameOriginAsTop() bool {
	top := z
	for top.host != nil {
		top = top.host.parent
	}
	a, b := z.pageURL(), top.pageURL()
	return a != nil && b != nil && a.Scheme == b.Scheme && a.Host == b.Host
}

// noteRequest is Notification.requestPermission: done is called (as a
// task) with the permission once decided.
func (e *scriptEnv) noteRequest(done func(state string)) {
	if st := e.notePermission(); st != "default" {
		e.post(func() { done(st) })
		return
	}
	e.z.perms.Request(e.captureOrigin(), []string{"notifications"}, func(bool) {
		e.post(func() { done(e.notePermission()) })
	})
}

// noteShow is new Notification: its ID, and it's shown, after its icon
// (a URL resolved, "" none) has loaded, if the page may; the page hears
// "show", or "error".
func (e *scriptEnv) noteShow(n Notification, icon string) string {
	n.ID = "n" + strconv.FormatUint(noteID.Add(1), 10)
	n.Origin = e.captureOrigin()
	r := &noteRec{env: e, tag: n.Tag}
	notes.Store(n.ID, r)
	if e.notePermission() != "granted" {
		e.noteGone(n.ID, r)
		e.post(func() { e.noteFire("error", n.ID) })
		return n.ID
	}
	ref := e.d.url
	go func() {
		n.Icon = e.z.noteIcon(icon, ref)
		e.post(func() {
			if r.closed || e.z.notifier == nil {
				return
			}
			if e.notes.tags == nil {
				e.notes.tags = map[string]string{}
			}
			if n.Tag != "" {
				// (the one it replaces closes, first)
				if old, ok := e.notes.tags[n.Tag]; ok {
					if v, ok := notes.Load(old); ok {
						v.(*noteRec).closed = true
						notes.Delete(old)
						n.Replaces = old
						e.noteFire("close", old)
					}
				}
				e.notes.tags[n.Tag] = n.ID
			}
			r.shown = true
			e.z.notifier.Show(n)
			e.noteFire("show", n.ID)
		})
	}()
	return n.ID
}

// noteClose is Notification.close: it goes, and the page hears "close".
func (e *scriptEnv) noteClose(id string) {
	v, ok := notes.Load(id)
	if !ok {
		return
	}
	r := v.(*noteRec)
	if r.closed || r.env != e {
		return
	}
	shown := r.shown
	e.noteGone(id, r)
	if shown && e.z.notifier != nil {
		e.z.notifier.Close(id)
	}
	e.post(func() { e.noteFire("close", id) })
}

// noteGone forgets notification id.
func (e *scriptEnv) noteGone(id string, r *noteRec) {
	r.closed = true
	notes.Delete(id)
	if r.tag != "" && e.notes.tags[r.tag] == id {
		delete(e.notes.tags, r.tag)
	}
}

// noteIcon fetches and decodes a notification's icon (nil if it can't).
func (z *Zero) noteIcon(s string, ref *url.URL) image.Image {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil
	}
	var data []byte
	if u.Scheme == "data" {
		data, err = dataURL(s)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var r *Response
		r, err = fetchVia(ctx, z.fetch, &Request{URL: u, Referrer: ref, Dest: "image", by: "-"})
		if err == nil {
			if r.Status/100 == 2 {
				data, err = io.ReadAll(io.LimitReader(r.Body, 8<<20))
			}
			r.Body.Close()
		}
	}
	if err != nil || len(data) == 0 {
		return nil
	}
	im, _, err := decodeImage(data)
	if err != nil {
		return nil
	}
	return im
}

// noteLang is a notification's lang: a valid BCP 47 tag, else "".
func noteLang(s string) string {
	if s == "" {
		return ""
	}
	if _, err := language.Parse(s); err != nil {
		return ""
	}
	return s
}

// sameOriginAsTop says whether e's page (a worker's owner's) is of its
// top page's origin.
func (e *scriptEnv) sameOriginAsTop() bool {
	if e.worker != nil {
		return e.ownerTop
	}
	return e.z.sameOriginAsTop()
}

// workerNotes is a worker's Notifier: its notifications are shown by its
// owner's, on the owner's goroutine (where a Notifier is called).
type workerNotes struct{ e *scriptEnv }

func (w workerNotes) Show(n Notification) {
	w.e.toOwner(func(o *scriptEnv) {
		if o.z.notifier != nil {
			o.z.notifier.Show(n)
		}
	})
}

func (w workerNotes) Close(id string) {
	w.e.toOwner(func(o *scriptEnv) {
		if o.z.notifier != nil {
			o.z.notifier.Close(id)
		}
	})
}
