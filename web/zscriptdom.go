package web

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// The DOM as scripts see it: each node has one wrapper object (so ===
// holds), on prototypes in the DOM's chain (EventTarget, Node, Element,
// HTMLElement and its kinds, Text, Document…) whose accessors and methods
// read and change the engine's own tree. Changes mark it dirty as A1's
// marks do; the engine styles and lays it out again before the next
// frame, or at once when a script asks where something is.

const bodyAtom = atom.Body

// wrap is n's wrapper.
func (e *scriptEnv) wrap(n *dom.Node) js.Value {
	if n == nil {
		return js.Null
	}
	if o, ok := e.wrapperOf(n); ok {
		return o.Value()
	}
	if x := e.realmFor(n); x != e {
		return x.wrap(n) // another window's node: its realm's object
	}
	var o *js.Object
	switch {
	case n.Is(atom.Form) && n.Namespace == "":
		o = e.formObject(n)
	case n.Is(atom.Select) && n.Namespace == "":
		o = e.selectObject(n)
	default:
		o = e.vm.NewObjectWithProto(e.protoFor(n))
	}
	e.bindNode(o, n)
	if n.Type == dom.DocumentNode {
		e.ownLocation(o)
	}
	// (A proxy's node is its target's: nodeOf looks through it.)
	switch {
	case n == e.d.dom.Root:
		o = e.lastNamed(o, func(k string) js.Value { return e.documentNamed(e, k) }, func() []string { return e.namedIdx().names })
	case n.Type == dom.DocumentNode && n.Doc() != nil && n == n.Doc().Root && e.docOwner(n.Doc()) != e && e.docOwner(n.Doc()) != nil:
		// another window's document: its named elements
		x := e.docOwner(n.Doc())
		o = e.lastNamed(o, func(k string) js.Value { return e.documentNamed(x, k) }, func() []string { return x.namedIdx().names })
	}
	e.setWrapper(n, o)
	return o.Value()
}

// same is n's object for name ([SameObject]: its classList, style…),
// made by mk the first time.
func (e *scriptEnv) same(n *dom.Node, name string, mk func() *js.Object) *js.Object {
	k := sameKey{n, name}
	if o := e.sameObjs[k]; o != nil {
		return o
	}
	if e.sameObjs == nil {
		e.sameObjs = map[sameKey]*js.Object{}
	}
	o := mk()
	e.sameObjs[k] = o
	return o
}

type sameKey struct {
	n    *dom.Node
	name string
}

// bindNode makes o n's: nodeOf(o) is n (its embedded value).
func (e *scriptEnv) bindNode(o *js.Object, n *dom.Node) { o.Embed(n) }

// nodeOf is the node a wrapper is for (nil: not a node). A proxy's is
// its target's.
func (e *scriptEnv) nodeOf(v js.Value) *dom.Node {
	for o := v.Object(); o != nil; o = o.ProxyTarget() {
		if n, ok := o.Embedded().(*dom.Node); ok {
			return n
		}
	}
	return nil
}

// htmlKinds are the HTMLElement interfaces with prototypes of their own
// (for instanceof), by tag.
var htmlKinds = map[string]string{
	"a": "HTMLAnchorElement", "area": "HTMLAreaElement", "body": "HTMLBodyElement", "br": "HTMLBRElement",
	"button": "HTMLButtonElement", "canvas": "HTMLCanvasElement", "details": "HTMLDetailsElement",
	"dialog": "HTMLDialogElement", "div": "HTMLDivElement", "form": "HTMLFormElement", "head": "HTMLHeadElement",
	"h1": "HTMLHeadingElement", "h2": "HTMLHeadingElement", "h3": "HTMLHeadingElement", "h4": "HTMLHeadingElement",
	"h5": "HTMLHeadingElement", "h6": "HTMLHeadingElement", "html": "HTMLHtmlElement", "iframe": "HTMLIFrameElement",
	"img": "HTMLImageElement", "input": "HTMLInputElement", "label": "HTMLLabelElement", "li": "HTMLLIElement",
	"link": "HTMLLinkElement", "meta": "HTMLMetaElement", "ol": "HTMLOListElement", "option": "HTMLOptionElement",
	"p": "HTMLParagraphElement", "pre": "HTMLPreElement", "listing": "HTMLPreElement", "xmp": "HTMLPreElement", "script": "HTMLScriptElement", "select": "HTMLSelectElement",
	"span": "HTMLSpanElement", "style": "HTMLStyleElement", "table": "HTMLTableElement", "td": "HTMLTableCellElement",
	"th": "HTMLTableCellElement", "tr": "HTMLTableRowElement", "template": "HTMLTemplateElement",
	"textarea": "HTMLTextAreaElement", "title": "HTMLTitleElement", "ul": "HTMLUListElement", "video": "HTMLVideoElement",
	"audio": "HTMLAudioElement", "slot": "HTMLSlotElement", "hr": "HTMLHRElement", "progress": "HTMLProgressElement",
	"meter": "HTMLMeterElement", "picture": "HTMLPictureElement", "source": "HTMLSourceElement",
	"object": "HTMLObjectElement", "embed": "HTMLEmbedElement", "fieldset": "HTMLFieldSetElement",
	"legend": "HTMLLegendElement", "output": "HTMLOutputElement", "optgroup": "HTMLOptGroupElement",
	"datalist": "HTMLDataListElement", "menu": "HTMLMenuElement", "dl": "HTMLDListElement",
	"q": "HTMLQuoteElement", "blockquote": "HTMLQuoteElement", "ins": "HTMLModElement", "del": "HTMLModElement",
	"base": "HTMLBaseElement", "caption": "HTMLTableCaptionElement", "col": "HTMLTableColElement",
	"colgroup": "HTMLTableColElement", "thead": "HTMLTableSectionElement", "tbody": "HTMLTableSectionElement",
	"tfoot": "HTMLTableSectionElement", "time": "HTMLTimeElement", "data": "HTMLDataElement", "map": "HTMLMapElement",
	"track": "HTMLTrackElement", "selectedcontent": "HTMLSelectedContentElement", "dir": "HTMLDirectoryElement", "font": "HTMLFontElement",
	"frame": "HTMLFrameElement", "frameset": "HTMLFrameSetElement", "marquee": "HTMLMarqueeElement", "param": "HTMLParamElement",
}

func (e *scriptEnv) protoFor(n *dom.Node) *js.Object {
	switch n.Type {
	case dom.DocumentNode:
		if d := n.Doc(); d != nil && d.IsXML {
			if d.Plain {
				return e.protos["Document"]
			}
			return e.protos["XMLDocument"]
		}
		return e.protos["HTMLDocument"]
	case dom.TextNode:
		if n.CDATA {
			return e.protos["CDATASection"]
		}
		return e.protos["Text"]
	case dom.CommentNode:
		return e.protos["Comment"]
	case dom.ProcessingInstructionNode:
		return e.protos["ProcessingInstruction"]
	case dom.DoctypeNode:
		return e.protos["DocumentType"]
	case dom.FragmentNode:
		if n.IsShadowRoot() {
			return e.protos["ShadowRoot"]
		}
		return e.protos["DocumentFragment"]
	}
	if n.Namespace == "svg" {
		if k, ok := svgKinds[n.Tag]; ok {
			return e.protos[k]
		}
		return e.protos["SVGElement"]
	}
	if n.Namespace == "math" {
		return e.protos["MathMLElement"]
	}
	if n.Namespace != "" {
		return e.protos["Element"]
	}
	if k, ok := htmlKinds[n.Tag]; ok {
		return e.protos[k]
	}
	if unknownTag(n.Tag) {
		return e.protos["HTMLUnknownElement"]
	}
	return e.protos["HTMLElement"]
}

// ------------------------------------------------------------- helpers --

type getter func(n *dom.Node) any
type setter func(n *dom.Node, v js.Value)

func (e *scriptEnv) acc(o *js.Object, name string, get getter, set setter) {
	vm := e.vm
	// (a receiver that isn't a node is WebIDL's "Illegal invocation")
	g := vm.ToValue(func(c js.Call) js.Value {
		n := e.nodeOf(c.This)
		if n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		return e.value(get(n))
	})
	var s *js.Object
	if set != nil {
		s = vm.NewFunction("set "+name, 1, func(c js.Call) js.Value {
			n := e.nodeOf(c.This)
			if n == nil {
				panic(vm.TypeError("Illegal invocation"))
			}
			e.mutOp++
			if e.agent.ceOn {
				defer e.react()()
			}
			set(n, c.Arg(0))
			return js.Undefined
		})
	}
	o.DefineAccessor(name, g.Object(), s, js.Enumerable|js.Configurable)
}

func (e *scriptEnv) method(o *js.Object, name string, f func(n *dom.Node, c js.Call) any) {
	o.Set(name, e.vm.ToValue(func(c js.Call) js.Value {
		n := e.nodeOf(c.This)
		if n == nil {
			panic(e.vm.TypeError("Illegal invocation"))
		}
		if v, ok := e.relevant(c, o, name); ok {
			return v
		}
		e.mutOp++
		if e.agent.ceOn {
			defer e.react()()
		}
		return e.value(f(n, c))
	}))
}

// attrOrNodeMethod is method name of Node's (prototype o), f called with
// this's node, or for an Attr its element (nil if it has none).
func (e *scriptEnv) attrOrNodeMethod(o *js.Object, name string, f func(n *dom.Node, c js.Call) any) {
	o.Set(name, e.vm.ToValue(func(c js.Call) js.Value {
		if a := attrOf(c.This); a != nil {
			return e.value(f(a.n, c))
		}
		n := e.nodeOf(c.This)
		if n == nil {
			panic(e.vm.TypeError("Illegal invocation"))
		}
		if v, ok := e.relevant(c, o, name); ok {
			return v
		}
		return e.value(f(n, c))
	}))
}

// relevant runs this's realm's own version of the method name of e's
// prototype o, when this is another window's object (true): what a
// method makes is the relevant realm of this's.
func (e *scriptEnv) relevant(c js.Call, o *js.Object, name string) (js.Value, bool) {
	x := e.thisEnv(c)
	if x == e {
		return js.Undefined, false
	}
	fn := x.sameMethod(e, o, name)
	if fn == nil {
		return js.Undefined, false
	}
	v, err := fn.Call(c.This, c.Args...)
	if err != nil {
		panic(err)
	}
	return v, true
}

// sameMethod is x's own version of the method e has on its prototype o
// (nil if x has none).
func (x *scriptEnv) sameMethod(e *scriptEnv, o *js.Object, name string) *js.Object {
	if e.protoNames == nil {
		e.protoNames = make(map[*js.Object]string, len(e.protos))
		for k, p := range e.protos {
			e.protoNames[p] = k
		}
	}
	k, ok := e.protoNames[o]
	if !ok {
		return nil
	}
	p := x.protos[k]
	if p == nil {
		return nil
	}
	if fn := p.Get(name).Object(); fn != nil && fn.IsFunction() {
		return fn
	}
	return nil
}

// expando sets a property of n's own, as assigning to one an element
// hasn't by the spec does (a shared accessor's setter for others).
func (e *scriptEnv) expando(n *dom.Node, name string, v js.Value) {
	if o := e.wrap(n).Object(); o != nil {
		o.Define(name, v, js.Default)
	}
}

// value is a Go result as JS: nodes wrapped, nil null.
func (e *scriptEnv) value(v any) js.Value {
	switch x := v.(type) {
	case nil:
		return js.Null
	case js.Value:
		return x
	case *dom.Node:
		return e.wrap(x)
	case []*dom.Node:
		return e.list(x).Value()
	case htmlColl:
		return e.listObj("HTMLCollection", x).Value()
	case listOf:
		return e.listObj(x.kind, x.nodes).Value()
	}
	return e.vm.ToValue(v)
}

// argNode is a node argument, or a TypeError.
// needArgs throws a TypeError if a call to iface's method got fewer than
// want arguments.
func (e *scriptEnv) needArgs(got int, method, iface string, want int) {
	if got < want {
		panic(e.vm.TypeError(argsMsg(got, method, iface, want)))
	}
}

func (e *scriptEnv) argNode(c js.Call, i int) *dom.Node {
	n := e.nodeOf(c.Arg(i))
	if n == nil {
		panic(e.vm.TypeError("parameter " + strconv.Itoa(i+1) + " is not of type 'Node'."))
	}
	return n
}

// argNodeOrNull is argNode, or nil for null and undefined.
func (e *scriptEnv) argNodeOrNull(c js.Call, i int) *dom.Node {
	if v := c.Arg(i); v.IsNull() || v.IsUndefined() {
		return nil
	}
	return e.argNode(c, i)
}

