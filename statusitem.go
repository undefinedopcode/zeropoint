package zeropoint

import (
	"log"
	"runtime"
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/sni"
)

// A status item is the app's icon in the desktop's system tray (Linux: a
// StatusNotifierItem, which KDE Plasma shows, and GNOME with the
// AppIndicator extension) or the macOS menu bar, with a menu: for an app
// that keeps working with its window closed, or shows a timer.

// StatusItemOptions are what a status item shows, and what it does.
type StatusItemOptions struct {
	ID    string // the app's ("zerotask"): the tray keeps its settings by it
	Title string // the app's name: the tooltip's title, the item's accessible name
	// Text is shown beside the icon in macOS's menu bar (and GNOME's
	// AppIndicator); Plasma's tray shows only icons, so it's the tooltip
	// there when Tooltip is empty. Changing it each second is cheap.
	Text    string
	Tooltip string
	// Icon is drawn: in macOS's menu bar as its text is; in a tray in
	// IconColor (or white, for the dark panels trays usually sit in).
	// IconName is a theme icon a Linux tray uses instead, if it has it.
	Icon      *IconImage
	IconColor Color
	IconName  string
	// Menu is the item's menu (its items, not menus of them), shown by a
	// click (Linux: a right click where Activated is set).
	Menu []MenuBarItem
	// Chosen is called with the ID of a menu item chosen; Activated when
	// the item's clicked on Linux (with a token for Window.Activate),
	// where it has a menu too, and on macOS where it hasn't. Both are
	// called on goroutines of their own.
	Chosen    func(id string)
	Activated func(token string)
}

// StatusItem is a status item shown.
type StatusItem struct {
	app *App
	id  int

	mu     sync.Mutex
	opts   StatusItemOptions
	tray   *sni.Tray
	pix    pixCache
	closed bool
	failed bool
}

var (
	statusMu   sync.Mutex
	statusNext int
)

// NewStatusItem shows a status item; safe from any goroutine.
func (a *App) NewStatusItem(o StatusItemOptions) *StatusItem {
	statusMu.Lock()
	statusNext++
	s := &StatusItem{app: a, id: statusNext}
	statusMu.Unlock()
	s.Set(o)
	return s
}

// Set changes what the item shows; what didn't change costs nothing.
func (s *StatusItem) Set(o StatusItemOptions) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.opts = o
	s.apply()
}

// SetText changes its text alone.
func (s *StatusItem) SetText(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.opts.Text == text {
		return
	}
	s.opts.Text = text
	s.apply()
}

// Shown says whether the desktop took it: a tray's there to show it
// (macOS's menu bar always is).
func (s *StatusItem) Shown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return false
	}
	if s.tray != nil {
		return s.tray.Registered()
	}
	_, ok := s.app.sys.(platform.StatusItems)
	return ok
}

// Close takes it away.
func (s *StatusItem) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if s.tray != nil {
		s.tray.Close()
		s.tray = nil
	}
	if si, ok := s.app.sys.(platform.StatusItems); ok {
		id := s.id
		s.app.Post(func() { si.RemoveStatusItem(id) })
	}
}

// apply shows s.opts (s.mu held).
func (s *StatusItem) apply() {
	o := s.opts
	if si, ok := s.app.sys.(platform.StatusItems); ok {
		p := platform.StatusItem{Text: o.Text, Tooltip: o.Tooltip, Menu: menuItems(o.Menu), Chosen: o.Chosen}
		if o.Tooltip == "" {
			p.Tooltip = o.Title
		}
		if o.Icon != nil {
			p.Icon, p.IconSize = s.pix.mask(o.Icon, 36), 36
		}
		if o.Activated != nil {
			act := o.Activated
			p.Activated = func() { act("") }
		}
		id := s.id
		s.app.Post(func() { si.SetStatusItem(id, p) })
		return
	}
	if s.failed {
		return
	}
	it := sni.Item{ID: o.ID, Title: o.Title, Text: o.Text, Tooltip: o.Tooltip, IconName: o.IconName,
		Menu: o.Menu, Activatable: o.Activated != nil}
	if it.Tooltip == "" {
		it.Tooltip = o.Text
	}
	if o.Icon != nil {
		it.Pixmaps = s.pix.pixmaps(o.Icon, o.IconColor)
	}
	if s.tray != nil {
		s.tray.Set(it)
		return
	}
	tray, err := sni.Export(it, func(id string) {
		if f := s.callbacks().Chosen; f != nil {
			f(id)
		}
	}, func(token string) {
		if f := s.callbacks().Activated; f != nil {
			f(token)
		}
	})
	if err != nil {
		log.Printf("zeropoint: status item: %v", err)
		s.failed = true
		return
	}
	s.tray = tray
}

// callbacks are the latest options' (for the tray's goroutines).
func (s *StatusItem) callbacks() StatusItemOptions {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opts
}

// pixCache keeps an icon's images while it's the same icon in the same
// colour.
type pixCache struct {
	ic     *IconImage
	color  Color
	maskN  int
	maskOf []byte
	pixs   []sni.Pixmap
}

func (c *pixCache) mask(ic *IconImage, n int) []byte {
	if c.ic != ic || c.maskN != n || c.maskOf == nil {
		c.ic, c.pixs, c.maskN, c.maskOf = ic, nil, n, icon.Rasterize(ic.ic, n, n)
	}
	return c.maskOf
}

// trayIconSizes are the sizes trays pick from (Plasma's panel is 22 or
// 24 at its default height, more at higher ones and scales).
var trayIconSizes = []int{16, 22, 24, 32, 48, 64}

func (c *pixCache) pixmaps(ic *IconImage, col Color) []sni.Pixmap {
	if col == (Color{}) {
		col = Color{1, 1, 1, 1}
	}
	if c.ic == ic && c.color == col && c.pixs != nil {
		return c.pixs
	}
	c.ic, c.color, c.maskOf = ic, col, nil
	c.pixs = make([]sni.Pixmap, 0, len(trayIconSizes))
	for _, n := range trayIconSizes {
		a := icon.Rasterize(ic.ic, n, n)
		argb := make([]byte, 4*n*n)
		for i, v := range a {
			al := float32(v) / 255 * col.A
			argb[4*i] = byte(al*255 + 0.5) // straight alpha, ARGB big-endian
			argb[4*i+1] = byte(col.R*255 + 0.5)
			argb[4*i+2] = byte(col.G*255 + 0.5)
			argb[4*i+3] = byte(col.B*255 + 0.5)
		}
		c.pixs = append(c.pixs, sni.Pixmap{W: int32(n), H: int32(n), ARGB: argb})
	}
	return c.pixs
}

// Activate brings the window to the front and focuses it: on Wayland
// with a token the desktop gave (a status item's Activated, a launch),
// without which the compositor only marks it as wanting attention.
func (w *Window) Activate(token string) {
	w.app.Post(func() {
		if w.native == nil { // not open yet: once it is
			w.activateOnOpen, w.activateToken = true, token
			return
		}
		w.activate(token)
	})
}

// activate is Activate, on the event loop with the window open.
func (w *Window) activate(token string) {
	if token == "" && runtime.GOOS != "darwin" { // (macOS's apps bring themselves forward)
		w.native.RequestAttention()
		return
	}
	w.native.ActivateToken(token)
}
