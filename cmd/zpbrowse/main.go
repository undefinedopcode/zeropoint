// Command zpbrowse is a small web browser on zeropoint's own engine, for
// trying pages by hand: an address bar, back, forward and reload, the
// devtools (F12), and the link under the pointer in a status line.
//
//	zpbrowse [-nojs] [-dark] [-devtools] [-shot out.png] [URL-or-path]
//
// Nothing it does outlives it: cookies and localStorage are kept in
// memory only.
package main

import (
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// browser is the window's state; only the goroutine reading its events
// touches it.
type browser struct {
	t       zp.Theme
	win     *zp.Window
	page    *web.Zero
	dev     *web.DevTools
	addr    string // what the address bar shows
	typed   string // what's been typed into it since
	title   string
	status  string // the link under the pointer, or how loading went
	loading bool
}

func main() {
	noJS := flag.Bool("nojs", false, "don't run pages' scripts")
	dark := flag.Bool("dark", false, "a dark theme (and pages told so)")
	devOpen := flag.Bool("devtools", false, "open the devtools at the start")
	shot := flag.String("shot", "", "save a picture of the window to this PNG after a moment, and quit (for tests)")
	shotWait := flag.Duration("shot-wait", 3*time.Second, "with -shot: how long to wait first")
	flag.Parse()
	start := "about:blank"
	if flag.NArg() > 0 {
		start = address(flag.Arg(0))
		// (flags after the address too)
		flag.CommandLine.Parse(flag.Args()[1:])
	}

	app, err := zp.NewApp()
	if err != nil {
		log.Fatal(err)
	}
	b := &browser{t: zp.LookZeropoint.Theme(*dark), addr: start}
	var win *zp.Window
	b.page = web.NewZero(web.ZeroOptions{
		Fetcher: &web.NetFetcher{Cookies: web.NewCookieJar("")},
		Dark:    *dark,
		Theme:   &b.t,
		Scripts: !*noJS,
		Console: func(level, msg string) { fmt.Fprintf(os.Stderr, "console.%s: %s\n", level, msg) },
		// The page on its own thread: a prototype (docs/page-thread-design.md).
		Thread: os.Getenv("ZP_PAGE_THREAD") == "1",
	})
	b.dev = web.NewDevTools("dev")
	b.dev.Copy = app.SetClipboard
	b.dev.Save = saveTrace
	if *devOpen {
		b.dev.Toggle()
	}
	win = app.NewWindow(zp.WindowOptions{Title: "zpbrowse", Width: 1100, Height: 800, Theme: &b.t})
	b.win = win
	win.SetShortcuts([]zp.Shortcut{
		{ID: "devtools", Key: web.KeyF12},
		{ID: "devtools", Key: 'i', Mods: zp.ModCtrl | zp.ModShift},
		{ID: "address", Key: 'l', Mods: zp.ModCtrl},
		{ID: "reload", Key: zp.KeyF5},
		{ID: "reload", Key: 'r', Mods: zp.ModCtrl},
		{ID: "back", Key: zp.KeyLeft, Mods: zp.ModAlt},
		{ID: "forward", Key: zp.KeyRight, Mods: zp.ModAlt},
	})
	go func() {
		defer app.Post(app.Quit)
		defer b.page.Close()
		b.show()
		b.load(start)
		if *shot != "" {
			go func() {
				time.Sleep(*shotWait)
				app.Post(func() { win.Capture("root") })
			}()
		}
		// With the devtools open, the console's new lines are shown as
		// they come (the page may log, or answer the prompt, later).
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		events := win.Events()
		for {
			var ev zp.Event
			select {
			case e, ok := <-events:
				if !ok {
					return
				}
				ev = e
			case <-tick.C:
				if b.dev.Changed(b.page) {
					b.show()
				}
				continue
			}
			if _, ok := ev.(zp.CloseRequest); ok {
				return
			}
			if c, ok := ev.(zp.Captured); ok && c.ID == "root" {
				if f, err := os.Create(*shot); err == nil && c.Image != nil {
					png.Encode(f, c.Image)
					f.Close()
				}
				return
			}
			b.event(ev)
			b.show()
		}
	}()
	app.Run()
}

// event updates the browser from one of its window's events.
func (b *browser) event(ev zp.Event) {
	if b.dev.Event(b.page, ev) {
		return
	}
	switch ev := ev.(type) {
	case zp.Click:
		switch ev.ID {
		case "back":
			b.page.Back()
		case "forward":
			b.page.Forward()
		case "reload":
			if b.loading {
				b.page.Stop()
			} else {
				b.page.Reload()
			}
		case "devbtn":
			b.dev.Toggle()
		}
	case zp.ShortcutPressed:
		switch ev.ID {
		case "devtools":
			b.dev.Toggle()
		case "address":
			b.win.Focus("addr")
		case "reload":
			b.page.Reload()
		case "back":
			b.page.Back()
		case "forward":
			b.page.Forward()
		}
	case zp.TextChanged:
		if ev.ID == "addr" {
			b.typed = ev.Text
		}
	case zp.Submit:
		if ev.ID == "addr" {
			u := address(ev.Text)
			b.addr, b.typed = u, ""
			b.load(u)
			b.win.Focus("page")
		}
	case zp.WebNavigated:
		b.addr, b.typed, b.loading = ev.URL, "", true
		b.status = "Loading " + ev.URL + "…"
	case zp.WebTitleChanged:
		b.title = ev.Title
	case zp.WebLoaded:
		b.loading = false
		b.status = ""
		if ev.Err != "" {
			b.status = ev.URL + ": " + ev.Err
		}
	case zp.WebLinkHovered:
		b.status = ev.URL
	case zp.WebOpenRequested:
		// One window: a new window's page loads here instead; other
		// schemes (mailto:) are only reported.
		if strings.HasPrefix(ev.URL, "http:") || strings.HasPrefix(ev.URL, "https:") || strings.HasPrefix(ev.URL, "file:") {
			b.page.Load(ev.URL)
		} else {
			b.status = "Not opened: " + ev.URL
		}
	}
}

// load shows the page at u (about:blank: an empty one).
func (b *browser) load(u string) {
	if u == "about:blank" {
		b.page.LoadHTML("", u)
		return
	}
	b.page.Load(u)
}

// show puts the window's tree up as the state stands.
func (b *browser) show() {
	t := &b.t
	title := "zpbrowse"
	if os.Getenv("ZP_PAGE_THREAD") == "1" {
		title = "zpbrowse (page thread)"
	}
	if b.title != "" {
		title = b.title + " – " + title
	}
	b.win.SetTitle(title)
	reload := "Reload"
	if b.loading {
		reload = "Stop"
	}
	addr := b.addr
	if b.typed != "" {
		addr = b.typed
	}
	bar := zp.Row(
		zp.Button(t, "back", "◀").Tooltip("Back (Alt+Left)"),
		zp.Button(t, "forward", "▶").Tooltip("Forward (Alt+Right)"),
		zp.Button(t, "reload", reload).Tooltip("Reload (F5)"),
		zp.TextInput(t, "addr", addr).Placeholder("Address or path").W(zp.Px(200)).Grow(1),
		zp.Button(t, "devbtn", "DevTools").Tooltip("F12"),
	).Gap(6).Padding(6, 8)
	status := b.status
	if status == "" {
		status = " "
	}
	page := b.dev.View(t, b.page, zp.WebView(t, "page", b.page).Grow(1))
	b.win.Show(zp.Col(
		bar,
		page.Grow(1),
		zp.Row(zp.Text(status).Fg(t.TextDim).Size(12), zp.Spacer()).Padding(3, 8),
	).ID("root").Grow(1))
}

// address is what was typed as a URL: a URL as it is, a path that exists
// as a file URL, otherwise a host or address given https.
func address(s string) string {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "about:blank"
	case strings.Contains(s, "://") || strings.HasPrefix(s, "about:") || strings.HasPrefix(s, "data:"):
		return s
	}
	if _, err := os.Stat(s); err == nil {
		if abs, err := filepath.Abs(s); err == nil {
			return "file://" + filepath.ToSlash(abs)
		}
	}
	if strings.HasPrefix(s, "localhost") || strings.HasPrefix(s, "127.") {
		return "http://" + s
	}
	return "https://" + s
}

// saveTrace writes a trace in the current directory.
func saveTrace(z *web.Zero, har, secrets bool) {
	go func() {
		name := "page-" + time.Now().Format("20060102-150405") + map[bool]string{true: ".har", false: ".trace.zip"}[har]
		f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err == nil {
			if har {
				err = z.HAR(f, secrets)
			} else {
				err = z.SaveTrace(f, web.TraceOptions{Secrets: secrets, App: "zpbrowse"})
			}
			f.Close()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "trace:", err)
			return
		}
		fmt.Fprintln(os.Stderr, "saved", name)
	}()
}