func elements(n *dom.Node) []*dom.Node {
	var out []*dom.Node
	for k := n.FirstChild; k != nil; k = k.Next {
		if k.Type == dom.ElementNode {
			out = append(out, k)
		}
	}
	return out
}

func children(n *dom.Node) []*dom.Node {
	var out []*dom.Node
	for k := n.FirstChild; k != nil; k = k.Next {
		out = append(out, k)
	}
	return out
}

// descendants are the elements under n matching f, in order.
func descendants(n *dom.Node, f func(*dom.Node) bool) []*dom.Node {
	out := []*dom.Node{}
	n.Walk(func(x *dom.Node) bool {
		if x != n && x.Type == dom.ElementNode && f(x) {
			out = append(out, x)
		}
		return true
	})
	return out
}

// selectors parses a selector list, or throws SyntaxError. Lists are
// kept, parsed, for the next time (a page asks for the same ones).
func (e *scriptEnv) selectors(s string) []*css.Complex {
	if cs, ok := e.selCache[s]; ok {
		return cs
	}
	cs, err := css.ParseSelectorString(s)
	if err != nil || len(cs) == 0 {
		panic(e.domErr("SyntaxError", "'"+s+"' is not a valid selector."))
	}
	if e.selCache == nil || len(e.selCache) >= 512 {
		e.selCache = map[string][]*css.Complex{}
	}
	e.selCache[s] = cs
	return cs
}

// A query's answer is kept until the document next changes (its
// Version): a page asks the same again, a loop's every turn.
type queryKey struct {
	n    *dom.Node
	kind byte // 'a' querySelectorAll, 'q' querySelector, 't' by tag, 'c' by class
	arg  string
}

// queried is the answer kept for k, if the document's unchanged since.
func (e *scriptEnv) queried(k queryKey) ([]*dom.Node, bool) {
	d := k.n.Doc()
	if d == nil || d != e.queryDoc || d.Version != e.queryAt {
		return nil, false
	}
	ns, ok := e.queries[k]
	return ns, ok
}

// keep keeps ns as k's answer (a selector's, if it's one whose matches
// only the tree and attributes decide: no pseudo-classes, which can
// follow what Version doesn't count).
func (e *scriptEnv) keep(k queryKey, cs []*css.Complex, ns []*dom.Node) {
	d := k.n.Doc()
	if d == nil || (cs != nil && !plainSelectors(cs)) {
		return
	}
	if d != e.queryDoc || d.Version != e.queryAt || len(e.queries) >= 256 {
		e.queries, e.queryDoc, e.queryAt = map[queryKey][]*dom.Node{}, d, d.Version
	}
	e.queries[k] = ns
}

// plainSelectors says whether cs have only types, ids, classes and
// attributes, and no pseudo-elements.
func plainSelectors(cs []*css.Complex) bool {
	for _, c := range cs {
		if c.Pseudo != "" || c.Lead != 0 {
			return false
		}
		for _, cp := range c.Compounds {
			for _, s := range cp.Simple {
				if s.Kind == css.SelPseudo || len(s.Args) > 0 {
					return false
				}
			}
		}
	}
	return true
}

// insert puts c in n before ref, as a script does (running any script it
// brings, and noting the change).
func (e *scriptEnv) insert(n, c, ref *dom.Node) {
	if name, msg := preInsert(n, c, ref, false); name != "" {
		panic(e.domErr(name, msg)) // (the binding says which method failed)
	}
	added := []*dom.Node{c}
	if c.Type == dom.FragmentNode {
		added = children(c)
	}
	o := e.envOf(n)
	o.metasWait = true
	n.InsertBefore(c, ref)
	o.metasWait = false
	defer clear(o.d.dom.MetasDue)
	e.scriptGiven(n) // (before those among them)
	for i, a := range added {
		if i+1 < len(added) {
			e.comingIn = added[i+1:]
		}
		e.inserted(a)
		e.comingIn = nil
	}
}

// scriptGiven starts a <script> in the document that hasn't been, now
// that it's been given text or an address (one still to run in the page's
// order waits for its turn).
func (e *scriptEnv) scriptGiven(n *dom.Node) {
	if !n.IsScript() || n.Started || !n.Connected() {
		return
	}
	if o := e.envOf(n); o != e {
		o.scriptGiven(n)
		return
	}
	for _, l := range [][]*scriptSource{e.scripts, e.deferred} {
		for _, s := range l {
			if s.n == n {
				return
			}
		}
	}
	if givesSrc(n) || n.ChildText() != "" {
		e.inserted(n)
	}
}

// nodesArg is append()'s and before()'s arguments as one node (strings as
// text).
func (e *scriptEnv) nodesArg(c js.Call) *dom.Node {
	// (The DOM's "converting nodes into a node": strings as text; one
	// node as it is; more appended to a fragment, as appending checks.)
	var ns []*dom.Node
	for _, a := range c.Args {
		if n := e.nodeOf(a); n != nil {
			ns = append(ns, n)
		} else {
			ns = append(ns, e.d.dom.NewText(a.String()))
		}
	}
	if len(ns) == 1 {
		return ns[0]
	}
	f := e.d.dom.NewFragment()
	for _, n := range ns {
		e.mutOp++ // (each append its own: what it takes from another parent, a record of its own)
		if name, msg := preInsert(f, n, nil, false); name != "" {
			panic(e.domErr(name, "Failed to execute 'append' on 'DocumentFragment': "+msg))
		}
		f.AppendChild(n)
	}
	return f
}

// argNodes are the nodes among a call's arguments.
func (e *scriptEnv) argNodes(c js.Call) map[*dom.Node]bool {
	m := map[*dom.Node]bool{}
	for _, a := range c.Args {
		if n := e.nodeOf(a); n != nil {
			m[n] = true
		}
	}
	return m
}

func setText(n *dom.Node, s string) {
	if n.IsCharacterData() {
		n.SetData(s)
		return
	}
	n.RemoveChildren()
	if s != "" {
		n.AppendChild(n.Doc().NewText(s))
	}
}

func nodeName(n *dom.Node) string {
	switch n.Type {
	case dom.ElementNode:
		if n.Namespace == "" && n.IsHTMLDoc() {
			return asciiUpper(n.QName())
		}
		return n.QName()
	case dom.TextNode:
		if n.CDATA {
			return "#cdata-section"
		}
		return "#text"
	case dom.CommentNode:
		return "#comment"
	case dom.ProcessingInstructionNode, dom.AttributeNode:
		return n.Tag
	case dom.DocumentNode:
		return "#document"
	case dom.FragmentNode:
		return "#document-fragment"
	case dom.DoctypeNode:
		return n.Data
	}
	return ""
}

func nodeType(n *dom.Node) int {
	switch n.Type {
	case dom.AttributeNode:
		return 2
	case dom.ElementNode:
		return 1
	case dom.TextNode:
		if n.CDATA {
			return 4
		}
		return 3
	case dom.CommentNode:
		return 8
	case dom.ProcessingInstructionNode:
		return 7
	case dom.DocumentNode:
		return 9
	case dom.DoctypeNode:
		return 10
	case dom.FragmentNode:
		return 11
	}
	return 0
}

