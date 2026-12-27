// Package nowplaying shows what web pages are playing in the desktop's
// player controls (MPRIS; a Mac's Now Playing), and has its media keys
// work them: a page's title, artist and picture, play and pause, seeking
// and the next track, as far as the page can.
//
// An app has one Hub for all its pages: give each engine
// ZeroOptions.NowPlaying: hub.Changed.
package nowplaying

import (
	"context"
	"fmt"
	"hash/fnv"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/desktop"
	"github.com/undefinedopcode/zeropoint/web"
)

// Hub is an app's pages' one player: of those with something to play,
// the last to start (the one paused last, when none is playing).
type Hub struct {
	name, identity, entry string
	raise                 func(*web.Zero)

	mu      sync.Mutex
	pages   map[*web.Zero]*page
	cur     *web.Zero
	seq     int
	running bool
	closed  bool
	done    chan struct{} // closed when run ends
	wake    chan struct{}
}

type page struct {
	web.Playing
	seq int // greater: started later
}

// linger is how long the player stays with nothing to play: the page may
// be on its way to its next track.
const linger = 3 * time.Second

// New is a Hub for an app: its name on the bus, the one the desktop shows
// ("Zero Web") and its .desktop file's (no extension). raise, if it isn't
// nil, brings a page to the front; it's called on a goroutine of the
// hub's.
func New(name, identity, desktopEntry string, raise func(*web.Zero)) *Hub {
	return &Hub{name: name, identity: identity, entry: desktopEntry, raise: raise,
		pages: map[*web.Zero]*page{}, wake: make(chan struct{}, 1)}
}

// Changed is for ZeroOptions.NowPlaying.
func (h *Hub) Changed(z *web.Zero, p *web.Playing) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	if p == nil {
		delete(h.pages, z)
	} else {
		old := h.pages[z]
		pg := &page{Playing: *p}
		if old != nil {
			pg.seq = old.seq
		}
		if old == nil || old.Paused && !p.Paused {
			h.seq++
			pg.seq = h.seq
		}
		h.pages[z] = pg
	}
	h.pick()
	if !h.running && h.cur != nil {
		h.running, h.done = true, make(chan struct{})
		go h.run(h.done)
	}
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// Close takes the player off the desktop, waiting a moment for it to go.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed, h.cur = true, nil
	clear(h.pages)
	done := h.done
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// pick chooses the page the player's for.
func (h *Hub) pick() {
	var best *page
	h.cur = nil
	for z, p := range h.pages {
		if best == nil || !p.Paused && best.Paused || p.Paused == best.Paused && p.seq > best.seq {
			best, h.cur = p, z
		}
	}
}

