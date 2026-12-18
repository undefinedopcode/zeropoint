//go:build sobek

package web

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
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

// nodeRef is how a wrapper holds its node (sobek keeps Go pointers as they
// are).
type nodeRef struct{ n *dom.Node }

// wrap is n's wrapper.
func (e *scriptEnv) wrap(n *dom.Node) sobek.Value {
	if n == nil {
		return sobek.Null()
	}
	if o, ok := e.wrappers[n]; ok {
		return o
	}
	o := e.vm.CreateObject(e.protoFor(n))
	e.bindNode(o, n)
	// (A proxy has no host value of its own: its target's found by the
	// symbol, through it.)
	proxied := func() {
		o.DefineDataPropertySymbol(e.nodeSym, e.vm.ToValue(nodeRef{n}), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	}
	switch {
	case n.Is(atom.Form) && n.Namespace == "":
		proxied()
		o = e.formProxy(o, n)
	case n == e.d.dom.Root:
		proxied()
		o = e.lastNamed(o, func(k string) sobek.Value { return e.named(e.namedIdx().doc[k], "HTMLCollection") })
	case n.Type == dom.DocumentNode && n.Doc() != nil && n == n.Doc().Root && e.docOwner(n.Doc()) != e && e.docOwner(n.Doc()) != nil:
		// another window's document: its named elements
		x := e.docOwner(n.Doc())
		proxied()
		o = e.lastNamed(o, func(k string) sobek.Value { return e.named(x.namedIdx().doc[k], "HTMLCollection") })
	}
	e.wrappers[n] = o
	return o
}

// same is n's object for name ([SameObject]: its classList, style…),
// made by mk the first time.
func (e *scriptEnv) same(n *dom.Node, name string, mk func() *sobek.Object) *sobek.Object {
	k := sameKey{n, name}
	if o := e.sameObjs[k]; o != nil {
		return o
	}
	if e.sameObjs == nil {
		e.sameObjs = map[sameKey]*sobek.Object{}
	}
	o := mk()
	e.sameObjs[k] = o
	return o
}

type sameKey struct {
	n    *dom.Node
	name string
}

// bindNode makes o n's: nodeOf(o) is n. (Its host value; or, for an
// object of a kind that can't have one, a symbol's.)
func (e *scriptEnv) bindNode(o *sobek.Object, n *dom.Node) {
	if !o.SetHost(n) {
		o.DefineDataPropertySymbol(e.nodeSym, e.vm.ToValue(nodeRef{n}), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	}
}

// nodeOf is the node a wrapper is for (nil: not a node).
func (e *scriptEnv) nodeOf(v sobek.Value) *dom.Node {
	o, ok := v.(*sobek.Object)
	if !ok || o == nil {
		return nil
	}
	if n, ok := o.Host().(*dom.Node); ok {
		return n
	}
	sv := o.GetSymbol(e.nodeSym)
	if sv == nil {
		return nil
	}
	r, ok := sv.Export().(nodeRef)
	if !ok {
		return nil
	}
	return r.n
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
	"p": "HTMLParagraphElement", "pre": "HTMLPreElement", "script": "HTMLScriptElement", "select": "HTMLSelectElement",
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
	"track": "HTMLTrackElement", "dir": "HTMLDirectoryElement", "font": "HTMLFontElement",
	"frame": "HTMLFrameElement", "frameset": "HTMLFrameSetElement", "marquee": "HTMLMarqueeElement", "param": "HTMLParamElement",
}

func (e *scriptEnv) protoFor(n *dom.Node) *sobek.Object {
	switch n.Type {
	case dom.DocumentNode:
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
type setter func(n *dom.Node, v sobek.Value)

func (e *scriptEnv) acc(o *sobek.Object, name string, get getter, set setter) {
	vm := e.vm
	g := vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.This)
		if n == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return e.value(get(n))
	})
	var s sobek.Value
	if set != nil {
		s = vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			n := e.nodeOf(c.This)
			if n == nil {
				panic(vm.NewTypeError("Illegal invocation"))
			}
			e.mutOp++
			set(n, c.Argument(0))
			return sobek.Undefined()
		})
	}
	o.DefineAccessorProperty(name, g, s, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
}

func (e *scriptEnv) method(o *sobek.Object, name string, f func(n *dom.Node, c sobek.FunctionCall) any) {
	o.Set(name, func(c sobek.FunctionCall) sobek.Value {
		n := e.nodeOf(c.This)
		if n == nil {
			panic(e.vm.NewTypeError("Illegal invocation"))
		}
		e.mutOp++
		return e.value(f(n, c))
	})
}

