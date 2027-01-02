// zeropoint-demo shows off the toolkit in the style of a terminal multiplexer:
// zeropoint-drawn window chrome with a toolbar in the title bar, a scrolling
// sidebar, draggable split panes, and a modal dialog with a text input,
// all driven by events on a channel.
//
//	go run ./cmd/zeropoint-demo
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/desktop"
)

// t is the demo's theme: zeropoint's dark (a copy, so changing it leaves
// DarkTheme be), light, the look's own dark or light, or the desktop's
// (-theme, or the Theme button).
var (
	shown = zeropoint.DarkTheme
	t     = &shown
	// themeName is t's: "dark", "light", "style-dark", "style-light" or
	// "desktop"; fonts as flags set.
	themeName          = "dark"
	fontFlag, sizeFlag = "", float32(0)
	look               = zeropoint.LookZeropoint
	aura               = "off" // the Shell's wash and floating sidebar (auras)
)

// setTheme makes t zeropoint's dark or light theme, or the desktop's
// (its colors and fonts, from the settings portal) over the dark, or the
// look's own colors, dark or light ("style-dark", "style-light").
func setTheme(name string) {
	themeName = name
	switch name {
	case "light":
		shown = zeropoint.LightTheme
	case "style-dark", "style-light":
		shown = look.Theme(name == "style-dark")
	case "desktop":
		shown = zeropoint.DarkTheme
		if a, err := desktop.ReadAppearance(); err == nil {
			shown = a.Theme(&zeropoint.DarkTheme)
		} else {
			log.Printf("desktop theme: %v", err)
		}
	default:
		themeName, shown = "dark", zeropoint.DarkTheme
	}
	if fontFlag != "" {
		shown.Font = fontFlag
	}
	if sizeFlag > 0 {
		shown.FontSize = sizeFlag
	}
	shown = shown.WithLook(look)
}

// auras are aura's values: neither, both, or one of ShellOpts' Wash and
// FloatSidebar.
var auras = []string{"off", "both", "sidebar", "wash"}

// themes are setTheme's, as the Theme menu and the palette have them.
var themes = []struct{ name, label string }{
	{"dark", "zeropoint dark"}, {"light", "zeropoint light"},
	{"style-dark", "Look's own, dark"}, {"style-light", "Look's own, light"},
	{"desktop", "Desktop's colors and fonts"},
}

// themeButton shows the theme, its menu the rest: choosing one sends Click
// with "theme." and its name.
func themeButton() *zeropoint.El {
	label := ""
	for _, th := range themes {
		if th.name == themeName {
			label = th.label
		}
	}
	return zeropoint.PullDown(t, "theme", "Theme: "+label, func() *zeropoint.El {
		var items []*zeropoint.El
		for _, th := range themes {
			if th.name == "style-dark" || th.name == "desktop" {
				items = append(items, zeropoint.MenuSeparator(t))
			}
			items = append(items, zeropoint.MenuCheck(t, "theme."+th.name, th.label, "", th.name == themeName))
		}
		return zeropoint.Menu(t, items...)
	}).Tooltip("The colors: zeropoint's, the look's own, or your desktop's color scheme and fonts")
}

type session struct{ id, title, sub string }

type state struct {
	sessions  []session
	selected  string
	lastEvent string
	termTitle string
	size      string
	splitV    bool
	modalOpen bool
	menuOpen  bool
	hideSide  bool
	draft     string
	notes     string
	next      int // the next new tab's number
	toasts    []zeropoint.Toast
	toastN    int
	corner    zeropoint.Corner
	// layout is the window's layout (layouts); sb the Shell's sidebar.
	layout int
	sb     zeropoint.SidebarState
	folded map[string]bool // the Shell's sections folded
	sh     shellState      // the Shell's smaller pieces (shellparts.go)
	gal    galleryState    // the widget gallery (gallery.go)
}

