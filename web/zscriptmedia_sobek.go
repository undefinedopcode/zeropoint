//go:build sobek

package web

// The host operations the prelude's HTMLMediaElement drives its player
// with (mediaplayer.go).

import (
	"net/url"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"

	"github.com/undefinedopcode/zeropoint/web/internal/media"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

func (e *scriptEnv) setupMedia() {
	vm := e.vm
	host := e.hostObj
	player := func(c sobek.FunctionCall) *mediaPlayer { return e.media[uint64(c.Argument(0).ToInteger())] }
	num := func(c sobek.FunctionCall, i int) float64 { return c.Argument(i).ToFloat() }
	// mediaHook(f): f(id, event, value) hears the players.
	host.Set("mediaHook", func(c sobek.FunctionCall) sobek.Value {
		e.mediaHookFn = c.Argument(0)
		// The media elements the document was parsed with start loading.
		e.post(func() {
			if e.d == nil {
				return
			}
			for _, m := range mediaInserted(e.d.dom.Root) {
				e.mediaNudge(m, "insert")
			}
		})
		return sobek.Undefined()
	})
	// mediaOpen(url, video): a player loading url; its id (0: none).
	host.Set("mediaOpen", func(c sobek.FunctionCall) sobek.Value {
		u, err := url.Parse(c.Argument(0).String())
		if err != nil || !u.IsAbs() {
			return vm.ToValue(0)
		}
		dest := "audio"
		if c.Argument(1).ToBoolean() {
			dest = "video"
		}
		e.mediaSeq++
		id := e.mediaSeq
		notify := func(ev string, v float64) {
			e.post(func() {
				if _, ok := e.media[id]; !ok || e.mediaHookFn == nil || sobek.IsUndefined(e.mediaHookFn) {
					return
				}
				e.call(e.mediaHookFn, sobek.Undefined(), vm.ToValue(float64(id)), vm.ToValue(ev), vm.ToValue(v))
			})
		}
		if e.media == nil {
			e.media = map[uint64]*mediaPlayer{}
		}
		e.media[id] = e.z.openMedia(u, e.z.pageURL(), dest, notify)
		return vm.ToValue(float64(id))
	})
	host.Set("mediaClose", func(c sobek.FunctionCall) sobek.Value {
		if p := player(c); p != nil {
			p.close()
			delete(e.media, uint64(c.Argument(0).ToInteger()))
		}
		return sobek.Undefined()
	})
	host.Set("mediaPlay", func(c sobek.FunctionCall) sobek.Value {
		if p := player(c); p != nil {
			p.play()
		}
		return sobek.Undefined()
	})
	host.Set("mediaPause", func(c sobek.FunctionCall) sobek.Value {
		if p := player(c); p != nil {
			p.pause()
		}
		return sobek.Undefined()
	})
	host.Set("mediaSeek", func(c sobek.FunctionCall) sobek.Value {
		if p := player(c); p != nil {
			p.seek(num(c, 1))
		}
		return sobek.Undefined()
	})
	host.Set("mediaVolume", func(c sobek.FunctionCall) sobek.Value {
		if p := player(c); p != nil {
			p.setVolume(num(c, 1))
		}
		return sobek.Undefined()
	})
	host.Set("mediaRate", func(c sobek.FunctionCall) sobek.Value {
		if p := player(c); p != nil {
			p.setRate(num(c, 1))
		}
		return sobek.Undefined()
	})
	host.Set("mediaTime", func(c sobek.FunctionCall) sobek.Value {
		if p := player(c); p != nil {
			return vm.ToValue(p.time())
		}
		return vm.ToValue(0)
	})
	host.Set("mediaBuffered", func(c sobek.FunctionCall) sobek.Value {
		if p := player(c); p != nil {
			return vm.ToValue(p.buffered())
		}
		return vm.ToValue(0)
	})
	host.Set("mediaCanPlay", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(media.CanPlay(c.Argument(0).String()))
	})
	host.Set("mediaMayPlay", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.z.mediaMayPlay())
	})
}

// mediaNudge tells media element n's script side something happened to
// it: "insert" (it, or a <source> of it, was put in the document) or
// "src" (its src attribute was set).
func (e *scriptEnv) mediaNudge(n *dom.Node, ev string) {
	if e.mediaHookFn == nil || sobek.IsUndefined(e.mediaHookFn) {
		return
	}
	vm := e.vm
	e.call(e.mediaHookFn, sobek.Undefined(), vm.ToValue(0), vm.ToValue(ev), vm.ToValue(0), e.wrap(n))
}
