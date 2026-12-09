package desktop

// #cgo LDFLAGS: -framework Foundation -framework UserNotifications
// #include <stdlib.h>
// #include "notify_darwin.h"
import "C"

import (
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// ErrNoBundle is Notify's error on a Mac outside an app bundle: the
// system's notifications are an app's.
var ErrNoBundle = errors.New("desktop: notifications on macOS need an app bundle")

var (
	noteMu       sync.Mutex
	noteNext     = uint32(time.Now().Unix()%1_000_000) * 1000 // not a past run's IDs
	noteWatchers = map[int]func(NotificationEvent){}
	noteWatchN   int
)

func nativeNotify(n Notification) (uint32, error, bool) {
	if C.zp_mac_notify_ok() == 0 {
		return 0, ErrNoBundle, true
	}
	id := n.Replaces
	if id == 0 {
		noteMu.Lock()
		noteNext++
		id = noteNext
		noteMu.Unlock()
	}
	var keep []unsafe.Pointer
	cs := func(s string) *C.char {
		p := C.CString(s)
		keep = append(keep, unsafe.Pointer(p))
		return p
	}
	defer func() {
		for _, p := range keep {
			C.free(p)
		}
	}()
	var ids, labels []*C.char
	for _, a := range n.Actions {
		if a.ID != "default" { // a click on it: no button
			ids, labels = append(ids, cs(a.ID)), append(labels, cs(a.Label))
		}
	}
	nact := len(ids)
	// Arrays C holds: C's memory (cgo forbids Go pointers to Go pointers).
	cids := (**C.char)(C.malloc(C.size_t(max(nact, 1)) * C.size_t(unsafe.Sizeof(uintptr(0)))))
	clabels := (**C.char)(C.malloc(C.size_t(max(nact, 1)) * C.size_t(unsafe.Sizeof(uintptr(0)))))
	keep = append(keep, unsafe.Pointer(cids), unsafe.Pointer(clabels))
	copy(unsafe.Slice(cids, max(nact, 1)), ids)
	copy(unsafe.Slice(clabels, max(nact, 1)), labels)
	urgency := 0
	switch n.Urgency {
	case UrgencyLow:
		urgency = 1
	case UrgencyCritical:
		urgency = 2
	}
	C.zp_mac_notify(C.uint32_t(id), cs(n.Title), cs(plainText(n.Body)), C.int(nact), cids, clabels, C.int(urgency))
	return id, nil, true
}

func nativeCloseNotification(id uint32) (error, bool) {
	if C.zp_mac_notify_ok() == 0 {
		return ErrNoBundle, true
	}
	C.zp_mac_notify_close(C.uint32_t(id))
	// The app closed it, as a desktop reports.
	go noteEvent(NotificationEvent{ID: id, Closed: true, Reason: 3})
	return nil, true
}

func nativeWatchNotifications(f func(NotificationEvent)) (func(), error, bool) {
	if C.zp_mac_notify_ok() == 0 {
		return nil, ErrNoBundle, true
	}
	C.zp_mac_notify_watch()
	noteMu.Lock()
	noteWatchN++
	k := noteWatchN
	noteWatchers[k] = f
	noteMu.Unlock()
	return func() {
		noteMu.Lock()
		delete(noteWatchers, k)
		noteMu.Unlock()
	}, nil, true
}

// noteEvent tells the watchers, each on a goroutine of its own (so the
// system's thread isn't held).
func noteEvent(e NotificationEvent) {
	noteMu.Lock()
	defer noteMu.Unlock()
	for _, f := range noteWatchers {
		go f(e)
	}
}

//export zpMacNoteEvent
func zpMacNoteEvent(id C.uint32_t, action *C.char, closed, reason C.int) {
	e := NotificationEvent{ID: uint32(id), Closed: closed != 0, Reason: uint32(reason)}
	if action != nil {
		e.Action = C.GoString(action)
	}
	noteEvent(e)
}

var markup = regexp.MustCompile(`<[^>]*>`)

// plainText is a body without its markup (<b>, <i>, <a href>): a Mac's
// notifications are plain text.
func plainText(s string) string {
	s = markup.ReplaceAllString(s, "")
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&#39;", "'", "&amp;", "&").Replace(s)
}
