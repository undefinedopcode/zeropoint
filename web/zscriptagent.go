package web

import (
	"net/url"
	"slices"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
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
	// Mutation observers may watch any of its documents: how many have been
	// made, the registrations there are, those with something to be told
	// (mutQueued: which is asked for).
	mutIDs, mutRegs int
	mutPending      []*mutObs
	mutQueued       bool
	mutHeld         bool // the page's parser is putting things in: they're told of together
	// entry is the window whose script or callback the browser began last:
	// what addresses given to location and window.open are relative to.
	entry *scriptEnv
	// contexts says some element's had an EditContext.
	contexts bool
	// sentBy, as one window's script sets another's location, is that
	// window, and sentIn the entered one.
	sentBy, sentIn *scriptEnv
	// since is when the outermost of them began (UnixNano; 0: none is
	// running).
	since atomic.Int64
	// asking is how many of its scripts have a dialog open, and asked how
	// long they've been, in all (ns).
	asking atomic.Int32
	asked  atomic.Int64
	// unloading is how many of its documents are being told they're going
	// (beforeunload, pagehide…): no window's opened meanwhile.
	unloading int
	// retiring are closed windows' realms, let go once no script runs.
	retiring []*js.Runtime
	// privs are the prelude's private keys (host.priv), by name.
	privs map[string]*js.Symbol
	// files are the user's files its pages were given, by the numbers
	// their Files have.
	files   map[int]*localFile
	fileSeq int
	// idbArmed: one of its windows has IndexedDB transactions to
	// deactivate once no script runs.
	idbArmed bool
	// idbCleaning: it's deactivating them (a transaction still
	// dispatching is armed again, for the next checkpoint).
	idbCleaning bool
	// ceOn: it has custom elements, or scoped registries for them.
	ceOn bool
	// reacting is the elements with reactions the DOM operation running
	// is to run when it ends (nil: none is, and they run at once).
	reacting *reactions
	// constructing are the constructors running for an element, and the
	// registry that is of.
	constructing map[*js.Object]*dom.Registry
}

// nodeObject is a node's object (dom.Node.Script): one per node in an
// engine, made in the realm of the window whose document the node was
// in (wrap), whichever window asks for it; it lives as long as the node.
type nodeObject struct {
	agent *agent
	obj   *js.Object
}

// wrapperOf is n's object in e's engine, if it has one.
func (e *scriptEnv) wrapperOf(n *dom.Node) (*js.Object, bool) {
	if w, ok := n.Script.(*nodeObject); ok && w.agent == e.agent {
		return w.obj, true
	}
	o, ok := e.wrappers[n] // (a node another engine has: a popup's)
	return o, ok
}

// setWrapper makes o n's object in e's engine.
func (e *scriptEnv) setWrapper(n *dom.Node, o *js.Object) {
	_, stamped := n.Script.(*scriptEnv)
	switch w, ok := n.Script.(*nodeObject); {
	case n.Script == nil || stamped:
		n.Script = &nodeObject{agent: e.agent, obj: o}
	case ok && w.agent == e.agent:
		w.obj = o
	default:
		e.wrappers[n] = o
	}
}

// retire lets e's realm go, when its engine's idle (else when it next
// is: guardErr calls retireDue).
func (e *scriptEnv) retire() {
	e.agent.retiring = append(e.agent.retiring, e.vm)
	e.agent.retireDue()
}

// retireDue retires the closed windows' realms, if no script runs.
func (a *agent) retireDue() {
	if a.depth > 0 || len(a.retiring) == 0 {
		return
	}
	keep := a.retiring[:0]
	for _, r := range a.retiring {
		if !r.Retire() {
			keep = append(keep, r)
		}
	}
	a.retiring = keep
}

// joinAgent gives e its runtime, for d: a new realm of the engine of a
// live window of e's page (or its group's) with d's origin, else an
// engine of its own. (Not of one in the page that's going, whose frames
// are still there: that engine would never go, nor the pages that ran in
// it, as an engine's first realm stays as long as it does.)
func (e *scriptEnv) joinAgent(d *zeroDoc) {
	if e.worker == nil {
		if o := windowOrigin(e.z, d.url); o != "null" {
			// (its page's windows, then its group's: a popup and its opener)
			for _, t := range e.z.groupTops() {
				if x := t.findAgent(o, e.z); x != nil {
					e.vm, e.agent = x.vm.NewRealm(), x.agent
					break
				}
			}
		}
	}
	if e.vm == nil {
		e.vm, e.agent = js.NewOver(builtinBase()), &agent{envs: map[int]*scriptEnv{}}
	}
	e.agent.envs[e.vm.Realm()] = e
	if d.dom.Script == nil {
		d.dom.Script = e
	}
}

