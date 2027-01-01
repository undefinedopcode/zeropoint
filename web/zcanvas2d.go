package web

// CanvasRenderingContext2D's members, and CanvasGradient, CanvasPattern,
// Path2D, ImageData and TextMetrics.

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/go-text/typesetting/font"
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// defaultCanvasFont is a context's font until one's set.
var defaultCanvasFont = style.Font{Families: []string{"sans-serif"}, Size: 10, Weight: 400, Style: "normal", Stretch: 100}

func (e *scriptEnv) setupContext2D(fname func(js.Value, string) js.Value, argErr func(iface, what string, need, got int)) {
	vm := e.vm
	const iface = "CanvasRenderingContext2D"
	proto := e.ctor(iface, nil)
	this := func(c js.Call) *canvasEl {
		if o := c.This.Object(); o != nil {
			if v := o.Slot(ctxSym); v != nil {
				if ce, ok := v.(*canvasEl); ok {
					return ce
				}
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	num := func(c js.Call, i int) float64 { return c.Arg(i).ToNumber() }
	need := func(c js.Call, what string, n int) {
		if len(c.Args) < n {
			argErr(iface, what, n, len(c.Args))
		}
	}
	def := func(p *js.Object, name string, f func(c js.Call) js.Value) {
		p.Define(name, fname(vm.ToValue(f), name), js.Default)
	}
	// m defines a method; draw ones ask for a frame afterwards.
	m := func(name string, args int, draw bool, f func(ce *canvasEl, c js.Call) js.Value) {
		def(proto, name, func(c js.Call) js.Value {
			ce := this(c)
			if v, ok := e.relevant(c, proto, name); ok {
				return v
			}
			need(c, name, args)
			r := f(ce, c)
			if draw {
				e.canvasDrawn(ce)
			}
			if r.IsUndefined() {
				return js.Undefined
			}
			return r
		})
	}
	acc := func(p *js.Object, name string, get func(c js.Call) js.Value, set func(c js.Call, v js.Value)) {
		g := fname(vm.ToValue(get), "get "+name)
		var s js.Value
		if set != nil {
			s = fname(vm.ToValue(func(c js.Call) js.Value { set(c, c.Arg(0)); return js.Undefined }), "set "+name)
		}
		p.DefineAccessor(name, g.Object(), s.Object(), js.Enumerable|js.Configurable)
	}
	cacc := func(name string, get func(ce *canvasEl) js.Value, set func(ce *canvasEl, v js.Value)) {
		var s func(c js.Call, v js.Value)
		if set != nil {
			s = func(c js.Call, v js.Value) { set(this(c), v) }
		}
		acc(proto, name, func(c js.Call) js.Value { return get(this(c)) }, s)
	}
	// finiteNum sets a number state when it's finite (and positive, if
	// asked): others are ignored, as the spec says.
	finiteNum := func(name string, positive bool, get func(s *canvas2d.State) *float64) {
		cacc(name, func(ce *canvasEl) js.Value { return vm.ToValue(*get(&ce.ctx.S)) }, func(ce *canvasEl, v js.Value) {
			f := v.ToNumber()
			if math.IsNaN(f) || math.IsInf(f, 0) || positive && f <= 0 {
				return
			}
			*get(&ce.ctx.S) = f
		})
	}
	// enum sets a keyword state when it's one of its values.
	enum := func(name, initial string, values ...string) {
		cacc(name, func(ce *canvasEl) js.Value {
			if v, ok := ce.ctx.S.Text[name]; ok {
				return vm.ToValue(v)
			}
			return vm.ToValue(initial)
		}, func(ce *canvasEl, v js.Value) {
			s := v.String()
			for _, ok := range values {
				if s == ok {
					ce.ctx.S.Text[name] = s
					return
				}
			}
		})
	}
	textState := func(ce *canvasEl, name, initial string) string {
		if v, ok := ce.ctx.S.Text[name]; ok {
			return v
		}
		return initial
	}

	cacc("canvas", func(ce *canvasEl) js.Value { return e.wrap(ce.n) }, nil)

	// State.
	m("save", 0, false, func(ce *canvasEl, c js.Call) js.Value { ce.ctx.Save(); return js.Undefined })
	m("restore", 0, false, func(ce *canvasEl, c js.Call) js.Value { ce.ctx.Restore(); return js.Undefined })
	m("reset", 0, true, func(ce *canvasEl, c js.Call) js.Value {
		clear(ce.bmp.Pix)
		ce.fresh()
		ce.ctx.Reset()
		return js.Undefined
	})
	m("isContextLost", 0, false, func(ce *canvasEl, c js.Call) js.Value { return vm.ToValue(false) })
	m("getContextAttributes", 0, false, func(ce *canvasEl, c js.Call) js.Value {
		o := vm.NewObject()
		o.Set("alpha", js.Bool(!ce.opaque))
		o.Set("colorSpace", js.Str(colorSpaceName(ce.p3)))
		o.Set("colorType", js.Str("unorm8"))
		o.Set("desynchronized", js.Bool(ce.desync))
		tone := vm.NewObject()
		tone.Set("mode", js.Str("standard"))
		o.Set("toneMapping", tone.Value())
		o.Set("willReadFrequently", js.Bool(ce.willRead))
		return o.Value()
	})

	// Transforms.
	m("scale", 2, false, func(ce *canvasEl, c js.Call) js.Value { ce.ctx.Scale(num(c, 0), num(c, 1)); return js.Undefined })
	m("rotate", 1, false, func(ce *canvasEl, c js.Call) js.Value { ce.ctx.Rotate(num(c, 0)); return js.Undefined })
	m("translate", 2, false, func(ce *canvasEl, c js.Call) js.Value {
		ce.ctx.Translate(num(c, 0), num(c, 1))
		return js.Undefined
	})
	m("transform", 6, false, func(ce *canvasEl, c js.Call) js.Value {
		ce.ctx.Transform(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5))
		return js.Undefined
	})
	m("setTransform", 0, false, func(ce *canvasEl, c js.Call) js.Value {
		switch {
		case len(c.Args) >= 6:
			ce.ctx.SetTransform(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5))
		case len(c.Args) == 0 || c.Arg(0).IsUndefined():
			ce.ctx.S.M = icon.Identity
		default:
			o := c.Arg(0).Object()
			ok := o != nil
			if !ok {
				panic(vm.TypeError("Failed to execute 'setTransform' on 'CanvasRenderingContext2D': The provided value is not of type 'DOMMatrix2DInit'."))
			}
			t := e.matrixOf(o, "setTransform' on 'CanvasRenderingContext2D")
			ce.ctx.SetTransform(t[0], t[1], t[2], t[3], t[4], t[5])
		}
		return js.Undefined
	})
	m("resetTransform", 0, false, func(ce *canvasEl, c js.Call) js.Value { ce.ctx.S.M = icon.Identity; return js.Undefined })
	m("getTransform", 0, false, func(ce *canvasEl, c js.Call) js.Value {
		t := ce.ctx.S.M
		if dm := vm.Global().Get("DOMMatrix").Object(); dm != nil {
			if r, err := vm.Construct(dm.Value(), vm.NewArray(js.Float(t[0]), js.Float(t[1]), js.Float(t[2]), js.Float(t[3]), js.Float(t[4]), js.Float(t[5])).Value()); err == nil {
				return r.Value()
			}
		}
		o := vm.NewObject()
		for i, k := range []string{"a", "b", "c", "d", "e", "f"} {
			o.Set(k, js.Float(t[i]))
		}
		return o.Value()
	})

	// Compositing and styles.
	cacc("globalAlpha", func(ce *canvasEl) js.Value { return vm.ToValue(float64(ce.ctx.S.Alpha)) }, func(ce *canvasEl, v js.Value) {
		if f := v.ToNumber(); f >= 0 && f <= 1 {
			ce.ctx.S.Alpha = float32(f)
		}
	})
	cacc("globalCompositeOperation", func(ce *canvasEl) js.Value { return vm.ToValue(ce.ctx.S.OpName) }, func(ce *canvasEl, v js.Value) {
		s := v.String()
		if op, ok := canvas2d.Ops[s]; ok {
			ce.ctx.S.Op, ce.ctx.S.OpName = op, s
			return
		}
	})
	styleAcc := func(name string, get func(s *canvas2d.State) *canvas2d.Style) {
		cacc(name, func(ce *canvasEl) js.Value {
			st := get(&ce.ctx.S)
			if o, ok := st.Obj.(*js.Object); ok && o != nil {
				return o.Value()
			}
			return vm.ToValue(st.Text)
		}, func(ce *canvasEl, v js.Value) {
			st := get(&ce.ctx.S)
			if o := v.Object(); o != nil {
				if g := o.Slot(gradSym); g != nil {
					*st = canvas2d.Style{Grad: g.(*canvas2d.Gradient), Obj: o}
					return
				}
				if p := o.Slot(patSym); p != nil {
					pp := p.(*canvas2d.Pattern)
					*st = canvas2d.Style{Pat: pp, Obj: o}
					if e.patTaint[pp] {
						ce.tainted = true
					}
					return
				}
			}
			if col, ok := canvasColor(v.String()); ok {
				*st = canvas2d.Style{Color: premul(col), Text: col.CanvasText()}
			}
		})
	}
	styleAcc("fillStyle", func(s *canvas2d.State) *canvas2d.Style { return &s.Fill })
	styleAcc("strokeStyle", func(s *canvas2d.State) *canvas2d.Style { return &s.Stroke })

	// Lines.
	finiteNum("lineWidth", true, func(s *canvas2d.State) *float64 { return &s.Line.Width })
	finiteNum("miterLimit", true, func(s *canvas2d.State) *float64 { return &s.Line.MiterLimit })
	finiteNum("lineDashOffset", false, func(s *canvas2d.State) *float64 { return &s.Line.DashOffset })
	cacc("lineCap", func(ce *canvasEl) js.Value {
		return vm.ToValue(map[icon.Cap]string{icon.CapButt: "butt", icon.CapRound: "round", icon.CapSquare: "square"}[ce.ctx.S.Line.Cap])
	}, func(ce *canvasEl, v js.Value) {
		if cp, ok := map[string]icon.Cap{"butt": icon.CapButt, "round": icon.CapRound, "square": icon.CapSquare}[v.String()]; ok {
			ce.ctx.S.Line.Cap = cp
		}
	})
	cacc("lineJoin", func(ce *canvasEl) js.Value {
		return vm.ToValue(map[icon.Join]string{icon.JoinMiter: "miter", icon.JoinRound: "round", icon.JoinBevel: "bevel"}[ce.ctx.S.Line.Join])
	}, func(ce *canvasEl, v js.Value) {
		if j, ok := map[string]icon.Join{"miter": icon.JoinMiter, "round": icon.JoinRound, "bevel": icon.JoinBevel}[v.String()]; ok {
			ce.ctx.S.Line.Join = j
		}
	})
	m("setLineDash", 1, false, func(ce *canvasEl, c js.Call) js.Value {
		var ds []float64
		for _, x := range vm.IDLSequence(c.Arg(0)) { // (any iterable: a generator too)
			ds = append(ds, vm.ToNumber(x))
		}
		for _, d := range ds {
			if d < 0 || math.IsNaN(d) || math.IsInf(d, 0) {
				return js.Undefined
			}
		}
		if len(ds)%2 == 1 {
			ds = append(ds, ds...)
		}
		ce.ctx.S.Line.Dashes = ds
		return js.Undefined
	})
	m("getLineDash", 0, false, func(ce *canvasEl, c js.Call) js.Value {
		out := make([]any, len(ce.ctx.S.Line.Dashes))
		for i, d := range ce.ctx.S.Line.Dashes {
			out[i] = d
		}
		return vm.ToValue(out)
	})

	// Shadows.
	finiteNum("shadowOffsetX", false, func(s *canvas2d.State) *float64 { return &s.ShadowX })
	finiteNum("shadowOffsetY", false, func(s *canvas2d.State) *float64 { return &s.ShadowY })
	cacc("shadowBlur", func(ce *canvasEl) js.Value { return vm.ToValue(ce.ctx.S.ShadowBlur) }, func(ce *canvasEl, v js.Value) {
		if f := v.ToNumber(); f >= 0 && !math.IsInf(f, 0) {
			ce.ctx.S.ShadowBlur = f
		}
	})
	cacc("shadowColor", func(ce *canvasEl) js.Value { return vm.ToValue(ce.ctx.S.ShadowColor.Text) }, func(ce *canvasEl, v js.Value) {
		if col, ok := canvasColor(v.String()); ok {
			ce.ctx.S.ShadowColor = canvas2d.Style{Color: premul(col), Text: col.CanvasText()}
		}
	})

	// Images.
	cacc("imageSmoothingEnabled", func(ce *canvasEl) js.Value { return vm.ToValue(ce.ctx.S.Smoothing) },
		func(ce *canvasEl, v js.Value) { ce.ctx.S.Smoothing = v.Truthy() })
	cacc("imageSmoothingQuality", func(ce *canvasEl) js.Value { return vm.ToValue(ce.ctx.S.SmoothingQ) }, func(ce *canvasEl, v js.Value) {
		if s := v.String(); s == "low" || s == "medium" || s == "high" {
			ce.ctx.S.SmoothingQ = s
		}
	})
	cacc("filter", func(ce *canvasEl) js.Value { return vm.ToValue(textState(ce, "filter", "none")) }, func(ce *canvasEl, v js.Value) {
		if e.d == nil || e.d.styler == nil {
			return
		}
		size := float32(10)
		if cs := style.Of(ce.n); cs != nil {
			size = cs.Font.Size
		}
		fs, ok := e.d.styler.CanvasFilter(v.String(), size)
		if !ok {
			return
		}
		ce.ctx.S.Filters = canvasFilters(fs)
		ce.ctx.S.Text["filter"] = v.String()
	})

	// Text state.
	cacc("font", func(ce *canvasEl) js.Value { return vm.ToValue(textState(ce, "font", "10px sans-serif")) }, func(ce *canvasEl, v js.Value) {
		if e.d == nil || e.d.styler == nil {
			return
		}
		size := float32(10)
		if cs := style.Of(ce.n); cs != nil && ce.n.Parent != nil {
			size = cs.Font.Size
		}
		f, ok := e.d.styler.CanvasFont(v.String(), size)
		if !ok {
			return
		}
		ce.setFont(f)
	})
	enum("textAlign", "start", "start", "end", "left", "right", "center")
	enum("textBaseline", "alphabetic", "top", "hanging", "middle", "alphabetic", "ideographic", "bottom")
	enum("direction", "inherit", "ltr", "rtl", "inherit")
	enum("fontKerning", "auto", "auto", "normal", "none")
	cacc("fontStretch", func(ce *canvasEl) js.Value {
		for _, x := range canvasStretches {
			if x.pct == ce.fontOf().Stretch {
				return js.Str(x.name)
			}
		}
		return js.Str("normal")
	}, func(ce *canvasEl, v js.Value) {
		for _, x := range canvasStretches {
			if x.name == v.String() {
				f := ce.fontOf()
				f.Stretch = x.pct
				ce.setFont(f)
			}
		}
	})
	cacc("fontVariantCaps", func(ce *canvasEl) js.Value { return js.Str(cmp.Or(ce.fontOf().Caps, "normal")) }, func(ce *canvasEl, v js.Value) {
		switch s := v.String(); s {
		case "normal", "small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps":
			f := ce.fontOf()
			f.Caps = map[bool]string{false: s}[s == "normal"]
			ce.setFont(f)
		}
	})
	cacc("lang", func(ce *canvasEl) js.Value { return js.Str(textState(ce, "lang", "inherit")) }, func(ce *canvasEl, v js.Value) {
		ce.ctx.S.Text["lang"] = v.String()
	})
	enum("textRendering", "auto", "auto", "optimizeSpeed", "optimizeLegibility", "geometricPrecision")
	for _, k := range []string{"letterSpacing", "wordSpacing"} {
		k := k
		cacc(k, func(ce *canvasEl) js.Value { return vm.ToValue(textState(ce, k, "0px")) }, func(ce *canvasEl, v js.Value) {
			if s, ok := spacingOf(v.String()); ok {
				ce.ctx.S.Text[k] = s
			}
		})
	}

	// Paths.
	m("beginPath", 0, false, func(ce *canvasEl, c js.Call) js.Value { ce.ctx.BeginPath(); return js.Undefined })
	m("closePath", 0, false, func(ce *canvasEl, c js.Call) js.Value { ce.ctx.ClosePath(); return js.Undefined })
	pathMethods := func(p *js.Object, iface string, ctxOf func(c js.Call) *canvas2d.Context) {
		pm := func(name string, args int, f func(x *canvas2d.Context, c js.Call)) {
			def(p, name, func(c js.Call) js.Value {
				x := ctxOf(c)
				if len(c.Args) < args {
					argErr(iface, name, args, len(c.Args))
				}
				f(x, c)
				return js.Undefined
			})
		}
		negative := func(what string, r float64) {
			panic(e.domErr("IndexSizeError", "Failed to execute '"+what+"' on '"+iface+"': The radius provided ("+
				strconv.FormatFloat(r, 'f', -1, 64)+") is negative."))
		}
		pm("moveTo", 2, func(x *canvas2d.Context, c js.Call) { x.MoveTo(num(c, 0), num(c, 1)) })
		pm("lineTo", 2, func(x *canvas2d.Context, c js.Call) { x.LineTo(num(c, 0), num(c, 1)) })
		pm("quadraticCurveTo", 4, func(x *canvas2d.Context, c js.Call) {
			x.QuadraticCurveTo(num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		})
		pm("bezierCurveTo", 6, func(x *canvas2d.Context, c js.Call) {
			x.BezierCurveTo(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5))
		})
		pm("arc", 5, func(x *canvas2d.Context, c js.Call) {
			if !x.Arc(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), c.Arg(5).Truthy()) {
				negative("arc", num(c, 2))
			}
		})
		pm("arcTo", 5, func(x *canvas2d.Context, c js.Call) {
			if !x.ArcTo(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4)) {
				negative("arcTo", num(c, 4))
			}
		})
		pm("ellipse", 7, func(x *canvas2d.Context, c js.Call) {
			if !x.Ellipse(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5), num(c, 6), c.Arg(7).Truthy()) {
				r := num(c, 2)
				if r >= 0 {
					r = num(c, 3)
				}
				negative("ellipse", r)
			}
		})
		pm("rect", 4, func(x *canvas2d.Context, c js.Call) { x.Rect(num(c, 0), num(c, 1), num(c, 2), num(c, 3)) })
		pm("roundRect", 4, func(x *canvas2d.Context, c js.Call) {
			x.RoundRect(num(c, 0), num(c, 1), num(c, 2), num(c, 3), e.radii(c.Arg(4), iface))
		})
	}
	pathMethods(proto, iface, func(c js.Call) *canvas2d.Context { return this(c).ctx })

	// Path2D.
	p2 := vm.NewObject()
	path2d := func(v js.Value) *canvas2d.Context {
		if o := v.Object(); o != nil {
			if x := o.Slot(path2Sym); x != nil {
				if p, ok := x.(*canvas2d.Context); ok {
					return p
				}
			}
		}
		return nil
	}
	p2ctor := ctorFunc(vm, func(c js.Call) *js.Object {
		p := canvas2d.New(canvas2d.NewBitmap(0, 0))
		switch a := c.Arg(0); {
		case a.IsUndefined():
		case path2d(a) != nil:
			p.AppendPath(path2d(a).Path(), icon.Identity)
		default:
			if segs, err := icon.ParsePath(a.String()); err == nil {
				p.AppendPath(segs, icon.Identity)
			}
		}
		c.This.Object().SetSlot(path2Sym, p)
		return nil
	}).Object()
	e.ifaceObject("Path2D", p2ctor, p2)
	p2this := func(c js.Call) *canvas2d.Context {
		if p := path2d(c.This); p != nil {
			return p
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	pathMethods(p2, "Path2D", p2this)
	def(p2, "closePath", func(c js.Call) js.Value { p2this(c).ClosePath(); return js.Undefined })
	def(p2, "addPath", func(c js.Call) js.Value {
		p := p2this(c)
		q := path2d(c.Arg(0))
		if q == nil {
			panic(vm.TypeError("Failed to execute 'addPath' on 'Path2D': parameter 1 is not of type 'Path2D'."))
		}
		t := icon.Identity
		if o := c.Arg(1).Object(); o != nil {
			t = e.matrixOf(o, "addPath' on 'Path2D")
		}
		p.AppendPath(q.Path(), t)
		return js.Undefined
	})

	// Drawing. fill/stroke/clip take an optional Path2D first and an
	// optional fill rule.
	rule := func(v js.Value) bool {
		if v.IsUndefined() {
			return false
		}
		switch v.String() {
		case "evenodd":
			return true
		case "nonzero":
			return false
		}
		panic(vm.TypeError("Failed to execute on 'CanvasRenderingContext2D': The provided value '" + v.String() + "' is not a valid enum value of type CanvasFillRule."))
	}
	m("fill", 0, true, func(ce *canvasEl, c js.Call) js.Value {
		if p := path2d(c.Arg(0)); p != nil {
			ce.ctx.FillUser(p.Path(), rule(c.Arg(1)))
		} else {
			ce.ctx.Fill(rule(c.Arg(0)))
		}
		return js.Undefined
	})
	m("stroke", 0, true, func(ce *canvasEl, c js.Call) js.Value {
		if p := path2d(c.Arg(0)); p != nil {
			ce.ctx.StrokeUser(p.Path())
		} else {
			ce.ctx.Stroke()
		}
		return js.Undefined
	})
	m("clip", 0, false, func(ce *canvasEl, c js.Call) js.Value {
		if p := path2d(c.Arg(0)); p != nil {
			ce.ctx.ClipUser(p.Path(), rule(c.Arg(1)))
		} else {
			ce.ctx.Clip(rule(c.Arg(0)))
		}
		return js.Undefined
	})
	m("isPointInPath", 2, false, func(ce *canvasEl, c js.Call) js.Value {
		if p := path2d(c.Arg(0)); p != nil {
			return vm.ToValue(ce.ctx.IsPointInPath(p.Path(), true, num(c, 1), num(c, 2), rule(c.Arg(3))))
		}
		return vm.ToValue(ce.ctx.IsPointInPath(nil, false, num(c, 0), num(c, 1), rule(c.Arg(2))))
	})
	m("isPointInStroke", 2, false, func(ce *canvasEl, c js.Call) js.Value {
		if p := path2d(c.Arg(0)); p != nil {
			return vm.ToValue(ce.ctx.IsPointInStroke(p.Path(), true, num(c, 1), num(c, 2)))
		}
		return vm.ToValue(ce.ctx.IsPointInStroke(nil, false, num(c, 0), num(c, 1)))
	})
	m("fillRect", 4, true, func(ce *canvasEl, c js.Call) js.Value {
		ce.ctx.FillRect(num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		return js.Undefined
	})
	m("strokeRect", 4, true, func(ce *canvasEl, c js.Call) js.Value {
		ce.ctx.StrokeRect(num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		return js.Undefined
	})
	m("clearRect", 4, true, func(ce *canvasEl, c js.Call) js.Value {
		ce.ctx.ClearRect(num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		if ce.opaque { // (to black)
			ce.fresh()
		}
		return js.Undefined
	})
	m("drawFocusIfNeeded", 1, false, func(ce *canvasEl, c js.Call) js.Value { return js.Undefined })
	m("drawImage", 3, true, func(ce *canvasEl, c js.Call) js.Value {
		img, foreign, ok := e.imageSource(c.Arg(0), "drawImage")
		if !ok {
			return js.Undefined
		}
		if r := frameOf(c.Arg(0)); r != nil && (r.rotation != 0 || r.flip) {
			if cs := style.Of(ce.n); cs != nil && cs.ImageOrientation == "none" {
				img = r.unturned()
			}
		}
		if len(img.Pix) > 0 && len(ce.bmp.Pix) > 0 && &img.Pix[0] == &ce.bmp.Pix[0] {
			img.Pix = append([]byte(nil), img.Pix...) // drawing a canvas onto itself
		}
		sx, sy, sw, sh := 0.0, 0.0, float64(img.W), float64(img.H)
		var dx, dy, dw, dh float64
		switch n := len(c.Args); {
		case n >= 9:
			sx, sy, sw, sh = num(c, 1), num(c, 2), num(c, 3), num(c, 4)
			dx, dy, dw, dh = num(c, 5), num(c, 6), num(c, 7), num(c, 8)
		case n >= 5:
			dx, dy, dw, dh = num(c, 1), num(c, 2), num(c, 3), num(c, 4)
		case n == 3:
			dx, dy, dw, dh = num(c, 1), num(c, 2), sw, sh
		default:
			panic(vm.TypeError("Failed to execute 'drawImage' on 'CanvasRenderingContext2D': Valid arities are: [3, 5, 9], but " + strconv.Itoa(n) + " arguments provided."))
		}
		if foreign {
			ce.tainted = true
		}
		ce.ctx.DrawImage(img, sx, sy, sw, sh, dx, dy, dw, dh)
		return js.Undefined
	})

	// Gradients and patterns.
	gp := e.ctor("CanvasGradient", nil)
	def(gp, "addColorStop", func(c js.Call) js.Value {
		var g *canvas2d.Gradient
		if o := c.This.Object(); o != nil {
			if v := o.Slot(gradSym); v != nil {
				g, _ = v.(*canvas2d.Gradient)
			}
		}
		if g == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		if len(c.Args) < 2 {
			argErr("CanvasGradient", "addColorStop", 2, len(c.Args))
		}
		off := c.Arg(0).ToNumber()
		if math.IsNaN(off) || math.IsInf(off, 0) {
			panic(vm.TypeError("Failed to execute 'addColorStop' on 'CanvasGradient': The provided double value is non-finite."))
		}
		if off < 0 || off > 1 {
			panic(e.domErr("IndexSizeError", "Failed to execute 'addColorStop' on 'CanvasGradient': The provided value ("+
				strconv.FormatFloat(off, 'f', -1, 64)+") is outside the range (0.0, 1.0)."))
		}
		col, ok := canvasColor(c.Arg(1).String())
		if !ok {
			panic(e.domErr("SyntaxError", "Failed to execute 'addColorStop' on 'CanvasGradient': The value provided ('"+
				c.Arg(1).String()+"') could not be parsed as a color."))
		}
		g.AddStop(canvas2d.Stop{Offset: off, R: col.R, G: col.G, B: col.B, A: col.A})
		return js.Undefined
	})
	gradient := func(g *canvas2d.Gradient) js.Value {
		o := vm.NewObjectWithProto(gp)
		o.SetSlot(gradSym, g)
		return o.Value()
	}
	nonFinite := func(what string, vs ...float64) {
		for _, v := range vs {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				panic(vm.TypeError("Failed to execute '" + what + "' on 'CanvasRenderingContext2D': The provided double value is non-finite."))
			}
		}
	}
	m("createLinearGradient", 4, false, func(ce *canvasEl, c js.Call) js.Value {
		nonFinite("createLinearGradient", num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		return gradient(&canvas2d.Gradient{Kind: canvas2d.Linear, X0: num(c, 0), Y0: num(c, 1), X1: num(c, 2), Y1: num(c, 3)})
	})
	m("createRadialGradient", 6, false, func(ce *canvasEl, c js.Call) js.Value {
		nonFinite("createRadialGradient", num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5))
		if num(c, 2) < 0 || num(c, 5) < 0 {
			r := num(c, 2)
			if r >= 0 {
				r = num(c, 5)
			}
			panic(e.domErr("IndexSizeError", "Failed to execute 'createRadialGradient' on 'CanvasRenderingContext2D': The "+
				map[bool]string{true: "r0", false: "r1"}[num(c, 2) < 0]+" provided is less than 0."))
		}
		return gradient(&canvas2d.Gradient{Kind: canvas2d.Radial, X0: num(c, 0), Y0: num(c, 1), R0: num(c, 2), X1: num(c, 3), Y1: num(c, 4), R1: num(c, 5)})
	})
	m("createConicGradient", 3, false, func(ce *canvasEl, c js.Call) js.Value {
		nonFinite("createConicGradient", num(c, 0), num(c, 1), num(c, 2))
		return gradient(&canvas2d.Gradient{Kind: canvas2d.Conic, R0: num(c, 0), X0: num(c, 1), Y0: num(c, 2)})
	})
	pp := e.ctor("CanvasPattern", nil)
	def(pp, "setTransform", func(c js.Call) js.Value {
		var p *canvas2d.Pattern
		if o := c.This.Object(); o != nil {
			if v := o.Slot(patSym); v != nil {
				p, _ = v.(*canvas2d.Pattern)
			}
		}
		if p == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		p.M = icon.Identity
		if o := c.Arg(0).Object(); o != nil {
			p.M = e.matrixOf(o, "setTransform' on 'CanvasPattern")
		}
		return js.Undefined
	})
	if e.patTaint == nil {
		e.patTaint = map[*canvas2d.Pattern]bool{}
	}
	m("createPattern", 2, false, func(ce *canvasEl, c js.Call) js.Value {
		img, foreign, ok := e.imageSource(c.Arg(0), "createPattern")
		rep := "repeat"
		if a := c.Arg(1); !a.IsNull() && a.String() != "" {
			rep = a.String()
		}
		p := &canvas2d.Pattern{M: icon.Identity}
		switch rep {
		case "repeat":
			p.RepeatX, p.RepeatY = true, true
		case "repeat-x":
			p.RepeatX = true
		case "repeat-y":
			p.RepeatY = true
		case "no-repeat":
		default:
			panic(e.domErr("SyntaxError", "Failed to execute 'createPattern' on 'CanvasRenderingContext2D': The provided type ('"+rep+"') is not one of 'repeat', 'no-repeat', 'repeat-x', or 'repeat-y'."))
		}
		if !ok {
			return js.Null
		}
		img.Pix = append([]byte(nil), img.Pix...) // the image as it is now
		p.Img = img
		if foreign {
			e.patTaint[p] = true
		}
		o := vm.NewObjectWithProto(pp)
		o.SetSlot(patSym, p)
		return o.Value()
	})

	// Pixels.
	e.setupImageData(def, acc, argErr)
	area := func(what string, sw, sh float64) {
		if sw == 0 || sh == 0 {
			panic(e.domErr("IndexSizeError", "Failed to execute '"+what+"' on 'CanvasRenderingContext2D': The source "+
				map[bool]string{true: "width", false: "height"}[sw == 0]+" is 0."))
		}
	}
	// long is an argument that's to be a whole number in range.
	long := func(c js.Call, i int, what string) float64 {
		v := num(c, i)
		why := ""
		switch {
		case math.IsNaN(v):
			why = "Value is not of type 'long'."
		case math.IsInf(v, 0):
			why = "Value is infinite and not of type 'long'."
		case math.Trunc(v) < math.MinInt32 || math.Trunc(v) > math.MaxInt32:
			why = "Value is outside the 'long' value range."
		default:
			return math.Trunc(v)
		}
		panic(vm.TypeError("Failed to execute '%s' on 'CanvasRenderingContext2D': %s", what, why))
	}
	m("createImageData", 1, false, func(ce *canvasEl, c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil && len(c.Args) == 1 {
			if d := imageDataOf(o); d != nil {
				return e.newImageData(d.w, d.h, nil, d.p3).Value()
			}
		}
		need(c, "createImageData", 2)
		sw, sh := long(c, 0, "createImageData"), long(c, 1, "createImageData")
		area("createImageData", sw, sh)
		p3, said := e.colorSpaceOf(c.Arg(2), "Failed to execute 'createImageData' on 'CanvasRenderingContext2D'", "ImageDataSettings")
		return e.newImageData(int(math.Abs(sw)), int(math.Abs(sh)), nil, p3 || !said && ce.p3).Value()
	})
	m("getImageData", 4, false, func(ce *canvasEl, c js.Call) js.Value {
		const what = "getImageData"
		sx, sy, sw, sh := long(c, 0, what), long(c, 1, what), long(c, 2, what), long(c, 3, what)
		area("getImageData", sw, sh)
		if ce.tainted {
			panic(e.domErr("SecurityError", "Failed to execute 'getImageData' on 'CanvasRenderingContext2D': The canvas has been tainted by cross-origin data."))
		}
		if sw < 0 {
			sx, sw = sx+sw, -sw
		}
		if sh < 0 {
			sy, sh = sy+sh, -sh
		}
		if sw*sh > 1<<28 {
			panic(e.domErr("IndexSizeError", "Failed to execute 'getImageData' on 'CanvasRenderingContext2D': Out of memory at ImageData creation"))
		}
		p3, said := e.colorSpaceOf(c.Arg(4), "Failed to execute 'getImageData' on 'CanvasRenderingContext2D'", "ImageDataSettings")
		p3 = p3 || !said && ce.p3
		w, h := int(sw), int(sh)
		pix := ce.bmp.Get(int(sx), int(sy), w, h)
		if p3 {
			convertPixels(pix, &toP3)
		}
		return e.newImageData(w, h, pix, p3).Value()
	})
	m("putImageData", 3, true, func(ce *canvasEl, c js.Call) js.Value {
		o := c.Arg(0).Object()
		var d *imageData
		if o != nil {
			d = imageDataOf(o)
		}
		if d == nil {
			panic(vm.TypeError("Failed to execute 'putImageData' on 'CanvasRenderingContext2D': parameter 1 is not of type 'ImageData'."))
		}
		pix := e.imageBytes(d)
		if len(pix) < 4*d.w*d.h {
			return js.Undefined
		}
		if d.p3 {
			pix = convertPixels(slices.Clone(pix), &fromP3)
		}
		const what = "putImageData"
		dx, dy := int(long(c, 1, what)), int(long(c, 2, what))
		x, y, w, h := 0, 0, d.w, d.h
		if len(c.Args) >= 7 {
			x, y, w, h = int(long(c, 3, what)), int(long(c, 4, what)), int(long(c, 5, what)), int(long(c, 6, what))
		}
		ce.bmp.Put(pix, d.w, d.h, dx, dy, x, y, w, h)
		return js.Undefined
	})

	// Text.
	e.setupTextMetrics(acc)
	m("measureText", 1, false, func(ce *canvasEl, c js.Call) js.Value {
		return e.textMetrics(e.canvasText(ce, c.Arg(0).String()))
	})
	textDraw := func(name string, stroke bool) {
		m(name, 3, true, func(ce *canvasEl, c js.Call) js.Value {
			x, y := num(c, 1), num(c, 2)
			if !canvas2d.Finite(x, y) {
				return js.Undefined
			}
			maxW := math.Inf(1)
			if len(c.Args) > 3 && !c.Arg(3).IsUndefined() {
				maxW = num(c, 3)
				if math.IsNaN(maxW) || maxW <= 0 {
					return js.Undefined
				}
			}
			r := e.canvasText(ce, c.Arg(0).String())
			k := 1.0
			if r.width > maxW {
				k = maxW / r.width
			}
			// Where the run's origin goes: its alignment and baseline.
			ox := r.alignX
			path := make([]icon.Seg, 0, len(r.segs))
			for _, s := range r.segs {
				for j := range s.P {
					s.P[j].X = x + (s.P[j].X+ox)*k
					s.P[j].Y = y + s.P[j].Y + r.shift
				}
				path = append(path, s)
			}
			if stroke {
				ce.ctx.StrokeUser(path)
			} else {
				ce.ctx.FillUser(path, false)
			}
			// Colour glyphs are drawn as they are, stroked or filled.
			for _, im := range r.imgs {
				ce.ctx.DrawImage(im.img, 0, 0, float64(im.img.W), float64(im.img.H),
					x+(im.x+ox)*k, y+im.y+r.shift, im.w*k, im.h)
			}
			return js.Undefined
		})
	}
	textDraw("fillText", false)
	textDraw("strokeText", true)
}

// radii are roundRect's radii argument as four corners' (x, y).
func (e *scriptEnv) radii(v js.Value, iface string) [4][2]float64 {
	var list []js.Value
	switch {
	case v.IsUndefined():
		return [4][2]float64{}
	default:
		if o := v.Object(); o != nil && o.IsArray() {
			n := int(o.Get("length").ToInteger())
			for i := range n {
				list = append(list, o.Get(strconv.Itoa(i)))
			}
		} else {
			list = []js.Value{v}
		}
	}
	if len(list) < 1 || len(list) > 4 {
		e.rangeError("Failed to execute 'roundRect' on '" + iface + "': " + strconv.Itoa(len(list)) + " radii provided. Between one and four radii are necessary.")
	}
	rs := make([][2]float64, len(list))
	for i, x := range list {
		var rx, ry float64
		if o := x.Object(); o != nil {
			rx, ry = o.Get("x").ToNumber(), o.Get("y").ToNumber()
		} else {
			rx = x.ToNumber()
			ry = rx
		}
		if !canvas2d.Finite(rx, ry) {
			return [4][2]float64{{math.NaN()}} // (nothing's added)
		}
		if r := rx; r < 0 || ry < 0 {
			if r >= 0 {
				r = ry
			}
			e.rangeError("Failed to execute 'roundRect' on '" + iface + "': Radius value " + js.Float(r).String() + " is negative.")
		}
		rs[i] = [2]float64{rx, ry}
	}
	switch len(rs) {
	case 1:
		return [4][2]float64{rs[0], rs[0], rs[0], rs[0]}
	case 2:
		return [4][2]float64{rs[0], rs[1], rs[0], rs[1]}
	case 3:
		return [4][2]float64{rs[0], rs[1], rs[2], rs[1]}
	}
	return [4][2]float64{rs[0], rs[1], rs[2], rs[3]}
}

// rangeError throws a RangeError.
func (e *scriptEnv) rangeError(msg string) { panic(e.rangeErr(msg)) }

func (e *scriptEnv) rangeErr(msg string) *js.Object {
	o, err := e.vm.Construct(e.vm.Global().Get("RangeError"), e.vm.ToValue(msg))
	if err != nil {
		return e.vm.NewError("TypeError", msg)
	}
	return o
}

// setupImageData makes ImageData: constructible, over a Uint8ClampedArray.
func (e *scriptEnv) setupImageData(def func(*js.Object, string, func(js.Call) js.Value),
	acc func(*js.Object, string, func(js.Call) js.Value, func(js.Call, js.Value)),
	argErr func(iface, what string, need, got int)) {
	vm := e.vm
	p := vm.NewObject()
	e.protos["ImageData"] = p
	bad := func(msg string) { panic(e.domErr("IndexSizeError", "Failed to construct 'ImageData': "+msg)) }
	f := ctorFunc(vm, func(c js.Call) *js.Object {
		if len(c.Args) < 2 {
			argErr("ImageData", "construct", 2, len(c.Args))
		}
		if o := c.Arg(0).Object(); o != nil && vm.InstanceOf(o.Value(), vm.Global().Get("Uint8ClampedArray").Object()) {
			var b []byte
			_ = vm.ExportTo(o.Value(), &b)
			n := len(b)
			if n == 0 || n%4 != 0 {
				bad("The input data length is not a multiple of 4.")
			}
			w := int(c.Arg(1).ToInteger())
			if w <= 0 {
				bad("The source width is zero or not a number.")
			}
			if (n/4)%w != 0 {
				bad("The input data length is not a multiple of (4 * width).")
			}
			h := n / 4 / w
			if len(c.Args) > 2 && !c.Arg(2).IsUndefined() && int(c.Arg(2).ToInteger()) != h {
				bad("The input data length is not equal to (4 * width * height).")
			}
			p3, _ := e.colorSpaceOf(c.Arg(3), "Failed to construct 'ImageData'", "ImageDataSettings")
			c.This.Object().SetSlot(imgDSym, &imageData{w, h, o, p3})
			return nil
		}
		w, h := c.Arg(0).ToInteger(), c.Arg(1).ToInteger()
		if w <= 0 || h <= 0 {
			bad("The source " + map[bool]string{true: "width", false: "height"}[w <= 0] + " is zero or not a number.")
		}
		if w*h > 1<<28 {
			bad("Out of memory at ImageData creation")
		}
		p3, _ := e.colorSpaceOf(c.Arg(2), "Failed to construct 'ImageData'", "ImageDataSettings")
		d := e.newImageData(int(w), int(h), nil, p3)
		c.This.Object().SetSlot(imgDSym, d.Slot(imgDSym))
		return nil
	}).Object()
	e.ifaceObject("ImageData", f, p)
	get := func(c js.Call) *imageData {
		if o := c.This.Object(); o != nil {
			if d := imageDataOf(o); d != nil {
				return d
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	acc(p, "width", func(c js.Call) js.Value { return vm.ToValue(get(c).w) }, nil)
	acc(p, "height", func(c js.Call) js.Value { return vm.ToValue(get(c).h) }, nil)
	acc(p, "data", func(c js.Call) js.Value { return get(c).data.Value() }, nil)
	acc(p, "colorSpace", func(c js.Call) js.Value { return js.Str(colorSpaceName(get(c).p3)) }, nil)
	acc(p, "pixelFormat", func(c js.Call) js.Value { get(c); return vm.ToValue("rgba-unorm8") }, nil)
}

// ------------------------------------------------------------------ text

// textRun is a canvas's text shaped: its glyphs' outlines (user space,
// origin at the run's start on its alphabetic baseline), its width, and
// where alignment and the baseline put it.
type textRun struct {
	segs          []icon.Seg
	imgs          []textImage // colour glyphs (emoji), drawn as images
	width         float64
	alignX, shift float64 // added to x and y
	// Measures, from the alphabetic baseline (up positive).
	left, right, top, bottom float64 // the ink's bounds
	ascent, descent          float64 // the font's
}

// textImage is a colour glyph of a text run: where it goes (from the
// run's origin, y down) and its pixels.
type textImage struct {
	img        canvas2d.Image
	x, y, w, h float64
}

// canvasText shapes s in ce's font, as fillText and measureText take it.
func (e *scriptEnv) canvasText(ce *canvasEl, s string) textRun {
	var r textRun
	ts := e.z.viewed.ts
	f, ok := ce.ctx.S.Font.(style.Font)
	if !ok {
		f = defaultCanvasFont
	}
	if ts == nil {
		return r
	}
	// Spaces stand for the white space characters.
	s = strings.Map(func(c rune) rune {
		switch c {
		case '\t', '\n', '\r', '\f', '\v':
			return ' '
		}
		return c
	}, s)
	var web func(style.Font, string) string
	if e.d != nil && e.d.fonts != nil {
		web = e.d.fonts.webFont
		if e.worker == nil && e.z.cur == e.d {
			e.z.addFontsEarly(e.d, ts)
		}
		e.d.fonts.drawn(e.z, e.d.url, f, s)
	}
	st := layout.TextStyle(f, web)
	st.Exact = true
	met := ts.Metrics(st)
	r.ascent, r.descent = float64(met.Ascent), float64(met.Descent)
	b := ts.Shape(s, st)
	r.left, r.right, r.top, r.bottom = math.Inf(1), math.Inf(-1), math.Inf(-1), math.Inf(1)
	// letterSpacing after each character, wordSpacing after each space:
	// what comes before a character moves it on.
	ls, ws := e.spacingPx(ce.ctx.S.Text["letterSpacing"], f), e.spacingPx(ce.ctx.S.Text["wordSpacing"], f)
	rs := []rune(s)
	before := make([]float64, len(rs)+1)
	for i, c := range rs {
		a := ls
		if c == ' ' || c == '\u00a0' {
			a += ws
		}
		before[i+1] = before[i] + a
	}
	if len(b.Lines) > 0 {
		ln := b.Lines[0]
		r.width = float64(ln.Width) + before[len(rs)]
		for _, g := range ln.Glyphs {
			gx, gy := float64(g.X), float64(g.Y)
			if g.Cluster >= 0 && g.Cluster < len(before) {
				gx += before[g.Cluster]
			}
			out, ok := g.Face.GlyphData(g.ID).(font.GlyphOutline)
			if !ok {
				if bm, ok := text.ColorGlyph(g.Face, g.ID, st.Size); ok {
					im := textImage{img: canvas2d.Image{W: bm.W, H: bm.H, Pix: bm.Pix},
						x: gx + float64(bm.Left), y: gy - float64(bm.Top), w: float64(bm.W), h: float64(bm.H)}
					r.imgs = append(r.imgs, im)
					r.left, r.right = math.Min(r.left, im.x), math.Max(r.right, im.x+im.w)
					r.top, r.bottom = math.Max(r.top, -im.y), math.Min(r.bottom, -(im.y+im.h))
				}
				continue
			}
			scale := float64(st.Size) / float64(g.Face.Upem())
			r.segs = appendGlyph(r.segs, out, scale, gx, gy, func(p icon.Point) {
				r.left, r.right = math.Min(r.left, p.X), math.Max(r.right, p.X)
				r.top, r.bottom = math.Max(r.top, -p.Y), math.Min(r.bottom, -p.Y)
			})
		}
	}
	if math.IsInf(r.left, 0) {
		r.left, r.right, r.top, r.bottom = 0, 0, 0, 0
	}
	// Alignment, by the direction (inherit is the canvas's own).
	rtl := false
	switch ce.ctx.S.Text["direction"] {
	case "rtl":
		rtl = true
	case "", "inherit":
		if cs := style.Of(ce.n); cs != nil {
			rtl = cs.Direction == "rtl"
		}
	}
	switch align := ce.ctx.S.Text["textAlign"]; {
	case align == "center":
		r.alignX = -r.width / 2
	case align == "right", align == "end" && !rtl, (align == "start" || align == "") && rtl:
		r.alignX = -r.width
	}
	switch ce.ctx.S.Text["textBaseline"] {
	case "top":
		r.shift = r.ascent
	case "hanging":
		r.shift = r.ascent * 0.8
	case "middle":
		r.shift = (r.ascent - r.descent) / 2
	case "ideographic", "bottom":
		r.shift = -r.descent
	}
	return r
}

type textMetrics map[string]float64

// setupTextMetrics makes TextMetrics: its values on its prototype.
func (e *scriptEnv) setupTextMetrics(acc func(*js.Object, string, func(js.Call) js.Value, func(js.Call, js.Value))) {
	vm := e.vm
	p := e.ctor("TextMetrics", nil)
	for _, k := range []string{"width", "actualBoundingBoxLeft", "actualBoundingBoxRight", "fontBoundingBoxAscent",
		"fontBoundingBoxDescent", "actualBoundingBoxAscent", "actualBoundingBoxDescent",
		"hangingBaseline", "alphabeticBaseline", "ideographicBaseline"} {
		k := k
		acc(p, k, func(c js.Call) js.Value {
			if o := c.This.Object(); o != nil {
				if v := o.Slot(tmSym); v != nil {
					if m, ok := v.(textMetrics); ok {
						return vm.ToValue(m[k])
					}
				}
			}
			panic(vm.TypeError("Illegal invocation"))
		}, nil)
	}
}

// textMetrics is a TextMetrics of r: vertical values from the
// textBaseline (up positive), horizontal from the alignment point.
func (e *scriptEnv) textMetrics(r textRun) js.Value {
	s := r.shift
	m := textMetrics{
		"width":                    r.width,
		"actualBoundingBoxLeft":    -(r.left + r.alignX),
		"actualBoundingBoxRight":   r.right + r.alignX,
		"actualBoundingBoxAscent":  r.top - s,
		"actualBoundingBoxDescent": -r.bottom + s,
		// (the font's ascent and descent in whole pixels, as Blink's
		// metrics are)
		"fontBoundingBoxAscent":  math.Round(r.ascent) - s,
		"fontBoundingBoxDescent": math.Round(r.descent) + s,
		"hangingBaseline":        r.ascent*0.8 - s,
		"alphabeticBaseline":     -s,
		"ideographicBaseline":    -r.descent - s,
	}
	o := e.vm.NewObjectWithProto(e.protos["TextMetrics"])
	o.SetSlot(tmSym, m)
	return o.Value()
}

// canvasFilters are a filter's functions as the canvas draws them.
func canvasFilters(fs []style.FilterFn) []canvas2d.Filter {
	out := make([]canvas2d.Filter, len(fs))
	for i, f := range fs {
		out[i] = canvas2d.Filter{Name: f.Name, Amount: f.Amount}
		if f.Name == "drop-shadow" {
			sh := f.Shadow
			out[i].Shadow = canvas2d.Shadow{X: float64(sh.X), Y: float64(sh.Y), Sigma: float64(sh.Blur) / 2, Color: premul(sh.Color)}
		}
	}
	return out
}