// camel and kebab turn CSS names and dataset keys one into the other.
func kebab(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if unicode.IsUpper(r) {
			sb.WriteByte('-')
			r = unicode.ToLower(r)
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// camel removes each - before an ASCII lower-case letter, making the
// letter upper-case (a - before anything else stays): data-a-b-1 is aB-1.
func camel(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '-' && i+1 < len(s) && s[i+1] >= 'a' && s[i+1] <= 'z' {
			sb.WriteByte(s[i+1] - 'a' + 'A')
			i++
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

// --------------------------------------------------------------- setup --

// ctor makes an interface's prototype (inheriting parent's) and a global
// constructor for it that scripts can't call (but instanceof works with).
// orNothing is an optional string argument, "" when it isn't given.
func orNothing(v js.Value) string {
	if v.IsUndefined() {
		return ""
	}
	return v.String()
}

func (e *scriptEnv) ctor(name string, parent *js.Object) *js.Object {
	vm := e.vm
	var p *js.Object
	if parent == nil {
		p = vm.NewObject()
	} else {
		p = vm.NewObjectWithProto(parent)
	}
	e.protos[name] = p
	var f *js.Object
	f = ctorFunc(vm, func(c js.Call) *js.Object {
		switch name {
		case "Text":
			return e.wrap(e.d.dom.NewText(orNothing(c.Arg(0)))).Object()
		case "Comment":
			return e.wrap(e.d.dom.NewComment(orNothing(c.Arg(0)))).Object()
		case "DocumentFragment":
			return e.wrap(e.d.dom.NewFragment()).Object()
		case "Document":
			// new Document(): an empty XML document, of the page's URL.
			d := dom.NewXMLDocument("application/xml")
			if e.d.url != nil {
				d.URL = "about:blank"
			}
			d.Plain = true
			return e.wrap(madeBy(d.Root, e)).Object()
		case "CustomElementRegistry":
			if c.NewTarget == nil {
				panic(vm.TypeError("Failed to construct 'CustomElementRegistry': Please use the 'new' operator, this DOM object constructor cannot be called as a function."))
			}
			e.agent.ceOn = true
			return e.newRegistry(c.This.Object(), true).obj
		case "EventTarget":
			return c.This.Object() // its prototype new.target's: subclasses keep theirs
		}
		if strings.HasPrefix(name, "HTML") && strings.HasSuffix(name, "Element") {
			if c.NewTarget == f {
				// (new HTMLElement(), even with HTMLElement defined)
				panic(vm.TypeError("Illegal constructor"))
			}
			return e.construct(c, name) // super() from a custom element's
		}
		panic(vm.TypeError("Illegal constructor"))
	}).Object()
	e.ifaceObject(name, f, p)
	return p
}

// ifaceObject makes f the interface object named name, with prototype p,
// as WebIDL defines one: its own name, a fixed prototype, and a global
// that isn't enumerable.
func (e *scriptEnv) ifaceObject(name string, f, p *js.Object) {
	vm := e.vm
	f.Define("name", vm.ToValue(name), js.Configurable)
	f.Define("prototype", p.Value(), 0)
	p.Define("constructor", f.Value(), js.Writable|js.Configurable)
	vm.Global().Define(name, f.Value(), js.Writable|js.Configurable)
	vm.RegisterInterface(name, p)
}

// constant defines an interface's constant, on its prototype and its
// constructor, as WebIDL does (read-only, enumerable).
func (e *scriptEnv) constant(proto *js.Object, name string, v int) {
	proto.Define(name, e.vm.ToValue(v), js.Enumerable)
	if c := proto.Get("constructor").Object(); c != nil {
		c.Define(name, e.vm.ToValue(v), js.Enumerable)
	}
}

// setup makes the global objects: window, document and the DOM's
// interfaces, the timers, console, storage and the network.
func (e *scriptEnv) setup() {
	vm := e.vm
	e.captureReflect()
	builtins, _ := vm.RunScript("", `Object.getOwnPropertyNames(globalThis)`) // the language's own
	_ = vm.ExportTo(builtins, &e.langGlobals)
	target := e.ctor("EventTarget", nil)
	e.setupEvents(target)
	node := e.ctor("Node", target)
	for i, k := range []string{"ELEMENT_NODE", "ATTRIBUTE_NODE", "TEXT_NODE", "CDATA_SECTION_NODE", "ENTITY_REFERENCE_NODE",
		"ENTITY_NODE", "PROCESSING_INSTRUCTION_NODE", "COMMENT_NODE", "DOCUMENT_NODE", "DOCUMENT_TYPE_NODE",
		"DOCUMENT_FRAGMENT_NODE", "NOTATION_NODE"} {
		e.constant(node, k, i+1)
	}
	for i, k := range []string{"DOCUMENT_POSITION_DISCONNECTED", "DOCUMENT_POSITION_PRECEDING", "DOCUMENT_POSITION_FOLLOWING",
		"DOCUMENT_POSITION_CONTAINS", "DOCUMENT_POSITION_CONTAINED_BY", "DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC"} {
		e.constant(node, k, 1<<i)
	}
	chars := e.ctor("CharacterData", node)
	text := e.ctor("Text", chars)
	e.ctor("Comment", chars)
	// (Never made in an HTML document, but there for polyfills patching
	// every node type's prototype.)
	e.ctor("CDATASection", text)
	e.ctor("ProcessingInstruction", chars)
	dt := e.ctor("DocumentType", node)
	e.acc(dt, "name", func(n *dom.Node) any { return n.Data }, nil)
	e.acc(dt, "publicId", func(n *dom.Node) any { return n.Attr("public") }, nil)
	e.acc(dt, "systemId", func(n *dom.Node) any { return n.Attr("system") }, nil)
	e.childNodeMethods(dt)
	frag := e.ctor("DocumentFragment", node)
	e.ctor("ShadowRoot", frag)
	doc := e.ctor("Document", node)
	e.ctor("HTMLDocument", doc)
	e.ctor("XMLDocument", doc)
	el := e.ctor("Element", node)
	html := e.ctor("HTMLElement", el)
	e.ctor("SVGElement", el)
	for _, k := range svgIfaces {
		e.ctor(k.name, e.protos[k.parent])
	}
	e.ctor("MathMLElement", el)
	done := map[string]bool{}
	for _, k := range htmlKinds {
		if !done[k] {
			done[k] = true
			e.ctor(k, html)
		}
	}
	e.ctor("HTMLUnknownElement", html)
	e.setupLists()
	e.ctor("DOMStringMap", nil)
	e.ctor("CSSStyleDeclaration", nil)
	e.setupStyleDecl()
	e.ctor("MediaQueryList", target)
	e.setupNode(node, chars)
	e.setupParent(el)
	e.setupParent(doc)
	e.setupParent(frag)
	// A fragment's getElementById: the first element in it with the id.
	e.method(frag, "getElementById", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "getElementById", "DocumentFragment", 1)
		id := c.Arg(0).String()
		if id == "" {
			return nil
		}
		if x := n.Find(func(x *dom.Node) bool { return x != n && x.Type == dom.ElementNode && x.Attr("id") == id }); x != nil {
			return x
		}
		return nil
	})
	e.setupElement(el, html)
	e.setupMembers()
	e.setupShadow(el)
	e.setupForms()
	e.setupTables()
	e.setupDocument(doc)
	e.setupWindow(target)
	// on<type>: GlobalEventHandlers' on elements, documents and windows,
	// WindowEventHandlers' on windows.
	e.handlerProps(html, globalHandlers, elementHandlers)
	e.handlerProps(e.protos["SVGElement"], globalHandlers, elementHandlers)
	e.handlerProps(e.protos["SVGAnimationElement"], "begin end repeat")
	e.handlerProps(e.protos["MathMLElement"], globalHandlers, elementHandlers)
	e.handlerProps(el, oldElementHandlers)
	e.handlerProps(e.protos["ShadowRoot"], "slotchange")
	e.handlerProps(doc, globalHandlers, elementHandlers, "beforecopy beforecut beforepaste search webkitfullscreenchange webkitfullscreenerror prerenderingchange readystatechange visibilitychange fullscreenchange fullscreenerror pointerlockchange pointerlockerror freeze resume")
	e.handlerProps(vm.Global(), globalHandlers, windowHandlers, "search appinstalled beforeinstallprompt devicemotion deviceorientation deviceorientationabsolute gamepadconnected gamepaddisconnected")
	e.handlerProps(e.protos["HTMLBodyElement"], bodyHandlers)
	e.handlerProps(e.protos["HTMLFrameSetElement"], bodyHandlers)
	e.setupMediaQueryList()
	e.setupCustomElements()
	e.setupMutations()
	e.setupNet()
	e.vm.MarkBuiltin("prelude") // its functions are the browser's own
	e.setupReflection()
	e.setupMedia() // (before the prelude, which uses its operations)
	// (a worker's scope takes window's members away: they're to be
	// configurable)
	if e.worker != nil {
		e.vm.Global().Set("__forWorker", js.Bool(true))
	}
	e.builtin("prelude", scriptPrelude)
	e.setupIntl()
	e.setupIDB()
	e.setupTracks()
	e.setupAnim()
	e.setupDevice()
	e.setupOPFS()
	e.setupSW()
	e.setupSVG()
	e.setupCapture() // (before Web Audio, whose stream nodes need MediaStream)
	e.setupWebAudio()
	e.setupWebCodecs()
	e.setupRTC()
	e.finishInterfaces(builtins)
}

// scriptIfaceTags is what finishInterfaces does to each interface.
const scriptIfaceTags = `(function (old) {
  var had = {};
  old.forEach(function (n) { had[n] = true; });
  var g = globalThis, tag = Symbol.toStringTag;
  Object.getOwnPropertyNames(g).forEach(function (n) {
    if (had[n] || !/^[A-Z]/.test(n)) return;
    var f = Object.getOwnPropertyDescriptor(g, n);
    f = f && f.value;
    if (!f || (typeof f !== "function" && typeof f !== "object")) return;
    if (typeof f === "object") { // a namespace (CSS)
      if (!Object.prototype.hasOwnProperty.call(f, tag)) Object.defineProperty(f, tag, { value: n, configurable: true });
      return;
    }
    var p = f.prototype;
    if (!p || typeof p !== "object") return;
    if (!Object.prototype.hasOwnProperty.call(p, tag)) Object.defineProperty(p, tag, { value: n, configurable: true });
    // A prototype given as an object literal has lost its constructor.
    if (!Object.prototype.hasOwnProperty.call(p, "constructor")) Object.defineProperty(p, "constructor", { value: f, writable: true, configurable: true });
    var up = Object.getPrototypeOf(p);
    // (Not to the language's own: DOMException's prototype is an
    // Error's, its constructor isn't Error's.)
    if (/^(Audio|Image|Option)$/.test(n)) return; // (constructors of another interface's)
    if (up && up !== Object.prototype && Object.getPrototypeOf(f) === Function.prototype && !had[up.constructor && up.constructor.name] &&
        Object.prototype.hasOwnProperty.call(up, "constructor") && typeof up.constructor === "function" && up.constructor.prototype === up) {
      Object.setPrototypeOf(f, up.constructor);
    }
  });
})(__builtins); delete globalThis.__builtins;`

// finishInterfaces gives each of the platform's interfaces (the globals
// setup added, not the language's own) what WebIDL does: its prototype
// a Symbol.toStringTag of its name, and its constructor inheriting the
// constructor of the interface it extends (Object.getPrototypeOf(
// HTMLElement) === Element).
func (e *scriptEnv) finishInterfaces(builtins js.Value) {
	e.vm.MarkBuiltin("interfaces")
	var made js.Value
	e.guardFor(scriptRunLimit, "interfaces", func() error {
		if e.worker == nil && e.hostObj != nil {
			e.setupOpaque(e.hostObj)
			e.vm.Global().Set("__host", e.hostObj.Value())
		}
		v, err := e.runBuiltin("interfaces", scriptIfaces)
		made = v
		return err
	})
	e.setupEditing()
	e.setupFullscreen()
	e.setupPointerLock()
	e.setupMediaSession()
	e.setupPiP()
	e.setupNotifications()
	e.setupGamepads()
	e.setupSpeech()
	e.setupRecognition()
	e.setupCredentials()
	e.vm.MarkBuiltin("crypto")
	e.hostBuiltin("crypto", scriptCrypto)
	e.hostBuiltin("geometry clones", scriptGeometryClones)
	e.setupClipboard()
	e.builtin("typedom", scriptTypedOM)
	e.setupCookieStore()
	e.vm.MarkBuiltin("webapis")
	e.hostBuiltin("webapis", scriptWebAPIs)
	if e.worker == nil {
		e.hostBuiltin("members", scriptMembers)
		e.hostBuiltin("highlight", scriptHighlights)
		e.hostBuiltin("sanitizer", scriptSanitizer)
		e.setupMore()
	}
	e.setupWasm()
	if o := made.Object(); o != nil {
		e.rectCtor, e.rectList = o.Get("DOMRect"), o.Get("rectList")
	}
	e.vm.Global().Set("__builtins", builtins)
	e.builtin("interfaces", scriptIfaceTags)
	// (the builtin scripts' methods and accessors as natives: no
	// prototype, not constructors)
	e.vm.NativizeBuiltins()
	e.applyIDL(false)
	e.unforgeLocation()
}

// unforgeLocation makes document.location each document's own, not to be
// changed, as it's in browsers ([LegacyUnforgeable]).
func (e *scriptEnv) unforgeLocation() {
	p := e.vm.Global().Get("Document").Object()
	if e.worker != nil || p == nil {
		return
	}
	p = p.Get("prototype").Object()
	e.vm.FixGlobalProto()
	e.docLocation = p.TakeAccessor("location")
	if l := e.vm.Global().Get("location").Object(); l != nil {
		l.FixProto()
	}
	if o, ok := e.wrapperOf(e.d.dom.Root); ok {
		e.ownLocation(o)
	}
}

func (e *scriptEnv) ownLocation(o *js.Object) {
	if l := e.docLocation; l[0] != nil {
		o.DefineAccessor("location", l[0], l[1], js.Enumerable)
	}
}

// setupNode is Node's and CharacterData's members.
func (e *scriptEnv) setupNode(node, chars *js.Object) {
	e.acc(node, "nodeType", func(n *dom.Node) any { return nodeType(n) }, nil)
	e.acc(node, "nodeName", func(n *dom.Node) any { return nodeName(n) }, nil)
	orEmpty := func(v js.Value) js.Value { // (null and undefined are "")
		if v.IsNull() || v.IsUndefined() {
			return js.Str("")
		}
		return v
	}
	e.acc(node, "nodeValue", func(n *dom.Node) any {
		switch {
		case n.IsCharacterData():
			return n.Data
		case n.Type == dom.AttributeNode:
			return e.attrStateOf(n).get()
		}
		return nil
	}, func(n *dom.Node, v js.Value) {
		switch {
		case n.IsCharacterData():
			n.SetData(orEmpty(v).String())
		case n.Type == dom.AttributeNode:
			e.setAttrValue(e.attrStateOf(n), orEmpty(v), "nodeValue")
		}
	})
	e.acc(node, "parentNode", func(n *dom.Node) any { return n.Parent }, nil)
	e.acc(node, "parentElement", func(n *dom.Node) any {
		if p := n.Parent; p != nil && p.Type == dom.ElementNode {
			return p
		}
		return nil
	}, nil)
	e.acc(node, "childNodes", func(n *dom.Node) any { return e.live(n, "NodeList", "childNodes", true, children) }, nil)
	e.acc(node, "firstChild", func(n *dom.Node) any { return n.FirstChild }, nil)
	e.acc(node, "lastChild", func(n *dom.Node) any { return n.LastChild }, nil)
	e.acc(node, "nextSibling", func(n *dom.Node) any { return n.Next }, nil)
	e.acc(node, "previousSibling", func(n *dom.Node) any { return n.Prev }, nil)
	e.acc(node, "ownerDocument", func(n *dom.Node) any {
		if n.Type == dom.DocumentNode {
			return nil
		}
		return e.docOf(e.inTree(n)).Root
	}, nil)
	e.acc(node, "isConnected", func(n *dom.Node) any { return n.Type != dom.AttributeNode && e.connected(n) }, nil)
	e.acc(node, "textContent", func(n *dom.Node) any {
		switch n.Type {
		case dom.DocumentNode, dom.DoctypeNode:
			return nil
		case dom.AttributeNode:
			return e.attrStateOf(n).get()
		}
		return n.TextContent()
	}, func(n *dom.Node, v js.Value) {
		if n.Type == dom.AttributeNode {
			e.setAttrValue(e.attrStateOf(n), orEmpty(v), "textContent")
			return
		}
		if n.Type == dom.DocumentNode || n.Type == dom.DoctypeNode {
			return // (their textContent is null; setting it does nothing)
		}
		s := ""
		if !v.IsNull() && !v.IsUndefined() {
			s = v.String()
		}
		setText(n, s)
		e.scriptGiven(n)
	})
	e.acc(node, "baseURI", func(n *dom.Node) any {
		b := e.resolveFor(e.inTree(n), "")
		if b == "" {
			if u := e.baseOf(e.inTree(n).Doc()); u != nil {
				return u.String() // (about:blank)
			}
		}
		if x := e.envOf(n); x.d != nil && n.Doc() == x.d.dom && !x.gone() && b == x.docURL().String() {
			return x.docHref()
		}
		return b
	}, nil)
	e.method(node, "hasChildNodes", func(n *dom.Node, _ js.Call) any { return n.FirstChild != nil })
	e.method(node, "appendChild", func(n *dom.Node, c js.Call) any {
		k := e.argNode(c, 0)
		e.insert(n, k, nil)
		return k
	})
	e.method(node, "insertBefore", func(n *dom.Node, c js.Call) any {
		k, at := e.argNode(c, 0), e.argNodeOrNull(c, 1)
		e.insert(n, k, at)
		return k
	})
	e.method(node, "removeChild", func(n *dom.Node, c js.Call) any {
		k := e.argNode(c, 0)
		if !n.IsParent() {
			panic(e.domErr("NotFoundError", "This node type does not support this method."))
		}
		if k.Parent != n {
			panic(e.domErr("NotFoundError", "The node to be removed is not a child of this node."))
		}
		e.takeOut(k, "Failed to execute 'removeChild' on 'Node': ")
		return k
	})
	e.method(node, "replaceChild", func(n *dom.Node, c js.Call) any {
		nw, old := e.argNode(c, 0), e.argNode(c, 1)
		if name, msg := preInsert(n, nw, old, true); name != "" {
			if name == "NotFoundError" {
				msg = "The node to be replaced is not a child of this node."
			}
			panic(e.domErr(name, msg))
		}
		next := old.Next
		if next == nw {
			next = nw.Next
		}
		if nw.Parent == n { // (taken out first, a change of its own)
			n.RemoveChild(nw)
			e.mutOp++
			if nw == old {
				e.insert(n, nw, next)
				return old
			}
		}
		n.RemoveChild(old)
		e.insert(n, nw, next)
		return old
	})
	e.method(node, "cloneNode", func(n *dom.Node, c js.Call) any {
		if n.Type == dom.AttributeNode {
			return e.attrCopy(n, e.docOf(e.inTree(n)))
		}
		if n.IsShadowRoot() {
			panic(e.domErr("NotSupportedError", "Failed to execute 'cloneNode' on 'Node': ShadowRoot nodes are not clonable."))
		}
		y := n.Clone(c.Arg(0).Truthy())
		if y.Type == dom.DocumentNode {
			x := e.realmFor(n)
			madeBy(y, x)
			if d := y.Doc(); d.URL == "" {
				d.Shadows = true
				d.URL = x.docHref() // (a window's: it goes by that alone)
			}
		}
		e.cloneValues(n, y)
		e.stylesCloned(n, y)
		if !e.inTemplate(n) { // (a template's contents are an inert document's)
			e.imgStart(y)
		}
		e.upgradeAll(y)
		return y
	})
	e.method(node, "contains", func(n *dom.Node, c js.Call) any { return n.Contains(e.argNodeOrNull(c, 0)) })
	e.method(node, "isSameNode", func(n *dom.Node, c js.Call) any { return n == e.argNodeOrNull(c, 0) })
	e.method(node, "isEqualNode", func(n *dom.Node, c js.Call) any {
		o := e.argNodeOrNull(c, 0)
		if o != nil && n.Type == dom.AttributeNode && o.Type == n.Type {
			a, b := e.attrStateOf(n), e.attrStateOf(o)
			return a.ns == b.ns && a.local() == b.local() && a.get() == b.get()
		}
		return o != nil && equalNodes(n, o)
	})
	// Namespace lookups ("" or null is the default namespace); an Attr's
	// are its element's (none if it has none).
	lookupURI := func(n *dom.Node, c js.Call) any {
		if n == nil {
			return nil
		}
		return nsValue(n.LookupNamespaceURI(nsArg(c.Arg(0))))
	}
	lookupPrefix := func(n *dom.Node, c js.Call) any {
		if n == nil {
			return nil
		}
		if p, ok := n.LookupPrefix(nsArg(c.Arg(0))); ok {
			return p
		}
		return nil
	}
	isDefault := func(n *dom.Node, c js.Call) any {
		if n == nil {
			return nsArg(c.Arg(0)) == ""
		}
		return n.LookupNamespaceURI("") == nsArg(c.Arg(0))
	}
	e.attrOrNodeMethod(node, "lookupNamespaceURI", lookupURI)
	e.attrOrNodeMethod(node, "lookupPrefix", lookupPrefix)
	e.attrOrNodeMethod(node, "isDefaultNamespace", isDefault)
	e.method(node, "getRootNode", func(n *dom.Node, c js.Call) any {
		composed := false
		if o := c.Arg(0).Object(); o != nil {
			if v := o.Get("composed"); !v.IsUndefined() {
				composed = v.Truthy()
			}
		}
		r := n.RootOf()
		for composed && r.IsShadowRoot() {
			r = r.Host().RootOf()
		}
		return r
	})
	e.method(node, "normalize", func(n *dom.Node, _ js.Call) any {
		n.Normalize(func() { e.mutOp++ }) // (each change a record of its own)
		return js.Undefined
	})
	e.method(node, "compareDocumentPosition", func(n *dom.Node, c js.Call) any {
		o := e.argNode(c, 0)
		if o == n {
			return 0
		}
		// (an attribute is in its element, before what else is)
		if p, q := e.attrOwner(n), e.attrOwner(o); p != nil || q != nil {
			switch {
			case p != nil && p == q:
				if e.attrStateOf(n).index() < e.attrStateOf(o).index() {
					return 32 | 4
				}
				return 32 | 2
			case p != nil && p.Contains(e.inTree(o)):
				if p == o {
					return 10
				}
				return 4
			case q != nil && q.Contains(e.inTree(n)):
				if q == n {
					return 20
				}
				return 2
			}
			n, o = e.inTree(n), e.inTree(o)
		}
		switch {
		case n.Contains(o):
			return 20 // contained by, following
		case o.Contains(n):
			return 10 // contains, preceding
		}
		if e.docOf(n) != e.docOf(o) || n.RootOf() != o.RootOf() {
			return disconnectedPosition(n, o)
		}
		after := false
		found := false
		n.RootOf().Walk(func(x *dom.Node) bool {
			if found {
				return false
			}
			if x == n {
				after, found = true, true
			} else if x == o {
				found = true
			}
			return true
		})
		if after {
			return 4 // o follows
		}
		return 2
	})
	// CharacterData.
	e.acc(chars, "data", func(n *dom.Node) any { return n.Data }, func(n *dom.Node, v js.Value) {
		if v.IsNull() {
			v = js.Str("")
		}
		n.SetData(v.String())
	})
	e.acc(chars, "length", func(n *dom.Node) any { return charsLen(n) }, nil)
	indexErr := func(n *dom.Node, off int64) any {
		panic(e.domErr("IndexSizeError", "The offset "+strconv.FormatInt(off, 10)+" is greater than the node's length ("+strconv.Itoa(charsLen(n))+")."))
	}
	e.method(chars, "substringData", func(n *dom.Node, c js.Call) any {
		e.needArgs(c.Len(), "substringData", "CharacterData", 2)
		s, ok := substringChars(n, uint32(c.Arg(0).ToInteger()), uint32(c.Arg(1).ToInteger()))
		if !ok {
			return indexErr(n, int64(uint32(c.Arg(0).ToInteger())))
		}
		return s
	})
	e.method(chars, "insertData", func(n *dom.Node, c js.Call) any {
		e.needArgs(c.Len(), "insertData", "CharacterData", 2)
		if !replaceChars(n, uint32(c.Arg(0).ToInteger()), 0, c.Arg(1).String()) {
			return indexErr(n, int64(uint32(c.Arg(0).ToInteger())))
		}
		return js.Undefined
	})
	e.method(chars, "deleteData", func(n *dom.Node, c js.Call) any {
		e.needArgs(c.Len(), "deleteData", "CharacterData", 2)
		if !replaceChars(n, uint32(c.Arg(0).ToInteger()), uint32(c.Arg(1).ToInteger()), "") {
			return indexErr(n, int64(uint32(c.Arg(0).ToInteger())))
		}
		return js.Undefined
	})
	e.method(chars, "replaceData", func(n *dom.Node, c js.Call) any {
		e.needArgs(c.Len(), "replaceData", "CharacterData", 3)
		if !replaceChars(n, uint32(c.Arg(0).ToInteger()), uint32(c.Arg(1).ToInteger()), c.Arg(2).String()) {
			return indexErr(n, int64(uint32(c.Arg(0).ToInteger())))
		}
		return js.Undefined
	})
	if text := e.protos["Text"]; text != nil {
		e.acc(text, "wholeText", func(n *dom.Node) any { return wholeText(n) }, nil)
		e.method(text, "splitText", func(n *dom.Node, c js.Call) any {
			x := splitText(n, uint32(c.Arg(0).ToInteger()))
			if x == nil {
				panic(e.domErr("IndexSizeError", "The offset "+strconv.FormatInt(int64(uint32(c.Arg(0).ToInteger())), 10)+" is larger than the Text node's length."))
			}
			return x
		})
	}
	if pi := e.protos["ProcessingInstruction"]; pi != nil {
		e.acc(pi, "target", func(n *dom.Node) any { return n.Tag }, nil)
	}
	e.method(chars, "appendData", func(n *dom.Node, c js.Call) any {
		n.ReplaceData(dom.Length(n), 0, c.Arg(0).String())
		return js.Undefined
	})
	for _, p := range []*js.Object{chars} {
		e.childMethods(p)
	}
	for _, p := range []*js.Object{chars, e.protos["DocumentType"]} {
		e.method(p, "remove", func(n *dom.Node, _ js.Call) any {
			if n.Parent != nil {
				n.Parent.RemoveChild(n)
			}
			return js.Undefined
		})
	}
}

// childMethods are ChildNode's: before, after, replaceWith, remove.
func (e *scriptEnv) childMethods(p *js.Object) {
	e.acc(p, "nextElementSibling", func(n *dom.Node) any {
		for x := n.Next; x != nil; x = x.Next {
			if x.Type == dom.ElementNode {
				return x
			}
		}
		return nil
	}, nil)
	e.acc(p, "previousElementSibling", func(n *dom.Node) any {
		for x := n.Prev; x != nil; x = x.Prev {
			if x.Type == dom.ElementNode {
				return x
			}
		}
		return nil
	}, nil)
	e.childNodeMethods(p)
}

func (e *scriptEnv) childNodeMethods(p *js.Object) {
	// before, after and replaceWith put the nodes where the first sibling
	// that isn't one of them is (the DOM's viable siblings).
	e.method(p, "before", func(n *dom.Node, c js.Call) any {
		par := n.Parent
		if par == nil {
			return js.Undefined
		}
		in := e.argNodes(c)
		prev := n.Prev
		for prev != nil && in[prev] {
			prev = prev.Prev
		}
		node := e.nodesArg(c)
		ref := par.FirstChild
		if prev != nil {
			ref = prev.Next
		}
		e.insert(par, node, ref)
		return js.Undefined
	})
	e.method(p, "after", func(n *dom.Node, c js.Call) any {
		par := n.Parent
		if par == nil {
			return js.Undefined
		}
		in := e.argNodes(c)
		next := n.Next
		for next != nil && in[next] {
			next = next.Next
		}
		e.insert(par, e.nodesArg(c), next)
		return js.Undefined
	})
	e.method(p, "replaceWith", func(n *dom.Node, c js.Call) any {
		par := n.Parent
		if par == nil {
			return js.Undefined
		}
		in := e.argNodes(c)
		next := n.Next
		for next != nil && in[next] {
			next = next.Next
		}
		node := e.nodesArg(c)
		if n.Parent != par { // (it was one of them)
			e.insert(par, node, next)
			return js.Undefined
		}
		if name, msg := preInsert(par, node, n, true); name != "" {
			panic(e.domErr(name, "Failed to execute 'replaceWith' on 'Element': "+msg))
		}
		after := n.Next
		if after == node {
			after = node.Next
		}
		par.RemoveChild(n)
		e.insert(par, node, after)
		return js.Undefined
	})
}

// setupParent is ParentNode's members (elements, documents, fragments):
// children and queries.
func (e *scriptEnv) setupParent(p *js.Object) {
	e.acc(p, "children", func(n *dom.Node) any { return e.live(n, "HTMLCollection", "children", true, elements) }, nil)
	e.acc(p, "childElementCount", func(n *dom.Node) any { return len(elements(n)) }, nil)
	e.acc(p, "firstElementChild", func(n *dom.Node) any {
		if es := elements(n); len(es) > 0 {
			return es[0]
		}
		return nil
	}, nil)
	e.acc(p, "lastElementChild", func(n *dom.Node) any {
		if es := elements(n); len(es) > 0 {
			return es[len(es)-1]
		}
		return nil
	}, nil)
	e.method(p, "querySelector", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "querySelector", "Document", 1)
		arg := c.Arg(0).String()
		cs := e.selectors(arg)
		k := queryKey{n, 'q', arg}
		if ns, ok := e.queried(k); ok {
			if len(ns) == 0 {
				return (*dom.Node)(nil)
			}
			return ns[0]
		}
		var found *dom.Node
		n.Walk(func(x *dom.Node) bool {
			if found != nil {
				return false
			}
			if x != n && x.Type == dom.ElementNode && css.MatchesAnyIn(cs, x, n) {
				found = x
			}
			return found == nil
		})
		if found != nil {
			e.keep(k, cs, []*dom.Node{found})
		} else {
			e.keep(k, cs, []*dom.Node{})
		}
		return found
	})
	e.method(p, "querySelectorAll", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "querySelectorAll", "Document", 1)
		arg := c.Arg(0).String()
		cs := e.selectors(arg)
		k := queryKey{n, 'a', arg}
		if ns, ok := e.queried(k); ok {
			return ns
		}
		ns := descendants(n, func(x *dom.Node) bool { return css.MatchesAnyIn(cs, x, n) })
		e.keep(k, cs, ns)
		return ns
	})
	e.method(p, "getElementsByTagName", func(n *dom.Node, c js.Call) any {
		q := c.Arg(0).String()
		lq := asciiLower(q)
		htmlDoc := n.IsHTMLDoc() // (then, wherever it's moved)
		return e.live(n, "HTMLCollection", "t:"+strconv.FormatBool(htmlDoc)+q, true, func(n *dom.Node) []*dom.Node {
			return descendants(n, func(x *dom.Node) bool {
				if q == "*" {
					return true
				}
				if htmlDoc && x.Namespace == "" {
					return x.QName() == lq
				}
				return x.QName() == q
			})
		})
	})
	// getElementsByTagNameNS(ns, local): "*" for either is any; "" or
	// null is no namespace.
	e.method(p, "getElementsByTagNameNS", func(n *dom.Node, c js.Call) any {
		ns := nsArg(c.Arg(0))
		local := c.Arg(1).String()
		return e.live(n, "HTMLCollection", "n:"+local+"\x00"+ns, true, func(n *dom.Node) []*dom.Node {
			return descendants(n, func(x *dom.Node) bool {
				return (ns == "*" || x.NamespaceURI() == ns) && (local == "*" || x.Tag == local)
			})
		})
	})
	e.method(p, "getElementsByClassName", func(n *dom.Node, c js.Call) any {
		arg := c.Arg(0).String()
		want, d := dom.ASCIIFields(arg), n.Doc()
		return e.live(n, "HTMLCollection", "c:"+arg, false, func(n *dom.Node) []*dom.Node {
			return descendants(n, func(x *dom.Node) bool {
				for _, w := range want {
					if !x.HasClass(w) && !(d.Quirks && slices.ContainsFunc(x.Classes(), func(c string) bool { return dom.LowerASCII(c) == dom.LowerASCII(w) })) {
						return false
					}
				}
				return len(want) > 0
			})
		})
	})
	e.method(p, "append", func(n *dom.Node, c js.Call) any {
		e.insert(n, e.nodesArg(c), nil)
		return js.Undefined
	})
	e.method(p, "prepend", func(n *dom.Node, c js.Call) any {
		e.insert(n, e.nodesArg(c), n.FirstChild)
		return js.Undefined
	})
	// moveBefore moves node to before child (null: the end), checked as
	// the DOM's "move" is; here a removal and an insertion, which keep what
	// moving would (an iframe's document: frames go with their element).
	e.method(p, "moveBefore", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "moveBefore", "Element", 2)
		node := e.argNode(c, 0)
		var child *dom.Node
		if !(c.Arg(1).IsNull() || c.Arg(1).IsUndefined()) {
			child = e.argNode(c, 1)
		}
		if name, msg := moveCheck(n, node, child); name != "" {
			panic(e.domErr(name, "Failed to execute 'moveBefore' on 'Element': "+msg))
		}
		if child == node {
			child = node.Next
		}
		e.moving = e.connected(node) && e.connected(n) // (custom elements that ask are told of a move)
		d := n.Doc()
		d.Moving = e.moving
		defer func() { e.moving, d.Moving = false, false }()
		if node.Parent != nil {
			node.Parent.RemoveChild(node)
		}
		e.mutOp++
		n.InsertBefore(node, child)
		if e.moving { // (a style element's sheet is made anew)
			node.WalkShadow(func(x *dom.Node) bool {
				if x.IsStyle() {
					e.styleSheetLoad(x, true)
				}
				return true
			})
		}
		return js.Undefined
	})
	// replaceChildren is the DOM's "replace all": checked first; the node
	// taken from another parent (its record there first); then what's
	// taken out here and what's put in, one record.
	e.method(p, "replaceChildren", func(n *dom.Node, c js.Call) any {
		node := e.nodesArg(c)
		// (A document is checked as if empty: its children are going.)
		at := n
		if n.Type == dom.DocumentNode {
			if node.Contains(n) {
				panic(e.domErr("HierarchyRequestError", "Failed to execute 'replaceChildren': The new child element contains the parent."))
			}
			at = dom.NewXMLDocument("application/xml").Root
		}
		if name, msg := preInsert(at, node, nil, false); name != "" {
			panic(e.domErr(name, "Failed to execute 'replaceChildren': "+msg))
		}
		if node.Type != dom.FragmentNode && node.Parent != nil && node.Parent != n {
			node.Parent.RemoveChild(node)
		}
		e.mutOp++
		n.RemoveChildren()
		e.insert(n, node, nil)
		return js.Undefined
	})
}