// expando sets a property of n's own, as assigning to one an element
// hasn't by the spec does (a shared accessor's setter for others).
func (e *scriptEnv) expando(n *dom.Node, name string, v sobek.Value) {
	if o, ok := e.wrap(n).(*sobek.Object); ok {
		o.DefineDataProperty(name, v, sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
}

// value is a Go result as JS: nodes wrapped, nil null.
func (e *scriptEnv) value(v any) sobek.Value {
	switch x := v.(type) {
	case nil:
		return sobek.Null()
	case sobek.Value:
		return x
	case *dom.Node:
		return e.wrap(x)
	case []*dom.Node:
		return e.list(x)
	case htmlColl:
		return e.listObj("HTMLCollection", x)
	case listOf:
		return e.listObj(x.kind, x.nodes)
	}
	return e.vm.ToValue(v)
}

// argNode is a node argument, or a TypeError.
// needArgs throws a TypeError if a call to iface's method got fewer than
// want arguments.
func (e *scriptEnv) needArgs(got int, method, iface string, want int) {
	if got < want {
		panic(e.vm.NewTypeError(argsMsg(got, method, iface, want)))
	}
}

func (e *scriptEnv) argNode(c sobek.FunctionCall, i int) *dom.Node {
	n := e.nodeOf(c.Argument(i))
	if n == nil {
		panic(e.vm.NewTypeError("parameter " + strconv.Itoa(i+1) + " is not of type 'Node'"))
	}
	return n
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
		panic(e.domErr("SyntaxError", "'"+s+"' is not a valid selector"))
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

type domError struct{ name, msg string }

func (d *domError) Error() string { return d.name + ": " + d.msg }

// insert puts c in n before ref, as a script does (running any script it
// brings, and noting the change).
func (e *scriptEnv) insert(n, c, ref *dom.Node) {
	if name, msg := preInsert(n, c, ref, false); name != "" {
		panic(e.domErr(name, "Failed to execute 'insertBefore' on 'Node': "+msg))
	}
	added := []*dom.Node{c}
	if c.Type == dom.FragmentNode {
		added = children(c)
	}
	n.InsertBefore(c, ref)
	for _, a := range added {
		e.inserted(a)
	}
}

// nodesArg is append()'s and before()'s arguments as one node (strings as
// text).
func (e *scriptEnv) nodesArg(c sobek.FunctionCall) *dom.Node {
	// (The DOM's "converting nodes into a node": strings as text; one
	// node as it is; more appended to a fragment, as appending checks.)
	var ns []*dom.Node
	for _, a := range c.Arguments {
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
func (e *scriptEnv) argNodes(c sobek.FunctionCall) map[*dom.Node]bool {
	m := map[*dom.Node]bool{}
	for _, a := range c.Arguments {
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
	for n.FirstChild != nil {
		n.RemoveChild(n.FirstChild)
	}
	if s != "" {
		n.AppendChild(n.Doc().NewText(s))
	}
}

func nodeName(n *dom.Node) string {
	switch n.Type {
	case dom.ElementNode:
		if n.Namespace == "" {
			return strings.ToUpper(n.Tag)
		}
		return n.Tag
	case dom.TextNode:
		if n.CDATA {
			return "#cdata-section"
		}
		return "#text"
	case dom.CommentNode:
		return "#comment"
	case dom.ProcessingInstructionNode:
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
func (e *scriptEnv) ctor(name string, parent *sobek.Object) *sobek.Object {
	vm := e.vm
	var p *sobek.Object
	if parent == nil {
		p = vm.NewObject()
	} else {
		p = vm.CreateObject(parent)
	}
	e.protos[name] = p
	f := vm.ToValue(func(c sobek.ConstructorCall) *sobek.Object {
		switch name {
		case "Text":
			return e.wrap(e.d.dom.NewText(c.Argument(0).String())).(*sobek.Object)
		case "Comment":
			return e.wrap(e.d.dom.NewComment(c.Argument(0).String())).(*sobek.Object)
		case "DocumentFragment":
			return e.wrap(e.d.dom.NewFragment()).(*sobek.Object)
		case "Document":
			// new Document(): an empty XML document, of the page's URL.
			d := dom.NewXMLDocument("application/xml")
			if e.d.url != nil {
				d.URL = e.d.url.String()
			}
			d.Plain = true
			return e.wrap(d.Root).(*sobek.Object)
		case "EventTarget":
			if c.This != nil {
				return c.This // its prototype new.target's: subclasses keep theirs
			}
			return vm.CreateObject(p)
		}
		if strings.HasPrefix(name, "HTML") && strings.HasSuffix(name, "Element") {
			return e.construct(c) // super() from a custom element's
		}
		panic(vm.NewTypeError("Illegal constructor"))
	}).(*sobek.Object)
	e.ifaceObject(name, f, p)
	return p
}

// ifaceObject makes f the interface object named name, with prototype p,
// as WebIDL defines one: its own name, a fixed prototype, and a global
// that isn't enumerable.
func (e *scriptEnv) ifaceObject(name string, f, p *sobek.Object) {
	vm := e.vm
	f.DefineDataProperty("name", vm.ToValue(name), sobek.FLAG_FALSE, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
	f.DefineDataProperty("prototype", p, sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	p.DefineDataProperty("constructor", f, sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
	vm.GlobalObject().DefineDataProperty(name, f, sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
}

// constant defines an interface's constant, on its prototype and its
// constructor, as WebIDL does (read-only, enumerable).
func (e *scriptEnv) constant(proto *sobek.Object, name string, v int) {
	proto.DefineDataProperty(name, e.vm.ToValue(v), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
	if c, ok := proto.Get("constructor").(*sobek.Object); ok {
		c.DefineDataProperty(name, e.vm.ToValue(v), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
	}
}

// setup makes the global objects: window, document and the DOM's
// interfaces, the timers, console, storage and the network.
func (e *scriptEnv) setup() {
	vm := e.vm
	e.captureReflect()
	builtins, _ := vm.RunString(`Object.getOwnPropertyNames(globalThis)`) // the language's own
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
	frag := e.ctor("DocumentFragment", node)
	e.ctor("ShadowRoot", frag)
	doc := e.ctor("Document", node)
	e.ctor("HTMLDocument", doc)
	el := e.ctor("Element", node)
	html := e.ctor("HTMLElement", el)
	e.ctor("SVGElement", el)
	for _, k := range svgIfaces {
		e.ctor(k.name, e.protos[k.parent])
	}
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
	e.ctor("MediaQueryList", target)
	e.setupNode(node, chars)
	e.setupParent(el)
	e.setupParent(doc)
	e.setupParent(frag)
	// A fragment's getElementById: the first element in it with the id.
	e.method(frag, "getElementById", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "getElementById", "DocumentFragment", 1)
		id := c.Argument(0).String()
		if id == "" {
			return nil
		}
		if x := n.Find(func(x *dom.Node) bool { return x != n && x.Type == dom.ElementNode && x.Attr("id") == id }); x != nil {
			return x
		}
		return nil
	})
	e.setupElement(el, html)
	e.setupShadow(el)
	e.setupForms()
	e.setupTables()
	e.setupDocument(doc)
	e.setupWindow(target)
	// on<type>: GlobalEventHandlers' on elements, documents and windows,
	// WindowEventHandlers' on windows.
	e.handlerProps(html, globalHandlers, elementHandlers)
	e.handlerProps(e.protos["SVGElement"], globalHandlers, elementHandlers)
	e.handlerProps(doc, globalHandlers, elementHandlers, "readystatechange visibilitychange fullscreenchange fullscreenerror pointerlockchange pointerlockerror freeze resume")
	e.handlerProps(vm.GlobalObject().Prototype(), globalHandlers, windowHandlers, "devicemotion deviceorientation deviceorientationabsolute gamepadconnected gamepaddisconnected")
	e.setupMediaQueryList()
	e.setupCustomElements()
	e.setupMutations()
	e.setupNet()
	e.vm.MarkBuiltin("prelude") // its functions are the browser's own
	e.setupReflection()
	e.setupMedia() // (before the prelude, which uses its operations)
	e.builtin("prelude", scriptPrelude)
	e.setupIntl()
	e.setupIDB()
	e.setupTracks()
	e.setupAnim()
	e.setupDevice()
	e.setupSW()
	e.setupSVG()
	e.setupCapture() // (before Web Audio, whose stream nodes need MediaStream)
	e.setupWebAudio()
	e.setupWebCodecs()
	e.setupRTC()
	e.finishInterfaces(builtins)
}

// finishInterfaces gives each of the platform's interfaces (the globals
// setup added, not the language's own) what WebIDL does: its prototype
// a Symbol.toStringTag of its name, and its constructor inheriting the
// constructor of the interface it extends (Object.getPrototypeOf(
// HTMLElement) === Element).
func (e *scriptEnv) finishInterfaces(builtins sobek.Value) {
	e.vm.MarkBuiltin("interfaces")
	if e.worker != nil {
		e.vm.GlobalObject().Set("__forWorker", true)
	}
	var made sobek.Value
	e.guardFor(scriptRunLimit, "interfaces", func() error {
		v, err := e.vm.RunScript("interfaces", scriptIfaces)
		made = v
		return err
	})
	e.setupEditing()
	e.setupFullscreen()
	e.setupNotifications()
	e.setupGamepads()
	e.setupSpeech()
	e.setupRecognition()
	e.setupCredentials()
	e.setupClipboard()
	if o, ok := made.(*sobek.Object); ok {
		e.rectCtor, e.rectList = o.Get("DOMRect"), o.Get("rectList")
	}
	e.vm.Set("__builtins", builtins)
	e.builtin("interfaces", `(function (old) {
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
    if (up && up !== Object.prototype && Object.getPrototypeOf(f) === Function.prototype && !had[up.constructor && up.constructor.name] &&
        Object.prototype.hasOwnProperty.call(up, "constructor") && typeof up.constructor === "function" && up.constructor.prototype === up) {
      Object.setPrototypeOf(f, up.constructor);
    }
  });
})(__builtins); delete globalThis.__builtins;`)
}

// setupNode is Node's and CharacterData's members.
func (e *scriptEnv) setupNode(node, chars *sobek.Object) {
	e.acc(node, "nodeType", func(n *dom.Node) any { return nodeType(n) }, nil)
	e.acc(node, "nodeName", func(n *dom.Node) any { return nodeName(n) }, nil)
	e.acc(node, "nodeValue", func(n *dom.Node) any {
		if n.IsCharacterData() {
			return n.Data
		}
		return nil
	}, func(n *dom.Node, v sobek.Value) {
		if n.IsCharacterData() {
			n.SetData(v.String())
		}
	})
	e.acc(node, "parentNode", func(n *dom.Node) any { return n.Parent }, nil)
	e.acc(node, "parentElement", func(n *dom.Node) any {
		if p := n.Parent; p != nil && p.Type == dom.ElementNode {
			return p
		}
		return nil
	}, nil)
	e.acc(node, "childNodes", func(n *dom.Node) any { return children(n) }, nil)
	e.acc(node, "firstChild", func(n *dom.Node) any { return n.FirstChild }, nil)
	e.acc(node, "lastChild", func(n *dom.Node) any { return n.LastChild }, nil)
	e.acc(node, "nextSibling", func(n *dom.Node) any { return n.Next }, nil)
	e.acc(node, "previousSibling", func(n *dom.Node) any { return n.Prev }, nil)
	e.acc(node, "ownerDocument", func(n *dom.Node) any {
		if n.Type == dom.DocumentNode {
			return nil
		}
		return e.docOf(n).Root
	}, nil)
	e.acc(node, "isConnected", func(n *dom.Node) any { return e.connected(n) }, nil)
	e.acc(node, "textContent", func(n *dom.Node) any {
		if n.Type == dom.DocumentNode {
			return nil
		}
		return n.TextContent()
	}, func(n *dom.Node, v sobek.Value) {
		s := ""
		if !sobek.IsNull(v) && !sobek.IsUndefined(v) {
			s = v.String()
		}
		setText(n, s)
	})
	e.acc(node, "baseURI", func(n *dom.Node) any { return e.resolve("") }, nil)
	e.method(node, "hasChildNodes", func(n *dom.Node, _ sobek.FunctionCall) any { return n.FirstChild != nil })
	e.method(node, "appendChild", func(n *dom.Node, c sobek.FunctionCall) any {
		k := e.argNode(c, 0)
		e.insert(n, k, nil)
		return k
	})
	e.method(node, "insertBefore", func(n *dom.Node, c sobek.FunctionCall) any {
		k := e.argNode(c, 0)
		e.insert(n, k, e.nodeOf(c.Argument(1)))
		return k
	})
	e.method(node, "removeChild", func(n *dom.Node, c sobek.FunctionCall) any {
		k := e.argNode(c, 0)
		if k.Parent != n {
			panic(e.domErr("NotFoundError", "the node to remove isn't a child"))
		}
		n.RemoveChild(k)
		return k
	})
	e.method(node, "replaceChild", func(n *dom.Node, c sobek.FunctionCall) any {
		nw, old := e.argNode(c, 0), e.argNode(c, 1)
		if name, msg := preInsert(n, nw, old, true); name != "" {
			panic(e.domErr(name, "Failed to execute 'replaceChild' on 'Node': "+msg))
		}
		next := old.Next
		if next == nw {
			next = nw.Next
		}
		n.RemoveChild(old)
		e.insert(n, nw, next)
		return old
	})
	e.method(node, "cloneNode", func(n *dom.Node, c sobek.FunctionCall) any {
		y := n.Clone(c.Argument(0).ToBoolean())
		if !e.inTemplate(n) { // (a template's contents are an inert document's)
			e.upgradeCloned(y)
		}
		return y
	})
	e.method(node, "contains", func(n *dom.Node, c sobek.FunctionCall) any { return n.Contains(e.nodeOf(c.Argument(0))) })
	e.method(node, "isSameNode", func(n *dom.Node, c sobek.FunctionCall) any { return n == e.nodeOf(c.Argument(0)) })
	e.method(node, "isEqualNode", func(n *dom.Node, c sobek.FunctionCall) any {
		o := e.nodeOf(c.Argument(0))
		return o != nil && equalNodes(n, o)
	})
	e.method(node, "getRootNode", func(n *dom.Node, c sobek.FunctionCall) any {
		composed := false
		if o, ok := c.Argument(0).(*sobek.Object); ok {
			if v := o.Get("composed"); v != nil {
				composed = v.ToBoolean()
			}
		}
		r := n.RootOf()
		for composed && r.IsShadowRoot() {
			r = r.Host().RootOf()
		}
		return r
	})
	e.method(node, "normalize", func(n *dom.Node, _ sobek.FunctionCall) any { n.Normalize(); return sobek.Undefined() })
	e.method(node, "compareDocumentPosition", func(n *dom.Node, c sobek.FunctionCall) any {
		o := e.argNode(c, 0)
		switch {
		case o == n:
			return 0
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
	e.acc(chars, "data", func(n *dom.Node) any { return n.Data }, func(n *dom.Node, v sobek.Value) { n.SetData(v.String()) })
	e.acc(chars, "length", func(n *dom.Node) any { return charsLen(n) }, nil)
	indexErr := func(what string) any {
		panic(e.domErr("IndexSizeError", "Failed to execute '"+what+"' on 'CharacterData': The offset is greater than the node's length."))
	}
	e.method(chars, "substringData", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "substringData", "CharacterData", 2)
		s, ok := substringChars(n, uint32(c.Argument(0).ToInteger()), uint32(c.Argument(1).ToInteger()))
		if !ok {
			return indexErr("substringData")
		}
		return s
	})
	e.method(chars, "insertData", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "insertData", "CharacterData", 2)
		if !replaceChars(n, uint32(c.Argument(0).ToInteger()), 0, c.Argument(1).String()) {
			return indexErr("insertData")
		}
		return sobek.Undefined()
	})
	e.method(chars, "deleteData", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "deleteData", "CharacterData", 2)
		if !replaceChars(n, uint32(c.Argument(0).ToInteger()), uint32(c.Argument(1).ToInteger()), "") {
			return indexErr("deleteData")
		}
		return sobek.Undefined()
	})
	e.method(chars, "replaceData", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "replaceData", "CharacterData", 3)
		if !replaceChars(n, uint32(c.Argument(0).ToInteger()), uint32(c.Argument(1).ToInteger()), c.Argument(2).String()) {
			return indexErr("replaceData")
		}
		return sobek.Undefined()
	})
	if text := e.protos["Text"]; text != nil {
		e.acc(text, "wholeText", func(n *dom.Node) any { return wholeText(n) }, nil)
		e.method(text, "splitText", func(n *dom.Node, c sobek.FunctionCall) any {
			x := splitText(n, uint32(c.Argument(0).ToInteger()))
			if x == nil {
				return indexErr("splitText")
			}
			return x
		})
	}
	if pi := e.protos["ProcessingInstruction"]; pi != nil {
		e.acc(pi, "target", func(n *dom.Node) any { return n.Tag }, nil)
	}
	e.method(chars, "appendData", func(n *dom.Node, c sobek.FunctionCall) any {
		n.ReplaceData(dom.Length(n), 0, c.Argument(0).String())
		return sobek.Undefined()
	})
	for _, p := range []*sobek.Object{chars} {
		e.childMethods(p)
	}
	e.method(chars, "remove", func(n *dom.Node, _ sobek.FunctionCall) any {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
		return sobek.Undefined()
	})
}

// childMethods are ChildNode's: before, after, replaceWith, remove.
func (e *scriptEnv) childMethods(p *sobek.Object) {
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
	// before, after and replaceWith put the nodes where the first sibling
	// that isn't one of them is (the DOM's viable siblings).
	e.method(p, "before", func(n *dom.Node, c sobek.FunctionCall) any {
		par := n.Parent
		if par == nil {
			return sobek.Undefined()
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
		return sobek.Undefined()
	})
	e.method(p, "after", func(n *dom.Node, c sobek.FunctionCall) any {
		par := n.Parent
		if par == nil {
			return sobek.Undefined()
		}
		in := e.argNodes(c)
		next := n.Next
		for next != nil && in[next] {
			next = next.Next
		}
		e.insert(par, e.nodesArg(c), next)
		return sobek.Undefined()
	})
	e.method(p, "replaceWith", func(n *dom.Node, c sobek.FunctionCall) any {
		par := n.Parent
		if par == nil {
			return sobek.Undefined()
		}
		in := e.argNodes(c)
		next := n.Next
		for next != nil && in[next] {
			next = next.Next
		}
		node := e.nodesArg(c)
		if n.Parent != par { // (it was one of them)
			e.insert(par, node, next)
			return sobek.Undefined()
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
		return sobek.Undefined()
	})
}

// setupParent is ParentNode's members (elements, documents, fragments):
// children and queries.
func (e *scriptEnv) setupParent(p *sobek.Object) {
	e.acc(p, "children", func(n *dom.Node) any { return htmlColl(elements(n)) }, nil)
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
	e.method(p, "querySelector", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "querySelector", "Document", 1)
		arg := c.Argument(0).String()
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
	e.method(p, "querySelectorAll", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "querySelectorAll", "Document", 1)
		arg := c.Argument(0).String()
		cs := e.selectors(arg)
		k := queryKey{n, 'a', arg}
		if ns, ok := e.queried(k); ok {
			return ns
		}
		ns := descendants(n, func(x *dom.Node) bool { return css.MatchesAnyIn(cs, x, n) })
		e.keep(k, cs, ns)
		return ns
	})
	e.method(p, "getElementsByTagName", func(n *dom.Node, c sobek.FunctionCall) any {
		t := strings.ToLower(c.Argument(0).String())
		k := queryKey{n, 't', t}
		if ns, ok := e.queried(k); ok {
			return htmlColl(ns)
		}
		ns := descendants(n, func(x *dom.Node) bool { return t == "*" || x.Tag == t || strings.EqualFold(x.Tag, t) })
		e.keep(k, nil, ns)
		return htmlColl(ns)
	})
	e.method(p, "getElementsByClassName", func(n *dom.Node, c sobek.FunctionCall) any {
		arg := c.Argument(0).String()
		k := queryKey{n, 'c', arg}
		if ns, ok := e.queried(k); ok {
			return htmlColl(ns)
		}
		want := dom.ASCIIFields(arg)
		ns := descendants(n, func(x *dom.Node) bool {
			for _, w := range want {
				if !x.HasClass(w) {
					return false
				}
			}
			return len(want) > 0
		})
		e.keep(k, nil, ns)
		return htmlColl(ns)
	})
	e.method(p, "append", func(n *dom.Node, c sobek.FunctionCall) any {
		e.insert(n, e.nodesArg(c), nil)
		return sobek.Undefined()
	})
	e.method(p, "prepend", func(n *dom.Node, c sobek.FunctionCall) any {
		e.insert(n, e.nodesArg(c), n.FirstChild)
		return sobek.Undefined()
	})
	// moveBefore moves node to before child (null: the end), checked as
	// the DOM's "move" is; here a removal and an insertion, which keep what
	// moving would (an iframe's document: frames go with their element).
	e.method(p, "moveBefore", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "moveBefore", "Element", 2)
		node := e.argNode(c, 0)
		var child *dom.Node
		if !(sobek.IsNull(c.Argument(1)) || sobek.IsUndefined(c.Argument(1))) {
			child = e.argNode(c, 1)
		}
		if name, msg := moveCheck(n, node, child); name != "" {
			panic(e.domErr(name, "Failed to execute 'moveBefore' on 'Element': "+msg))
		}
		if child == node {
			child = node.Next
		}
		if node.Parent != nil {
			node.Parent.RemoveChild(node)
		}
		e.mutOp++
		n.InsertBefore(node, child)
		return sobek.Undefined()
	})
	// replaceChildren is the DOM's "replace all": checked first; the node
	// taken from another parent (its record there first); then what's
	// taken out here and what's put in, one record.
	e.method(p, "replaceChildren", func(n *dom.Node, c sobek.FunctionCall) any {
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
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
		e.insert(n, node, nil)
		return sobek.Undefined()
	})
}

// setupElement is Element's and HTMLElement's members.
func (e *scriptEnv) setupElement(el, html *sobek.Object) {
	vm := e.vm
	e.childMethods(el)
	// Pointer capture: the pointer's moves and release go to n.
	e.method(el, "setPointerCapture", func(n *dom.Node, _ sobek.FunctionCall) any {
		if !n.Connected() {
			panic(e.domErr("InvalidStateError", "the element is not in the document"))
		}
		e.capture = n
		return sobek.Undefined()
	})
	e.method(el, "releasePointerCapture", func(n *dom.Node, _ sobek.FunctionCall) any {
		if e.capture == n {
			e.capture = nil
		}
		return sobek.Undefined()
	})
	e.method(el, "hasPointerCapture", func(n *dom.Node, _ sobek.FunctionCall) any { return e.capture == n })
	e.method(el, "remove", func(n *dom.Node, _ sobek.FunctionCall) any {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
		return sobek.Undefined()
	})
	e.acc(el, "tagName", func(n *dom.Node) any { return nodeName(n) }, nil)
	e.acc(el, "localName", func(n *dom.Node) any { return n.Tag }, nil)
	e.acc(el, "namespaceURI", func(n *dom.Node) any {
		if n.Namespace == "svg" {
			return "http://www.w3.org/2000/svg"
		}
		return "http://www.w3.org/1999/xhtml"
	}, nil)
	// Attributes.
	e.method(el, "getAttribute", func(n *dom.Node, c sobek.FunctionCall) any {
		if v, ok := attrValue(n, n.AttrName(c.Argument(0).String())); ok {
			return v
		}
		return nil
	})
	e.method(el, "getAttributeNS", func(n *dom.Node, c sobek.FunctionCall) any {
		if v, ok := attrValue(n, n.AttrName(c.Argument(1).String())); ok {
			return v
		}
		return nil
	})
	e.method(el, "setAttribute", func(n *dom.Node, c sobek.FunctionCall) any {
		if name := c.Argument(0).String(); !validAttrName(name) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'setAttribute' on 'Element': '"+name+"' is not a valid attribute name."))
		}
		if strings.HasPrefix(strings.ToLower(c.Argument(0).String()), "on") {
			e.onGen++
		}
		n.SetAttr(c.Argument(0).String(), c.Argument(1).String())
		return sobek.Undefined()
	})
	e.method(el, "setAttributeNS", func(n *dom.Node, c sobek.FunctionCall) any {
		n.SetAttr(c.Argument(1).String(), c.Argument(2).String())
		return sobek.Undefined()
	})
	e.method(el, "removeAttribute", func(n *dom.Node, c sobek.FunctionCall) any {
		n.RemoveAttr(c.Argument(0).String())
		return sobek.Undefined()
	})
	e.method(el, "hasAttribute", func(n *dom.Node, c sobek.FunctionCall) any {
		_, ok := attrValue(n, n.AttrName(c.Argument(0).String()))
		return ok
	})
	e.method(el, "hasAttributes", func(n *dom.Node, _ sobek.FunctionCall) any { return len(n.Attrs) > 0 })
	e.method(el, "toggleAttribute", func(n *dom.Node, c sobek.FunctionCall) any {
		if name := c.Argument(0).String(); !validAttrName(name) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'toggleAttribute' on 'Element': '"+name+"' is not a valid attribute name."))
		}
		name := n.AttrName(c.Argument(0).String())
		_, has := attrValue(n, name)
		on := !has
		if len(c.Arguments) > 1 && !sobek.IsUndefined(c.Argument(1)) {
			on = c.Argument(1).ToBoolean()
		}
		if on && !has {
			n.SetAttr(name, "")
		} else if !on && has {
			n.RemoveAttr(name)
		}
		return on
	})
	e.method(el, "getAttributeNames", func(n *dom.Node, _ sobek.FunctionCall) any {
		out := make([]any, len(n.Attrs))
		for i, a := range n.Attrs {
			out[i] = a.Name
		}
		return vm.NewArray(out...)
	})
	e.setupAttrs(e.protos["Node"], el)
	reflect := func(o *sobek.Object, prop, attr string) {
		e.acc(o, prop, func(n *dom.Node) any { v, _ := attrValue(n, attr); return v },
			func(n *dom.Node, v sobek.Value) { n.SetAttr(attr, v.String()) })
	}
	reflectBool := func(o *sobek.Object, prop, attr string) {
		e.acc(o, prop, func(n *dom.Node) any {
			_, ok := attrValue(n, attr)
			return ok || attr == "async" && n.ForceAsync // a script's is forced till set
		},
			func(n *dom.Node, v sobek.Value) {
				if attr == "async" {
					n.ForceAsync = false
				}
				if v.ToBoolean() {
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
			return ""
		}
		return e.resolve(v)
	}, func(n *dom.Node, v sobek.Value) { n.SetAttr("href", v.String()) })
	// An iframe's own (on its interface's prototype).
	if ifr := e.protos["HTMLIFrameElement"]; ifr != nil {
		e.acc(ifr, "loading", func(n *dom.Node) any {
			if strings.EqualFold(n.Attr("loading"), "lazy") {
				return "lazy"
			}
			return "eager"
		}, func(n *dom.Node, v sobek.Value) { n.SetAttr("loading", v.String()) })
		e.acc(ifr, "sandbox", func(n *dom.Node) any {
			o := vm.CreateObject(e.protos["DOMTokenList:sandbox"])
			e.bindNode(o, n)
			return o
		}, func(n *dom.Node, v sobek.Value) { n.SetAttr("sandbox", v.String()) })
		e.method(ifr, "getSVGDocument", func(*dom.Node, sobek.FunctionCall) any { return nil })
	}
	form := e.protos["HTMLFormElement"]
	e.acc(form, "action", func(n *dom.Node) any {
		v, _ := attrValue(n, "action")
		return e.resolve(v)
	}, func(n *dom.Node, v sobek.Value) { n.SetAttr("action", v.String()) })
	e.acc(html, "tabIndex", func(n *dom.Node) any {
		if v, ok := attrValue(n, "tabindex"); ok {
			if i, ok := parseHTMLInt(v); ok && i >= math.MinInt32 && i <= maxLong {
				return int(i)
			}
		}
		if ok, _ := focusable(n); ok {
			return 0
		}
		return -1
	}, func(n *dom.Node, v sobek.Value) { n.SetAttr("tabindex", strconv.Itoa(int(toInt32(v.ToFloat())))) })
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
		}, func(n *dom.Node, v sobek.Value) { n.SetAttr(attr, strconv.Itoa(int(v.ToInteger()))) })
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
	}, func(n *dom.Node, v sobek.Value) {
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
	e.acc(html, "draggable", func(n *dom.Node) any { v, _ := attrValue(n, "draggable"); return v == "true" }, func(n *dom.Node, v sobek.Value) {
		n.SetAttr("draggable", strconv.FormatBool(v.ToBoolean()))
	})

	// Markup.
	e.acc(el, "innerHTML", func(n *dom.Node) any {
		if n.Is(atom.Template) {
			return e.templateContent(n).HTML(false)
		}
		return n.HTML(false)
	}, func(n *dom.Node, v sobek.Value) {
		f := e.docOf(n).ParseFragment(n, v.String())
		if n.Is(atom.Template) {
			n = e.templateContent(n) // a template's markup is its content's
		}
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
		n.InsertBefore(f, nil) // scripts in it don't run
	})
	e.acc(el, "outerHTML", func(n *dom.Node) any { return n.HTML(true) }, func(n *dom.Node, v sobek.Value) {
		if p := n.Parent; p != nil {
			f := e.docOf(n).ParseFragment(p, v.String())
			next := n.Next
			p.RemoveChild(n)
			p.InsertBefore(f, next)
		}
	})
	e.acc(html, "innerText", func(n *dom.Node) any { return e.renderedText(n) }, func(n *dom.Node, v sobek.Value) {
		setText(n, v.String())
	})
	e.acc(html, "outerText", func(n *dom.Node) any { return e.renderedText(n) }, func(n *dom.Node, v sobek.Value) {
		p := n.Parent
		if p == nil {
			panic(e.domErr("NoModificationAllowedError", "Failed to set the 'outerText' property on 'HTMLElement': The element has no parent."))
		}
		// Its text in its place, line breaks as <br>s.
		f := n.Doc().NewFragment()
		for i, line := range strings.Split(strings.ReplaceAll(v.String(), "\r\n", "\n"), "\n") {
			if i > 0 {
				f.AppendChild(n.Doc().NewElement("br"))
			}
			if line != "" {
				f.AppendChild(n.Doc().NewText(line))
			}
		}
		next := n.Next
		p.RemoveChild(n)
		p.InsertBefore(f, next)
	})
	adjacent := func(n *dom.Node, where string, add *dom.Node) {
		switch strings.ToLower(where) {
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
		default:
			panic(e.domErr("SyntaxError", "'"+where+"' is not a valid position"))
		}
	}
	e.method(el, "insertAdjacentHTML", func(n *dom.Node, c sobek.FunctionCall) any {
		ctx := n
		if w := strings.ToLower(c.Argument(0).String()); (w == "beforebegin" || w == "afterend") && n.Parent != nil {
			ctx = n.Parent
		}
		f := e.docOf(n).ParseFragment(ctx, c.Argument(1).String())
		before := map[*dom.Node]bool{}
		f.Walk(func(x *dom.Node) bool { before[x] = true; return true })
		// Scripts from markup don't run: mark them as having run.
		f.Walk(func(x *dom.Node) bool {
			if x.Is(atom.Script) {
				e.ran[x] = true
			}
			return true
		})
		adjacent(n, c.Argument(0).String(), f)
		return sobek.Undefined()
	})
	e.method(el, "insertAdjacentElement", func(n *dom.Node, c sobek.FunctionCall) any {
		k := e.argNode(c, 1)
		if k.Type != dom.ElementNode {
			panic(e.vm.NewTypeError("Failed to execute 'insertAdjacentElement' on 'Element': parameter 2 is not of type 'Element'."))
		}
		adjacent(n, c.Argument(0).String(), k)
		return k
	})
	e.method(el, "insertAdjacentText", func(n *dom.Node, c sobek.FunctionCall) any {
		adjacent(n, c.Argument(0).String(), e.docOf(n).NewText(c.Argument(1).String()))
		return sobek.Undefined()
	})
	// Selectors.
	e.method(el, "matches", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "matches", "Element", 1)
		return css.MatchesAnyIn(e.selectors(c.Argument(0).String()), n, n)
	})
	el.Set("webkitMatchesSelector", el.Get("matches"))
	el.Set("msMatchesSelector", el.Get("matches"))
	e.method(el, "closest", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "closest", "Element", 1)
		cs := e.selectors(c.Argument(0).String())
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
		return e.same(n, "classList", func() *sobek.Object {
			o := vm.CreateObject(e.protos["DOMTokenList"])
			e.bindNode(o, n)
			return o
		})
	}, func(n *dom.Node, v sobek.Value) { n.SetAttr("class", v.String()) })
	for _, a := range []struct{ prop, attr string }{{"part", "part"}, {"relList", "rel"}} {
		e.acc(el, a.prop, func(n *dom.Node) any {
			return e.same(n, a.prop, func() *sobek.Object {
				o := vm.CreateObject(e.protos["DOMTokenList:"+a.attr])
				e.bindNode(o, n)
				return o
			})
		}, func(n *dom.Node, v sobek.Value) { n.SetAttr(a.attr, v.String()) })
	}
	e.acc(html, "dataset", func(n *dom.Node) any {
		return e.same(n, "dataset", func() *sobek.Object { return e.branded(vm.NewDynamicObject(&dataset{e, n}), "DOMStringMap") })
	}, nil)
	e.acc(el, "style", func(n *dom.Node) any {
		return e.same(n, "style", func() *sobek.Object {
			return e.branded(vm.NewDynamicObject(&inlineStyle{e: e, n: n}), "CSSStyleDeclaration")
		})
	},
		func(n *dom.Node, v sobek.Value) { n.SetAttr("style", v.String()) })
	// Where it is (laid out first, if need be).
	e.setupGeometry(el, html)
	// Focus and clicks.
	e.method(html, "focus", func(n *dom.Node, _ sobek.FunctionCall) any { e.envOf(n).z.scriptFocus(n); return sobek.Undefined() })
	e.method(html, "blur", func(n *dom.Node, _ sobek.FunctionCall) any {
		if z := e.envOf(n).z; z.focusEl == n {
			z.scriptFocus(nil)
		}
		return sobek.Undefined()
	})
	e.method(html, "click", func(n *dom.Node, _ sobek.FunctionCall) any {
		e.envOf(n).z.scriptClick(n)
		return sobek.Undefined()
	})
	e.acc(html, "offsetParent", func(n *dom.Node) any {
		if p := offsetParent(n); p != nil {
			return p
		}
		return nil
	}, nil)
}

