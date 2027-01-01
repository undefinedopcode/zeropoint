package web

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/pdf"
)

// printedText is the text on each page of a PDF, and its links.
func printedText(t *testing.T, data []byte) (pages, links []string, doc *pdf.Doc) {
	t.Helper()
	doc, err := pdf.Open(data, "", pdfCache())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(doc.Close)
	for i := range doc.Sizes {
		rs, err := doc.Text(i)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, r := range rs {
			b.WriteString(r.Text + "\n")
		}
		pages = append(pages, b.String())
		ls, _ := doc.Links(i)
		for _, l := range ls {
			links = append(links, l.URL)
		}
	}
	return pages, links, doc
}

var printLetter = PrintOptions{W: 612, H: 792, Margins: [4]float64{28.8, 28.8, 28.8, 28.8}}

// A page is styled and laid out for paper, broken between lines, and put
// back.
func TestPrint(t *testing.T) {
	const src = `<!doctype html><title>Report</title><style>
@media print { .screen { display: none } #m::after { content: "paper" } }
#box { width: 100px; transition: width 1s } @media print { #box { width: 200px } }
body { font: 16px/20px sans-serif }
</style><p id=m>on </p><p class=screen>screen only</p><div id=box>box</div>
<a href="/there?a=(b)">link</a> <input value="typed"><input type=password value="hunter2">
<table><thead><tr><th>Heading</thead><tbody id=rows></tbody></table>
<p style="break-before:page">after a break</p><img src=no.png alt="" loading=lazy>
<script>
let s = ""; for (let i = 0; i < 90; i++) s += "<tr><td>row" + i + "!</td></tr>"; rows.innerHTML = s
window.log = []
for (const k of ["beforeprint", "afterprint"]) addEventListener(k, () => log.push(k + matchMedia("print").matches))
matchMedia("print").onchange = e => log.push("media" + e.matches)
addEventListener("transitionrun", () => log.push("moved"))
</script>`
	z := scripted(t, &site{pages: map[string]string{"https://p.test/": src}}, "https://p.test/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	eval(t, z, `scrollTo(0, 500)`)
	z.Settle(testText, 800, 600, 20*time.Millisecond)
	look := `JSON.stringify([scrollY, document.documentElement.scrollHeight, box.offsetWidth, innerWidth, document.body.offsetWidth])`
	was := eval(t, z, look)
	o := printLetter
	o.Headers = true
	p, err := z.Print(o)
	if err != nil {
		t.Fatal(err)
	}
	if now := eval(t, z, look); now != was {
		t.Errorf("after printing the page is %s, not %s", now, was)
	}
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	if got := eval(t, z, `log.join()`); got != "beforeprintfalse,mediatrue,mediafalse" {
		t.Errorf("the page heard %s", got)
	}
	pages, links, doc := printedText(t, p.PDF)
	if p.Count != len(pages) || p.Count < 4 || p.Title != "Report" {
		t.Fatalf("%d pages (%d), title %q", p.Count, len(pages), p.Title)
	}
	all := strings.Join(pages, "\f")
	for _, want := range []string{"paper", "typed", "•••••••", "row0!", "row89!", "after a break", "Report", "https://p.test/"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q isn't printed", want)
		}
	}
	for _, no := range []string{"screen only", "hunter2"} {
		if strings.Contains(all, no) {
			t.Errorf("%q is printed", no)
		}
	}
	for i, s := range pages[:p.Count-1] {
		if !strings.Contains(s, "Heading") {
			t.Errorf("sheet %d has no table head: %q", i+1, s)
		}
	}
	if last := pages[p.Count-1]; strings.Contains(last, "row") || !strings.Contains(last, "after a break") {
		t.Errorf("the last sheet has %q", last)
	}
	if strings.Count(all, "row44!") != 1 {
		t.Errorf("row 44 is printed %d times", strings.Count(all, "row44!"))
	}
	if len(links) != 1 || links[0] != "https://p.test/there?a=(b)" {
		t.Errorf("links %q", links)
	}
	if s := doc.Sizes[0]; math.Abs(s.W-612) > 0.5 || math.Abs(s.H-792) > 0.5 {
		t.Errorf("the sheet is %v", s)
	}
	o.Sheets = []int{2}
	eval(t, z, `log.length = 0`)
	defer func() {
		z.DonePrinting()
		z.DonePrinting()
		if got := eval(t, z, `log.join()`); got != "mediatrue,mediafalse,afterprintfalse" {
			t.Errorf("printed again, the page heard %s", got)
		}
	}()
	if p2, err := z.Print(o); err != nil || p2.Count != p.Count {
		t.Error("one sheet:", err)
	} else if one, _, _ := printedText(t, p2.PDF); len(one) != 1 || untimed(one[0]) != untimed(pages[1]) {
		t.Errorf("sheet 2 alone is %q", one)
	}
}

