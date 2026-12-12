package bench

import "fmt"

// Node is the host object tree the dom kernel works on, standing in for
// zeropoint's DOM. An engine binds it as the global document, with:
//
//	document.root                     the root Node
//	node.firstChild, node.nextSibling  Nodes, or null
//	node.tagName                       string
//	node.getAttribute(name)            string, or null
//	node.setAttribute(name, value)     (value converted to a string)
//
// The fork binds it the way zeropoint binds DOM nodes: objects with a
// host value, accessors on a shared prototype, one wrapper per node.
type Node struct {
	Tag         string
	Attrs       map[string]string
	First, Next *Node
}

// NewDoc makes the document the dom kernel walks: a root with 10
// sections of 100 items, each item with an id and a class.
func NewDoc() *Node {
	root := &Node{Tag: "body"}
	var lastSec *Node
	for s := 0; s < 10; s++ {
		sec := &Node{Tag: "section", Attrs: map[string]string{"id": fmt.Sprint("s", s)}}
		if lastSec == nil {
			root.First = sec
		} else {
			lastSec.Next = sec
		}
		lastSec = sec
		var last *Node
		for i := 0; i < 100; i++ {
			it := &Node{Tag: "div", Attrs: map[string]string{"id": fmt.Sprint(s*100 + i), "class": "item"}}
			if last == nil {
				sec.First = it
			} else {
				last.Next = it
			}
			last = it
		}
	}
	return root
}
