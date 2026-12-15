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
	// mediaShow(el, paused, muted, time, duration, rate, readyState, id):
	// what the element's controls show.
	host.SetOperation("mediaShow", 0, func(c js.Call) js.Value {
		e.mediaShown(e.nodeOf(c.Arg(0)), mediaUI{paused: c.Arg(1).Truthy(), muted: c.Arg(2).Truthy(),
			time: c.Arg(3).ToNumber(), dur: c.Arg(4).ToNumber(), rate: c.Arg(5).ToNumber(),
			ready: int(c.Arg(6).ToInteger()), id: uint64(c.Arg(7).ToInteger())})
		return js.Undefined
	})
	player := func(c js.Call) *mediaPlayer { return e.media[uint64(c.Arg(0).ToInteger())] }
	num := func(c js.Call, i int) float64 { return c.Arg(i).ToNumber() }
	// mediaHook(f): f(id, event, value) hears the players.
	host.SetOperation("mediaHook", 0, func(c js.Call) js.Value {
		e.mediaHookFn = c.Arg(0)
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
	// mediaVideoSize(id): its pictures' size, w × 65536 + h (0: none).
	host.SetOperation("mediaVideoSize", 0, func(c js.Call) js.Value {
		if p := player(c); p != nil {
			w, h := p.videoSize()
			return vm.ToValue(w*65536 + h)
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
func (e *scriptEnv) mediaNudge(n *dom.Node, ev string) { e.mediaNudgeV(n, ev, 0) }

// mediaNudgeV is mediaNudge with a value (a seek's place along the
// controls' track).
func (e *scriptEnv) mediaNudgeV(n *dom.Node, ev string, v float64) {
	if e.mediaHookFn.IsUndefined() {
		return
	}
	e.call(e.mediaHookFn, js.Undefined, e.vm.ToValue(0), js.Str(ev), e.vm.ToValue(v), e.wrap(n))
}
