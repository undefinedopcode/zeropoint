// Command webshot renders a web page with one of zeropoint's web engines
// and saves it as a PNG: the view at a given size, as a browser's window
// would show it. scripts/webcorpus.sh runs it over the test corpus to
// put each engine beside Chrome.
//
//	webshot [-w 1024] [-h 768] [-engine basic] [-dark] -o page.png URL-or-path
package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
	"github.com/undefinedopcode/zeropoint/web/block"
)

// engines makes each engine by name; files built with tags add more.
var engines = map[string]func() web.Engine{
	"basic": func() web.Engine { return web.NewBasic(web.BasicOptions{}) },
	"zero": func() web.Engine {
		o := web.ZeroOptions{Dark: darkFlag, Scripts: jsFlag, Fetcher: &web.NetFetcher{Cookies: web.NewCookieJar("")}}
		if blockLists != "" {
			var lists []string
			for _, f := range strings.Fields(blockLists) {
				b, err := os.ReadFile(f)
				if err != nil {
					log.Fatal(err)
				}
				lists = append(lists, string(b))
			}
			o.Blocker = block.NewEngine(lists...)
		}
		if cacheDir != "" {
			// Kept between runs, as a browser's profile is: responses
			// (and the WebAssembly compiled from them), cookies and
			// storage.
			httpCache = web.NewHTTPCache(filepath.Join(cacheDir, "http"))
			o.Fetcher = &web.NetFetcher{Cookies: web.NewCookieJar(filepath.Join(cacheDir, "cookies.json")), Cache: httpCache}
			o.StorageDir = filepath.Join(cacheDir, "storage")
		}
		if timeline != nil {
			// Nothing cached, so the load's every request is timed.
			o.Timeline = timeline
			o.Fetcher = &web.NetFetcher{Cookies: web.NewCookieJar(""), Timeline: timeline}
		}
		if jsFlag {
			o.Console = func(level, msg string) {
				// Long lines (URLs) lose their middles, keeping where in
				// a script a stack frame is.
				lines := strings.Split(msg, "\n")
				for i, l := range lines {
					if len(l) > 300 {
						lines[i] = strings.ToValidUTF8(l[:160], "") + "…" + strings.ToValidUTF8(l[len(l)-120:], "")
					}
				}
				msg = strings.Join(lines, "\n")
				fmt.Fprintf(os.Stderr, "console.%s: %s\n", level, msg)
			}
		}
		if darkFlag {
			o.Theme = &zp.DarkTheme // as an app would: its colours for pages that set none
		}
		z := web.NewZero(o)
		if o.Blocker != nil {
			atExit = append(atExit, func() { fmt.Printf("blocked: %d\n", z.Blocked()) })
		}
		return z
	},
}

// darkFlag is -dark, jsFlag -js and cacheDir -cache, for engines that
// take them when they're made (blockLists -block); timeline is -timing's.
var (
	darkFlag, jsFlag bool
	cacheDir         string
	blockLists       string
	httpCache        *web.HTTPCache // cacheDir's
	timeline         *web.Timeline
)

// atStart and atExit run before the app starts and after it ends (an
// engine's own setup: CEF re-runs this program as its subprocesses).
var atStart, atExit []func()

// post is the app's Post, once there's an app.
var post = func(func()) {}

