package xpath

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Node is a node of XPath's tree: a DOM node, or (Attr >= 0) its
// element's Attr'th attribute.
type Node struct {
	N    *dom.Node
	Attr int
}

// Of is DOM node n as an XPath node.
func Of(n *dom.Node) Node { return Node{n, -1} }

// AttrOf is element n's i'th attribute as an XPath node.
func AttrOf(n *dom.Node, i int) Node { return Node{n, i} }

func (x Node) isAttr() bool { return x.Attr >= 0 }

// Value is an expression's result: a []Node (a node-set, in document
// order), string, float64 or bool.
type Value any

// EvalError is an expression that fails when evaluated (a function given
// what isn't a node-set where one's needed, an unresolved prefix).
type EvalError struct{ Msg string }

func (e *EvalError) Error() string { return e.Msg }

// errNotNodeSet is Blink's message for a node-set needed and not given.
const errNotNodeSet = "Type conversion failed while evaluating the expression."

type evaluator struct {
	ns map[string]string // prefix → namespace URI
}

type ctx struct {
	node      Node
	pos, size int
}

// Eval evaluates x at node, its name tests' prefixes as ns maps them
// (each of x.Prefixes needed).
func (x *Expr) Eval(node Node, ns map[string]string) (v Value, err error) {
	for _, p := range x.Prefixes {
		if _, ok := ns[p]; !ok {
			return nil, &EvalError{"The string '" + x.src + "' contains unresolvable namespaces."}
		}
	}
	ev := &evaluator{ns: ns}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(*EvalError); ok {
				err = e
				return
			}
			panic(r)
		}
	}()
	return ev.eval(x.root, ctx{node, 1, 1}), nil
}

func (ev *evaluator) eval(e expr, c ctx) Value {
	switch e := e.(type) {
	case literal:
		return string(e)
	case number:
		return float64(e)
	case orExpr:
		return toBool(ev.eval(e.a, c)) || toBool(ev.eval(e.b, c))
	case andExpr:
		return toBool(ev.eval(e.a, c)) && toBool(ev.eval(e.b, c))
	case cmpExpr:
		return compare(e.op, ev.eval(e.a, c), ev.eval(e.b, c))
	case arithExpr:
		a, b := toNum(ev.eval(e.a, c)), toNum(ev.eval(e.b, c))
		switch e.op {
		case tPlus:
			return a + b
		case tMinus:
			return a - b
		case tMul:
			return a * b
		case tDiv:
			return a / b
		}
		return math.Mod(a, b)
	case negExpr:
		return -toNum(ev.eval(e.a, c))
	case unionExpr:
		a, b := nodeSet(ev.eval(e.a, c)), nodeSet(ev.eval(e.b, c))
		return union(a, b)
	case funcCall:
		return funcs[e.name].call(ev, c, e.args)
	case filterExpr:
		ns := nodeSet(ev.eval(e.primary, c))
		for _, p := range e.preds {
			ns = ev.filter(ns, p)
		}
		return ns
	case pathExpr:
		var set []Node
		switch {
		case e.filter != nil:
			set = nodeSet(ev.eval(e.filter, c))
		case e.abs:
			set = []Node{Of(root(c.node.N))}
		default:
			set = []Node{c.node}
		}
		steps := e.steps
		for i := 0; i < len(steps); i++ {
			s := steps[i]
			// (//name without a predicate: the descendants named, not
			// every node's children named)
			if s.axis == axDescendantOrSelf && s.test.kind == testNode && len(s.preds) == 0 && i+1 < len(steps) &&
				steps[i+1].axis == axChild && len(steps[i+1].preds) == 0 {
				s = step{axis: axDescendant, test: steps[i+1].test}
				i++
			}
			set = ev.step(set, s)
		}
		return set
	}
	panic(&EvalError{"bad expression"})
}

// step is set's nodes' step s, in document order.
func (ev *evaluator) step(set []Node, s step) []Node {
	var out []Node
	for _, n := range set {
		var got []Node // in the axis's order
		walkAxis(n, s.axis, func(m Node) {
			if ev.matches(m, s.axis, s.test) {
				got = append(got, m)
			}
		})
		for _, p := range s.preds {
			got = ev.filter(got, p)
		}
		if s.axis.reverse() {
			slices.Reverse(got)
		}
		if len(set) == 1 {
			return got
		}
		out = append(out, got...)
	}
	return sortUnique(out)
}

