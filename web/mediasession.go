package web

// What a page is playing, for the desktop's player controls and media
// keys: its media elements that make a sound, and what it says of them
// (the Media Session API, w3c.github.io/mediasession). ZeroOptions.
// NowPlaying hears it; Zero.MediaAction does what the desktop asks.
// web/nowplaying joins the two to desktop.MediaPlayer.

import (
	"context"
	_ "embed"
	"fmt"
	"image"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

//go:embed zscript_mediasession.js
var scriptMediaSession string

// Playing is what a page is playing.
type Playing struct {
	Title, Artist, Album string
	Art                  string // its picture's address ("": none)
	URL                  string // the page's
	Paused               bool
	// Position is how far in it was At, in seconds, going on at Rate
	// (unless Paused); Duration 0: not known, or without an end.
	Position, Duration, Rate float64
	At                       time.Time
	// What MediaAction can do besides play and pause.
	CanSeek, CanNext, CanPrevious bool
}

// Now is how far in it is, in seconds.
func (p Playing) Now() float64 {
	t := p.Position
	if !p.Paused {
		t += time.Since(p.At).Seconds() * p.Rate
	}
	if p.Duration > 0 {
		t = min(t, p.Duration)
	}
	return max(t, 0)
}

// MediaAction is something the desktop's controls ask of a page's media.
type MediaAction string

const (
	MediaPlay     MediaAction = "play"
	MediaPause    MediaAction = "pause"
	MediaStop     MediaAction = "stop"
	MediaNext     MediaAction = "nexttrack"
	MediaPrevious MediaAction = "previoustrack"
	MediaSeekBy   MediaAction = "seekforward" // by v seconds (backward if negative)
	MediaSeekTo   MediaAction = "seekto"      // to v seconds
)

// mediaSaid is what a document's navigator.mediaSession has been told.
type mediaSaid struct {
	title, artist, album, art string
	state                     string
	actions                   map[string]bool
	dur, pos, rate            float64 // (dur -1: no position told)
	at                        time.Time
	hook                      js.Value
}

// setupMediaSession runs zscript_mediasession.js with its operations.
func (e *scriptEnv) setupMediaSession() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	host := e.hostObj
	s := &e.mediaSaid
	s.dur, s.rate = -1, 1
	host.SetOperation("msSet", 9, func(c js.Call) js.Value {
		a := jsArgs(c)
		s.title, s.artist, s.album, s.art, s.state = a.str(0), a.str(1), a.str(2), bestArt(a.str(3)), a.str(4)
		s.actions = map[string]bool{}
		for _, x := range strings.Fields(a.str(5)) {
			s.actions[x] = true
		}
		if dur, pos, rate := a.num(6), a.num(7), a.num(8); dur != s.dur || pos != s.pos || rate != s.rate {
			s.dur, s.pos, s.rate, s.at = dur, pos, rate, time.Now()
		}
		e.z.playingChanged()
		return js.Undefined
	})
	host.SetOperation("msHook", 1, func(c js.Call) js.Value {
		s.hook = c.Arg(0)
		return js.Undefined
	})
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("mediasession")
	e.builtin("mediasession", scriptMediaSession)
}

// bestArt is the picture to show of a MediaMetadata's (lines of
// "sizes|address"): the smallest of 256 pixels or more, else the largest;
// those that don't say, the last resort.
func bestArt(list string) string {
	best, bestW := "", 0
	for _, l := range strings.Split(list, "\n") {
		sizes, src, _ := strings.Cut(l, "|")
		w := 0
		for _, s := range strings.Fields(strings.ToLower(sizes)) {
			var x, y int
			if s == "any" {
				w = max(w, 512)
			} else if n, _ := fmt.Sscanf(s, "%dx%d", &x, &y); n == 2 {
				w = max(w, x)
			}
		}
		better := w > bestW
		if bestW >= 256 {
			better = w >= 256 && w < bestW
		}
		if src != "" && (best == "" || better) {
			best, bestW = src, w
		}
	}
	return best
}

// playingEl is the media element the page's controls are for: the last
// to start playing (of those that may be heard, and aren't a blip), and
// its document's scripts.
func (z *Zero) playingEl() (*scriptEnv, *dom.Node, *mediaUI) {
	var env *scriptEnv
	var el *dom.Node
	var ui *mediaUI
	z.eachEnv(func(e *scriptEnv) {
		for n, m := range e.mediaUIs {
			if m.id == 0 || !m.loud || !(m.dur >= 5) || ui != nil && !m.begun.After(ui.begun) {
				continue
			}
			if p := e.media[m.id]; p == nil || !p.sounds() {
				continue
			}
			env, el, ui = e, n, m
		}
	})
	return env, el, ui
}