// setupElement is Element's and HTMLElement's members.
func (e *scriptEnv) setupElement(el, html *js.Object) {
	vm := e.vm
	e.childMethods(el)
	// Pointer capture: the pointer's moves and release go to n.
	// (the next pointer event takes it: Zero.takeCapture). The mouse is
	// the one pointer there is.
	pointer := func(c js.Call, what string) {
		if c.Len() == 0 {
			panic(e.vm.TypeError("Failed to execute '" + what + "' on 'Element': 1 argument required, but only 0 present."))
		}
		if e.vm.ToInteger(c.Arg(0)) != 1 {
			panic(e.domErr("NotFoundError", "Failed to execute '"+what+"' on 'Element': No active pointer with the given id is found."))
		}
	}
	e.method(el, "setPointerCapture", func(n *dom.Node, c js.Call) any {
		pointer(c, "setPointerCapture")
		if !n.Connected() {
			panic(e.domErr("InvalidStateError", "Failed to execute 'setPointerCapture' on 'Element': InvalidStateError"))
		}
		if e.z.held != 0 {
			e.capture = n
		}
		return js.Undefined
	})
	e.method(el, "releasePointerCapture", func(n *dom.Node, c js.Call) any {
		pointer(c, "releasePointerCapture")
		if e.capture == n {
			e.capture = nil
		}
		return js.Undefined
	})
	e.method(el, "hasPointerCapture", func(n *dom.Node, c js.Call) any {
		if c.Len() == 0 {
			pointer(c, "hasPointerCapture")
		}
		return e.capture == n && e.vm.ToInteger(c.Arg(0)) == 1
	})
	e.method(el, "remove", func(n *dom.Node, _ js.Call) any {
		if n.Parent != nil {
			e.takeOut(n, "Failed to execute 'remove' on 'Element': ")
		}
		return js.Undefined
	})
	e.acc(el, "tagName", func(n *dom.Node) any { return nodeName(n) }, nil)
	e.acc(el, "localName", func(n *dom.Node) any { return n.Tag }, nil)
	e.acc(el, "namespaceURI", func(n *dom.Node) any { return nsValue(n.NamespaceURI()) }, nil)
	e.acc(el, "prefix", func(n *dom.Node) any {
		if n.Prefix == "" {
			return nil
		}
		return n.Prefix
	}, nil)
	e.method(el, "getAttributeNames", func(n *dom.Node, _ js.Call) any {
		out := make([]any, len(n.Attrs))
		for i, a := range n.Attrs {
			out[i] = a.Name
		}
		return vm.ToValue(out)
	})
	e.setupAttrs(e.protos["Node"], el)
	reflect := func(o *js.Object, prop, attr string) {
		e.acc(o, prop, func(n *dom.Node) any { v, _ := attrValue(n, attr); return v },
			func(n *dom.Node, v js.Value) { n.SetAttr(attr, v.String()) })
	}
	reflectBool := func(o *js.Object, prop, attr string) {
		e.acc(o, prop, func(n *dom.Node) any {
			_, ok := attrValue(n, attr)
			return ok || attr == "async" && n.ForceAsync // a script's is forced till set
		},
			func(n *dom.Node, v js.Value) {
				if attr == "async" {
					n.ForceAsync = false
				}
				if v.Truthy() {
					n.SetAttr(attr, "")
				} else {
					n.RemoveAttr(attr)
				}
			})
	}

	reflect(el, "id", "id")
	reflect(el, "className", "class")
	reflect(el, "slot", "slot")
	// (The rest are zreflect.go's, on their interfaces: not HTMLElement's,
	// as pages and sanitizers test with "src" in el.)
	reflectBool(e.protos["HTMLScriptElement"], "async", "async")
	reflectBool(e.protos["HTMLInputElement"], "defaultChecked", "checked")
	reflectBool(e.protos["HTMLOptionElement"], "defaultSelected", "selected")
	// (<base>'s href is the engine's own: zreflect.go)
	e.acc(e.protos["HTMLBaseElement"], "href", func(n *dom.Node) any {
		v, ok := attrValue(n, "href")
		if !ok {
			if u := e.d.ownBase(); u != nil && e.docOf(n) == e.d.dom {
				return u.String()
			}
			return ""
		}
		return e.resolveFor(n, v)
	}, func(n *dom.Node, v js.Value) { n.SetAttr("href", v.String()) })
	// An iframe's own (on its interface's prototype).
	if ifr := e.protos["HTMLIFrameElement"]; ifr != nil {
		e.acc(ifr, "loading", func(n *dom.Node) any {
			if strings.EqualFold(n.Attr("loading"), "lazy") {
				return "lazy"
			}
			if strings.EqualFold(n.Attr("loading"), "eager") {
				return "eager"
			}
			return "auto"
		}, func(n *dom.Node, v js.Value) { n.SetAttr("loading", v.String()) })
		e.acc(ifr, "sandbox", func(n *dom.Node) any {
			o := vm.NewObjectWithProto(e.protos["DOMTokenList:sandbox"])
			e.bindNode(o, n)
			return o
		}, func(n *dom.Node, v js.Value) { n.SetAttr("sandbox", v.String()) })
	}
	form := e.protos["HTMLFormElement"]
	e.acc(form, "action", func(n *dom.Node) any {
		v, _ := attrValue(n, "action")
		if v == "" {
			return e.wrap(n).Object().Get("ownerDocument").Object().Get("URL")
		}
		return e.resolveFor(n, v)
	}, func(n *dom.Node, v js.Value) { n.SetAttr("action", v.String()) })
	e.acc(html, "nonce", func(n *dom.Node) any { return n.Nonce() }, func(n *dom.Node, v js.Value) { n.SetNonce(v.String()) })
	e.acc(html, "tabIndex", func(n *dom.Node) any {
		if v, ok := attrValue(n, "tabindex"); ok {
			if i, ok := parseHTMLInt(v); ok && i >= math.MinInt32 && i <= maxLong {
				return int(i)
			}
			if (n.Namespace == "svg" || n.Namespace == "math") && n.Tag != "a" {
				return -1
			}
		}
		switch n.Atom {
		case atom.A, atom.Area, atom.Button, atom.Frame, atom.Iframe, atom.Input, atom.Object, atom.Select, atom.Textarea:
			return 0 // (whether it takes the focus or not)
		}
		if ok, i := focusable(n); ok && i >= 0 && n.EditContext == nil && ceState(n) != "true" && ceState(n) != "plaintext-only" || n.Namespace == "svg" && n.Tag == "a" {
			return 0
		}
		return -1
	}, func(n *dom.Node, v js.Value) { n.SetAttr("tabindex", strconv.Itoa(int(toInt32(v.ToNumber())))) })
	for _, a := range []string{"colSpan", "rowSpan", "span", "start", "size", "cols", "maxLength", "minLength"} {
		attr := strings.ToLower(a)
		e.acc(html, a, func(n *dom.Node) any {
			v, _ := attrValue(n, attr)
			i, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				if attr == "colspan" || attr == "rowspan" || attr == "span" {
					return 1
				}
				return 0
			}
			return i
		}, func(n *dom.Node, v js.Value) { n.SetAttr(attr, strconv.Itoa(int(v.ToInteger()))) })
	}
	e.acc(html, "isContentEditable", func(n *dom.Node) any { return contentEditable(n) }, nil)
	e.acc(html, "contentEditable", func(n *dom.Node) any {
		v, ok := attrValue(n, "contenteditable")
		switch v = strings.ToLower(v); {
		case !ok:
			return "inherit"
		case v == "" || v == "true":
			return "true"
		case v == "false", v == "plaintext-only":
			return v
		}
		return "inherit"
	}, func(n *dom.Node, v js.Value) {
		switch s := strings.ToLower(v.String()); s {
		case "inherit":
			n.RemoveAttr("contenteditable")
		case "true", "false", "plaintext-only":
			n.SetAttr("contenteditable", s)
		default:
			panic(e.domErr("SyntaxError", "Failed to set the 'contentEditable' property on 'HTMLElement': The value provided ('"+
				v.String()+"') is not one of 'true', 'false', 'plaintext-only', or 'inherit'."))
		}
	})
	e.acc(html, "draggable", func(n *dom.Node) any {
		switch v, _ := attrValue(n, "draggable"); strings.ToLower(v) {
		case "true":
			return true
		case "false":
			return false
		}
		return n.Is(atom.Img) || n.Is(atom.A) && n.IsLink()
	}, func(n *dom.Node, v js.Value) {
		n.SetAttr("draggable", strconv.FormatBool(v.Truthy()))
	})

	// Markup.
	e.acc(el, "innerHTML", func(n *dom.Node) any {
		if n.Is(atom.Template) {
			if c := e.templateContent(n); !n.IsHTMLDoc() {
				return c.SerializeXML(false)
			} else {
				return c.HTML(false) // (its own document says how, wherever a script's put them)
			}
		}
		return markupOf(n, false)
	}, func(n *dom.Node, v js.Value) {
		const what = "set the 'innerHTML' property on 'Element'"
		f := e.markup(n, n, e.trustMarkup(n, orEmpty(v), "Element innerHTML", what), what)
		if n.Is(atom.Template) {
			n = e.templateContent(n) // a template's markup is its content's
		}
		n.RemoveChildren()
		n.InsertBefore(f, nil) // scripts in it don't run (but by a policy)
		e.runPlaced()
		e.scriptGiven(n)
	})
	e.acc(el, "outerHTML", func(n *dom.Node) any { return markupOf(n, true) }, func(n *dom.Node, v js.Value) {
		const what = "set the 'outerHTML' property on 'Element'"
		s := e.trustMarkup(n, orEmpty(v), "Element outerHTML", what)
		if p := n.Parent; p != nil {
			if p.Type == dom.DocumentNode {
				panic(e.domErr("NoModificationAllowedError", "Failed to set the 'outerHTML' property on 'Element': This element's parent is a Document, which may not be modified."))
			}
			f := e.markup(n, p, s, what)
			next := n.Next
			p.RemoveChild(n)
			p.InsertBefore(f, next)
			e.runPlaced()
		}
	})
	// lines is text as a fragment, its line breaks as <br>s.
	lines := func(n *dom.Node, v string) *dom.Node {
		f := n.Doc().NewFragment()
		v = strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\r", "\n")
		for i, line := range strings.Split(v, "\n") {
			if i > 0 {
				f.AppendChild(n.Doc().NewElement("br"))
			}
			if line != "" {
				f.AppendChild(n.Doc().NewText(line))
			}
		}
		return f
	}
	e.acc(html, "innerText", func(n *dom.Node) any { return e.renderedText(n) }, func(n *dom.Node, v js.Value) {
		s := v.String()
		if v.IsNull() {
			s = ""
		}
		if !strings.ContainsAny(s, "\r\n") {
			setText(n, s)
			return
		}
		f := lines(n, s)
		setText(n, "")
		n.AppendChild(f)
	})
	e.acc(html, "outerText", func(n *dom.Node) any { return e.renderedText(n) }, func(n *dom.Node, v js.Value) {
		p := n.Parent
		if p == nil {
			panic(e.domErr("NoModificationAllowedError", "Failed to set the 'outerText' property on 'HTMLElement': The element has no parent."))
		}
		// Its text in its place, line breaks as <br>s, and joined to
		// what's beside it.
		s := ""
		if !v.IsNull() {
			s = v.String()
		}
		f := lines(n, s)
		if f.FirstChild == nil {
			f.AppendChild(n.Doc().NewText(""))
		}
		prev, next := n.Prev, n.Next
		p.InsertBefore(f, n)
		p.RemoveChild(n)
		join := func(t *dom.Node) { // (what's after t, into it)
			if t != nil && t.Type == dom.TextNode && t.Next != nil && t.Next.Type == dom.TextNode {
				t.ReplaceData(dom.Len16(t.Data), 0, t.Next.Data)
				p.RemoveChild(t.Next)
			}
		}
		if next != nil && next.Parent == p {
			join(next.Prev)
		}
		if prev != nil && prev.Parent == p {
			join(prev)
		}
	})
	adjacent := func(n *dom.Node, where string, add *dom.Node) {
		switch where {
		case "beforebegin":
			if n.Parent != nil {
				e.insert(n.Parent, add, n)
			}
		case "afterbegin":
			e.insert(n, add, n.FirstChild)
		case "beforeend":
			e.insert(n, add, nil)
		case "afterend":
			if n.Parent != nil {
				e.insert(n.Parent, add, n.Next)
			}
		}
	}
	// place reads the first argument of insertAdjacentHTML and its like.
	place := func(c js.Call, method string) string {
		where := dom.LowerASCII(c.Arg(0).String())
		switch where {
		case "beforebegin", "afterbegin", "beforeend", "afterend":
			return where
		}
		panic(e.domErr("SyntaxError", "Failed to execute '"+method+"' on 'Element': The value provided ('"+c.Arg(0).String()+"') is not one of 'beforeBegin', 'afterBegin', 'beforeEnd', or 'afterEnd'."))
	}
	e.method(el, "insertAdjacentHTML", func(n *dom.Node, c js.Call) any {
		const what = "execute 'insertAdjacentHTML' on 'Element'"
		ctx, s := n, e.trustMarkup(n, c.Arg(1), "Element insertAdjacentHTML", what)
		where := place(c, "insertAdjacentHTML")
		if where == "beforebegin" || where == "afterend" {
			if ctx = n.Parent; ctx == nil || ctx.Type == dom.DocumentNode {
				panic(e.domErr("NoModificationAllowedError", "Failed to "+what+": The element has no parent."))
			}
		}
		f := e.markup(n, ctx, s, what)
		// Scripts from markup don't run: mark them as having run.
		f.Walk(func(x *dom.Node) bool {
			if x.IsScript() && x.Started {
				e.ran[x] = true
			}
			return true
		})
		adjacent(n, where, f)
		e.ttRan, e.sheetsPut = nil, nil // (they've been told of)
		return js.Undefined
	})
	e.method(el, "insertAdjacentElement", func(n *dom.Node, c js.Call) any {
		k := e.argNode(c, 1)
		if k.Type != dom.ElementNode {
			panic(e.vm.TypeError("Failed to execute 'insertAdjacentElement' on 'Element': parameter 2 is not of type 'Element'."))
		}
		where := place(c, "insertAdjacentElement")
		if n.Parent == nil && (where == "beforebegin" || where == "afterend") {
			return nil
		}
		adjacent(n, where, k)
		return k
	})
	e.method(el, "insertAdjacentText", func(n *dom.Node, c js.Call) any {
		adjacent(n, place(c, "insertAdjacentText"), e.docOf(n).NewText(c.Arg(1).String()))
		return js.Undefined
	})
	// Selectors.
	e.method(el, "matches", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "matches", "Element", 1)
		return css.MatchesAnyIn(e.selectors(c.Arg(0).String()), n, n)
	})
	el.Set("webkitMatchesSelector", el.Get("matches"))
	el.Set("msMatchesSelector", el.Get("matches"))
	e.method(el, "closest", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "closest", "Element", 1)
		cs := e.selectors(c.Arg(0).String())
		for x := n; x != nil && x.Type == dom.ElementNode; x = x.Parent {
			if css.MatchesAnyIn(cs, x, n) {
				return x
			}
		}
		return nil
	})
	// classList, dataset, style.
	e.setupTokenList()
	// (Each the same object, every time it's asked for.)
	e.acc(el, "classList", func(n *dom.Node) any {
		return e.same(n, "classList", func() *js.Object {
			o := vm.NewDynamicObject(&tokenIndex{e, n, "class"}, e.protos["DOMTokenList"])
			e.bindNode(o, n)
			return o
		})
	}, func(n *dom.Node, v js.Value) { n.SetAttr("class", v.String()) })
	for _, a := range []struct{ prop, attr string }{{"part", "part"}, {"relList", "rel"}} {
		e.acc(el, a.prop, func(n *dom.Node) any {
			return e.same(n, a.prop, func() *js.Object {
				o := vm.NewDynamicObject(&tokenIndex{e, n, a.attr}, e.protos["DOMTokenList:"+a.attr])
				e.bindNode(o, n)
				return o
			})
		}, func(n *dom.Node, v js.Value) { n.SetAttr(a.attr, v.String()) })
	}
	for _, p := range []*js.Object{html, e.protos["SVGElement"], e.protos["MathMLElement"]} {
		e.acc(p, "dataset", func(n *dom.Node) any {
			return e.same(n, "dataset", func() *js.Object { return e.branded(vm.NewDynamicObject(&dataset{e, n}, nil), "DOMStringMap") })
		}, nil)
	}
	for _, p := range []*js.Object{html, e.protos["SVGElement"], e.protos["MathMLElement"]} {
		e.acc(p, "style", func(n *dom.Node) any {
			return e.same(n, "style", func() *js.Object {
				return e.branded(vm.NewDynamicObject(&inlineStyle{e: e, src: inlineSrc(e, n), parent: js.Undefined}, nil), "CSSStyleDeclaration")
			})
		}, func(n *dom.Node, v js.Value) { n.SetAttr("style", v.String()) })
	}
	// Where it is (laid out first, if need be).
	e.setupGeometry(el, html)
	// Focus and clicks.
	// hidden is "until-found" too.
	e.acc(html, "hidden", func(n *dom.Node) any {
		v, ok := attrValue(n, "hidden")
		if strings.EqualFold(v, "until-found") {
			return "until-found"
		}
		return ok
	}, func(n *dom.Node, v js.Value) {
		switch {
		case v.IsString() && strings.EqualFold(v.String(), "until-found"):
			n.SetAttr("hidden", "until-found")
		case v.Truthy():
			n.SetAttr("hidden", "")
		default:
			n.RemoveAttr("hidden")
		}
	})
	e.method(html, "focus", func(n *dom.Node, c js.Call) any {
		still, visible := false, true
		if o := c.Arg(0).Object(); o != nil {
			still = o.Get("preventScroll").Truthy()
			if v := o.Get("focusVisible"); !v.IsUndefined() {
				visible = v.Truthy()
			}
		}
		if n.Is(atom.Label) && n.Namespace == "" {
			e.z.scriptStyled()
			if ok, _ := focusable(n); !ok || !showsFor(n) {
				if n = labelControl(n); n == nil {
					return js.Undefined // (one that can't have it gives it to its control)
				}
			}
		}
		e.envOf(n).z.focusOn(n, !still, visible)
		return js.Undefined
	})
	e.method(html, "blur", func(n *dom.Node, _ js.Call) any {
		z := e.envOf(n).z
		if f := z.frameFocus; f != nil && f.el == n {
			z.setFrameFocus(nil)
		}
		if f := z.focusEl; f != nil && retarget(f, n) == n { // (it, or what's in its shadow tree)
			z.scriptFocus(nil)
		}
		return js.Undefined
	})
	e.method(html, "click", func(n *dom.Node, _ js.Call) any {
		e.envOf(n).z.scriptClick(n)
		return js.Undefined
	})
	e.acc(html, "offsetParent", func(n *dom.Node) any {
		if _, ok := e.rect(n); !ok {
			return nil // (not shown)
		}
		if p := offsetParent(n); p != nil {
			return p
		}
		return nil
	}, nil)
}