// --------------------------------------------------------- classList --

func (e *scriptEnv) setupTokenList() {
	e.tokenList(e.ctor("DOMTokenList", nil), "class")
	// part and relList: DOMTokenLists over other attributes.
	for _, a := range []string{"part", "rel", "sandbox", "for", "sizes"} {
		e.protos["DOMTokenList:"+a] = e.vm.CreateObject(e.protos["DOMTokenList"])
		e.tokenList(e.protos["DOMTokenList:"+a], a)
	}
}

// tokenList is a DOMTokenList's members, over attribute attr.
func (e *scriptEnv) tokenList(p *sobek.Object, attr string) {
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
	strs := func(c sobek.FunctionCall) []string {
		var out []string
		for _, a := range c.Arguments {
			out = append(out, a.String())
		}
		return out
	}
	e.acc(p, "length", func(n *dom.Node) any { return len(classes(n)) }, nil)
	e.acc(p, "value", func(n *dom.Node) any { return n.Attr(attr) }, func(n *dom.Node, v sobek.Value) { n.SetAttr(attr, v.String()) })
	e.method(p, "item", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "item", "DOMTokenList", 1)
		cs := classes(n)
		i := c.Argument(0).ToInteger()
		if i < 0 || i >= int64(len(cs)) {
			return nil
		}
		return cs[i]
	})
	e.method(p, "contains", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "contains", "DOMTokenList", 1)
		return has(classes(n), c.Argument(0).String()) >= 0
	})
	e.method(p, "add", func(n *dom.Node, c sobek.FunctionCall) any {
		ts := strs(c)
		check("add", ts)
		cs := classes(n)
		for _, t := range ts {
			if has(cs, t) < 0 {
				cs = append(cs, t)
			}
		}
		update(n, cs)
		return sobek.Undefined()
	})
	e.method(p, "remove", func(n *dom.Node, c sobek.FunctionCall) any {
		ts := strs(c)
		check("remove", ts)
		update(n, tokenWithout(classes(n), ts))
		return sobek.Undefined()
	})
	e.method(p, "toggle", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "toggle", "DOMTokenList", 1)
		t := c.Argument(0).String()
		check("toggle", []string{t})
		forced, force := len(c.Arguments) > 1 && !sobek.IsUndefined(c.Argument(1)), c.Argument(1).ToBoolean()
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
	e.method(p, "replace", func(n *dom.Node, c sobek.FunctionCall) any {
		e.needArgs(len(c.Arguments), "replace", "DOMTokenList", 2)
		t, u := c.Argument(0).String(), c.Argument(1).String()
		check("replace", []string{t, u})
		cs, ok := tokenReplace(classes(n), t, u)
		if !ok {
			return false
		}
		update(n, cs)
		return true
	})
	e.method(p, "toString", func(n *dom.Node, _ sobek.FunctionCall) any { return n.Attr(attr) })
	// supports: the tokens a rel or sandbox takes (Chrome's); other lists
	// have none to ask about.
	e.method(p, "supports", func(n *dom.Node, c sobek.FunctionCall) any {
		known := supportedTokens[attr]
		if known == nil {
			panic(e.vm.NewTypeError("DOMTokenList has no supported tokens."))
		}
		return known[strings.ToLower(c.Argument(0).String())]
	})
	_ = vm
}

