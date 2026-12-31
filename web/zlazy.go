package web

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// Images with loading=lazy are fetched once they're near what shows:
// until then layout holds them (dom.Document.Held), and their loads wait
// (scriptEnv.lazyStart).

// lazyNear is how near, in px: Chrome's, on a good connection.
const lazyNear = 1250

// nearImages starts the held images that have come near.
func (e *scriptEnv) nearImages() {
	if len(e.autoSized) > 0 && e.z.page != nil && !e.closed {
		e.autoImages()
	}
	e.choiceImages()
	held := e.d.dom.Held
	if len(held) == 0 || e.z.page == nil || e.closed {
		return
	}
	// (each scroller on the way reaches as far too)
	m := [4]ioMargin{{v: lazyNear}, {v: lazyNear}, {v: lazyNear}, {v: lazyNear}}
	type near struct {
		n *dom.Node
		r [4]float32
	}
	var ns []near
	for n := range held {
		switch {
		case n.Near || !n.Connected():
			delete(held, n)
		case !layout.Lazy(n):
			ns = append(ns, near{n: n})
		default:
			if s := e.seen(n, nil, [4]ioMargin{}, m); s.in {
				ns = append(ns, near{n, s.target})
			}
		}
	}
	slices.SortFunc(ns, func(a, b near) int {
		return cmp.Or(cmp.Compare(a.r[1], b.r[1]), cmp.Compare(a.r[0], b.r[0]))
	})
	for _, x := range ns {
		e.startLazy(x.n)
	}
}

// frameNear is how near an <iframe loading=lazy> is loaded (Chrome's).
const frameNear = 2500

// nearFrames loads the lazy frames that have come near what shows.
func (z *Zero) nearFrames() {
	e := z.scriptsOn()
	m := [4]ioMargin{{v: frameNear}, {v: frameNear}, {v: frameNear}, {v: frameNear}}
	for _, n := range z.frameScan.els {
		f := z.frames[n]
		if f == nil || f.later == nil || z.page == nil {
			continue
		}
		if e == nil || !layout.Lazy(n) || e.seen(n, nil, [4]ioMargin{}, m).in {
			z.frameSource(f) // (it may have been told of another since)
			f.start()
		}
	}
}

// start loads f's source, if that waits.
func (f *zframe) start() {
	if load := f.later; load != nil {
		f.later = nil
		load()
	}
}

// autoImages has the images with sizes=auto go by the widths they've been
// laid out at: another of its sources may do better now.
func (e *scriptEnv) autoImages() {
	for n := range e.autoSized {
		if !n.Connected() || !layout.AutoSized(n) {
			delete(e.autoSized, n)
			if n.Connected() { // (one taken away stays as it was)
				n.AutoLaid = false
			}
			continue
		}
		w, _, ok := e.imgBox(n)
		if !ok || n.AutoLaid && n.AutoW == w {
			continue
		}
		was, _ := e.imgSource(n)
		laid := n.AutoLaid
		n.AutoW, n.AutoLaid = w, true
		if u, _ := e.imgSource(n); laid && n.Near && u != was {
			e.reselect(n, u)
		}
	}
}

// imagesLeft forgets the images in n, gone to another document: they're
// loaded anew there.
func (e *scriptEnv) imagesLeft(n *dom.Node) {
	n.WalkShadow(func(x *dom.Node) bool {
		if x.Started && isImg(x) {
			x.Started, x.Near, x.AutoLaid = false, false, false
			e.decodeEnds(x, false)
			delete(e.imgLoads, x)
			delete(e.imgAt, x)
			delete(e.imgHere, x)
			delete(e.lazyStart, x)
			delete(e.autoSized, x)
			delete(e.choices, x)
		}
		return true
	})
}

// choiceImages has the images with others to choose from choose again,
// when the view has changed: their load events tell of it.
func (e *scriptEnv) choiceImages() {
	if len(e.choices) == 0 || e.z.page == nil || e.closed {
		return
	}
	env := e.z.imageEnv(e.d)
	if at := [3]float64{env.Width, env.Height, env.Scale}; at != e.choseAt {
		first := e.choseAt == [3]float64{}
		if e.choseAt = at; first {
			return
		}
	} else {
		return
	}
	for n, was := range e.choices {
		if !n.Connected() || n.Doc() != e.d.dom {
			delete(e.choices, n) // (put in again, it's chosen for again)
			continue
		}
		if u, _ := e.imgSource(n); u != was && u != "" && (n.Near || !layout.Lazy(n)) {
			e.choices[n] = u
			if _, busy := e.imgLoads[n]; busy {
				e.imgLoad(n)
			} else {
				e.reselect(n, u)
			}
		}
	}
}