// --------------------------------------------------------- classList --

func (e *scriptEnv) setupTokenList() {
	tl := e.ctor("DOMTokenList", nil)
	e.tokenList(tl, "class")
	// iterable<DOMString>: as an array of its tokens.
	arr := e.vm.Global().Get("Array").Object().Get("prototype").Object()
	for _, k := range []string{"forEach", "entries", "keys", "values"} {
		tl.Define(k, arr.Get(k), js.Default)
	}
	tl.DefineKey(e.vm.WellKnownSymbol("iterator").Key(), arr.Get("values"), js.Writable|js.Configurable)
	// part and relList: DOMTokenLists over other attributes.
	for _, a := range []string{"part", "rel", "sandbox", "for", "sizes", "blocking", "controlslist"} {
		e.protos["DOMTokenList:"+a] = e.vm.NewObjectWithProto(e.protos["DOMTokenList"])
		e.tokenList(e.protos["DOMTokenList:"+a], a)
	}
}

// tokenList is a DOMTokenList's members, over attribute attr.
func (e *scriptEnv) tokenList(p *js.Object, attr string) {
	vm := e.vm
	classes := func(n *dom.Node) []string { return tokensOf(n.Attr(attr)) }
	set := func(n *dom.Node, cs []string) { n.SetAttr(attr, strings.Join(cs, " ")) }
	has := func(cs []string, c string) int {
		for i, x := range cs {
			if x == c {
				return i
			}
		}
		return -1
	}
	// check throws for tokens that aren't (empty, or with spaces); update
	// sets the attribute to the token set (the DOM's "update steps": not
	// made, for none, if it wasn't there).
	check := func(method string, ts []string) {
		if name, msg := tokenInvalid(method, ts); name != "" {
			panic(e.domErr(name, msg))
		}
	}
	update := func(n *dom.Node, cs []string) {
		if !n.HasAttr(attr) && len(cs) == 0 {
			return
		}
		set(n, cs)
	}
	strs := func(c js.Call) []string {
		var out []string
		for _, a := range c.Args {
			out = append(out, a.String())
		}
		return out
	}
	e.acc(p, "length", func(n *dom.Node) any { return len(classes(n)) }, nil)
	e.acc(p, "value", func(n *dom.Node) any { return n.Attr(attr) }, func(n *dom.Node, v js.Value) { n.SetAttr(attr, v.String()) })
	e.method(p, "item", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "item", "DOMTokenList", 1)
		cs := classes(n)
		i := c.Arg(0).ToInteger()
		if i < 0 || i >= int64(len(cs)) {
			return nil
		}
		return cs[i]
	})
	e.method(p, "contains", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "contains", "DOMTokenList", 1)
		return has(classes(n), c.Arg(0).String()) >= 0
	})
	e.method(p, "add", func(n *dom.Node, c js.Call) any {
		ts := strs(c)
		check("add", ts)
		cs := classes(n)
		for _, t := range ts {
			if has(cs, t) < 0 {
				cs = append(cs, t)
			}
		}
		update(n, cs)
		return js.Undefined
	})
	e.method(p, "remove", func(n *dom.Node, c js.Call) any {
		ts := strs(c)
		check("remove", ts)
		update(n, tokenWithout(classes(n), ts))
		return js.Undefined
	})
	e.method(p, "toggle", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "toggle", "DOMTokenList", 1)
		t := c.Arg(0).String()
		check("toggle", []string{t})
		forced, force := len(c.Args) > 1 && !c.Arg(1).IsUndefined(), c.Arg(1).Truthy()
		cs := classes(n)
		if i := has(cs, t); i >= 0 {
			if !forced || !force {
				update(n, append(cs[:i], cs[i+1:]...))
				return false
			}
			return true
		}
		if !forced || force {
			update(n, append(cs, t))
			return true
		}
		return false
	})
	e.method(p, "replace", func(n *dom.Node, c js.Call) any {
		e.needArgs(len(c.Args), "replace", "DOMTokenList", 2)
		t, u := c.Arg(0).String(), c.Arg(1).String()
		check("replace", []string{t, u})
		cs, ok := tokenReplace(classes(n), t, u)
		if !ok {
			return false
		}
		update(n, cs)
		return true
	})
	e.method(p, "toString", func(n *dom.Node, _ js.Call) any { return n.Attr(attr) })
	// supports: the tokens a rel or sandbox takes (Chrome's); other lists
	// have none to ask about.
	e.method(p, "supports", func(n *dom.Node, c js.Call) any {
		known := supportedTokens[attr]
		if attr == "rel" && !n.Is(atom.Link) {
			known = goRelTokens
		}
		if known == nil {
			panic(e.vm.TypeError("DOMTokenList has no supported tokens."))
		}
		return known[strings.ToLower(c.Arg(0).String())]
	})
	_ = vm
}