// leaveAgent takes e out of its agent's windows (its realm stays, as
// long as anything has its objects).
func (e *scriptEnv) leaveAgent() {
	if e.agent == nil || e.vm == nil || e.agent.envs[e.vm.Realm()] != e {
		return
	}
	delete(e.agent.envs, e.vm.Realm())
	e.handOver()
	e.mutationsLeave()
	for _, x := range e.agent.envs {
		x.guests = slices.DeleteFunc(x.guests, func(g *scriptEnv) bool { return g == e })
	}
	e.wrappers = nil
	if e.vm.Realm() != 0 {
		e.retire()
	}
}

// windowOrigin is the origin of z's document at u: "null" in a frame
// sandboxed without allow-same-origin.
func windowOrigin(z *Zero, u *url.URL) string {
	if z.sandboxed("allow-same-origin") {
		return "null"
	}
	return origin(u)
}

// findAgent is the scripting of a live window of z's frame tree (z and
// its frames, but for not and its) whose document has origin o, nil if
// none.
func (z *Zero) findAgent(o string, not *Zero) *scriptEnv {
	if z == not {
		return nil
	}
	if x := z.liveScripts(); x != nil && x.agent != nil && x.worker == nil && x.d != nil && windowOrigin(z, x.d.url) == o {
		return x
	}
	for _, f := range z.frames {
		if f.child != nil {
			if x := f.child.findAgent(o, not); x != nil {
				return x
			}
		}
	}
	return nil
}

// realmFor is the window whose realm n's object is made in: the window
// of the document n's in, if it's of e's engine, else e (a document no
// window shows is its maker's, or else the realm's that first reaches
// it).
func (e *scriptEnv) realmFor(n *dom.Node) *scriptEnv {
	if x, ok := n.Script.(*scriptEnv); ok && x.agent == e.agent {
		return x // (its first document's, before it was adopted)
	}
	d := n.Doc()
	if d == nil || e.d == nil || d == e.d.dom {
		return e
	}
	if x := e.docOwner(d); x != nil {
		if x != e && x.agent == e.agent && !x.closed {
			return x
		}
		return e
	}
	if x := e.maker(d); x != nil {
		return x // (closed or not: its realm lives while this does)
	}
	return e
}

// thisEnv is the window of the realm c's this was made in (e if it's
// no window of e's engine's): a DOMParser's, or a DOMImplementation's,
// whose documents are that window's.
func (e *scriptEnv) thisEnv(c js.Call) *scriptEnv {
	if o := c.This.Object(); o != nil {
		if v, ok := e.vm.RealmOf(o); ok {
			if x := e.agent.envs[v.Realm()]; x != nil {
				return x
			}
		}
	}
	return e
}

// madeBy records x as the window that made the document root is, one
// no window shows (its nodes are x's realm's; its URL is x's).
func madeBy(root *dom.Node, x *scriptEnv) *dom.Node {
	if d := root.Doc(); d != nil {
		d.Script = x
	}
	return root
}

// maker is the window of e's engine that made d, if it's recorded.
func (e *scriptEnv) maker(d *dom.Document) *scriptEnv {
	if x, ok := d.Script.(*scriptEnv); ok && x.agent == e.agent {
		return x
	}
	return nil
}

// entry is the window whose script or callback the engine began with, that
// led to the native running now (e if it's no window of e's engine's).
func (e *scriptEnv) entry() *scriptEnv {
	if x := e.agent.envs[e.vm.Entry().Realm()]; x != nil {
		return x
	}
	return e
}

// caller is the window whose script called the native running now (e
// if it's no window of e's engine's).
func (e *scriptEnv) caller() *scriptEnv {
	if x := e.agent.envs[e.vm.Caller().Realm()]; x != nil {
		return x
	}
	return e
}