// filter is the nodes of set (in the order their positions count) for
// which predicate p holds.
func (ev *evaluator) filter(set []Node, p expr) []Node {
	var out []Node
	for i, n := range set {
		v := ev.eval(p, ctx{n, i + 1, len(set)})
		if f, ok := v.(float64); ok {
			if f == float64(i+1) {
				out = append(out, n)
			}
		} else if toBool(v) {
			out = append(out, n)
		}
	}
	return out
}

// root is n's tree's root.
func root(n *dom.Node) *dom.Node {
	for n.Parent != nil {
		n = n.Parent
	}
	return n
}

// walkAxis calls f for each node on n's axis a, in the axis's order.
func walkAxis(n Node, a axis, f func(Node)) {
	d := n.N
	switch a {
	case axSelf:
		f(n)
	case axChild:
		if n.isAttr() {
			return
		}
		for k := d.FirstChild; k != nil; k = k.Next {
			f(Of(k))
		}
	case axDescendant, axDescendantOrSelf:
		if a == axDescendantOrSelf {
			f(n)
		}
		if n.isAttr() {
			return
		}
		descend(d, f)
	case axParent:
		if n.isAttr() {
			f(Of(d))
		} else if d.Parent != nil {
			f(Of(d.Parent))
		}
	case axAncestor, axAncestorOrSelf:
		if a == axAncestorOrSelf {
			f(n)
		}
		if n.isAttr() {
			f(Of(d))
		}
		for p := d.Parent; p != nil; p = p.Parent {
			f(Of(p))
		}
	case axFollowingSibling:
		if n.isAttr() {
			return
		}
		for k := d.Next; k != nil; k = k.Next {
			f(Of(k))
		}
	case axPrecedingSibling:
		if n.isAttr() {
			return
		}
		for k := d.Prev; k != nil; k = k.Prev {
			f(Of(k))
		}
	case axFollowing:
		// (an attribute's: its element's descendants, then what follows)
		if n.isAttr() {
			descend(d, f)
		}
		for x := d; x != nil; x = x.Parent {
			for k := x.Next; k != nil; k = k.Next {
				f(Of(k))
				descend(k, f)
			}
		}
	case axPreceding:
		// (in reverse document order, ancestors left out)
		start := d
		for x := start; x != nil; x = x.Parent {
			for k := x.Prev; k != nil; k = k.Prev {
				descendReverse(k, f)
				f(Of(k))
			}
		}
	case axAttribute:
		if n.isAttr() || d.Type != dom.ElementNode {
			return
		}
		for i, at := range d.Attrs {
			if at.NS == dom.NSXMLNS {
				continue
			}
			f(AttrOf(d, i))
		}
	case axNamespace:
		// (none: as browsers')
	}
}

// descend calls f for n's descendants, in document order.
func descend(n *dom.Node, f func(Node)) {
	for k := n.FirstChild; k != nil; k = k.Next {
		f(Of(k))
		descend(k, f)
	}
}

// descendReverse calls f for n's descendants, in reverse document order.
func descendReverse(n *dom.Node, f func(Node)) {
	for k := n.LastChild; k != nil; k = k.Prev {
		descendReverse(k, f)
		f(Of(k))
	}
}

