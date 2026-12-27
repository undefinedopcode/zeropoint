package web

// Media elements' controls (the controls attribute): a bar with a play
// button, the time, a track to seek along and a mute button, drawn by
// the engine as a browser draws its own. An <audio> is the bar; a
// <video>'s is along the bottom of its picture. What the bar shows is
// what the element's script side last told the engine (mediaShow), and
// a click on it goes back there (mediaNudge: "ui-toggle", "ui-seek",
// "ui-mute"), so it does what play(), pause(), currentTime and muted do.

import (
	"fmt"
	"math"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"golang.org/x/net/html/atom"
)

// mediaUI is a media element's state, as its controls show it.
type mediaUI struct {
	paused, muted bool
	time, dur     float64 // seconds (dur NaN: not known)
	rate          float64
	ready         int       // readyState
	at            time.Time // when time was told
	id            uint64    // its player, if any
	played        bool      // it's played (a <video> shows its pictures, not its poster)
	loud          bool      // it's played with its sound on
	begun         time.Time // when it last started playing
	sized         bool      // its pictures' size is known (and laid out by)
}

// now is the time to show: what was told, moved on while playing.
func (m *mediaUI) now() float64 {
	t := m.time
	if !m.paused && m.ready >= 3 {
		t += time.Since(m.at).Seconds() * m.rate
	}
	if m.dur > 0 && !math.IsInf(m.dur, 0) {
		t = min(t, m.dur)
	}
	return max(t, 0)
}

// mediaShown keeps what a media element's script side says of it, and
// asks for a frame if that shows.
func (e *scriptEnv) mediaShown(n *dom.Node, m mediaUI) {
	if n == nil {
		return
	}
	if e.mediaUIs == nil {
		e.mediaUIs = map[*dom.Node]*mediaUI{}
	}
	m.at = time.Now()
	if old := e.mediaUIs[n]; old != nil && old.id == m.id {
		m.played, m.sized = old.played, old.sized
	}
	m.played = m.played || !m.paused
	if old := e.mediaUIs[n]; old != nil {
		m.loud, m.begun = old.loud, old.begun
		if old.paused && !m.paused {
			m.begun = m.at
		}
	} else if !m.paused {
		m.begun = m.at
	}
	m.loud = m.loud || !m.paused && !m.muted
	defer e.z.playingChanged()
	if e.pip != nil && e.pip.el == n {
		e.pip.told(&m)
	}
	e.mediaUIs[n] = &m
	if t := e.audio.taps[n]; t != nil {
		if p := e.media[m.id]; p != nil {
			p.setTap(t) // (its sound's a graph's)
		}
	}
	if n.Is(atom.Video) && !m.sized {
		if p := e.media[m.id]; p != nil {
			if w, _ := p.videoSize(); w > 0 {
				// Its size is known: it's laid out again, by it.
				m.sized = true
				e.d.needs.add(dueLayout)
			}
		}
	}
	if n.HasAttr("controls") || n.Is(atom.Video) {
		e.z.restyled()
	}
}

// mediaBar is where the controls' parts are in a w×h content box: the
// bar, the play button, the time, the track and the mute button (x, y,
// w, h each; a zero width: not shown).
type mediaBar struct {
	bar, play, clock, track, mute [4]float32
	video                         bool
}

func mediaBarIn(w, h float32, video bool) mediaBar {
	var b mediaBar
	b.video = video
	bh := min(h, 54)
	if video {
		bh = min(h, 40)
	}
	b.bar = [4]float32{0, h - bh, w, bh}
	cy := h - bh/2
	x := float32(8)
	b.play = [4]float32{x, cy - 16, 32, 32}
	x += 36
	right := w - 8
	if w >= 120 {
		b.mute = [4]float32{right - 32, cy - 16, 32, 32}
		right -= 36
	}
	if right-x >= 150 {
		b.clock = [4]float32{x, cy - 10, 84, 20}
		x += 88
	}
	if right-x >= 24 {
		b.track = [4]float32{x + 4, cy - 8, right - x - 8, 16}
	}
	return b
}

func inRect(r [4]float32, x, y float32) bool {
	return r[2] > 0 && x >= r[0] && x < r[0]+r[2] && y >= r[1] && y < r[1]+r[3]
}