// tokenIndex is a DOMTokenList's indexed properties: its tokens, live.
type tokenIndex struct {
	e    *scriptEnv
	n    *dom.Node
	attr string
}

func (t *tokenIndex) tokens() []string { return tokensOf(t.n.Attr(t.attr)) }

func (t *tokenIndex) Get(k string) (js.Value, bool) {
	if i, ok := arrayIndex(k); ok {
		if ts := t.tokens(); i < len(ts) {
			return t.e.vm.ToValue(ts[i]), true
		}
	}
	return js.Undefined, false
}
func (t *tokenIndex) Set(string, js.Value) bool { return false }
func (t *tokenIndex) Has(k string) bool {
	i, ok := arrayIndex(k)
	return ok && i < len(t.tokens())
}
func (t *tokenIndex) Delete(k string) bool { return !t.Has(k) }
func (t *tokenIndex) Keys() []string {
	ts := t.tokens()
	out := make([]string, len(ts))
	for i := range ts {
		out[i] = strconv.Itoa(i)
	}
	return out
}

// dataset is an element's data-* attributes, by camel-cased name.
type dataset struct {
	e *scriptEnv
	n *dom.Node
}

func (d *dataset) Get(k string) (js.Value, bool) {
	name, ok := datasetAttr(k)
	if !ok {
		return js.Undefined, false
	}
	if v, ok := attrValue(d.n, name); ok {
		return d.e.vm.ToValue(v), true
	}
	return js.Undefined, false
}
func (d *dataset) Set(k string, v js.Value) bool {
	const pre = "Failed to set a named property '"
	name, ok := datasetAttr(k)
	if !ok {
		panic(d.e.domErr("SyntaxError", pre+k+"' on 'DOMStringMap': '"+k+"' is not a valid property name."))
	}
	if !validAttrName(name) {
		panic(d.e.domErr("InvalidCharacterError", pre+k+"' on 'DOMStringMap': '"+name+"' is not a valid attribute name."))
	}
	d.n.SetAttr(name, v.String())
	return true
}
func (d *dataset) Has(k string) bool {
	name, ok := datasetAttr(k)
	if ok {
		_, ok = attrValue(d.n, name)
	}
	return ok
}
func (d *dataset) Delete(k string) bool {
	if name, ok := datasetAttr(k); ok {
		d.n.RemoveAttr(name)
	}
	return true
}
func (d *dataset) Keys() []string {
	var out []string
	for _, a := range d.n.Attrs {
		if strings.HasPrefix(a.Name, "data-") {
			out = append(out, camel(a.Name[5:]))
		}
	}
	return out
}