// matches says whether m passes test t on axis a.
func (ev *evaluator) matches(m Node, a axis, t nodeTest) bool {
	d := m.N
	switch t.kind {
	case testNode:
		return true
	case testText:
		return !m.isAttr() && d.Type == dom.TextNode
	case testComment:
		return !m.isAttr() && d.Type == dom.CommentNode
	case testPI:
		return !m.isAttr() && d.Type == dom.ProcessingInstructionNode && (t.target == "" || d.Tag == t.target)
	}
	// a name test: of the axis's principal node type only
	ns, hasNS := "", t.prefix != ""
	if hasNS {
		ns = ev.ns[t.prefix]
	}
	if a == axAttribute {
		if !m.isAttr() {
			return false
		}
		at := d.Attrs[m.Attr]
		if t.local == "*" {
			return !hasNS || ns == at.NS
		}
		if !hasNS && at.NS == "" && d.IsHTMLDoc() && d.Namespace == "" {
			return dom.LowerASCII(at.Local()) == dom.LowerASCII(t.local) // (an HTML element's, in an HTML document)
		}
		return at.Local() == t.local && at.NS == ns
	}
	if m.isAttr() || d.Type != dom.ElementNode {
		return false
	}
	uri := d.NamespaceURI()
	if t.local == "*" {
		return !hasNS || ns == uri
	}
	if d.IsHTMLDoc() {
		if d.Namespace == "" { // an HTML element: its name in any case, in no namespace or HTML's
			return dom.LowerASCII(d.Tag) == dom.LowerASCII(t.local) && (!hasNS || ns == uri)
		}
		return d.Tag == t.local && hasNS && ns == uri // (no prefix matches no element of another namespace here)
	}
	return d.Tag == t.local && ns == uri
}

// nodeSet is v as a node-set (an error if it isn't one).
func nodeSet(v Value) []Node {
	if s, ok := v.([]Node); ok {
		return s
	}
	panic(&EvalError{errNotNodeSet})
}

func union(a, b []Node) []Node {
	return sortUnique(append(append([]Node(nil), a...), b...))
}

// sortUnique is set in document order, each node once.
func sortUnique(set []Node) []Node {
	if len(set) < 2 {
		return set
	}
	sorted := true
	for i := 1; i < len(set); i++ {
		if order(set[i-1], set[i]) >= 0 {
			sorted = false
			break
		}
	}
	if sorted {
		return set
	}
	slices.SortStableFunc(set, order)
	out := set[:1]
	for _, n := range set[1:] {
		if n != out[len(out)-1] {
			out = append(out, n)
		}
	}
	return out
}

// order compares a and b's places in document order (nodes of different
// trees by their roots', consistently).
func order(a, b Node) int {
	if a == b {
		return 0
	}
	if a.N == b.N {
		return a.Attr - b.Attr // (an element before its attributes, they in order)
	}
	pa, pb := ancestry(a.N), ancestry(b.N)
	if pa[0] != pb[0] {
		return cmpPtr(pa[0], pb[0])
	}
	i := 0
	for i < len(pa) && i < len(pb) && pa[i] == pb[i] {
		i++
	}
	switch {
	case i == len(pa): // a's node is an ancestor of b's (its attributes come before its children)
		return -1
	case i == len(pb):
		return 1
	}
	for k := pa[i]; k != nil; k = k.Next {
		if k == pb[i] {
			return -1
		}
	}
	return 1
}

// ancestry is n's ancestors from the root down, and n.
func ancestry(n *dom.Node) []*dom.Node {
	var out []*dom.Node
	for ; n != nil; n = n.Parent {
		out = append(out, n)
	}
	slices.Reverse(out)
	return out
}

// cmpPtr orders two trees' roots (by the order of their first nodes in
// a walk would be best; any consistent order will do).
func cmpPtr(a, b *dom.Node) int {
	return strings.Compare(nodeKey(a), nodeKey(b))
}

func nodeKey(n *dom.Node) string { return strconv.FormatUint(uint64(ptr(n)), 16) }

// StringValue is node n's string-value.
func StringValue(n Node) string {
	if n.isAttr() {
		return n.N.Attrs[n.Attr].Value
	}
	switch d := n.N; d.Type {
	case dom.TextNode, dom.CommentNode, dom.ProcessingInstructionNode:
		return d.Data
	case dom.ElementNode, dom.DocumentNode, dom.FragmentNode:
		var b strings.Builder
		var walk func(*dom.Node)
		walk = func(p *dom.Node) {
			for k := p.FirstChild; k != nil; k = k.Next {
				switch k.Type {
				case dom.TextNode:
					b.WriteString(k.Data)
				case dom.ElementNode:
					walk(k)
				}
			}
		}
		walk(d)
		return b.String()
	}
	return ""
}

func toBool(v Value) bool {
	switch v := v.(type) {
	case bool:
		return v
	case float64:
		return v != 0 && !math.IsNaN(v)
	case string:
		return v != ""
	case []Node:
		return len(v) > 0
	}
	return false
}