// @page sets the paper and margins.
func TestPrintOwnPage(t *testing.T) {
	for css, want := range map[string]struct {
		w, h         float64
		size, margin bool
	}{
		`@page { size: A5 landscape; margin: 1cm 2cm }`:              {mm(210), mm(148), true, true},
		`@page { size: 4in 6in }`:                                    {288, 432, true, false},
		`@page { size: landscape }`:                                  {792, 612, true, false},
		`@page { size: 10% } @page :first { margin: 0; size: A3 }`:   {612, 792, false, false},
		`@media screen { @page { size: A3 } }`:                       {612, 792, false, false},
		`@media print { @page { margin-left: 0; margin-top: 3em } }`: {612, 792, false, true},
	} {
		z := scripted(t, &site{pages: map[string]string{"https://p.test/": "<style>" + css + "</style>x"}}, "https://p.test/")
		z.Settle(testText, 800, 600, 10*time.Millisecond)
		p, err := z.Print(printLetter)
		if err != nil {
			t.Fatal(css, err)
		}
		if math.Abs(p.W-want.w) > 0.1 || math.Abs(p.H-want.h) > 0.1 || p.OwnSize != want.size || p.OwnMargins != want.margin {
			t.Errorf("%s: %v×%v %v %v", css, p.W, p.H, p.OwnSize, p.OwnMargins)
		}
	}
}

// window.print waits for the page to load, blocks the script, and the
// page can be printed meanwhile; a frame's prints the frame.
func TestWindowPrint(t *testing.T) {
	type sent struct {
		text string
		err  error
	}
	got := make(chan sent, 4)
	print := func(_ context.Context, z *Zero, d Dialog) DialogAnswer {
		if d.Kind != "print" {
			return DialogAnswer{}
		}
		p, err := z.Print(printLetter)
		s := sent{err: err}
		if err == nil {
			pages, _, _ := printedText(t, p.PDF)
			s.text = strings.Join(pages, "\f")
		}
		got <- s
		return DialogAnswer{}
	}
	pages := map[string]string{
		"https://p.test/": `<p>the page</p><iframe id=f src=/in></iframe><script>window.n = 0
print(); print(); n = 1
addEventListener("beforeprint", () => n += 10)
addEventListener("afterprint", () => n++)</script>`,
		"https://p.test/in": `<p>within`,
	}
	w := &threadWindow{z: NewZero(ZeroOptions{Scripts: true, Thread: true, Fetcher: &site{pages: pages}, Dialogs: print}), wakes: make(chan struct{}, 1)}
	defer w.z.Close()
	w.z.Resize(400, 300, 1)
	w.z.Load("https://p.test/")
	stop := make(chan struct{})
	defer close(stop)
	take := func(want, not string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			w.frame()
			select {
			case s := <-got:
				if s.err != nil || !strings.Contains(s.text, want) || not != "" && strings.Contains(s.text, not) {
					t.Errorf("printed %q, %v", s.text, s.err)
				}
				return
			default:
			}
		}
		t.Fatal("nothing's printed")
	}
	take("the page", "")
	var n string
	w.z.call(5*time.Second, func() { n, _ = w.z.js.evalString(`String(n)`) })
	if n != "12" {
		t.Errorf("the page heard %s, not 12", n)
	}
	w.z.call(5*time.Second, func() { w.z.js.evalString(`setTimeout(() => f.contentWindow.print()); 0`) })
	take("within", "the page")
	select {
	case s := <-got:
		t.Errorf("printed again: %q", s.text)
	default:
	}
}