func (h *Hub) now() (*web.Zero, web.Playing, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cur == nil {
		return nil, web.Playing{}, h.closed
	}
	return h.cur, h.pages[h.cur].Playing, h.closed
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// run keeps the desktop's player till there's been nothing to play for a
// while.
func (h *Hub) run(done chan struct{}) {
	defer close(done)
	var pl *desktop.MediaPlayer
	var was web.Playing
	var wasZ *web.Zero
	art := newArt(h.wake)
	defer art.close()
	defer func() {
		if pl != nil {
			pl.Close()
		}
	}()
	for {
		z, p, closed := h.now()
		if z == nil {
			if !closed {
				if pl != nil {
					pl.Set(desktop.MediaState{Volume: 1})
				}
				wasZ = nil
				select {
				case <-h.wake:
					continue
				case <-time.After(linger):
				}
			}
			h.mu.Lock()
			if h.cur == nil {
				h.running = false
				h.mu.Unlock()
				return
			}
			h.mu.Unlock()
			continue
		}
		if pl == nil {
			var err error
			if pl, err = desktop.NewMediaPlayer(desktop.MediaPlayerOptions{Name: h.name, Identity: h.identity, DesktopEntry: h.entry,
				Position: func() time.Duration { _, p, _ := h.now(); return secs(p.Now()) },
				Command:  h.command}); err != nil {
				return // (no desktop to show it: running stays, so it isn't tried again)
			}
		}
		st := desktop.MediaState{Status: desktop.Playing, Volume: 1, CanPlay: true, CanPause: true,
			CanSeek: p.CanSeek, CanNext: p.CanNext, CanPrevious: p.CanPrevious, CanRaise: h.raise != nil}
		if p.Paused {
			st.Status = desktop.Paused
		}
		id := fmt.Sprintf("%p %s\n%s\n%s\n%s\n%v", z, p.URL, p.Title, p.Artist, p.Album, p.Duration)
		st.Track = &desktop.Track{ID: id, Title: p.Title, Album: p.Album, Length: secs(p.Duration), URL: p.URL, ArtURL: art.of(z, p)}
		if p.Artist != "" {
			st.Track.Artist = []string{p.Artist}
		}
		pl.Set(st)
		if d := p.Now() - was.Now(); wasZ != z || d > 1 || d < -1 {
			pl.Seeked(secs(p.Now()))
		}
		wasZ, was = z, p
		<-h.wake
	}
}

// command does what the desktop asks.
func (h *Hub) command(c desktop.MediaCommand) {
	z, p, _ := h.now()
	if z == nil {
		return
	}
	switch c.Kind {
	case desktop.MediaPlay:
		z.MediaAction(web.MediaPlay, 0)
	case desktop.MediaPause:
		z.MediaAction(web.MediaPause, 0)
	case desktop.MediaPlayPause:
		if p.Paused {
			z.MediaAction(web.MediaPlay, 0)
		} else {
			z.MediaAction(web.MediaPause, 0)
		}
	case desktop.MediaStop:
		z.MediaAction(web.MediaStop, 0)
	case desktop.MediaNext:
		z.MediaAction(web.MediaNext, 0)
	case desktop.MediaPrevious:
		z.MediaAction(web.MediaPrevious, 0)
	case desktop.MediaSeek:
		z.MediaAction(web.MediaSeekBy, c.Offset.Seconds())
	case desktop.MediaSetPosition:
		z.MediaAction(web.MediaSeekTo, c.Position.Seconds())
	case desktop.MediaRaise:
		if h.raise != nil {
			go h.raise(z)
		}
	}
}

// artwork is the picture shown: fetched as its page would, and given to
// the desktop as a file (it isn't told of, or let ask, the site).
type artwork struct {
	wake   chan struct{}
	cancel context.CancelFunc
	src    string

	mu   sync.Mutex
	dir  string
	file string // src's, once it's come
}

func newArt(wake chan struct{}) *artwork { return &artwork{wake: wake} }

// of is the address of p's picture's file, "" till there is one.
func (a *artwork) of(z *web.Zero, p web.Playing) string {
	if p.Art != a.src {
		a.drop()
		a.src = p.Art
		if p.Art != "" {
			ctx, cancel := context.WithCancel(context.Background())
			a.cancel = cancel
			go a.load(ctx, z, p)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file == "" {
		return ""
	}
	return "file://" + a.file
}

func (a *artwork) load(ctx context.Context, z *web.Zero, p web.Playing) {
	img := z.Artwork(ctx, p.Art, p.URL)
	if img == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if a.dir == "" {
		d, err := os.MkdirTemp("", "zp-nowplaying-")
		if err != nil {
			return
		}
		a.dir = d
	}
	// (a name of its own: desktops keep pictures by their address)
	sum := fnv.New64a()
	sum.Write([]byte(p.Art))
	name := filepath.Join(a.dir, fmt.Sprintf("%x.png", sum.Sum64()))
	f, err := os.Create(name)
	if err != nil {
		return
	}
	err = png.Encode(f, img)
	if e := f.Close(); err != nil || e != nil {
		os.Remove(name)
		return
	}
	a.file = name
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// drop forgets the picture.
func (a *artwork) drop() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file != "" {
		os.Remove(a.file)
		a.file = ""
	}
}

func (a *artwork) close() {
	a.drop()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dir != "" {
		os.Remove(a.dir)
	}
}