func main() {
	for _, f := range atStart {
		f()
	}
	w := flag.Float64("w", 1024, "view width, logical pixels")
	h := flag.Float64("h", 768, "view height, logical pixels")
	out := flag.String("o", "page.png", "the PNG to write")
	engine := flag.String("engine", "basic", "the engine: basic, zero, or cef with -tags cef")
	dark := flag.Bool("dark", false, "a dark theme (pages that follow it)")
	cpuProfile := flag.String("cpuprofile", "", "write a CPU profile of the run here")
	jsProfile := flag.String("jsprofile", "", "write a profile of what the page's scripts ran here (pprof's form; zero, with -js)")
	memProfile := flag.String("memprofile", "", "write a heap profile here when the page is captured (what's live, after a GC)")
	wait := flag.Duration("wait", 20*time.Second, "how long to wait for the page")
	settle := flag.Duration("settle", 400*time.Millisecond, "how long after it loads to capture")
	scroll := flag.Duration("scroll", 0, "before capturing, scroll the page for this long and print frame rates, CPU and memory")
	scrollPx := flag.Float64("scroll-px", 40, "pixels per wheel step (every 16ms) for -scroll")
	click := flag.String("click", "", "before capturing, click at X,Y in the view (logical pixels)")
	typing := flag.String("type", "", "before capturing (after -click), type this text and press Enter")
	flag.BoolVar(&noEnter, "no-enter", false, "with -type, don't press Enter")
	find := flag.String("find", "", "before capturing, find this text in the page (zero)")
	hover := flag.String("hover", "", "before capturing, move the pointer to X,Y in the view")
	js := flag.Bool("js", false, "run the page's scripts (zero)")
	reader := flag.Bool("reader", false, "before capturing, show the page's reader view (zero)")
	selectAll := flag.Bool("select-all", false, "before capturing, select all the page's text (zero)")
	layouts := flag.Int("layouts", 0, "before capturing, lay the page out this many times again and print how long that took (zero)")
	evalJS := flag.String("eval", "", "before capturing, run this script in the page and print its value (zero, with -js)")
	flag.StringVar(&blockLists, "block", "", "block what these filter lists (files, with spaces between) say (zero)")
	flag.StringVar(&cacheDir, "cache", "", "keep responses (and WebAssembly compiled from them), cookies and storage in this directory between runs, as a browser profile does (zero; -timing still fetches afresh)")
	trace := flag.String("trace", "", "write a trace file (as the devtools save) here when the page is captured, for ztrace to read (zero)")
	timing := flag.Bool("timing", false, "fetch everything afresh (no cache) and print how the page loaded: its requests, and what the UI thread spent its time on (zero)")
	flag.Parse()
	darkFlag, jsFlag = *dark, *js
	if *timing {
		timeline = web.NewTimeline()
		atExit = append(atExit, func() { timeline.Report(os.Stdout) })
	}
	if *cpuProfile != "" {
		f, err := os.Create(*cpuProfile)
		if err != nil {
			log.Fatal(err)
		}
		pprof.StartCPUProfile(f)
		atExit = append(atExit, pprof.StopCPUProfile)
	}
	if *jsProfile != "" {
		f, err := os.Create(*jsProfile)
		if err != nil {
			log.Fatal(err)
		}
		if err := web.StartJSProfile(f); err != nil {
			log.Fatal(err)
		}
		atExit = append(atExit, func() { web.StopJSProfile(); f.Close() })
	}
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: webshot [flags] URL-or-path")
		os.Exit(2)
	}

	mk := engines[*engine]
	if mk == nil {
		log.Fatalf("no engine %q", *engine)
	}
	page := mk()
	if *trace != "" {
		z, ok := page.(*web.Zero)
		if !ok {
			log.Fatal("-trace is for -engine zero")
		}
		z.RecordBodies(true)
		z.StartRecording()
	}

	app, err := zp.NewApp()
	if err != nil {
		log.Fatal(err)
	}
	post = app.Post
	t := zp.LookZeropoint.Theme(*dark)
	// The window is larger than the view, which is fixed at the size
	// asked for: the window's own frame and title bar don't take from it.
	win := app.NewWindow(zp.WindowOptions{Title: "webshot", Width: float32(*w) + 40, Height: float32(*h) + 80, Theme: &t})
	status := 0
	go func() {
		defer app.Post(app.Quit)
		win.Show(zp.Col(zp.WebView(&t, "page", page).W(zp.Px(float32(*w))).H(zp.Px(float32(*h))).Shrink(0)).Grow(1))
		page.Load(flag.Arg(0))
		timeout := time.After(*wait + *scroll + *settle*3)
		loaded := false
		var captureAt <-chan time.Time
		benched := make(chan struct{})
		for {
			select {
			case ev, ok := <-win.Events():
				if !ok {
					return
				}
				switch ev := ev.(type) {
				case zp.WebNavigated:
					if *click != "" || *typing != "" {
						fmt.Println("navigated:", ev.URL)
					}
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
					if err == nil && *trace != "" {
						err = saveTrace(*trace, page.(*web.Zero), ev.Image)
					}
					if err != nil {
						log.Print(err)
						status = 1
					}
					return
				}
			case <-captureAt:
				if p, ok := page.(interface{ Parsing() bool }); ok && p.Parsing() {
					captureAt = time.After(*settle) // (until -wait's up)
					continue
				}
				captureAt = nil
				if *scroll > 0 || *click != "" || *typing != "" || *find != "" || *hover != "" || *selectAll || *reader || *evalJS != "" || *layouts > 0 {
					go func() {
						if *click != "" || *typing != "" {
							interact(app, page, *click, *typing)
							time.Sleep(*settle * 3)
						}
						if *find != "" || *hover != "" || *selectAll || *reader || *evalJS != "" {
							look(app, page, *find, *hover, *selectAll, *reader, *evalJS)
							time.Sleep(*settle)
						}
						if *layouts > 0 {
							timeLayout(app, page, *layouts)
						}
						if *scroll > 0 {
							scrollBench(app, win, float32(*w)/2, float32(*h)/2, page, *scroll, float32(*scrollPx))
						}
						close(benched)
					}()
				} else if ip, ok := page.(interface{ ImagesPending() int }); ok {
					// Wait for the page's images (a while at most).
					go func() {
						for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && ip.ImagesPending() > 0; {
							time.Sleep(50 * time.Millisecond)
						}
						time.Sleep(*settle)
						close(benched)
					}()
				} else {
					win.Capture("page")
				}
			case <-benched:
				benched = nil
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
	if *memProfile != "" { // while the page is still open
		if f, err := os.Create(*memProfile); err != nil {
			log.Print(err)
		} else {
			runtime.GC()
			pprof.WriteHeapProfile(f)
			f.Close()
		}
	}
	page.Close()
	for _, f := range atExit {
		f()
	}
	if httpCache != nil {
		httpCache.Flush()
	}
	os.Exit(status)
}

func saveTrace(name string, z *web.Zero, pic image.Image) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	z.StopRecording()
	err = z.SaveTrace(f, web.TraceOptions{App: "webshot", Picture: pic})
	return errors.Join(err, f.Close())
}