// sounds says whether what p plays has sound (true till it's known), and
// is a recording: a live stream's (a call's) isn't for player controls.
func (p *mediaPlayer) sounds() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.live != nil {
		return false
	}
	for _, t := range p.tracks {
		if !t.Video {
			return true
		}
	}
	return len(p.tracks) == 0
}

// playingChanged tells ZeroOptions.NowPlaying what's playing, if that's
// changed other than by going on.
func (z *Zero) playingChanged() {
	z = z.top()
	if z.nowPlaying == nil {
		return
	}
	e, now := z.playing()
	z.nowEnv.Store(e)
	was := z.nowWas
	if e == nil {
		if was != nil {
			z.nowWas = nil
			z.nowPlaying(z, nil)
		}
		return
	}
	if was != nil {
		same := now
		same.Position, same.At = was.Position, was.At
		if same == *was && math.Abs(now.Now()-was.Now()) < 1 {
			return
		}
	}
	z.nowWas = &now
	told := now
	z.nowPlaying(z, &told)
}

// playing is what the page is playing, and its document's scripts (nil:
// nothing).
func (z *Zero) playing() (*scriptEnv, Playing) {
	e, _, m := z.playingEl()
	if m == nil {
		return nil, Playing{}
	}
	return e, e.playingOf(m)
}

// playingOf is what's told of a media element of e's (m).
func (e *scriptEnv) playingOf(m *mediaUI) Playing {
	z, s := e.z.top(), &e.mediaSaid
	p := Playing{Title: s.title, Artist: s.artist, Album: s.album, Art: s.art, Paused: m.paused,
		Position: m.now(), Duration: m.dur, Rate: m.rate, At: time.Now(),
		CanSeek: true, CanNext: s.actions["nexttrack"], CanPrevious: s.actions["previoustrack"]}
	if m.ready < 3 { // (waiting for more)
		p.Rate = 0
	}
	if s.state == "playing" {
		p.Paused = false
	}
	if s.dur >= 0 {
		p.Duration, p.Position, p.At, p.Rate = s.dur, s.pos, s.at, s.rate
		if m.paused || m.ready < 3 {
			p.Rate = 0
		}
	}
	if math.IsInf(p.Duration, 0) || math.IsNaN(p.Duration) {
		p.Duration, p.CanSeek = 0, s.actions["seekto"]
	}
	if u := z.pageURL(); u != nil {
		p.URL = u.String()
		if p.Title == "" {
			if z.cur != nil {
				p.Title = z.cur.title
			}
			if p.Artist == "" {
				p.Artist = u.Host
			}
		}
	}
	return p
}

// MediaAction does what a player control or media key asks of what the
// page is playing: the page's handler for it, if it has one, else the
// media element itself. v is MediaSeekBy's and MediaSeekTo's. It may be
// called on any goroutine.
func (z *Zero) MediaAction(a MediaAction, v float64) {
	if e := z.nowEnv.Load(); e != nil {
		e.post(func() {
			if e, el, m := z.playingEl(); m != nil {
				e.mediaAction(el, a, v)
			}
		})
	}
}

func (e *scriptEnv) mediaAction(el *dom.Node, a MediaAction, v float64) {
	m := e.mediaUIs[el]
	if m == nil {
		return
	}
	e.z.userActivated() // (as a press on the page's own button)
	name, arg := string(a), v
	if a == MediaSeekBy && v < 0 {
		name, arg = "seekbackward", -v
	}
	s := &e.mediaSaid
	if s.actions[name] && !s.hook.IsUndefined() {
		if e.call(s.hook, js.Undefined, js.Str(name), e.vm.ToValue(arg)).Truthy() {
			return
		}
	}
	switch a {
	case MediaPlay, MediaPause:
		if m.paused == (a == MediaPlay) {
			e.mediaNudge(el, "ui-toggle")
		}
	case MediaStop:
		if !m.paused {
			e.mediaNudge(el, "ui-toggle")
		}
	case MediaSeekBy:
		e.mediaNudgeV(el, "ui-time", m.now()+v)
	case MediaSeekTo:
		e.mediaNudgeV(el, "ui-time", v)
	}
}

// Artwork fetches a picture of the page's (Playing.Art), as the page
// would. It blocks: not for the page's goroutine.
func (z *Zero) Artwork(ctx context.Context, address, page string) image.Image {
	from, _ := url.Parse(page)
	return z.pictureAt(ctx, from, address, 512)
}
