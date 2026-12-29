package web

// Content Security Policy for scripts (cspstyle.go has styles'): a document's policies (its
// response's Content-Security-Policy headers, and <meta http-equiv>s,
// each from where it is on) say which scripts may run: inline ones (by
// 'unsafe-inline', a nonce or a hash), ones from URLs (by source list),
// event handler attributes and javascript: URLs, and code made from
// strings (eval, new Function, setTimeout's string: 'unsafe-eval'). A
// script refused doesn't run; the console says why, and the document
// hears of it in a securitypolicyviolation event. Report-only policies
// only say so.

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// cspPolicy is one policy: its directives, by (lowercased) name.
type cspPolicy struct {
	dirs   map[string][]string
	report bool              // report-only
	raw    string            // as written
	ends   map[string]string // where its response's Reporting-Endpoints has reports go
}

// parseCSP parses a serialized policy list (policies split by commas).
// A meta element's can't have report-uri, frame-ancestors or sandbox.
func parseCSP(s string, report, meta bool) []*cspPolicy {
	var out []*cspPolicy
	for _, ps := range strings.Split(s, ",") {
		p := &cspPolicy{dirs: map[string][]string{}, report: report, raw: strings.TrimSpace(ps)}
		for _, d := range strings.Split(ps, ";") {
			// (split by ASCII white space only; one with anything else in it
			// that isn't printable ASCII is no directive)
			space := func(r rune) bool { return r == ' ' || r >= '\t' && r <= '\r' && r != '\v' }
			if strings.ContainsFunc(d, func(r rune) bool { return (r < ' ' || r > '~') && !space(r) }) {
				continue
			}
			f := strings.FieldsFunc(d, space)
			if len(f) == 0 {
				continue
			}
			name := strings.ToLower(f[0])
			if meta && (name == "report-uri" || name == "frame-ancestors" || name == "sandbox") {
				continue
			}
			if _, dup := p.dirs[name]; !dup {
				p.dirs[name] = f[1:]
			}
		}
		if len(p.dirs) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// pinSelf is ps for a document that inherits them from page: 'self' is
// page's origin in them still, whatever its own is (a data: URL's).
func pinSelf(ps []*cspPolicy, page *url.URL) []*cspPolicy {
	if page == nil || page.Scheme != "http" && page.Scheme != "https" {
		return ps
	}
	at := page.Scheme + "://" + page.Host
	var out []*cspPolicy
	for i, p := range ps {
		for name, l := range p.dirs {
			if !hasKeyword(l, "'self'") {
				continue
			}
			if out == nil {
				out = slices.Clone(ps)
			}
			if out[i] == p {
				q := *p
				q.dirs = maps.Clone(p.dirs)
				out[i] = &q
			}
			l = slices.Clone(l)
			for j, s := range l {
				if strings.EqualFold(s, "'self'") {
					l[j] = at
				}
			}
			out[i].dirs[name] = l
		}
	}
	if out == nil {
		return ps
	}
	return out
}

// headerCSP is a response's policies.
func headerCSP(h http.Header) []*cspPolicy {
	var out []*cspPolicy
	for _, v := range h.Values("Content-Security-Policy") {
		out = append(out, parseCSP(v, false, false)...)
	}
	for _, v := range h.Values("Content-Security-Policy-Report-Only") {
		out = append(out, parseCSP(v, true, false)...)
	}
	if len(out) > 0 {
		if ends := reportEndpoints(h); ends != nil {
			for _, p := range out {
				p.ends = ends
			}
		}
	}
	return out
}

// directive is the source list that governs kind (script-src-elem,
// script-src-attr, script-src), falling back as CSP 3 has it; ok false:
// none does.
func (p *cspPolicy) directive(kind string) (name string, list []string, ok bool) {
	base, _, _ := strings.Cut(kind, "-src")
	base += "-src"
	order := []string{kind, base, "default-src"}
	if kind == "frame-src" {
		order = []string{kind, "child-src", "default-src"}
		base = ""
	}
	switch kind {
	case "worker-src":
		order = []string{kind, "child-src", "script-src", "default-src"}
	case "base-uri", "form-action":
		order = []string{kind} // (they've no fallback)
	case base:
		order = order[1:]
	}
	for _, n := range order {
		if l, ok := p.dirs[n]; ok {
			return n, l, true
		}
	}
	return "", nil, false
}

func hasKeyword(list []string, kw string) bool {
	for _, s := range list {
		if strings.EqualFold(s, kw) {
			return true
		}
	}
	return false
}

// nonceOK says whether list has nonce n.
func nonceOK(list []string, n string) bool {
	if n == "" {
		return false
	}
	for _, s := range list {
		if len(s) > 8 && strings.EqualFold(s[:7], "'nonce-") && s[len(s)-1] == '\'' && s[7:len(s)-1] == n {
			return true
		}
	}
	return false
}

// hashOK says whether list has a hash of text.
func hashOK(list []string, text string) bool {
	var sums map[string]string
	for _, s := range list {
		ls := strings.ToLower(s)
		for _, alg := range []string{"sha256", "sha384", "sha512"} {
			if !strings.HasPrefix(ls, "'"+alg+"-") || !strings.HasSuffix(s, "'") {
				continue
			}
			if sums == nil {
				b := []byte(text)
				a, c, d := sha256.Sum256(b), sha512.Sum384(b), sha512.Sum512(b)
				sums = map[string]string{"sha256": base64.StdEncoding.EncodeToString(a[:]),
					"sha384": base64.StdEncoding.EncodeToString(c[:]), "sha512": base64.StdEncoding.EncodeToString(d[:])}
			}
			// (base64url is the same digest)
			v := strings.NewReplacer("-", "+", "_", "/").Replace(s[len(alg)+2 : len(s)-1])
			if strings.TrimRight(v, "=") == strings.TrimRight(sums[alg], "=") {
				return true
			}
		}
	}
	return false
}

// integrityOK says whether a script's integrity metadata names a hash
// list has (CSP 3: hash sources allow external scripts so pinned).
func integrityOK(list []string, integrity string) bool {
	any := false
	for _, m := range strings.Fields(integrity) {
		m, _, _ = strings.Cut(m, "?")
		alg, digest, ok := strings.Cut(m, "-")
		alg = strings.ToLower(alg)
		if !ok || alg != "sha256" && alg != "sha384" && alg != "sha512" {
			continue
		}
		if !slices.ContainsFunc(list, func(s string) bool {
			return len(s) > len(alg)+3 && strings.EqualFold(s[:len(alg)+2], "'"+alg+"-") && s[len(s)-1] == '\'' && s[len(alg)+2:len(s)-1] == digest
		}) {
			return false // (each hash it may be must be let)
		}
		any = true
	}
	return any
}

// evalHashes are list's 'eval-sha*-' sources, as hash sources.
func evalHashes(list []string) []string {
	var out []string
	for _, s := range list {
		if strings.HasPrefix(strings.ToLower(s), "'eval-sha") {
			out = append(out, "'"+s[6:])
		}
	}
	return out
}

// hasNonceOrHash says whether list has a nonce or hash source (they turn
// 'unsafe-inline' off).
func hasNonceOrHash(list []string) bool {
	for _, s := range list {
		ls := strings.ToLower(s)
		if strings.HasPrefix(ls, "'nonce-") || strings.HasPrefix(ls, "'sha256-") || strings.HasPrefix(ls, "'sha384-") || strings.HasPrefix(ls, "'sha512-") {
			return true
		}
	}
	return false
}

// inlineOK says whether list allows inline script text (attr: an event
// handler attribute or javascript: URL, which nonces don't cover and
// hashes only with 'unsafe-hashes').
func inlineOK(list []string, nonce, text string, attr bool) bool {
	if attr {
		if hasKeyword(list, "'unsafe-hashes'") && hashOK(list, text) {
			return true
		}
	} else if nonceOK(list, nonce) || hashOK(list, text) {
		return true
	}
	return hasKeyword(list, "'unsafe-inline'") && !hasNonceOrHash(list) && !hasKeyword(list, "'strict-dynamic'")
}

// urlOK says whether list allows a script from u (for a page at self).
func urlOK(list []string, u, self *url.URL, nonce string) bool {
	if nonceOK(list, nonce) {
		return true
	}
	if hasKeyword(list, "'strict-dynamic'") {
		return false // (host sources don't count: only nonces)
	}
	return sourceMatches(list, u, self)
}

// cspViolation is a script a policy refused (or, report-only, would).
type cspViolation struct {
	p         *cspPolicy
	directive string // the one that refused it
	effective string // the kind of script it was about
	blocked   string // "inline", "eval", or the URL
	sample    string
	clipped   bool // sample is as long as it's to be
}

// cspCheck checks a script against the document's policies: whether it
// may run, and the violations found (to report).
func (e *scriptEnv) cspCheck(ok func(list []string) bool, kind, blocked, sample string) (bool, []cspViolation) {
	return checkCSP(e.csp, ok, kind, blocked, sample)
}

func checkCSP(ps []*cspPolicy, ok func(list []string) bool, kind, blocked, sample string) (bool, []cspViolation) {
	allowed := true
	var vs []cspViolation
	for _, p := range ps {
		name, list, has := p.directive(kind)
		if !has || ok(list) {
			continue
		}
		vs = append(vs, cspViolation{p: p, directive: name, effective: kind, blocked: blocked, sample: sample})
		if !p.report {
			allowed = false
		}
	}
	return allowed, vs
}

// connectOK says whether e's policies let it connect to u, reporting it
// if not.
func (e *scriptEnv) connectOK(u *url.URL) bool {
	if len(e.csp) == 0 || u == nil {
		return true
	}
	ok, vs := e.cspCheck(func(l []string) bool { return sourceMatches(l, u, e.d.url) }, e.fetchKind(), reportedURL(u), "")
	e.cspReport(vs, nil, "connect to '"+u.String()+"'")
	return ok
}

// fetchKind is the directive that governs what's being fetched: a text
// track's is media's.
func (e *scriptEnv) fetchKind() string {
	if e.trackFetch {
		return "media-src"
	}
	return "connect-src"
}

// reportedURL is u as reports tell of it.
func reportedURL(u *url.URL) string {
	switch u.Scheme {
	case "http", "https", "ws", "wss":
		b := *u
		b.User, b.Fragment, b.RawFragment = nil, "", ""
		return b.String()
	}
	return u.Scheme
}

// cspReport tells the console of violations, and target (nil: the
// document) in securitypolicyviolation events, as a task.
func (e *scriptEnv) cspReport(vs []cspViolation, target *dom.Node, what string) {
	if len(vs) > 0 {
		e.post(e.cspTelling(vs, target, what))
	}
}

// cspTelling is cspReport, its events for the caller to send: what it
// returns does.
func (e *scriptEnv) cspTelling(vs []cspViolation, target *dom.Node, what string) func() {
	for _, v := range vs {
		verb := "Refused to "
		if v.p.report {
			verb = "[Report Only] Refused to "
		}
		e.log("error", verb+what+" because it violates the following Content Security Policy directive: \""+v.directive+" "+strings.Join(v.p.dirs[v.directive], " ")+"\".")
	}
	page, status := "", 200
	if e.d != nil && e.d.url != nil {
		page = reportedURL(e.d.url)
		if t := e.d.timing; t != nil && t.status != 0 {
			status = t.status
		}
	}
	file, line, col := "", 0, 0
	for _, f := range e.vm.CaptureStack(8) {
		if f.IsEval && f.Line > 0 && !strings.Contains(f.File, ":") {
			line, col = f.Line, f.Col // (code that gave itself a name, no URL)
			break
		}
		if strings.Contains(f.File, ":") && f.Line > 0 { // (else one of ours)
			if file, line, col = e.errorFile(f.File), f.Line, f.Col; strings.HasPrefix(f.File, "eval at ") {
				file = f.ScriptName
			}
			break
		}
	}
	if line == 0 && target != nil && e.d != nil && e.d.dom != nil {
		// (the page's own script: where it is there)
		if at := e.d.dom.ScriptPos[target]; at[0] > 0 {
			file, line, col = page, at[0], at[1]
		}
	}
	if u, err := url.Parse(file); err == nil && file != "" {
		u.RawQuery, u.ForceQuery = "", false // (Chrome's leaves out a script's query)
		file = reportedURL(u)
	}
	return func() {
		if e.d == nil || e.d.dom == nil {
			return
		}
		t := target
		if t == nil || !t.Connected() {
			t = e.d.dom.Root
		}
		for _, v := range vs {
			sample := v.sample
			if !v.clipped && !hasKeyword(v.p.dirs[v.directive], "'report-sample'") {
				sample = "" // (not asked for)
			}
			if len(sample) > 40 && !v.clipped {
				sample = clip16(sample, 40)
			}
			disposition := "enforce"
			if v.p.report {
				disposition = "report"
			}
			init := map[string]any{
				"documentURI": page, "referrer": e.d.referrer, "blockedURI": v.blocked, "violatedDirective": v.effective,
				"effectiveDirective": v.effective, "originalPolicy": v.p.raw, "sourceFile": file, "sample": sample,
				"disposition": disposition, "statusCode": float64(status), "lineNumber": float64(line), "columnNumber": float64(col),
			}
			tell := &violationReport{Page: page, Referrer: e.d.referrer, Blocked: v.blocked, Effective: v.effective, Policy: v.p.raw,
				File: file, Sample: sample, Disposition: disposition, Line: line, Col: col, Status: status}
			if e.cspSent == nil {
				e.cspSent = map[string]bool{}
			}
			e.z.sendViolation(v.p, tell, e.d.url, e.d.ends, e.cspSent)
			if e.worker != nil {
				e.call(e.selfCSPFn, js.Undefined, e.vm.ToValue(init))
				continue
			}
			e.uiEvent(t, "SecurityPolicyViolationEvent", "securitypolicyviolation", true, false, init)
		}
	}
}

// cspScriptOK says whether a <script> (from src, "" inline, with text)
// may run, reporting it if not.
func (e *scriptEnv) cspScriptOK(n *dom.Node, src, text string) bool {
	ok, report := e.cspScript(n, src, text, false)
	report()
	return ok
}

// cspScript says whether a <script> may run, and how to report what it
// violates (when its turn comes, for a parser's: the scripts before it
// have run).
func (e *scriptEnv) cspScript(n *dom.Node, src, text string, parser bool) (bool, func()) {
	if len(e.csp) == 0 {
		return true, func() {}
	}
	nonce := policyNonce(n)
	// ('strict-dynamic': what a script trusted inserts is trusted too)
	dynamic := func(l []string) bool { return !parser && hasKeyword(l, "'strict-dynamic'") }
	if src == "" {
		ok, vs := e.cspCheck(func(l []string) bool { return dynamic(l) || inlineOK(l, nonce, text, false) }, "script-src-elem", "inline", text)
		return ok, func() { e.cspReport(vs, n, "execute inline script") }
	}
	u, err := url.Parse(src)
	if err != nil {
		return false, func() {}
	}
	integrity := n.Attr("integrity")
	ok, vs := e.cspCheck(func(l []string) bool {
		return dynamic(l) || urlOK(l, u, e.d.url, nonce) || integrityOK(l, integrity)
	}, "script-src-elem", src, "")
	return ok, func() { e.cspReport(vs, n, "load the script '"+src+"'") }
}

// cspSheetOK says whether a <link> (rel=stylesheet, or preload as=style)
// may load src.
func (e *scriptEnv) cspSheetOK(n *dom.Node, src string) bool {
	if len(e.csp) == 0 {
		return true
	}
	u, err := url.Parse(src)
	if err != nil {
		return false
	}
	nonce := policyNonce(n)
	ok, vs := e.cspCheck(func(l []string) bool { return styleURLOK(l, u, e.d.url, nonce) }, "style-src-elem", src, "")
	e.cspReport(vs, n, "load the stylesheet '"+src+"'")
	return ok
}

// cspLinkOK says whether a javascript: URL, text, may run.
func (e *scriptEnv) cspLinkOK(text string) bool {
	if len(e.csp) == 0 {
		return true
	}
	ok, vs := e.cspCheck(func(l []string) bool { return inlineOK(l, "", text, true) }, "script-src-elem", "inline", text)
	e.cspReport(vs, nil, "run the JavaScript URL")
	return ok
}

// cspAttr says whether an event handler attribute may be text, and what
// it violates.
func (e *scriptEnv) cspAttr(text string) (bool, []cspViolation) {
	return e.cspCheck(func(l []string) bool { return inlineOK(l, "", text, true) }, "script-src-attr", "inline", text)
}

// handlerSeen is an event handler attribute the page's policy was asked
// about: as it was set, and what it said.
type handlerSeen struct {
	text string
	ok   bool
}

// noteHandler keeps what was said of n's attribute name.
func (e *scriptEnv) noteHandler(n *dom.Node, name, text string, ok bool) {
	if e.handlersSeen[n] == nil {
		if e.handlersSeen == nil {
			e.handlersSeen = map[*dom.Node]map[string]handlerSeen{}
		}
		e.handlersSeen[n] = map[string]handlerSeen{}
	}
	e.handlersSeen[n][name] = handlerSeen{text, ok}
}

// handlerOK says whether n's event handler attribute name, now text, may
// be one: asked (and told of, if not) once, as it's set.
func (e *scriptEnv) handlerOK(n *dom.Node, name, text string) bool {
	if len(e.csp) == 0 {
		return true
	}
	if h, ok := e.handlersSeen[n][name]; ok && h.text == text {
		return h.ok
	}
	ok, vs := e.cspAttr(text)
	if len(vs) > 0 {
		e.noteHandler(n, name, text, ok)
		e.cspReport(vs, n, "execute inline event handler")
	} else {
		delete(e.handlersSeen[n], name)
	}
	return ok
}

// errEvalRefused is what code made from a string, refused, throws.
var errEvalRefused = errors.New("Refused to evaluate a string as JavaScript because 'unsafe-eval' is not an allowed source of script in the following Content Security Policy directive")

// cspEvalOK says whether code may be made from string src (eval, new
// Function, a timer's string).
func (e *scriptEnv) cspEvalOK(src string, function, trusted bool) error {
	if len(e.csp) == 0 {
		return nil
	}
	if !trusted && e.wantsTrusted() {
		sink := "eval"
		if function {
			sink = "Function"
		}
		ok := false
		ex := e.vm.Try(func() {
			if s, made := e.byDefaultPolicy(trustedScript, src, sink); made {
				ok = s == src // (it can't be made another)
			} else {
				ok = e.sinkMismatch(sink, src)
			}
		})
		if !ok || ex != nil {
			return errors.New("Evaluating a string as JavaScript violates this document's Trusted Type assignment requirements.")
		}
	}
	return e.cspUnsafeEval(src)
}

// cspUnsafeEval is cspEvalOK by the policies' sources of script.
func (e *scriptEnv) cspUnsafeEval(src string) error {
	if len(e.csp) == 0 {
		return nil
	}
	typed := e.needsTrusted()
	ok, vs := e.cspCheck(func(l []string) bool {
		return hasKeyword(l, "'unsafe-eval'") || typed && hasKeyword(l, "'trusted-types-eval'") || hashOK(evalHashes(l), src)
	}, "script-src", "eval", src)
	e.cspReport(vs, nil, "evaluate a string as JavaScript")
	if ok {
		return nil
	}
	for _, v := range vs {
		if !v.p.report {
			return errors.New(errEvalRefused.Error() + ": \"" + v.directive + " " + strings.Join(v.p.dirs[v.directive], " ") + "\".")
		}
	}
	return errEvalRefused
}

// cspWasm is what compiling WebAssembly is refused with (nil: it isn't).
func (e *scriptEnv) cspWasm() error {
	if len(e.csp) == 0 {
		return nil
	}
	ok, vs := e.cspCheck(func(l []string) bool {
		return hasKeyword(l, "'unsafe-eval'") || hasKeyword(l, "'wasm-unsafe-eval'")
	}, "script-src", "wasm-eval", "")
	e.cspReport(vs, nil, "compile or instantiate WebAssembly module")
	if ok {
		return nil
	}
	v := vs[slices.IndexFunc(vs, func(v cspViolation) bool { return !v.p.report })]
	return errors.New("Compiling or instantiating WebAssembly module violates the following Content Security policy directive because neither 'wasm-eval' nor 'unsafe-eval' is an allowed source of script in the following Content Security Policy directive: \"" +
		v.directive + " " + strings.Join(v.p.dirs[v.directive], " ") + "\"")
}

// resolveIf is src (an attribute's) resolved, or "" if it's empty.
func (e *scriptEnv) resolveIf(src string) string {
	if src = strings.TrimSpace(src); src == "" {
		return ""
	}
	return e.resolve(src)
}

// cspMeta takes a <meta http-equiv=content-security-policy>'s policy, if
// n is one (in the head, as one counts only there).
func (e *scriptEnv) cspMeta(n *dom.Node) {
	if e.ran[n] {
		return
	}
	if s, ok := metaCSP(n); ok {
		e.ran[n] = true
		e.csp = append(e.csp, parseCSP(s, false, true)...)
		e.d.setPol(e.csp, e)
	}
}

// metaCSP is the policy a <meta> gives, if it's one that does.
func metaCSP(n *dom.Node) (string, bool) {
	if !n.Is(atom.Meta) || n.Namespace != "" || !strings.EqualFold(strings.TrimSpace(n.Attr("http-equiv")), "content-security-policy") {
		return "", false
	}
	in := false
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Is(atom.Head) {
			in = true
		}
	}
	return n.Attr("content"), in && n.HasAttr("content")
}

// policyNonce is the nonce element n is let by: none if it has "<script",
// "<style" or "<link" among its attributes, as one whose tag wasn't closed has
// (what was put in the page before a script would have its nonce).
func policyNonce(n *dom.Node) string {
	v := strings.Trim(n.Nonce(), " \t\n\f\r")
	if v == "" {
		return ""
	}
	for _, a := range n.Attrs {
		for _, s := range []string{a.Name, a.Value} {
			if strings.Contains(s, "<") {
				if s = strings.ToLower(s); strings.Contains(s, "<script") || strings.Contains(s, "<style") || strings.Contains(s, "<link") {
					return ""
				}
			}
		}
	}
	return v
}
