// gopu-demo is the first milestone's showcase: gopu-drawn window chrome,
// a sidebar, a toolbar and split panes in the style of a terminal
// multiplexer, with hover transitions and events on a channel.
//
//	go run ./cmd/gopu-demo
package main

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/undefinedopcode/gopu"
)

var t = &gopu.DarkTheme

type state struct {
	selected string
	clicks   int
	lastKey  string
	size     string
	splitV   bool
}

var sessions = []struct{ id, title, sub string }{
	{"s1", "april@ninjakittylx:~", "~ · 3 panes"},
	{"s2", "april@ninjakittylx:~", "~"},
	{"s3", "Window 30fdace4", "brisk-drake"},
}

func sidebar(s *state) *gopu.El {
	items := gopu.Col().Gap(4)
	for _, it := range sessions {
		sel := it.id == s.selected
		card := gopu.Row(
			gopu.Col().W(gopu.Px(44)).H(gopu.Px(30)).Radius(4).Bg(t.Titlebar).Border(1, t.Border),
			gopu.Col(
				gopu.Text(it.title).Bold(),
				gopu.Text(it.sub).Fg(t.TextDim).Size(11),
			).Gap(2),
		).ID(it.id).Key(it.id).Gap(10).Padding(8).Radius(8).Align(gopu.Center).
			Border(1.5, gopu.Transparent).Cursor(gopu.CursorPointer).Transition(150 * time.Millisecond).
			Hover(func(st *gopu.Style) { st.Background = t.Hover })
		if sel {
			card.Bg(t.Accent.WithAlpha(0.14)).Border(1.5, t.Accent)
		}
		items.Kids(card)
	}
	return gopu.Col(
		gopu.Row(gopu.Text("○ Default •").Bold()).Justify(gopu.Center).Padding(8),
		gopu.Text("LOCAL").Size(10).Fg(t.TextDim).Bold().Margin(4, 6),
		items,
		gopu.Spacer(),
		gopu.Row(gopu.Text("+ New Tab")).ID("new-tab").Justify(gopu.Center).Padding(8).Radius(6).
			Cursor(gopu.CursorPointer).Transition(t.Transition).
			Hover(func(st *gopu.Style) { st.Background = t.Hover }),
	).W(gopu.Px(250)).Shrink(0).Padding(10).Gap(6).Bg(t.Titlebar.Mix(t.Window, 0.5))
}

func toolbar(s *state) *gopu.El {
	return gopu.Row(
		gopu.IconButton(t, "add", "+"),
		gopu.IconButton(t, "split-v", "◫"),
		gopu.IconButton(t, "split-h", "⊟"),
		gopu.IconButton(t, "search", "⌕"),
		gopu.Col().W(gopu.Px(1)).H(gopu.Px(18)).Bg(t.Border).Margin(0, 6),
		gopu.PrimaryButton(t, "count", fmt.Sprintf("Clicked %d", s.clicks)),
		gopu.Button(t, "reset", "Reset"),
		gopu.Spacer(),
		gopu.Text(s.size).Fg(t.TextDim).Size(12),
	).Gap(4).Padding(6, 10).Align(gopu.Center).Shrink(0).
		Bg(t.Titlebar).Border(0, t.Border)
}

func pane(id, title string, lines []string) *gopu.El {
	header := gopu.Row(
		gopu.Text(title).Size(11).Fg(t.TextDim),
		gopu.Spacer(),
		gopu.IconButton(t, id+":close", "✕").H(gopu.Px(18)).W(gopu.Px(22)),
	).Padding(2, 4, 2, 8).Align(gopu.Center).Shrink(0).Bg(t.Titlebar)
	body := gopu.Text(strings.Join(lines, "\n")).Mono().Size(13).Padding(6, 10)
	return gopu.Col(header, body).Key(id).Grow(1).Basis(gopu.Px(0)).
		Bg(gopu.Hex("#1f232b")).Border(1, t.Border).Radius(8).Clip().
		Transition(t.Transition).
		Hover(func(st *gopu.Style) { st.BorderColor = t.Accent.WithAlpha(0.6) })
}

var helpLines = []string{
	"gopu — a GPU toolkit for Go",
	"",
	"Server:",
	"  server       Manage the server",
	"  config       Work with the config file",
	"  keymap       Show what each key does",
	"",
	"Options:",
	"  -h, --help       help for gopu",
	"  -v, --verbose    increase verbosity",
}

func view(s *state) *gopu.El {
	top := pane("p1", "zsh · ~", helpLines)
	left := pane("p2", "micro · ~", []string{"1 package main", "2", "3 func main() {", "4     println(\"hi\")", "5 }"})
	right := pane("p3", "vim · ~", []string{"~", "~", "~      VIM - Vi IMproved", "~", "~   version 9.2"})
	var panes *gopu.El
	if s.splitV {
		panes = gopu.Row(top, left, right).Gap(8)
	} else {
		panes = gopu.Col(top, gopu.Row(left, right).Gap(8).Grow(1).Basis(gopu.Px(0))).Gap(8)
	}
	status := gopu.Row(
		gopu.Text("april@ninjakittylx:~").Size(12),
		gopu.Spacer(),
		gopu.Text("last key: "+s.lastKey).Size(12).Fg(t.TextDim),
	).Padding(4, 12).Shrink(0).Bg(t.Titlebar)
	return gopu.Col(
		toolbar(s),
		gopu.Row(sidebar(s), panes.Grow(1).Padding(8)).Grow(1).Basis(gopu.Px(0)),
		status,
	)
}

func main() {
	app, err := gopu.NewApp()
	if err != nil {
		log.Fatal(err)
	}
	win := app.NewWindow(gopu.WindowOptions{
		Title: "gopu demo", AppID: "gopu-demo",
		Width: 1100, Height: 700, MinWidth: 560, MinHeight: 360,
	})
	go func() {
		s := &state{selected: "s1", lastKey: "—"}
		for {
			win.Show(view(s))
			ev, ok := <-win.Events()
			if !ok {
				return
			}
			switch ev := ev.(type) {
			case gopu.Click:
				switch ev.ID {
				case "count":
					s.clicks++
				case "reset":
					s.clicks = 0
				case "split-v":
					s.splitV = true
				case "split-h":
					s.splitV = false
				case "s1", "s2", "s3":
					s.selected = ev.ID
				}
			case gopu.KeyPress:
				if ev.Key == gopu.KeyEscape {
					win.Close()
					continue
				}
				s.lastKey = fmt.Sprintf("%q (keysym %#x)", ev.Text, uint32(ev.Key))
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
