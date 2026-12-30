package web

import (
	"fmt"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// ariaDump is a page's description, a line for each element.
func ariaDump(z *Zero) string {
	d := z.Accessible()
	if d == nil {
		return "none"
	}
	var b strings.Builder
	depth := make([]int, len(d.Elements))
	for i, e := range d.Elements {
		n := e.Node
		if n.Parent >= 0 {
			depth[i] = depth[n.Parent] + 1
		}
		kind := n.Kind
		switch {
		case n.Role == platform.A11yText:
			kind = "text"
		case i == 0:
			kind = "page"
		}
		fmt.Fprintf(&b, "%s%s %q", strings.Repeat("  ", depth[i]), kind, n.Label)
		if n.Value != "" {
			fmt.Fprintf(&b, " value=%q", n.Value)
		}
		if n.Desc != "" {
			fmt.Fprintf(&b, " desc=%q", n.Desc)
		}
		if n.Level > 0 {
			fmt.Fprintf(&b, " level=%d", n.Level)
		}
		if n.HasNum {
			fmt.Fprintf(&b, " %v in %v-%v", n.Num, n.Min, n.Max)
		}
		for _, s := range []struct {
			bit  uint32
			name string
		}{{platform.A11yChecked, "checked"}, {platform.A11yMixed, "mixed"}, {platform.A11ySelected, "selected"}, {platform.A11yDisabled, "off"},
			{platform.A11yExpandable, "expandable"}, {platform.A11yExpanded, "open"}, {platform.A11yFocused, "focused"}} {
			if n.State&s.bit != 0 {
				b.WriteString(" " + s.name)
			}
		}
		if e.Control != "" {
			b.WriteString(" control")
		}
		if n.ID == d.Focus {
			b.WriteString(" <focus>")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestAriaTree(t *testing.T) {
	z := scripted(t, onePage(ariaPageTest), "https://e.com/")
	z.Settle(testText, 800, 600, 300e6)
	eval(t, z, "document.querySelector('[role=tab]').focus()")
	got := ariaDump(z)
	if got != strings.TrimPrefix(ariaTreeWant, "\n") {
		t.Errorf("got\n%s", got)
	}
}

const ariaPageTest = `<!doctype html><html lang=en><title>A test page</title><style>.f{display:flex}</style>
<header><a href=#main>Skip to content</a><nav aria-label=Main><ul><li><a href=/a>Home</a></li><li><a href=/b aria-current=page>News</a></li></ul></nav></header>
<main id=main><h1>Hello <em>there</em></h1><p>Some <b>bold</b> text with a <a href=x>link in it</a>, and a<br>break.</p>
<h2>List</h2><ol><li>One<ul><li>Inner</li></ul></li><li>Two</li></ol>
<img alt="A cat" src=x width=20 height=20><img alt="" src=y width=20 height=20>
<table><caption>Scores</caption><tr><th>Name</th><th>Points</th></tr><tr><th>Ann</th><td>3</td></tr></table>
<form aria-label=Sign><label>Name <input value=Bob></label><label><input type=checkbox checked> Agree</label><select aria-label=Size><option>S<option selected>M</select><textarea aria-label=Notes>hi</textarea><button aria-expanded=false aria-describedby=d>More</button><span id=d>shows more</span><input type=range min=0 max=10 value=4 aria-label=Volume></form>
<div role=tablist><div role=tab aria-selected=true tabindex=0>T1</div><div role=tab tabindex=-1>T2</div></div><div role=slider tabindex=0 aria-valuenow=3 aria-valuemin=1 aria-valuemax=9 aria-label=Rate>x</div>
<div class=f>flex text<span>in span</span></div><details><summary>Sum</summary><p>hidden inside</p></details><details open><summary>Sum2</summary><p>shown inside</p></details><blockquote>Quote</blockquote><pre>a
 b</pre><button disabled>Off</button><div aria-live=polite>Saved</div><hr><iframe title=Inner srcdoc="<h1>In frame</h1>"></iframe><div role=button tabindex=0 onclick="1">Go</div><div onclick="1">clicky</div>
</main><footer>End</footer></html>
`

const ariaTreeWant = `
page "A test page"
  banner ""
    link "Skip to content"
    navigation "Main"
      list ""
        listitem ""
          link "Home"
        listitem ""
          link "News"
  main ""
    heading "Hello there" level=1
    paragraph ""
      text "Some bold text with a"
      link "link in it"
      text ", and a break."
    heading "List" level=2
    list ""
      listitem ""
        text "One"
        list ""
          listitem ""
            text "Inner"
      listitem ""
        text "Two"
    image "A cat"
    table "Scores"
      caption ""
        text "Scores"
      row ""
        columnheader "Name"
          text "Name"
        columnheader "Points"
          text "Points"
      row ""
        rowheader "Ann"
          text "Ann"
        cell "3"
          text "3"
    form "Sign"
      text "Name"
      textbox "Name" value="Bob" control
      checkbox "Agree" checked control
      text "Agree"
      combobox "Size" value="M" control
      textbox "Notes" value="hi" control
      button "More" desc="shows more" expandable control
      text "shows more"
      slider "Volume" 4 in 0-10 control
    tablist ""
      tab "T1" selected focused <focus>
      tab "T2"
    slider "Rate" 3 in 1-9
    text "flex text"
    text "in span"
    group ""
      button "Sum" expandable
    group ""
      button "Sum2" expandable open
      paragraph ""
        text "shown inside"
    blockquote ""
      text "Quote"
    text "a\n b"
    button "Off" off control
    generic "" value="Saved"
      text "Saved"
    separator ""
    iframe "Inner"
      heading "In frame" level=1
    button "Go"
    text "clicky"
  contentinfo ""
    text "End"
`

// TestAriaTreeFollows: the description's of the page that's shown, after
// a link's followed too, and of what scripts change.
func TestAriaTreeFollows(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/":  `<title>One</title><h1>First</h1><p id=p>before</p><a href="/2">On</a><iframe srcdoc="<button>In</button>"></iframe>`,
		"https://e.com/2": `<title>Two</title><h1>Second</h1><p id=p>start</p><script>setTimeout(function () { p.textContent = "later" }, 400)</script>`,
	}}
	w := openThreadWindow(t, s)
	w.z.Load("https://e.com/")
	has := func(what string) func() bool {
		return func() bool { return strings.Contains(ariaDump(w.z), what) }
	}
	w.until(t, 3*time.Second, "the page", has(`"before"`))
	w.until(t, 3*time.Second, "its frame", has(`button "In"`))
	for _, e := range w.z.Accessible().Elements {
		if e.Node.Kind == "link" {
			w.z.AccessibleAct(e.Node.ID, zp.WebElementPress)
		}
	}
	w.until(t, 3*time.Second, "the next page", has(`page "Two"`))
	w.until(t, 3*time.Second, "what its script changed", has(`"later"`))
	if d := ariaDump(w.z); strings.Contains(d, "First") {
		t.Errorf("the page before's still there:\n%s", d)
	}
}

// TestAriaTreeStill: a page the window's own thread runs is described
// again too, though nothing more is drawn.
func TestAriaTreeStill(t *testing.T) {
	z := scripted(t, onePage(`<h1 id=h>One</h1>`), "https://e.com/")
	woken := make(chan bool, 10)
	z.Notify(func() {
		select {
		case woken <- true:
		default:
		}
	})
	ariaDump(z)
	eval(t, z, `h.textContent = "Two"`)
	z.Settle(testText, 400, 300, 10e6)
	for len(woken) > 0 {
		<-woken
	}
	if d := ariaDump(z); strings.Contains(d, "Two") {
		t.Skip("slow: it's described already")
	}
	select {
	case <-woken:
	case <-time.After(3 * time.Second):
		t.Fatal("the window wasn't asked to look again")
	}
	if d := ariaDump(z); !strings.Contains(d, "Two") {
		t.Errorf("got\n%s", d)
	}
}