// dataset is an element's data-* attributes, by camel-cased name.
type dataset struct {
	e *scriptEnv
	n *dom.Node
}

func (d *dataset) Get(k string) sobek.Value {
	name, ok := datasetAttr(k)
	if !ok {
		return nil
	}
	if v, ok := attrValue(d.n, name); ok {
		return d.e.vm.ToValue(v)
	}
	return nil
}
func (d *dataset) Set(k string, v sobek.Value) bool {
	name, ok := datasetAttr(k)
	if !ok || !validAttrName(name) {
		return false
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

// inlineStyle is an element's style attribute as a CSSStyleDeclaration.
type inlineStyle struct {
	e *scriptEnv
	n *dom.Node
	// attr is the style attribute last parsed, into ds (ok: there's one).
	attr string
	ds   []decl
	ok   bool
	fns  map[string]sobek.Value // its methods, made once
	// extra are its other properties (names that aren't CSS ones, set
	// by the page: in browsers, ordinary properties of the object)
	extra map[string]sobek.Value
}

type decl struct{ prop, value, prio string }

// decls splits a style attribute into declarations (keeping their order).
func decls(s string) []decl {
	var out []decl
	depth, quote := 0, rune(0)
	start := 0
	flush := func(end int) {
		part := strings.TrimSpace(s[start:end])
		if k, v, ok := strings.Cut(part, ":"); ok {
			v = strings.TrimSpace(v)
			prio := ""
			if i := strings.LastIndex(strings.ToLower(v), "!important"); i >= 0 && strings.TrimSpace(v[i+10:]) == "" {
				v, prio = strings.TrimSpace(v[:i]), "important"
			}
			out = append(out, decl{cssName(strings.TrimSpace(k)), v, prio})
		}
	}
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == ';' && depth == 0:
			flush(i)
			start = i + 1
		}
	}
	flush(len(s))
	return out
}

