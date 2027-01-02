package dom

import (
	"slices"
	"strings"
	"weak"
)

// Anim is what SVG's animation elements make of an element for now, over
// its attributes and styles.
type Anim struct {
	Attrs  map[string]string // attributes' animated values
	Props  []AnimProp        // CSS properties', which style sheets don't have attributes for
	Motion string            // <animateMotion>'s transform
}

type AnimProp struct{ Name, Value string }

// Same says whether two are.
func (a *Anim) Same(b *Anim) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.Attrs) != len(b.Attrs) || a.Motion != b.Motion || !slices.Equal(a.Props, b.Props) {
		return false
	}
	for k, v := range a.Attrs {
		if w, ok := b.Attrs[k]; !ok || v != w {
			return false
		}
	}
	return true
}

// Animated is attribute name's value as it's animated; ok is false if it
// isn't.
func (n *Node) Animated(name string) (v string, ok bool) {
	if n.Anim == nil {
		return "", false
	}
	v, ok = n.Anim.Attrs[name]
	return v, ok
}

// AttrNow is attribute name's value for now: animated, or its own.
func (n *Node) AttrNow(name string) string {
	v, ok := n.Animated(name)
	if !ok {
		v = n.Attr(name)
	}
	if n.byOthers(name, v) {
		return n.doc.InPx(n, v)
	}
	return v
}

// svgLengths are the attributes of SVG's elements that are lengths, or
// lists of them.
var svgLengths = map[string]bool{"x": true, "y": true, "width": true, "height": true, "cx": true, "cy": true, "r": true, "rx": true, "ry": true,
	"x1": true, "y1": true, "x2": true, "y2": true, "fx": true, "fy": true, "fr": true, "dx": true, "dy": true, "startOffset": true,
	"textLength": true, "markerWidth": true, "markerHeight": true, "refX": true, "refY": true}

// byOthers says whether v, attribute name of n, is a length in an <svg>
// that goes by a font or the viewport (Document.InPx says what it is).
func (n *Node) byOthers(name, v string) bool {
	if n.Namespace != "svg" || n.doc == nil || n.doc.InPx == nil || !svgLengths[name] {
		return false
	}
	for _, u := range []string{"(", "em", "ex", "ch", "lh", "ic", "cap", "vw", "vh", "vi", "vb", "vm"} {
		if strings.Contains(v, u) {
			return true
		}
	}
	return false
}

// HasAttrNow says whether it has one.
func (n *Node) HasAttrNow(name string) bool {
	_, ok := n.Animated(name)
	return ok || n.HasAttr(name)
}

// AttrsNow are n's attributes, as animated.
func (n *Node) AttrsNow() []Attr {
	out := n.Attrs
	for i, a := range n.Attrs {
		if a.NS == "" && n.byOthers(a.Name, a.Value) {
			if &out[0] == &n.Attrs[0] {
				out = slices.Clone(out)
			}
			out[i].Value = n.doc.InPx(n, a.Value)
		}
	}
	if n.Anim == nil || len(n.Anim.Attrs) == 0 {
		return out
	}
	out = slices.Clone(out)
	for _, k := range sortedKeys(n.Anim.Attrs) {
		i := slices.IndexFunc(out, func(a Attr) bool { return a.Name == k })
		if i < 0 {
			out = append(out, Attr{Name: k})
			i = len(out) - 1
		}
		out[i].Value = n.AttrNow(k)
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// SetAnim sets what n is animated to (nil: nothing), and marks it to be
// styled and drawn again if that's another. It says whether it is.
func (n *Node) SetAnim(a *Anim) bool {
	if a.Same(n.Anim) {
		return false
	}
	n.Anim, n.Redraw = a, true
	n.MarkStyle(true) // (what's in it inherits)
	return true
}

// IsAnimation says whether n is one of SVG's animation elements.
func (n *Node) IsAnimation() bool {
	if n == nil || n.Type != ElementNode || n.Namespace != "svg" {
		return false
	}
	switch n.Tag {
	case "animate", "set", "animateTransform", "animateMotion":
		return true
	}
	return false
}

// animationMade notes n, made for or come to d, if it's an animation.
func (d *Document) animationMade(n *Node) {
	if d != nil && n.IsAnimation() {
		d.animations = append(d.animations, weak.Make(n))
		d.AnimationsGen++
	}
}

// Animations are d's animation elements that are in its tree, in its
// order.
func (d *Document) Animations() []*Node {
	if len(d.animations) == 0 {
		return nil
	}
	var out []*Node
	seen := map[*Node]bool{}
	d.animations = slices.DeleteFunc(d.animations, func(w weak.Pointer[Node]) bool {
		n := w.Value()
		if n == nil || n.doc != d || seen[n] {
			return true
		}
		seen[n] = true
		if n.Connected() {
			out = append(out, n)
		}
		return false
	})
	slices.SortStableFunc(out, func(a, b *Node) int {
		switch {
		case a == b:
			return 0
		case a.Precedes(b):
			return -1
		}
		return 1
	})
	return out
}

// HasAnimations says whether d may have any.
func (d *Document) HasAnimations() bool { return len(d.animations) > 0 }

// Precedes says whether n comes before m in their tree.
func (n *Node) Precedes(m *Node) bool {
	depth := func(x *Node) (d int) {
		for ; x.HostParent() != nil; x = x.HostParent() {
			d++
		}
		return d
	}
	a, b := n, m
	da, db := depth(a), depth(b)
	for ; da > db; da-- {
		if a = a.HostParent(); a == b {
			return false // (m holds n)
		}
	}
	for ; db > da; db-- {
		if b = b.HostParent(); a == b {
			return true
		}
	}
	for a.HostParent() != b.HostParent() {
		a, b = a.HostParent(), b.HostParent()
	}
	if a.Parent != b.Parent || a == b { // (one's a shadow tree's: it has no siblings)
		return false
	}
	// On from both at once: no further than the nearer end.
	for x, y := a.Next, b.Next; ; x, y = x.Next, y.Next {
		switch {
		case x == b:
			return true
		case y == a, x == nil:
			return false
		case y == nil:
			return true
		}
	}
}

// Lookup is attribute name's value, and whether n has it.
func (n *Node) Lookup(name string) (string, bool) {
	for i := range n.Attrs {
		if n.Attrs[i].Name == name {
			return n.Attrs[i].Value, true
		}
	}
	return "", false
}