// layouts are the demo's window layouts: its own (a title bar with the
// toolbar, the sidebar below), then zeropoint's Shell's.
var layouts = []struct {
	name  string
	shell zeropoint.ShellLayout
	tabs  bool // closed, the sessions as tabs
}{
	{name: "classic"},
	{name: "full height", shell: zeropoint.ShellFullHeight},
	{name: "inset", shell: zeropoint.ShellInset},
	{name: "full height, tabs", shell: zeropoint.ShellFullHeight, tabs: true},
	{name: "inset, tabs", shell: zeropoint.ShellInset, tabs: true},
}

// addToast shows the next of the demo's toasts: each kind, buttons, a
// progress bar, and a live thumbnail of the shell.
func addToast(s *state) {
	key := fmt.Sprintf("t%d", s.toastN)
	ts := zeropoint.Toast{Key: key, Progress: zeropoint.NoProgress}
	switch s.toastN % 5 {
	case 0:
		ts.Title, ts.Body, ts.Kind, ts.Icon = "Build finished", "go test ./... passed in 4.2 s", zeropoint.ToastSuccess, zeropoint.IconCheck
		ts.Timeout = 6 * time.Second
	case 1:
		ts.Title, ts.Body, ts.Kind = "Disk almost full", "/home has 2.1 GB left", zeropoint.ToastWarning
		ts.Buttons = []zeropoint.ToastButton{{ID: "ignore", Label: "Ignore"}, {ID: "show", Label: "Show", Primary: true}}
	case 2:
		ts.Title, ts.Body, ts.Kind = "Copy failed", "quiet-moth refused the copy: a file would have replaced a directory", zeropoint.ToastError
	case 3:
		ts.Title, ts.Progress = "Copying 3 items to quiet-moth…", 0.6
		ts.Buttons = []zeropoint.ToastButton{{ID: "cancel", Label: "Cancel"}}
	case 4:
		ts.Title, ts.Body, ts.Media = "Waiting for input", "claude · ~/projects/gopu", shellPreview()
		ts.Buttons = []zeropoint.ToastButton{{ID: "dismiss", Label: "Dismiss"}, {ID: "show", Label: "Show", Primary: true}}
	}
	s.toastN++
	s.toasts = append(s.toasts, ts)
}

func removeToast(s *state, key string) {
	s.toasts = slices.DeleteFunc(s.toasts, func(x zeropoint.Toast) bool { return x.Key == key })
}

func newState() *state {
	s := &state{selected: "s1", lastEvent: "—", next: 15, folded: map[string]bool{},
		sb: zeropoint.SidebarState{ID: "shell", Open: true, Width: 250, Breakpoint: 760, RailBreakpoint: 1000},
		sh: newShellState(), gal: newGalleryState()}
	hosts := []string{"ninjakittylx", "brisk-drake", "pallid-owl", "quiet-moth"}
	marks := []string{"🐱", "🐉", "🦉", "🦋"}
	for i := range 14 {
		h := hosts[i%len(hosts)]
		s.sessions = append(s.sessions, session{
			id: fmt.Sprintf("s%d", i+1), title: "april@" + h + ":~",
			sub: fmt.Sprintf("%s %s · %d panes", marks[i%len(marks)], h, i%3+1),
		})
	}
	return s
}