// decls are the element's style attribute's declarations (shared: not
// to be changed).
func (st *inlineStyle) decls() []decl {
	if a := st.n.Attr("style"); !st.ok || a != st.attr {
		st.attr, st.ds, st.ok = a, decls(a), true
	}
	return st.ds
}

func (st *inlineStyle) write(ds []decl) {
	var parts []string
	for _, d := range ds {
		p := d.prop + ": " + d.value
		if d.prio != "" {
			p += " !important"
		}
		parts = append(parts, p+";")
	}
	if len(parts) == 0 {
		st.n.RemoveAttr("style")
		return
	}
	st.n.SetAttr("style", strings.Join(parts, " "))
}

// valid says whether value is one prop takes, as the page's styler
// parses it: an invalid one is ignored, as browsers ignore it. A
// property the styler doesn't know is taken as it is (custom ones too).
func (st *inlineStyle) valid(prop, value string) bool {
	if strings.HasPrefix(prop, "--") || st.e.d == nil || st.e.d.styler == nil {
		return true
	}
	sty := st.e.d.styler
	if !sty.Supports(prop, css.Tokenize("initial")) {
		return true
	}
	return sty.Supports(prop, css.TrimWS(css.Tokenize(value)))
}

func (st *inlineStyle) get(prop string) string {
	if l, ok := strings.CutPrefix(prop, "page-"); ok && strings.HasPrefix(l, "break-") {
		if v := st.get(l); v != "" {
			return style.LegacyBreak(v) // (a legacy shorthand: its longhand's, as it says it)
		}
	}
	for _, d := range st.decls() {
		if d.prop == prop {
			return d.value
		}
	}
	return ""
}