// ------------------------------------------------------------- style --

// inlineStyle is a CSSStyleDeclaration: an element's style attribute,
// or a rule's declarations (zstyledecl.go).
type inlineStyle struct {
	e   *scriptEnv
	src styleSrc
	// parent is its rule (parentRule), or null.
	parent js.Value
	extra  styleExtra
}

func (st *inlineStyle) blk() *style.Block { return st.src.block(st.e) }

func (st *inlineStyle) get(prop string) string { return st.blk().Get(prop) }

func (st *inlineStyle) set(prop, value, prio string) { st.src.set(st.e, prop, value, prio) }

// propName is a style property as scripts name it (backgroundColor,
// "background-color", cssFloat, --custom).
// cssName is a property name as declarations key it: lower case, but for
// custom properties (case-sensitive).
func cssName(k string) string {
	if strings.HasPrefix(k, "--") {
		return k
	}
	return strings.ToLower(k)
}

func propName(k string) string {
	switch {
	case k == "cssFloat":
		return "float"
	case strings.HasPrefix(k, "--"):
		return k
	case strings.Contains(k, "-"):
		return strings.ToLower(k)
	case strings.HasPrefix(k, "webkit"):
		return "-" + kebab(k)
	}
	return kebab(k)
}

// computedStyle is getComputedStyle's answer.
type computedStyle struct {
	e *scriptEnv
	n *dom.Node
	// pseudo is the pseudo-element of n's it's of, or ""
	pseudo string
	// typed: computedStyleMap's, which reads computed values (an auto
	// inset is auto), not resolved ones
	typed bool
	// loose: the editing commands', which tells of elements in no page too
	loose bool
	extra styleExtra
	// all are its names (with customs' in them)
	all     []string
	customs *style.Customs
}

func (cs *computedStyle) value(prop string) string {
	if cs.pseudo != "" {
		return cs.pseudoValue(prop)
	}
	if !cs.loose && !cs.n.Connected() {
		return "" // (what isn't in a page has no style)
	}
	cs.e.envOf(cs.n).z.scriptStyled()
	c := style.Of(cs.n)
	if c == nil {
		return ""
	}
	if strings.HasPrefix(prop, "--") {
		v, _ := c.Custom.Get(prop)
		return strings.TrimSpace(css.SerializeCustom(v))
	}
	prop = style.Physical(prop, c.LogicalDir()) // (a logical one's side's, an alias's)
	// Lengths from the layout read back unzoomed, as the style's do.
	zpx := func(f float32) string { return px32(f / c.EffectiveZoom()) }
	if cs.typed {
		if v, ok := cs.anchoredValue(c.Style, prop); ok {
			return v
		}
		if v, ok := style.TypedValue(c.Style, prop); ok {
			return v
		}
	}
	if v, ok := cs.insetValue(c, prop); ok {
		return v
	}
	if v, ok := cs.anchoredValue(c.Style, prop); ok {
		return v
	}
	if cs.n.Namespace == "svg" {
		if v, ok := cs.svgValue(c.Style, prop); ok {
			return v
		}
	}
	switch prop {
	case "width", "height":
		// The used size: the box's (its transforms left out), less its
		// padding and borders unless its box-sizing says they're in it.
		w, h, ok := cs.e.size(cs.n)
		if ok && (c.Display.Kind == style.DisplayInline || c.Display.Kind == style.DisplayRuby || c.Display.Kind == style.DisplayRubyText) {
			// (an inline box's lines have the size they have, whatever it says)
			if pg := cs.e.layoutOf(cs.n); pg != nil {
				b := pg.BoxOf(cs.n)
				ok = b == nil || b.Kind != layout.Inline && c.Display.Kind != style.DisplayRubyText
			}
		}
		ok = ok && !cs.e.envOf(cs.n).z.unshown()
		if !ok {
			// No box (display: none, or not in the document), or an
			// inline one: the computed value.
			v, _ := style.Value(c.Style, prop)
			return v
		}
		v, sides := w, [2]int{1, 3}
		if prop == "height" {
			v, sides = h, [2]int{0, 2}
		}
		if c.BoxSizing != "border-box" {
			cw, _ := cs.cbWidth()
			for _, i := range sides {
				v -= c.Padding[i].Resolve(cw) + borderUsed(c.Border[i])
			}
		}
		return zpx(max(0, v))
	case "transform", "transform-origin", "perspective-origin":
		// Percentages are of the border box.
		w, h, ok := cs.e.size(cs.n)
		if !ok && prop == "transform" && c.Display.Kind == style.DisplayNone {
			return "none" // (as Chrome has it: no box, no transform)
		}
		v, _ := style.ValueIn(c.Style, prop, w, h, ok)
		return v
	case "grid-template-columns", "grid-template-rows":
		// A grid's are its tracks as laid out, in px.
		if c.Display.Kind == style.DisplayGrid || c.Display.Kind == style.DisplayInlineGrid {
			cs.e.rect(cs.n) // laid out
			if z := cs.e.envOf(cs.n).z; z.page != nil {
				if b := z.page.BoxOf(cs.n); b != nil {
					if v := b.TrackText(prop == "grid-template-rows", zpx); v != "" {
						return v
					}
					if g := c.Grid; g != nil && (prop == "grid-template-rows" && g.Rows.Subgrid || prop != "grid-template-rows" && g.Columns.Subgrid) {
						return "none" // (not in a grid, it's no subgrid)
					}
				}
			}
		}
	case "min-width", "min-height":
		// auto is 0 but for flex and grid items.
		if v, _ := style.Value(c.Style, prop); v != "auto" || flexOrGridItem(cs.n) {
			return v
		}
		return "0px"
	case "margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left":
		// A percentage is of the containing block's width: in px.
		v, _ := style.Value(c.Style, prop)
		l := c.Margin
		if strings.HasPrefix(prop, "padding") {
			l = c.Padding
		}
		if i := map[byte]int{'t': 0, 'r': 1, 'b': 2, 'l': 3}[prop[strings.IndexByte(prop, '-')+1]]; l[i].HasPct() {
			cs.e.rect(cs.n) // (laid out)
			var b *layout.Box
			pg := cs.e.layoutOf(cs.n)
			if pg != nil {
				b = pg.BoxOf(cs.n)
			}
			if b == nil || b.Kind == layout.Inline {
				return v
			}
			if c.Position == "absolute" || c.Position == "fixed" {
				w, _ := pg.PctBase(b)
				return zpx(l[i].Resolve(w))
			}
			if cw, ok := cs.cbWidth(); ok {
				return zpx(l[i].Resolve(cw))
			}
		} else if v == "auto" {
			// What auto came to, for a box that isn't inline.
			cs.e.rect(cs.n) // (laid out)
			if pg := cs.e.layoutOf(cs.n); pg != nil {
				if b := pg.BoxOf(cs.n); b != nil && b.Kind != layout.Inline && b.Kind != layout.Text {
					if cw, ok := cs.cbWidth(); ok && i == 1 && b.W > cw && c.Position != "absolute" && c.Position != "fixed" {
						return zpx(cw - b.W - b.M[3]) // (it overflows)
					}
					return zpx(b.M[i])
				}
			}
		}
		return v
	case "margin", "padding", "inset":
		var vs [4]string
		for i, side := range [4]string{"top", "right", "bottom", "left"} {
			if prop != "inset" {
				side = prop + "-" + side
			}
			vs[i] = cs.value(side)
		}
		return sides4(vs[0], vs[1], vs[2], vs[3])
	}
	v, ok := style.Value(c.Style, prop)
	if prop == "content" && v == "none" {
		return "normal" // (none is for ::before and ::after)
	}
	if !ok {
		// (a shorthand: from its longhands' values)
		v, _ = style.ShorthandValue(prop, c.LogicalDir(), cs.value)
	}
	return v
}

