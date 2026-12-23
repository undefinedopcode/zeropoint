//go:build sobek

package web

// CanvasRenderingContext2D's members, and CanvasGradient, CanvasPattern,
// Path2D, ImageData and TextMetrics.

import (
	"math"
	"strconv"
	"strings"

	"github.com/go-text/typesetting/font"
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// defaultCanvasFont is a context's font until one's set.
var defaultCanvasFont = style.Font{Families: []string{"sans-serif"}, Size: 10, Weight: 400, Style: "normal", Stretch: 100}

func (e *scriptEnv) setupContext2D(fname func(sobek.Value, string) sobek.Value, argErr func(iface, what string, need, got int)) {
	vm := e.vm
	const iface = "CanvasRenderingContext2D"
	proto := e.ctor(iface, nil)
	this := func(c sobek.FunctionCall) *canvasEl {
		if o, ok := c.This.(*sobek.Object); ok {
			if v := o.GetSymbol(ctxSym); v != nil {
				if ce, ok := v.Export().(*canvasEl); ok {
					return ce
				}
			}
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	num := func(c sobek.FunctionCall, i int) float64 { return c.Argument(i).ToFloat() }
	need := func(c sobek.FunctionCall, what string, n int) {
		if len(c.Arguments) < n {
			argErr(iface, what, n, len(c.Arguments))
		}
	}
	def := func(p *sobek.Object, name string, f func(c sobek.FunctionCall) sobek.Value) {
		p.DefineDataProperty(name, fname(vm.ToValue(f), name), sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	// m defines a method; draw ones ask for a frame afterwards.
	m := func(name string, args int, draw bool, f func(ce *canvasEl, c sobek.FunctionCall) sobek.Value) {
		def(proto, name, func(c sobek.FunctionCall) sobek.Value {
			ce := this(c)
			need(c, name, args)
			r := f(ce, c)
			if draw {
				e.canvasDrawn(ce)
			}
			if r == nil {
				return sobek.Undefined()
			}
			return r
		})
	}
	acc := func(p *sobek.Object, name string, get func(c sobek.FunctionCall) sobek.Value, set func(c sobek.FunctionCall, v sobek.Value)) {
		g := fname(vm.ToValue(get), "get "+name)
		var s sobek.Value
		if set != nil {
			s = fname(vm.ToValue(func(c sobek.FunctionCall) sobek.Value { set(c, c.Argument(0)); return sobek.Undefined() }), "set "+name)
		}
		p.DefineAccessorProperty(name, g, s, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	cacc := func(name string, get func(ce *canvasEl) sobek.Value, set func(ce *canvasEl, v sobek.Value)) {
		var s func(c sobek.FunctionCall, v sobek.Value)
		if set != nil {
			s = func(c sobek.FunctionCall, v sobek.Value) { set(this(c), v) }
		}
		acc(proto, name, func(c sobek.FunctionCall) sobek.Value { return get(this(c)) }, s)
	}
	// finiteNum sets a number state when it's finite (and positive, if
	// asked): others are ignored, as the spec says.
	finiteNum := func(name string, positive bool, get func(s *canvas2d.State) *float64) {
		cacc(name, func(ce *canvasEl) sobek.Value { return vm.ToValue(*get(&ce.ctx.S)) }, func(ce *canvasEl, v sobek.Value) {
			f := v.ToFloat()
			if math.IsNaN(f) || math.IsInf(f, 0) || positive && f <= 0 {
				return
			}
			*get(&ce.ctx.S) = f
		})
	}
	// enum sets a keyword state when it's one of its values.
	enum := func(name, initial string, values ...string) {
		cacc(name, func(ce *canvasEl) sobek.Value {
			if v, ok := ce.ctx.S.Text[name]; ok {
				return vm.ToValue(v)
			}
			return vm.ToValue(initial)
		}, func(ce *canvasEl, v sobek.Value) {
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

	cacc("canvas", func(ce *canvasEl) sobek.Value { return e.wrap(ce.n) }, nil)

	// State.
	m("save", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { ce.ctx.Save(); return nil })
	m("restore", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { ce.ctx.Restore(); return nil })
	m("reset", 0, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		clear(ce.bmp.Pix)
		ce.fresh()
		ce.ctx.Reset()
		return nil
	})
	m("isContextLost", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { return vm.ToValue(false) })
	m("getContextAttributes", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		o := vm.NewObject()
		o.Set("alpha", !ce.opaque)
		o.Set("colorSpace", "srgb")
		o.Set("desynchronized", false)
		o.Set("willReadFrequently", ce.willRead)
		return o
	})

	// Transforms.
	m("scale", 2, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { ce.ctx.Scale(num(c, 0), num(c, 1)); return nil })
	m("rotate", 1, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { ce.ctx.Rotate(num(c, 0)); return nil })
	m("translate", 2, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		ce.ctx.Translate(num(c, 0), num(c, 1))
		return nil
	})
	m("transform", 6, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		ce.ctx.Transform(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5))
		return nil
	})
	m("setTransform", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		switch {
		case len(c.Arguments) >= 6:
			ce.ctx.SetTransform(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5))
		case len(c.Arguments) == 0 || sobek.IsUndefined(c.Argument(0)):
			ce.ctx.S.M = icon.Identity
		default:
			o, ok := c.Argument(0).(*sobek.Object)
			if !ok {
				panic(vm.NewTypeError("Failed to execute 'setTransform' on 'CanvasRenderingContext2D': The provided value is not of type 'DOMMatrix2DInit'."))
			}
			t := matrixOf(o)
			ce.ctx.SetTransform(t[0], t[1], t[2], t[3], t[4], t[5])
		}
		return nil
	})
	m("resetTransform", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { ce.ctx.S.M = icon.Identity; return nil })
	m("getTransform", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		t := ce.ctx.S.M
		if dm, ok := vm.Get("DOMMatrix").(*sobek.Object); ok {
			if r, err := vm.New(dm, vm.NewArray(t[0], t[1], t[2], t[3], t[4], t[5])); err == nil {
				return r
			}
		}
		o := vm.NewObject()
		for i, k := range []string{"a", "b", "c", "d", "e", "f"} {
			o.Set(k, t[i])
		}
		return o
	})

	// Compositing and styles.
	cacc("globalAlpha", func(ce *canvasEl) sobek.Value { return vm.ToValue(float64(ce.ctx.S.Alpha)) }, func(ce *canvasEl, v sobek.Value) {
		if f := v.ToFloat(); f >= 0 && f <= 1 {
			ce.ctx.S.Alpha = float32(f)
		}
	})
	cacc("globalCompositeOperation", func(ce *canvasEl) sobek.Value { return vm.ToValue(ce.ctx.S.OpName) }, func(ce *canvasEl, v sobek.Value) {
		s := v.String()
		if op, ok := canvas2d.Ops[s]; ok {
			ce.ctx.S.Op, ce.ctx.S.OpName = op, s
			return
		}
	})
	styleAcc := func(name string, get func(s *canvas2d.State) *canvas2d.Style) {
		cacc(name, func(ce *canvasEl) sobek.Value {
			st := get(&ce.ctx.S)
			if o, ok := st.Obj.(sobek.Value); ok && o != nil {
				return o
			}
			return vm.ToValue(st.Text)
		}, func(ce *canvasEl, v sobek.Value) {
			st := get(&ce.ctx.S)
			if o, ok := v.(*sobek.Object); ok {
				if g := o.GetSymbol(gradSym); g != nil {
					*st = canvas2d.Style{Grad: g.Export().(*canvas2d.Gradient), Obj: o}
					return
				}
				if p := o.GetSymbol(patSym); p != nil {
					pp := p.Export().(*canvas2d.Pattern)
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
	cacc("lineCap", func(ce *canvasEl) sobek.Value {
		return vm.ToValue(map[icon.Cap]string{icon.CapButt: "butt", icon.CapRound: "round", icon.CapSquare: "square"}[ce.ctx.S.Line.Cap])
	}, func(ce *canvasEl, v sobek.Value) {
		if cp, ok := map[string]icon.Cap{"butt": icon.CapButt, "round": icon.CapRound, "square": icon.CapSquare}[v.String()]; ok {
			ce.ctx.S.Line.Cap = cp
		}
	})
	cacc("lineJoin", func(ce *canvasEl) sobek.Value {
		return vm.ToValue(map[icon.Join]string{icon.JoinMiter: "miter", icon.JoinRound: "round", icon.JoinBevel: "bevel"}[ce.ctx.S.Line.Join])
	}, func(ce *canvasEl, v sobek.Value) {
		if j, ok := map[string]icon.Join{"miter": icon.JoinMiter, "round": icon.JoinRound, "bevel": icon.JoinBevel}[v.String()]; ok {
			ce.ctx.S.Line.Join = j
		}
	})
	m("setLineDash", 1, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		var ds []float64
		if err := vm.ExportTo(c.Argument(0), &ds); err != nil {
			panic(vm.NewTypeError("Failed to execute 'setLineDash' on 'CanvasRenderingContext2D': The provided value cannot be converted to a sequence."))
		}
		for _, d := range ds {
			if d < 0 || math.IsNaN(d) || math.IsInf(d, 0) {
				return nil
			}
		}
		if len(ds)%2 == 1 {
			ds = append(ds, ds...)
		}
		ce.ctx.S.Line.Dashes = ds
		return nil
	})
	m("getLineDash", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		out := make([]any, len(ce.ctx.S.Line.Dashes))
		for i, d := range ce.ctx.S.Line.Dashes {
			out[i] = d
		}
		return vm.NewArray(out...)
	})

	// Shadows.
	finiteNum("shadowOffsetX", false, func(s *canvas2d.State) *float64 { return &s.ShadowX })
	finiteNum("shadowOffsetY", false, func(s *canvas2d.State) *float64 { return &s.ShadowY })
	cacc("shadowBlur", func(ce *canvasEl) sobek.Value { return vm.ToValue(ce.ctx.S.ShadowBlur) }, func(ce *canvasEl, v sobek.Value) {
		if f := v.ToFloat(); f >= 0 && !math.IsInf(f, 0) {
			ce.ctx.S.ShadowBlur = f
		}
	})
	cacc("shadowColor", func(ce *canvasEl) sobek.Value { return vm.ToValue(ce.ctx.S.ShadowColor.Text) }, func(ce *canvasEl, v sobek.Value) {
		if col, ok := canvasColor(v.String()); ok {
			ce.ctx.S.ShadowColor = canvas2d.Style{Color: premul(col), Text: col.CanvasText()}
		}
	})

	// Images.
	cacc("imageSmoothingEnabled", func(ce *canvasEl) sobek.Value { return vm.ToValue(ce.ctx.S.Smoothing) },
		func(ce *canvasEl, v sobek.Value) { ce.ctx.S.Smoothing = v.ToBoolean() })
	cacc("imageSmoothingQuality", func(ce *canvasEl) sobek.Value { return vm.ToValue(ce.ctx.S.SmoothingQ) }, func(ce *canvasEl, v sobek.Value) {
		if s := v.String(); s == "low" || s == "medium" || s == "high" {
			ce.ctx.S.SmoothingQ = s
		}
	})
	cacc("filter", func(ce *canvasEl) sobek.Value { return vm.ToValue(textState(ce, "filter", "none")) }, func(ce *canvasEl, v sobek.Value) {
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
	cacc("font", func(ce *canvasEl) sobek.Value { return vm.ToValue(textState(ce, "font", "10px sans-serif")) }, func(ce *canvasEl, v sobek.Value) {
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
		ce.ctx.S.Font = f
		ce.ctx.S.Text["font"] = f.CanvasString()
	})
	enum("textAlign", "start", "start", "end", "left", "right", "center")
	enum("textBaseline", "alphabetic", "top", "hanging", "middle", "alphabetic", "ideographic", "bottom")
	enum("direction", "inherit", "ltr", "rtl", "inherit")
	enum("fontKerning", "auto", "auto", "normal", "none")
	enum("fontStretch", "normal", "ultra-condensed", "extra-condensed", "condensed", "semi-condensed", "normal",
		"semi-expanded", "expanded", "extra-expanded", "ultra-expanded")
	enum("fontVariantCaps", "normal", "normal", "small-caps", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps")
	enum("textRendering", "auto", "auto", "optimizeSpeed", "optimizeLegibility", "geometricPrecision")
	for _, k := range []string{"letterSpacing", "wordSpacing"} {
		k := k
		cacc(k, func(ce *canvasEl) sobek.Value { return vm.ToValue(textState(ce, k, "0px")) }, func(ce *canvasEl, v sobek.Value) {
			s := strings.TrimSpace(v.String())
			if strings.HasSuffix(s, "px") {
				if f, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64); err == nil {
					ce.ctx.S.Text[k] = strconv.FormatFloat(f, 'f', -1, 64) + "px"
				}
			}
		})
	}

	// Paths.
	m("beginPath", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { ce.ctx.BeginPath(); return nil })
	m("closePath", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { ce.ctx.ClosePath(); return nil })
	pathMethods := func(p *sobek.Object, iface string, ctxOf func(c sobek.FunctionCall) *canvas2d.Context) {
		pm := func(name string, args int, f func(x *canvas2d.Context, c sobek.FunctionCall)) {
			def(p, name, func(c sobek.FunctionCall) sobek.Value {
				x := ctxOf(c)
				if len(c.Arguments) < args {
					argErr(iface, name, args, len(c.Arguments))
				}
				f(x, c)
				return sobek.Undefined()
			})
		}
		negative := func(what string, r float64) {
			panic(e.domErr("IndexSizeError", "Failed to execute '"+what+"' on '"+iface+"': The radius provided ("+
				strconv.FormatFloat(r, 'f', -1, 64)+") is negative."))
		}
		pm("moveTo", 2, func(x *canvas2d.Context, c sobek.FunctionCall) { x.MoveTo(num(c, 0), num(c, 1)) })
		pm("lineTo", 2, func(x *canvas2d.Context, c sobek.FunctionCall) { x.LineTo(num(c, 0), num(c, 1)) })
		pm("quadraticCurveTo", 4, func(x *canvas2d.Context, c sobek.FunctionCall) {
			x.QuadraticCurveTo(num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		})
		pm("bezierCurveTo", 6, func(x *canvas2d.Context, c sobek.FunctionCall) {
			x.BezierCurveTo(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5))
		})
		pm("arc", 5, func(x *canvas2d.Context, c sobek.FunctionCall) {
			if !x.Arc(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), c.Argument(5).ToBoolean()) {
				negative("arc", num(c, 2))
			}
		})
		pm("arcTo", 5, func(x *canvas2d.Context, c sobek.FunctionCall) {
			if !x.ArcTo(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4)) {
				negative("arcTo", num(c, 4))
			}
		})
		pm("ellipse", 7, func(x *canvas2d.Context, c sobek.FunctionCall) {
			if !x.Ellipse(num(c, 0), num(c, 1), num(c, 2), num(c, 3), num(c, 4), num(c, 5), num(c, 6), c.Argument(7).ToBoolean()) {
				r := num(c, 2)
				if r >= 0 {
					r = num(c, 3)
				}
				negative("ellipse", r)
			}
		})
		pm("rect", 4, func(x *canvas2d.Context, c sobek.FunctionCall) { x.Rect(num(c, 0), num(c, 1), num(c, 2), num(c, 3)) })
		pm("roundRect", 4, func(x *canvas2d.Context, c sobek.FunctionCall) {
			x.RoundRect(num(c, 0), num(c, 1), num(c, 2), num(c, 3), e.radii(c.Argument(4), iface))
		})
	}
	pathMethods(proto, iface, func(c sobek.FunctionCall) *canvas2d.Context { return this(c).ctx })

	// Path2D.
	p2 := vm.NewObject()
	path2d := func(v sobek.Value) *canvas2d.Context {
		if o, ok := v.(*sobek.Object); ok {
			if x := o.GetSymbol(path2Sym); x != nil {
				if p, ok := x.Export().(*canvas2d.Context); ok {
					return p
				}
			}
		}
		return nil
	}
	p2ctor := vm.ToValue(func(c sobek.ConstructorCall) *sobek.Object {
		p := canvas2d.New(canvas2d.NewBitmap(0, 0))
		switch a := c.Argument(0); {
		case sobek.IsUndefined(a):
		case path2d(a) != nil:
			p.AppendPath(path2d(a).Path(), icon.Identity)
		default:
			if segs, err := icon.ParsePath(a.String()); err == nil {
				p.AppendPath(segs, icon.Identity)
			}
		}
		c.This.DefineDataPropertySymbol(path2Sym, vm.ToValue(p), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return nil
	}).(*sobek.Object)
	e.ifaceObject("Path2D", p2ctor, p2)
	p2this := func(c sobek.FunctionCall) *canvas2d.Context {
		if p := path2d(c.This); p != nil {
			return p
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	pathMethods(p2, "Path2D", p2this)
	def(p2, "closePath", func(c sobek.FunctionCall) sobek.Value { p2this(c).ClosePath(); return sobek.Undefined() })
	def(p2, "addPath", func(c sobek.FunctionCall) sobek.Value {
		p := p2this(c)
		q := path2d(c.Argument(0))
		if q == nil {
			panic(vm.NewTypeError("Failed to execute 'addPath' on 'Path2D': parameter 1 is not of type 'Path2D'."))
		}
		t := icon.Identity
		if o, ok := c.Argument(1).(*sobek.Object); ok {
			t = matrixOf(o)
		}
		p.AppendPath(q.Path(), t)
		return sobek.Undefined()
	})

	// Drawing. fill/stroke/clip take an optional Path2D first and an
	// optional fill rule.
	rule := func(v sobek.Value) bool {
		if sobek.IsUndefined(v) {
			return false
		}
		switch v.String() {
		case "evenodd":
			return true
		case "nonzero":
			return false
		}
		panic(vm.NewTypeError("Failed to execute on 'CanvasRenderingContext2D': The provided value '" + v.String() + "' is not a valid enum value of type CanvasFillRule."))
	}
	m("fill", 0, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		if p := path2d(c.Argument(0)); p != nil {
			ce.ctx.FillUser(p.Path(), rule(c.Argument(1)))
		} else {
			ce.ctx.Fill(rule(c.Argument(0)))
		}
		return nil
	})
	m("stroke", 0, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		if p := path2d(c.Argument(0)); p != nil {
			ce.ctx.StrokeUser(p.Path())
		} else {
			ce.ctx.Stroke()
		}
		return nil
	})
	m("clip", 0, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		if p := path2d(c.Argument(0)); p != nil {
			ce.ctx.ClipUser(p.Path(), rule(c.Argument(1)))
		} else {
			ce.ctx.Clip(rule(c.Argument(0)))
		}
		return nil
	})
	m("isPointInPath", 2, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		if p := path2d(c.Argument(0)); p != nil {
			return vm.ToValue(ce.ctx.IsPointInPath(p.Path(), true, num(c, 1), num(c, 2), rule(c.Argument(3))))
		}
		return vm.ToValue(ce.ctx.IsPointInPath(nil, false, num(c, 0), num(c, 1), rule(c.Argument(2))))
	})
	m("isPointInStroke", 2, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		if p := path2d(c.Argument(0)); p != nil {
			return vm.ToValue(ce.ctx.IsPointInStroke(p.Path(), true, num(c, 1), num(c, 2)))
		}
		return vm.ToValue(ce.ctx.IsPointInStroke(nil, false, num(c, 0), num(c, 1)))
	})
	m("fillRect", 4, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		ce.ctx.FillRect(num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		return nil
	})
	m("strokeRect", 4, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		ce.ctx.StrokeRect(num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		return nil
	})
	m("clearRect", 4, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		ce.ctx.ClearRect(num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		return nil
	})
	m("drawFocusIfNeeded", 1, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value { return nil })
	m("drawImage", 3, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		img, foreign, ok := e.imageSource(c.Argument(0), "drawImage")
		if !ok {
			return nil
		}
		if len(img.Pix) > 0 && len(ce.bmp.Pix) > 0 && &img.Pix[0] == &ce.bmp.Pix[0] {
			img.Pix = append([]byte(nil), img.Pix...) // drawing a canvas onto itself
		}
		sx, sy, sw, sh := 0.0, 0.0, float64(img.W), float64(img.H)
		var dx, dy, dw, dh float64
		switch n := len(c.Arguments); {
		case n >= 9:
			sx, sy, sw, sh = num(c, 1), num(c, 2), num(c, 3), num(c, 4)
			dx, dy, dw, dh = num(c, 5), num(c, 6), num(c, 7), num(c, 8)
		case n >= 5:
			dx, dy, dw, dh = num(c, 1), num(c, 2), num(c, 3), num(c, 4)
		case n == 3:
			dx, dy, dw, dh = num(c, 1), num(c, 2), sw, sh
		default:
			panic(vm.NewTypeError("Failed to execute 'drawImage' on 'CanvasRenderingContext2D': Valid arities are: [3, 5, 9], but " + strconv.Itoa(n) + " arguments provided."))
		}
		if foreign {
			ce.tainted = true
		}
		ce.ctx.DrawImage(img, sx, sy, sw, sh, dx, dy, dw, dh)
		return nil
	})

	// Gradients and patterns.
	gp := e.ctor("CanvasGradient", nil)
	def(gp, "addColorStop", func(c sobek.FunctionCall) sobek.Value {
		var g *canvas2d.Gradient
		if o, ok := c.This.(*sobek.Object); ok {
			if v := o.GetSymbol(gradSym); v != nil {
				g, _ = v.Export().(*canvas2d.Gradient)
			}
		}
		if g == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		if len(c.Arguments) < 2 {
			argErr("CanvasGradient", "addColorStop", 2, len(c.Arguments))
		}
		off := c.Argument(0).ToFloat()
		if math.IsNaN(off) || math.IsInf(off, 0) {
			panic(vm.NewTypeError("Failed to execute 'addColorStop' on 'CanvasGradient': The provided double value is non-finite."))
		}
		if off < 0 || off > 1 {
			panic(e.domErr("IndexSizeError", "Failed to execute 'addColorStop' on 'CanvasGradient': The provided value ("+
				strconv.FormatFloat(off, 'f', -1, 64)+") is outside the range (0.0, 1.0)."))
		}
		col, ok := canvasColor(c.Argument(1).String())
		if !ok {
			panic(e.domErr("SyntaxError", "Failed to execute 'addColorStop' on 'CanvasGradient': The value provided ('"+
				c.Argument(1).String()+"') could not be parsed as a color."))
		}
		g.AddStop(canvas2d.Stop{Offset: off, R: col.R, G: col.G, B: col.B, A: col.A})
		return sobek.Undefined()
	})
	gradient := func(g *canvas2d.Gradient) sobek.Value {
		o := vm.CreateObject(gp)
		o.DefineDataPropertySymbol(gradSym, vm.ToValue(g), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return o
	}
	nonFinite := func(what string, vs ...float64) {
		for _, v := range vs {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				panic(vm.NewTypeError("Failed to execute '" + what + "' on 'CanvasRenderingContext2D': The provided double value is non-finite."))
			}
		}
	}
	m("createLinearGradient", 4, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		nonFinite("createLinearGradient", num(c, 0), num(c, 1), num(c, 2), num(c, 3))
		return gradient(&canvas2d.Gradient{Kind: canvas2d.Linear, X0: num(c, 0), Y0: num(c, 1), X1: num(c, 2), Y1: num(c, 3)})
	})
	m("createRadialGradient", 6, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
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
	m("createConicGradient", 3, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		nonFinite("createConicGradient", num(c, 0), num(c, 1), num(c, 2))
		return gradient(&canvas2d.Gradient{Kind: canvas2d.Conic, R0: num(c, 0), X0: num(c, 1), Y0: num(c, 2)})
	})
	pp := e.ctor("CanvasPattern", nil)
	def(pp, "setTransform", func(c sobek.FunctionCall) sobek.Value {
		var p *canvas2d.Pattern
		if o, ok := c.This.(*sobek.Object); ok {
			if v := o.GetSymbol(patSym); v != nil {
				p, _ = v.Export().(*canvas2d.Pattern)
			}
		}
		if p == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		p.M = icon.Identity
		if o, ok := c.Argument(0).(*sobek.Object); ok {
			p.M = matrixOf(o)
		}
		return sobek.Undefined()
	})
	if e.patTaint == nil {
		e.patTaint = map[*canvas2d.Pattern]bool{}
	}
	m("createPattern", 2, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		img, foreign, ok := e.imageSource(c.Argument(0), "createPattern")
		rep := "repeat"
		if a := c.Argument(1); !sobek.IsNull(a) && a.String() != "" {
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
			return sobek.Null()
		}
		img.Pix = append([]byte(nil), img.Pix...) // the image as it is now
		p.Img = img
		if foreign {
			e.patTaint[p] = true
		}
		o := vm.CreateObject(pp)
		o.DefineDataPropertySymbol(patSym, vm.ToValue(p), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return o
	})

	// Pixels.
	e.setupImageData(def, acc, argErr)
	area := func(what string, sw, sh float64) {
		if sw == 0 || sh == 0 {
			panic(e.domErr("IndexSizeError", "Failed to execute '"+what+"' on 'CanvasRenderingContext2D': The source "+
				map[bool]string{true: "width", false: "height"}[sw == 0]+" is 0."))
		}
	}
	m("createImageData", 1, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		if o, ok := c.Argument(0).(*sobek.Object); ok && len(c.Arguments) == 1 {
			if d := imageDataOf(o); d != nil {
				return e.newImageData(d.w, d.h, nil)
			}
		}
		need(c, "createImageData", 2)
		sw, sh := math.Trunc(num(c, 0)), math.Trunc(num(c, 1))
		area("createImageData", sw, sh)
		return e.newImageData(int(math.Abs(sw)), int(math.Abs(sh)), nil)
	})
	m("getImageData", 4, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		sx, sy, sw, sh := math.Trunc(num(c, 0)), math.Trunc(num(c, 1)), math.Trunc(num(c, 2)), math.Trunc(num(c, 3))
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
		w, h := int(sw), int(sh)
		return e.newImageData(w, h, ce.bmp.Get(int(sx), int(sy), w, h))
	})
	m("putImageData", 3, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		o, _ := c.Argument(0).(*sobek.Object)
		var d *imageData
		if o != nil {
			d = imageDataOf(o)
		}
		if d == nil {
			panic(vm.NewTypeError("Failed to execute 'putImageData' on 'CanvasRenderingContext2D': parameter 1 is not of type 'ImageData'."))
		}
		pix := e.imageBytes(d)
		if len(pix) < 4*d.w*d.h {
			return nil
		}
		dx, dy := int(math.Trunc(num(c, 1))), int(math.Trunc(num(c, 2)))
		x, y, w, h := 0, 0, d.w, d.h
		if len(c.Arguments) >= 7 {
			x, y, w, h = int(math.Trunc(num(c, 3))), int(math.Trunc(num(c, 4))), int(math.Trunc(num(c, 5))), int(math.Trunc(num(c, 6)))
		}
		ce.bmp.Put(pix, d.w, d.h, dx, dy, x, y, w, h)
		return nil
	})

	// Text.
	e.setupTextMetrics(acc)
	m("measureText", 1, false, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
		return e.textMetrics(e.canvasText(ce, c.Argument(0).String()))
	})
	textDraw := func(name string, stroke bool) {
		m(name, 3, true, func(ce *canvasEl, c sobek.FunctionCall) sobek.Value {
			x, y := num(c, 1), num(c, 2)
			if !canvas2d.Finite(x, y) {
				return nil
			}
			maxW := math.Inf(1)
			if len(c.Arguments) > 3 && !sobek.IsUndefined(c.Argument(3)) {
				maxW = num(c, 3)
				if math.IsNaN(maxW) || maxW <= 0 {
					return nil
				}
			}
			r := e.canvasText(ce, c.Argument(0).String())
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
			return nil
		})
	}
	textDraw("fillText", false)
	textDraw("strokeText", true)
}

