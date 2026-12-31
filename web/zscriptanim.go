package web

import (
	"encoding/json"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func argFloat(v js.Value) float64 {
	f, _ := v.AsFloat()
	return f
}

func argInt(v js.Value) int { return int(argFloat(v)) }

// setupAnim runs the Web Animations script (windows only), with its
// operations (webanim.go's): animNow, animSet, animDrop, animCommit and
// animEasing.
func (e *scriptEnv) setupAnim() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	host, z := e.hostObj, e.z
	host.SetOperation("animNow", 0, func(c js.Call) js.Value { return js.Float(z.timelineNow()) })
	host.SetOperation("animSet", 4, func(c js.Call) js.Value {
		z.animSet(e.d, e.nodeOf(c.Arg(0)), c.Arg(1).String(), argInt(c.Arg(2)), c.Arg(3).String())
		return js.Undefined
	})
	host.SetOperation("animDrop", 3, func(c js.Call) js.Value {
		z.animDrop(e.d, e.nodeOf(c.Arg(0)), c.Arg(1).String(), argInt(c.Arg(2)))
		return js.Undefined
	})
	// cssAnims() is the document's CSS animations and transitions (as
	// JSON) and [their elements]; cssAnimNow(id), how one goes;
	// cssAnimSet(id, data), how a script has it go; cssAnimFrames(id),
	// its keyframes (webcssanim.go).
	host.SetOperation("cssAnims", 0, func(c js.Call) js.Value {
		ns, infos := z.cssAnims(e.d)
		if len(ns) == 0 {
			return js.Null
		}
		b, _ := json.Marshal(infos)
		return e.vm.ToValue([]any{string(b), e.nodeArray(ns).Value()})
	})
	// onAnimObject(f): f(info, element) is the object of one an event is of.
	host.SetOperation("onAnimObject", 1, func(c js.Call) js.Value {
		e.animObj = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("cssAnimNow", 1, func(c js.Call) js.Value { return js.Str(z.cssAnimNow(e.d, argInt(c.Arg(0)))) })
	host.SetOperation("cssAnimSet", 2, func(c js.Call) js.Value {
		z.cssAnimSet(e.d, argInt(c.Arg(0)), c.Arg(1).String())
		return js.Undefined
	})
	host.SetOperation("cssAnimForget", 1, func(c js.Call) js.Value {
		z.cssAnimForget(e.d, argInt(c.Arg(0)))
		return js.Undefined
	})
	host.SetOperation("cssAnimFrames", 2, func(c js.Call) js.Value {
		b, _ := json.Marshal(z.cssAnimFrames(e.d, argInt(c.Arg(0)), c.Arg(1).Truthy()))
		return js.Str(string(b))
	})
	// Scroll and view timelines (scrolltimeline.go): newTimeline(view,
	// node, axis, inset) makes one, and gives its id; timelineState(id) is
	// [JSON, its scroller, its node]; timelineSpan(id, start, end), an
	// animation-range on it; timelineRange(text, end), one side of a range
	// read; onTimelines(f): f is called when they've moved.
	host.SetOperation("newTimeline", 4, func(c js.Call) js.Value {
		return js.Float(float64(z.newTimeline(e.d, c.Arg(0).Truthy(), e.nodeOf(c.Arg(1)), c.Arg(2).String(), c.Arg(3).String())))
	})
	host.SetOperation("timelineState", 1, func(c js.Call) js.Value {
		s, src, node := z.timelineState(e.d, argInt(c.Arg(0)), c.Arg(1).Truthy())
		b, _ := json.Marshal(s)
		wrap := func(n *dom.Node) any {
			if n == nil {
				return nil
			}
			return e.wrap(n)
		}
		return e.vm.ToValue([]any{string(b), wrap(src), wrap(node)})
	})
	host.SetOperation("timelineSpan", 3, func(c js.Call) js.Value {
		b, _ := json.Marshal(z.timelineSpan(e.d, argInt(c.Arg(0)), c.Arg(1).String(), c.Arg(2).String()))
		return js.Str(string(b))
	})
	host.SetOperation("timelineRange", 2, func(c js.Call) js.Value {
		name, at, ok := timelineRange(c.Arg(0).String(), c.Arg(1).Truthy())
		if !ok {
			return js.Null
		}
		return e.vm.ToValue([]any{name, at})
	})
	host.SetOperation("validInset", 1, func(c js.Call) js.Value {
		_, ok := style.ParseTimelineInset(c.Arg(0).String())
		return js.Bool(ok)
	})
	// onFrame(f): f is called as a frame begins, once its animations are
	// stepped and before their events are sent.
	host.SetOperation("onFrame", 1, func(c js.Call) js.Value {
		e.animTick = c.Arg(0)
		return js.Undefined
	})
	host.SetOperation("onTimelines", 1, func(c js.Call) js.Value {
		e.progObj = c.Arg(0)
		return js.Undefined
	})
	// pseudoSelector(s) is pseudo-element s as scripts name it (null:
	// it isn't one).
	host.SetOperation("pseudoSelector", 1, func(c js.Call) js.Value {
		if p, ok := pseudoSelector(c.Arg(0).String()); ok {
			return js.Str(p)
		}
		return js.Null
	})
	host.SetOperation("animCommit", 2, func(c js.Call) js.Value {
		b, _ := json.Marshal(z.animCommit(e.d, e.nodeOf(c.Arg(0)), c.Arg(1).String()))
		return js.Str(string(b))
	})
	// styleAll(style, f): what f sets in style is written once.
	host.SetOperation("styleAll", 2, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			if st, ok := o.Dynamic().(*inlineStyle); ok {
				defer e.react()()
				st.src.together(e, func() { e.call(c.Arg(1), js.Undefined) })
			}
		}
		return js.Undefined
	})
	host.SetOperation("animEaseAt", 2, func(c js.Call) js.Value {
		return js.Float(animEaseAt(c.Arg(0).String(), argFloat(c.Arg(1))))
	})
	host.SetOperation("easingText", 1, func(c js.Call) js.Value { return js.Str(easingText(c.Arg(0).String())) })
	host.SetOperation("animEasing", 1, func(c js.Call) js.Value { return js.Str(animEasing(c.Arg(0).String())) })
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("anim")
	e.builtin("anim", scriptAnimJS)
}

// runTimelines tells scripts' animations that timelines moved.
func (e *scriptEnv) runTimelines() {
	if f, ok := assertFunction(e.progObj); ok {
		e.call(e.progObj, js.Undefined)
		_ = f
	}
}

// framedAnims has the scripts' animations take in a frame's step.
func (e *scriptEnv) framedAnims() {
	if _, ok := assertFunction(e.animTick); ok {
		e.call(e.animTick, js.Undefined)
	}
}

// animObject is a script's object for c (null: there's none to give).
func (e *scriptEnv) animObject(m *motion, c *cssAnim) any {
	call, ok := assertFunction(e.animObj)
	if !ok || c == nil {
		return nil
	}
	n, info := e.z.cssAnimInfo(m, c)
	b, _ := json.Marshal(info)
	v, err := call(js.Undefined, js.Str(string(b)), e.wrap(n))
	if err != nil {
		return nil
	}
	return v
}