func toNum(v Value) float64 {
	switch v := v.(type) {
	case bool:
		if v {
			return 1
		}
		return 0
	case float64:
		return v
	case string:
		return parseNum(v)
	case []Node:
		if len(v) == 0 {
			return math.NaN()
		}
		return parseNum(StringValue(v[0]))
	}
	return math.NaN()
}

func toStr(v Value) string {
	switch v := v.(type) {
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		return numString(v)
	case string:
		return v
	case []Node:
		if len(v) == 0 {
			return ""
		}
		return StringValue(v[0])
	}
	return ""
}

// ToBool, ToNumber and ToString convert a result as XPath's boolean(),
// number() and string() do.
func ToBool(v Value) bool      { return toBool(v) }
func ToNumber(v Value) float64 { return toNum(v) }
func ToString(v Value) string  { return toStr(v) }

// parseNum is XPath's number(string): optional space, an optional minus,
// digits with an optional point (or a point and digits), optional space;
// anything else NaN.
func parseNum(s string) float64 {
	s = strings.Trim(s, " \t\r\n")
	t := strings.TrimPrefix(s, "-")
	if t == "" || t == "." {
		return math.NaN()
	}
	dot := false
	for i := 0; i < len(t); i++ {
		switch c := t[i]; {
		case c == '.' && !dot:
			dot = true
		case c >= '0' && c <= '9':
		default:
			return math.NaN()
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return f
}

// numString is string(number) as Blink's is (not XPath 1.0's): six
// significant digits, as JavaScript's toPrecision(6) gives them, with an
// exponent below 1e-6 and from 1e6 on, else without, trailing zeros
// dropped.
func numString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	e := strconv.FormatFloat(f, 'e', 5, 64) // d.ddddde±xx
	i := strings.IndexByte(e, 'e')
	exp, _ := strconv.Atoi(e[i+1:])
	if exp < -6 || exp >= 6 {
		sign := "+"
		if exp < 0 {
			sign, exp = "-", -exp
		}
		return e[:i] + "e" + sign + strconv.Itoa(exp)
	}
	s := strconv.FormatFloat(f, 'f', 5-exp, 64)
	if strings.IndexByte(s, '.') >= 0 {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// compare is a op b, as XPath 1.0's 3.4 has it.
func compare(op tokKind, a, b Value) bool {
	as, aSet := a.([]Node)
	bs, bSet := b.([]Node)
	switch {
	case aSet && bSet:
		for _, x := range as {
			sx := StringValue(x)
			for _, y := range bs {
				if cmpAtoms(op, sx, StringValue(y)) {
					return true
				}
			}
		}
		return false
	case aSet:
		if _, ok := b.(bool); ok {
			return cmpAtoms(op, toBool(a), b)
		}
		for _, x := range as {
			if cmpAtoms(op, nodeAs(x, b), b) {
				return true
			}
		}
		return false
	case bSet:
		if _, ok := a.(bool); ok {
			return cmpAtoms(op, a, toBool(b))
		}
		for _, y := range bs {
			if cmpAtoms(op, a, nodeAs(y, a)) {
				return true
			}
		}
		return false
	}
	return cmpAtoms(op, a, b)
}

// nodeAs is node n's value as the type of other (a number or string).
func nodeAs(n Node, other Value) Value {
	if _, ok := other.(float64); ok {
		return parseNum(StringValue(n))
	}
	return StringValue(n)
}

// cmpAtoms compares two values that aren't node-sets.
func cmpAtoms(op tokKind, a, b Value) bool {
	if op == tEq || op == tNe {
		var eq bool
		_, ab := a.(bool)
		_, bb := b.(bool)
		_, an := a.(float64)
		_, bn := b.(float64)
		switch {
		case ab || bb:
			eq = toBool(a) == toBool(b)
		case an || bn:
			eq = toNum(a) == toNum(b)
		default:
			eq = toStr(a) == toStr(b)
		}
		return eq == (op == tEq)
	}
	x, y := toNum(a), toNum(b)
	switch op {
	case tLt:
		return x < y
	case tLe:
		return x <= y
	case tGt:
		return x > y
	}
	return x >= y
}