// sides4 is four sides' values as a shorthand gives them.
func sides4(t, r, b, l string) string {
	switch {
	case l != r:
		return t + " " + r + " " + b + " " + l
	case b != t:
		return t + " " + r + " " + b
	case r != t:
		return t + " " + r
	}
	return t
}

// flexOrGridItem says whether n's box is a flex or grid container's item.
func flexOrGridItem(n *dom.Node) bool {
	p := dom.FlatParentElement(n)
	if p == nil {
		return false
	}
	c := style.Of(p)
	if c == nil {
		return false
	}
	for a := p; a != nil; a = dom.FlatParentElement(a) {
		if s := style.Of(a); s != nil && s.Display.Kind == style.DisplayNone {
			return false // (nothing's laid out there)
		}
	}
	switch c.Display.Kind {
	case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid:
		return true
	}
	return false
}

// cbWidth is the width of the box n's percentages of width are of: its
// parent's content box (its containing block, for what's in flow).
func (cs *computedStyle) cbWidth() (float32, bool) {
	if pg := cs.e.layoutOf(cs.n); pg != nil {
		if b := pg.BoxOf(cs.n); b != nil {
			if w, ok := b.AreaWidth(); ok {
				return w, true
			}
		}
	}
	p := dom.FlatParentElement(cs.n)
	if p == nil {
		return 0, false
	}
	w, _, ok := cs.e.size(p)
	c := style.Of(p)
	if !ok || c == nil {
		return 0, false
	}
	b := c.Border[1].Width + c.Border[3].Width
	pad := c.Padding[1].Resolve(0) + c.Padding[3].Resolve(0)
	return max(0, w-b-pad), true
}

func px32(f float32) string { return style.Num(float64(f)) + "px" }

// names are the properties it lists: every one with a name, and the
// custom properties the element has.
func (cs *computedStyle) names() []string {
	if cs.pseudo == noPseudo || !cs.loose && !cs.n.Connected() {
		return nil
	}
	all := style.ComputedNames()
	cs.e.envOf(cs.n).z.scriptStyled()
	c := style.Of(cs.n)
	if c == nil || c.Custom == nil || cs.pseudo != "" {
		return all
	}
	if cs.customs != c.Custom {
		cs.customs = c.Custom
		var own []string
		c.Custom.Each(func(k string, _ []css.Token) { own = append(own, k) })
		slices.Sort(own)
		cs.all = append(all[:len(all):len(all)], own...)
	}
	return cs.all
}

// equalNodes is isEqualNode: the same kind of node, name, namespace,
// attributes (in any order) and data, with equal children in order.
func equalNodes(a, b *dom.Node) bool {
	if a.Type != b.Type || a.Data != b.Data || a.Tag != b.Tag {
		return false
	}
	switch a.Type {
	case dom.ElementNode:
		if a.Namespace != b.Namespace || a.Prefix != b.Prefix || len(a.Attrs) != len(b.Attrs) {
			return false
		}
		for _, x := range a.Attrs {
			i := b.AttrIndexNS(x.NS, x.Local())
			if i < 0 || b.Attrs[i].Value != x.Value {
				return false
			}
		}
	case dom.DoctypeNode:
		if a.Attr("public") != b.Attr("public") || a.Attr("system") != b.Attr("system") {
			return false
		}
	}
	x, y := a.FirstChild, b.FirstChild
	for ; x != nil && y != nil; x, y = x.Next, y.Next {
		if !equalNodes(x, y) {
			return false
		}
	}
	return x == nil && y == nil
}

// validElementName is the DOM's "valid element local name": one that
// starts with an ASCII letter has no whitespace, NUL, / or >; any other
// starts with :, _ or a non-ASCII character and goes on with ASCII
// letters and digits, -, ., :, _ or non-ASCII. (createElement throws for
// others: a page's old IE path, createElement('<iframe name="x">'),
// is meant to throw and take its fallback.)
func validElementName(s string) bool {
	if s == "" {
		return false
	}
	c := s[0]
	if c|0x20 >= 'a' && c|0x20 <= 'z' {
		return !strings.ContainsAny(s, "\t\n\f\r /\x00>")
	}
	for i, r := range s {
		switch {
		case r >= 0x80, r == ':', r == '_':
		case i > 0 && (r|0x20 >= 'a' && r|0x20 <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.'):
		default:
			return false
		}
	}
	return true
}

// nsArg is a namespace argument (DOMString?): "" for null.
func nsArg(v js.Value) string {
	if v.IsNull() || v.IsUndefined() {
		return ""
	}
	return v.String()
}

// nsValue is namespace URI ns for scripts: null for "".
func nsValue(ns string) any {
	if ns == "" {
		return nil
	}
	return ns
}

func asciiUpper(s string) string {
	b := []byte(s)
	for j := range b {
		if b[j] >= 'a' && b[j] <= 'z' {
			b[j] -= 'a' - 'A'
		}
	}
	return string(b)
}

// validNSPrefix is the DOM's "valid namespace prefix".
func validNSPrefix(s string) bool {
	return s != "" && !strings.ContainsAny(s, "\t\n\f\r \x00/>")
}

// firstBad is the character that first makes s not a name (valid says
// which are).
func firstBad(s string, valid func(string) bool) string {
	for i, r := range s {
		if !valid(s[:i+utf8.RuneLen(r)]) {
			return string(r)
		}
	}
	return s
}

// validateNS is the DOM's "validate and extract" of namespace ns and
// qualified name q, for an element or (attr) an attribute: the
// namespace ("" none), prefix and local name, or a DOMException thrown
// for method (as "Failed to execute 'm' on 'I'").
func (e *scriptEnv) validateNS(where string, ns, q string, attr bool) (string, string, string) {
	prefix, local := "", q
	if i := strings.IndexByte(q, ':'); i >= 0 {
		prefix, local = q[:i], q[i+1:]
		if !validNSPrefix(prefix) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute "+where+": The qualified name provided ('"+q+"') contains the invalid character '"+firstBad(prefix, validNSPrefix)+"'."))
		}
	}
	if valid := map[bool]func(string) bool{true: validAttrName, false: validElementName}[attr]; !valid(local) {
		panic(e.domErr("InvalidCharacterError", "Failed to execute "+where+": The qualified name provided ('"+q+"') contains the invalid character '"+firstBad(local, valid)+"'."))
	}
	bad := func(msg string) {
		panic(e.domErr("NamespaceError", "Failed to execute "+where+": "+msg))
	}
	switch {
	case prefix != "" && ns == "":
		bad("The namespace URI provided ('') is not valid for the qualified name provided ('" + q + "').")
	case prefix == "xml" && ns != dom.NSXML:
		bad("The qualified name provided ('" + q + "') has an 'xml' prefix, but the namespace URI provided ('" + ns + "') is not '" + dom.NSXML + "'.")
	case (q == "xmlns" || prefix == "xmlns") && ns != dom.NSXMLNS:
		bad("The qualified name provided ('" + q + "') contains the prefix 'xmlns', but the namespace URI provided ('" + ns + "') is not '" + dom.NSXMLNS + "'.")
	case ns == dom.NSXMLNS && q != "xmlns" && prefix != "xmlns":
		bad("The namespace URI provided ('" + ns + "') is '" + dom.NSXMLNS + "', but the qualified name provided ('" + q + "') has neither the 'xmlns' prefix nor is it 'xmlns'.")
	}
	return ns, prefix, local
}

// validAttrName is the DOM's "valid attribute local name": not empty, and
// no whitespace, NUL, /, = or >.
func validAttrName(s string) bool {
	return s != "" && !strings.ContainsAny(s, "\t\n\f\r /\x00=>")
}

// anchoredValue is the value of length property prop when it has
// anchor() or anchor-size() in it: as the box was laid out with it
// resolved, or (not anchor positioned) its fallback, or its initial
// value.
func (cs *computedStyle) anchoredValue(s *style.Style, prop string) (string, bool) {
	at := func(st *style.Style) *style.Length {
		switch prop {
		case "top", "right", "bottom", "left":
			return &st.Inset[map[string]int{"top": 0, "right": 1, "bottom": 2, "left": 3}[prop]]
		case "margin-top", "margin-right", "margin-bottom", "margin-left":
			return &st.Margin[map[string]int{"margin-top": 0, "margin-right": 1, "margin-bottom": 2, "margin-left": 3}[prop]]
		case "min-width":
			return &st.MinWidth
		case "min-height":
			return &st.MinHeight
		case "max-width":
			return &st.MaxWidth
		case "max-height":
			return &st.MaxHeight
		}
		return nil
	}
	l := at(s)
	if l == nil || !l.HasAnchor() {
		return "", false
	}
	cs.e.rect(cs.n) // (laid out)
	if pg := cs.e.layoutOf(cs.n); pg != nil {
		if b := pg.BoxOf(cs.n); b != nil && b.AnchorStyle() != nil {
			v, _ := style.Value(b.AnchorStyle(), prop)
			return cs.minAuto(prop, v), true
		}
	}
	r, ok := l.Anchored(func(style.AnchorRef) (float32, bool) { return 0, false })
	c := *s
	if !ok {
		r = style.Length{Kind: style.Auto}
		switch prop {
		case "max-width", "max-height":
			r = style.Length{Kind: style.None}
		case "margin-top", "margin-right", "margin-bottom", "margin-left":
			r = style.Length{}
		}
	}
	*at(&c) = r
	v, _ := style.Value(&c, prop)
	return cs.minAuto(prop, v), true
}

// minAuto is min-width's or min-height's value v as getComputedStyle
// gives it: auto is 0 but for flex and grid items.
func (cs *computedStyle) minAuto(prop, v string) string {
	if (prop == "min-width" || prop == "min-height") && v == "auto" && !flexOrGridItem(cs.n) {
		return "0px"
	}
	return v
}

// insetValue is a positioned box's inset prop (top, right, bottom, left)
// as laid out: the value of the style it was laid out with (a position
// fallback's), in px. An auto one of an absolutely positioned box is its
// used length, and a relatively positioned one's the other side's, turned
// round; a sticky one's stays auto.
func (cs *computedStyle) insetValue(c *style.Computed, prop string) (string, bool) {
	i, ok := map[string]int{"top": 0, "right": 1, "bottom": 2, "left": 3}[prop]
	if !ok || cs.typed || !c.Positioned() {
		return "", false
	}
	cs.e.rect(cs.n) // (laid out)
	pg := cs.e.layoutOf(cs.n)
	if pg == nil {
		return "", false
	}
	b := pg.BoxOf(cs.n)
	if b == nil {
		return "", false
	}
	s := c.Style
	if a := b.AnchorStyle(); a != nil {
		s = a
	}
	zpx := func(f float32) string { return px32(f / c.EffectiveZoom()) }
	abs := c.Position == "absolute" || c.Position == "fixed"
	if abs && s.Inset[i].IsAuto() {
		used, ok := pg.UsedInsets(b)
		if !ok {
			return "", false
		}
		return zpx(used[i]), true
	}
	w, h := pg.PctBase(b)
	// used is side i's length, if it has one.
	used := func(i int) (float32, bool) {
		l, of := s.Inset[i], w
		if i%2 == 0 {
			of = h
		}
		if l.IsAuto() || l.HasPct() && of < 0 {
			return 0, false
		}
		return l.Resolve(of), true
	}
	v, ok := used(i)
	if !ok && c.Position == "relative" {
		v, _ = used((i + 2) % 4)
		v, ok = 0-v, true
	}
	if !ok {
		return "", false
	}
	return zpx(v), true
}

// takeOut removes n from its parent, for a script. What's told as it goes (a
// frame in it that's going) may have moved it elsewhere meanwhile.
func (e *scriptEnv) takeOut(n *dom.Node, failed string) {
	if !n.Parent.RemoveChild(n) {
		panic(e.domErr("NotFoundError", failed+"The node to be removed is no longer a child of this node. Perhaps it was moved in response to a mutation?"))
	}
}