func (st *inlineStyle) set(prop, value, prio string) {
	value = strings.TrimSpace(value)
	if l, ok := strings.CutPrefix(prop, "page-"); ok && strings.HasPrefix(l, "break-") {
		// A legacy shorthand sets its longhand.
		if value != "" && !st.valid(prop, value) {
			return
		}
		if strings.EqualFold(value, "always") {
			value = "page"
		}
		prop = l
	}
	ds := slices.Clone(st.decls())
	if value != "" && !st.valid(prop, value) {
		return
	}
	for i, d := range ds {
		if d.prop == prop {
			if value == "" {
				ds = append(ds[:i], ds[i+1:]...)
			} else {
				ds[i].value, ds[i].prio = value, prio
			}
			st.write(ds)
			return
		}
	}
	if value != "" {
		st.write(append(ds, decl{prop, value, prio}))
	}
}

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

func (st *inlineStyle) Get(k string) sobek.Value {
	vm := st.e.vm
	switch k {
	case "cssText":
		return vm.ToValue(st.n.Attr("style"))
	case "length":
		return vm.ToValue(len(st.decls()))
	case "parentRule":
		return sobek.Null()
	case "getPropertyValue", "getPropertyPriority", "setProperty", "removeProperty", "item", "toString":
		f := st.fns[k]
		if f == nil {
			if st.fns == nil {
				st.fns = map[string]sobek.Value{}
			}
			f = st.method(k)
			st.fns[k] = f
		}
		return f
	}
	if i, ok := styleIndex(k); ok {
		if ds := st.decls(); i < len(ds) {
			return vm.ToValue(ds[i].prop)
		}
		return nil
	}
	if v, ok := st.extra[k]; ok {
		return v
	}
	if p, ok := styleProp(k); ok {
		return vm.ToValue(st.get(p))
	}
	return nil
}

