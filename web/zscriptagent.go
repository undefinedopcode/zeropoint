//go:build !sobek

package web

import (
	"net/url"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Agents (docs/realms-design.md): a JS engine and the windows that are
// realms of it. A page's same-origin windows share one, as a browser's
// do, so each other's objects are theirs directly; a worker, and a
// cross-origin or opaque-origin window, has an engine of its own.
type agent struct {
	envs map[int]*scriptEnv // each live window's scripting, by realm id
	// depth is how many guarded calls are running, of any of its
	// windows: one window's guard can run inside another's script.
	depth int
}

// joinAgent gives e its runtime, for d: a new realm of the engine of a
// live window of e's page with d's origin, else an engine of its own.
func (e *scriptEnv) joinAgent(d *zeroDoc) {
	if e.worker == nil {
		if o := windowOrigin(e.z, d.url); o != "null" {
			if x := e.z.top().findAgent(o); x != nil {
				e.vm, e.agent = x.vm.NewRealm(), x.agent
			}
		}
	}
	if e.vm == nil {
		e.vm, e.agent = js.New(), &agent{envs: map[int]*scriptEnv{}}
	}
	e.agent.envs[e.vm.Realm()] = e
}

// leaveAgent takes e out of its agent's windows (its realm stays, as
// long as anything has its objects).
func (e *scriptEnv) leaveAgent() {
	if e.agent != nil && e.vm != nil && e.agent.envs[e.vm.Realm()] == e {
		delete(e.agent.envs, e.vm.Realm())
	}
}

// windowOrigin is the origin of z's document at u: "null" in a frame
// sandboxed without allow-same-origin.
func windowOrigin(z *Zero, u *url.URL) string {
	if h := z.host; h != nil && h.el.HasAttr("sandbox") && !hasToken(h.el.Attr("sandbox"), "allow-same-origin") {
		return "null"
	}
	return origin(u)
}

// findAgent is the scripting of a live window of z's frame tree (z and
// its frames) whose document has origin o, nil if none.
func (z *Zero) findAgent(o string) *scriptEnv {
	if x := z.liveScripts(); x != nil && x.agent != nil && x.worker == nil && x.d != nil && windowOrigin(z, x.d.url) == o {
		return x
	}
	for _, f := range z.frames {
		if f.child != nil {
			if x := f.child.findAgent(o); x != nil {
				return x
			}
		}
	}
	return nil
}
