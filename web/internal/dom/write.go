package dom

import "strings"

// A Writer is what's been written to a document opened for writing
// (document.open, document.write), parsed as a browser's parser parses
// a stream: each write adds to the nodes made before, where they are now.
// Pages rely on that: a document made by createHTMLDocument, written to
// a chunk at a time, its nodes moved into the page as they come, and the
// next chunk's text and elements going on into the elements still open,
// wherever they've been moved to.
//
// The markup is parsed whole again at each write (the parser isn't
// incremental), against the last parse: what's the same is the nodes
// already made (text that grew grows), and what's new is made and put in
// after its previous sibling, in its parent as it is now.
type Writer struct {
	d    *Document
	buf  strings.Builder
	last *Document       // the last parse
	live map[*Node]*Node // its nodes' nodes in d
}

// NewWriter is a writer for d, emptied for writing.
func (d *Document) NewWriter() *Writer {
	for k := d.Root.FirstChild; k != nil; k = d.Root.FirstChild {
		d.Root.RemoveChild(k)
	}
	d.Quirks = false // (till its beginning's been written)
	return &Writer{d: d}
}

// Write adds s to what's written, and gives the nodes it made (the
// tops of their subtrees). Markup s leaves unfinished (a tag, a
// character reference) waits for what's written next.
func (w *Writer) Write(s string) []*Node {
	w.buf.WriteString(s)
	return w.parse(false)
}

// Close parses all that's written (what was unfinished as it is), and
// gives the nodes it made.
func (w *Writer) Close() []*Node { return w.parse(true) }

func (w *Writer) parse(all bool) []*Node {
	text := w.buf.String()
	if !all {
		text = text[:finished(text)]
	}
	nd, err := ParseString(text)
	if err != nil {
		return nil
	}
	if !all && preamble(text) {
		// (its <html> isn't made before there's something to go in it)
		for k := nd.Root.FirstChild; k != nil; {
			next := k.Next
			if k.Type == ElementNode {
				nd.Root.RemoveChild(k)
			}
			k = next
		}
		nd.Quirks = nd.Quirks && nd.Root.FirstChild != nil && nd.Root.LastChild.Type == DoctypeNode
	}
	w.d.Quirks = nd.Quirks
	live := map[*Node]*Node{nd.Root: w.d.Root}
	var made []*Node
	var last *Node
	if w.last != nil {
		last = w.last.Root
	}
	w.merge(nd.Root, last, live, &made)
	w.last, w.live = nd, live
	return made
}

// preamble says whether text has nothing but what may come before a
// document's elements: space, comments, a doctype.
func preamble(text string) bool {
	for {
		text = strings.TrimLeft(text, " \t\n\f\r")
		end := ">"
		switch {
		case text == "":
			return true
		case strings.HasPrefix(text, "<!--"):
			text, end = text[4:], "-->"
		case !strings.HasPrefix(text, "<!"):
			return false
		}
		i := strings.Index(text, end)
		if i < 0 {
			return true
		}
		text = text[i+len(end):]
	}
}

// finished is how much of text is markup that's whole: up to a tag or
// character reference that's begun but not ended.
func finished(text string) int {
	end := len(text)
	if lt := strings.LastIndexByte(text, '<'); lt >= 0 && strings.IndexByte(text[lt:], '>') < 0 {
		end = lt
	}
	if amp := strings.LastIndexByte(text[:end], '&'); amp >= 0 && end-amp < 40 &&
		!strings.ContainsAny(text[amp:end], "; \t\n\r<>") {
		end = amp
	}
	return end
}

// merge maps n (of the new parse) to the node in w.d that's it: the
// node made for p (its place in the last parse), or for its children
// the nodes made for theirs while they're alike; the others are made,
// and listed in made.
func (w *Writer) merge(n, p *Node, live map[*Node]*Node, made *[]*Node) {
	parent := live[n]
	var prev *Node // the node in w.d of n's last child seen
	pc := (*Node)(nil)
	if p != nil {
		pc = p.FirstChild
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		// c is the node made for an old child that's alike: the next
		// one, or a later one (those between gone in the new parse)
		match := (*Node)(nil)
		for q := pc; q != nil; q = q.Next {
			if alike(c, q) && w.live[q] != nil {
				match = q
				break
			}
		}
		if match != nil {
			x := w.live[match]
			live[c] = x
			if c.Type == TextNode || c.Type == CommentNode {
				// text that grew (after what the page has made of it)
				more, grew := strings.CutPrefix(c.Data, match.Data)
				switch {
				case c.Type != TextNode || !grew:
					if c.Data != match.Data && x.Data == match.Data {
						x.SetData(c.Data)
					}
				case more == "":
				case x.Parent != nil:
					x.SetData(x.Data + more)
				default: // (taken out since: what's more is text of its own)
					x = w.d.NewText(more)
					live[c] = x
					parent.AppendChild(x)
					*made = append(*made, x)
				}
			} else {
				w.merge(c, match, live, made)
				if c.content != nil && c.Type == ElementNode {
					live[c.content] = x.Content()
					var none []*Node // (nothing runs in one)
					w.merge(c.content, match.Content(), live, &none)
				}
			}
			prev, pc = x, match.Next
			continue
		}
		// new: made, and put in after the node before it, or before the
		// next that was there (a table's foster-parented content goes in
		// before it)
		x := c.CloneInto(w.d, true, w.d.Reg)
		mapTree(c, x, live)
		switch {
		case prev != nil && prev.Parent == parent:
			parent.InsertBefore(x, prev.Next)
		case pc != nil && w.live[pc] != nil && w.live[pc].Parent == parent:
			parent.InsertBefore(x, w.live[pc])
		default:
			parent.AppendChild(x)
		}
		*made = append(*made, x)
		prev = x
	}
}

// alike says new is what old was, as far as it's come: the same kind of
// node, an element of the same name, text that old's begins.
func alike(new, old *Node) bool {
	if new.Type != old.Type {
		return false
	}
	switch new.Type {
	case ElementNode:
		return new.Tag == old.Tag && new.Namespace == old.Namespace
	case TextNode, CommentNode:
		return strings.HasPrefix(new.Data, old.Data)
	case DoctypeNode:
		return new.Data == old.Data
	}
	return true
}

// mapTree maps each node of a to its copy in b.
func mapTree(a, b *Node, live map[*Node]*Node) {
	live[a] = b
	if a.content != nil && a.Type == ElementNode {
		mapTree(a.content, b.Content(), live)
	}
	for x, y := a.FirstChild, b.FirstChild; x != nil && y != nil; x, y = x.Next, y.Next {
		mapTree(x, y, live)
	}
}
