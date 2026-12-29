package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// What a page's policy refused (or would) is told to the addresses the
// policy gives: report-uri's, or the one report-to names, which the
// Reporting-Endpoints header says where to find.

// cspViolationMax is how many reports a document sends.
const cspViolationMax = 100

// violationReport is a violation as it's told of.
type violationReport struct {
	Page, Referrer, Blocked, Effective, Policy, File, Sample, Disposition string
	Line, Col, Status                                                     int
}

// reportEndpoints reads a Reporting-Endpoints header: names and the
// addresses they stand for.
func reportEndpoints(h http.Header) map[string]string {
	var out map[string]string
	for _, v := range h.Values("Reporting-Endpoints") {
		for v != "" {
			name, rest, ok := strings.Cut(v, "=")
			rest = strings.TrimLeft(rest, " \t")
			if !ok || !strings.HasPrefix(rest, `"`) {
				return out
			}
			at, more, ok := strings.Cut(rest[1:], `"`)
			if !ok {
				return out
			}
			if out == nil {
				out = map[string]string{}
			}
			out[strings.TrimSpace(name)] = at
			// (parameters, which say nothing here, up to the next)
			_, v, _ = strings.Cut(more, ",")
		}
	}
	return out
}

// sendViolation sends r where policy p has it told, if it does: base is
// the document's URL. sent is what's been, which isn't again.
func (z *Zero) sendViolation(p *cspPolicy, r *violationReport, base *url.URL, ends map[string]string, sent map[string]bool) {
	if base == nil || base.Scheme != "http" && base.Scheme != "https" {
		return
	}
	var to []string
	named := false
	if l := p.dirs["report-to"]; len(l) > 0 {
		if p.ends != nil {
			ends = p.ends
		}
		if at, ok := ends[l[0]]; ok {
			to, named = []string{at}, true
		}
	} else {
		to = p.dirs["report-uri"]
	}
	if len(to) == 0 || len(sent) >= cspViolationMax {
		return
	}
	b, _ := json.Marshal([]any{r, to})
	if sent[string(b)] {
		return
	}
	sent[string(b)] = true
	orNull := func(n int) any {
		if n == 0 {
			return nil
		}
		return n
	}
	typ := "application/csp-report"
	var body []byte
	if named {
		typ = "application/reports+json"
		var file any
		if r.File != "" {
			file = r.File
		}
		ua := ""
		if nf, ok := z.baseFetcher().(*NetFetcher); ok {
			ua = nf.userAgent()
		}
		body, _ = json.Marshal([]any{map[string]any{"age": 0, "type": "csp-violation", "url": r.Page, "user_agent": ua, "body": map[string]any{
			"documentURL": r.Page, "referrer": r.Referrer, "blockedURL": r.Blocked, "effectiveDirective": r.Effective, "originalPolicy": r.Policy,
			"sourceFile": file, "sample": r.Sample, "disposition": r.Disposition, "statusCode": r.Status, "lineNumber": orNull(r.Line), "columnNumber": orNull(r.Col)}}})
	} else {
		m := map[string]any{"document-uri": r.Page, "referrer": r.Referrer, "violated-directive": r.Effective, "effective-directive": r.Effective,
			"original-policy": r.Policy, "disposition": r.Disposition, "blocked-uri": r.Blocked, "status-code": r.Status, "script-sample": r.Sample}
		if r.File != "" {
			m["source-file"], m["line-number"], m["column-number"] = r.File, r.Line, r.Col
		}
		body, _ = json.Marshal(map[string]any{"csp-report": m})
	}
	for _, s := range to {
		u, err := refURL(base, s)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || badPort(u) || named && u.Scheme != "https" {
			continue
		}
		go z.postReport(u, base, typ, body)
	}
}

// postReport posts a report of the page at from to u.
func (z *Zero) postReport(u, from *url.URL, typ string, body []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), beaconWait)
	defer cancel()
	page, h := origin(from), http.Header{"Accept": {"*/*"}, "Content-Type": {typ}}
	cross := origin(u) != page
	r := &Request{URL: u, Method: http.MethodPost, Header: h, Body: bytes.NewReader(body), Referrer: from, Dest: "report",
		Mode: "no-cors", Anonymous: cross, by: "-", NoSW: true}
	if cross {
		h.Set("Origin", page)
		if typ != "application/csp-report" {
			p, err := z.fetch.Fetch(ctx, &Request{URL: u, Method: http.MethodOptions, Header: preflightHeaders(http.MethodPost, h, page),
				Anonymous: true, Mode: "cors", Referrer: from, NoSW: true})
			if err != nil {
				return
			}
			p.Body.Close()
			if !preflightOK(p.Status, p.Header, http.MethodPost, h, page, false) {
				return
			}
			r.Mode = "cors"
		}
	}
	if resp, err := z.fetch.Fetch(ctx, r); err == nil {
		resp.Body.Close()
	}
}

// reportAncestors tells of a page, u, refused to a frame (or that would
// be) by its own policies: it's in those frames, nearest first.
func (z *Zero) reportAncestors(h http.Header, u *url.URL, ancestors []*url.URL, status int, referrer string) {
	sent, ends := map[string]bool{}, reportEndpoints(h)
	for _, p := range headerCSP(h) {
		l, ok := p.dirs["frame-ancestors"]
		if !ok {
			continue
		}
		for _, a := range ancestors {
			if ancestorOK(l, a, u) {
				continue
			}
			how := "enforce"
			if p.report {
				how = "report"
			}
			z.sendViolation(p, &violationReport{Page: reportedURL(u), Referrer: referrer, Blocked: reportedURL(a), Effective: "frame-ancestors",
				Policy: p.raw, Disposition: how, Status: status}, u, ends, sent)
			break
		}
	}
}

// ancestorOK says whether frame-ancestors source list l has a, a page a
// frame showing u is in: by its origin, which no source with a path is.
func ancestorOK(l []string, a, u *url.URL) bool {
	return sourceMatches(l, &url.URL{Scheme: a.Scheme, Host: a.Host}, u)
}

// prefetchOK says whether a page's policies let it prefetch u: each with a
// default-src must have a source list for something u is in.
func (e *scriptEnv) prefetchOK(u *url.URL) bool {
	yes := true
	var vs []cspViolation
	for _, p := range e.csp {
		if _, ok := p.dirs["default-src"]; !ok {
			continue
		}
		let := false
		for name, l := range p.dirs {
			switch name {
			case "default-src", "script-src", "script-src-elem", "style-src", "style-src-elem", "img-src", "connect-src", "object-src",
				"font-src", "manifest-src", "media-src", "child-src", "frame-src", "worker-src":
				let = let || sourceMatches(l, u, e.d.url)
			}
		}
		if !let {
			vs = append(vs, cspViolation{p: p, directive: "default-src", effective: "default-src", blocked: reportedURL(u)})
			yes = yes && p.report
		}
	}
	e.cspReport(vs, nil, "prefetch '"+u.String()+"'")
	return yes
}