func sidebar(s *state) *zeropoint.El {
	items := make([]*zeropoint.El, 0, len(s.sessions))
	for _, it := range s.sessions {
		card := zeropoint.Row(
			zeropoint.Col().W(zeropoint.Px(44)).H(zeropoint.Px(30)).Radius(4).Bg(t.Titlebar).Border(1, t.Border).Shrink(0),
			zeropoint.Col(
				zeropoint.Text(it.title).Bold().Ellipsis(),
				zeropoint.Text(it.sub).Fg(t.TextDim).Size(11).Ellipsis(),
			).Gap(2).Shrink(1).MinW(zeropoint.Px(0)).Grow(1),
			zeropoint.IconButton(t, "close-"+it.id, zeropoint.IconClose).Size(12).Tooltip("Close"),
		).ID(it.id).Key(it.id).Focusable().Gap(10).Padding(8).Radius(8).Align(zeropoint.Center).Shrink(0).
			Border(1.5, zeropoint.Transparent).Cursor(zeropoint.CursorPointer).Transition(180 * time.Millisecond).
			// New cards slide in from the left; closed ones slide out, and
			// the rest glide up (the list's AnimateLayout).
			Enter(func(st *zeropoint.Style) { st.Opacity, st.TranslateX = 0, -24 }).
			Exit(func(st *zeropoint.Style) { st.Opacity, st.TranslateX = 0, -48 }).
			Hover(func(st *zeropoint.Style) { st.Background = t.Hover }).
			Focused(func(st *zeropoint.Style) { st.BorderColor = t.Accent.WithAlpha(0.5) })
		if it.id == s.selected {
			card.Bg(t.Accent.WithAlpha(0.14)).Border(1.5, t.Accent)
		}
		items = append(items, card)
	}
	return zeropoint.Col(
		zeropoint.Row(zeropoint.Text("○ Default •").Bold()).Justify(zeropoint.Center).Padding(8).Shrink(0),
		zeropoint.Text("LOCAL").Size(10).Fg(t.TextDim).Bold().Margin(4, 6),
		zeropoint.Scroll(zeropoint.Col(items...).Gap(4).Padding(0, 2).AnimateLayout(220*time.Millisecond)).Grow(1),
		zeropoint.Row(zeropoint.Text("+ New Tab")).ID("new-tab").Justify(zeropoint.Center).Padding(8).Radius(6).Shrink(0).
			Cursor(zeropoint.CursorPointer).Transition(t.Transition).
			Hover(func(st *zeropoint.Style) { st.Background = t.Hover }),
	).W(zeropoint.Px(250)).Shrink(0).Padding(10).Gap(6).Bg(t.Titlebar.Mix(t.Window, 0.5))
}

// sidebarSlot reveals the sidebar: its width animates, and the sidebar
// keeps its own width inside it, so it slides rather than reflowing.
func sidebarSlot(s *state) *zeropoint.El {
	w := float32(250)
	if s.hideSide {
		w = 0
	}
	// The sidebar fills the slot's height (rather than growing to fit its
	// cards), so its list scrolls.
	return zeropoint.Col(sidebar(s).Grow(1).Basis(zeropoint.Px(0))).W(zeropoint.Px(w)).Shrink(0).Clip().Align(zeropoint.End).
		LayoutTransition(220 * time.Millisecond)
}

func toolbar(s *state) *zeropoint.El { return toolbarItems(s, true) }

