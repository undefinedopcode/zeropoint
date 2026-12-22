//go:build !sobek

package web

import (
	"net/url"
	"slices"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/woff"
)

// fontSet is the fonts of e's document, or worker.
func (e *scriptEnv) fontSet() *fontSet {
	if e.d.fonts == nil {
		e.d.fonts = newFontSet(nil, css.Env{})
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

// fontBase is what a FontFace's URLs are relative to.
func (e *scriptEnv) fontBase() *url.URL {
	if b := e.baseOf(e.d.dom); b != nil {
		if u, err := url.Parse(b.String()); err == nil {
			return u
		}
	}
	return e.d.url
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
		if z := e.z; z.cur == e.d && e.sheetsDirty && !z.laying {
			z.scriptSheets(e.d)
		}
		return e.fontSet()
	}

	// excMaker(fn): fn(message, name, stack) is a DOMException just so.
	host.SetOperation("excMaker", 0, func(c js.Call) js.Value {
		e.excFn = c.Arg(0)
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
		} else if sfnt, err := woff.Decode(bufferBytes(b)); err == nil && readsFont(sfnt) {
			f.sfnt, f.axes, f.state, f.at = sfnt, woff.Axes(sfnt), faceReady, time.Now()
			f.began, ok = f.at, true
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
		defer fs.mu.Unlock()
		if name := c.Arg(1).String(); name == "font-family" {
			f.setFamily(c.Arg(2).String())
		} else if !f.describe(name, c.Arg(2).String()) {
			return false
		}
		if f.in {
			fs.scan = true
			fs.stale = true
			fs.due.Store(true)
			e.z.restyled()
		}
		return true
	})
	op("fontFail", func(c js.Call) any { face(c).state = faceFailed; return nil })
	// fontState(n): 0 unloaded, 1 loading, 2 loaded, 3 error.
	op("fontState", func(c js.Call) any {
		fs := e.fontSet()
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return face(c).status()
	})
	// fontNews(fn): fn is called, as a task, when faces' states change.
	// fontNews(): those that have, since it was last asked.
	op("fontNews", func(c js.Call) any {
		fs := e.fontSet()
		fs.mu.Lock()
		defer fs.mu.Unlock()
		if fn, ok := assertFunction(c.Arg(0)); ok {
			told := false // (under fs.mu)
			fs.tell = func() {
				if told {
					return
				}
				told = true
				e.post(func() {
					fs.mu.Lock()
					told = false
					fs.mu.Unlock()
					e.guard("a font's loading", func() error {
						_, err := fn(js.Undefined)
						return err
					})
				})
			}
			if len(fs.news) > 0 {
				fs.tell()
			}
			return nil
		}
		news := fs.news
		fs.news = nil
		return list(news)
	})
	// fontRules(): the faces of the sheets' rules.
	op("fontRules", func(c js.Call) any {
		fs := fresh()
		fs.mu.Lock()
		defer fs.mu.Unlock()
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
		defer fs.mu.Unlock()
		if on := c.Arg(1).Truthy(); on && !f.in {
			f.in, fs.scan = true, true
			fs.faces = append(fs.faces, f)
			if f.state == faceReady {
				fs.due.Store(true)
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
		defer fs.mu.Unlock()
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
		defer fs.mu.Unlock()
		return list(fs.matching(lookOf(f), &rs))
	})
	// fontsSettled(): the page is laid out, with every face its text takes
	// fetched: 1; 0, one is being; -1, the page isn't all there yet.
	op("fontsSettled", func(c js.Call) any {
		z, fs := e.z, fresh()
		if e.worker == nil && z.viewTS != nil {
			if z.cur != e.d || e.d.partial || e.d.sheets != nil && e.d.sheets.pending() {
				return -1
			}
			z.scriptLayout()
			z.startFonts(e.d, true)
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
