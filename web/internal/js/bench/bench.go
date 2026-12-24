// Package bench runs JS benchmark kernels through any engine behind the
// Engine interface, so engines can be measured on the same code. Run
// them with
//
//	go test -bench . ./web/internal/js/bench
//
// Each benchmark iteration is one call of a kernel's run(n), reported as
// ns/op, B/op and allocs/op.
package bench

import (
	"embed"
	"fmt"
)

//go:embed kernels/*.js
var kernelFS embed.FS

// An Engine loads a kernel's source and returns its run function.
type Engine interface {
	Name() string
	// Load runs src, which defines a global function run(n), with doc
	// bound as the global document (see Node), and returns run.
	Load(name, src string, doc *Node) (Run, error)
}

// Run calls the kernel's run(n) and returns its result as a string.
type Run func(n int) (string, error)

// A Kernel is one benchmark: run(N) should take about a millisecond or
// more on sobek (the engine before this one, which they were set by),
// and returns Want, a checksum.
type Kernel struct {
	Name string // also its file, kernels/Name.js
	N    int
	Want string
}

// Kernels are the benchmarks, in the order they're reported.
var Kernels = []Kernel{
	{"numeric", 200000, "4992"},
	{"objects", 20000, "88859"},
	{"arrays", 20000, "133326666"},
	{"strings", 5000, "1003013"},
	{"closures", 20000, "155854"},
	{"json", 200, "240200"},
	{"scheduler", 200, "3674"},
	{"dom", 20, "578020"},
	{"typed", 50000, "-322841"},
}

// Source is a kernel's JS.
func Source(k Kernel) (string, error) {
	b, err := kernelFS.ReadFile("kernels/" + k.Name + ".js")
	return string(b), err
}

// Check loads every kernel in e and checks its result against Want.
func Check(e Engine) error {
	for _, k := range Kernels {
		src, err := Source(k)
		if err != nil {
			return err
		}
		run, err := e.Load(k.Name, src, NewDoc())
		if err != nil {
			return fmt.Errorf("%s: %v", k.Name, err)
		}
		got, err := run(k.N)
		if err != nil {
			return fmt.Errorf("%s: %v", k.Name, err)
		}
		if got != k.Want {
			return fmt.Errorf("%s on %s: got %s, want %s", k.Name, e.Name(), got, k.Want)
		}
	}
	return nil
}