// toolbarItems are the toolbar's buttons: with the sidebar's toggle, or
// without (the Shell has its own).
func toolbarItems(s *state, toggle bool) *zeropoint.El {
	menu := zeropoint.Menu(t,
		zeropoint.MenuItem(t, "new-tab", "New tab…", "Ctrl+T"),
		zeropoint.MenuItem(t, "split-v", "Split vertically", ""),
		zeropoint.MenuItem(t, "split-h", "Split horizontally", ""),
		zeropoint.MenuSeparator(t),
		zeropoint.MenuItem(t, "quit", "Quit", "Ctrl+Q"),
	)
	return zeropoint.Row(
		zeropoint.IconButton(t, "menu", zeropoint.IconMenu).Tooltip("Menu").Popover(s.menuOpen, menu),
		func() *zeropoint.El {
			if !toggle {
				return nil
			}
			return zeropoint.IconButton(t, "toggle-sidebar", zeropoint.IconSidebar).Tooltip("Toggle sidebar")
		}(),
		zeropoint.IconButton(t, "new-tab", zeropoint.IconPlus).Tooltip("New tab"),
		zeropoint.IconButton(t, "split-v", zeropoint.IconColumns).Tooltip("Split vertically"),
		zeropoint.IconButton(t, "split-h", zeropoint.IconRows).Tooltip("Split horizontally"),
		zeropoint.Col().W(zeropoint.Px(1)).H(zeropoint.Px(18)).Bg(t.Border).Margin(0, 6),
		zeropoint.Button(t, "toast", "Toast").Tooltip("Show a toast"),
		zeropoint.Button(t, "corner", "Corner").Tooltip("Move the toasts to the next corner"),
		zeropoint.Button(t, "fx", "Effects").Tooltip("Sweep, flash and pulse the panes"),
		themeButton(),
		zeropoint.Button(t, "look", "Look: "+look.Label()).Tooltip("The controls' and window's shapes: Halo (zeropoint's), classic, macOS-, Windows-, GNOME- or Breeze-like"),
		zeropoint.Button(t, "layout", "Layout: "+layouts[s.layout].name).Tooltip("The demo's own layout, or zeropoint's Shell's"),
		zeropoint.Col().W(zeropoint.Px(1)).H(zeropoint.Px(18)).Bg(t.Border).Margin(0, 6),
		zeropoint.Text(s.size).Fg(t.TextDim).Size(12),
	).Gap(2).Align(zeropoint.Center)
}

func pane(id, title string, lines []string) *zeropoint.El {
	body := zeropoint.Scroll(zeropoint.Text(strings.Join(lines, "\n")).Class("pane-text").NoWrap()).ScrollAxes(true, true).Grow(1)
	return paneWith(id, title, body)
}

var start = time.Now()

// graph is a canvas: a load graph that scrolls by itself.
func graph() *zeropoint.El {
	return zeropoint.Canvas(func(p *zeropoint.Painter) {
		w, h := p.Size()
		const pad, step = 10, 6
		left, top, right, bottom := float32(pad+28), float32(pad), w-pad, h-pad-14
		if right-left < 20 || bottom-top < 20 {
			return
		}
		dim := p.Foreground().WithAlpha(0.45)
		small := zeropoint.TextStyle{Size: 11, Color: dim}
		for i := 0; i <= 4; i++ {
			y := top + (bottom-top)*float32(i)/4
			p.Line(left, y, right, y, 1, p.Foreground().WithAlpha(0.08))
			p.Text(pad, y-7, fmt.Sprintf("%d%%", 100-i*25), small)
		}
		// A sum of slow waves, sampled every step pixels, sliding left.
		secs := float32(p.Now().Sub(start).Seconds())
		load := func(x float32) float32 {
			u := x/40 + secs*1.5
			v := 0.5 + 0.22*float32(math.Sin(float64(u))) + 0.15*float32(math.Sin(float64(u*2.7+1))) +
				0.08*float32(math.Sin(float64(u*7.1)))
			return max(0, min(1, v))
		}
		var pts []float32
		for x := left; x <= right; x += step {
			y := bottom - (bottom-top)*load(x)
			pts = append(pts, x, y)
			p.Rect(x-step/2, y, step, bottom-y, t.Accent.WithAlpha(0.12))
		}
		p.Polyline(pts, 2, t.Accent)
		last := pts[len(pts)-2:]
		p.Box(last[0]-4, last[1]-4, 8, 8, zeropoint.BoxStyle{Fill: t.Accent, Radius: [4]float32{4, 4, 4, 4}})
		p.Text(left, bottom+4, "cpu · last 60s", small)
		p.Animate()
	}).Grow(1)
}

// activePane is the pane last clicked or focused; focusN counts the
// moves, so the pane that's moved to glows (Effect) each time.
var activePane, focusN = "p1", 0

// fxN counts presses of Effects: each pane plays its own.
var fxN = 0