// method makes the style's method k.
func (st *inlineStyle) method(k string) sobek.Value {
	vm := st.e.vm
	switch k {
	case "getPropertyValue":
		return vm.ToValue(func(p string) string { return st.get(cssName(p)) })
	case "getPropertyPriority":
		return vm.ToValue(func(p string) string {
			for _, d := range st.decls() {
				if d.prop == cssName(p) {
					return d.prio
				}
			}
			return ""
		})
	case "setProperty":
		return vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			v := ""
			if !sobek.IsNull(c.Argument(1)) && !sobek.IsUndefined(c.Argument(1)) {
				v = c.Argument(1).String()
			}
			prio := ""
			if strings.EqualFold(c.Argument(2).String(), "important") {
				prio = "important"
			}
			st.set(cssName(c.Argument(0).String()), v, prio)
			return sobek.Undefined()
		})
	case "removeProperty":
		return vm.ToValue(func(p string) string {
			old := st.get(cssName(p))
			st.set(cssName(p), "", "")
			return old
		})
	case "item":
		return vm.ToValue(func(i int) string {
			ds := st.decls()
			if i < 0 || i >= len(ds) {
				return ""
			}
			return ds[i].prop
		})
	}
	return vm.ToValue(func() string { return "[object CSSStyleDeclaration]" }) // toString
}

func (st *inlineStyle) Set(k string, v sobek.Value) bool {
	p, css := styleProp(k)
	switch {
	case k == "cssText":
	case css:
	case styleMethod(k):
		return k != "length" // (read-only; the methods may be replaced)
	default:
		if _, ok := styleIndex(k); ok {
			return false
		}
		if st.extra == nil {
			st.extra = map[string]sobek.Value{}
		}
		st.extra[k] = v
		return true
	}
	s := ""
	if v != nil && !sobek.IsNull(v) && !sobek.IsUndefined(v) {
		s = v.String()
		if _, isNum := v.Export().(int64); isNum && s != "0" {
			// Numbers without units are ignored, as browsers do (but z-index…).
			switch p {
			case "z-index", "opacity", "flex-grow", "flex-shrink", "order", "font-weight", "line-height", "flex":
			default:
				return true
			}
		}
	}
	if k == "cssText" {
		st.n.SetAttr("style", s)
		return true
	}
	st.set(p, s, "")
	return true
}

func (st *inlineStyle) Has(k string) bool {
	if i, ok := styleIndex(k); ok {
		return i < len(st.decls())
	}
	_, extra := st.extra[k]
	_, css := styleProp(k)
	return extra || css || styleMethod(k)
}

