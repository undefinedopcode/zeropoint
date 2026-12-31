package zeropoint

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// Where windows were left. A window with a WindowOptions.Place opens at
// the size and in the state the one of that name last closed with, and
// where it was, for the monitors there are now: each arrangement of them
// has places of its own, so a window's never put where there's no longer
// a screen. Wayland's compositors alone know where windows are: there
// it's up to one with xdg-session-management (KWin has it); with the
// others only the size and being maximized come back.

// maxArrangements is how many arrangements of monitors a window's places
// are kept for (the latest used).
const maxArrangements = 16

type windowPlaces struct {
	file string
	// Session is the compositor's name for what it keeps.
	Session string                  `json:"session,omitempty"`
	Windows map[string]*windowPlace `json:"windows"`
}

// windowPlace is one window's: as it last closed, and for each
// arrangement of monitors.
type windowPlace struct {
	Last windowSpot            `json:"last"`
	On   map[string]windowSpot `json:"on"`
}

type windowSpot struct {
	W         float32 `json:"w"`
	H         float32 `json:"h"`
	Maximized bool    `json:"maximized,omitempty"`
	At        *[2]int `json:"at,omitempty"` // (where the system says)
	Used      int64   `json:"used"`
}

// RememberWindows keeps where windows with a Place were left in file, and
// opens them there. Call it before NewWindow, once.
func (a *App) RememberWindows(file string) {
	p := &windowPlaces{file: file}
	if b, err := os.ReadFile(file); err == nil {
		if json.Unmarshal(b, p) != nil {
			p = &windowPlaces{file: file}
		}
	}
	if p.Windows == nil {
		p.Windows = map[string]*windowPlace{}
	}
	a.Post(func() {
		a.places = p
		if k, ok := a.disp.(platform.PlaceKeeper); ok {
			k.OpenSession(p.Session)
		}
	})
}

// arrangement names an arrangement of monitors.
func arrangement(ms []platform.Monitor) string {
	var l []string
	for _, m := range ms {
		l = append(l, fmt.Sprintf("%s %dx%d+%d+%d", m.Name, m.W, m.H, m.X, m.Y))
	}
	slices.Sort(l)
	return strings.Join(l, ", ")
}

// spot is what's known of the window called name on the monitors ms;
// exact: it was left on just those.
func (p *windowPlaces) spot(name string, ms []platform.Monitor) (s windowSpot, exact, ok bool) {
	w := p.Windows[name]
	if w == nil {
		return s, false, false
	}
	if s, ok := w.On[arrangement(ms)]; ok && s.W > 0 && s.H > 0 {
		return s, true, true
	}
	return w.Last, false, w.Last.W > 0 && w.Last.H > 0
}

// left notes that the window called name was left at s.
func (p *windowPlaces) left(name string, ms []platform.Monitor, s windowSpot) {
	w := p.Windows[name]
	if w == nil {
		w = &windowPlace{}
		p.Windows[name] = w
	}
	if w.On == nil {
		w.On = map[string]windowSpot{}
	}
	w.Last = s
	w.Last.At = nil
	w.On[arrangement(ms)] = s
	for len(w.On) > maxArrangements {
		oldest := ""
		for k, o := range w.On {
			if oldest == "" || o.Used < w.On[oldest].Used {
				oldest = k
			}
		}
		delete(w.On, oldest)
	}
}

func (p *windowPlaces) save() error {
	b, err := json.MarshalIndent(p, "", "\t")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.file), 0o700); err != nil {
		return err
	}
	tmp := p.file + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.file)
}

// fitMonitors is a size that fits whichever of the monitors a window
// opens on.
func fitMonitors(w, h float32, ms []platform.Monitor) (float32, float32) {
	const room = 0.9 // (of one it's too big for: there are panels)
	for _, m := range ms {
		if m.W > 0 && w > float32(m.W) {
			w = float32(m.W) * room
		}
		if m.H > 0 && h > float32(m.H) {
			h = float32(m.H) * room
		}
	}
	return w, h
}

// openNative makes w's native window, where it was left.
func (w *Window) openNative() (platform.Window, error) {
	a := w.app
	k, ok := a.disp.(platform.PlaceKeeper)
	for _, o := range a.windows {
		if o != w && !o.closed && o.opts.Place == w.opts.Place {
			w.opts.Place = "" // (it's that one's)
		}
	}
	if !ok || a.places == nil || w.opts.Place == "" {
		return a.disp.NewWindow(int(w.opts.Width), int(w.opts.Height), w.opts.AppID)
	}
	ms := k.Monitors()
	s, exact, known := a.places.spot(w.opts.Place, ms)
	if known {
		w.opts.Width, w.opts.Height = s.W, s.H
		w.opts.Maximized = w.opts.Maximized || s.Maximized
	}
	if !exact {
		w.opts.Width, w.opts.Height = fitMonitors(w.opts.Width, w.opts.Height, ms)
	}
	w.opts.Width, w.opts.Height = max(w.opts.Width, w.opts.MinWidth), max(w.opts.Height, w.opts.MinHeight)
	at := platform.Spot{Name: placeName(w.opts.Place, ms)}
	if exact && s.At != nil {
		at.X, at.Y, at.Known = s.At[0], s.At[1], true
	}
	return k.NewWindowAt(int(w.opts.Width), int(w.opts.Height), w.opts.AppID, at)
}

// placeName is what the compositor's to know a place by: its own for each
// arrangement of monitors.
func placeName(place string, ms []platform.Monitor) string { return place + " on " + arrangement(ms) }

// leave notes where w is, which is about to go.
func (w *Window) leave() {
	a := w.app
	k, ok := a.disp.(platform.PlaceKeeper)
	pw, placed := w.native.(platform.PlacedWindow)
	if !ok || !placed || a.places == nil || w.opts.Place == "" || w.closed {
		return
	}
	ms := k.Monitors()
	s := windowSpot{W: float32(w.normal[0]), H: float32(w.normal[1]), Maximized: w.lastState.Maximized, Used: time.Now().Unix()}
	if !w.stateSent {
		return // (it never showed)
	}
	if at, ok := pw.Leave(placeName(w.opts.Place, ms)); ok {
		s.At = &[2]int{at.X, at.Y}
	}
	a.places.left(w.opts.Place, ms, s)
	if id := k.SessionID(); id != "" {
		a.places.Session = id
	}
	a.places.save() // (it's no loss that's worth stopping for)
}