var paneFX = map[string]zeropoint.Effect{
	"p1": zeropoint.Sweep{Color: t.Accent},
	"p2": zeropoint.Flash{Color: zeropoint.Hex("#e8a317")},
	"p3": zeropoint.Pulse{Color: t.Accent, Period: 600 * time.Millisecond, Times: 2},
}

func setActivePane(id string) {
	if id != activePane {
		activePane = id
		focusN++
	}
}

func paneWith(id, title string, body *zeropoint.El) *zeropoint.El {
	header := zeropoint.Row(
		zeropoint.Text(title).Size(11).Fg(t.TextDim).Ellipsis(),
		zeropoint.Spacer(),
		zeropoint.Row(zeropoint.Icon(zeropoint.IconClose, 12)).ID(id+":close").H(zeropoint.Px(18)).W(zeropoint.Px(22)).
			Justify(zeropoint.Center).Align(zeropoint.Center).Radius(4).Fg(t.TextDim).Cursor(zeropoint.CursorPointer).
			Hover(func(st *zeropoint.Style) { st.Background, st.Foreground = t.Hover, t.Text }),
	).Class("pane-header").Align(zeropoint.Center).Shrink(0)
	trigger := ""
	if id == activePane {
		trigger = strconv.Itoa(focusN)
	}
	e := zeropoint.Col(header, body).Key(id).ID(id).Class("pane").Clip().
		Effect(trigger, zeropoint.Glow{Color: t.Accent.WithAlpha(0.8)})
	if fx := paneFX[id]; fx != nil {
		e.Effect(strconv.Itoa(fxN), fx)
	}
	return e
}

// sheet styles the panes; -css adds the user's sheet after it.
var sheet = `
.pane {
	background: var(--surface); border: 1px solid var(--border); border-radius: 8px;
	transition: 150ms;
}
.pane:hover { border-color: var(--accent); }
.pane-header { background: var(--titlebar); padding: 2px 4px 2px 8px; }
.pane-text { font-family: var(--mono); font-size: 13px; padding: 6px 10px; }
`

func helpLines() []string {
	lines := []string{"zeropoint — a GPU toolkit for Go 🚀", "", "Commands:"}
	for _, c := range []string{"server", "config", "keymap", "login", "home", "hosts", "whoami", "completion", "terminfo", "skill", "help", "version"} {
		lines = append(lines, fmt.Sprintf("  %-12s %s", c, "does something with "+c))
	}
	lines = append(lines, "", "Options:", "  -h, --help       help for zeropoint", "  -v, --verbose    increase verbosity", "", "(this pane scrolls)")
	return lines
}

func dialog(s *state) *zeropoint.El {
	return zeropoint.Col(
		zeropoint.Text("New tab ✨").Size(16).Bold(),
		zeropoint.Text("Give the tab a name. Enter creates it, Escape cancels; the notes below are optional and can span several lines.").Fg(t.TextDim),
		zeropoint.TextInput(t, "tab-name", s.draft).Placeholder("e.g. build server").W(zeropoint.Px(320)),
		zeropoint.TextArea(t, "tab-notes", s.notes).Placeholder("Notes (Ctrl+Enter creates)").W(zeropoint.Px(320)).H(zeropoint.Px(90)),
		zeropoint.Row(
			zeropoint.Spacer(),
			zeropoint.Button(t, "cancel", "Cancel"),
			zeropoint.PrimaryButton(t, "create", "Create"),
		).Gap(8),
	).Gap(12).MaxW(zeropoint.Px(340))
}

