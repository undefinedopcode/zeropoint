//go:build !sobek

package web

import (
	"testing"
	"time"
)

// A page's same-origin windows are realms of one engine (an about:blank
// frame's too, its origin its parent's); a cross-origin or sandboxed
// frame has an engine of its own.
func TestAgents(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var f = document.createElement("iframe"); f.id = "made"; document.body.appendChild(f);
</script><iframe id=same src="/inner"></iframe><iframe id=other src="https://b.com/"></iframe><iframe id=box sandbox="allow-scripts" srcdoc="<p>boxed"></iframe>`,
		"https://a.com/inner": `<!doctype html><p>inner`,
		"https://b.com/":      `<!doctype html><p>b`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	frame := func(id string) *scriptEnv {
		for n, f := range z.frames {
			if n.Attr("id") == id && f.child != nil {
				return f.child.liveScripts()
			}
		}
		t.Fatalf("no frame %s", id)
		return nil
	}
	top := z.liveScripts()
	for id, shared := range map[string]bool{"made": true, "same": true, "other": false, "box": false} {
		x := frame(id)
		if x == nil {
			t.Errorf("%s: no scripting", id)
			continue
		}
		if got := x.vm.SameEngine(top.vm) && x.agent == top.agent; got != shared {
			t.Errorf("%s: shares the page's engine: %v, want %v", id, got, shared)
		}
		if shared && x.vm.Realm() == top.vm.Realm() {
			t.Errorf("%s: the page's realm", id)
		}
	}
	if len(top.agent.envs) != 3 {
		t.Errorf("the page's agent has %d windows, want 3", len(top.agent.envs))
	}
}
