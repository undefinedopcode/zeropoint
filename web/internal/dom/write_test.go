package dom

import (
	"strings"
	"testing"
)

// A document written a chunk at a time, its nodes moved into another as
// they come (as streaming renderers do), gets each chunk once, in the
// elements still open where they are now.
func TestWriterStreams(t *testing.T) {
	page, _ := ParseString(`<div id=root></div>`)
	root := page.ByID("root")
	d, _ := ParseString("")
	w := d.NewWriter()
	move := func() {
		body := d.Body()
		if body == nil {
			return
		}
		for k := body.FirstChild; k != nil; k = body.FirstChild {
			body.RemoveChild(k)
			root.AppendChild(k)
		}
	}
	for _, chunk := range []string{
		`<p class=a><mark>Building a`, ` browser</mark>`, `<span>. While prod`, `uction engines</span>`,
		`</p><p class=b>second &am`, `p; more</p><di`, `v id=c>third</div>`,
	} {
		w.Write(chunk)
		move()
	}
	w.Close()
	move()
	got := strings.Join(strings.Fields(root.HTML(false)), " ")
	want := `<p class="a"><mark>Building a browser</mark><span>. While production engines</span></p><p class="b">second &amp; more</p><div id="c">third</div>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Writing a chunk that ends mid-tag holds the tag back until it's whole.
func TestWriterHoldsUnfinished(t *testing.T) {
	d, _ := ParseString("")
	w := d.NewWriter()
	w.Write(`<p>a<b`)
	if b := d.Body(); b == nil || strings.Contains(b.TextContent(), "<") {
		t.Fatalf("unfinished tag shown as text: %q", d.Body().HTML(false))
	}
	made := w.Write(` class=x>b</b>`)
	if len(made) != 1 || made[0].Tag != "b" {
		t.Errorf("made %v", made)
	}
	if got := d.Body().HTML(false); got != `<p>a<b class="x">b</b></p>` {
		t.Errorf("got %s", got)
	}
}

// Written a character at a time, a table's foster-parented content goes
// in before it, as a parser streaming it puts it.
func TestWriterFosterParents(t *testing.T) {
	d, _ := ParseString("")
	w := d.NewWriter()
	for _, r := range "<table><tr><td>Text</tr><plaintext><tr><td>Filler " {
		w.Write(string(r))
	}
	w.Close()
	if got, want := d.Body().HTML(false), "<plaintext><tr><td>Filler </plaintext><table><tbody><tr><td>Text</td></tr></tbody></table>"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
