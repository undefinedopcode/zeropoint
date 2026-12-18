//go:build !sobek

package web

import (
	"image"
	"strconv"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// A canvas's control transferred (transferControlToOffscreen): the
// element is a placeholder, showing what's drawn on an OffscreenCanvas
// that may go to a worker. What's drawn there is committed, after each
// of its realm's tasks (and animation frames), as a frame the
// placeholder's page then shows: a copy, made on the drawing thread and
// put in the element's bitmap on the page's.

// canvasLink is a placeholder and the OffscreenCanvas drawing for it.
type canvasLink struct {
	id   uint64
	page *scriptEnv // the placeholder's
	n    *dom.Node  // the placeholder

	mu      sync.Mutex
	src     *scriptEnv // where the OffscreenCanvas is now (nil: on its way)
	srcN    *dom.Node  // its element there
	pix     []byte     // the frame committed, not yet shown
	w, h    int
	pending bool // a frame's on its way to the page
}

var canvasLinks = struct {
	sync.Mutex
	m    map[uint64]*canvasLink
	next uint64
}{m: map[uint64]*canvasLink{}}

func canvasLinkByID(id uint64) *canvasLink {
	canvasLinks.Lock()
	defer canvasLinks.Unlock()
	return canvasLinks.m[id]
}

// canvasRef stands for an OffscreenCanvas in a packet's data: its link
// (0: none, a canvas of its own) and size. Its pixels don't go with it
// (Chrome's don't either: what arrives is clear).
type canvasRef struct {
	link uint64
	w, h int
}

// setupOffscreen adds the operations transferring a canvas's control.
func (e *scriptEnv) setupOffscreen(host *js.Object) {
	vm := e.vm
	// canvasPlaceholder(el) → the link of a placeholder's control.
	host.SetOperation("canvasPlaceholder", 1, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			panic(vm.TypeError("not a canvas"))
		}
		canvasLinks.Lock()
		canvasLinks.next++
		l := &canvasLink{id: canvasLinks.next, page: e, n: n}
		canvasLinks.m[l.id] = l
		canvasLinks.Unlock()
		return js.Float(float64(l.id))
	})
	// canvasAttach(el, link): el (an OffscreenCanvas's) draws for link.
	host.SetOperation("canvasAttach", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		l := canvasLinkByID(uint64(c.Arg(1).ToInteger()))
		if n == nil || l == nil {
			return js.Undefined
		}
		l.mu.Lock()
		l.src, l.srcN = e, n
		l.mu.Unlock()
		e.offscreen = append(e.offscreen, l)
		return js.Undefined
	})
	// canvasHooks(canvasIn): makes an OffscreenCanvas that came in a
	// message.
	host.SetOperation("canvasHooks", 1, func(c js.Call) js.Value {
		e.canvasInFn = c.Arg(0)
		return js.Undefined
	})
}

// canvasOut is what an OffscreenCanvas in a transfer list goes as: its
// link leaves this realm with it.
func (e *scriptEnv) canvasOut(link uint64, w, h int) canvasRef {
	if l := canvasLinkByID(link); l != nil {
		e.commitCanvases() // (what it drew here is shown first)
		l.mu.Lock()
		if l.src == e {
			l.src, l.srcN = nil, nil
		}
		l.mu.Unlock()
		e.dropLink(l)
	}
	return canvasRef{link: link, w: w, h: h}
}

func (e *scriptEnv) dropLink(l *canvasLink) {
	for i, x := range e.offscreen {
		if x == l {
			e.offscreen = append(e.offscreen[:i], e.offscreen[i+1:]...)
			return
		}
	}
}

// canvasIn makes an OffscreenCanvas that arrived (its link attached to
// it by the script's hook).
func (e *scriptEnv) canvasIn(r canvasRef) (js.Value, error) {
	if e.canvasInFn.IsUndefined() {
		return js.Undefined, &js.CloneError{What: "An OffscreenCanvas"}
	}
	return e.call(e.canvasInFn, js.Undefined, js.Int(r.w), js.Int(r.h), js.Float(float64(r.link))), nil
}

// commitCanvases commits the frames drawn on the realm's OffscreenCanvases
// that are placeholders' (e's thread).
func (e *scriptEnv) commitCanvases() {
	for _, l := range e.offscreen {
		ce := e.canvas(l.srcN, false)
		if ce == nil {
			continue
		}
		ce.gl.frameAsync()
		b := ce.bmp
		l.mu.Lock()
		if b.Dirty.Empty() && b.W == l.w && b.H == l.h {
			l.mu.Unlock()
			continue
		}
		l.pix = append(l.pix[:0], b.Pix...)
		l.w, l.h = b.W, b.H
		send := !l.pending
		l.pending = true
		l.mu.Unlock()
		b.Dirty = image.Rectangle{} // (its element's never painted itself)
		if send {
			page := l.page
			page.post(func() { page.showFrame(l) })
		}
	}
}

// showFrame puts l's frame in its placeholder (the page's thread).
func (e *scriptEnv) showFrame(l *canvasLink) {
	l.mu.Lock()
	pix, w, h := l.pix, l.w, l.h
	l.pix, l.pending = nil, false
	l.mu.Unlock()
	if pix == nil {
		return
	}
	n := l.n
	if cw, ch := layout.CanvasSize(n); cw != w || ch != h {
		n.SetAttr("width", strconv.Itoa(w))
		n.SetAttr("height", strconv.Itoa(h))
		e.changed(n)
		e.canvasResized(n)
	}
	ce := e.canvas(n, true)
	if ce.bmp.W != w || ce.bmp.H != h {
		e.canvasResized(n)
		if ce.bmp.W != w || ce.bmp.H != h {
			return
		}
	}
	copy(ce.bmp.Pix, pix)
	ce.bmp.Dirty = image.Rect(0, 0, w, h)
	e.canvasDrawn(ce)
}

// afterTask is what's done after each task (and animation frame): the
// frames drawn for placeholders committed.
func (e *scriptEnv) afterTask() {
	if len(e.offscreen) > 0 {
		e.commitCanvases()
	}
}
