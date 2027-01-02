package web

// Picture-in-Picture (w3c.github.io/picture-in-picture): a <video>'s
// pictures in a small window of their own, over the others, while its
// page does something else. The page asks, or the user does from the
// video's menu; the app opens the window (ZeroOptions.PictureInPicture;
// package web/pip has one) and shows the PiP it's given.

import (
	_ "embed"
	"math"
	"sync"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

//go:embed zscript_pip.js
var scriptPiP string

// PiP is a page's video in a window of its own. Its methods may be called
// on any goroutine.
type PiP struct {
	z    *Zero // the page's
	env  *scriptEnv
	el   *dom.Node
	done chan struct{}
	once sync.Once

	mu    sync.Mutex
	pl    *mediaPlayer
	state PiPState
	w, h  int // the window's, as the page was last told
	img   *zp.ImageData
	seq   int
}

// PiPState is what a PiP's controls show.
type PiPState struct {
	Playing
	Title string // the page's
	Host  string
}

// State is what the video's doing.
func (p *PiP) State() PiPState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Page is the engine whose page it's from.
func (p *PiP) Page() *Zero { return p.z }

// Done is closed once it's over: the page, or Leave, ended it.
func (p *PiP) Done() <-chan struct{} { return p.done }

// VideoSize is the pictures' size.
func (p *PiP) VideoSize() (w, h int) {
	p.mu.Lock()
	pl := p.pl
	p.mu.Unlock()
	if pl == nil {
		return 0, 0
	}
	return pl.videoSize()
}

// Size is the window's size to begin with.
func (p *PiP) Size() (w, h int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.w, p.h
}

// Picture is the one to show now, nil before there's any. It's for the
// window's goroutine alone; while it plays, ask at each frame.
func (p *PiP) Picture() *zp.ImageData {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pl == nil {
		return p.img
	}
	f := p.pl.frame()
	if f == nil {
		return p.img
	}
	if p.img == nil {
		p.img = &zp.ImageData{}
		p.seq = f.seq - 1
	}
	if f.seq != p.seq {
		p.img.UpdateRGBA(f.w, f.h, f.rgba, nil)
		p.seq = f.seq
	}
	return p.img
}

// Do is MediaAction for the video.
func (p *PiP) Do(a MediaAction, v float64) {
	p.env.post(func() {
		if p.env.pip == p {
			p.env.mediaAction(p.el, a, v)
		}
	})
}

// Resized tells the page the window's size.
func (p *PiP) Resized(w, h int) {
	p.mu.Lock()
	same := w == p.w && h == p.h
	p.mu.Unlock()
	if same || w <= 0 || h <= 0 {
		return
	}
	p.env.post(func() {
		if p.env.pip != p {
			return
		}
		p.mu.Lock()
		p.w, p.h = w, h
		p.mu.Unlock()
		if !p.env.pipHook.IsUndefined() {
			p.env.call(p.env.pipHook, js.Undefined, js.Str("resize"), p.env.wrap(p.el), p.env.vm.ToValue(w), p.env.vm.ToValue(h))
		}
	})
}

// Leave puts the video back in its page (pause: and pauses it).
func (p *PiP) Leave(pause bool) {
	p.env.post(func() {
		if p.env.pip != p {
			return
		}
		if pause {
			if m := p.env.mediaUIs[p.el]; m != nil && !m.paused {
				p.env.mediaNudge(p.el, "ui-toggle")
			}
		}
		p.env.pipLeave()
	})
}

// finish ends it, for the app.
func (p *PiP) finish() {
	p.once.Do(func() { close(p.done) })
	p.mu.Lock()
	if p.pl != nil {
		p.pl.setPiP(false)
	}
	p.mu.Unlock()
}

// setPiP says the player's pictures show in a window of their own,
// wherever the element is.
func (p *mediaPlayer) setPiP(on bool) {
	p.mu.Lock()
	p.pip = on
	p.cond.Broadcast()
	p.mu.Unlock()
}

// told takes what the element says of itself (mediaShown).
func (p *PiP) told(m *mediaUI) {
	pl := p.env.media[m.id]
	s := PiPState{Playing: p.env.playingOf(m)}
	if p.z.cur != nil {
		s.Title = p.z.cur.title
	}
	if u := p.z.pageURL(); u != nil {
		s.Host = u.Host
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state = s
	if pl != p.pl {
		if p.pl != nil {
			p.pl.setPiP(false)
		}
		if p.pl = pl; pl != nil {
			pl.setPiP(true)
		}
	}
}

// pipSize is a window's for w×h pictures: about a quarter of a small
// screen, of their shape.
func pipSize(w, h int) (int, int) {
	const long, short = 480, 320
	k := min(float64(long)/float64(w), float64(short)/float64(h))
	return max(1, int(math.Round(float64(w)*k))), max(1, int(math.Round(float64(h)*k)))
}

// setupPiP runs zscript_pip.js with its operations: pipCheck(video,
// asked) (which uses up the user's press) is why it can't be shown so ("name|message", "" if it can);
// pipEnter(video) shows it: its window's [width, height]; pipLeave() ends
// it; pipElement(document); pipIs(video); pipHook(f): f("leave", video),
// f("resize", video, w, h), f("unload", video).
func (e *scriptEnv) setupPiP() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.SetOperation("pipCheck", 2, func(c js.Call) js.Value {
		why := e.pipCheck(e.nodeOf(c.Arg(0)), c.Arg(1).Truthy())
		if why == "" && c.Arg(1).Truthy() && e.pip == nil {
			e.z.top().consumeActivation()
		}
		return js.Str(why)
	})
	host.SetOperation("pipEnter", 1, func(c js.Call) js.Value {
		w, h := e.pipEnter(e.nodeOf(c.Arg(0)))
		return vm.ToValue([]any{w, h})
	})
	host.SetOperation("pipLeave", 0, func(c js.Call) js.Value {
		e.pipLeave()
		return js.Undefined
	})
	host.SetOperation("pipEnabled", 0, func(c js.Call) js.Value {
		return js.Bool(e.z.top().pipOpen != nil && e.z.featureAllowed("picture-in-picture", true))
	})
	host.SetOperation("pipElement", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil && e.pip != nil && e.pip.el.Doc() == e.docOf(n) {
			return e.wrap(e.pip.el)
		}
		return js.Null
	})
	host.SetOperation("pipIs", 1, func(c js.Call) js.Value {
		return js.Bool(e.pip != nil && e.nodeOf(c.Arg(0)) == e.pip.el)
	})
	host.SetOperation("pipHook", 1, func(c js.Call) js.Value {
		e.pipHook = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	vm.MarkBuiltin("pip")
	e.builtin("pip", scriptPiP)
	e.handlerProps(e.protos["HTMLVideoElement"], "enterpictureinpicture leavepictureinpicture")
}

// pipCheck is why video n can't go into a window of its own; asked: a
// script asks, not the user.
func (e *scriptEnv) pipCheck(n *dom.Node, asked bool) string {
	switch m := e.mediaUIs[n]; {
	case n == nil || !e.fullyActive():
		return "InvalidStateError|Document is detached"
	case asked && !e.useFeature("picture-in-picture", true) || !asked && !e.z.featureAllowed("picture-in-picture", true):
		return `SecurityError|Access to the feature "picture-in-picture" is disallowed by permissions policy.`
	case e.z.top().pipOpen == nil:
		return "NotSupportedError|Picture-in-Picture is not available."
	case m == nil || m.ready < 1:
		return "InvalidStateError|Metadata for the video element are not loaded yet."
	case e.media[m.id] == nil || !e.media[m.id].pictures():
		return "InvalidStateError|The video element has no video track."
	case asked && n.HasAttr("disablepictureinpicture"):
		return `InvalidStateError|"disablePictureInPicture" attribute is present.`
	case asked && e.pip == nil && !e.z.activated():
		return "NotAllowedError|Must be handling a user gesture if there isn't already an element in Picture-in-Picture."
	}
	return ""
}

// pictures says whether what p plays has any.
func (p *mediaPlayer) pictures() bool {
	if w, _ := p.videoSize(); w > 0 {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, t := range p.tracks {
		if t.Video {
			return true
		}
	}
	return p.live != nil
}

// pipEnter puts video n in its own window (pipCheck says it may be), and
// gives the window's size.
func (e *scriptEnv) pipEnter(n *dom.Node) (w, h int) {
	top := e.z.top()
	if e.pip != nil {
		e.pipLeave()
	}
	top.eachEnv(func(o *scriptEnv) {
		if o.pip != nil { // (one to a page)
			o.pipLeave()
		}
	})
	m := e.mediaUIs[n]
	if m == nil {
		return 0, 0
	}
	p := &PiP{z: top, env: e, el: n, done: make(chan struct{})}
	vw, vh := 0, 0
	if pl := e.media[m.id]; pl != nil {
		vw, vh = pl.videoSize()
	}
	if vw <= 0 || vh <= 0 {
		vw, vh = 16, 9
	}
	p.w, p.h = pipSize(vw, vh)
	e.pip = p
	p.told(m)
	n.SetStateReach(dom.PictureInPicture, true, false, false, false, false, true)
	e.z.restyled()
	top.pipOpen(p)
	return p.w, p.h
}

// pipLeave ends e's document's, if it has one.
func (e *scriptEnv) pipLeave() {
	p := e.pip
	if p == nil {
		return
	}
	e.pip = nil
	p.finish()
	p.el.SetStateReach(dom.PictureInPicture, false, false, false, false, false, true)
	e.z.restyled()
	if !e.pipHook.IsUndefined() {
		e.call(e.pipHook, js.Undefined, js.Str("leave"), e.wrap(p.el))
	}
	// (one that's been taken out of the document, and played on)
	if !p.el.Connected() {
		e.mediaNudge(p.el, "remove")
	}
}

// pipClosed ends it as its document goes (no event: there's nobody to
// hear it).
func (e *scriptEnv) pipClosed() {
	p := e.pip
	if p == nil {
		return
	}
	e.pip = nil
	p.finish()
	if !e.pipHook.IsUndefined() {
		e.call(e.pipHook, js.Undefined, js.Str("unload"), e.wrap(p.el))
	}
}

// pipToggle is the video menu's item.
func (e *scriptEnv) pipToggle(n *dom.Node) {
	if e.pip != nil && e.pip.el == n {
		e.pipLeave()
	} else if e.pipCheck(n, false) == "" && !e.pipHook.IsUndefined() {
		e.call(e.pipHook, js.Undefined, js.Str("enter"), e.wrap(n))
	}
}

// pipMenuVideo is the video at the pointer that may go into a window of
// its own, or be put back (in).
func (z *Zero) pipMenuVideo() (e *scriptEnv, n *dom.Node, in bool) {
	if e = z.scriptsOn(); e == nil || z.page == nil {
		return nil, nil, false
	}
	if n, _ = z.hitAt(z.px, z.py); n == nil || !n.Is(atom.Video) || e.pipCheck(n, false) != "" {
		return nil, nil, false
	}
	return e, n, e.pip != nil && e.pip.el == n
}

// paintAway covers a video that's in a window of its own.
func paintAway(pt *zp.Painter, w, h float32) {
	pt.Rect(0, 0, w, h, zp.RGB(24, 24, 27))
	s := "Playing in picture-in-picture"
	st := zp.TextStyle{Color: zp.RGB(190, 190, 198), Font: "sans-serif", Size: 14}
	if tw, th := pt.MeasureText(s, st); tw < w-16 && th < h {
		pt.Text((w-tw)/2, (h-th)/2, s, st)
	}
}
