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
	w := d.NewWriter(false, true)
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
	w := d.NewWriter(false, true)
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
	w := d.NewWriter(false, true)
	for _, r := range "<table><tr><td>Text</tr><plaintext><tr><td>Filler " {
		w.Write(string(r))
	}
	w.Close()
	if got, want := d.Body().HTML(false), "<plaintext><tr><td>Filler </plaintext><table><tbody><tr><td>Text</td></tr></tbody></table>"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Text in a <textarea>, <title> or <style> goes in as it's written, but for
// what may be its end tag or half a character reference; a script waits.
func TestWriterRawText(t *testing.T) {
	d, _ := ParseString("")
	w := d.NewWriter(true, true)
	text := func(tag string) string {
		if n := d.Root.Find(func(x *Node) bool { return x.Tag == tag }); n != nil && n.FirstChild != nil {
			return n.FirstChild.Data
		}
		return ""
	}
	for _, c := range [][3]string{
		{"<title>a &am", "title", "a "}, {"p; b</tit", "title", "a & b"}, {"x</title>", "title", "a & b</titx"},
		{"<style>p{} &amp; <", "style", "p{} &amp; "}, {"b></style>", "style", "p{} &amp; <b>"},
		{"<textarea>\n", "textarea", ""}, {"\nx", "textarea", "\nx"}, {"y</textarea>", "textarea", "\nxy"},
	} {
		if w.Write(c[0]); text(c[1]) != c[2] {
			t.Errorf("after %q: %q, not %q", c[0], text(c[1]), c[2])
		}
	}
	if made, script, rest := w.Next("<script>1", false); script != nil || rest != "" || len(made) > 0 {
		t.Error("a script before its end:", made, script, rest)
	}
	if _, script, rest := w.Next("+1</script>after", false); script == nil || script.FirstChild.Data != "1+1" || rest != "after" {
		t.Error("a script at its end:", script, rest)
	}
}
