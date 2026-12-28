package web

// Snapshots, for working out why a page looks wrong: with
// ZEROPOINT_WEB_TRACE and ZEROPOINT_WEB_SNAPSHOT (a directory) set, a
// while after each click the document is written there as HTML, each
// element with where it was laid out and the computed styles that
// usually explain a look (data-zp), <style>s with the rules scripts gave
// them, and <html>'s and <body>'s custom properties (themes).

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// snapDelay is how long after a click a snapshot's taken.
var snapDelay = 1500 * time.Millisecond

// snapProps are the computed styles a snapshot gives each element.
var snapProps = []string{"display", "position", "top", "left", "z-index", "width", "height", "min-height", "max-height",
	"overflow-x", "overflow-y", "opacity", "transform", "visibility", "color", "background-color", "pointer-events",
	"background-image", "background-clip", "mask-image", "mask-size", "mask-position", "mask-repeat", "clip-path", "bottom",
	"white-space", "text-overflow", "-webkit-line-clamp", "-webkit-box-orient", "max-width", "min-width", "flex-direction",
	"flex-grow", "flex-shrink", "flex-basis", "word-break", "overflow-wrap", "font-size", "line-height"}

// snapLater writes a snapshot after a click has had time to change
// things.
func (e *scriptEnv) snapLater(why string) {
	dir := os.Getenv("ZEROPOINT_WEB_SNAPSHOT")
	if dir == "" {
		return
	}
	time.AfterFunc(snapDelay, func() {
		e.post(func() { e.snapshot(dir, why) })
	})
}

func (e *scriptEnv) snapshot(dir, why string) {
	z := e.z
	if z.cur != e.d {
		return
	}
	html := strings.Replace(z.snapshotHTML(e.d, true), " -->", " after "+why+" -->", 1)
	e.snapN++
	path := filepath.Join(dir, fmt.Sprintf("snapshot-%s-%d.html", time.Now().Format("150405"), e.snapN))
	if err := os.MkdirAll(dir, 0o700); err == nil {
		err = os.WriteFile(path, []byte(html), 0o600)
		if err == nil {
			e.log("trace", "snapshot after "+why+": "+path)
			return
		}
	}
	e.log("trace", "snapshot after "+why+" not written")
}

// snapshotHTML is the document d as it is, each element with its data-zp;
// without secrets, what fields named like passwords and tokens have is
// left out.
func (z *Zero) snapshotHTML(d *zeroDoc, secrets bool) string {
	z.scriptLayout()
	var rects map[*dom.Node][4]float32
	if z.page != nil {
		rects = z.page.Rects()
	}
	var sb strings.Builder
	at := "about:blank"
	if d.url != nil {
		at = d.url.String()
	}
	if !secrets {
		at = cleanURL(at)
	}
	sb.WriteString("<!-- zeropoint snapshot of " + strings.ReplaceAll(at, "--", "%2D%2D") + " -->\n")
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		switch n.Type {
		case dom.DocumentNode, dom.FragmentNode:
			for k := n.FirstChild; k != nil; k = k.Next {
				walk(k)
			}
		case dom.DoctypeNode:
			sb.WriteString("<!DOCTYPE " + n.Data + ">\n")
		case dom.TextNode:
			if p := n.Parent; p != nil && (p.Tag == "style" || p.Tag == "script") {
				sb.WriteString(n.Data)
				return
			}
			sb.WriteString(xmlText(n.Data))
		case dom.ElementNode:
			sb.WriteString("<" + n.Tag)
			hide := !secrets && (n.Tag == "input" && (strings.EqualFold(n.Attr("type"), "password") || secretField(n.Attr("name"))) ||
				n.Tag == "meta" && secretField(n.Attr("name")))
			for _, a := range n.Attrs {
				v := a.Value
				if hide && (a.Name == "value" || a.Name == "content") {
					v = hiddenValue
				}
				sb.WriteString(" " + a.Name + `="` + xmlAttr(v) + `"`)
			}
			sb.WriteString(` data-zp="` + xmlAttr(snapInfo(n, rects)) + `"`)
			sb.WriteString(">")
			if n.Tag == "style" {
				if o, ok := d.dom.CSSOM[n]; ok && o[0] == n.TextContent() {
					sb.WriteString("/* the rules scripts gave it */\n" + o[1])
					sb.WriteString("</style>")
					return
				}
			}
			if s := n.Shadow(); s != nil {
				sb.WriteString("<template shadowrootmode=open>")
				walk(s)
				sb.WriteString("</template>")
			}
			for k := n.FirstChild; k != nil; k = k.Next {
				walk(k)
			}
			sb.WriteString("</" + n.Tag + ">")
		}
	}
	walk(d.dom.Root)
	return sb.String()
}

// snapInfo is an element's data-zp: its box and computed styles.
func snapInfo(n *dom.Node, rects map[*dom.Node][4]float32) string {
	var parts []string
	if r, ok := rects[n]; ok {
		parts = append(parts, fmt.Sprintf("box %.0f,%.0f %.0fx%.0f", r[0], r[1], r[2], r[3]))
	} else {
		parts = append(parts, "no box")
	}
	c := style.Of(n)
	if c == nil {
		return strings.Join(append(parts, "unstyled"), "; ")
	}
	for _, p := range snapProps {
		if v, ok := style.Value(c.Style, p); ok {
			parts = append(parts, p+": "+v)
		}
	}
	if n.Namespace == "svg" && len(c.SVG) > 0 {
		keys := make([]string, 0, len(c.SVG))
		for k := range c.SVG {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k+": "+c.SVG[k])
		}
	}
	if n.Tag == "html" || n.Tag == "body" {
		vals := map[string][]css.Token{}
		c.Custom.Each(func(k string, v []css.Token) { vals[k] = v })
		keys := make([]string, 0, len(vals))
		for k := range vals {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k+": "+strings.TrimSpace(css.Serialize(vals[k])))
		}
	}
	return strings.Join(parts, "; ")
}

var xmlText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
var xmlAttr = strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;").Replace
