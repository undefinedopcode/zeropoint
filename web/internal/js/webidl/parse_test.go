package webidl

import (
	"os"
	"strings"
	"testing"
)

func TestParseWebGL(t *testing.T) {
	srcs := map[string]string{}
	var order []string
	for _, n := range []string{"webgl.idl", "webgl2.idl"} {
		b, err := os.ReadFile("../../webgl/idl/" + n)
		if err != nil {
			t.Fatal(err)
		}
		srcs[n] = string(b)
		order = append(order, n)
	}
	f, err := Parse(srcs, order...)
	if err != nil {
		t.Fatal(err)
	}
	var base *Interface
	for _, i := range f.Interfaces {
		if i.Name == "WebGLRenderingContextBase" {
			base = i
		}
	}
	if base == nil || base.Kind != KindMixin {
		t.Fatal("no WebGLRenderingContextBase mixin")
	}
	var consts, ops int
	for _, m := range base.Members {
		switch m.Kind {
		case MemberConst:
			consts++
		case MemberOperation:
			ops++
		}
	}
	if consts < 290 || ops < 110 {
		t.Errorf("%d constants, %d operations", consts, ops)
	}
	if len(f.Typedefs) == 0 || len(f.Dictionaries) == 0 {
		t.Errorf("%d typedefs, %d dictionaries", len(f.Typedefs), len(f.Dictionaries))
	}
}

func TestParseDOM(t *testing.T) {
	src := `
[Exposed=Window]
interface Node : EventTarget {
  const unsigned short ELEMENT_NODE = 1;
  readonly attribute unsigned short nodeType;
  [CEReactions] attribute DOMString? nodeValue;
  [SameObject] readonly attribute NodeList childNodes;
  [CEReactions] Node insertBefore(Node node, Node? child);
  boolean isEqualNode(Node? otherNode);
};
[Exposed=Window]
interface NodeList {
  getter Node? item(unsigned long index);
  readonly attribute unsigned long length;
  iterable<Node>;
};
interface mixin ParentNode {
  [CEReactions, Unscopable] undefined append((Node or DOMString)... nodes);
};
Node includes ParentNode;
dictionary EventInit {
  boolean bubbles = false;
  required DOMString type;
  sequence<long> list = [];
};
enum ScrollBehavior { "auto", "instant", "smooth" };
callback EventHandlerNonNull = any (Event event);
typedef [EnforceRange] unsigned long long DOMTimeStamp;
partial interface Node { stringifier attribute USVString href; static Node make(optional long x = -1); };
`
	f, err := Parse(map[string]string{"dom.idl": src})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, i := range f.Interfaces {
		b.WriteString(i.Name + ":" + i.Inherits + ":" + strings.Join(i.Mixins, ",") + "|")
		for _, m := range i.Members {
			b.WriteString(m.Name + " " + m.Type.String())
			for _, a := range m.Args {
				b.WriteString(" " + a.Type.String())
				if a.Variadic {
					b.WriteString("...")
				}
				if a.Default != nil {
					b.WriteString("=" + a.Default.Value)
				}
			}
			b.WriteString(";")
		}
		b.WriteString("\n")
	}
	want := "Node:EventTarget:ParentNode|ELEMENT_NODE unsigned short;nodeType unsigned short;nodeValue DOMString?;childNodes NodeList;insertBefore Node Node Node?;isEqualNode boolean Node?;href USVString;make Node long=-1;\n" +
		"NodeList::|item Node? unsigned long;length unsigned long; Node;\n" +
		"ParentNode::|append undefined (Node or DOMString)...;"
	if got := b.String(); !strings.HasPrefix(got, want) {
		t.Errorf("got\n%s", got)
	}
	if len(f.Enums) != 1 || len(f.Enums[0].Values) != 3 || len(f.Callbacks) != 1 || f.Typedefs[0].Type.Name != "unsigned long long" ||
		!f.Typedefs[0].Type.ExtAttrs.Has("EnforceRange") || !f.Dictionaries[0].Members[1].Required {
		t.Errorf("enums %v callbacks %v typedefs %v", f.Enums, f.Callbacks, f.Typedefs[0].Type)
	}
}

func TestGenerateWebGL(t *testing.T) {
	var files []string
	for _, n := range []string{"webgl.idl", "webgl2.idl"} {
		files = append(files, "../../webgl/idl/"+n)
	}
	// (what they use from other specs)
	dir := t.TempDir()
	extra := dir + "/extra.idl"
	if err := os.WriteFile(extra, []byte(`dictionary EventInit { boolean bubbles = false; boolean cancelable = false; boolean composed = false; };
interface Event { readonly attribute DOMString type; };
typedef (ImageBitmap or ImageData or HTMLImageElement or HTMLCanvasElement or HTMLVideoElement or OffscreenCanvas or VideoFrame) TexImageSource;`), 0o644); err != nil {
		t.Fatal(err)
	}
	files = append(files, extra)
	cfgPath := dir + "/c.json"
	if err := os.WriteFile(cfgPath, []byte(`{"Package": "x", "Enums": {"PredefinedColorSpace": ["srgb", "display-p3"]},
		"Externs": ["HTMLCanvasElement", "OffscreenCanvas", "ImageBitmap", "ImageData", "HTMLImageElement", "HTMLVideoElement", "VideoFrame"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := GenerateFiles(cfgPath, files...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "func InstallWebGL2RenderingContext(") {
		t.Error("no WebGL2RenderingContext")
	}
}
