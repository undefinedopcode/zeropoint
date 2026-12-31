package dom

// A Writer is what's been written to a document opened for writing
// (document.open, document.write), parsed as a browser's parser parses
// a stream: each write goes on from the last, in the elements still open.
// Pages rely on that: a document made by createHTMLDocument, written to
// a chunk at a time, its nodes moved into the page as they come, and the
// next chunk's text and elements going on into the elements still open,
// wherever they've been moved to.
type Writer struct {
	b *Builder
	f *Feeder
}

// NewWriter is a writer for d, emptied for writing. scripting: scripts run
// in it (<noscript>'s content is text). shadows: <template shadowrootmode>s
// make shadow roots.
func (d *Document) NewWriter(scripting, shadows bool) *Writer {
	for k := d.Root.FirstChild; k != nil; k = d.Root.FirstChild {
		d.Root.RemoveChild(k)
	}
	d.Quirks = false // (till its beginning's been written)
	b := &Builder{d: d, roots: map[*Node]*Node{}, Live: true, plain: !shadows}
	f := b.Feeder(scripting)
	f.x.Eager()
	return &Writer{b: b, f: f}
}

// Next writes s as far as a script's end: made are the elements it put in
// (the tops of their subtrees), script the one that ended (nil: none did),
// and rest what's after it. Markup s leaves unfinished (a tag, a character
// reference) waits for what's written next; last says there's no more.
func (w *Writer) Next(s string, last bool) (made []*Node, script *Node, rest string) {
	p, rest, err := w.f.Write(s, true, last)
	if err != nil || p == nil {
		return nil, nil, ""
	}
	w.b.Add(p)
	w.b.order = nil // (for a Feeder that begins later: none does)
	in := make(map[*Node]bool, len(w.b.Made))
	for _, n := range w.b.Made {
		in[n] = true
	}
	for _, n := range w.b.Made {
		if !in[n.Parent] {
			made = append(made, n)
		}
	}
	return made, p.Script, rest
}

// Write writes s in a document whose scripts don't run, and gives the
// elements it made (the tops of their subtrees).
func (w *Writer) Write(s string) []*Node { return w.all(s, false) }

// Close is the end of what's written, what was unfinished as it is.
func (w *Writer) Close() []*Node { return w.all("", true) }

func (w *Writer) all(s string, last bool) (made []*Node) {
	for {
		ns, script, rest := w.Next(s, last)
		made = append(made, ns...)
		if script == nil {
			return made
		}
		s = rest
	}
}
