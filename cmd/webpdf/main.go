// Command webpdf prints a web page to a PDF, as a browser's "Save as PDF"
// does, without opening a window:
//
//	webpdf [-js] [-o page.pdf] URL
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web"
)

func main() {
	out := flag.String("o", "page.pdf", "the PDF to write")
	js := flag.Bool("js", false, "run the page's scripts")
	size := flag.String("size", "a4", "the paper: a4 or letter")
	land := flag.Bool("landscape", false, "turn the paper on its side")
	margin := flag.Float64("margin", 0.4, "the margins, in inches")
	backs := flag.Bool("backgrounds", false, "print backgrounds")
	heads := flag.Bool("headers", false, "print the date, title, address and page numbers in the margins")
	settle := flag.Duration("settle", 500*time.Millisecond, "how long to give the page once it's loaded")
	wait := flag.Duration("wait", 30*time.Second, "how long to wait for the page")
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	u := flag.Arg(0)
	if !strings.Contains(u, "://") {
		p, err := filepath.Abs(u)
		if err != nil {
			log.Fatal(err)
		}
		u = "file://" + p
	}
	o := web.PrintOptions{W: 595.276, H: 841.89, Backgrounds: *backs, Headers: *heads}
	if *size == "letter" {
		o.W, o.H = 612, 792
	}
	if *land {
		o.W, o.H = o.H, o.W
	}
	for i := range o.Margins {
		o.Margins[i] = *margin * 72
	}
	save := func(z *web.Zero) error {
		t := time.Now()
		p, err := z.Print(o)
		if err == nil {
			err = os.WriteFile(*out, p.PDF, 0o644)
		}
		if err == nil {
			fmt.Printf("%s: %d pages, %d KB, %v\n", *out, p.Count, len(p.PDF)/1024, time.Since(t).Round(time.Millisecond))
		}
		return err
	}
	z := web.NewZero(web.ZeroOptions{Scripts: *js, Thread: true,
		Dialogs: func(_ context.Context, z *web.Zero, d web.Dialog) web.DialogAnswer {
			if d.Kind == "print" { // (the page prints itself)
				if err := save(z); err != nil {
					log.Print(err)
				}
			}
			return web.DialogAnswer{}
		}})
	defer z.Close()
	z.Resize(1024, 768, 1)
	z.Load(u)
	// It's drawn as in a window, to nowhere: that's what drives a page.
	ts := text.New(1024, nil)
	draw := func(d time.Duration, more func() bool) {
		for end := time.Now().Add(d); time.Now().Before(end) && more(); time.Sleep(16 * time.Millisecond) {
			ts.BeginFrame()
			z.Paint(canvasx.NewPainter(&render.List{}, ts, 1024, 768, 1, time.Now(), true).(*zp.Painter))
		}
	}
	draw(2*time.Second, func() bool { return !z.Status().Loading }) // (till it's started)
	draw(*wait, func() bool { return z.Status().Loading })
	draw(*settle, func() bool { return true })
	if err := save(z); err != nil {
		log.Fatal(err)
	}
}
