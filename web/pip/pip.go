// Package pip is the window a page's video is shown in, away from its
// page (Picture-in-Picture): give each engine
//
//	ZeroOptions.PictureInPicture: func(p *web.PiP) { pip.Open(app, theme, p, back) }
//
// It's a plain window without a title bar: the pictures, and over them,
// while the pointer's there, play and pause, the next and previous track
// if the page has them, how far in it is, and buttons to go back to the
// page and to close it. Dragging the pictures moves it. Whether it stays
// over other windows is the desktop's to say (Wayland lets no app ask).
package pip

import (
	"fmt"
	"math"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

var (
	iconPlay  = zp.MustIcon(zp.PathIcon(24, 0, "M8 5.5v13l10.5-6.5z"))
	iconPause = zp.MustIcon(zp.PathIcon(24, 0, "M7 5h3.5v14H7z", "M13.5 5H17v14h-3.5z"))
	iconNext  = zp.MustIcon(zp.PathIcon(24, 0, "M6 5.5v13l9-6.5z", "M16 5.5h2.5v13H16z"))
	iconPrev  = zp.MustIcon(zp.PathIcon(24, 0, "M18 5.5v13L9 12z", "M5.5 5.5H8v13H5.5z"))
	iconBack  = zp.MustIcon(zp.PathIcon(24, 2, "M4 5h16v14H4z", "M15 15l-5-5", "M10 14v-4h4"))
)

// Open opens the window (it may be called on any goroutine) and sees to
// it till the page or the user closes it. back, called on a goroutine of
// the window's, brings the page to the front: the button to go back to it
// does (nil: there's none).
func Open(app *zp.App, theme zp.Theme, p *web.PiP, back func(*web.Zero)) *zp.Window {
	w, h := p.Size()
	// (the frame has a border of a pixel)
	win := app.NewWindow(zp.WindowOptions{Title: "Picture in picture", AppID: "zeropoint-pip",
		Width: float32(w + 2), Height: float32(h + 2), MinWidth: 200, MinHeight: 112, Theme: &theme})
	win.Show(View(&theme, p, back != nil))
	go run(win, &theme, p, back)
	return win
}

func run(win *zp.Window, t *zp.Theme, p *web.PiP, back func(*web.Zero)) {
	defer win.Close()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	was := p.State()
	events := win.Events()
	for {
		select {
		case <-p.Done():
			return
		case ev, ok := <-events:
			if !ok {
				p.Leave(true)
				return
			}
			switch e := ev.(type) {
			case zp.CloseRequest:
				p.Leave(true) // (as Chrome's: closed, it stops)
				return
			case zp.Click:
				switch e.ID {
				case "close":
					p.Leave(true)
					return
				case "back":
					p.Leave(false)
					if back != nil {
						back(p.Page())
					}
					return
				}
				click(p, e.ID)
			case zp.ValueChanged:
				if e.ID == "track" {
					p.Do(web.MediaSeekTo, e.Value)
				}
			}
		case <-tick.C:
			if s := p.State(); s.Paused == was.Paused && s.Paused && s.Now() == was.Now() {
				continue
			}
		}
		was = p.State()
		win.Show(View(t, p, back != nil))
	}
}

// click does a button's work (View's).
func click(p *web.PiP, id string) {
	switch id {
	case "play":
		if p.State().Paused {
			p.Do(web.MediaPlay, 0)
		} else {
			p.Do(web.MediaPause, 0)
		}
	case "next":
		p.Do(web.MediaNext, 0)
	case "prev":
		p.Do(web.MediaPrevious, 0)
	}
}

// View is the window's content.
func View(t *zp.Theme, p *web.PiP, back bool) *zp.El {
	s := p.State()
	black, white := zp.RGB(0, 0, 0), zp.RGB(255, 255, 255)
	pic := zp.Canvas(func(pt *zp.Painter) {
		w, h := pt.Size()
		p.Resized(int(w+0.5), int(h+0.5))
		pt.Rect(0, 0, w, h, black)
		if img := p.Picture(); img != nil {
			if iw, ih := img.Size(); iw > 0 && ih > 0 {
				k := min(w/float32(iw), h/float32(ih))
				dw, dh := float32(iw)*k, float32(ih)*k
				pt.Image(img, (w-dw)/2, (h-dh)/2, dw, dh)
			}
		} else {
			pt.Animate() // (it's on its way)
		}
		if !p.State().Paused {
			pt.Animate()
		}
	}).Grow(1)
	button := func(id string, ic *zp.IconImage, size float32, tip string) *zp.El {
		return zp.Row(zp.Icon(ic, size)).ID(id).W(zp.Px(size + 16)).H(zp.Px(size + 16)).Radius((size + 16) / 2).
			Justify(zp.Center).Align(zp.Center).Fg(white).Bg(black.WithAlpha(0.45)).Cursor(zp.CursorPointer).Shrink(0).
			Hover(func(st *zp.Style) { st.Background = black.WithAlpha(0.75) }).Tooltip(tip).Label(tip)
	}
	top := zp.Row().Gap(6).Align(zp.Center).Padding(8)
	if back {
		top.Kids(button("back", iconBack, 16, "Back to the page"))
	}
	top.Kids(zp.Spacer(), button("close", zp.IconClose, 16, "Close"))
	play, tip := iconPause, "Pause"
	if s.Paused {
		play, tip = iconPlay, "Play"
	}
	mid := zp.Row().Gap(14).Align(zp.Center).Justify(zp.Center).Grow(1)
	if s.CanPrevious {
		mid.Kids(button("prev", iconPrev, 20, "Previous"))
	}
	mid.Kids(button("play", play, 28, tip))
	if s.CanNext {
		mid.Kids(button("next", iconNext, 20, "Next"))
	}
	foot := zp.Row().Gap(10).Align(zp.Center).Padding(4, 12, 10, 12).MinH(zp.Px(30))
	if s.Duration > 0 && s.CanSeek {
		foot.Kids(zp.Slider(t, "track", s.Now(), 0, s.Duration, math.Max(s.Duration/500, 0.1)).Grow(1),
			zp.Text(clock(s.Now())+" / "+clock(s.Duration)).Size(12).Fg(white).Shrink(0))
	}
	over := zp.Col(top, mid, foot).Grow(1).Bg(black.WithAlpha(0.35)).Opacity(0).Transition(150 * time.Millisecond).
		GroupHover(func(st *zp.Style) { st.Opacity = 1 }).DragsWindow()
	return zp.Stack(pic, over).HoverGroup().Grow(1).OwnTitlebar(true)
}

// clock is a time as players show it.
func clock(t float64) string {
	s := int(t)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