var (
	iconMediaPlay  = zp.MustIcon(zp.PathIcon(24, 0, "M8 5.5v13l10.5-6.5z"))
	iconMediaPause = zp.MustIcon(zp.PathIcon(24, 0, "M7 5h3.5v14H7z", "M13.5 5H17v14h-3.5z"))
	iconMediaSound = zp.MustIcon(zp.PathIcon(24, 2, "M4 9.5h3.5L12 5.5v13l-4.5-4H4z", "M15.5 9a4 4 0 0 1 0 6", "M18 6.5a7.5 7.5 0 0 1 0 11"))
	iconMediaMuted = zp.MustIcon(zp.PathIcon(24, 2, "M4 9.5h3.5L12 5.5v13l-4.5-4H4z", "M16 9.5l5 5", "M21 9.5l-5 5"))
)

// mediaClock is a time as players show it: m:ss, or h:mm:ss.
func mediaClock(t float64) string {
	if math.IsNaN(t) || math.IsInf(t, 0) || t < 0 {
		t = 0
	}
	s := int(t)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// PaintMedia paints a media element's controls (layout.PaintMedia).
func (p zeroPaint) PaintMedia(n *dom.Node, pt *zp.Painter, x, y float32) {
	z := p.z
	w, h := pt.Size()
	if z.mediaRects == nil {
		z.mediaRects = map[*dom.Node][4]float32{}
	}
	z.mediaRects[n] = [4]float32{x, y, w, h}
	m := &mediaUI{paused: true, dur: math.NaN(), rate: 1}
	if e := z.scriptsOn(); e != nil && e.mediaUIs[n] != nil {
		m = e.mediaUIs[n]
	}
	if !m.paused && m.ready >= 3 && n.Is(atom.Video) {
		pt.Animate() // (its pictures move on)
	}
	video := n.Is(atom.Video)
	b := mediaBarIn(w, h, video)
	if e := z.scriptsOn(); e != nil && e.pip != nil && e.pip.el == n {
		paintAway(pt, w, h)
	} else if video {
		// Its text tracks' cues, above its controls.
		above := h
		if n.HasAttr("controls") {
			above = b.bar[1]
		}
		p.paintCues(n, pt, w, h, above)
	}
	if !n.HasAttr("controls") {
		return
	}
	fg, track, played := zp.RGB(32, 33, 36), zp.RGBA(0, 0, 0, 0.18), zp.RGB(32, 33, 36)
	if video {
		fg, track, played = zp.RGB(255, 255, 255), zp.RGBA(255, 255, 255, 0.35), zp.RGB(255, 255, 255)
		pt.Rect(b.bar[0], b.bar[1], b.bar[2], b.bar[3], zp.RGBA(0, 0, 0, 0.45))
	} else {
		r := b.bar[3] / 2
		pt.Box(b.bar[0], b.bar[1], b.bar[2], b.bar[3], zp.BoxStyle{Fill: zp.RGB(241, 243, 244), Radius: [4]float32{r, r, r, r}})
	}
	ic := iconMediaPause
	if m.paused {
		ic = iconMediaPlay
	}
	pt.Icon(ic, b.play[0]+4, b.play[1]+4, 24, fg)
	t := m.now()
	if b.clock[2] > 0 {
		s := mediaClock(t)
		if m.dur > 0 && !math.IsInf(m.dur, 0) {
			s += " / " + mediaClock(m.dur)
		}
		st := zp.TextStyle{Color: fg, Font: "sans-serif", Size: 13}
		_, th := pt.MeasureText(s, st)
		pt.Text(b.clock[0], b.clock[1]+(b.clock[3]-th)/2, s, st)
	}
	if b.track[2] > 0 {
		tx, tw, ty := b.track[0], b.track[2], b.track[1]+b.track[3]/2
		pt.Box(tx, ty-2, tw, 4, zp.BoxStyle{Fill: track, Radius: [4]float32{2, 2, 2, 2}})
		if m.dur > 0 && !math.IsInf(m.dur, 0) {
			at := tw * float32(min(t/m.dur, 1))
			pt.Box(tx, ty-2, at, 4, zp.BoxStyle{Fill: played, Radius: [4]float32{2, 2, 2, 2}})
			pt.Box(tx+at-6, ty-6, 12, 12, zp.BoxStyle{Fill: played, Radius: [4]float32{6, 6, 6, 6}})
		}
	}
	if b.mute[2] > 0 {
		ic := iconMediaSound
		if m.muted {
			ic = iconMediaMuted
		}
		pt.Icon(ic, b.mute[0]+4, b.mute[1]+4, 24, fg)
	}
	if !m.paused && m.ready >= 3 {
		pt.Animate() // (the time moves on)
	}
}

// mediaClick acts on a click on media element n's controls, at the
// pointer: true if it was theirs.
func (z *Zero) mediaClick(n *dom.Node) bool {
	e := z.scriptsOn()
	if e == nil || !n.HasAttr("controls") || z.page == nil {
		return false
	}
	// Where its content box is in the view: as it was last painted,
	// else as it's laid out.
	r, ok := z.mediaRects[n]
	if !ok {
		hit, box := z.hitAt(z.px, z.py)
		if hit != n || box == nil {
			return false
		}
		cx, cy, cw, ch := box.ContentBox()
		r = [4]float32{cx - z.scrollX, cy - z.scrollY, cw, ch}
	}
	x, y := z.px-r[0], z.py-r[1]
	b := mediaBarIn(r[2], r[3], n.Is(atom.Video))
	switch {
	case inRect(b.play, x, y):
		e.mediaNudgeV(n, "ui-toggle", 0)
	case inRect(b.mute, x, y):
		e.mediaNudgeV(n, "ui-mute", 0)
	case b.track[2] > 0 && x >= b.track[0] && x < b.track[0]+b.track[2] && inRect(b.bar, x, y):
		e.mediaNudgeV(n, "ui-seek", float64((x-b.track[0])/b.track[2]))
	case inRect(b.bar, x, y):
		return true // (the bar's, between its parts)
	case b.video:
		e.mediaNudgeV(n, "ui-toggle", 0) // (a click on the picture plays or pauses)
	default:
		return false
	}
	z.restyled()
	return true
}

// videoAt is the player of the <video> whose frames are at u (a
// layout.VideoURL), and what its element says of it.
func (z *Zero) videoAt(u string) (*mediaPlayer, *mediaUI, *dom.Node) {
	e := z.scriptsOn()
	if e == nil {
		return nil, nil, nil
	}
	for n, m := range e.mediaUIs {
		if n.Is(atom.Video) && layout.VideoURL(n) == u {
			return e.media[m.id], m, n
		}
	}
	return nil, nil, nil
}

// videoNatural is a video's pictures' size, once it's known.
func (z *Zero) videoNatural(u string) (w, h int, ok bool) {
	p, _, _ := z.videoAt(u)
	if p == nil {
		return 0, 0, false
	}
	w, h = p.videoSize()
	return w, h, w > 0 && h > 0
}

// MediaFrame says whether a <video> shows a picture (else its poster):
// once it has one, unless it has a poster and hasn't played
// (layout.PaintMedia).
func (p zeroPaint) MediaFrame(n *dom.Node) bool {
	pl, m, _ := p.z.videoAt(layout.VideoURL(n))
	if pl == nil || pl.frame() == nil {
		return false
	}
	return !n.HasAttr("poster") || m.played
}

// videoImage is the picture a <video> shows, as canvases draw it
// (drawImage(video)), and whether it's from another origin; ok false:
// it has none yet.
func (e *scriptEnv) videoImage(n *dom.Node) (img canvas2d.Image, foreign, ok bool) {
	m := e.mediaUIs[n]
	if m == nil || m.ready < 2 {
		return img, false, false
	}
	p := e.media[m.id]
	if p == nil {
		return img, false, false
	}
	f := p.firstFrame()
	if f == nil || f.w <= 0 || f.h <= 0 {
		return img, false, false
	}
	src := n.Attr("src")
	if src == "" {
		for k := n.FirstChild; k != nil; k = k.Next {
			if k.Type == dom.ElementNode && k.Is(atom.Source) && k.HasAttr("src") {
				src = k.Attr("src")
				break
			}
		}
	}
	return canvas2d.Image{W: f.w, H: f.h, Pix: f.rgba}, src != "" && e.crossOrigin(e.z.resolve(src)), true
}
