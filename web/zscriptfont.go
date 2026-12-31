package web

import (
	"slices"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/woff"
)

// fontSet is the fonts of e's document, or worker.
func (e *scriptEnv) fontSet() *fontSet {
	if e.d.fonts == nil {
		e.d.fonts = newFontSet(&e.d.needs, nil, css.Env{})
	}
	return e.d.fonts
}

// parseFont reads the font shorthand document.fonts takes.
func (e *scriptEnv) parseFont(s string) (style.Font, bool) {
	st := e.d.styler
	if st == nil {
		st = style.New(css.Env{Width: 800, Height: 600})
	}
	return st.CanvasFont(s, 16)
}

// setupFonts gives the prelude document.fonts' workings. Faces go by
// number: a rule's, or a FontFace's a script made.
func (e *scriptEnv) setupFonts(host *js.Object) {
	vm := e.vm
	var faces []*webFace
	ids := map[*webFace]int{}
	id := func(f *webFace) int {
		i, ok := ids[f]
		if !ok {
			i = len(faces)
			faces, ids[f] = append(faces, f), i
		}
		return i
	}
	face := func(c js.Call) *webFace { return faces[int(c.Arg(0).ToInteger())] }
	op := func(name string, f func(c js.Call) any) {
		host.SetOperation(name, 0, func(c js.Call) js.Value { return vm.ToValue(f(c)) })
	}
	list := func(fs []*webFace) []any {
		out := make([]any, len(fs))
		for i, f := range fs {
			out[i] = id(f)
		}
		return out
	}
	// fresh is the set with the sheets' rules as they are now.
	fresh := func() *fontSet {
		if z := e.z; z.cur == e.d && e.d.needs.has(dueSheets) && !z.laying {
			z.scriptSheets(e.d)
		}
		return e.fontSet()
	}

	// markError(o): o is an error, by Error.isError.
	host.SetOperation("markError", 1, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			o.MarkError()
		}
		return js.Undefined
	})
	// excMaker(fn): fn(message, name, stack) is a DOMException just so.
	host.SetOperation("excMaker", 0, func(c js.Call) js.Value {
		e.excFn, e.excCtor = c.Arg(0), c.Arg(1).Object()
		return js.Undefined
	})
	// fontNew(family, source, bytes): a FontFace's face: [number, whether
	// its source is one].
	op("fontNew", func(c js.Call) any {
		f := newWebFace()
		f.script = true
		f.setFamily(c.Arg(0).String())
		ok := false
		if b := c.Arg(2); b.IsNull() || b.IsUndefined() {
			f.srcs, ok = fontSource(c.Arg(1).String(), e.fontBase())
		} else if sfnt, err := woff.Decode(bufferBytes(b)); err == nil {
			if f.font = readFont(sfnt); f.font != nil {
				f.axes, f.state, f.at = woff.Axes(sfnt), faceReady, time.Now()
				f.began, ok = f.at, true
			}
		}
		if !ok {
			f.state = faceFailed
		}
		return []any{id(f), ok}
	})
	op("fontDesc", func(c js.Call) any { return face(c).desc(c.Arg(1).String()) })
	// fontDescribe(n, name, value): whether it is a value of it.
	op("fontDescribe", func(c js.Call) any {
		f, fs := face(c), e.fontSet()
		fs.mu.Lock()
		defer fs.unlock()
		if name := c.Arg(1).String(); name == "font-family" {
			f.setFamily(c.Arg(2).String())
		} else if !f.describe(name, c.Arg(2).String()) {
			return false
		}
		if f.in {
			fs.scan = true
			fs.stale = true
			fs.needs.add(dueFonts)
			e.z.restyled()
		}
		return true
	})
	op("fontFail", func(c js.Call) any { face(c).state = faceFailed; return nil })
	// fontState(n): 0 unloaded, 1 loading, 2 loaded, 3 error.
	op("fontState", func(c js.Call) any {
		fs := e.fontSet()
		fs.mu.Lock()
		defer fs.unlock()
		return face(c).status()
	})
	// fontNews(fn): fn is called, as a task, when faces' states change.
	// fontNews(): those that have, since it was last asked.
	op("fontNews", func(c js.Call) any {
		fs := e.fontSet()
		fs.mu.Lock()
		defer fs.unlock()
		if fn, ok := assertFunction(c.Arg(0)); ok {
			var told atomic.Bool
			fs.tell = func() {
				if told.Swap(true) {
					return
				}
				e.post(func() {
					fs.mu.Lock()
					told.Store(false)
					fs.unlock()
					e.guard("a font's loading", func() error {
						_, err := fn(js.Undefined)
						return err
					})
				})
			}
			if len(fs.news) > 0 {
				fs.told = false // (as fs.mu is let go of)
			}
			return nil
		}
		news := fs.news
		for _, f := range news {
			f.told = f.told || f.status() == 2
		}
		fs.news = nil
		return list(news)
	})
	// fontRules(): the faces of the sheets' rules.
	op("fontRules", func(c js.Call) any {
		fs := fresh()
		fs.mu.Lock()
		defer fs.unlock()
		var out []*webFace
		for _, f := range fs.faces {
			if !f.script {
				out = append(out, f)
			}
		}
		return list(out)
	})
	// fontPut(n, on): a script's face goes in the set, or out.
	op("fontPut", func(c js.Call) any {
		f, fs := face(c), e.fontSet()
		fs.mu.Lock()
		defer fs.unlock()
		if on := c.Arg(1).Truthy(); on && !f.in {
			f.in, fs.scan = true, true
			f.put = f.state == faceReady
			fs.faces = append(fs.faces, f)
			if f.state == faceReady {
				fs.needs.add(dueFonts)
			}
		} else if !on && f.in {
			fs.faces = slices.DeleteFunc(fs.faces, func(x *webFace) bool { return x == f })
			fs.gone(f)
			if f.state == faceAdded {
				f.state = faceReady
			}
		}
		e.z.restyled()
		return nil
	})
	op("fontLoad", func(c js.Call) any {
		fs := e.fontSet()
		fs.mu.Lock()
		defer fs.unlock()
		fs.load(e.z, e.d.url, []*webFace{face(c)}, true)
		return nil
	})
	// fontFind(font, text): the faces it takes, or null for no font.
	op("fontFind", func(c js.Call) any {
		f, ok := e.parseFont(c.Arg(0).String())
		if !ok {
			return nil
		}
		var rs runeSet
		rs.add(c.Arg(1).String())
		fs := fresh()
		fs.mu.Lock()
		defer fs.unlock()
		return list(fs.matching(lookOf(f), &rs))
	})
	// fontsSettled(): the page is laid out, with every face its text takes
	// fetched: 1; 0, one is being; -1, the page isn't all there yet.
	op("fontsSettled", func(c js.Call) any {
		z, fs := e.z, fresh()
		if e.worker == nil && z.viewed.ts == nil && time.Since(e.begun) < 3*time.Second {
			return -1 // (nor has it been shown: a frame that isn't never is)
		}
		if e.worker == nil && z.viewed.ts != nil {
			if z.cur != e.d || e.d.partial || e.d.coming.Load() || e.d.sheets != nil && e.d.sheets.pending() {
				return -1
			}
			z.scriptLayout()
			z.startFonts(e.d, true)
			if fs.needs.has(dueFonts) {
				return -1 // (one's come, and isn't in the page yet)
			}
		}
		if fs.loading() {
			return 0
		}
		return 1
	})
}

// status is a face's state as scripts see it.
func (f *webFace) status() int {
	switch f.state {
	case faceIdle:
		return 0
	case faceLoading:
		return 1
	case faceFailed:
		return 3
	}
	return 2
}
