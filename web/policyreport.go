package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// What a page tried that its Permissions-Policy doesn't let it (or, by
// Permissions-Policy-Report-Only, wouldn't) is told to its
// ReportingObservers, and to the address the policy names for it.

// featPolicies are what a page's headers say of features: the allowlists
// that hold, those that are only told of, and where each has it told.
type featPolicies struct {
	lists, only   map[string][]string
	ends, onlyEnd map[string]string
}

// featureMessages are what Chrome's reports say, where that isn't that the
// feature "is not allowed in this document".
var featureMessages = map[string]string{
	"geolocation":    "Geolocation access has been blocked because of a permissions policy applied to the current document. See https://crbug.com/414348233 for more details.",
	"clipboard-read": "The Clipboard API has been blocked because of a permissions policy applied to the current document. See https://crbug.com/414348233 for more details.",
	"sync-xhr":       "Synchronous requests are disabled by permissions policy.",
}

// useFeature says whether the page may use feature (featureAllowed), which
// a script of it is about to, telling of it if it may not, or if that's to
// be told of only.
func (e *scriptEnv) useFeature(feature string, all bool) bool {
	ok := e.z.featureAllowed(feature, all)
	e.toldFeature(feature, ok)
	return ok
}

// toldFeature tells of feature being used, ok or not, if that's to be.
func (e *scriptEnv) toldFeature(feature string, ok bool) {
	if e.d == nil || e.worker != nil {
		return
	}
	p := e.z.featPolicy.Load()
	disposition, to := "enforce", ""
	switch {
	case !ok:
		if p != nil {
			to = p.ends[feature]
		}
	case p == nil || e.z.listAllows(p.only, feature, e.z.pageURL()):
		return
	default:
		disposition, to = "report", p.onlyEnd[feature]
	}
	file, line, col := e.scriptPlace()
	said := featureMessages[feature]
	if said == "" {
		said = feature + " is not allowed in this document."
	}
	body := map[string]any{"sourceFile": nil, "lineNumber": nil, "columnNumber": nil, "featureId": feature, "disposition": disposition,
		"message": "Permissions policy violation: " + said}
	if file != "" {
		body["sourceFile"] = file
	}
	if line > 0 {
		body["lineNumber"], body["columnNumber"] = float64(line), float64(col)
	}
	page := e.d.url
	if at := e.d.ends[to]; to != "" && at != "" && page != nil && (page.Scheme == "http" || page.Scheme == "https") {
		if u, err := refURL(page, at); err == nil && u.Scheme == "https" && !badPort(u) {
			ua := ""
			if nf, ok := e.z.baseFetcher().(*NetFetcher); ok {
				ua = nf.userAgent()
			}
			b, _ := json.Marshal([]any{map[string]any{"age": 0, "type": "permissions-policy-violation", "url": reportedURL(page), "user_agent": ua, "body": body}})
			go e.z.postReport(u, page, "application/reports+json", b)
		}
	}
	e.post(func() {
		if e.featureFn.IsObject() {
			e.call(e.featureFn, js.Undefined, e.value(body))
		}
	})
}

// scriptPlace is where the page's script that's running is, as reports have
// it: "" if none is.
func (e *scriptEnv) scriptPlace() (file string, line, col int) {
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
	return file, line, col
}

// headerFeatures reads a page's Permissions-Policy headers.
func headerFeatures(h http.Header) *featPolicies {
	all := func(string) bool { return true }
	p := &featPolicies{}
	p.lists, p.ends = parsePolicyEnds(h.Values("Permissions-Policy"), all)
	p.only, p.onlyEnd = parsePolicyEnds(h.Values("Permissions-Policy-Report-Only"), all)
	return p
}

// featureURL is what z's page is for the sake of features: a blob: one is
// of the origin that made it.
func (z *Zero) featureURL() *url.URL {
	u := z.pageURL()
	if u != nil && u.Scheme == "blob" {
		if in, err := url.Parse(u.Opaque); err == nil {
			return in
		}
	}
	return u
}
