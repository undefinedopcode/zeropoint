//go:build !sobek

package web

// The host operations the prelude's HTMLMediaElement drives its player
// with (mediaplayer.go).

import (
	"net/url"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/media"
)

func (e *scriptEnv) setupMedia() {
	vm := e.vm
	host := e.hostObj
	player := func(c js.Call) *mediaPlayer { return e.media[uint64(c.Arg(0).ToInteger())] }
	num := func(c js.Call, i int) float64 { return c.Arg(i).ToNumber() }
	// mediaHook(f): f(id, event, value) hears the players.
	host.SetOperation("mediaHook", 0, func(c js.Call) js.Value {
		e.mediaHookFn = c.Arg(0)
		// The media elements the document was parsed with start loading.
		e.post(func() {
			if e.d == nil {
				return
			}
			for _, m := range mediaInserted(e.d.dom.Root) {
				e.mediaNudge(m, "insert")
			}
		})
		return js.Undefined
	})
	// mediaOpen(url, video): a player loading url; its id (0: none).
	host.SetOperation("mediaOpen", 0, func(c js.Call) js.Value {
		u, err := url.Parse(c.Arg(0).String())
		if err != nil || !u.IsAbs() {
			return vm.ToValue(0)
		}
		dest := "audio"
		if c.Arg(1).Truthy() {
			dest = "video"
		}
		e.mediaSeq++
		id := e.mediaSeq
		notify := func(ev string, v float64) {
			e.post(func() {
				if _, ok := e.media[id]; !ok || e.mediaHookFn.IsUndefined() {
					return
				}
				e.call(e.mediaHookFn, js.Undefined, vm.ToValue(float64(id)), js.Str(ev), vm.ToValue(v))
			})
		}
		if e.media == nil {
			e.media = map[uint64]*mediaPlayer{}
		}
		e.media[id] = e.z.openMedia(u, e.z.pageURL(), dest, notify)
		return vm.ToValue(float64(id))
	})
	host.SetOperation("mediaClose", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			p.close()
			delete(e.media, uint64(c.Arg(0).ToInteger()))
		}
		return js.Undefined
	})
	host.SetOperation("mediaPlay", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			p.play()
		}
		return js.Undefined
	})
	host.SetOperation("mediaPause", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			p.pause()
		}
		return js.Undefined
	})
	host.SetOperation("mediaSeek", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			p.seek(num(c, 1))
		}
		return js.Undefined
	})
	host.SetOperation("mediaVolume", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			p.setVolume(num(c, 1))
		}
		return js.Undefined
	})
	host.SetOperation("mediaRate", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			p.setRate(num(c, 1))
		}
		return js.Undefined
	})
	host.SetOperation("mediaTime", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			return vm.ToValue(p.time())
		}
		return vm.ToValue(0)
	})
	host.SetOperation("mediaBuffered", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			return vm.ToValue(p.buffered())
		}
		return vm.ToValue(0)
	})
	host.SetOperation("mediaCanPlay", 0, func(c js.Call) js.Value {
		return js.Str(media.CanPlay(c.Arg(0).String()))
	})
	host.SetOperation("mediaMayPlay", 0, func(c js.Call) js.Value {
		return vm.ToValue(e.z.mediaMayPlay())
	})
}

// mediaNudge tells media element n's script side something happened to
// it: "insert" (it, or a <source> of it, was put in the document) or
// "src" (its src attribute was set).
func (e *scriptEnv) mediaNudge(n *dom.Node, ev string) {
	if e.mediaHookFn.IsUndefined() {
		return
	}
	e.call(e.mediaHookFn, js.Undefined, e.vm.ToValue(0), js.Str(ev), e.vm.ToValue(0), e.wrap(n))
}
