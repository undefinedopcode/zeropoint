// Command webshot renders a web page with one of zeropoint's web engines
// and saves it as a PNG: the view at a given size, as a browser's window
// would show it. scripts/webcorpus.sh runs it over the test corpus to
// put each engine beside Chrome.
//
//	webshot [-w 1024] [-h 768] [-engine basic] [-dark] -o page.png URL-or-path
package main

import (
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

func main() {
	w := flag.Float64("w", 1024, "view width, logical pixels")
	h := flag.Float64("h", 768, "view height, logical pixels")
	out := flag.String("o", "page.png", "the PNG to write")
	engine := flag.String("engine", "basic", "the engine: basic")
	dark := flag.Bool("dark", false, "a dark theme (pages that follow it)")
	wait := flag.Duration("wait", 20*time.Second, "how long to wait for the page")
	settle := flag.Duration("settle", 400*time.Millisecond, "how long after it loads to capture")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: webshot [flags] URL-or-path")
		os.Exit(2)
	}

	var page web.Engine
	switch *engine {
	case "basic":
		page = web.NewBasic(web.BasicOptions{})
	default:
		log.Fatalf("no engine %q", *engine)
	}
	defer page.Close()

	app, err := zp.NewApp()
	if err != nil {
		log.Fatal(err)
	}
	t := zp.LookZeropoint.Theme(*dark)
	// The window is larger than the view, which is fixed at the size
	// asked for: the window's own frame and title bar don't take from it.
	win := app.NewWindow(zp.WindowOptions{Title: "webshot", Width: float32(*w) + 40, Height: float32(*h) + 80, Theme: &t})
	status := 0
	go func() {
		defer app.Post(app.Quit)
		win.Show(zp.Col(zp.WebView(&t, "page", page).W(zp.Px(float32(*w))).H(zp.Px(float32(*h))).Shrink(0)).Grow(1))
		page.Load(flag.Arg(0))
		timeout := time.After(*wait)
		loaded := false
		var captureAt <-chan time.Time
		for {
			select {
			case ev, ok := <-win.Events():
				if !ok {
					return
				}
				switch ev := ev.(type) {
				case zp.WebLoaded:
					if ev.Err != "" {
						log.Printf("%s: %s", ev.URL, ev.Err)
					}
					if !loaded {
						loaded = true
						captureAt = time.After(*settle)
					}
				case zp.Captured:
					if ev.Image == nil {
						log.Print("captured nothing")
						status = 1
						return
					}
					f, err := os.Create(*out)
					if err == nil {
						err = png.Encode(f, ev.Image)
						f.Close()
					}
					if err != nil {
						log.Print(err)
						status = 1
					}
					return
				}
			case <-captureAt:
				captureAt = nil
				win.Capture("page")
			case <-timeout:
				log.Print("timed out")
				status = 1
				return
			}
		}
	}()
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
	os.Exit(status)
}
