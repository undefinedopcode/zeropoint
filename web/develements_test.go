package web

import (
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// inspectedText is the tree shown.
func inspectedText(z *Zero) string {
	v, _, _, _ := z.inspected()
	var sb strings.Builder
	var walk func(its []zp.TreeItem)
	walk = func(its []zp.TreeItem) {
		for _, it := range its {
			sb.WriteString(it.Label + "\n")
			walk(it.Kids)
		}
	}
	walk(v.items)
	return sb.String()
}

// The tree goes into frames and shadow trees, and an element in one can
// be picked.
func TestInspectInside(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://a.test/": `<!doctype html><x-h></x-h><iframe srcdoc="<p id=deep>in</p>"></iframe>
<script>document.querySelector("x-h").attachShadow({mode: "open"}).innerHTML = "<i id=sh>s</i>"</script>`}}, "https://a.test/")
	if got := waitEval(t, z, `document.querySelector("iframe").contentDocument.getElementById("deep") ? "yes" : ""`); got != "yes" {
		t.Fatal("no frame")
	}
	z.inspect(true)
	z.doInspect()
	var f *zframe
	for _, f = range z.frames {
	}
	z.inspectNode(inspected{f.child, f.child.cur.dom.ByID("deep")})
	if s := inspectedText(z); !strings.Contains(s, "#document") || !strings.Contains(s, `<p id="deep">in</p>`) {
		t.Errorf("not in the frame:\n%s", s)
	}
	if v, _, _, _ := z.inspected(); v.el == nil || v.el.path != "#deep" {
		t.Errorf("picked %+v", v.el)
	}
	host := z.cur.dom.Root.Find(func(n *dom.Node) bool { return n.Tag == "x-h" })
	z.inspectNode(inspected{z, host.Shadow().FirstChild})
	if s := inspectedText(z); !strings.Contains(s, "#shadow-root") || !strings.Contains(s, `<i id="sh">s</i>`) {
		t.Errorf("not in the shadow tree:\n%s", s)
	}
	z.inspect(false)
	if len(z.ins.nodes) != 0 {
		t.Error("nodes kept")
	}
}
