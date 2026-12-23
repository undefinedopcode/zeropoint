//go:build !sobek

package web

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// navigator.sendBeacon: a small POST the page doesn't wait for, that goes
// even as the page does (from its pagehide, say).

// errBeaconRefused: another origin's server wouldn't have it.
var errBeaconRefused = errors.New("the server didn't allow it: CORS")

const (
	// beaconMax is how many bytes of beacons a page may have on their way.
	beaconMax = 64 << 10
	// beaconWait is how long one has to be sent.
	beaconWait = 30 * time.Second
)

// sendBeacon is navigator.sendBeacon(url, data): whether it's on its way.
func (e *scriptEnv) sendBeacon(c js.Call) js.Value {
	const fail = "Failed to execute 'sendBeacon' on 'Navigator': "
	s := c.Arg(0).String()
	if !e.parses(s) {
		panic(e.vm.TypeError(fail + "Invalid URL '" + s + "'"))
	}
	u, err := url.Parse(resolveInW(e.baseOf(e.d.dom), s, nil)) // (in UTF-8, whatever the page is in)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		panic(e.vm.TypeError(fail + "Beacons are only supported over HTTP(S)."))
	}
	var body []byte
	typ := ""
	if e.beaconBody != nil {
		// (the prelude's: [body, content type], as fetch makes them)
		v, err := e.beaconBody(js.Undefined, c.Arg(1))
		if err != nil {
			panic(err)
		}
		if o := v.Object(); o != nil {
			switch b := o.Get("0").Export().(type) {
			case string:
				body = []byte(b)
			case []byte:
				body = append(body, b...)
			}
			if t := o.Get("1"); !t.IsNull() && !t.IsUndefined() {
				typ = t.String()
			}
		}
	}
	n := int64(len(body))
	if e.beacons.Add(n) > beaconMax {
		e.beacons.Add(-n)
		return js.False
	}
	ok := !badPort(u)
	if ok && len(e.csp) > 0 {
		allowed, vs := e.cspCheck(func(l []string) bool { return sourceMatches(l, u, e.d.url) }, "connect-src", u.String(), "")
		e.cspReport(vs, nil, "send a beacon to '"+u.String()+"'")
		ok = allowed
	}
	if !ok {
		e.beacons.Add(-n)
		return js.True // (as if the network had failed)
	}
	h := http.Header{"Accept": {"*/*"}}
	simple := true
	if typ != "" {
		h.Set("Content-Type", typ)
		simple = simpleHeader("content-type", typ)
	}
	page, z := origin(e.d.url), e.z
	cross := origin(u) != page
	r := &Request{URL: u, Method: http.MethodPost, Header: h, Body: bytes.NewReader(body), Referrer: e.d.url, ReferrerPolicy: z.docPolicy(),
		Mode: "no-cors", by: "beacon", life: e.ctx, NoSW: e.hidden}
	if e.goingPolicy != nil {
		r.ReferrerPolicy = *e.goingPolicy
	}
	if !simple {
		r.Mode = "cors"
		if cross {
			h.Set("Origin", page)
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(e.ctx), beaconWait)
	go func() {
		defer cancel()
		defer e.beacons.Add(-n)
		start := time.Now()
		err := func() error {
			if cross && !simple {
				p, err := z.fetch.Fetch(ctx, &Request{URL: u, Method: http.MethodOptions, Header: preflightHeaders(http.MethodPost, h, page),
					Anonymous: true, Mode: "cors", Referrer: r.Referrer, ReferrerPolicy: r.ReferrerPolicy, NoSW: true})
				if err != nil {
					return err
				}
				p.Body.Close()
				if !preflightOK(p.Status, p.Header, http.MethodPost, h, page, true) {
					return errBeaconRefused
				}
				if r.life.Err() != nil {
					r.NoSW = true // (its page has gone: the next one's worker isn't its)
				}
			}
			resp, err := z.fetch.Fetch(ctx, r)
			if err == nil {
				resp.Body.Close() // (nobody reads what it says)
			}
			return err
		}()
		took := time.Since(start).Round(time.Millisecond)
		e.post(func() {
			if err != nil {
				e.log("error", "beacon to "+u.String()+" failed: "+err.Error())
			} else {
				e.log("net", "beacon to "+u.String()+" sent ("+took.String()+")")
			}
		})
	}()
	return js.True
}
