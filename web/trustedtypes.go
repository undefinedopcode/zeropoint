package web

import (
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Trusted Types: a page whose Content Security Policy asks for them
// (require-trusted-types-for 'script') has strings refused where they'd
// become markup or code ("sinks"), but for those its default policy makes
// something of. What it asks for is per document, so a page that doesn't
// pays a look at its (mostly empty) policies.

// trustedSym holds what a TrustedHTML, TrustedScript or TrustedScriptURL
// stands for.
var trustedSym = js.NewSlotKey("trusted")

type trustedValue struct{ kind, s string }

// The kinds of trusted value.
const (
	trustedHTML      = "TrustedHTML"
	trustedScript    = "TrustedScript"
	trustedScriptURL = "TrustedScriptURL"
)

func trustedOf(v js.Value) (trustedValue, bool) {
	o := v.Object()
	if o == nil {
		return trustedValue{}, false
	}
	t, ok := o.Slot(trustedSym).(trustedValue)
	return t, ok
}

// wantsTrusted says whether a policy of e's asks for trusted types, if
// only to report.
func (e *scriptEnv) wantsTrusted() bool {
	for _, p := range e.csp {
		if hasKeyword(p.dirs["require-trusted-types-for"], "'script'") {
			return true
		}
	}
	return false
}

// needsTrusted says whether one that's enforced does.
func (e *scriptEnv) needsTrusted() bool {
	for _, p := range e.csp {
		if !p.report && hasKeyword(p.dirs["require-trusted-types-for"], "'script'") {
			return true
		}
	}
	return false
}

// trust is the string of v, given by a page's script to a sink that takes
// the kind of trusted value. A string where one's needed goes through the
// default policy, and else is a TypeError: "Failed to "+what.
func (e *scriptEnv) trust(kind string, v js.Value, sink, what string) string {
	return e.trustIn(e, kind, v, sink, what)
}

// trustIn is trust by what o's document asks for (a node's own); what it
// throws is e's.
func (e *scriptEnv) trustIn(o *scriptEnv, kind string, v js.Value, sink, what string) string {
	if t, ok := trustedOf(v); ok && t.kind == kind {
		return t.s
	}
	s := v.String()
	if len(o.csp) == 0 || !o.wantsTrusted() || e.vm.CalledByBuiltin() {
		return s
	}
	return e.trustString(o, kind, s, sink, what)
}

// trustMarkup is trustIn of markup that's to go in or by n: where that's
// parsed as HTML, the default policy's createParserOptions has its say.
func (e *scriptEnv) trustMarkup(n *dom.Node, v js.Value, sink, what string) string {
	o := e.envOf(n)
	e.ttConf, e.ttRun, e.ttRan = "", false, nil
	if n.IsHTMLDoc() && e.vetted(o, sink, what) {
		if t, ok := trustedOf(v); ok && t.kind == trustedHTML {
			return t.s
		}
		return v.String()
	}
	return e.trustIn(o, trustedHTML, v, sink, what)
}

// vetted has o's default policy say how what's given to sink is parsed, if
// it does that: the markup itself is let by then, and what's to be refused
// in it is kept for markup. ok false: the markup is still to be checked.
func (e *scriptEnv) vetted(o *scriptEnv, sink, what string) (ok bool) {
	e.ttConf, e.ttRun, e.ttRan = "", false, nil
	if _, ok := assertFunction(o.ttOptions); !ok || !o.wantsTrusted() {
		return false
	}
	f, ok := assertFunction(e.ttNative)
	if !ok {
		return false
	}
	v, err := f(js.Undefined, o.ttOptions, js.Str(sink), js.Str("Failed to "+what+": "))
	if err != nil {
		panic(err)
	}
	if v.IsNull() {
		return false // (it said nothing, and that's let by: the markup's still to be checked)
	}
	run := ""
	run, e.ttConf, _ = strings.Cut(v.String(), "\t")
	e.ttRun = run == "run"
	return true
}

// runPlaced runs the scripts of what markup last made, now it's in, if a
// policy said they're to, and loads its style sheets.
func (e *scriptEnv) runPlaced() {
	put := e.sheetsPut
	e.sheetsPut = nil
	for _, x := range put {
		if x.Connected() {
			e.envOf(x).linkSheet(x)
		}
	}
	ran := e.ttRan
	e.ttRan = nil
	for _, n := range ran {
		e.inserted(n)
	}
}

// optionOps gives host what a script of ours asks of a page's policy on
// parser options.
func (e *scriptEnv) optionOps(host *js.Object) {
	host.SetOperation("parserPolicies", 0, func(c js.Call) js.Value { return e.ttPolicies })
	host.SetOperation("nativeOptions", 1, func(c js.Call) js.Value {
		e.ttNative = c.Arg(0)
		return js.Undefined
	})
	// trustWanted(node): whether its document asks for trusted types, and
	// the default policy's createParserOptions: undefined, null (it has
	// none) or that.
	host.SetOperation("trustWanted", 1, func(c js.Call) js.Value {
		o := e.envOf(e.nodeOf(c.Arg(0)))
		if len(o.csp) == 0 || !o.wantsTrusted() {
			return js.Undefined
		}
		if _, ok := assertFunction(o.ttOptions); !ok {
			return js.Null
		}
		return o.ttOptions
	})
	// optionsMismatch(node, sink): options no policy has seen, at sink:
	// it says whether that's let by.
	host.SetOperation("optionsMismatch", 2, func(c js.Call) js.Value {
		return js.Bool(e.envOf(e.nodeOf(c.Arg(0))).sinkMismatch(c.Arg(1).String(), ""))
	})
}

// trustString is trustIn of a string.
func (e *scriptEnv) trustString(o *scriptEnv, kind, s, sink, what string) string {
	if t, ok := o.byDefaultPolicy(kind, s, sink); ok {
		return t
	}
	if !o.sinkMismatch(sink, s) {
		panic(e.vm.TypeError("Failed to " + what + ": This document requires '" + kind + "' assignment."))
	}
	return s
}

// byDefaultPolicy is what the page's default policy makes of s; ok false:
// it has none for the kind, or that gives nothing. What it throws is
// thrown.
func (e *scriptEnv) byDefaultPolicy(kind, s, sink string) (string, bool) {
	f, ok := assertFunction(e.ttDefault)
	if !ok {
		return "", false
	}
	v, err := f(js.Undefined, js.Str(kind), js.Str(s), js.Str(sink))
	if err != nil {
		panic(err)
	}
	return v.String(), v.IsString()
}

// sinkMismatch reports string s at sink; it says whether that's let by
// (the policies only report).
func (e *scriptEnv) sinkMismatch(sink, s string) bool {
	allowed := true
	var vs []cspViolation
	if sink == "Function" {
		for _, p := range []string{"(async function* anonymous", "(async function anonymous", "(function* anonymous", "(function anonymous"} {
			if r, ok := strings.CutPrefix(s, p); ok {
				s = r
				break
			}
		}
	}
	for _, p := range e.csp {
		if !hasKeyword(p.dirs["require-trusted-types-for"], "'script'") {
			continue
		}
		vs = append(vs, cspViolation{p: p, directive: "require-trusted-types-for", effective: "require-trusted-types-for",
			blocked: "trusted-types-sink", sample: sink + "|" + clip16(s, 40), clipped: true})
		allowed = allowed && p.report
	}
	e.cspReport(vs, nil, "use a string at '"+sink+"'")
	return allowed
}

// clip16 is the first n UTF-16 units of s.
func clip16(s string, n int) string {
	for i, c := range s {
		if n--; c > 0xFFFF {
			n--
		}
		if n < 0 {
			return s[:i]
		}
	}
	return s
}

// policyNamed says whether a policy of that name may be made (made: one
// has been already), reporting it if not.
func (e *scriptEnv) policyNamed(name string, made bool) bool {
	allowed := true
	var vs []cspViolation
	for _, p := range e.csp {
		l, has := p.dirs["trusted-types"]
		if !has {
			continue
		}
		listed := hasKeyword(l, "*")
		for _, x := range l {
			listed = listed || x == name
		}
		if listed && (!made || hasKeyword(l, "'allow-duplicates'")) {
			continue
		}
		vs = append(vs, cspViolation{p: p, directive: "trusted-types", effective: "trusted-types",
			blocked: "trusted-types-policy", sample: clip16(name, 40), clipped: true})
		allowed = allowed && p.report
	}
	e.cspReport(vs, nil, "create a TrustedTypePolicy named '"+name+"'")
	return allowed
}

// handlerAttrs are the event handler attributes.
var handlerAttrs = func() map[string]bool {
	m := map[string]bool{}
	for _, l := range []string{globalHandlers, bodyHandlers, elementHandlers, oldElementHandlers, windowHandlers, "begin end repeat contentvisibilityautostatechange beforexrselect encrypted waitingforkey"} {
		for _, k := range strings.Fields(l) {
			m["on"+k] = true
		}
	}
	return m
}()

// attrSink is the kind of trusted value attribute name (of namespace ns)
// of n takes, and its sink ("" for none).
func attrSink(n *dom.Node, ns, name string) (kind, sink string) {
	switch {
	case ns == "" && strings.HasPrefix(name, "on") && handlerAttrs[name] && (n.Namespace == "" || n.Namespace == "svg" || n.Namespace == "math"):
		return trustedScript, "Element " + name
	case n.Is(atom.Iframe) && ns == "" && name == "srcdoc":
		return trustedHTML, "HTMLIFrameElement srcdoc"
	case n.Is(atom.Script) && n.Namespace == "" && ns == "" && name == "src":
		return trustedScriptURL, "HTMLScriptElement src"
	case n.Is(atom.Embed) && ns == "" && name == "src":
		return trustedScriptURL, "HTMLEmbedElement src"
	case n.Is(atom.Object) && ns == "" && (name == "data" || name == "codebase"):
		return trustedScriptURL, "HTMLObjectElement " + strings.Replace(name, "base", "Base", 1)
	case n.IsSVG("script") && name == "href" && (ns == "" || ns == dom.NSXLink):
		return trustedScriptURL, "SVGScriptElement href"
	}
	return "", ""
}

// trustAttr is trust of an attribute's value: what counts is what the
// document n is in asks for.
func (e *scriptEnv) trustAttr(n *dom.Node, ns, name string, v js.Value, what string) string {
	if n == nil {
		return v.String()
	}
	if kind, sink := attrSink(n, ns, name); kind != "" { // (first: few are)
		return e.trustIn(e.envOf(n), kind, v, sink, what)
	}
	return v.String()
}

// jsURLOK is the javascript: URL link as it may run: what the default
// policy makes of its script, where the page asks for trusted types.
func (e *scriptEnv) jsURLOK(link string) (string, bool) {
	if len(e.csp) > 0 && e.wantsTrusted() {
		src, ok := jsURLSource(link), false
		ex := e.vm.Try(func() {
			if s, made := e.byDefaultPolicy(trustedScript, src, "Location href"); made {
				ok = true
				if s != src {
					link = "javascript:" + strings.ReplaceAll(s, "%", "%25")
				}
			} else {
				ok = e.sinkMismatch("Location href", src)
			}
		})
		if !ok || ex != nil {
			return "", false
		}
	}
	return link, e.cspLinkOK("javascript:" + jsURLSource(link))
}

// orEmpty is v, null as the empty string ([LegacyNullToEmptyString]).
func orEmpty(v js.Value) js.Value {
	if v.IsNull() {
		return js.Str("")
	}
	return v
}

// scriptChanged says whether <script> n had text to run it hasn't now:
// the default policy's asked about its none.
func (e *scriptEnv) scriptChanged(n *dom.Node) bool {
	return e.trustedText[n] != "" && !givesSrc(n) && n.ChildText() == ""
}

// trustsScript notes text, given <script> n through a sink, as what it may
// run.
func (e *scriptEnv) trustsScript(n *dom.Node, text string) {
	if len(e.csp) == 0 || !e.wantsTrusted() {
		return
	}
	if e.trustedText == nil {
		e.trustedText = map[*dom.Node]string{}
	}
	e.trustedText[n] = text
}

// trustWritten is trustsScript of the scripts in what the parser's made:
// the page's own.
func (e *scriptEnv) trustWritten(made []*dom.Node) {
	if len(e.csp) == 0 || !e.wantsTrusted() {
		return
	}
	for _, n := range made {
		n.Find(func(x *dom.Node) bool {
			if x.IsScript() {
				e.trustsScript(x, x.ChildText())
			}
			return false
		})
	}
}

// scriptText is the text <script> n, put in by a script, is to run: its
// own, if it came by a sink, or what the default policy makes of it; ok
// false: it may not.
func (e *scriptEnv) scriptText(n *dom.Node) (text string, ok bool) {
	text = n.ChildText()
	if len(e.csp) == 0 || !e.wantsTrusted() {
		return text, true
	}
	if t, given := e.trustedText[n]; given && t == text {
		return text, true
	}
	sink := "HTMLScriptElement text"
	if n.Namespace == "svg" {
		sink = "SVGScriptElement text"
	}
	ex := e.vm.Try(func() {
		if t, made := e.byDefaultPolicy(trustedScript, text, sink); made {
			text, ok = t, true
		} else {
			ok = e.sinkMismatch(sink, text)
		}
	})
	return text, ok && ex == nil
}

// setupTrusted gives the scripts that make Trusted Types what they need.
func (e *scriptEnv) setupTrusted(host *js.Object) {
	// trustedValue(o, kind, s): o is a trusted value of that kind, s.
	host.SetOperation("trustedValue", 3, func(c js.Call) js.Value {
		c.Arg(0).Object().SetSlot(trustedSym, trustedValue{c.Arg(1).String(), c.Arg(2).String()})
		return js.Undefined
	})
	// trustDefault(f): f(kind, s, sink) is what the default policy makes
	// of s (null: nothing).
	host.SetOperation("trustDefault", 1, func(c js.Call) js.Value {
		e.ttDefault = c.Arg(0)
		return js.Undefined
	})
	// trustParserOptions(f): f is the default policy's createParserOptions;
	// shareParserOptions(f): f(policy) is what one's made of.
	host.SetOperation("trustParserOptions", 1, func(c js.Call) js.Value {
		e.ttOptions = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("shareParserOptions", 1, func(c js.Call) js.Value {
		e.ttPolicies = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("isHandlerAttr", 1, func(c js.Call) js.Value { return js.Bool(handlerAttrs[c.Arg(0).String()]) })
	host.SetOperation("trustPolicy", 2, func(c js.Call) js.Value {
		return e.vm.ToValue(e.policyNamed(c.Arg(0).String(), c.Arg(1).Truthy()))
	})
	e.trustOp(host)
	// trustGate(proto, interface, name, kind, get, set): the setter of a
	// property of nodes takes that kind of trusted value, where the page
	// asks for that.
	host.SetOperation("trustGate", 6, func(c js.Call) js.Value {
		iface, name, kind := c.Arg(1).String(), c.Arg(2).String(), c.Arg(3).String()
		set, _ := assertFunction(c.Arg(5))
		what := "set the '" + name + "' property on '" + iface + "'"
		c.Arg(0).Object().DefineAccessor(name, c.Arg(4).Object(), e.vm.NewFunction("set "+name, 1, func(c js.Call) js.Value {
			v := c.Arg(0)
			if n := e.nodeOf(c.This); n != nil && (len(e.envOf(n).csp) > 0 || v.Object() != nil) {
				if v.IsNull() && name != "text" && kind == trustedScript || v.IsUndefined() && name == "textContent" {
					v = js.Str("")
				}
				x := e.envOf(n)
				s := e.trustIn(x, kind, v, iface+" "+name, what)
				if kind == trustedScript {
					x.trustsScript(n, s)
				}
				v = js.Str(s)
			}
			if _, err := set(c.This, v); err != nil {
				panic(err)
			}
			return js.Undefined
		}), js.Enumerable|js.Configurable)
		return js.Undefined
	})
}

// trustOp gives host the operation trustedText, for the sinks made by script.
func (e *scriptEnv) trustOp(host *js.Object) {
	// trustedText(kind, v, sink, what): the string of v, that a sink made by
	// script is given.
	host.SetOperation("trustedText", 4, func(c js.Call) js.Value {
		kind, v := c.Arg(0).String(), c.Arg(1)
		if n := e.nodeOf(c.Arg(4)); n != nil {
			if n.IsHTMLDoc() && e.vetted(e, c.Arg(2).String(), c.Arg(3).String()) {
				return js.Str(v.String())
			}
			e.ttConf, e.ttRun, e.ttRan = "", true, nil // (a fragment's scripts run, but by a policy)
		}
		if t, ok := trustedOf(v); ok && t.kind == kind {
			return js.Str(t.s)
		}
		s := v.String()
		if p := e.ttPass; p != nil && *p == s {
			return js.Str(s) // (execCommand's, checked already)
		}
		if len(e.csp) > 0 && e.wantsTrusted() {
			s = e.trustString(e, kind, s, c.Arg(2).String(), c.Arg(3).String())
		}
		return js.Str(s)
	})
	// trustPass(s): s is markup that's been checked (undefined: no more).
	host.SetOperation("trustPass", 1, func(c js.Call) js.Value {
		e.ttPass = nil
		if v := c.Arg(0); v.IsString() {
			s := v.String()
			e.ttPass = &s
		}
		return js.Undefined
	})
}
