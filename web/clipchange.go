package web

import (
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// clipboardchange: a page that listens (navigator.clipboard) is told that
// there's something else on the clipboard, in what kinds of data: never
// what. Only the page that has the focus is, as it happens; one that hasn't
// is told once, as it gets it. It has to have been used, or be let read the
// clipboard.
//
// What our own pages copy is known of (clipChanged). What other programs do
// is looked for as a window gets the focus, by the kinds that are there: the
// same kinds again look like no change.

// clipNews is the last change, and the windows that may be told.
var clipNews struct {
	sync.Mutex
	n     uint64 // how many there have been
	id    int64
	types []string // what it was to
	// there are the kinds on the clipboard, as far as is known: apart from
	// types, which pages have yet to be told of.
	there []string
	known bool
	envs  map[*scriptEnv]bool
}

// clipKinds are the kinds of data pages are told of.
var clipKinds = []string{"text/plain", "text/html", "image/png"}

// clipChanged notes a change of the clipboard to types, and tells who's to
// be (any goroutine).
func clipChanged(types []string) {
	types = knownKinds(types)
	clipNews.Lock()
	defer clipNews.Unlock()
	clipNews.n++
	clipNews.id, clipNews.types = rand.Int64(), types
	clipNews.there, clipNews.known = types, true
	for e := range clipNews.envs {
		e.post(e.tellClip)
	}
}

func knownKinds(types []string) []string {
	out := []string{}
	for _, k := range clipKinds {
		if slices.Contains(types, k) {
			out = append(out, k)
		}
	}
	return out
}

// tellClip tells e's page of a change it hasn't heard of, if it may be now.
func (e *scriptEnv) tellClip() {
	clipNews.Lock()
	n, id, types := clipNews.n, clipNews.id, clipNews.types
	clipNews.Unlock()
	if e.clipObj == nil || e.closed || n == e.clipSeen || !e.z.hasFocus() {
		return
	}
	e.clipSeen = n
	if !e.wants("clipboardchange") || !e.z.stickyActivated() && e.clipReadState() != "granted" {
		return
	}
	vs := make([]js.Value, len(types))
	for i, t := range types {
		vs[i] = js.Str(t)
	}
	frozen := js.Undefined
	e.guard("clipboardchange", func() error {
		v, err := e.clipFreeze(js.Undefined, e.vm.NewArray(vs...).Value())
		frozen = v
		return err
	})
	e.fire(e.clipObj, &jsEvent{typ: "clipboardchange", kind: "ClipboardChangeEvent", trusted: true,
		init: map[string]any{"types": frozen, "changeId": js.BigInt(id)}})
}

// clipFocused is the page's window getting the focus: it's told of what it
// missed, and what other programs have copied meanwhile is looked for; or
// (leaving) losing it: what's there is noted, to compare with then.
func (e *scriptEnv) clipFocused(leaving bool) {
	if e.clipObj == nil || !e.wants("clipboardchange") {
		return
	}
	if !leaving {
		e.tellClip()
	}
	from := e.z.clipboard
	if from == nil || !e.z.stickyActivated() && e.clipReadState() != "granted" {
		return
	}
	go func() { // (it may wait for the toolkit)
		now := knownKinds(from.ClipboardTypes())
		clipNews.Lock()
		other := clipNews.known && !slices.Equal(now, clipNews.there)
		clipNews.Unlock()
		if other && !leaving {
			clipChanged(now)
			return
		}
		clipNews.Lock()
		clipNews.there, clipNews.known = now, true
		clipNews.Unlock()
	}()
}

// setupClipChange gives zscript_clipboard.js clipListen(clipboard, freeze).
func (e *scriptEnv) setupClipChange(host *js.Object) {
	host.SetOperation("clipListen", 2, func(c js.Call) js.Value {
		e.clipObj = c.Arg(0).Object()
		e.clipFreeze, _ = assertFunction(c.Arg(1))
		clipNews.Lock()
		defer clipNews.Unlock()
		if clipNews.envs == nil {
			clipNews.envs = map[*scriptEnv]bool{}
		}
		clipNews.envs[e] = true
		e.clipSeen = clipNews.n
		return js.Undefined
	})
}

// clipClosed is e's window gone.
func (e *scriptEnv) clipClosed() {
	clipNews.Lock()
	delete(clipNews.envs, e)
	clipNews.Unlock()
}