func view(s *state) *zeropoint.El {
	top := topPane(s)
	left := pane("p2", "micro · ~", []string{"1 package main", "2", "3 func main() {", "4     println(\"hi\")", "5 }"})
	right := paneWith("p3", "htop · graph", graph())
	bottom := zeropoint.Split(t, "split-bottom", false, 0.5, left, right)
	var panes *zeropoint.El
	if s.splitV {
		panes = zeropoint.Split(t, "split-main-v", false, 0.4, top, bottom)
	} else {
		panes = zeropoint.Split(t, "split-main", true, 0.55, top, bottom)
	}
	status := zeropoint.Row(
		zeropoint.Text("april@ninjakittylx:~").Size(12),
		zeropoint.Spacer(),
		zeropoint.Text(s.lastEvent).Size(12).Fg(t.TextDim),
	).Padding(4, 12).Shrink(0).Bg(t.Titlebar)
	toasts := zeropoint.Toaster(t, "toasts", s.toasts, zeropoint.ToasterSpec{Corner: s.corner,
		Inset: zeropoint.Edges{Bottom: 26}}) // clear the status bar
	modal := zeropoint.Modal(t, "modal-backdrop", s.modalOpen, dialog(s))
	if l := layouts[s.layout]; l.name != "classic" {
		main := panes.Grow(1).Padding(8)
		if s.sh.inbox {
			main = inbox(s).Grow(1)
		} else if s.sh.gallery {
			main = gallery(s)
		}
		content := zeropoint.Col(infoBar(s), main, status)
		shell := zeropoint.Shell(t, nav(s), zeropoint.ShellOpts{
			Layout: l.shell, State: &s.sb, TabsWhenClosed: l.tabs,
			Wash: aura == "both" || aura == "wash", FloatSidebar: aura == "both" || aura == "sidebar",
			Title: "zeropoint demo", Subtitle: fmt.Sprintf("%d sessions", len(s.sessions)), Toolbar: shellToolbar(s),
			Inspector: inspector(s), InspectorState: &s.sh.ins,
			Toaster: toasts, Palette: palette(s),
			Sidebar: zeropoint.SidebarOpts{
				Header: zeropoint.Row(zeropoint.Text("○ Default •").Bold()).Justify(zeropoint.Center).Padding(4),
				Footer: zeropoint.Button(t, "new-tab", "+ New Tab"),
			},
			TabsTrailing: zeropoint.IconButton(t, "new-tab", zeropoint.IconPlus).Tooltip("New tab"),
		}, content)
		return zeropoint.Stack(shell, modal).OwnTitlebar(true).FrameTheme(t)
	}
	main := zeropoint.Col(
		zeropoint.Row(sidebarSlot(s), panes.Grow(1).Padding(8)).Grow(1).Basis(zeropoint.Px(0)),
		status,
	)
	return zeropoint.Stack(main, toasts, modal).Titlebar(toolbar(s)).FrameTheme(t)
}

// nav is the sessions as the Shell's: by host, in sections.
func nav(s *state) zeropoint.Nav {
	n := zeropoint.Nav{ID: "nav", Selected: s.selected, Reorderable: true}
	seen := map[string]bool{}
	for _, it := range s.sessions {
		host := "new"
		if _, h, ok := strings.Cut(it.title, "@"); ok {
			host, _, _ = strings.Cut(h, ":")
		}
		if !seen[host] {
			seen[host] = true
			n.Sections = append(n.Sections, zeropoint.NavSection{Key: host, Label: host, Collapsed: s.folded[host]})
		}
		item := zeropoint.NavItem{ID: it.id, Label: it.title, Section: host, Closable: true, Tooltip: it.sub}
		switch it.id { // a few with news, for the rail's badges and dots
		case "s2":
			item.Badge = "3"
		case "s5":
			item.Dot = zeropoint.Hex("#d29922")
		}
		n.Items = append(n.Items, item)
	}
	return n
}