func (st *inlineStyle) Delete(k string) bool {
	if p, ok := styleProp(k); ok {
		st.set(p, "", "")
	}
	delete(st.extra, k)
	return true
}

// Keys are its indices (its attributes are its prototype's), and what
// else the page put on it.
func (st *inlineStyle) Keys() []string {
	return styleOwnKeys(len(st.decls()), st.extra)
}

// computedStyle is getComputedStyle's answer.
type computedStyle struct {
	e *scriptEnv
	n *dom.Node
	// extra are its other properties (set by the page)
	extra map[string]sobek.Value
}

func (cs *computedStyle) value(prop string) string {
	cs.e.envOf(cs.n).z.scriptStyled()
	c := style.Of(cs.n)
	if c == nil {
		return ""
	}
	if strings.HasPrefix(prop, "--") {
		v, _ := c.Custom.Get(prop)
		return strings.TrimSpace(css.Serialize(v))
	}
	prop = style.Physical(prop, c.Direction) // (a logical one's side's, an alias's)
	// Lengths from the layout read back unzoomed, as the style's do.
	zpx := func(f float32) string { return px32(f / c.EffectiveZoom()) }
	switch prop {
	case "width", "height":
		// The used size: the box's (its transforms left out), less its
		// padding and borders unless its box-sizing says they're in it.
		w, h, ok := cs.e.size(cs.n)
		if !ok {
			return "auto"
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
		v, _ := style.ValueIn(c.Style, prop, w, h, ok)
		return v
	case "grid-template-columns", "grid-template-rows":
		// A grid's are its tracks as laid out, in px.
		if c.Display.Kind == style.DisplayGrid || c.Display.Kind == style.DisplayInlineGrid {
			cs.e.rect(cs.n) // laid out
			if z := cs.e.envOf(cs.n).z; z.page != nil {
				if b := z.page.BoxOf(cs.n); b != nil {
					ts := b.Tracks[0]
					if prop == "grid-template-rows" {
						ts = b.Tracks[1]
					}
					if len(ts) > 0 {
						out := make([]string, len(ts))
						for i, t := range ts {
							out[i] = zpx(t)
						}
						return strings.Join(out, " ")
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
		if strings.HasSuffix(v, "%") || strings.HasPrefix(v, "calc(") {
			if cw, ok := cs.cbWidth(); ok {
				l := c.Margin
				if strings.HasPrefix(prop, "padding") {
					l = c.Padding
				}
				i := map[byte]int{'t': 0, 'r': 1, 'b': 2, 'l': 3}[prop[strings.IndexByte(prop, '-')+1]]
				return zpx(l[i].Resolve(cw))
			}
		}
		return v
	case "margin", "padding":
		var vs [4]string
		for i, side := range [4]string{"top", "right", "bottom", "left"} {
			vs[i] = cs.value(prop + "-" + side)
		}
		return sides4(vs[0], vs[1], vs[2], vs[3])
	}
	v, _ := style.Value(c.Style, prop)
	if v == "" {
		// (a shorthand: from its longhands' values)
		v, _ = style.ShorthandValue(prop, c.Direction, cs.value)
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
	switch c.Display.Kind {
	case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid:
		return true
	}
	return false
}

// cbWidth is the width of the box n's percentages of width are of: its
// parent's content box (its containing block, for what's in flow).
func (cs *computedStyle) cbWidth() (float32, bool) {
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

func (cs *computedStyle) Get(k string) sobek.Value {
	vm := cs.e.vm
	switch k {
	case "parentRule":
		return sobek.Null()
	case "setProperty", "removeProperty":
		return vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			panic(cs.e.domErr("NoModificationAllowedError", "Failed to execute '"+k+"' on 'CSSStyleDeclaration': These styles are computed, and therefore read-only."))
		})
	case "toString":
		return vm.ToValue(func() string { return "[object CSSStyleDeclaration]" })
	case "getPropertyValue":
		return vm.ToValue(func(p string) string { return cs.value(cssName(p)) })
	case "length":
		return vm.ToValue(len(style.ComputedNames()))
	case "item":
		return vm.ToValue(func(i int) string {
			if ns := style.ComputedNames(); i >= 0 && i < len(ns) {
				return ns[i]
			}
			return ""
		})
	case "getPropertyPriority":
		return vm.ToValue(func(string) string { return "" })
	case "cssText":
		return vm.ToValue("")
	}
	if i, ok := styleIndex(k); ok {
		if ns := style.ComputedNames(); i < len(ns) {
			return vm.ToValue(ns[i])
		}
		return nil
	}
	if v, ok := cs.extra[k]; ok {
		return v
	}
	if p, ok := styleProp(k); ok {
		return vm.ToValue(cs.value(p))
	}
	return nil
}

// Set keeps what's not a CSS name, as an ordinary property; a CSS one is
// read-only.
func (cs *computedStyle) Set(k string, v sobek.Value) bool {
	if _, ok := styleProp(k); ok || styleMethod(k) {
		return false
	}
	if _, ok := styleIndex(k); ok {
		return false
	}
	if cs.extra == nil {
		cs.extra = map[string]sobek.Value{}
	}
	cs.extra[k] = v
	return true
}

func (cs *computedStyle) Has(k string) bool {
	if i, ok := styleIndex(k); ok {
		return i < len(style.ComputedNames())
	}
	_, extra := cs.extra[k]
	_, css := styleProp(k)
	return extra || css || styleMethod(k)
}

func (cs *computedStyle) Delete(k string) bool {
	if _, ok := styleProp(k); ok {
		return false
	}
	delete(cs.extra, k)
	return true
}

// Keys are its indices, as a CSSStyleDeclaration's own properties are
// (and what else the page put on it).
func (cs *computedStyle) Keys() []string {
	return styleOwnKeys(len(style.ComputedNames()), cs.extra)
}

// offsetParent is n's offsetParent: the nearest positioned ancestor, or
// table cell or table when n's not positioned, or body; nil for a fixed
// element (or one out of the tree).
func offsetParent(n *dom.Node) *dom.Node {
	if c := style.Of(n); c != nil && c.Position == "fixed" {
		return nil
	}
	static := true
	if c := style.Of(n); c != nil && c.Position != "static" {
		static = false
	}
	for p := n.Parent; p != nil && p.Type == dom.ElementNode; p = p.Parent {
		if c := style.Of(p); c != nil && c.Position != "static" || p.Is(atom.Body) {
			return p
		}
		if static && (p.Is(atom.Td) || p.Is(atom.Th) || p.Is(atom.Table)) {
			return p
		}
	}
	return nil
}

// equalNodes is isEqualNode: the same kind of node, name, namespace,
// attributes (in any order) and data, with equal children in order.
func equalNodes(a, b *dom.Node) bool {
	if a.Type != b.Type || a.Data != b.Data {
		return false
	}
	if a.Type == dom.ElementNode {
		if a.Tag != b.Tag || a.Namespace != b.Namespace || len(a.Attrs) != len(b.Attrs) {
			return false
		}
		for _, x := range a.Attrs {
			if v, ok := attrValue(b, x.Name); !ok || v != x.Value {
				return false
			}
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

// validAttrName is the DOM's "valid attribute local name": not empty, and
// no whitespace, NUL, /, = or >.
func validAttrName(s string) bool {
	return s != "" && !strings.ContainsAny(s, "\t\n\f\r /\x00=>")
}