// Columns are filled to a sheet's end and go on on the next; what's
// beside a float that went to the next sheet makes room for it there; a
// heading's kept with what's under it.
func TestPrintColumnsFloats(t *testing.T) {
	const src = `<!doctype html><style>body{margin:0;font:15px/20px sans-serif} p,ol{margin:0}
#f{break-inside:avoid;float:right;width:300px;height:300px} h2{break-after:avoid;margin:0} li{break-inside:avoid-column}</style>
<div style="height:800px">tall</div><div id=f>float</div><p id=p></p>
<div style="break-before:page;height:950px">next</div><div><h2>Title</h2></div><span></span><div></div><div style="columns:2"><ol id=ol></ol></div><p>the end</p>
<script>p.textContent = "word ".repeat(1200)
ol.innerHTML = Array.from({length: 150}, (_, i) => "<li>item" + i + "!" + (i == 90 ? "<br>tall".repeat(20) : "") + "</li>").join("")</script>`
	z := scripted(t, &site{pages: map[string]string{"https://p.test/": src}}, "https://p.test/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	p, err := z.Print(printLetter)
	if err != nil {
		t.Fatal(err)
	}
	pages, _, doc := printedText(t, p.PDF)
	on := func(s string) int {
		for i, p := range pages {
			if strings.Contains(p, s) {
				return i
			}
		}
		return -1
	}
	if on("tall") != 0 || on("float") != 1 {
		t.Errorf("the float's on sheet %d", on("float"))
	}
	// Words beside the float on sheet 2 stop short of it.
	rs, _ := doc.Text(1)
	const right = 28.8 + (742-300)*0.75 // (742: a sheet's width in px)
	for _, r := range rs {
		if strings.Contains(r.Text, "word") && r.Y < 28.8+290*0.75 && r.X+r.W > right+12 {
			t.Errorf("words under the float: to %v at %v", r.X+r.W, r.Y)
		}
	}
	all := strings.Join(pages, "\f")
	for i := range 150 {
		if n := strings.Count(all, fmt.Sprintf("item%d!", i)); n != 1 {
			t.Errorf("item %d is printed %d times", i, n)
		}
	}
	if a := on("Title"); a < 0 || a != on("item0!") {
		t.Errorf("the title's on %d, its list on %d", a, on("item0!"))
	}
	if a, b := on("item149!"), on("the end"); a <= on("item0!") || a != b {
		t.Errorf("the list ends on %d, what follows is on %d", a, b)
	}
}

// A page that hasn't been shown can be printed, and shown after.
func TestPrintUnseen(t *testing.T) {
	z := NewZero(ZeroOptions{Scripts: true})
	defer z.Close()
	z.LoadHTML(`<p id=p>words<script>1</script>`, "https://p.test/")
	for end := time.Now().Add(5 * time.Second); z.Status().Loading && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	p, err := z.Print(printLetter)
	if err != nil {
		t.Fatal(err)
	}
	if pages, _, _ := printedText(t, p.PDF); len(pages) != 1 || !strings.Contains(pages[0], "words") {
		t.Errorf("printed %q", pages)
	}
	z.Settle(testText, 800, 600, 10*time.Millisecond)
	if w := eval(t, z, `innerWidth + " " + p.offsetWidth`); w != "800 784" {
		t.Error("then it's", w)
	}
}

// untimed is a sheet's text without the time in its header: the next may be
// printed in the next minute.
func untimed(s string) string { return sheetTime.ReplaceAllString(s, "") }

var sheetTime = regexp.MustCompile(`\b\d?\d:\d\d\b`)