// reselect shows n's other source, u, once it's come.
func (e *scriptEnv) reselect(n *dom.Node, u string) {
	e.imgSeq++
	seq := e.imgSeq
	e.imgLoads[n] = seq
	e.z.wantImage(u)
	e.z.imageThen(u, func(_, _ int, ok bool) {
		e.post(func() {
			e.z.imagesCome()
			if e.imgLoads[n] != seq {
				return
			}
			delete(e.imgLoads, n)
			if ok {
				e.fireOn(n, "load", false)
			} else {
				e.fireOn(n, "error", false)
			}
		})
	})
}

// corsState is a crossorigin attribute's: none, anonymous or
// use-credentials.
func corsState(v string, had bool) int {
	switch {
	case !had:
		return 0
	case strings.EqualFold(v, "use-credentials"):
		return 2
	}
	return 1
}

// startLazy loads the held image n's.
func (e *scriptEnv) startLazy(n *dom.Node) {
	n.Near = true
	delete(e.d.dom.Held, n)
	if !n.AutoLaid && layout.AutoSized(n) {
		if w, _, ok := e.imgBox(n); ok {
			n.AutoW, n.AutoLaid = w, true
		}
	}
	if u, _ := e.imgSource(n); u != "" {
		e.z.wantImage(u)
	}
	if f := e.lazyStart[n]; f != nil {
		delete(e.lazyStart, n)
		f()
	}
}

// holdImage says whether the lazy image n, of u, is to wait; start loads
// it when it's near.
func (e *scriptEnv) holdImage(n *dom.Node, u string, start func()) bool {
	if n.Near || !e.d.dom.HoldLazy || !layout.Lazy(n) || e.z.imageHere(u) {
		return false
	}
	if e.lazyStart == nil {
		e.lazyStart = map[*dom.Node]func(){}
	}
	e.lazyStart[n] = start
	return true
}

// imageHere says whether the image at u has come.
func (z *Zero) imageHere(u string) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	return im != nil && im.done
}

// imageKnown says whether the image at u is asked for already (and hasn't
// failed), and whether it's here.
func (z *Zero) imageKnown(u string) (known, here bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	return im != nil && (!im.done || im.w > 0), im != nil && im.done && im.w > 0
}

// wantImage has the image at u fetched for the layout, which was held
// back from it.
func (z *Zero) wantImage(u string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	if im == nil {
		im = z.newImage(u)
	}
	im.layout = true
	if im.done {
		z.imgGen++ // (laid out with it)
		z.notify()
	}
}

// referrerState is the referrerpolicy v is ("" for one that isn't one).
func referrerState(v string) string {
	if v = strings.ToLower(v); referrerPolicies[v] {
		return v
	}
	return ""
}

// pictureMoved has the images choose again that n, an <img> or <source>
// a script put in the <picture> p or took from it, bears on.
func (e *scriptEnv) pictureMoved(n, p *dom.Node) {
	if p == nil || !p.Is(atom.Picture) || e.parsing && !n.Started || e.docOf(n) != e.d.dom {
		return
	}
	switch {
	case n.Is(atom.Img):
		if n.Started || imgAsks(n) {
			e.imgLoad(n)
		}
	case n.Is(atom.Source):
		k := n.Next
		if n.Parent != p {
			k = e.d.dom.RemovedNext
		}
		for ; k != nil; k = k.Next { // (those before it don't look at it)
			if k.Is(atom.Img) {
				k.MarkStyle(false) // (its size may be the source's)
				e.imgLoad(k)
			}
		}
	}
}

// dimension is a width or height attribute's whole number: what digits it
// starts with, as HTML reads one.
func dimension(v string) (int, bool) {
	v = strings.TrimLeft(v, " \t\r\n\f")
	neg := strings.HasPrefix(v, "-")
	if neg || strings.HasPrefix(v, "+") {
		v = v[1:]
	}
	i := 0
	for i < len(v) && v[i] >= '0' && v[i] <= '9' {
		i++
	}
	d, err := strconv.Atoi(v[:i])
	return d, err == nil && d <= maxLong && (!neg || d == 0)
}
