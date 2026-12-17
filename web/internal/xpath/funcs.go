package xpath

import (
	"math"
	"strings"
	"unicode/utf16"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// fn is a core function: how many arguments it takes, and what it does.
type fn struct {
	arity func(n int) bool
	call  func(ev *evaluator, c ctx, args []expr) Value
}

func exactly(k int) func(int) bool    { return func(n int) bool { return n == k } }
func between(a, b int) func(int) bool { return func(n int) bool { return n >= a && n <= b } }

var funcs map[string]fn

func init() {
	str := func(ev *evaluator, c ctx, args []expr, i int) string {
		if i >= len(args) {
			return StringValue(c.node)
		}
		return toStr(ev.eval(args[i], c))
	}
	num := func(ev *evaluator, c ctx, args []expr, i int) float64 { return toNum(ev.eval(args[i], c)) }
	// optNode is the first node of the node-set argument (if given, else
	// the context node), ok false for an empty one
	optNode := func(ev *evaluator, c ctx, args []expr) (Node, bool) {
		if len(args) == 0 {
			return c.node, true
		}
		s := nodeSet(ev.eval(args[0], c))
		if len(s) == 0 {
			return Node{}, false
		}
		return s[0], true
	}
	funcs = map[string]fn{
		"last":     {exactly(0), func(ev *evaluator, c ctx, args []expr) Value { return float64(c.size) }},
		"position": {exactly(0), func(ev *evaluator, c ctx, args []expr) Value { return float64(c.pos) }},
		"count": {exactly(1), func(ev *evaluator, c ctx, args []expr) Value {
			return float64(len(nodeSet(ev.eval(args[0], c))))
		}},
		"id": {exactly(1), func(ev *evaluator, c ctx, args []expr) Value {
			var ids []string
			switch v := ev.eval(args[0], c).(type) {
			case []Node:
				for _, n := range v {
					ids = append(ids, strings.Fields(StringValue(n))...)
				}
			default:
				ids = strings.Fields(toStr(v))
			}
			return byID(root(c.node.N), ids)
		}},
		"local-name": {between(0, 1), func(ev *evaluator, c ctx, args []expr) Value {
			n, ok := optNode(ev, c, args)
			if !ok {
				return ""
			}
			if n.isAttr() {
				return n.N.Attrs[n.Attr].Local()
			}
			switch n.N.Type {
			case dom.ElementNode, dom.ProcessingInstructionNode:
				return n.N.Tag
			}
			return ""
		}},
		"namespace-uri": {between(0, 1), func(ev *evaluator, c ctx, args []expr) Value {
			n, ok := optNode(ev, c, args)
			if !ok {
				return ""
			}
			if n.isAttr() {
				return n.N.Attrs[n.Attr].NS
			}
			if n.N.Type == dom.ElementNode {
				return n.N.NamespaceURI()
			}
			return ""
		}},
		"name": {between(0, 1), func(ev *evaluator, c ctx, args []expr) Value {
			n, ok := optNode(ev, c, args)
			if !ok {
				return ""
			}
			if n.isAttr() {
				return n.N.Attrs[n.Attr].Name
			}
			switch n.N.Type {
			case dom.ElementNode:
				return n.N.QName()
			case dom.ProcessingInstructionNode:
				return n.N.Tag
			}
			return ""
		}},
		"string": {between(0, 1), func(ev *evaluator, c ctx, args []expr) Value { return str(ev, c, args, 0) }},
		"concat": {func(n int) bool { return n >= 2 }, func(ev *evaluator, c ctx, args []expr) Value {
			var b strings.Builder
			for i := range args {
				b.WriteString(str(ev, c, args, i))
			}
			return b.String()
		}},
		"starts-with": {exactly(2), func(ev *evaluator, c ctx, args []expr) Value {
			return strings.HasPrefix(str(ev, c, args, 0), str(ev, c, args, 1))
		}},
		"contains": {exactly(2), func(ev *evaluator, c ctx, args []expr) Value {
			return strings.Contains(str(ev, c, args, 0), str(ev, c, args, 1))
		}},
		"substring-before": {exactly(2), func(ev *evaluator, c ctx, args []expr) Value {
			s, t := str(ev, c, args, 0), str(ev, c, args, 1)
			if i := strings.Index(s, t); i >= 0 {
				return s[:i]
			}
			return ""
		}},
		"substring-after": {exactly(2), func(ev *evaluator, c ctx, args []expr) Value {
			s, t := str(ev, c, args, 0), str(ev, c, args, 1)
			if i := strings.Index(s, t); i >= 0 {
				return s[i+len(t):]
			}
			return ""
		}},
		"substring": {between(2, 3), func(ev *evaluator, c ctx, args []expr) Value {
			u := utf16.Encode([]rune(str(ev, c, args, 0)))
			start := round(num(ev, c, args, 1))
			end := math.Inf(1)
			if len(args) == 3 {
				end = start + round(num(ev, c, args, 2))
			}
			// (characters at positions p with start <= p < end, from 1)
			var out []uint16
			for i, ch := range u {
				p := float64(i + 1)
				if p >= start && p < end {
					out = append(out, ch)
				}
			}
			return string(utf16.Decode(out))
		}},
		"string-length": {between(0, 1), func(ev *evaluator, c ctx, args []expr) Value {
			return float64(len(utf16.Encode([]rune(str(ev, c, args, 0)))))
		}},
		"normalize-space": {between(0, 1), func(ev *evaluator, c ctx, args []expr) Value {
			return strings.Join(strings.FieldsFunc(str(ev, c, args, 0), func(r rune) bool {
				return r == ' ' || r == '\t' || r == '\n' || r == '\r'
			}), " ")
		}},
		"translate": {exactly(3), func(ev *evaluator, c ctx, args []expr) Value {
			s, from, to := []rune(str(ev, c, args, 0)), []rune(str(ev, c, args, 1)), []rune(str(ev, c, args, 2))
			var b strings.Builder
			for _, r := range s {
				i := -1
				for j, f := range from {
					if f == r {
						i = j
						break
					}
				}
				switch {
				case i < 0:
					b.WriteRune(r)
				case i < len(to):
					b.WriteRune(to[i])
				}
			}
			return b.String()
		}},
		"boolean": {exactly(1), func(ev *evaluator, c ctx, args []expr) Value { return toBool(ev.eval(args[0], c)) }},
		"not":     {exactly(1), func(ev *evaluator, c ctx, args []expr) Value { return !toBool(ev.eval(args[0], c)) }},
		"true":    {exactly(0), func(ev *evaluator, c ctx, args []expr) Value { return true }},
		"false":   {exactly(0), func(ev *evaluator, c ctx, args []expr) Value { return false }},
		"lang": {exactly(1), func(ev *evaluator, c ctx, args []expr) Value {
			want := dom.LowerASCII(str(ev, c, args, 0))
			for n := c.node.N; n != nil; n = n.Parent {
				if n.Type != dom.ElementNode {
					continue
				}
				for _, at := range n.Attrs {
					if at.NS == dom.NSXML && at.Local() == "lang" {
						l := dom.LowerASCII(at.Value)
						return l == want || strings.HasPrefix(l, want+"-")
					}
				}
			}
			return false
		}},
		"number": {between(0, 1), func(ev *evaluator, c ctx, args []expr) Value {
			if len(args) == 0 {
				return parseNum(StringValue(c.node))
			}
			return num(ev, c, args, 0)
		}},
		"sum": {exactly(1), func(ev *evaluator, c ctx, args []expr) Value {
			t := 0.0
			for _, n := range nodeSet(ev.eval(args[0], c)) {
				t += parseNum(StringValue(n))
			}
			return t
		}},
		"floor":   {exactly(1), func(ev *evaluator, c ctx, args []expr) Value { return math.Floor(num(ev, c, args, 0)) }},
		"ceiling": {exactly(1), func(ev *evaluator, c ctx, args []expr) Value { return math.Ceil(num(ev, c, args, 0)) }},
		"round":   {exactly(1), func(ev *evaluator, c ctx, args []expr) Value { return round(num(ev, c, args, 0)) }},
	}
}

// round is XPath's round(): the nearest integer, halves up (keeping -0,
// NaN and infinities).
func round(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) || f == 0 {
		return f
	}
	if f < 0 && f >= -0.5 {
		return math.Copysign(0, -1)
	}
	return math.Floor(f + 0.5)
}

// byID is the elements of the tree at r with those ids (each id's first
// in document order), in document order.
func byID(r *dom.Node, ids []string) []Node {
	if len(ids) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []Node
	var walk func(*dom.Node)
	walk = func(p *dom.Node) {
		for k := p.FirstChild; k != nil && len(want) > 0; k = k.Next {
			if k.Type != dom.ElementNode {
				continue
			}
			for _, at := range k.Attrs {
				if at.Name == "id" && at.NS == "" && want[at.Value] {
					out = append(out, Of(k))
					delete(want, at.Value)
					break
				}
			}
			walk(k)
		}
	}
	walk(r)
	return out
}

func ptr(n *dom.Node) uintptr { return uintptr(unsafe.Pointer(n)) }