// radii are roundRect's radii argument as four corners' (x, y).
func (e *scriptEnv) radii(v sobek.Value, iface string) [4][2]float64 {
	var list []sobek.Value
	switch {
	case sobek.IsUndefined(v):
		return [4][2]float64{}
	default:
		if o, ok := v.(*sobek.Object); ok && o.ClassName() == "Array" {
			n := int(o.Get("length").ToInteger())
			for i := range n {
				list = append(list, o.Get(strconv.Itoa(i)))
			}
		} else {
			list = []sobek.Value{v}
		}
	}
	if len(list) < 1 || len(list) > 4 {
		e.rangeError("Failed to execute 'roundRect' on '" + iface + "': " + strconv.Itoa(len(list)) + " radii provided. Between one and four radii are necessary.")
	}
	rs := make([][2]float64, len(list))
	for i, x := range list {
		var rx, ry float64
		if o, ok := x.(*sobek.Object); ok {
			rx, ry = o.Get("x").ToFloat(), o.Get("y").ToFloat()
		} else {
			rx = x.ToFloat()
			ry = rx
		}
		if rx < 0 || ry < 0 {
			e.rangeError("Failed to execute 'roundRect' on '" + iface + "': Radius value " + strconv.Itoa(i) + " is negative.")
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

func (e *scriptEnv) rangeErr(msg string) *sobek.Object {
	o, err := e.vm.New(e.vm.Get("RangeError"), e.vm.ToValue(msg))
	if err != nil {
		return e.vm.NewTypeError(msg)
	}
	return o
}

// setupImageData makes ImageData: constructible, over a Uint8ClampedArray.
func (e *scriptEnv) setupImageData(def func(*sobek.Object, string, func(sobek.FunctionCall) sobek.Value),
	acc func(*sobek.Object, string, func(sobek.FunctionCall) sobek.Value, func(sobek.FunctionCall, sobek.Value)),
	argErr func(iface, what string, need, got int)) {
	vm := e.vm
	p := vm.NewObject()
	e.protos["ImageData"] = p
	bad := func(msg string) { panic(e.domErr("IndexSizeError", "Failed to construct 'ImageData': "+msg)) }
	f := vm.ToValue(func(c sobek.ConstructorCall) *sobek.Object {
		if len(c.Arguments) < 2 {
			argErr("ImageData", "construct", 2, len(c.Arguments))
		}
		if o, ok := c.Argument(0).(*sobek.Object); ok && vm.InstanceOf(o, vm.Get("Uint8ClampedArray").(*sobek.Object)) {
			var b []byte
			_ = vm.ExportTo(o, &b)
			n := len(b)
			if n == 0 || n%4 != 0 {
				bad("The input data length is not a multiple of 4.")
			}
			w := int(c.Argument(1).ToInteger())
			if w <= 0 {
				bad("The source width is zero or not a number.")
			}
			if (n/4)%w != 0 {
				bad("The input data length is not a multiple of (4 * width).")
			}
			h := n / 4 / w
			if len(c.Arguments) > 2 && !sobek.IsUndefined(c.Argument(2)) && int(c.Argument(2).ToInteger()) != h {
				bad("The input data length is not equal to (4 * width * height).")
			}
			c.This.DefineDataPropertySymbol(imgDSym, vm.ToValue(&imageData{w, h, o}), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
			return nil
		}
		w, h := c.Argument(0).ToInteger(), c.Argument(1).ToInteger()
		if w <= 0 || h <= 0 {
			bad("The source " + map[bool]string{true: "width", false: "height"}[w <= 0] + " is zero or not a number.")
		}
		if w*h > 1<<28 {
			bad("Out of memory at ImageData creation")
		}
		d := e.newImageData(int(w), int(h), nil)
		c.This.DefineDataPropertySymbol(imgDSym, d.GetSymbol(imgDSym), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return nil
	}).(*sobek.Object)
	e.ifaceObject("ImageData", f, p)
	get := func(c sobek.FunctionCall) *imageData {
		if o, ok := c.This.(*sobek.Object); ok {
			if d := imageDataOf(o); d != nil {
				return d
			}
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	acc(p, "width", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(get(c).w) }, nil)
	acc(p, "height", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(get(c).h) }, nil)
	acc(p, "data", func(c sobek.FunctionCall) sobek.Value { return get(c).data }, nil)
	acc(p, "colorSpace", func(c sobek.FunctionCall) sobek.Value { get(c); return vm.ToValue("srgb") }, nil)
	acc(p, "pixelFormat", func(c sobek.FunctionCall) sobek.Value { get(c); return vm.ToValue("rgba-unorm8") }, nil)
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
	ts := e.z.viewTS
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
	var web func(string) string
	if e.d != nil && e.d.fonts != nil {
		web = e.d.fonts.webFont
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
	ls, ws := spacingPx(ce.ctx.S.Text["letterSpacing"]), spacingPx(ce.ctx.S.Text["wordSpacing"])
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
func (e *scriptEnv) setupTextMetrics(acc func(*sobek.Object, string, func(sobek.FunctionCall) sobek.Value, func(sobek.FunctionCall, sobek.Value))) {
	vm := e.vm
	p := e.ctor("TextMetrics", nil)
	for _, k := range []string{"width", "actualBoundingBoxLeft", "actualBoundingBoxRight", "fontBoundingBoxAscent",
		"fontBoundingBoxDescent", "actualBoundingBoxAscent", "actualBoundingBoxDescent", "emHeightAscent",
		"emHeightDescent", "hangingBaseline", "alphabeticBaseline", "ideographicBaseline"} {
		k := k
		acc(p, k, func(c sobek.FunctionCall) sobek.Value {
			if o, ok := c.This.(*sobek.Object); ok {
				if v := o.GetSymbol(tmSym); v != nil {
					if m, ok := v.Export().(textMetrics); ok {
						return vm.ToValue(m[k])
					}
				}
			}
			panic(vm.NewTypeError("Illegal invocation"))
		}, nil)
	}
}

// textMetrics is a TextMetrics of r: vertical values from the
// textBaseline (up positive), horizontal from the alignment point.
func (e *scriptEnv) textMetrics(r textRun) sobek.Value {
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
		"emHeightAscent":         r.ascent - s,
		"emHeightDescent":        r.descent + s,
		"hangingBaseline":        r.ascent*0.8 - s,
		"alphabeticBaseline":     -s,
		"ideographicBaseline":    -r.descent - s,
	}
	o := e.vm.CreateObject(e.protos["TextMetrics"])
	o.DefineDataPropertySymbol(tmSym, e.vm.ToValue(m), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	return o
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

// spacingPx is a letterSpacing or wordSpacing as kept ("1.5px"), in px.
func spacingPx(v string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64)
	if err != nil {
		return 0
	}
	return f
}