func main() {
	font := flag.String("font", "", `UI font family, e.g. "SF Pro Text" (default: the system's sans-serif)`)
	size := flag.Float64("font-size", 0, "UI font size in pixels (11pt is 14.67px at 96 DPI)")
	cssFile := flag.String("css", "", "a style sheet to restyle the demo with (see zeropoint.StyleSheet)")
	theme := flag.String("theme", "dark", `"dark", "light", "style-dark" or "style-light" (the look's own colours), or "desktop" (its colours and fonts)`)
	lookFlag := flag.String("look", "zeropoint", `the controls' and chrome's shapes: "zeropoint" (Halo), "classic", "mac", "tahoe", "windows", "gnome" or "breeze" (the Look button cycles them)`)
	flag.StringVar(&aura, "aura", aura, `Halo's Shell layouts' accent wash and floating sidebar: "off", "both", "sidebar" or "wash" (the Aura button cycles them)`)
	layout := flag.Int("layout", 0, "the window layout to start in: 0 the demo's own, 1-4 the Shell's (the Layout button cycles them)")
	flag.Parse()
	fontFlag, sizeFlag = *font, float32(*size)
	var ok bool
	if look, ok = zeropoint.ParseLook(*lookFlag); !ok {
		log.Fatalf("no look %q", *lookFlag)
	}
	setTheme(*theme)
	css := sheet
	if *cssFile != "" {
		b, err := os.ReadFile(*cssFile)
		if err != nil {
			log.Fatal(err)
		}
		css += "\n" + string(b)
	}
	ss, err := zeropoint.ParseStyleSheet(css)
	if err != nil {
		log.Fatal(err)
	}
	for _, p := range ss.Check(t) {
		log.Printf("style sheet: %s", p)
	}
	app, err := zeropoint.NewApp()
	if err != nil {
		log.Fatal(err)
	}
	win := app.NewWindow(zeropoint.WindowOptions{
		Title: "zeropoint demo", AppID: "zeropoint-demo",
		Width: 1100, Height: 700, MinWidth: 560, MinHeight: 360, Theme: t,
	})
	win.SetStyleSheet(ss)
	win.SetShortcuts([]zeropoint.Shortcut{zeropoint.SidebarShortcut("shell"),
		{ID: "palette", Key: zeropoint.Key('k'), Mods: zeropoint.ModCtrl}})
	// The desktop's colors changing, while they're the demo's.
	if stop, err := desktop.WatchAppearance(func(desktop.Appearance) {
		posts <- func(*state) {
			if themeName == "desktop" {
				setTheme(themeName)
				win.SetTheme(t)
			}
		}
	}); err == nil {
		defer stop()
	}
	go func() {
		s := newState()
		s.layout = min(max(*layout, 0), len(layouts)-1)
		create := func() {
			name := strings.TrimSpace(s.draft)
			if name == "" {
				name = fmt.Sprintf("tab %d", len(s.sessions)+1)
			}
			id := fmt.Sprintf("s%d", s.next)
			s.next++
			s.sessions = append(s.sessions, session{id: id, title: name, sub: "new"})
			s.selected, s.modalOpen, s.draft, s.notes = id, false, "", ""
		}
		for {
			win.Show(view(s))
			var ev zeropoint.Event
			select {
			case f := <-posts: // work finished elsewhere (the tree's loading)
				f(s)
				continue
			case e, ok := <-win.Events():
				if !ok {
					return
				}
				ev = e
			}
			if layouts[s.layout].name != "classic" {
				if r, ok := shellEvent(s, ev); ok {
					if r == nil {
						continue
					}
					ev = r // a palette command: the click it stands for
				}
				if s.sb.Event(ev) {
					continue
				}
				if e, ok := nav(s).Event(ev); ok {
					switch e.Kind {
					case zeropoint.NavSelect:
						s.selected, s.sb.Drawer = e.Item, false
					case zeropoint.NavClose:
						s.sessions = slices.DeleteFunc(s.sessions, func(x session) bool { return x.id == e.Item })
					case zeropoint.NavMove:
						byID := map[string]session{}
						for _, x := range s.sessions {
							byID[x.id] = x
						}
						for i, id := range e.Order {
							s.sessions[i] = byID[id]
						}
					case zeropoint.NavToggleSection:
						s.folded[e.Section] = e.Collapsed
					}
					continue
				}
			}
			switch ev := ev.(type) {
			case zeropoint.TerminalTitle:
				s.termTitle = ev.Title
			case zeropoint.TerminalExited:
				s.termTitle = ""
				restartShell()
			case zeropoint.Click:
				s.lastEvent = "click " + ev.ID
				if ev.ID != "menu" {
					s.menuOpen = false // choosing an item closes the menu
				}
				switch {
				case ev.ID == "menu":
					s.menuOpen = !s.menuOpen
				case ev.ID == "quit":
					win.Close()
				case ev.ID == "toggle-sidebar":
					s.hideSide = !s.hideSide
				case ev.ID == "new-tab":
					s.modalOpen = true
				case ev.ID == "cancel" || ev.ID == "modal-backdrop":
					s.modalOpen = false
				case ev.ID == "create":
					create()
				case ev.ID == "split-v":
					s.splitV = true
				case ev.ID == "split-h":
					s.splitV = false
				case ev.ID == "p1" || ev.ID == "p2" || ev.ID == "p3":
					setActivePane(ev.ID)
				case ev.ID == "toast":
					addToast(s)
				case ev.ID == "fx":
					fxN++
				case ev.ID == "theme":
					setTheme(map[string]string{"dark": "light", "light": "style-dark", "style-dark": "style-light", "style-light": "desktop", "desktop": "dark"}[themeName])
					win.SetTheme(t)
				case strings.HasPrefix(ev.ID, "theme."):
					setTheme(strings.TrimPrefix(ev.ID, "theme."))
					win.SetTheme(t)
				case ev.ID == "look":
					look = zeropoint.Looks[(slices.Index(zeropoint.Looks, look)+1)%len(zeropoint.Looks)]
					setTheme(themeName)
					win.SetTheme(t)
				case ev.ID == "aura":
					aura = auras[(slices.Index(auras, aura)+1)%len(auras)]
				case ev.ID == "layout":
					s.layout = (s.layout + 1) % len(layouts)
				case ev.ID == "corner":
					s.corner = (s.corner + 1) % 6
				case strings.HasPrefix(ev.ID, "close-"):
					id := strings.TrimPrefix(ev.ID, "close-")
					s.sessions = slices.DeleteFunc(s.sessions, func(x session) bool { return x.id == id })
				case strings.HasPrefix(ev.ID, "s"):
					s.selected = ev.ID
				}
			case zeropoint.FocusMoved:
				if ev.ID == "term" {
					setActivePane("p1")
				}
			case zeropoint.ToastDismissed:
				s.lastEvent = fmt.Sprintf("toast %s dismissed (%d)", ev.Key, ev.Reason)
				removeToast(s, ev.Key)
			case zeropoint.ToastAction:
				s.lastEvent = "toast " + ev.Key + ": " + ev.Action
				removeToast(s, ev.Key)
			case zeropoint.ToastActivated:
				s.lastEvent = "toast " + ev.Key + " clicked"
			case zeropoint.Dismiss:
				s.menuOpen = false
			case zeropoint.TextChanged:
				if ev.ID == "tab-notes" {
					s.notes = ev.Text
				} else {
					s.draft = ev.Text
				}
			case zeropoint.Submit:
				create()
			case zeropoint.SplitChanged:
				s.lastEvent = fmt.Sprintf("%s → %.2f", ev.ID, ev.Ratio)
			case zeropoint.KeyPress:
				if ev.Key == zeropoint.KeyEscape && s.modalOpen {
					s.modalOpen = false
					continue
				}
				s.lastEvent = fmt.Sprintf("key %q (%#x)", ev.Text, uint32(ev.Key))
			case zeropoint.Resize:
				s.size = fmt.Sprintf("%.0f × %.0f", ev.W, ev.H)
				s.sb.Event(ev)
				s.sh.ins.Event(ev)
				shellEvent(s, ev)
			case zeropoint.CloseRequest:
				win.Close()
			}
		}
	}()
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
