// gopu-demo shows off the toolkit in the style of a terminal multiplexer:
// gopu-drawn window chrome with a toolbar in the title bar, a scrolling
// sidebar, draggable split panes, and a modal dialog with a text input,
// all driven by events on a channel.
//
//	go run ./cmd/gopu-demo
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"strings"
	"time"

	"github.com/undefinedopcode/gopu"
)

var t = &gopu.DarkTheme

type session struct{ id, title, sub string }

type state struct {
	sessions  []session
	selected  string
	lastEvent string
	size      string
	splitV    bool
	modalOpen bool
	menuOpen  bool
	hideSide  bool
	draft     string
	notes     string
}

func newState() *state {
	s := &state{selected: "s1", lastEvent: "—"}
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

func sidebar(s *state) *gopu.El {
	items := make([]*gopu.El, 0, len(s.sessions))
	for _, it := range s.sessions {
		card := gopu.Row(
			gopu.Col().W(gopu.Px(44)).H(gopu.Px(30)).Radius(4).Bg(t.Titlebar).Border(1, t.Border).Shrink(0),
			gopu.Col(
				gopu.Text(it.title).Bold().Ellipsis(),
				gopu.Text(it.sub).Fg(t.TextDim).Size(11).Ellipsis(),
			).Gap(2).Shrink(1).MinW(gopu.Px(0)),
		).ID(it.id).Key(it.id).Focusable().Gap(10).Padding(8).Radius(8).Align(gopu.Center).Shrink(0).
			Border(1.5, gopu.Transparent).Cursor(gopu.CursorPointer).Transition(150 * time.Millisecond).
			Hover(func(st *gopu.Style) { st.Background = t.Hover }).
			Focused(func(st *gopu.Style) { st.BorderColor = t.Accent.WithAlpha(0.5) })
		if it.id == s.selected {
			card.Bg(t.Accent.WithAlpha(0.14)).Border(1.5, t.Accent)
		}
		items = append(items, card)
	}
	return gopu.Col(
		gopu.Row(gopu.Text("○ Default •").Bold()).Justify(gopu.Center).Padding(8).Shrink(0),
		gopu.Text("LOCAL").Size(10).Fg(t.TextDim).Bold().Margin(4, 6),
		gopu.Scroll(gopu.Col(items...).Gap(4).Padding(0, 2)).Grow(1),
		gopu.Row(gopu.Text("+ New Tab")).ID("new-tab").Justify(gopu.Center).Padding(8).Radius(6).Shrink(0).
			Cursor(gopu.CursorPointer).Transition(t.Transition).
			Hover(func(st *gopu.Style) { st.Background = t.Hover }),
	).W(gopu.Px(250)).Shrink(0).Padding(10).Gap(6).Bg(t.Titlebar.Mix(t.Window, 0.5))
}

// sidebarSlot reveals the sidebar: its width animates, and the sidebar
// keeps its own width inside it, so it slides rather than reflowing.
func sidebarSlot(s *state) *gopu.El {
	w := float32(250)
	if s.hideSide {
		w = 0
	}
	// The sidebar fills the slot's height (rather than growing to fit its
	// cards), so its list scrolls.
	return gopu.Col(sidebar(s).Grow(1).Basis(gopu.Px(0))).W(gopu.Px(w)).Shrink(0).Clip().Align(gopu.End).
		LayoutTransition(220 * time.Millisecond)
}

func toolbar(s *state) *gopu.El {
	menu := gopu.Menu(t,
		gopu.MenuItem(t, "new-tab", "New tab…", "Ctrl+T"),
		gopu.MenuItem(t, "split-v", "Split vertically", ""),
		gopu.MenuItem(t, "split-h", "Split horizontally", ""),
		gopu.MenuSeparator(t),
		gopu.MenuItem(t, "quit", "Quit", "Ctrl+Q"),
	)
	return gopu.Row(
		gopu.IconButton(t, "menu", gopu.IconMenu).Tooltip("Menu").Popover(s.menuOpen, menu),
		gopu.IconButton(t, "toggle-sidebar", gopu.IconSidebar).Tooltip("Toggle sidebar"),
		gopu.IconButton(t, "new-tab", gopu.IconPlus).Tooltip("New tab"),
		gopu.IconButton(t, "split-v", gopu.IconColumns).Tooltip("Split vertically"),
		gopu.IconButton(t, "split-h", gopu.IconRows).Tooltip("Split horizontally"),
		gopu.Col().W(gopu.Px(1)).H(gopu.Px(18)).Bg(t.Border).Margin(0, 6),
		gopu.Text(s.size).Fg(t.TextDim).Size(12),
	).Gap(2).Align(gopu.Center)
}

func pane(id, title string, lines []string) *gopu.El {
	body := gopu.Scroll(gopu.Text(strings.Join(lines, "\n")).Class("pane-text").NoWrap()).ScrollAxes(true, true).Grow(1)
	return paneWith(id, title, body)
}

var start = time.Now()

// graph is a canvas: a load graph that scrolls by itself.
func graph() *gopu.El {
	return gopu.Canvas(func(p *gopu.Painter) {
		w, h := p.Size()
		const pad, step = 10, 6
		left, top, right, bottom := float32(pad+28), float32(pad), w-pad, h-pad-14
		if right-left < 20 || bottom-top < 20 {
			return
		}
		dim := p.Foreground().WithAlpha(0.45)
		small := gopu.TextStyle{Size: 11, Color: dim}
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
		p.Box(last[0]-4, last[1]-4, 8, 8, gopu.BoxStyle{Fill: t.Accent, Radius: [4]float32{4, 4, 4, 4}})
		p.Text(left, bottom+4, "cpu · last 60s", small)
		p.Animate()
	}).Grow(1)
}

func paneWith(id, title string, body *gopu.El) *gopu.El {
	header := gopu.Row(
		gopu.Text(title).Size(11).Fg(t.TextDim).Ellipsis(),
		gopu.Spacer(),
		gopu.Row(gopu.Icon(gopu.IconClose, 12)).ID(id+":close").H(gopu.Px(18)).W(gopu.Px(22)).
			Justify(gopu.Center).Align(gopu.Center).Radius(4).Fg(t.TextDim).Cursor(gopu.CursorPointer).
			Hover(func(st *gopu.Style) { st.Background, st.Foreground = t.Hover, t.Text }),
	).Class("pane-header").Align(gopu.Center).Shrink(0)
	return gopu.Col(header, body).Key(id).Class("pane").Clip()
}

// sheet styles the panes; -css adds the user's sheet after it.
var sheet = `
:root { --pane: #1f232b; --pane-hover: ` + fmt.Sprintf("rgba(%g, %g, %g, 0.6)", t.Accent.R*255, t.Accent.G*255, t.Accent.B*255) + `; }
.pane {
	background: var(--pane); border: 1px solid var(--border); border-radius: 8px;
	transition: 150ms;
}
.pane:hover { border-color: var(--pane-hover); }
.pane-header { background: var(--titlebar); padding: 2px 4px 2px 8px; }
.pane-text { font-family: monospace; font-size: 13px; padding: 6px 10px; }
`

func helpLines() []string {
	lines := []string{"gopu — a GPU toolkit for Go 🚀", "", "Commands:"}
	for _, c := range []string{"server", "config", "keymap", "login", "home", "hosts", "whoami", "completion", "terminfo", "skill", "help", "version"} {
		lines = append(lines, fmt.Sprintf("  %-12s %s", c, "does something with "+c))
	}
	lines = append(lines, "", "Options:", "  -h, --help       help for gopu", "  -v, --verbose    increase verbosity", "", "(this pane scrolls)")
	return lines
}

func dialog(s *state) *gopu.El {
	return gopu.Col(
		gopu.Text("New tab ✨").Size(16).Bold(),
		gopu.Text("Give the tab a name. Enter creates it, Escape cancels; the notes below are optional and can span several lines.").Fg(t.TextDim),
		gopu.TextInput(t, "tab-name", s.draft).Placeholder("e.g. build server").W(gopu.Px(320)),
		gopu.TextArea(t, "tab-notes", s.notes).Placeholder("Notes (Ctrl+Enter creates)").W(gopu.Px(320)).H(gopu.Px(90)),
		gopu.Row(
			gopu.Spacer(),
			gopu.Button(t, "cancel", "Cancel"),
			gopu.PrimaryButton(t, "create", "Create"),
		).Gap(8),
	).Gap(12).MaxW(gopu.Px(340))
}

func view(s *state) *gopu.El {
	top := pane("p1", "zsh · ~", helpLines())
	left := pane("p2", "micro · ~", []string{"1 package main", "2", "3 func main() {", "4     println(\"hi\")", "5 }"})
	right := paneWith("p3", "htop · graph", graph())
	bottom := gopu.Split(t, "split-bottom", false, 0.5, left, right)
	var panes *gopu.El
	if s.splitV {
		panes = gopu.Split(t, "split-main-v", false, 0.4, top, bottom)
	} else {
		panes = gopu.Split(t, "split-main", true, 0.55, top, bottom)
	}
	status := gopu.Row(
		gopu.Text("april@ninjakittylx:~").Size(12),
		gopu.Spacer(),
		gopu.Text(s.lastEvent).Size(12).Fg(t.TextDim),
	).Padding(4, 12).Shrink(0).Bg(t.Titlebar)
	main := gopu.Col(
		gopu.Row(sidebarSlot(s), panes.Grow(1).Padding(8)).Grow(1).Basis(gopu.Px(0)),
		status,
	)
	return gopu.Stack(main, gopu.Modal(t, "modal-backdrop", s.modalOpen, dialog(s))).
		Titlebar(toolbar(s))
}

func main() {
	font := flag.String("font", "", `UI font family, e.g. "SF Pro Text" (default: the system's sans-serif)`)
	size := flag.Float64("font-size", 0, "UI font size in pixels (11pt is 14.67px at 96 DPI)")
	cssFile := flag.String("css", "", "a style sheet to restyle the demo with (see gopu.StyleSheet)")
	flag.Parse()
	if *font != "" {
		t.Font = *font
	}
	if *size > 0 {
		t.FontSize = float32(*size)
	}
	css := sheet
	if *cssFile != "" {
		b, err := os.ReadFile(*cssFile)
		if err != nil {
			log.Fatal(err)
		}
		css += "\n" + string(b)
	}
	ss, err := gopu.ParseStyleSheet(css)
	if err != nil {
		log.Fatal(err)
	}
	for _, p := range ss.Check(t) {
		log.Printf("style sheet: %s", p)
	}
	app, err := gopu.NewApp()
	if err != nil {
		log.Fatal(err)
	}
	win := app.NewWindow(gopu.WindowOptions{
		Title: "gopu demo", AppID: "gopu-demo",
		Width: 1100, Height: 700, MinWidth: 560, MinHeight: 360,
	})
	win.SetStyleSheet(ss)
	go func() {
		s := newState()
		create := func() {
			name := strings.TrimSpace(s.draft)
			if name == "" {
				name = fmt.Sprintf("tab %d", len(s.sessions)+1)
			}
			id := fmt.Sprintf("s%d", len(s.sessions)+1)
			s.sessions = append(s.sessions, session{id: id, title: name, sub: "new"})
			s.selected, s.modalOpen, s.draft, s.notes = id, false, "", ""
		}
		for {
			win.Show(view(s))
			ev, ok := <-win.Events()
			if !ok {
				return
			}
			switch ev := ev.(type) {
			case gopu.Click:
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
				case strings.HasPrefix(ev.ID, "s"):
					s.selected = ev.ID
				}
			case gopu.Dismiss:
				s.menuOpen = false
			case gopu.TextChanged:
				if ev.ID == "tab-notes" {
					s.notes = ev.Text
				} else {
					s.draft = ev.Text
				}
			case gopu.Submit:
				create()
			case gopu.SplitChanged:
				s.lastEvent = fmt.Sprintf("%s → %.2f", ev.ID, ev.Ratio)
			case gopu.KeyPress:
				if ev.Key == gopu.KeyEscape && s.modalOpen {
					s.modalOpen = false
					continue
				}
				s.lastEvent = fmt.Sprintf("key %q (%#x)", ev.Text, uint32(ev.Key))
			case gopu.Resize:
				s.size = fmt.Sprintf("%.0f × %.0f", ev.W, ev.H)
			case gopu.CloseRequest:
				win.Close()
			}
		}
	}()
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
