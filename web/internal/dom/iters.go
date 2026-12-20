package dom

import "weak"

// Iterator is a NodeIterator's position (the DOM's): its root, reference
// node and whether the pointer is before it. Removing a node runs the
// DOM's NodeIterator pre-removing steps on the iterators of the node's
// document, so the reference never stays on a node taken out of the
// tree. Iterators are held weakly.
type Iterator struct {
	Root, Ref *Node
	Before    bool
	doc       *Document
}

// NewIterator is an iterator over root, before root.
func NewIterator(root *Node) *Iterator {
	it := &Iterator{Root: root, Ref: root, Before: true}
	it.Keep()
	return it
}

// Keep has it kept up to date by its root's node document (call it after
// the root may have moved to another document).
func (it *Iterator) Keep() {
	d := it.Root.doc
	if d == nil || d == it.doc {
		return
	}
	it.doc = d
	d.iters = append(d.iters, weak.Make(it))
	if len(d.iters) > 2*d.itersLive+16 {
		live := d.iters[:0]
		for _, w := range d.iters {
			if x := w.Value(); x != nil && x.doc == d {
				live = append(live, w)
			}
		}
		clear(d.iters[len(live):])
		d.iters, d.itersLive = live, len(live)
	}
}

// itersRemoving runs the pre-removing steps for c (whose parent is n).
func (n *Node) itersRemoving(c *Node) {
	d := n.doc
	if d == nil || len(d.iters) == 0 {
		return
	}
	for _, w := range d.iters {
		it := w.Value()
		if it == nil || it.doc != d || it.Root.doc != d || c == it.Root || !c.Contains(it.Ref) {
			continue
		}
		if it.Before {
			// the first following node within root, not within c
			var next *Node
			for x := c; x != nil && x != it.Root; x = x.Parent {
				if x.Next != nil {
					next = x.Next
					break
				}
			}
			if next != nil && it.Root.Contains(next) {
				it.Ref = next
				continue
			}
			it.Before = false
		}
		if c.Prev == nil {
			it.Ref = n
		} else {
			x := c.Prev
			for x.LastChild != nil {
				x = x.LastChild
			}
			it.Ref = x
		}
	}
}
