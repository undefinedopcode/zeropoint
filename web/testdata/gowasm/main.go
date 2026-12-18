//go:build js && wasm

// A Go program for the WebAssembly tests (zscriptwasm_test.go), run with
// Go's own wasm_exec.js: built by the test, for js/wasm.
package main

import (
	"fmt"
	"strings"
	"syscall/js"
	"time"
)

func main() {
	g := js.Global()
	var out []string
	out = append(out, "hello "+strings.ToUpper("wasm"))
	// JS calls back into Go.
	g.Set("double", js.FuncOf(func(this js.Value, args []js.Value) any { return args[0].Int() * 2 }))
	out = append(out, fmt.Sprintf("callback %d", g.Call("eval", "double(21)").Int()))
	// A goroutine and a timer.
	done := make(chan string)
	go func() {
		time.Sleep(10 * time.Millisecond)
		done <- "slept"
	}()
	out = append(out, <-done)
	// The memory grows.
	big := make([]byte, 48<<20)
	big[len(big)-1] = 7
	out = append(out, fmt.Sprintf("big %d", big[len(big)-1]))
	// A page's DOM, if there is one.
	if doc := g.Get("document"); !doc.IsUndefined() {
		p := doc.Call("createElement", "p")
		p.Set("id", "fromgo")
		p.Set("textContent", "made in Go")
		doc.Get("body").Call("appendChild", p)
		out = append(out, "dom "+doc.Call("getElementById", "fromgo").Get("textContent").String())
	}
	g.Call("goDone", strings.Join(out, ","))
	select {}
}
